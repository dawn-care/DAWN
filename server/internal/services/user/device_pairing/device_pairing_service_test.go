package device_pairing

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"testing"
	"time"

	"server/internal/services/auth"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeDeviceTokenService struct {
	issueTxID    int
	issueTxToken string
	issueTxErr   error
	issueTxCP    int

	activateTxErr     error
	activateTxCP      int
	activateTxTokenID int
	activateTxCalled  bool

	findStatus auth.DeviceTokenStatus
	findErr    error
	findToken  string
}

func (f *fakeDeviceTokenService) Issue(context.Context, int) (int, string, error) {
	return 0, "", errors.New("unused")
}

func (f *fakeDeviceTokenService) IssueTx(_ context.Context, _ auth.DBTX, carepartnerID int) (int, string, error) {
	f.issueTxCP = carepartnerID
	return f.issueTxID, f.issueTxToken, f.issueTxErr
}

func (f *fakeDeviceTokenService) Activate(context.Context, int, int) error {
	return errors.New("unused")
}

func (f *fakeDeviceTokenService) ActivateTx(_ context.Context, _ auth.DBTX, carepartnerID, tokenID int) error {
	f.activateTxCalled = true
	f.activateTxCP = carepartnerID
	f.activateTxTokenID = tokenID
	return f.activateTxErr
}

func (f *fakeDeviceTokenService) Authenticate(context.Context, string) (int, error) {
	return 0, errors.New("unused")
}

func (f *fakeDeviceTokenService) FindByToken(_ context.Context, token string) (auth.DeviceTokenStatus, error) {
	f.findToken = token
	return f.findStatus, f.findErr
}

func (f *fakeDeviceTokenService) RevokeForCarepartner(context.Context, int) error {
	return errors.New("unused")
}

func setupPairingService(t *testing.T, tokens *fakeDeviceTokenService) (*DevicePairingService, sqlmock.Sqlmock, time.Time) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	svc := NewDevicePairingService(db, tokens)
	svc.now = func() time.Time { return now }
	return svc, mock, now
}

var (
	createCarepartnerSQL     = regexp.QuoteMeta(`INSERT INTO "Carepartner" (name, caregiver_id) VALUES ($1, $2) RETURNING id, timezone;`)
	createScreenSettingsSQL  = regexp.QuoteMeta(`INSERT INTO "ScreenSettings" (carepartner_id) VALUES ($1)`)
	insertPairingUniqueSQL   = regexp.QuoteMeta(`INSERT INTO "DevicePairing" (carepartner_id, pairing_code, expires_at, paired, device_token_id) VALUES ($1, $2, $3, $4, $5) ON CONFLICT (pairing_code) DO NOTHING RETURNING id;`)
	selectPairingCPUnlocked  = regexp.QuoteMeta(`SELECT carepartner_id FROM "DevicePairing" WHERE pairing_code = $1`)
	selectPendingTokenForUpd = regexp.QuoteMeta(`SELECT id FROM "DeviceToken" WHERE id = $1 AND carepartner_id = $2 AND activated_at IS NULL AND revoked_at IS NULL FOR UPDATE`)
	selectCarepartnerForUpd  = regexp.QuoteMeta(`SELECT caregiver_id FROM "Carepartner" WHERE id = $1 FOR UPDATE`)
	deleteOldPairingsSQL     = regexp.QuoteMeta(`DELETE FROM "DevicePairing" WHERE carepartner_id = $1 AND paired = false`)
	selectPairingForUpdate   = regexp.QuoteMeta(`SELECT id, carepartner_id, pairing_code, paired, expires_at, device_token_id FROM "DevicePairing" WHERE pairing_code = $1 FOR UPDATE`)
	updateCarepartnerLinkSQL = regexp.QuoteMeta(`UPDATE "Carepartner" SET caregiver_id = $1, name = CASE WHEN $3 <> '' THEN $3 ELSE name END WHERE id = $2 AND caregiver_id IS NULL`)
	markPairingUsedSQL       = regexp.QuoteMeta(`UPDATE "DevicePairing" SET paired = true WHERE id = $1`)
	revokeTokensForCPSQL     = regexp.QuoteMeta(`UPDATE "DeviceToken" SET revoked_at = $2 WHERE carepartner_id = $1 AND revoked_at IS NULL`)
)

