package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"server/internal/services/auth"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

/* -------------------------------------------------------
   SETUP
------------------------------------------------------- */

type fakeDeviceTokens struct {
	carepartnerID int
	err           error
	authenticated []string
}

func (f *fakeDeviceTokens) Issue(context.Context, int) (string, error) {
	return "", errors.New("not used by the middleware")
}

func (f *fakeDeviceTokens) IssueTx(context.Context, auth.DBTX, int) (string, error) {
	return "", errors.New("not used by the middleware")
}

func (f *fakeDeviceTokens) Activate(context.Context, int) error {
	return errors.New("not used by the middleware")
}

func (f *fakeDeviceTokens) ActivateTx(context.Context, auth.DBTX, int) error {
	return errors.New("not used by the middleware")
}

func (f *fakeDeviceTokens) Authenticate(_ context.Context, token string) (int, error) {
	f.authenticated = append(f.authenticated, token)
	return f.carepartnerID, f.err
}

func (f *fakeDeviceTokens) FindByToken(context.Context, string) (auth.DeviceTokenStatus, error) {
	return auth.DeviceTokenStatus{}, errors.New("not used by the middleware")
}

func (f *fakeDeviceTokens) RevokeForCarepartner(context.Context, int) error {
	return errors.New("not used by the middleware")
}

func serveMiddleware(mw func(http.Handler) http.Handler, target, authHeader string, cookie *http.Cookie) (w *httptest.ResponseRecorder, reached bool, userID, deviceCP any) {
	protected := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		userID = r.Context().Value(UserIDKey)
		deviceCP = r.Context().Value(DeviceCarepartnerIDKey)
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodGet, target, nil)
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	w = httptest.NewRecorder()
	protected.ServeHTTP(w, req)
	return w, reached, userID, deviceCP
}

/* -------------------------------------------------------
   HELPERS
------------------------------------------------------- */

func TestExtractBearerToken(t *testing.T) {
	cases := []struct {
		name            string
		header          string
		target          string
		allowQueryToken bool
		want            string
	}{
		{"standard bearer", "Bearer tok-123", "/api/screen", false, "tok-123"},
		{"case-insensitive scheme", "bearer   tok-123  ", "/api/screen", false, "tok-123"},
		{"non-bearer ignored", "Basic abc", "/api/screen", false, ""},
		{"empty bearer ignored", "Bearer   ", "/api/screen?token=q", true, "q"},
		{"query rejected when disabled", "", "/api/screen?token=q-tok", false, ""},
		{"query accepted when enabled", "", "/api/screen?token=q-tok", true, "q-tok"},
		{"header takes precedence over query", "Bearer hdr-tok", "/api/screen?token=q-tok", true, "hdr-tok"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.target, nil)
			if tc.header != "" {
				req.Header.Set("Authorization", tc.header)
			}
			assert.Equal(t, tc.want, ExtractBearerToken(req, tc.allowQueryToken))
		})
	}
}

func TestAllowsCarepartner(t *testing.T) {
	assert.False(t, AllowsCarepartner(context.Background(), 5))

	cgCtx := context.WithValue(context.Background(), UserIDKey, 3)
	assert.True(t, AllowsCarepartner(cgCtx, 5))
	assert.True(t, AllowsCarepartner(cgCtx, 99))

	devCtx := context.WithValue(context.Background(), DeviceCarepartnerIDKey, 5)
	cpID, ok := DeviceCarepartnerID(devCtx)
	assert.True(t, ok)
	assert.Equal(t, 5, cpID)
	assert.True(t, AllowsCarepartner(devCtx, 5))
	assert.False(t, AllowsCarepartner(devCtx, 6))
}

/* -------------------------------------------------------
   REQUIRE DEVICE
------------------------------------------------------- */

func TestRequireDevice_NoToken(t *testing.T) {
	tokens := &fakeDeviceTokens{carepartnerID: 5}

	w, reached, _, _ := serveMiddleware(RequireDevice(tokens), "/api/playbacks", "", nil)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.False(t, reached)
	assert.Empty(t, tokens.authenticated)
}

func TestRequireDevice_UnknownOrRevokedToken(t *testing.T) {
	tokens := &fakeDeviceTokens{err: auth.ErrDeviceTokenNotFound}

	w, reached, _, _ := serveMiddleware(RequireDevice(tokens), "/api/playbacks", "Bearer bad-tok", nil)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.False(t, reached)
	assert.Equal(t, []string{"bad-tok"}, tokens.authenticated)
}

