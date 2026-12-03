package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Regression guard for the auth response wording (backlog F3b) under the
// 2026-11-25 English-only runtime. Two paths run without a DB: ① the requireAuth
// middleware never touches pg, so the real HTTP response body is checked, and
// ② the remaining handler messages are named constants, pinned by the constants
// test below. The English judgment uses assertEnglishError (no Hangul, no Han).

// TestRequireAuthMessagesEnglish checks, through the real HTTP handler, that the
// 401 body requireAuth returns for a missing or invalid token carries the
// English catalog value. The middleware uses no database, so it runs to the end
// without one.
func TestRequireAuthMessagesEnglish(t *testing.T) {
	s := &Server{jwtKey: []byte(strings.Repeat("k", 32))}
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	h := s.requireAuth(next)

	cases := []struct {
		name   string
		bearer string
		want   string
	}{
		{"no token", "", "Authentication is required"},
		{"invalid token", "Bearer not-a-valid-token", "The token is invalid or has expired"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/api/tasks", nil)
			if c.bearer != "" {
				r.Header.Set("Authorization", c.bearer)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)

			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status code = %d, want 401", rec.Code)
			}
			body := rec.Body.String()
			if !strings.Contains(body, c.want) {
				t.Errorf("response body is missing %q: %s", c.want, body)
			}
			assertEnglishError(t, c.name, body)
		})
	}
}

// TestAuthErrorConstantsLocalized pins that every user-facing message constant
// the auth handlers use is English — no Hangul, no Chinese Han. It also catches
// regressions in handlers that cannot be driven through requireAuth directly
// (i.e. they go through pg) without needing a database.
func TestAuthErrorConstantsLocalized(t *testing.T) {
	consts := map[string]string{
		"authErrUnauthorized":          authErrUnauthorized,
		"authErrTokenInvalid":          authErrTokenInvalid,
		"authErrPasswordAlreadySet":    authErrPasswordAlreadySet,
		"authErrPasswordEmpty":         authErrPasswordEmpty,
		"authErrNewPasswordEmpty":      authErrNewPasswordEmpty,
		"authErrPasswordHash":          authErrPasswordHash,
		"authErrSaveFailedPrefix":      authErrSaveFailedPrefix,
		"authErrTokenGen":              authErrTokenGen,
		"authErrBadRequest":            authErrBadRequest,
		"authErrPasswordNotInit":       authErrPasswordNotInit,
		"authErrCurrentPasswordWrong":  authErrCurrentPasswordWrong,
		"authErrBadCredential":         authErrBadCredential,
		"authErrPasswordTooShort":      authErrPasswordTooShort,
		"authErrSetupTokenInvalid":     authErrSetupTokenInvalid,
		"authErrTooManyAttempts":       authErrTooManyAttempts,
		"authErrPasswordTooLong":       authErrPasswordTooLong,
		"authErrDataSourceUnavailable": authErrDataSourceUnavailable,
	}
	for name, msg := range consts {
		assertEnglishError(t, name, msg)
	}
}
