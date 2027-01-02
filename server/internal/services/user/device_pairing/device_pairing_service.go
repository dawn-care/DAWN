package device_pairing

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"math/big"
	"strings"
	"time"

	"server/internal/db"
	"server/internal/models/screen_settings"
	"server/internal/models/user/carepartner"
	"server/internal/models/user/device_pairing"
	"server/internal/services/auth"
)

var (
	ErrAlreadyPaired       = errors.New("device is already paired")
	ErrCarepartnerNotFound = errors.New("carepartner not found")
	ErrInvalidPairingToken = errors.New("pairing token is no longer valid")
	ErrPairingCodeEmpty    = errors.New("pairing code cannot be empty")
	ErrInvalidCaregiverID  = errors.New("invalid caregiver ID")
	ErrPairingCodeNotFound = errors.New("pairing code not found")
	ErrPairingCodeUsed     = errors.New("pairing code already used")
	ErrPairingCodeExpired  = errors.New("pairing code expired")
)

// PairingCodeResult is returned when a tablet requests a pairing code.
// DeviceToken is set only when a brand-new pending token is issued.
type PairingCodeResult struct {
	CarepartnerID int
	PairingCode   string
	ExpiresAt     time.Time
	DeviceToken   string
}

type DevicePairingService struct {
	DB     *sql.DB
	Tokens auth.DeviceTokenService
	now    func() time.Time
}

func NewDevicePairingService(database *sql.DB, tokens auth.DeviceTokenService) *DevicePairingService {
	return &DevicePairingService{DB: database, Tokens: tokens, now: time.Now}
}

// ─────────────────────────────────────────────
// CREATE
// ─────────────────────────────────────────────

func (s *DevicePairingService) CreatePairing(p *device_pairing.DevicePairing) error {

	if p.CarepartnerID <= 0 {
		return errors.New("invalid carepartner ID")
	}

	if p.PairingCode == "" {
		return errors.New("pairing code cannot be empty")
	}

	if p.ExpiresAt.Before(time.Now()) {
		return errors.New("expiration must be in the future")
	}

	return device_pairing.CreateDevicePairing(s.DB, p)
}

//
// READ
//

func (s *DevicePairingService) GetPairingByID(id int) (*device_pairing.DevicePairing, error) {

	if id <= 0 {
		return nil, errors.New("invalid ID")
	}

	return device_pairing.GetDevicePairingByID(s.DB, id)
}

func (s *DevicePairingService) GetPairingByCode(code string) (*device_pairing.DevicePairing, error) {

	if code == "" {
		return nil, errors.New("pairing code cannot be empty")
	}

	return device_pairing.GetDevicePairingByCode(s.DB, code)
}

func (s *DevicePairingService) GetAllPairings() ([]device_pairing.DevicePairing, error) {
	return device_pairing.GetDevicePairings(s.DB)
}

//
// UPDATE
//

func (s *DevicePairingService) UpdatePairing(p *device_pairing.DevicePairing) error {

	if p.ID <= 0 {
		return errors.New("invalid pairing ID")
	}

	return device_pairing.UpdateDevicePairing(s.DB, p)
}

//
// DELETE
//

func (s *DevicePairingService) DeletePairing(id int) error {

	if id <= 0 {
		return errors.New("invalid ID")
	}

	return device_pairing.DeleteDevicePairing(s.DB, id)
}

//
// Generate random code
//

func generateCode(length int) (string, error) {
	const charset = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	max := big.NewInt(int64(len(charset)))
	code := make([]byte, length)

	for i := range code {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		code[i] = charset[n.Int64()]
	}

	return string(code), nil
}

func (s *DevicePairingService) insertUniquePairingCode(exec db.QueryRower, carepartnerID int, deviceTokenID *int) (*device_pairing.DevicePairing, error) {
	const maxAttempts = 5

	for i := 0; i < maxAttempts; i++ {
		code, err := generateCode(6)
		if err != nil {
			return nil, err
		}

		pairing := &device_pairing.DevicePairing{
			CarepartnerID: carepartnerID,
			PairingCode:   code,
			ExpiresAt:     s.now().Add(10 * time.Minute),
			Paired:        false,
			DeviceTokenID: deviceTokenID,
		}

		inserted, err := device_pairing.InsertDevicePairingUnique(exec, pairing)
		if err != nil {
			return nil, err
		}
		if inserted {
			return pairing, nil
		}
	}

	return nil, errors.New("could not generate unique pairing code")
}

