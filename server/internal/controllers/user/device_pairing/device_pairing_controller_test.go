package device_pairing

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	mw "server/internal/middleware"
	"server/internal/models/user/device_pairing"
	"server/internal/services/auth"
	pairingSvc "server/internal/services/user/device_pairing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type mockPairingService struct {
	requestPairingCodeFunc        func(ctx context.Context, bearerToken string) (*pairingSvc.PairingCodeResult, error)
	checkPairingStatusByTokenFunc func(ctx context.Context, bearerToken string) (auth.DeviceTokenStatus, error)
	generatePairingCodeFunc       func(carepartnerID int) (*device_pairing.DevicePairing, error)
	verifyPairingCodeFunc         func(ctx context.Context, code string, caregiverID int, carepartnerName string) (int, error)
	isDevicePairedFunc            func(carepartnerID int) (bool, error)
}

func (m *mockPairingService) CreatePairing(*device_pairing.DevicePairing) error { return nil }
func (m *mockPairingService) GetPairingByID(int) (*device_pairing.DevicePairing, error) {
	return nil, nil
}
func (m *mockPairingService) GetPairingByCode(string) (*device_pairing.DevicePairing, error) {
	return nil, nil
}
func (m *mockPairingService) GetAllPairings() ([]device_pairing.DevicePairing, error) {
	return nil, nil
}
func (m *mockPairingService) UpdatePairing(*device_pairing.DevicePairing) error { return nil }
func (m *mockPairingService) DeletePairing(int) error                           { return nil }
func (m *mockPairingService) RequestPairingCode(ctx context.Context, bearerToken string) (*pairingSvc.PairingCodeResult, error) {
	return m.requestPairingCodeFunc(ctx, bearerToken)
}
func (m *mockPairingService) CheckPairingStatusByToken(ctx context.Context, bearerToken string) (auth.DeviceTokenStatus, error) {
	return m.checkPairingStatusByTokenFunc(ctx, bearerToken)
}
func (m *mockPairingService) GeneratePairingCode(carepartnerID int) (*device_pairing.DevicePairing, error) {
	return m.generatePairingCodeFunc(carepartnerID)
}
func (m *mockPairingService) VerifyPairingCode(ctx context.Context, code string, caregiverID int, carepartnerName string) (int, error) {
	return m.verifyPairingCodeFunc(ctx, code, caregiverID, carepartnerName)
}
func (m *mockPairingService) IsDevicePaired(carepartnerID int) (bool, error) {
	return m.isDevicePairedFunc(carepartnerID)
}

