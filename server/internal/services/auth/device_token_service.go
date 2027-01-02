package auth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"log"
	"time"
)

// deviceTouchInterval limits how often last_seen_at is updated so normal tablet
// polling does not write to the database on every request.
const deviceTouchInterval = 24 * time.Hour

// ErrDeviceTokenNotFound indicates that a token is missing, unknown, unactivated, or revoked.
var ErrDeviceTokenNotFound = errors.New("device token not found")

// DBTX abstracts *sql.DB and *sql.Tx so callers can issue or activate tokens inside an existing transaction.
type DBTX interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// DeviceTokenStatus describes an unrevoked device token and whether pairing has activated it.
type DeviceTokenStatus struct {
	ID            int
	CarepartnerID int
	Activated     bool
}

// DeviceTokenService manages secret authentication tokens issued to carepartner tablets (#318).
type DeviceTokenService interface {
	Issue(ctx context.Context, carepartnerID int) (int, string, error)
	IssueTx(ctx context.Context, tx DBTX, carepartnerID int) (int, string, error)
	Activate(ctx context.Context, carepartnerID, tokenID int) error
	ActivateTx(ctx context.Context, tx DBTX, carepartnerID, tokenID int) error
	Authenticate(ctx context.Context, token string) (int, error)
	FindByToken(ctx context.Context, token string) (DeviceTokenStatus, error)
	RevokeForCarepartner(ctx context.Context, carepartnerID int) error
}

type deviceTokenService struct {
	db  *sql.DB
	now func() time.Time
}

// NewDeviceTokenService creates a DeviceTokenService backed by Postgres.
func NewDeviceTokenService(db *sql.DB) *deviceTokenService {
	return &deviceTokenService{db: db, now: time.Now}
}

func generateDeviceToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// Issue creates a new pending (unactivated) device token for carepartnerID and returns its ID and raw token.
func (s *deviceTokenService) Issue(ctx context.Context, carepartnerID int) (int, string, error) {
	return s.IssueTx(ctx, s.db, carepartnerID)
}

// IssueTx creates a new pending (unactivated) device token inside tx and returns its ID and raw token.
func (s *deviceTokenService) IssueTx(ctx context.Context, tx DBTX, carepartnerID int) (int, string, error) {
	if carepartnerID <= 0 {
		return 0, "", errors.New("invalid carepartner ID")
	}
	token, err := generateDeviceToken()
	if err != nil {
		return 0, "", err
	}
	var id int
	err = tx.QueryRowContext(ctx, `
		INSERT INTO "DeviceToken" (carepartner_id, token_hash, created_at)
		VALUES ($1, $2, $3)
		RETURNING id
	`, carepartnerID, hashToken(token), s.now()).Scan(&id)
	if err != nil {
		return 0, "", err
	}
	return id, token, nil
}

// Activate activates the pending token identified by (carepartnerID, tokenID) and revokes all
// other unrevoked tokens for that carepartner.
func (s *deviceTokenService) Activate(ctx context.Context, carepartnerID, tokenID int) error {
	if carepartnerID <= 0 {
		return errors.New("invalid carepartner ID")
	}
	if tokenID <= 0 {
		return errors.New("invalid device token ID")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := s.ActivateTx(ctx, tx, carepartnerID, tokenID); err != nil {
		return err
	}
	return tx.Commit()
}

// ActivateTx locks and activates the specific pending token identified by tokenID belonging to
// carepartnerID, revoking all other unrevoked tokens (both previously active and superseded
// pending) for that carepartner inside tx. If tokenID does not belong to carepartnerID or is not
// an unactivated, unrevoked token, it returns ErrDeviceTokenNotFound without revoking any token.
func (s *deviceTokenService) ActivateTx(ctx context.Context, tx DBTX, carepartnerID, tokenID int) error {
	if carepartnerID <= 0 {
		return errors.New("invalid carepartner ID")
	}
	if tokenID <= 0 {
		return errors.New("invalid device token ID")
	}
	now := s.now()
	var lockedID int
	err := tx.QueryRowContext(ctx, `
		SELECT id FROM "DeviceToken"
		WHERE id = $1 AND carepartner_id = $2 AND activated_at IS NULL AND revoked_at IS NULL
		FOR UPDATE
	`, tokenID, carepartnerID).Scan(&lockedID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrDeviceTokenNotFound
	}
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE "DeviceToken"
		SET revoked_at = $2
		WHERE carepartner_id = $1 AND id <> $3 AND revoked_at IS NULL
	`, carepartnerID, now, tokenID); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		UPDATE "DeviceToken"
		SET activated_at = $2, last_seen_at = $2
		WHERE id = $1
	`, tokenID, now)
	return err
}

