package video_requests

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	model "server/internal/models/video_requests"
	svc "server/internal/services/video_requests"
)

// mockVideoRequestService implements VideoRequestServiceInterface and records what it was given
type mockVideoRequestService struct {
	err       error
	requests  []model.VideoRequest
	asked     *svc.CreateInput
	listed    *[2]any
	markedFor *[2]int
}

func (m *mockVideoRequestService) AskForVideo(in svc.CreateInput) (*model.VideoRequest, error) {
	m.asked = &in
	if m.err != nil {
		return nil, m.err
	}
	return &model.VideoRequest{ID: 5, CarepartnerID: in.CarepartnerID, Topic: in.Topic, FamilyMemberID: in.FamilyMemberID, Message: in.Message}, nil
}

func (m *mockVideoRequestService) ListVideoRequests(carepartnerID int, openOnly bool) ([]model.VideoRequest, error) {
	m.listed = &[2]any{carepartnerID, openOnly}
	return m.requests, m.err
}

func (m *mockVideoRequestService) MarkDone(carepartnerID, id int) (*model.VideoRequest, error) {
	m.markedFor = &[2]int{carepartnerID, id}
	if m.err != nil {
		return nil, m.err
	}
	return &model.VideoRequest{ID: id, CarepartnerID: carepartnerID}, nil
}

func decodeError(t *testing.T, w *httptest.ResponseRecorder) VideoRequestError {
	var e VideoRequestError
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &e))
	return e
}

func post(path, body string) *http.Request {
	return httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
}

func withID(r *http.Request, id string) *http.Request {
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id)
	return r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, rctx))
}

func TestAskForVideoHandler(t *testing.T) {
	service := &mockVideoRequestService{}
	w := httptest.NewRecorder()
	NewVideoRequestController(service).AskForVideoHandler(w, post("/api/video-requests",
		`{"carepartner_id":1,"topic":"asking_for_someone","family_member_id":4,"message":"Asking for Daniel"}`))

	assert.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	familyMemberID, message := 4, "Asking for Daniel"
	assert.Equal(t, svc.CreateInput{CarepartnerID: 1, Topic: "asking_for_someone", FamilyMemberID: &familyMemberID, Message: &message}, *service.asked)
	assert.Contains(t, w.Body.String(), `"done_at":null`)
}

func TestAskForVideoHandler_OnlyTopic(t *testing.T) {
	service := &mockVideoRequestService{}
	w := httptest.NewRecorder()
	NewVideoRequestController(service).AskForVideoHandler(w, post("/api/video-requests", `{"carepartner_id":1,"topic":"winding_down"}`))

	assert.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, svc.CreateInput{CarepartnerID: 1, Topic: "winding_down"}, *service.asked)
	assert.Contains(t, w.Body.String(), `"message":null`)
}

func TestAskForVideoHandler_Errors(t *testing.T) {
	for _, body := range []string{"", "not json", `{"carepartner_id":1,"topic":"winding_down","extra":1}`} {
		w := httptest.NewRecorder()
		NewVideoRequestController(&mockVideoRequestService{}).AskForVideoHandler(w, post("/api/video-requests", body))
		assert.Equal(t, http.StatusBadRequest, w.Code, body)
		assert.Equal(t, CodeInvalidRequest, decodeError(t, w).Code)
	}

	for err, want := range map[error]struct {
		status int
		code   string
	}{
		svc.ErrInvalidTopic:                     {http.StatusBadRequest, CodeInvalidTopic},
		svc.ErrInvalidFamilyMember:              {http.StatusBadRequest, CodeInvalidFamily},
		svc.ErrInvalidMessage:                   {http.StatusBadRequest, CodeInvalidMessage},
		svc.ErrInvalidCarepartner:               {http.StatusBadRequest, CodeInvalidRequest},
		errors.New("sensitive database detail"): {http.StatusInternalServerError, CodeInternal},
	} {
		w := httptest.NewRecorder()
		NewVideoRequestController(&mockVideoRequestService{err: err}).
			AskForVideoHandler(w, post("/api/video-requests", `{"carepartner_id":1,"topic":"x"}`))
		assert.Equal(t, want.status, w.Code)
		assert.Equal(t, want.code, decodeError(t, w).Code)
		assert.NotContains(t, w.Body.String(), "sensitive")
	}
}

func TestListVideoRequestsHandler(t *testing.T) {
	for query, openOnly := range map[string]bool{"": false, "&status=all": false, "&status=open": true} {
		service := &mockVideoRequestService{requests: []model.VideoRequest{{ID: 5, Topic: "why_here"}}}
		w := httptest.NewRecorder()
		NewVideoRequestController(service).ListVideoRequestsHandler(w,
			httptest.NewRequest(http.MethodGet, "/api/video-requests?carepartner_id=1"+query, nil))

		assert.Equal(t, http.StatusOK, w.Code, query)
		assert.Equal(t, &[2]any{1, openOnly}, service.listed, query)
		assert.Contains(t, w.Body.String(), `"topic":"why_here"`)
	}
}

func TestListVideoRequestsHandler_Errors(t *testing.T) {
	for _, query := range []string{"", "?carepartner_id=0", "?carepartner_id=John", "?carepartner_id=1&status=done"} {
		w := httptest.NewRecorder()
		NewVideoRequestController(&mockVideoRequestService{}).ListVideoRequestsHandler(w,
			httptest.NewRequest(http.MethodGet, "/api/video-requests"+query, nil))
		assert.Equal(t, http.StatusBadRequest, w.Code, query)
		assert.Equal(t, CodeInvalidRequest, decodeError(t, w).Code)
	}

	w := httptest.NewRecorder()
	NewVideoRequestController(&mockVideoRequestService{err: errors.New("sensitive database detail")}).
		ListVideoRequestsHandler(w, httptest.NewRequest(http.MethodGet, "/api/video-requests?carepartner_id=1", nil))
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.NotContains(t, w.Body.String(), "sensitive")
}

func TestMarkDoneHandler(t *testing.T) {
	service := &mockVideoRequestService{}
	w := httptest.NewRecorder()
	NewVideoRequestController(service).MarkDoneHandler(w, withID(post("/api/video-requests/5/done", `{"carepartner_id":1}`), "5"))

	assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, &[2]int{1, 5}, service.markedFor)
}

func TestMarkDoneHandler_Errors(t *testing.T) {
	w := httptest.NewRecorder()
	NewVideoRequestController(&mockVideoRequestService{}).MarkDoneHandler(w, withID(post("/x", `{"carepartner_id":1}`), "abc"))
	assert.Equal(t, http.StatusNotFound, w.Code)

	w = httptest.NewRecorder()
	NewVideoRequestController(&mockVideoRequestService{}).MarkDoneHandler(w, withID(post("/x", `nope`), "5"))
	assert.Equal(t, http.StatusBadRequest, w.Code)

	w = httptest.NewRecorder()
	NewVideoRequestController(&mockVideoRequestService{err: svc.ErrNotFound}).MarkDoneHandler(w, withID(post("/x", `{"carepartner_id":2}`), "5"))
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Equal(t, CodeNotFound, decodeError(t, w).Code)
}
