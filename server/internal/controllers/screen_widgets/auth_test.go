package screen_widgets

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

func TestScreenWidgetController_Authorization(t *testing.T) {
	m := &mockWidgetService{layout: weatherLayout}
	forbiddenCtrl := NewScreenWidgetController(m).WithAccess(stubAccess{err: mw.ErrForbidden})
	cgCtx := context.WithValue(context.Background(), mw.UserIDKey, 3)

	w := httptest.NewRecorder()
	forbiddenCtrl.GetLayoutHandler(w, httptest.NewRequest(http.MethodGet, "/api/screen-layout?carepartner_id=1", nil).WithContext(cgCtx))
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Zero(t, m.gotID)

	w = httptest.NewRecorder()
	forbiddenCtrl.SaveLayoutHandler(w, httptest.NewRequest(http.MethodPut, "/api/screen-layout?carepartner_id=1", strings.NewReader(`{"widgets":[]}`)).WithContext(cgCtx))
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Nil(t, m.saved)

	allowedCtrl := NewScreenWidgetController(m).WithAccess(stubAccess{})
	devCtx := context.WithValue(context.Background(), mw.DeviceCarepartnerIDKey, 1)
	w = httptest.NewRecorder()
	allowedCtrl.SaveLayoutHandler(w, httptest.NewRequest(http.MethodPut, "/api/screen-layout?carepartner_id=1", strings.NewReader(`{"widgets":[]}`)).WithContext(devCtx))
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Nil(t, m.saved)
}
