package screen_settings

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	mw "server/internal/middleware"

	"github.com/stretchr/testify/assert"
)

type stubAccess struct{ err error }

func (s stubAccess) AuthorizeCarepartner(context.Context, int) error { return s.err }

func TestScreenSettingsController_Authorization(t *testing.T) {
	m := &mockScreenSettingsService{settings: defaults}

	forbiddenCtrl := NewScreenSettingsController(m).WithAccess(stubAccess{err: mw.ErrForbidden})
	cgCtx := context.WithValue(context.Background(), mw.UserIDKey, 3)

	w := httptest.NewRecorder()
	forbiddenCtrl.GetScreenSettingsHandler(w, httptest.NewRequest(http.MethodGet, "/api/screen-settings?carepartner_id=1", nil).WithContext(cgCtx))
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Zero(t, m.gotID)

	w = httptest.NewRecorder()
	forbiddenCtrl.UpdateScreenSettingsHandler(w, httptest.NewRequest(http.MethodPut, "/api/screen-settings?carepartner_id=1", strings.NewReader(`{"wake_time":"07:00","bed_time":"21:00"}`)).WithContext(cgCtx))
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.False(t, m.updateCalled)

	// Device tokens are rejected even when AuthorizeCarepartner would allow them.
	allowedCtrl := NewScreenSettingsController(m).WithAccess(stubAccess{})
	devCtx := context.WithValue(context.Background(), mw.DeviceCarepartnerIDKey, 1)
	w = httptest.NewRecorder()
	allowedCtrl.GetScreenSettingsHandler(w, httptest.NewRequest(http.MethodGet, "/api/screen-settings?carepartner_id=1", nil).WithContext(devCtx))
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Zero(t, m.gotID)
}