// Authenticate verifies an active, unrevoked device token and returns its carepartner ID.
func (s *deviceTokenService) Authenticate(ctx context.Context, token string) (int, error) {
	if token == "" {
		return 0, ErrDeviceTokenNotFound
	}
	tokenHash := hashToken(token)
	now := s.now()

	var carepartnerID int
	var lastSeenAt sql.NullTime
	err := s.db.QueryRowContext(ctx, `
		SELECT carepartner_id, last_seen_at
		FROM "DeviceToken"
		WHERE token_hash = $1 AND activated_at IS NOT NULL AND revoked_at IS NULL
	`, tokenHash).Scan(&carepartnerID, &lastSeenAt)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrDeviceTokenNotFound
	}
	if err != nil {
		return 0, err
	}

	if lastSeenAt.Valid && now.Sub(lastSeenAt.Time) < deviceTouchInterval {
		return carepartnerID, nil
	}

	result, err := s.db.ExecContext(ctx, `
		UPDATE "DeviceToken"
		SET last_seen_at = $2
		WHERE token_hash = $1 AND activated_at IS NOT NULL AND revoked_at IS NULL
	`, tokenHash, now)
	if err != nil {
		// The token is valid, so a failed last_seen_at update must not lock the tablet out.
		log.Printf("updating last_seen_at for carepartner %d device token failed: %v", carepartnerID, err)
		return carepartnerID, nil
	}
	if n, err := result.RowsAffected(); err == nil && n == 0 {
		// Revoked or deleted between the lookup and the touch.
		return 0, ErrDeviceTokenNotFound
	}
	return carepartnerID, nil
}

// FindByToken looks up any unrevoked device token (pending or active), used during pairing before activation.
func (s *deviceTokenService) FindByToken(ctx context.Context, token string) (DeviceTokenStatus, error) {
	if token == "" {
		return DeviceTokenStatus{}, ErrDeviceTokenNotFound
	}
	var status DeviceTokenStatus
	err := s.db.QueryRowContext(ctx, `
		SELECT id, carepartner_id, activated_at IS NOT NULL
		FROM "DeviceToken"
		WHERE token_hash = $1 AND revoked_at IS NULL
	`, hashToken(token)).Scan(&status.ID, &status.CarepartnerID, &status.Activated)
	if errors.Is(err, sql.ErrNoRows) {
		return DeviceTokenStatus{}, ErrDeviceTokenNotFound
	}
	if err != nil {
		return DeviceTokenStatus{}, err
	}
	return status, nil
}

// RevokeForCarepartner revokes all unrevoked device tokens belonging to carepartnerID.
func (s *deviceTokenService) RevokeForCarepartner(ctx context.Context, carepartnerID int) error {
	if carepartnerID <= 0 {
		return errors.New("invalid carepartner ID")
	}
	_, err := s.db.ExecContext(ctx, `
		UPDATE "DeviceToken"
		SET revoked_at = $2
		WHERE carepartner_id = $1 AND revoked_at IS NULL
	`, carepartnerID, s.now())
	return err
}
