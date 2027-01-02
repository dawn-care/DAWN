package device_pairing

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"time"

	mw "server/internal/middleware"
	"server/internal/models/user/device_pairing"
	"server/internal/services/auth"
	pairingSvc "server/internal/services/user/device_pairing"

	"github.com/go-chi/chi/v5"
)

const maxPairingBodyBytes = 4096

type DevicePairingServiceInterface interface {
	CreatePairing(p *device_pairing.DevicePairing) error
	GetPairingByID(id int) (*device_pairing.DevicePairing, error)
	GetPairingByCode(code string) (*device_pairing.DevicePairing, error)
	GetAllPairings() ([]device_pairing.DevicePairing, error)
	UpdatePairing(p *device_pairing.DevicePairing) error
	DeletePairing(id int) error
	RequestPairingCode(ctx context.Context, bearerToken string) (*pairingSvc.PairingCodeResult, error)
	CheckPairingStatusByToken(ctx context.Context, bearerToken string) (auth.DeviceTokenStatus, error)
	GeneratePairingCode(carepartnerID int) (*device_pairing.DevicePairing, error)
	VerifyPairingCode(ctx context.Context, code string, caregiverID int, carepartnerName string) (int, error)
	IsDevicePaired(carepartnerID int) (bool, error)
}

type DevicePairingController struct {
	Service DevicePairingServiceInterface
}

func NewDevicePairingController(service DevicePairingServiceInterface) *DevicePairingController {
	return &DevicePairingController{Service: service}
}

//
// Helpers
//

func writeJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func extractIDFromParam(r *http.Request, name string) (int, error) {
	raw := chi.URLParam(r, name)

	id, err := strconv.Atoi(raw)
	if err != nil || id <= 0 {
		return 0, errors.New("invalid ID")
	}

	return id, nil
}

//
// CREATE
//

func (cc *DevicePairingController) CreatePairing(w http.ResponseWriter, r *http.Request) {

	defer r.Body.Close()

	var p device_pairing.DevicePairing

	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if err := cc.Service.CreatePairing(&p); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusCreated, p)
}

//
// READ
//

func (cc *DevicePairingController) GetPairingByID(w http.ResponseWriter, r *http.Request) {

	id, err := extractIDFromParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid ID")
		return
	}

	p, err := cc.Service.GetPairingByID(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if p == nil {
		writeError(w, http.StatusNotFound, "pairing not found")
		return
	}

	writeJSON(w, http.StatusOK, p)
}

func (cc *DevicePairingController) GetPairingByCode(w http.ResponseWriter, r *http.Request) {

	code := chi.URLParam(r, "code")

	if code == "" {
		writeError(w, http.StatusBadRequest, "invalid pairing code")
		return
	}

	p, err := cc.Service.GetPairingByCode(code)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if p == nil {
		writeError(w, http.StatusNotFound, "pairing not found")
		return
	}

	writeJSON(w, http.StatusOK, p)
}

func (cc *DevicePairingController) GetAllPairings(w http.ResponseWriter, r *http.Request) {

	list, err := cc.Service.GetAllPairings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, list)
}

//
// DELETE
//

func (cc *DevicePairingController) DeletePairing(w http.ResponseWriter, r *http.Request) {

	id, err := extractIDFromParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid ID")
		return
	}

	err = cc.Service.DeletePairing(id)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"message": "pairing deleted successfully",
	})
}

//
// Generate pairing code
//

