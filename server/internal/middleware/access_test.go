package middleware

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupAuthorizer(t *testing.T) (*CarepartnerAuthorizer, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	return NewCarepartnerAuthorizer(db), mock
}

var selectCarepartnerOwnerSQL = regexp.QuoteMeta(`SELECT caregiver_id FROM "Carepartner" WHERE id = $1`)

func TestCarepartnerAuthorizer_DeviceTokenSkipsDB(t *testing.T) {
	authz, mock := setupAuthorizer(t)
	ctx := context.WithValue(context.Background(), DeviceCarepartnerIDKey, 7)

	assert.NoError(t, authz.AuthorizeCarepartner(ctx, 7))
	assert.ErrorIs(t, authz.AuthorizeCarepartner(ctx, 8), ErrForbidden)
	assert.ErrorIs(t, authz.AuthorizeCarepartner(ctx, 0), ErrForbidden)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestCarepartnerAuthorizer_CaregiverOwnership(t *testing.T) {
	t.Run("owning caregiver allowed", func(t *testing.T) {
		authz, mock := setupAuthorizer(t)
		ctx := context.WithValue(context.Background(), UserIDKey, 3)
		mock.ExpectQuery(selectCarepartnerOwnerSQL).
			WithArgs(7).
			WillReturnRows(sqlmock.NewRows([]string{"caregiver_id"}).AddRow(3))

		assert.NoError(t, authz.AuthorizeCarepartner(ctx, 7))
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("non-owning caregiver forbidden", func(t *testing.T) {
		authz, mock := setupAuthorizer(t)
		ctx := context.WithValue(context.Background(), UserIDKey, 3)
		mock.ExpectQuery(selectCarepartnerOwnerSQL).
			WithArgs(7).
			WillReturnRows(sqlmock.NewRows([]string{"caregiver_id"}).AddRow(9))

		assert.ErrorIs(t, authz.AuthorizeCarepartner(ctx, 7), ErrForbidden)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("unpaired carepartner forbidden", func(t *testing.T) {
		authz, mock := setupAuthorizer(t)
		ctx := context.WithValue(context.Background(), UserIDKey, 3)
		mock.ExpectQuery(selectCarepartnerOwnerSQL).
			WithArgs(7).
			WillReturnRows(sqlmock.NewRows([]string{"caregiver_id"}).AddRow(nil))

		assert.ErrorIs(t, authz.AuthorizeCarepartner(ctx, 7), ErrForbidden)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("missing carepartner forbidden", func(t *testing.T) {
		authz, mock := setupAuthorizer(t)
		ctx := context.WithValue(context.Background(), UserIDKey, 3)
		mock.ExpectQuery(selectCarepartnerOwnerSQL).
			WithArgs(7).
			WillReturnError(sql.ErrNoRows)

		assert.ErrorIs(t, authz.AuthorizeCarepartner(ctx, 7), ErrForbidden)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("db error propagated", func(t *testing.T) {
		authz, mock := setupAuthorizer(t)
		ctx := context.WithValue(context.Background(), UserIDKey, 3)
		dbErr := errors.New("db down")
		mock.ExpectQuery(selectCarepartnerOwnerSQL).
			WithArgs(7).
			WillReturnError(dbErr)

		assert.ErrorIs(t, authz.AuthorizeCarepartner(ctx, 7), dbErr)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestCarepartnerAuthorizer_UnauthenticatedAndInvalidID(t *testing.T) {
	authz, mock := setupAuthorizer(t)

	assert.ErrorIs(t, authz.AuthorizeCarepartner(context.Background(), 7), ErrForbidden)
	assert.ErrorIs(t, authz.AuthorizeCarepartner(context.Background(), -1), ErrForbidden)
	assert.NoError(t, mock.ExpectationsWereMet())
}

type fakeCarepartnerAccess struct {
	err   error
	gotID int
}

func (f *fakeCarepartnerAccess) AuthorizeCarepartner(_ context.Context, carepartnerID int) error {
	f.gotID = carepartnerID
	return f.err
}

func TestCheckCarepartnerAccess(t *testing.T) {
	t.Run("nil access or unauthenticated allows during transition", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		w := httptest.NewRecorder()
		assert.True(t, CheckCarepartnerAccess(w, r, nil, 5))

		access := &fakeCarepartnerAccess{err: ErrForbidden}
		assert.True(t, CheckCarepartnerAccess(w, r, access, 5))
		assert.Zero(t, access.gotID)
	})

	t.Run("forbidden writes 403", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r = r.WithContext(context.WithValue(r.Context(), UserIDKey, 1))
		w := httptest.NewRecorder()
		access := &fakeCarepartnerAccess{err: ErrForbidden}

		assert.False(t, CheckCarepartnerAccess(w, r, access, 5))
		assert.Equal(t, 5, access.gotID)
		assert.Equal(t, http.StatusForbidden, w.Code)
	})

	t.Run("unexpected error writes 500", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r = r.WithContext(context.WithValue(r.Context(), UserIDKey, 1))
		w := httptest.NewRecorder()
		access := &fakeCarepartnerAccess{err: errors.New("boom")}

		assert.False(t, CheckCarepartnerAccess(w, r, access, 5))
		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})

	t.Run("allowed returns true", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r = r.WithContext(context.WithValue(r.Context(), DeviceCarepartnerIDKey, 5))
		w := httptest.NewRecorder()
		access := &fakeCarepartnerAccess{}

		assert.True(t, CheckCarepartnerAccess(w, r, access, 5))
		assert.Equal(t, http.StatusOK, w.Code)
	})
}

func TestCheckCaregiverCarepartnerAccess_RejectsDeviceToken(t *testing.T) {
	r := httptest.NewRequest(http.MethodPut, "/", nil)
	r = r.WithContext(context.WithValue(r.Context(), DeviceCarepartnerIDKey, 5))
	w := httptest.NewRecorder()
	access := &fakeCarepartnerAccess{}

	assert.False(t, CheckCaregiverCarepartnerAccess(w, r, access, 5))
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Zero(t, access.gotID)
}

func TestCheckCaregiverSelf(t *testing.T) {
	cases := []struct {
		name   string
		ctx    context.Context
		target int
		wantOK bool
		status int
	}{
		{"matching caregiver", context.WithValue(context.Background(), UserIDKey, 4), 4, true, http.StatusOK},
		{"other caregiver", context.WithValue(context.Background(), UserIDKey, 4), 9, false, http.StatusForbidden},
		{"invalid target", context.WithValue(context.Background(), UserIDKey, 4), 0, false, http.StatusForbidden},
		{"device token", context.WithValue(context.Background(), DeviceCarepartnerIDKey, 4), 4, false, http.StatusForbidden},
		{"unauthenticated during transition", context.Background(), 4, true, http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(tc.ctx)
			w := httptest.NewRecorder()
			assert.Equal(t, tc.wantOK, CheckCaregiverSelf(w, r, tc.target))
			assert.Equal(t, tc.status, w.Code)
		})
	}
}
