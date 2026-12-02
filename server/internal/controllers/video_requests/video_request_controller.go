package video_requests

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	model "server/internal/models/video_requests"
	svc "server/internal/services/video_requests"
)

// Error codes returned in the "code" field of error responses
const (
	CodeInvalidRequest = "INVALID_REQUEST"
	CodeInvalidTopic   = "INVALID_TOPIC"
	CodeInvalidFamily  = "INVALID_FAMILY_MEMBER"
	CodeInvalidMessage = "INVALID_MESSAGE"
	CodeNotFound       = "NOT_FOUND"
	CodeInternal       = "INTERNAL_ERROR"
)

// ---- Interface ----
type VideoRequestServiceInterface interface {
	AskForVideo(in svc.CreateInput) (*model.VideoRequest, error)
	ListVideoRequests(carepartnerID int, openOnly bool) ([]model.VideoRequest, error)
	MarkDone(carepartnerID, id int) (*model.VideoRequest, error)
}

// ---- Controller ----
type VideoRequestController struct {
	Service VideoRequestServiceInterface
}

func NewVideoRequestController(s VideoRequestServiceInterface) *VideoRequestController {
	return &VideoRequestController{Service: s}
}

// VideoRequestError is the body of every error response from these endpoints
type VideoRequestError struct {
	Code  string `json:"code"`
	Error string `json:"error"`
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, VideoRequestError{Code: code, Error: msg})
}

func writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, svc.ErrInvalidCarepartner):
		writeError(w, http.StatusBadRequest, CodeInvalidRequest, err.Error())
	case errors.Is(err, svc.ErrInvalidTopic):
		writeError(w, http.StatusBadRequest, CodeInvalidTopic, err.Error())
	case errors.Is(err, svc.ErrInvalidFamilyMember):
		writeError(w, http.StatusBadRequest, CodeInvalidFamily, err.Error())
	case errors.Is(err, svc.ErrInvalidMessage):
		writeError(w, http.StatusBadRequest, CodeInvalidMessage, err.Error())
	case errors.Is(err, svc.ErrNotFound):
		writeError(w, http.StatusNotFound, CodeNotFound, err.Error())
	default:
		// Never expose SQL errors
		writeError(w, http.StatusInternalServerError, CodeInternal, "something went wrong")
	}
}

func decodeBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, CodeInvalidRequest, "invalid request body")
		return false
	}
	return true
}

// AskForVideoRequest is the body of POST /video-requests
type AskForVideoRequest struct {
	CarepartnerID  int     `json:"carepartner_id"`
	Topic          string  `json:"topic"`
	FamilyMemberID *int    `json:"family_member_id"`
	Message        *string `json:"message"`
}

// MarkDoneRequest is the body of POST /video-requests/{id}/done
type MarkDoneRequest struct {
	CarepartnerID int `json:"carepartner_id"`
}

// AskForVideoHandler godoc
// @Summary Ask the caregiver for a video (staff)
// @Description Opens a request the caregiver sees as a notification. topic is a media situation, asking_for_someone or something_else; family_member_id (only with asking_for_someone) and message (up to 500 characters) are optional.
// @Tags video-requests
// @Accept json
// @Produce json
// @Param body body video_requests.AskForVideoRequest true "Carepartner, topic, and optional family member and message"
// @Success 201 {object} video_requests.VideoRequest
// @Failure 400 {object} video_requests.VideoRequestError
// @Failure 500 {object} video_requests.VideoRequestError
// @Router /video-requests [post]
func (c *VideoRequestController) AskForVideoHandler(w http.ResponseWriter, r *http.Request) {
	var req AskForVideoRequest
	if !decodeBody(w, r, &req) {
		return
	}
	request, err := c.Service.AskForVideo(svc.CreateInput{
		CarepartnerID:  req.CarepartnerID,
		Topic:          req.Topic,
		FamilyMemberID: req.FamilyMemberID,
		Message:        req.Message,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, request)
}

// ListVideoRequestsHandler godoc
// @Summary List a carepartner's video requests (caregiver)
// @Description Open requests first, then newest first. status=open lists only open ones.
// @Tags video-requests
// @Produce json
// @Param carepartner_id query int true "Carepartner ID"
// @Param status query string false "open or all (default all)"
// @Success 200 {array} video_requests.VideoRequest
// @Failure 400 {object} video_requests.VideoRequestError
// @Failure 500 {object} video_requests.VideoRequestError
// @Router /video-requests [get]
func (c *VideoRequestController) ListVideoRequestsHandler(w http.ResponseWriter, r *http.Request) {
	carepartnerID, err := strconv.Atoi(r.URL.Query().Get("carepartner_id"))
	if err != nil || carepartnerID <= 0 {
		writeError(w, http.StatusBadRequest, CodeInvalidRequest, svc.ErrInvalidCarepartner.Error())
		return
	}
	var openOnly bool
	switch r.URL.Query().Get("status") {
	case "", "all":
	case "open":
		openOnly = true
	default:
		writeError(w, http.StatusBadRequest, CodeInvalidRequest, "status must be open or all")
		return
	}
	requests, err := c.Service.ListVideoRequests(carepartnerID, openOnly)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, requests)
}

// MarkDoneHandler godoc
// @Summary Mark a video request done (caregiver)
// @Description Marking it again changes nothing.
// @Tags video-requests
// @Accept json
// @Produce json
// @Param id path int true "Video request ID"
// @Param body body video_requests.MarkDoneRequest true "Carepartner"
// @Success 200 {object} video_requests.VideoRequest
// @Failure 400 {object} video_requests.VideoRequestError
// @Failure 404 {object} video_requests.VideoRequestError
// @Failure 500 {object} video_requests.VideoRequestError
// @Router /video-requests/{id}/done [post]
func (c *VideoRequestController) MarkDoneHandler(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(chi.URLParam(r, "id"))
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, CodeNotFound, svc.ErrNotFound.Error())
		return
	}
	var req MarkDoneRequest
	if !decodeBody(w, r, &req) {
		return
	}
	request, err := c.Service.MarkDone(req.CarepartnerID, id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, request)
}
