package middleware

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"server/internal/services/auth"
)

// DeviceCarepartnerIDKey holds the authenticated tablet's carepartner ID on request contexts.
const DeviceCarepartnerIDKey contextKey = "deviceCarepartnerID"

// UserID returns the authenticated caregiver's ID from ctx, if present.
func UserID(ctx context.Context) (int, bool) {
	id, ok := ctx.Value(UserIDKey).(int)
	return id, ok && id > 0
}

// DeviceCarepartnerID returns the authenticated tablet's carepartner ID from ctx, if present.
func DeviceCarepartnerID(ctx context.Context) (int, bool) {
	id, ok := ctx.Value(DeviceCarepartnerIDKey).(int)
	return id, ok && id > 0
}

// AllowsCarepartner reports whether the authenticated caller may access carepartnerID's
// resources: a caregiver must own the carepartner (ownerCaregiverID > 0 && userID == ownerCaregiverID),
// and a tablet must match its token's paired carepartner (deviceCP == carepartnerID).
func AllowsCarepartner(ctx context.Context, carepartnerID, ownerCaregiverID int) bool {
	if carepartnerID <= 0 {
		return false
	}
	if userID, ok := UserID(ctx); ok {
		return ownerCaregiverID > 0 && userID == ownerCaregiverID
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
			// Check an explicit device token before ambient cookies so a localhost caregiver
			// cookie never shadows a tablet's Bearer token during local development.
			if token := ExtractBearerToken(r, allowQueryToken); token != "" {
				authenticateDeviceToken(w, r, next, tokens, token)
				return
			}

			if cookie, err := r.Cookie(SessionCookieName); err == nil {
				if cookie.Value == "" {
					ClearSessionCookie(w)
					http.Error(w, "Unauthorized", http.StatusUnauthorized)
					return
				}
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

			http.Error(w, "Unauthorized", http.StatusUnauthorized)
		})
	}
}

func serveWithDeviceToken(w http.ResponseWriter, r *http.Request, next http.Handler, tokens auth.DeviceTokenService, allowQueryToken bool) {
	token := ExtractBearerToken(r, allowQueryToken)
	if token == "" {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	authenticateDeviceToken(w, r, next, tokens, token)
}

func authenticateDeviceToken(w http.ResponseWriter, r *http.Request, next http.Handler, tokens auth.DeviceTokenService, token string) {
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

	ctx := context.WithValue(r.Context(), DeviceCarepartnerIDKey, carepartnerID)
	next.ServeHTTP(w, r.WithContext(ctx))
}