func TestRequireDevice_DatabaseErrorReturns500(t *testing.T) {
	tokens := &fakeDeviceTokens{err: errors.New("db down")}

	w, reached, _, _ := serveMiddleware(RequireDevice(tokens), "/api/playbacks", "Bearer tok", nil)

	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.False(t, reached)
}

func TestRequireDevice_ValidTokenAndQueryCarepartnerChecks(t *testing.T) {
	t.Run("no carepartner_id query succeeds", func(t *testing.T) {
		tokens := &fakeDeviceTokens{carepartnerID: 5}
		w, reached, _, deviceCP := serveMiddleware(RequireDevice(tokens), "/api/playbacks", "Bearer tok-5", nil)
		assert.Equal(t, http.StatusOK, w.Code)
		assert.True(t, reached)
		assert.Equal(t, 5, deviceCP)
	})

	t.Run("matching carepartner_id query succeeds", func(t *testing.T) {
		tokens := &fakeDeviceTokens{carepartnerID: 5}
		w, reached, _, deviceCP := serveMiddleware(RequireDevice(tokens), "/api/playbacks?carepartner_id=5", "Bearer tok-5", nil)
		assert.Equal(t, http.StatusOK, w.Code)
		assert.True(t, reached)
		assert.Equal(t, 5, deviceCP)
	})

	t.Run("mismatched carepartner_id query returns 403", func(t *testing.T) {
		tokens := &fakeDeviceTokens{carepartnerID: 5}
		w, reached, _, _ := serveMiddleware(RequireDevice(tokens), "/api/playbacks?carepartner_id=6", "Bearer tok-5", nil)
		assert.Equal(t, http.StatusForbidden, w.Code)
		assert.False(t, reached)
	})

	t.Run("invalid carepartner_id query returns 400", func(t *testing.T) {
		for _, target := range []string{"/api/playbacks?carepartner_id=abc", "/api/playbacks?carepartner_id=0"} {
			tokens := &fakeDeviceTokens{carepartnerID: 5}
			w, reached, _, _ := serveMiddleware(RequireDevice(tokens), target, "Bearer tok-5", nil)
			assert.Equal(t, http.StatusBadRequest, w.Code, target)
			assert.False(t, reached, target)
		}
	})
}

func TestRequireDevice_QueryTokenOnlyAllowedWhenEnabled(t *testing.T) {
	tokens := &fakeDeviceTokens{carepartnerID: 5}
	w, reached, _, _ := serveMiddleware(RequireDevice(tokens), "/api/realtime/tablet?token=tok-5", "", nil)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.False(t, reached)

	w, reached, _, deviceCP := serveMiddleware(RequireDeviceOrQueryToken(tokens), "/api/realtime/tablet?token=tok-5&carepartner_id=5", "", nil)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.True(t, reached)
	assert.Equal(t, 5, deviceCP)
}

/* -------------------------------------------------------
   REQUIRE CAREGIVER OR DEVICE
------------------------------------------------------- */

func TestRequireCaregiverOrDevice_NoCredentials(t *testing.T) {
	sessions := &fakeSessions{}
	tokens := &fakeDeviceTokens{carepartnerID: 5}

	w, reached, _, _ := serveMiddleware(RequireCaregiverOrDevice(sessions, tokens), "/api/screen?carepartner_id=5", "", nil)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.False(t, reached)
	assert.Empty(t, sessions.validated)
	assert.Empty(t, tokens.authenticated)
}

func TestRequireCaregiverOrDevice_ValidSessionRenewsAndAllowsAnyCarepartner(t *testing.T) {
	t.Setenv("RUN_MODE", "production")
	sessions := &fakeSessions{session: auth.ValidatedSession{
		UserID:    7,
		ExpiresAt: time.Now().Add(30 * 24 * time.Hour),
		Refreshed: true,
	}}
	tokens := &fakeDeviceTokens{}

	w, reached, userID, deviceCP := serveMiddleware(
		RequireCaregiverOrDevice(sessions, tokens),
		"/api/screen?carepartner_id=99",
		"",
		sessionCookieFor("cookie-token"),
	)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.True(t, reached)
	assert.Equal(t, 7, userID)
	assert.Nil(t, deviceCP)
	assert.Empty(t, tokens.authenticated)
	cookies := w.Result().Cookies()
	require.Len(t, cookies, 1)
	assert.Equal(t, "cookie-token", cookies[0].Value)
}