// RequestPairingCode handles the device-token pairing code endpoint.
//   - With no bearer token: creates a placeholder carepartner, default screen settings,
//     a pending device token, and a pairing code linked to that token in one transaction.
//   - With an unrevoked pending bearer token: verifies the carepartner still exists and is
//     unpaired, then issues a fresh pairing code linked to the same token (no duplicate rows).
func (s *DevicePairingService) RequestPairingCode(ctx context.Context, bearerToken string) (*PairingCodeResult, error) {
	if s.Tokens == nil {
		return nil, errors.New("device token service is not configured")
	}

	if bearerToken == "" {
		tx, err := s.DB.BeginTx(ctx, nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()

		cp := &carepartner.Carepartner{Name: "Placeholder Name"}
		if err := carepartner.CreateCarepartner(tx, cp); err != nil {
			return nil, err
		}
		if err := screen_settings.CreateDefaultScreenSettings(tx, cp.ID); err != nil {
			return nil, err
		}
		tokenID, rawToken, err := s.Tokens.IssueTx(ctx, tx, cp.ID)
		if err != nil {
			return nil, err
		}
		pairing, err := s.insertUniquePairingCode(tx, cp.ID, &tokenID)
		if err != nil {
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}

		return &PairingCodeResult{
			CarepartnerID: cp.ID,
			PairingCode:   pairing.PairingCode,
			ExpiresAt:     pairing.ExpiresAt,
			DeviceToken:   rawToken,
		}, nil
	}

	status, err := s.Tokens.FindByToken(ctx, bearerToken)
	if err != nil {
		return nil, err
	}
	if status.Activated {
		return nil, ErrAlreadyPaired
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	// Lock Carepartner first (matching VerifyPairingCode's lock order) so concurrent
	// refresh and verify for the same carepartner serialize cleanly without deadlocking.
	carepartnerID := status.CarepartnerID
	var caregiverID sql.NullInt64
	err = tx.QueryRowContext(
		ctx,
		`SELECT caregiver_id FROM "Carepartner" WHERE id = $1 FOR UPDATE`,
		carepartnerID,
	).Scan(&caregiverID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrCarepartnerNotFound
	}
	if err != nil {
		return nil, err
	}
	if caregiverID.Valid {
		return nil, ErrAlreadyPaired
	}

	var lockedTokenID int
	err = tx.QueryRowContext(
		ctx,
		`SELECT id FROM "DeviceToken"
		 WHERE id = $1 AND carepartner_id = $2 AND activated_at IS NULL AND revoked_at IS NULL
		 FOR UPDATE`,
		status.ID, carepartnerID,
	).Scan(&lockedTokenID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, auth.ErrDeviceTokenNotFound
	}
	if err != nil {
		return nil, err
	}

	if _, err := tx.ExecContext(
		ctx,
		`DELETE FROM "DevicePairing" WHERE carepartner_id = $1 AND paired = false`,
		carepartnerID,
	); err != nil {
		return nil, err
	}

	tokenID := status.ID
	pairing, err := s.insertUniquePairingCode(tx, carepartnerID, &tokenID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	return &PairingCodeResult{
		CarepartnerID: carepartnerID,
		PairingCode:   pairing.PairingCode,
		ExpiresAt:     pairing.ExpiresAt,
	}, nil
}

// CheckPairingStatusByToken reports the unrevoked token's carepartner ID and activation status.
func (s *DevicePairingService) CheckPairingStatusByToken(ctx context.Context, bearerToken string) (auth.DeviceTokenStatus, error) {
	if s.Tokens == nil {
		return auth.DeviceTokenStatus{}, errors.New("device token service is not configured")
	}
	return s.Tokens.FindByToken(ctx, bearerToken)
}

//
// Generate and store pairing code (temporary PR 3 fallback for pre-PR 4 tablets)
//

func (s *DevicePairingService) GeneratePairingCode(carepartnerID int) (*device_pairing.DevicePairing, error) {
	if carepartnerID <= 0 {
		return nil, errors.New("invalid carepartner ID")
	}

	return s.insertUniquePairingCode(s.DB, carepartnerID, nil)
}

//
// Verify pairing code
//

// normalizeCode makes a typed code match the stored one: codes are uppercase
// (generateCode), so case and surrounding spaces don't matter.
func normalizeCode(code string) string {
	return strings.ToUpper(strings.TrimSpace(code))
}

func (s *DevicePairingService) VerifyPairingCode(ctx context.Context, code string, caregiverID int, carepartnerName string) (int, error) {

	code = normalizeCode(code)
	if code == "" {
		return 0, ErrPairingCodeEmpty
	}

	if caregiverID <= 0 {
		return 0, ErrInvalidCaregiverID
	}

	// Look up the carepartner ID before acquiring any row locks so we can lock
	// Carepartner first (matching RequestPairingCode's lock order) and avoid deadlocks.
	var carepartnerID int
	err := s.DB.QueryRowContext(
		ctx,
		`SELECT carepartner_id FROM "DevicePairing" WHERE pairing_code = $1`,
		code,
	).Scan(&carepartnerID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrPairingCodeNotFound
	}
	if err != nil {
		return 0, err
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, errors.New("failed to begin transaction")
	}
	defer tx.Rollback()

	var existingCaregiverID sql.NullInt64
	err = tx.QueryRowContext(
		ctx,
		`SELECT caregiver_id FROM "Carepartner" WHERE id = $1 FOR UPDATE`,
		carepartnerID,
	).Scan(&existingCaregiverID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrCarepartnerNotFound
	}
	if err != nil {
		return 0, err
	}

	// Lock and re-verify the pairing row under the Carepartner lock (TOCTOU safe)
	var pairing device_pairing.DevicePairing
	var deviceTokenID sql.NullInt64
	err = tx.QueryRowContext(
		ctx,
		`SELECT id, carepartner_id, pairing_code, paired, expires_at, device_token_id
		 FROM "DevicePairing" WHERE pairing_code = $1 FOR UPDATE`,
		code,
	).Scan(&pairing.ID, &pairing.CarepartnerID, &pairing.PairingCode, &pairing.Paired, &pairing.ExpiresAt, &deviceTokenID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrPairingCodeNotFound
		}
		return 0, err
	}
	if pairing.CarepartnerID != carepartnerID {
		return 0, ErrPairingCodeNotFound
	}

	if pairing.Paired {
		return 0, ErrPairingCodeUsed
	}

	if s.now().After(pairing.ExpiresAt) {
		return 0, ErrPairingCodeExpired
	}

	if existingCaregiverID.Valid {
		return 0, ErrAlreadyPaired
	}

	// Link caregiver to carepartner only if it has not already been claimed.
	res, err := tx.ExecContext(
		ctx,
		`UPDATE "Carepartner"
		 SET caregiver_id = $1,
		     name = CASE WHEN $3 <> '' THEN $3 ELSE name END
		 WHERE id = $2 AND caregiver_id IS NULL`,
		caregiverID, pairing.CarepartnerID, carepartnerName,
	)
	if err != nil {
		return 0, err
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	if rows == 0 {
		return 0, ErrAlreadyPaired
	}

	// Mark pairing as used
	_, err = tx.ExecContext(
		ctx,
		`UPDATE "DevicePairing" SET paired = true WHERE id = $1`,
		pairing.ID,
	)
	if err != nil {
		return 0, err
	}

	// Activate the exact pending device token linked to this pairing code.
	// TODO: reject rows with NULL device_token_id once all tablets send device tokens.
	if deviceTokenID.Valid {
		if s.Tokens == nil {
			return 0, errors.New("device token service is not configured")
		}
		if err := s.Tokens.ActivateTx(ctx, tx, pairing.CarepartnerID, int(deviceTokenID.Int64)); err != nil {
			if errors.Is(err, auth.ErrDeviceTokenNotFound) {
				return 0, ErrInvalidPairingToken
			}
			return 0, err
		}
	} else {
		// Revoke any unactivated/existing tokens for this carepartner so a legacy pairing
		// cannot leave a pending token returning paired: false alongside 409 Conflict.
		if _, err := tx.ExecContext(
			ctx,
			`UPDATE "DeviceToken" SET revoked_at = $2 WHERE carepartner_id = $1 AND revoked_at IS NULL`,
			pairing.CarepartnerID, s.now(),
		); err != nil {
			return 0, err
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}

	return pairing.CarepartnerID, nil
}

//
// Check if device is paired
//

func (s *DevicePairingService) IsDevicePaired(carepartnerID int) (bool, error) {

	if carepartnerID <= 0 {
		return false, errors.New("invalid carepartner ID")
	}

	query := `
		SELECT paired
		FROM "DevicePairing"
		WHERE carepartner_id = $1
		ORDER BY id DESC
		LIMIT 1;
	`

	var paired bool

	err := s.DB.QueryRow(query, carepartnerID).Scan(&paired)
	if err != nil {

		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}

		return false, err
	}

	return paired, nil
}