func TestNormalizeCode(t *testing.T) {
	cases := map[string]string{
		"AB3K9X":      "AB3K9X",
		"ab3k9x":      "AB3K9X",
		"Ab3K9x":      "AB3K9X",
		"  ab3k9x \n": "AB3K9X",
		"   ":         "",
	}
	for typed, want := range cases {
		assert.Equal(t, want, normalizeCode(typed), "%q", typed)
	}
}

func TestVerifyPairingCode_Blank(t *testing.T) {
	_, err := NewDevicePairingService(nil, nil).VerifyPairingCode(context.Background(), "  ", 1, "Grandma")
	assert.EqualError(t, err, "pairing code cannot be empty")
}

func TestGenerateCode_LengthAndCharset(t *testing.T) {
	code, err := generateCode(6)
	require.NoError(t, err)
	assert.Len(t, code, 6)
	for _, ch := range code {
		assert.Contains(t, "ABCDEFGHJKLMNPQRSTUVWXYZ23456789", string(ch))
	}
}

func TestRequestPairingCode_NewTabletIssuesTokenAndLinksPairing(t *testing.T) {
	tokens := &fakeDeviceTokenService{issueTxID: 44, issueTxToken: "secret-tok"}
	svc, mock, now := setupPairingService(t, tokens)

	mock.ExpectBegin()
	mock.ExpectQuery(createCarepartnerSQL).
		WithArgs("Placeholder Name", nil).
		WillReturnRows(sqlmock.NewRows([]string{"id", "timezone"}).AddRow(7, "America/New_York"))
	mock.ExpectExec(createScreenSettingsSQL).
		WithArgs(7).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectQuery(insertPairingUniqueSQL).
		WithArgs(7, sqlmock.AnyArg(), now.Add(10*time.Minute), false, 44).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(101))
	mock.ExpectCommit()

	res, err := svc.RequestPairingCode(context.Background(), "")

	require.NoError(t, err)
	assert.Equal(t, 7, tokens.issueTxCP)
	assert.Equal(t, 7, res.CarepartnerID)
	assert.Len(t, res.PairingCode, 6)
	assert.Equal(t, "secret-tok", res.DeviceToken)
	assert.Equal(t, now.Add(10*time.Minute), res.ExpiresAt)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestRequestPairingCode_RetriesOnCodeCollisionInsideTx(t *testing.T) {
	tokens := &fakeDeviceTokenService{issueTxID: 44, issueTxToken: "secret-tok"}
	svc, mock, now := setupPairingService(t, tokens)

	mock.ExpectBegin()
	mock.ExpectQuery(createCarepartnerSQL).
		WithArgs("Placeholder Name", nil).
		WillReturnRows(sqlmock.NewRows([]string{"id", "timezone"}).AddRow(7, "America/New_York"))
	mock.ExpectExec(createScreenSettingsSQL).
		WithArgs(7).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectQuery(insertPairingUniqueSQL).
		WithArgs(7, sqlmock.AnyArg(), now.Add(10*time.Minute), false, 44).
		WillReturnError(sql.ErrNoRows)
	mock.ExpectQuery(insertPairingUniqueSQL).
		WithArgs(7, sqlmock.AnyArg(), now.Add(10*time.Minute), false, 44).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(102))
	mock.ExpectCommit()

	res, err := svc.RequestPairingCode(context.Background(), "")

	require.NoError(t, err)
	assert.Equal(t, 7, res.CarepartnerID)
	assert.Equal(t, "secret-tok", res.DeviceToken)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestRequestPairingCode_RefreshReusesCarepartnerAndToken(t *testing.T) {
	tokens := &fakeDeviceTokenService{
		findStatus: auth.DeviceTokenStatus{ID: 44, CarepartnerID: 7, Activated: false},
	}
	svc, mock, now := setupPairingService(t, tokens)

	mock.ExpectBegin()
	mock.ExpectQuery(selectCarepartnerForUpd).
		WithArgs(7).
		WillReturnRows(sqlmock.NewRows([]string{"caregiver_id"}).AddRow(nil))
	mock.ExpectQuery(selectPendingTokenForUpd).
		WithArgs(44, 7).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(44))
	mock.ExpectExec(deleteOldPairingsSQL).
		WithArgs(7).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(insertPairingUniqueSQL).
		WithArgs(7, sqlmock.AnyArg(), now.Add(10*time.Minute), false, 44).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(103))
	mock.ExpectCommit()

	res, err := svc.RequestPairingCode(context.Background(), "pending-tok")

	require.NoError(t, err)
	assert.Equal(t, "pending-tok", tokens.findToken)
	assert.Equal(t, 7, res.CarepartnerID)
	assert.Len(t, res.PairingCode, 6)
	assert.Empty(t, res.DeviceToken)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestRequestPairingCode_RefreshRejectsAlreadyPairedAndMissing(t *testing.T) {
	t.Run("activated token returns ErrAlreadyPaired", func(t *testing.T) {
		tokens := &fakeDeviceTokenService{
			findStatus: auth.DeviceTokenStatus{ID: 44, CarepartnerID: 7, Activated: true},
		}
		svc, mock, _ := setupPairingService(t, tokens)

		_, err := svc.RequestPairingCode(context.Background(), "active-tok")
		assert.ErrorIs(t, err, ErrAlreadyPaired)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("token concurrently activated or revoked returns ErrDeviceTokenNotFound", func(t *testing.T) {
		tokens := &fakeDeviceTokenService{
			findStatus: auth.DeviceTokenStatus{ID: 44, CarepartnerID: 7, Activated: false},
		}
		svc, mock, _ := setupPairingService(t, tokens)
		mock.ExpectBegin()
		mock.ExpectQuery(selectCarepartnerForUpd).
			WithArgs(7).
			WillReturnRows(sqlmock.NewRows([]string{"caregiver_id"}).AddRow(nil))
		mock.ExpectQuery(selectPendingTokenForUpd).
			WithArgs(44, 7).
			WillReturnError(sql.ErrNoRows)
		mock.ExpectRollback()

		_, err := svc.RequestPairingCode(context.Background(), "pending-tok")
		assert.ErrorIs(t, err, auth.ErrDeviceTokenNotFound)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("carepartner already has caregiver returns ErrAlreadyPaired", func(t *testing.T) {
		tokens := &fakeDeviceTokenService{
			findStatus: auth.DeviceTokenStatus{ID: 44, CarepartnerID: 7, Activated: false},
		}
		svc, mock, _ := setupPairingService(t, tokens)
		mock.ExpectBegin()
		mock.ExpectQuery(selectCarepartnerForUpd).
			WithArgs(7).
			WillReturnRows(sqlmock.NewRows([]string{"caregiver_id"}).AddRow(3))
		mock.ExpectRollback()

		_, err := svc.RequestPairingCode(context.Background(), "pending-tok")
		assert.ErrorIs(t, err, ErrAlreadyPaired)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("missing carepartner returns ErrCarepartnerNotFound", func(t *testing.T) {
		tokens := &fakeDeviceTokenService{
			findStatus: auth.DeviceTokenStatus{ID: 44, CarepartnerID: 7, Activated: false},
		}
		svc, mock, _ := setupPairingService(t, tokens)
		mock.ExpectBegin()
		mock.ExpectQuery(selectCarepartnerForUpd).
			WithArgs(7).
			WillReturnError(sql.ErrNoRows)
		mock.ExpectRollback()

		_, err := svc.RequestPairingCode(context.Background(), "pending-tok")
		assert.ErrorIs(t, err, ErrCarepartnerNotFound)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestCheckPairingStatusByToken(t *testing.T) {
	tokens := &fakeDeviceTokenService{
		findStatus: auth.DeviceTokenStatus{ID: 44, CarepartnerID: 7, Activated: true},
	}
	svc, _, _ := setupPairingService(t, tokens)

	st, err := svc.CheckPairingStatusByToken(context.Background(), "tok-1")
	require.NoError(t, err)
	assert.Equal(t, "tok-1", tokens.findToken)
	assert.Equal(t, auth.DeviceTokenStatus{ID: 44, CarepartnerID: 7, Activated: true}, st)
}

func TestVerifyPairingCode_ActivatesExactToken(t *testing.T) {
	tokens := &fakeDeviceTokenService{}
	svc, mock, now := setupPairingService(t, tokens)

	mock.ExpectQuery(selectPairingCPUnlocked).
		WithArgs("AB3K9X").
		WillReturnRows(sqlmock.NewRows([]string{"carepartner_id"}).AddRow(7))
	mock.ExpectBegin()
	mock.ExpectQuery(selectCarepartnerForUpd).
		WithArgs(7).
		WillReturnRows(sqlmock.NewRows([]string{"caregiver_id"}).AddRow(nil))
	mock.ExpectQuery(selectPairingForUpdate).
		WithArgs("AB3K9X").
		WillReturnRows(sqlmock.NewRows([]string{"id", "carepartner_id", "pairing_code", "paired", "expires_at", "device_token_id"}).
			AddRow(10, 7, "AB3K9X", false, now.Add(5*time.Minute), 44))
	mock.ExpectExec(updateCarepartnerLinkSQL).
		WithArgs(3, 7, "Grandma").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(markPairingUsedSQL).
		WithArgs(10).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	cpID, err := svc.VerifyPairingCode(context.Background(), "ab3k9x", 3, "Grandma")

	require.NoError(t, err)
	assert.Equal(t, 7, cpID)
	assert.True(t, tokens.activateTxCalled)
	assert.Equal(t, 7, tokens.activateTxCP)
	assert.Equal(t, 44, tokens.activateTxTokenID)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestVerifyPairingCode_RollsBackWhenTokenInvalid(t *testing.T) {
	tokens := &fakeDeviceTokenService{activateTxErr: auth.ErrDeviceTokenNotFound}
	svc, mock, now := setupPairingService(t, tokens)

	mock.ExpectQuery(selectPairingCPUnlocked).
		WithArgs("AB3K9X").
		WillReturnRows(sqlmock.NewRows([]string{"carepartner_id"}).AddRow(7))
	mock.ExpectBegin()
	mock.ExpectQuery(selectCarepartnerForUpd).
		WithArgs(7).
		WillReturnRows(sqlmock.NewRows([]string{"caregiver_id"}).AddRow(nil))
	mock.ExpectQuery(selectPairingForUpdate).
		WithArgs("AB3K9X").
		WillReturnRows(sqlmock.NewRows([]string{"id", "carepartner_id", "pairing_code", "paired", "expires_at", "device_token_id"}).
			AddRow(10, 7, "AB3K9X", false, now.Add(5*time.Minute), 44))
	mock.ExpectExec(updateCarepartnerLinkSQL).
		WithArgs(3, 7, "Grandma").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(markPairingUsedSQL).
		WithArgs(10).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectRollback()

	_, err := svc.VerifyPairingCode(context.Background(), "AB3K9X", 3, "Grandma")

	assert.ErrorIs(t, err, ErrInvalidPairingToken)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestVerifyPairingCode_AlreadyClaimedCarepartnerReturnsAlreadyPaired(t *testing.T) {
	tokens := &fakeDeviceTokenService{}
	svc, mock, now := setupPairingService(t, tokens)

	mock.ExpectQuery(selectPairingCPUnlocked).
		WithArgs("AB3K9X").
		WillReturnRows(sqlmock.NewRows([]string{"carepartner_id"}).AddRow(7))
	mock.ExpectBegin()
	mock.ExpectQuery(selectCarepartnerForUpd).
		WithArgs(7).
		WillReturnRows(sqlmock.NewRows([]string{"caregiver_id"}).AddRow(9))
	mock.ExpectQuery(selectPairingForUpdate).
		WithArgs("AB3K9X").
		WillReturnRows(sqlmock.NewRows([]string{"id", "carepartner_id", "pairing_code", "paired", "expires_at", "device_token_id"}).
			AddRow(10, 7, "AB3K9X", false, now.Add(5*time.Minute), 44))
	mock.ExpectRollback()

	_, err := svc.VerifyPairingCode(context.Background(), "AB3K9X", 3, "Grandma")

	assert.ErrorIs(t, err, ErrAlreadyPaired)
	assert.False(t, tokens.activateTxCalled)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestVerifyPairingCode_AlreadyUsedCodeStillReturnsPairingCodeUsed(t *testing.T) {
	tokens := &fakeDeviceTokenService{}
	svc, mock, now := setupPairingService(t, tokens)

	mock.ExpectQuery(selectPairingCPUnlocked).
		WithArgs("AB3K9X").
		WillReturnRows(sqlmock.NewRows([]string{"carepartner_id"}).AddRow(7))
	mock.ExpectBegin()
	mock.ExpectQuery(selectCarepartnerForUpd).
		WithArgs(7).
		WillReturnRows(sqlmock.NewRows([]string{"caregiver_id"}).AddRow(9))
	mock.ExpectQuery(selectPairingForUpdate).
		WithArgs("AB3K9X").
		WillReturnRows(sqlmock.NewRows([]string{"id", "carepartner_id", "pairing_code", "paired", "expires_at", "device_token_id"}).
			AddRow(10, 7, "AB3K9X", true, now.Add(5*time.Minute), 44))
	mock.ExpectRollback()

	_, err := svc.VerifyPairingCode(context.Background(), "AB3K9X", 3, "Grandma")

	assert.ErrorIs(t, err, ErrPairingCodeUsed)
	assert.False(t, tokens.activateTxCalled)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestVerifyPairingCode_LegacyNullTokenIDRevokesPendingTokens(t *testing.T) {
	tokens := &fakeDeviceTokenService{}
	svc, mock, now := setupPairingService(t, tokens)

	mock.ExpectQuery(selectPairingCPUnlocked).
		WithArgs("AB3K9X").
		WillReturnRows(sqlmock.NewRows([]string{"carepartner_id"}).AddRow(7))
	mock.ExpectBegin()
	mock.ExpectQuery(selectCarepartnerForUpd).
		WithArgs(7).
		WillReturnRows(sqlmock.NewRows([]string{"caregiver_id"}).AddRow(nil))
	mock.ExpectQuery(selectPairingForUpdate).
		WithArgs("AB3K9X").
		WillReturnRows(sqlmock.NewRows([]string{"id", "carepartner_id", "pairing_code", "paired", "expires_at", "device_token_id"}).
			AddRow(10, 7, "AB3K9X", false, now.Add(5*time.Minute), nil))
	mock.ExpectExec(updateCarepartnerLinkSQL).
		WithArgs(3, 7, "Grandma").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(markPairingUsedSQL).
		WithArgs(10).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(revokeTokensForCPSQL).
		WithArgs(7, now).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	cpID, err := svc.VerifyPairingCode(context.Background(), "AB3K9X", 3, "Grandma")

	require.NoError(t, err)
	assert.Equal(t, 7, cpID)
	assert.False(t, tokens.activateTxCalled)
	assert.NoError(t, mock.ExpectationsWereMet())
}