func TestRequireCaregiverOrDevice_ExpiredSessionClearsCookieAndFallsBackToDevice(t *testing.T) {
	t.Setenv("RUN_MODE", "production")

	t.Run("without device token returns 401 and clears cookie", func(t *testing.T) {
		sessions := &fakeSessions{err: auth.ErrSessionExpired}
		tokens := &fakeDeviceTokens{}

		w, reached, _, _ := serveMiddleware(
			RequireCaregiverOrDevice(sessions, tokens),
			"/api/screen?carepartner_id=5",
			"",
			sessionCookieFor("stale-token"),
		)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
		assert.False(t, reached)
		cookies := w.Result().Cookies()
		require.Len(t, cookies, 1)
		assert.Less(t, cookies[0].MaxAge, 0)
	})

	t.Run("with valid device token clears stale cookie and succeeds as device", func(t *testing.T) {
		sessions := &fakeSessions{err: auth.ErrSessionNotFound}
		tokens := &fakeDeviceTokens{carepartnerID: 5}

		w, reached, userID, deviceCP := serveMiddleware(
			RequireCaregiverOrDevice(sessions, tokens),
			"/api/screen?carepartner_id=5",
			"Bearer tok-5",
			sessionCookieFor("stale-token"),
		)

		assert.Equal(t, http.StatusOK, w.Code)
		assert.True(t, reached)
		assert.Nil(t, userID)
		assert.Equal(t, 5, deviceCP)
		cookies := w.Result().Cookies()
		require.Len(t, cookies, 1)
		assert.Less(t, cookies[0].MaxAge, 0)
	})
}

func TestRequireCaregiverOrDevice_SessionDBErrorDoesNotClearCookie(t *testing.T) {
	sessions := &fakeSessions{err: errors.New("db down")}
	tokens := &fakeDeviceTokens{carepartnerID: 5}

	w, reached, _, _ := serveMiddleware(
		RequireCaregiverOrDevice(sessions, tokens),
		"/api/screen?carepartner_id=5",
		"Bearer tok-5",
		sessionCookieFor("cookie-token"),
	)

	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.False(t, reached)
	assert.Empty(t, w.Result().Cookies())
	assert.Empty(t, tokens.authenticated)
}

func TestRequireCaregiverOrDevice_DeviceTokenAndQueryToken(t *testing.T) {
	sessions := &fakeSessions{}

	t.Run("valid device token succeeds for own carepartner and forbids another", func(t *testing.T) {
		tokens := &fakeDeviceTokens{carepartnerID: 5}
		w, reached, _, deviceCP := serveMiddleware(RequireCaregiverOrDevice(sessions, tokens), "/api/screen?carepartner_id=5", "Bearer tok-5", nil)
		assert.Equal(t, http.StatusOK, w.Code)
		assert.True(t, reached)
		assert.Equal(t, 5, deviceCP)

		w, reached, _, _ = serveMiddleware(RequireCaregiverOrDevice(sessions, tokens), "/api/screen?carepartner_id=6", "Bearer tok-5", nil)
		assert.Equal(t, http.StatusForbidden, w.Code)
		assert.False(t, reached)
	})

	t.Run("query token only allowed on WithQueryToken variant", func(t *testing.T) {
		tokens := &fakeDeviceTokens{carepartnerID: 5}
		w, reached, _, _ := serveMiddleware(RequireCaregiverOrDevice(sessions, tokens), "/api/media/9/file?token=tok-5", "", nil)
		assert.Equal(t, http.StatusUnauthorized, w.Code)
		assert.False(t, reached)

		w, reached, _, deviceCP := serveMiddleware(RequireCaregiverOrDeviceWithQueryToken(sessions, tokens), "/api/media/9/file?token=tok-5", "", nil)
		assert.Equal(t, http.StatusOK, w.Code)
		assert.True(t, reached)
		assert.Equal(t, 5, deviceCP)
	})

	t.Run("device DB error returns 500", func(t *testing.T) {
		tokens := &fakeDeviceTokens{err: errors.New("db down")}
		w, reached, _, _ := serveMiddleware(RequireCaregiverOrDevice(sessions, tokens), "/api/screen?carepartner_id=5", "Bearer tok-5", nil)
		assert.Equal(t, http.StatusInternalServerError, w.Code)
		assert.False(t, reached)
	})
}
