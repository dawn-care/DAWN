package family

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

func TestFamilyController_Authorization(t *testing.T) {
	svc := &mockFamilyService{}
	forbiddenCtrl := NewFamilyController(svc).WithAccess(stubAccess{err: mw.ErrForbidden})
	cgCtx := context.WithValue(context.Background(), mw.UserIDKey, 3)

	w := httptest.NewRecorder()
	forbiddenCtrl.ListFamilyMembersHandler(w, httptest.NewRequest(http.MethodGet, "/api/family-members?carepartner_id=1", nil).WithContext(cgCtx))
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Zero(t, svc.listed)

	w = httptest.NewRecorder()
	forbiddenCtrl.CreateFamilyMemberHandler(w, httptest.NewRequest(http.MethodPost, "/api/family-members", strings.NewReader(`{"carepartner_id":1,"name":"Elena"}`)).WithContext(cgCtx))
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Nil(t, svc.created)

	allowedCtrl := NewFamilyController(svc).WithAccess(stubAccess{})
	devCtx := context.WithValue(context.Background(), mw.DeviceCarepartnerIDKey, 1)
	w = httptest.NewRecorder()
	allowedCtrl.ListFamilyMembersHandler(w, httptest.NewRequest(http.MethodGet, "/api/family-members?carepartner_id=1", nil).WithContext(devCtx))
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Zero(t, svc.listed)

	w = httptest.NewRecorder()
	allowedCtrl.CreateFamilyMemberHandler(w, httptest.NewRequest(http.MethodPost, "/api/family-members", strings.NewReader(`{"carepartner_id":0,"name":"Elena"}`)).WithContext(devCtx))
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Nil(t, svc.created)
}