func TestGeneratePairingCode(t *testing.T) {
	t.Run("empty body issues new carepartner and device token", func(t *testing.T) {
		svc := &mockPairingService{
			requestPairingCodeFunc: func(_ context.Context, bearer string) (*pairingSvc.PairingCodeResult, error) {
				assert.Empty(t, bearer)
				return &pairingSvc.PairingCodeResult{
					CarepartnerID: 7,
					PairingCode:   "AB3K9X",
					ExpiresAt:     time.Now().Add(10 * time.Minute),
					DeviceToken:   "new-secret-token",
				}, nil
			},
		}
		req := httptest.NewRequest(http.MethodPost, "/api/users/device-pairing/code", bytes.NewBufferString(`{}`))
		w := httptest.NewRecorder()
		NewDevicePairingController(svc).GeneratePairingCode(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		assert.Equal(t, "no-cache", w.Header().Get("Pragma"))
		var resp map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		assert.Equal(t, true, resp["ok"])
		assert.Equal(t, float64(7), resp["carepartner_id"])
		assert.Equal(t, "AB3K9X", resp["pairing_code"])
		assert.Equal(t, "new-secret-token", resp["device_token"])
	})

	t.Run("bearer token refreshes code without emitting new token", func(t *testing.T) {
		svc := &mockPairingService{
			requestPairingCodeFunc: func(_ context.Context, bearer string) (*pairingSvc.PairingCodeResult, error) {
				assert.Equal(t, "pending-tok", bearer)
				return &pairingSvc.PairingCodeResult{
					CarepartnerID: 7,
					PairingCode:   "ZX9Q2W",
					ExpiresAt:     time.Now().Add(10 * time.Minute),
				}, nil
			},
		}
		req := httptest.NewRequest(http.MethodPost, "/api/users/device-pairing/code", nil)
		req.Header.Set("Authorization", "Bearer pending-tok")
		w := httptest.NewRecorder()
		NewDevicePairingController(svc).GeneratePairingCode(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		assert.Equal(t, "no-cache", w.Header().Get("Pragma"))
		var resp map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		assert.Equal(t, "ZX9Q2W", resp["pairing_code"])
		_, hasToken := resp["device_token"]
		assert.False(t, hasToken)
	})

	t.Run("maps device-token pairing errors to status codes", func(t *testing.T) {
		cases := []struct {
			err    error
			status int
		}{
			{auth.ErrDeviceTokenNotFound, http.StatusUnauthorized},
			{pairingSvc.ErrAlreadyPaired, http.StatusConflict},
			{pairingSvc.ErrCarepartnerNotFound, http.StatusNotFound},
		}
		for _, tc := range cases {
			svc := &mockPairingService{
				requestPairingCodeFunc: func(context.Context, string) (*pairingSvc.PairingCodeResult, error) {
					return nil, tc.err
				},
			}
			req := httptest.NewRequest(http.MethodPost, "/api/users/device-pairing/code", bytes.NewBufferString(`{}`))
			req.Header.Set("Authorization", "Bearer bad-tok")
			w := httptest.NewRecorder()
			NewDevicePairingController(svc).GeneratePairingCode(w, req)
			assert.Equal(t, tc.status, w.Code)
		}
	})

	t.Run("legacy carepartner_id fallback without bearer token", func(t *testing.T) {
		svc := &mockPairingService{
			generatePairingCodeFunc: func(carepartnerID int) (*device_pairing.DevicePairing, error) {
				assert.Equal(t, 12, carepartnerID)
				return &device_pairing.DevicePairing{
					CarepartnerID: 12,
					PairingCode:   "LEG123",
					ExpiresAt:     time.Now().Add(10 * time.Minute),
				}, nil
			},
		}
		req := httptest.NewRequest(http.MethodPost, "/api/users/device-pairing/code", bytes.NewBufferString(`{"carepartner_id":12}`))
		w := httptest.NewRecorder()
		NewDevicePairingController(svc).GeneratePairingCode(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		assert.Equal(t, "no-cache", w.Header().Get("Pragma"))
		var resp map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		assert.Equal(t, float64(12), resp["carepartner_id"])
		assert.Equal(t, "LEG123", resp["pairing_code"])
	})
}

func TestIsDevicePaired(t *testing.T) {
	t.Run("bearer token returns activation status", func(t *testing.T) {
		svc := &mockPairingService{
			checkPairingStatusByTokenFunc: func(_ context.Context, bearer string) (auth.DeviceTokenStatus, error) {
				assert.Equal(t, "tok-abc", bearer)
				return auth.DeviceTokenStatus{ID: 5, CarepartnerID: 7, Activated: true}, nil
			},
		}
		req := httptest.NewRequest(http.MethodPost, "/api/users/device-pairing/status", nil)
		req.Header.Set("Authorization", "Bearer tok-abc")
		w := httptest.NewRecorder()
		NewDevicePairingController(svc).IsDevicePaired(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		var resp map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		assert.Equal(t, true, resp["paired"])
		assert.Equal(t, float64(7), resp["carepartner_id"])
	})

	t.Run("unknown bearer token returns 401", func(t *testing.T) {
		svc := &mockPairingService{
			checkPairingStatusByTokenFunc: func(context.Context, string) (auth.DeviceTokenStatus, error) {
				return auth.DeviceTokenStatus{}, auth.ErrDeviceTokenNotFound
			},
		}
		req := httptest.NewRequest(http.MethodPost, "/api/users/device-pairing/status", nil)
		req.Header.Set("Authorization", "Bearer unknown")
		w := httptest.NewRecorder()
		NewDevicePairingController(svc).IsDevicePaired(w, req)
		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("legacy carepartner_id fallback without bearer token", func(t *testing.T) {
		svc := &mockPairingService{
			isDevicePairedFunc: func(carepartnerID int) (bool, error) {
				assert.Equal(t, 12, carepartnerID)
				return false, nil
			},
		}
		req := httptest.NewRequest(http.MethodPost, "/api/users/device-pairing/status", bytes.NewBufferString(`{"carepartner_id":12}`))
		w := httptest.NewRecorder()
		NewDevicePairingController(svc).IsDevicePaired(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		var resp map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		assert.Equal(t, false, resp["paired"])
	})
}

func TestVerifyPairingCode_PrefersSessionUserID(t *testing.T) {
	var gotCaregiver int
	svc := &mockPairingService{
		verifyPairingCodeFunc: func(_ context.Context, code string, caregiverID int, name string) (int, error) {
			assert.Equal(t, "AB3K9X", code)
			assert.Equal(t, "Grandma", name)
			gotCaregiver = caregiverID
			return 7, nil
		},
	}

	req := httptest.NewRequest(http.MethodPost, "/api/users/device-pairing/verify",
		bytes.NewBufferString(`{"code":"AB3K9X","caregiver_id":999,"carepartner_name":"Grandma"}`))
	req = req.WithContext(context.WithValue(req.Context(), mw.UserIDKey, 3))
	w := httptest.NewRecorder()
	NewDevicePairingController(svc).VerifyPairingCode(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, 3, gotCaregiver)
}

func TestVerifyPairingCode_ErrorMapping(t *testing.T) {
	cases := []struct {
		name     string
		err      error
		wantCode int
		wantMsg  string
	}{
		{"not found", pairingSvc.ErrPairingCodeNotFound, http.StatusBadRequest, "pairing code not found"},
		{"already paired", pairingSvc.ErrAlreadyPaired, http.StatusConflict, "device is already paired"},
		{"db error redacted", errors.New("pq: secret sql detail"), http.StatusInternalServerError, "internal server error"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := &mockPairingService{
				verifyPairingCodeFunc: func(context.Context, string, int, string) (int, error) {
					return 0, tc.err
				},
			}
			req := httptest.NewRequest(http.MethodPost, "/api/users/device-pairing/verify",
				bytes.NewBufferString(`{"code":"AB3K9X","caregiver_id":1}`))
			w := httptest.NewRecorder()
			NewDevicePairingController(svc).VerifyPairingCode(w, req)

			assert.Equal(t, tc.wantCode, w.Code)
			assert.Contains(t, w.Body.String(), tc.wantMsg)
			assert.NotContains(t, w.Body.String(), "secret sql detail")
		})
	}
}

func TestPairingController_RedactsDBErrorsAndLimitsBody(t *testing.T) {
	oversized := `{"pad":"` + strings.Repeat("a", 5000) + `"}`
	ctrl := NewDevicePairingController(&mockPairingService{
		requestPairingCodeFunc: func(context.Context, string) (*pairingSvc.PairingCodeResult, error) {
			return nil, errors.New("pq: leaked")
		},
		checkPairingStatusByTokenFunc: func(context.Context, string) (auth.DeviceTokenStatus, error) {
			return auth.DeviceTokenStatus{}, errors.New("pq: leaked")
		},
	})

	w := httptest.NewRecorder()
	ctrl.GeneratePairingCode(w, httptest.NewRequest(http.MethodPost, "/api/users/device-pairing/code", bytes.NewBufferString(oversized)))
	assert.Equal(t, http.StatusBadRequest, w.Code)

	w = httptest.NewRecorder()
	ctrl.VerifyPairingCode(w, httptest.NewRequest(http.MethodPost, "/api/users/device-pairing/verify", bytes.NewBufferString(oversized)))
	assert.Equal(t, http.StatusBadRequest, w.Code)

	w = httptest.NewRecorder()
	ctrl.IsDevicePaired(w, httptest.NewRequest(http.MethodPost, "/api/users/device-pairing/status", bytes.NewBufferString(oversized)))
	assert.Equal(t, http.StatusBadRequest, w.Code)

	w = httptest.NewRecorder()
	ctrl.GeneratePairingCode(w, httptest.NewRequest(http.MethodPost, "/api/users/device-pairing/code", bytes.NewBufferString(`{}`)))
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.Contains(t, w.Body.String(), "internal server error")
	assert.NotContains(t, w.Body.String(), "leaked")

	req := httptest.NewRequest(http.MethodPost, "/api/users/device-pairing/status", nil)
	req.Header.Set("Authorization", "Bearer tok")
	w = httptest.NewRecorder()
	ctrl.IsDevicePaired(w, req)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.Contains(t, w.Body.String(), "internal server error")
	assert.NotContains(t, w.Body.String(), "leaked")
}
