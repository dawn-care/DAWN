package carepartner

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	mw "server/internal/middleware"
	model "server/internal/models/user/carepartner"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubCarepartnerAccess struct{ err error }

func (s stubCarepartnerAccess) AuthorizeCarepartner(context.Context, int) error { return s.err }

func TestCarepartnerController_Authorization(t *testing.T) {
	called := false
	svc := &mockCarepartnerService{
		GetCarepartnerByIDFunc: func(id int) (*model.Carepartner, error) {
			called = true
			return &model.Carepartner{ID: id, Name: "Ray", CaregiverID: 3}, nil
		},
		GetAllCarepartnersFunc: func() ([]model.Carepartner, error) {
			called = true
			return []model.Carepartner{
				{ID: 1, Name: "Mine", CaregiverID: 3},
				{ID: 2, Name: "Theirs", CaregiverID: 9},
			}, nil
		},
		UpdateCarepartnerFunc: func(c *model.Carepartner) error { called = true; return nil },
		DeleteCarepartnerFunc: func(id int) error { called = true; return nil },
	}
	r := chi.NewRouter()
	ctrl := NewCarepartnerController(svc).WithAccess(stubCarepartnerAccess{err: mw.ErrForbidden})
	r.Get("/carepartners/{id}", ctrl.GetCarepartnerByID)
	r.Get("/carepartners", ctrl.GetAllCarepartners)
	r.Put("/carepartners", ctrl.UpdateCarepartner)
	r.Delete("/carepartners/{id}", ctrl.DeleteCarepartner)

	t.Run("get/update/delete forbidden does not touch service", func(t *testing.T) {
		ctx := context.WithValue(context.Background(), mw.UserIDKey, 3)
		for _, tc := range []struct {
			method, path, body string
		}{
			{http.MethodGet, "/carepartners/5", ""},
			{http.MethodPut, "/carepartners", `{"id":5,"name":"New"}`},
			{http.MethodDelete, "/carepartners/5", ""},
		} {
			called = false
			req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body)).WithContext(ctx)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			assert.Equal(t, http.StatusForbidden, w.Code)
			assert.False(t, called)
		}
	})

	t.Run("update/delete reject device token", func(t *testing.T) {
		allowed := NewCarepartnerController(svc).WithAccess(stubCarepartnerAccess{})
		ctx := context.WithValue(context.Background(), mw.DeviceCarepartnerIDKey, 5)
		called = false
		w := httptest.NewRecorder()
		allowed.UpdateCarepartner(w, httptest.NewRequest(http.MethodPut, "/carepartners", bytes.NewBufferString(`{"id":5,"name":"X"}`)).WithContext(ctx))
		assert.Equal(t, http.StatusForbidden, w.Code)
		assert.False(t, called)
	})

	t.Run("list filters to authenticated caregiver and rejects device", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/carepartners", nil).
			WithContext(context.WithValue(context.Background(), mw.UserIDKey, 3))
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code)
		var resp []CarepartnerResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		require.Len(t, resp, 1)
		assert.Equal(t, 1, resp[0].ID)

		req = httptest.NewRequest(http.MethodGet, "/carepartners", nil).
			WithContext(context.WithValue(context.Background(), mw.DeviceCarepartnerIDKey, 1))
		w = httptest.NewRecorder()
		r.ServeHTTP(w, req)
		assert.Equal(t, http.StatusForbidden, w.Code)
	})
}