func (cc *DevicePairingController) GeneratePairingCode(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")

	type request struct {
		CarepartnerID int `json:"carepartner_id"`
	}

	var req request
	if r.Body != nil {
		r.Body = http.MaxBytesReader(w, r.Body, maxPairingBodyBytes)
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
	}

	bearer := mw.ExtractBearerToken(r, false)
	if bearer != "" || req.CarepartnerID <= 0 {
		res, err := cc.Service.RequestPairingCode(r.Context(), bearer)
		if err != nil {
			switch {
			case errors.Is(err, auth.ErrDeviceTokenNotFound):
				writeError(w, http.StatusUnauthorized, "invalid device token")
			case errors.Is(err, pairingSvc.ErrAlreadyPaired):
				writeError(w, http.StatusConflict, err.Error())
			case errors.Is(err, pairingSvc.ErrCarepartnerNotFound):
				writeError(w, http.StatusNotFound, err.Error())
			default:
				log.Printf("request pairing code failed: %v", err)
				writeError(w, http.StatusInternalServerError, "internal server error")
			}
			return
		}

		expiresIn := max(0, int(time.Until(res.ExpiresAt).Seconds()))
		response := map[string]interface{}{
			"ok":             true,
			"carepartner_id": res.CarepartnerID,
			"pairing_code":   res.PairingCode,
			"expires_in_sec": expiresIn,
		}
		if res.DeviceToken != "" {
			response["device_token"] = res.DeviceToken
		}
		writeJSON(w, http.StatusOK, response)
		return
	}

	// TODO: remove legacy carepartner_id fallback once all tablets use device tokens.
	pairing, err := cc.Service.GeneratePairingCode(req.CarepartnerID)
	if err != nil {
		log.Printf("generate legacy pairing code failed: %v", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	expiresIn := max(0, int(time.Until(pairing.ExpiresAt).Seconds()))
	response := map[string]interface{}{
		"ok":             true,
		"carepartner_id": pairing.CarepartnerID,
		"pairing_code":   pairing.PairingCode,
		"expires_in_sec": expiresIn,
	}

	writeJSON(w, http.StatusOK, response)
}

//
// Verify pairing code
//

func (cc *DevicePairingController) VerifyPairingCode(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	type request struct {
		Code            string `json:"code"`
		CaregiverID     int    `json:"caregiver_id"`
		CarepartnerName string `json:"carepartner_name"`
	}

	var req request
	if r.Body != nil {
		r.Body = http.MaxBytesReader(w, r.Body, maxPairingBodyBytes)
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	// Prefer the authenticated session's caregiver ID; fall back to request body until PR 5.
	caregiverID := req.CaregiverID
	if sessionUserID, ok := mw.UserID(r.Context()); ok {
		caregiverID = sessionUserID
	}

	carepartnerID, err := cc.Service.VerifyPairingCode(r.Context(), req.Code, caregiverID, req.CarepartnerName)
	if err != nil {
		switch {
		case errors.Is(err, pairingSvc.ErrPairingCodeEmpty),
			errors.Is(err, pairingSvc.ErrInvalidCaregiverID),
			errors.Is(err, pairingSvc.ErrPairingCodeNotFound),
			errors.Is(err, pairingSvc.ErrPairingCodeUsed),
			errors.Is(err, pairingSvc.ErrPairingCodeExpired),
			errors.Is(err, pairingSvc.ErrInvalidPairingToken):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, pairingSvc.ErrAlreadyPaired):
			writeError(w, http.StatusConflict, err.Error())
		default:
			log.Printf("verify pairing code failed: %v", err)
			writeError(w, http.StatusInternalServerError, "internal server error")
		}
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":             true,
		"carepartner_id": carepartnerID,
	})
}

//
// Check if a device is paired
//

func (cc *DevicePairingController) IsDevicePaired(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	if r.Body != nil {
		r.Body = http.MaxBytesReader(w, r.Body, maxPairingBodyBytes)
	}

	if bearer := mw.ExtractBearerToken(r, false); bearer != "" {
		status, err := cc.Service.CheckPairingStatusByToken(r.Context(), bearer)
		if err != nil {
			if errors.Is(err, auth.ErrDeviceTokenNotFound) {
				writeError(w, http.StatusUnauthorized, "invalid device token")
				return
			}
			log.Printf("check pairing status failed: %v", err)
			writeError(w, http.StatusInternalServerError, "internal server error")
			return
		}

		writeJSON(w, http.StatusOK, map[string]interface{}{
			"ok":             true,
			"paired":         status.Activated,
			"carepartner_id": status.CarepartnerID,
		})
		return
	}

	// TODO(PR 5): require device token once all tablets use device tokens.
	type request struct {
		CarepartnerID int `json:"carepartner_id"`
	}

	var req request
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	paired, err := cc.Service.IsDevicePaired(req.CarepartnerID)
	if err != nil {
		log.Printf("check legacy pairing status failed: %v", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":     true,
		"paired": paired,
	})
}
