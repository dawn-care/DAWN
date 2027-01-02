package auth

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupDeviceTokenService(t *testing.T) (*deviceTokenService, sqlmock.Sqlmock) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("failed to open sqlmock database: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	svc := NewDeviceTokenService(db)
	svc.now = func() time.Time { return testNow }
	return svc, mock
}

const (
	insertDeviceToken    = `INSERT INTO "DeviceToken" (carepartner_id, token_hash, created_at) VALUES ($1, $2, $3) RETURNING id`
	selectPendingToken   = `SELECT id FROM "DeviceToken" WHERE id = $1 AND carepartner_id = $2 AND activated_at IS NULL AND revoked_at IS NULL FOR UPDATE`
	revokeOtherTokens    = `UPDATE "DeviceToken" SET revoked_at = $2 WHERE carepartner_id = $1 AND id <> $3 AND revoked_at IS NULL`
	activateTokenByID    = `UPDATE "DeviceToken" SET activated_at = $2, last_seen_at = $2 WHERE id = $1`
	selectActiveToken    = `SELECT carepartner_id, last_seen_at FROM "DeviceToken" WHERE token_hash = $1 AND activated_at IS NOT NULL AND revoked_at IS NULL`
	touchDeviceToken     = `UPDATE "DeviceToken" SET last_seen_at = $2 WHERE token_hash = $1 AND activated_at IS NOT NULL AND revoked_at IS NULL`
	selectUnrevokedToken = `SELECT id, carepartner_id, activated_at IS NOT NULL FROM "DeviceToken" WHERE token_hash = $1 AND revoked_at IS NULL`
	revokeAllForCP       = `UPDATE "DeviceToken" SET revoked_at = $2 WHERE carepartner_id = $1 AND revoked_at IS NULL`
)

func deviceTokenRow(carepartnerID int, lastSeenAt sql.NullTime) *sqlmock.Rows {
	return sqlmock.NewRows([]string{"carepartner_id", "last_seen_at"}).AddRow(carepartnerID, lastSeenAt)
}

func TestGenerateDeviceToken_IsRandomAndLongEnough(t *testing.T) {
	a, err := generateDeviceToken()
	require.NoError(t, err)
	b, err := generateDeviceToken()
	require.NoError(t, err)
	assert.NotEqual(t, a, b)
	assert.GreaterOrEqual(t, len(a), 43)
	assert.NotContains(t, a, "=")
}

