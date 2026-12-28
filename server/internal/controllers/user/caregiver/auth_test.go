package caregiver

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	mw "server/internal/middleware"
	caregiverModel "server/internal/models/user/caregiver"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
)

func TestCaregiverController_SelfAuthorization(t *testing.T) {
	called := false
	svc := &mockCaregiverService{
		GetCaregiverByIDFunc: func(id int) (*caregiverModel.Caregiver, error) {
			called = true
			return &caregiverModel.Caregiver{ID: id}, nil
		},
		GetCarepartnersByCaregiverIDFunc: func(id int) ([]caregiverModel.Caregiver, error) {
			called = true
			return []caregiverModel.Caregiver{}, nil
		},
		UpdateCaregiverFunc: func(cg *caregiverModel.Caregiver) error {
			called = true
			return nil
		},
		DeleteCaregiverFunc: func(id int) error {
			called = true
			return nil
		},
	}
	ctrl := NewCaregiverController(svc)
	r := chi.NewRouter()
	r.Get("/caregivers/{id}", ctrl.GetCaregiverByID)
	r.Get("/caregivers/{id}/carepartners", ctrl.GetCarepartnersByCaregiverID)
	r.Put("/caregivers", ctrl.UpdateCaregiver)
	r.Delete("/caregivers/{id}", ctrl.DeleteCaregiver)

	cases := []struct {
		name   string
		method string
		path   string
		body   string
		ctx    context.Context
		want   int
	}{
		{"get self allowed", http.MethodGet, "/caregivers/3", "", context.WithValue(context.Background(), mw.UserIDKey, 3), http.StatusOK},
		{"get other forbidden", http.MethodGet, "/caregivers/4", "", context.WithValue(context.Background(), mw.UserIDKey, 3), http.StatusForbidden},
		{"get device forbidden", http.MethodGet, "/caregivers/3", "", context.WithValue(context.Background(), mw.DeviceCarepartnerIDKey, 3), http.StatusForbidden},
		{"carepartners other forbidden", http.MethodGet, "/caregivers/4/carepartners", "", context.WithValue(context.Background(), mw.UserIDKey, 3), http.StatusForbidden},
		{"update other forbidden", http.MethodPut, "/caregivers", `{"id":4,"name":"Other"}`, context.WithValue(context.Background(), mw.UserIDKey, 3), http.StatusForbidden},
		{"update self allowed", http.MethodPut, "/caregivers", `{"id":3,"name":"Self"}`, context.WithValue(context.Background(), mw.UserIDKey, 3), http.StatusOK},
		{"delete other forbidden", http.MethodDelete, "/caregivers/4", "", context.WithValue(context.Background(), mw.UserIDKey, 3), http.StatusForbidden},
		{"delete device forbidden", http.MethodDelete, "/caregivers/3", "", context.WithValue(context.Background(), mw.DeviceCarepartnerIDKey, 3), http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			called = false
			req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body)).WithContext(tc.ctx)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			assert.Equal(t, tc.want, w.Code)
			if tc.want == http.StatusForbidden {
				assert.False(t, called, "service must not be called on 403")
			} else {
				assert.True(t, called)
			}
		})
	}
}
