package video_requests

import (
	ctrl "server/internal/controllers/video_requests"

	"github.com/go-chi/chi/v5"
)

// RegisterVideoRequestRoutes wires VideoRequestController handlers to HTTP routes
func RegisterVideoRequestRoutes(r chi.Router, controller *ctrl.VideoRequestController) {
	r.Route("/api/video-requests", func(r chi.Router) {
		r.Post("/", controller.AskForVideoHandler)       // POST /api/video-requests (staff)
		r.Get("/", controller.ListVideoRequestsHandler)  // GET /api/video-requests?carepartner_id=&status=open
		r.Post("/{id}/done", controller.MarkDoneHandler) // POST /api/video-requests/{id}/done
	})
}