func TestDeviceTokenIssue_StoresOnlyHash(t *testing.T) {
	svc, mock := setupDeviceTokenService(t)
	stored := &captureArg{}
	mock.ExpectQuery(exactly(insertDeviceToken)).
		WithArgs(12, stored, testNow).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(42))

	id, token, err := svc.Issue(context.Background(), 12)

	require.NoError(t, err)
	assert.Equal(t, 42, id)
	assert.NotEmpty(t, token)
	assert.Equal(t, hashToken(token), stored.value)
	assert.NotEqual(t, token, stored.value)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestDeviceTokenIssue_InvalidCarepartnerID(t *testing.T) {
	svc, mock := setupDeviceTokenService(t)

	id, token, err := svc.Issue(context.Background(), 0)

	assert.Error(t, err)
	assert.Zero(t, id)
	assert.Empty(t, token)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestDeviceTokenIssue_DBError(t *testing.T) {
	svc, mock := setupDeviceTokenService(t)
	mock.ExpectQuery(exactly(insertDeviceToken)).WillReturnError(errors.New("db down"))

	id, token, err := svc.Issue(context.Background(), 12)

	assert.Error(t, err)
	assert.Zero(t, id)
	assert.Empty(t, token)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestDeviceTokenActivate_RevokesOthersAndActivatesExactToken(t *testing.T) {
	svc, mock := setupDeviceTokenService(t)

	mock.ExpectBegin()
	mock.ExpectQuery(exactly(selectPendingToken)).
		WithArgs(42, 12).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(42))
	mock.ExpectExec(exactly(revokeOtherTokens)).
		WithArgs(12, testNow, 42).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(exactly(activateTokenByID)).
		WithArgs(42, testNow).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	err := svc.Activate(context.Background(), 12, 42)

	require.NoError(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestDeviceTokenActivate_MissingOrMismatchedPendingTokenDoesNotRevokeOthers(t *testing.T) {
	svc, mock := setupDeviceTokenService(t)

	mock.ExpectBegin()
	mock.ExpectQuery(exactly(selectPendingToken)).
		WithArgs(42, 12).
		WillReturnError(sql.ErrNoRows)
	mock.ExpectRollback()

	err := svc.Activate(context.Background(), 12, 42)

	assert.ErrorIs(t, err, ErrDeviceTokenNotFound)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestDeviceTokenActivate_InvalidIDs(t *testing.T) {
	svc, mock := setupDeviceTokenService(t)

	assert.Error(t, svc.Activate(context.Background(), 0, 42))
	assert.Error(t, svc.Activate(context.Background(), 12, -1))
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestDeviceTokenActivate_RollsBackOnError(t *testing.T) {
	svc, mock := setupDeviceTokenService(t)

	mock.ExpectBegin()
	mock.ExpectQuery(exactly(selectPendingToken)).
		WithArgs(42, 12).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(42))
	mock.ExpectExec(exactly(revokeOtherTokens)).
		WithArgs(12, testNow, 42).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(exactly(activateTokenByID)).
		WithArgs(42, testNow).
		WillReturnError(errors.New("db down"))
	mock.ExpectRollback()

	err := svc.Activate(context.Background(), 12, 42)

	assert.Error(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestDeviceTokenAuthenticate_EmptyToken(t *testing.T) {
	svc, mock := setupDeviceTokenService(t)

	cpID, err := svc.Authenticate(context.Background(), "")

	assert.ErrorIs(t, err, ErrDeviceTokenNotFound)
	assert.Zero(t, cpID)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestDeviceTokenAuthenticate_RecentlySeenSkipsTouch(t *testing.T) {
	svc, mock := setupDeviceTokenService(t)

	mock.ExpectQuery(exactly(selectActiveToken)).
		WithArgs(hashToken("secret-token")).
		WillReturnRows(deviceTokenRow(7, sql.NullTime{Time: testNow.Add(-24*time.Hour + time.Minute), Valid: true}))

	cpID, err := svc.Authenticate(context.Background(), "secret-token")

	require.NoError(t, err)
	assert.Equal(t, 7, cpID)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestDeviceTokenAuthenticate_TouchesWhenNullOrStale(t *testing.T) {
	cases := []struct {
		name     string
		lastSeen sql.NullTime
	}{
		{"null last_seen_at", sql.NullTime{}},
		{"seen 24h ago", sql.NullTime{Time: testNow.Add(-24 * time.Hour), Valid: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, mock := setupDeviceTokenService(t)
			mock.ExpectQuery(exactly(selectActiveToken)).
				WithArgs(hashToken("secret-token")).
				WillReturnRows(deviceTokenRow(7, tc.lastSeen))
			mock.ExpectExec(exactly(touchDeviceToken)).
				WithArgs(hashToken("secret-token"), testNow).
				WillReturnResult(sqlmock.NewResult(0, 1))

			cpID, err := svc.Authenticate(context.Background(), "secret-token")

			require.NoError(t, err)
			assert.Equal(t, 7, cpID)
			assert.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestDeviceTokenAuthenticate_TouchErrorDoesNotFailAuth(t *testing.T) {
	svc, mock := setupDeviceTokenService(t)

	mock.ExpectQuery(exactly(selectActiveToken)).
		WithArgs(hashToken("secret-token")).
		WillReturnRows(deviceTokenRow(7, sql.NullTime{Time: testNow.Add(-days(2)), Valid: true}))
	mock.ExpectExec(exactly(touchDeviceToken)).
		WillReturnError(errors.New("db hiccup"))

	cpID, err := svc.Authenticate(context.Background(), "secret-token")

	require.NoError(t, err)
	assert.Equal(t, 7, cpID)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestDeviceTokenAuthenticate_RevokedDuringTouchReturnsNotFound(t *testing.T) {
	svc, mock := setupDeviceTokenService(t)

	mock.ExpectQuery(exactly(selectActiveToken)).
		WithArgs(hashToken("secret-token")).
		WillReturnRows(deviceTokenRow(7, sql.NullTime{Time: testNow.Add(-days(2)), Valid: true}))
	mock.ExpectExec(exactly(touchDeviceToken)).
		WithArgs(hashToken("secret-token"), testNow).
		WillReturnResult(sqlmock.NewResult(0, 0))

	cpID, err := svc.Authenticate(context.Background(), "secret-token")

	assert.ErrorIs(t, err, ErrDeviceTokenNotFound)
	assert.Zero(t, cpID)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestDeviceTokenAuthenticate_NotFoundAndDBError(t *testing.T) {
	svc, mock := setupDeviceTokenService(t)

	mock.ExpectQuery(exactly(selectActiveToken)).WillReturnError(sql.ErrNoRows)
	_, err := svc.Authenticate(context.Background(), "missing")
	assert.ErrorIs(t, err, ErrDeviceTokenNotFound)

	mock.ExpectQuery(exactly(selectActiveToken)).WillReturnError(errors.New("db down"))
	_, err = svc.Authenticate(context.Background(), "token")
	assert.Error(t, err)
	assert.NotErrorIs(t, err, ErrDeviceTokenNotFound)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestDeviceTokenFindByToken(t *testing.T) {
	svc, mock := setupDeviceTokenService(t)

	_, err := svc.FindByToken(context.Background(), "")
	assert.ErrorIs(t, err, ErrDeviceTokenNotFound)

	mock.ExpectQuery(exactly(selectUnrevokedToken)).
		WithArgs(hashToken("pending-tok")).
		WillReturnRows(sqlmock.NewRows([]string{"id", "carepartner_id", "activated"}).AddRow(101, 9, false))
	st, err := svc.FindByToken(context.Background(), "pending-tok")
	require.NoError(t, err)
	assert.Equal(t, DeviceTokenStatus{ID: 101, CarepartnerID: 9, Activated: false}, st)

	mock.ExpectQuery(exactly(selectUnrevokedToken)).
		WithArgs(hashToken("active-tok")).
		WillReturnRows(sqlmock.NewRows([]string{"id", "carepartner_id", "activated"}).AddRow(102, 9, true))
	st, err = svc.FindByToken(context.Background(), "active-tok")
	require.NoError(t, err)
	assert.Equal(t, DeviceTokenStatus{ID: 102, CarepartnerID: 9, Activated: true}, st)

	mock.ExpectQuery(exactly(selectUnrevokedToken)).WillReturnError(sql.ErrNoRows)
	_, err = svc.FindByToken(context.Background(), "revoked-tok")
	assert.ErrorIs(t, err, ErrDeviceTokenNotFound)

	mock.ExpectQuery(exactly(selectUnrevokedToken)).WillReturnError(errors.New("db down"))
	_, err = svc.FindByToken(context.Background(), "err-tok")
	assert.Error(t, err)
	assert.NotErrorIs(t, err, ErrDeviceTokenNotFound)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestDeviceTokenRevokeForCarepartner(t *testing.T) {
	svc, mock := setupDeviceTokenService(t)

	assert.Error(t, svc.RevokeForCarepartner(context.Background(), 0))

	mock.ExpectExec(exactly(revokeAllForCP)).
		WithArgs(12, testNow).
		WillReturnResult(sqlmock.NewResult(0, 2))
	require.NoError(t, svc.RevokeForCarepartner(context.Background(), 12))

	mock.ExpectExec(exactly(revokeAllForCP)).WillReturnError(errors.New("db down"))
	assert.Error(t, svc.RevokeForCarepartner(context.Background(), 12))
	assert.NoError(t, mock.ExpectationsWereMet())
}
