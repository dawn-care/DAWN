package scheduled_items

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	mw "server/internal/middleware"
	model "server/internal/models/scheduled_items"

	"github.com/stretchr/testify/assert"
)

type stubAccess struct{ err error }

func (s stubAccess) AuthorizeCarepartner(context.Context, int) error { return s.err }

func TestScheduledItemController_Authorization(t *testing.T) {
	item := &model.ScheduledItem{ID: 5, CarepartnerID: 7}
	m := &mockItemService{item: item}
	forbiddenCtrl := NewScheduledItemController(m).WithAccess(stubAccess{err: mw.ErrForbidden})
	cgCtx := context.WithValue(context.Background(), mw.UserIDKey, 3)

	w := httptest.NewRecorder()
	forbiddenCtrl.CreateItemHandler(w, httptest.NewRequest(http.MethodPost, "/api/scheduled-items", strings.NewReader(`{"carepartner_id":7,"media_id":1}`)).WithContext(cgCtx))
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Nil(t, m.input)

	w = httptest.NewRecorder()
	forbiddenCtrl.ListItemsHandler(w, httptest.NewRequest(http.MethodGet, "/api/scheduled-items?carepartner_id=7", nil).WithContext(cgCtx))
	assert.Equal(t, http.StatusForbidden, w.Code)

	w = httptest.NewRecorder()
	forbiddenCtrl.CalendarHandler(w, httptest.NewRequest(http.MethodGet, "/api/calendar?carepartner_id=7&from=2026-10-01&to=2026-10-07", nil).WithContext(cgCtx))
	assert.Equal(t, http.StatusForbidden, w.Code)

	w = httptest.NewRecorder()
	forbiddenCtrl.GetItemHandler(w, withID(httptest.NewRequest(http.MethodGet, "/api/scheduled-items/5", nil).WithContext(cgCtx), "5"))
	assert.Equal(t, http.StatusForbidden, w.Code)

	w = httptest.NewRecorder()
	forbiddenCtrl.UpdateItemHandler(w, withID(httptest.NewRequest(http.MethodPut, "/api/scheduled-items/5", strings.NewReader(`{"carepartner_id":7,"media_id":1}`)).WithContext(cgCtx), "5"))
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Nil(t, m.input)

	w = httptest.NewRecorder()
	forbiddenCtrl.DeleteItemHandler(w, withID(httptest.NewRequest(http.MethodDelete, "/api/scheduled-items/5?scope=series", nil).WithContext(cgCtx), "5"))
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Empty(t, m.scope)

	allowedCtrl := NewScheduledItemController(m).WithAccess(stubAccess{})
	devCtx := context.WithValue(context.Background(), mw.DeviceCarepartnerIDKey, 7)
	w = httptest.NewRecorder()
	allowedCtrl.DeleteItemHandler(w, withID(httptest.NewRequest(http.MethodDelete, "/api/scheduled-items/5?scope=series", nil).WithContext(devCtx), "5"))
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Empty(t, m.scope)
}
