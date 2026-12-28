package screen

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	mw "server/internal/middleware"
	svc "server/internal/services/screen"

	"github.com/stretchr/testify/assert"
)

type stubAccess struct{ err error }

func (s stubAccess) AuthorizeCarepartner(context.Context, int) error { return s.err }

func TestGetScreenHandler_Authorization(t *testing.T) {
	m := &mockScreenService{screen: &svc.Screen{CarepartnerID: 1}}
	ctrl := NewScreenController(m).WithAccess(stubAccess{err: mw.ErrForbidden})

	req := httptest.NewRequest(http.MethodGet, "/api/screen?carepartner_id=1", nil).
		WithContext(context.WithValue(context.Background(), mw.DeviceCarepartnerIDKey, 2))
	w := httptest.NewRecorder()
	ctrl.GetScreenHandler(w, req)
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Zero(t, m.gotID)

	allowed := NewScreenController(m).WithAccess(stubAccess{})
	req = httptest.NewRequest(http.MethodGet, "/api/screen?carepartner_id=1", nil).
		WithContext(context.WithValue(context.Background(), mw.DeviceCarepartnerIDKey, 1))
	w = httptest.NewRecorder()
	allowed.GetScreenHandler(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, 1, m.gotID)
}
