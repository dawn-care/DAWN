package middleware

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"server/internal/services/auth"
)

// DeviceCarepartnerIDKey holds the authenticated tablet's carepartner ID on request contexts.
const DeviceCarepartnerIDKey contextKey = "deviceCarepartnerID"

// DeviceCarepartnerID returns the authenticated tablet's carepartner ID from ctx, if present.
func DeviceCarepartnerID(ctx context.Context) (int, bool) {
	id, ok := ctx.Value(DeviceCarepartnerIDKey).(int)
	return id, ok && id > 0
}

// AllowsCarepartner reports whether the authenticated caller may access carepartnerID's resources.
// Caregiver sessions are allowed (resource ownership is a separate follow-up), while a device
// token may access only its own paired carepartner.
func AllowsCarepartner(ctx context.Context, carepartnerID int) bool {
	if userID, ok := ctx.Value(UserIDKey).(int); ok && userID > 0 {
		return true
	}
	deviceCP, ok := DeviceCarepartnerID(ctx)
	return ok && deviceCP == carepartnerID
}

// ExtractBearerToken reads a Bearer token from the Authorization header, and optionally from the
// "token" query parameter (needed for browser WebSockets and media element URLs).
func ExtractBearerToken(r *http.Request, allowQueryToken bool) string {
	const prefix = "bearer "
	if header := strings.TrimSpace(r.Header.Get("Authorization")); len(header) >= len(prefix) && strings.EqualFold(header[:len(prefix)], prefix) {
		if token := strings.TrimSpace(header[len(prefix):]); token != "" {
			return token
		}
	}
	if allowQueryToken {
		return strings.TrimSpace(r.URL.Query().Get("token"))
	}
	return ""
}

// RequireDevice authenticates a tablet via Authorization: Bearer <token>.
func RequireDevice(tokens auth.DeviceTokenService) func(http.Handler) http.Handler {
	return requireDevice(tokens, false)
}

// RequireDeviceOrQueryToken authenticates a tablet via Authorization: Bearer <token> or ?token=,
// for endpoints like WebSocket upgrades where browsers cannot set custom headers.
func RequireDeviceOrQueryToken(tokens auth.DeviceTokenService) func(http.Handler) http.Handler {
	return requireDevice(tokens, true)
}

// RequireCaregiverOrDevice allows either a caregiver session cookie or a tablet device token.
func RequireCaregiverOrDevice(sessions auth.SessionService, tokens auth.DeviceTokenService) func(http.Handler) http.Handler {
	return requireCaregiverOrDevice(sessions, tokens, false)
}

// RequireCaregiverOrDeviceWithQueryToken allows either a caregiver session cookie or a device token
// (including ?token= for browser media elements).
func RequireCaregiverOrDeviceWithQueryToken(sessions auth.SessionService, tokens auth.DeviceTokenService) func(http.Handler) http.Handler {
	return requireCaregiverOrDevice(sessions, tokens, true)
}

func requireDevice(tokens auth.DeviceTokenService, allowQueryToken bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			serveWithDeviceToken(w, r, next, tokens, allowQueryToken)
		})
	}
}

func requireCaregiverOrDevice(sessions auth.SessionService, tokens auth.DeviceTokenService, allowQueryToken bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if cookie, err := r.Cookie(SessionCookieName); err == nil {
				session, err := sessions.Validate(r.Context(), cookie.Value)
				if err == nil {
					if session.Refreshed {
						SetSessionCookie(w, cookie.Value, time.Until(session.ExpiresAt))
					}
					ctx := context.WithValue(r.Context(), UserIDKey, session.UserID)
					next.ServeHTTP(w, r.WithContext(ctx))
					return
				}
				if !errors.Is(err, auth.ErrSessionNotFound) && !errors.Is(err, auth.ErrSessionExpired) {
					log.Printf("checking session failed: %v", err)
					http.Error(w, "Internal Server Error", http.StatusInternalServerError)
					return
				}
				ClearSessionCookie(w)
			}

			serveWithDeviceToken(w, r, next, tokens, allowQueryToken)
		})
	}
}

func serveWithDeviceToken(w http.ResponseWriter, r *http.Request, next http.Handler, tokens auth.DeviceTokenService, allowQueryToken bool) {
	token := ExtractBearerToken(r, allowQueryToken)
	if token == "" {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	carepartnerID, err := tokens.Authenticate(r.Context(), token)
	if errors.Is(err, auth.ErrDeviceTokenNotFound) {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	if err != nil {
		log.Printf("checking device token failed: %v", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	if raw := r.URL.Query().Get("carepartner_id"); raw != "" {
		requestedID, err := strconv.Atoi(raw)
		if err != nil || requestedID <= 0 {
			http.Error(w, "invalid carepartner_id", http.StatusBadRequest)
			return
		}
		if requestedID != carepartnerID {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
	}

	ctx := context.WithValue(r.Context(), DeviceCarepartnerIDKey, carepartnerID)
	next.ServeHTTP(w, r.WithContext(ctx))
}
