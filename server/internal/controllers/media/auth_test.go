package media

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	mw "server/internal/middleware"
	models "server/internal/models/media"

	"github.com/stretchr/testify/assert"
)

type stubAccess struct{ err error }

func (s stubAccess) AuthorizeCarepartner(context.Context, int) error { return s.err }

type trackingOpenFileMediaService struct {
	*mockMediaService
	openFileCalled bool
}

func (t *trackingOpenFileMediaService) OpenFile(ctx context.Context, id int) (*models.Media, io.ReadSeekCloser, error) {
	t.openFileCalled = true
	return t.mockMediaService.OpenFile(ctx, id)
}

func TestMediaController_Authorization(t *testing.T) {
	item := &models.Media{ID: 10, CarepartnerID: 7, MimeType: "image/png"}
	m := &mockMediaService{media: item, file: []byte("png")}
	forbiddenCtrl := NewMediaController(m).WithAccess(stubAccess{err: mw.ErrForbidden})
	cgCtx := context.WithValue(context.Background(), mw.UserIDKey, 3)

	t.Run("list/get/file forbidden", func(t *testing.T) {
		w := httptest.NewRecorder()
		forbiddenCtrl.ListMediaHandler(w, httptest.NewRequest(http.MethodGet, "/api/media?carepartner_id=7", nil).WithContext(cgCtx))
		assert.Equal(t, http.StatusForbidden, w.Code)
		assert.Nil(t, m.filter)

		w = httptest.NewRecorder()
		forbiddenCtrl.GetMediaHandler(w, withID(httptest.NewRequest(http.MethodGet, "/api/media/10", nil).WithContext(cgCtx), "10"))
		assert.Equal(t, http.StatusForbidden, w.Code)

		tracker := &trackingOpenFileMediaService{mockMediaService: m}
		w = httptest.NewRecorder()
		NewMediaController(tracker).WithAccess(stubAccess{err: mw.ErrForbidden}).
			GetMediaFileHandler(w, withID(httptest.NewRequest(http.MethodGet, "/api/media/10/file", nil).WithContext(cgCtx), "10"))
		assert.Equal(t, http.StatusForbidden, w.Code)
		assert.False(t, tracker.openFileCalled, "OpenFile must not be called when access is denied")
	})

	t.Run("upload forbidden before service call", func(t *testing.T) {
		var buf bytes.Buffer
		writer := multipart.NewWriter(&buf)
		_ = writer.WriteField("carepartner_id", "7")
		_ = writer.WriteField("kind", "photo")
		_ = writer.Close()
		req := httptest.NewRequest(http.MethodPost, "/api/media", &buf).WithContext(cgCtx)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		w := httptest.NewRecorder()
		forbiddenCtrl.UploadMediaHandler(w, req)
		assert.Equal(t, http.StatusForbidden, w.Code)
		assert.Nil(t, m.uploaded)
	})

	t.Run("rename/tags/delete check owner before mutating", func(t *testing.T) {
		w := httptest.NewRecorder()
		forbiddenCtrl.RenameMediaHandler(w, withID(httptest.NewRequest(http.MethodPatch, "/api/media/10", strings.NewReader(`{"display_name":"New"}`)).WithContext(cgCtx), "10"))
		assert.Equal(t, http.StatusForbidden, w.Code)
		assert.Empty(t, m.renamed)

		w = httptest.NewRecorder()
		forbiddenCtrl.SetMediaTagsHandler(w, withID(httptest.NewRequest(http.MethodPut, "/api/media/10/tags", strings.NewReader(`{"situations":[],"family_member_ids":[]}`)).WithContext(cgCtx), "10"))
		assert.Equal(t, http.StatusForbidden, w.Code)
		assert.Nil(t, m.tagged)

		w = httptest.NewRecorder()
		forbiddenCtrl.DeleteMediaHandler(w, withID(httptest.NewRequest(http.MethodDelete, "/api/media/10", nil).WithContext(cgCtx), "10"))
		assert.Equal(t, http.StatusForbidden, w.Code)
		assert.Zero(t, m.deleted)
	})

	t.Run("device token rejected on delete even when owner check passes", func(t *testing.T) {
		allowedCtrl := NewMediaController(m).WithAccess(stubAccess{})
		devCtx := context.WithValue(context.Background(), mw.DeviceCarepartnerIDKey, 7)
		w := httptest.NewRecorder()
		allowedCtrl.DeleteMediaHandler(w, withID(httptest.NewRequest(http.MethodDelete, "/api/media/10", nil).WithContext(devCtx), "10"))
		assert.Equal(t, http.StatusForbidden, w.Code)
		assert.Zero(t, m.deleted)
	})
}
