package realtime_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	ctrl "server/internal/controllers/realtime"
	mw "server/internal/middleware"
	routes "server/internal/routes/realtime"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"
)

type stubAccess struct{ err error }

func (s stubAccess) AuthorizeCarepartner(context.Context, int) error { return s.err }

func TestRealtimeController_Authorization(t *testing.T) {
	h := &fakeHub{connected: true}
	rForbidden := chi.NewRouter()
	routes.RegisterRealtimeRoutes(rForbidden, ctrl.NewRealtimeController(&mockPlaybacks{}, mockCarepartners{3: true}, h, nil).WithAccess(stubAccess{err: mw.ErrForbidden}))

	cgCtx := context.WithValue(context.Background(), mw.UserIDKey, 9)
	req := httptest.NewRequest(http.MethodGet, "/api/realtime/carepartners/3/connection", nil).WithContext(cgCtx)
	w := httptest.NewRecorder()
	rForbidden.ServeHTTP(w, req)
	require.Equal(t, http.StatusForbidden, w.Code)

	req = httptest.NewRequest(http.MethodPost, "/api/realtime/carepartners/3/refresh", nil).WithContext(cgCtx)
	w = httptest.NewRecorder()
	rForbidden.ServeHTTP(w, req)
	require.Equal(t, http.StatusForbidden, w.Code)
	require.Empty(t, h.sent)

	// Device token cannot call refresh, and cannot connect with a mismatched ?carepartner_id=.
	rAllowed := chi.NewRouter()
	routes.RegisterRealtimeRoutes(rAllowed, ctrl.NewRealtimeController(&mockPlaybacks{}, mockCarepartners{3: true}, h, nil).WithAccess(stubAccess{}))
	devCtx := context.WithValue(context.Background(), mw.DeviceCarepartnerIDKey, 3)

	req = httptest.NewRequest(http.MethodPost, "/api/realtime/carepartners/3/refresh", nil).WithContext(devCtx)
	w = httptest.NewRecorder()
	rAllowed.ServeHTTP(w, req)
	require.Equal(t, http.StatusForbidden, w.Code)
	require.Empty(t, h.sent)

	req = httptest.NewRequest(http.MethodGet, "/api/realtime/tablet?carepartner_id=9", nil).WithContext(devCtx)
	w = httptest.NewRecorder()
	rAllowed.ServeHTTP(w, req)
	require.Equal(t, http.StatusForbidden, w.Code)

	req = httptest.NewRequest(http.MethodGet, "/api/realtime/tablet?carepartner_id=abc", nil).WithContext(devCtx)
	w = httptest.NewRecorder()
	rAllowed.ServeHTTP(w, req)
	require.Equal(t, http.StatusBadRequest, w.Code)
}
