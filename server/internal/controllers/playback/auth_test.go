package playback_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	controller "server/internal/controllers/playback"
	mw "server/internal/middleware"
	routes "server/internal/routes/playback"
	service "server/internal/services/playback"
)

type stubAccess struct{ err error }

func (s stubAccess) AuthorizeCarepartner(context.Context, int) error { return s.err }

func TestPlaybackController_Authorization(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()

	r := chi.NewRouter()
	routes.RegisterPlaybackRoutes(r, controller.NewPlaybackController(service.NewPlaybackService(db), noopNotifier{}).WithAccess(stubAccess{err: mw.ErrForbidden}))
	expiry := time.Now().UTC().Add(time.Hour).Format(time.RFC3339)

	cgCtx := context.WithValue(context.Background(), mw.UserIDKey, 3)
	for _, tc := range []struct {
		method, path, body string
	}{
		{http.MethodPost, "/api/playbacks", `{"carepartner_id":2,"media_id":3,"source":"tap","expires_at":"` + expiry + `"}`},
		{http.MethodPatch, "/api/playbacks/1/status", `{"carepartner_id":2,"status":"acknowledged"}`},
		{http.MethodGet, "/api/playbacks?carepartner_id=2", ""},
		{http.MethodGet, "/api/playbacks/1?carepartner_id=2", ""},
		{http.MethodPost, "/api/playbacks/1/rating", `{"carepartner_id":2,"rating":"helped"}`},
		{http.MethodPost, "/api/playbacks/play", `{"carepartner_id":2,"media_id":3}`},
		{http.MethodPost, "/api/playbacks/1/stop", `{"carepartner_id":2}`},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)).WithContext(cgCtx)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, http.StatusForbidden, w.Code, tc.method+" "+tc.path)
	}

	// Caregiver-only endpoints reject a device token even when AuthorizeCarepartner returns nil.
	rAllowed := chi.NewRouter()
	routes.RegisterPlaybackRoutes(rAllowed, controller.NewPlaybackController(service.NewPlaybackService(db), noopNotifier{}).WithAccess(stubAccess{}))
	devCtx := context.WithValue(context.Background(), mw.DeviceCarepartnerIDKey, 2)
	for _, tc := range []struct {
		method, path, body string
	}{
		{http.MethodGet, "/api/playbacks?carepartner_id=2", ""},
		{http.MethodGet, "/api/playbacks/1?carepartner_id=2", ""},
		{http.MethodPost, "/api/playbacks/1/rating", `{"carepartner_id":2,"rating":"helped"}`},
		{http.MethodPost, "/api/playbacks/1/stop", `{"carepartner_id":2}`},
		{http.MethodPost, "/api/playbacks/1/rating", `{"carepartner_id":0,"rating":"helped"}`},
		{http.MethodPost, "/api/playbacks/1/stop", `{"carepartner_id":0}`},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)).WithContext(devCtx)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		rAllowed.ServeHTTP(w, req)
		require.Equal(t, http.StatusForbidden, w.Code, tc.method+" "+tc.path)
	}
	require.NoError(t, mock.ExpectationsWereMet())
}
