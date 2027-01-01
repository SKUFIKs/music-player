package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"music-player-backend/internal/auth"
	"music-player-backend/internal/domain"
)

func TestErrorMapping(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{
			name:       "validation",
			err:        fmt.Errorf("field problem: %w", domain.ErrValidation),
			wantStatus: http.StatusBadRequest,
			wantCode:   "VALIDATION_ERROR",
		},
		{
			name:       "invite not found",
			err:        fmt.Errorf("lookup: %w", domain.ErrInviteNotFound),
			wantStatus: http.StatusBadRequest,
			wantCode:   "INVALID_INVITE",
		},
		{
			name:       "invite expired",
			err:        fmt.Errorf("lookup: %w", domain.ErrInviteExpired),
			wantStatus: http.StatusBadRequest,
			wantCode:   "INVALID_INVITE",
		},
		{
			name:       "invite already used",
			err:        fmt.Errorf("consume: %w", domain.ErrInviteAlreadyUsed),
			wantStatus: http.StatusConflict,
			wantCode:   "INVITE_ALREADY_USED",
		},
		{
			name:       "username taken",
			err:        fmt.Errorf("insert: %w", domain.ErrUsernameTaken),
			wantStatus: http.StatusConflict,
			wantCode:   "USERNAME_TAKEN",
		},
		{
			name:       "invalid credentials",
			err:        fmt.Errorf("login: %w", domain.ErrInvalidCredentials),
			wantStatus: http.StatusUnauthorized,
			wantCode:   "INVALID_CREDENTIALS",
		},
		{
			name:       "refresh token invalid",
			err:        fmt.Errorf("rotate: %w", domain.ErrRefreshTokenInvalid),
			wantStatus: http.StatusUnauthorized,
			wantCode:   "INVALID_REFRESH_TOKEN",
		},
		{
			name:       "track not found",
			err:        fmt.Errorf("reaction: %w", domain.ErrTrackNotFound),
			wantStatus: http.StatusNotFound,
			wantCode:   "TRACK_NOT_FOUND",
		},
		{
			name:       "invalid access token",
			err:        fmt.Errorf("parse: %w", auth.ErrInvalidAccessToken),
			wantStatus: http.StatusUnauthorized,
			wantCode:   "UNAUTHORIZED",
		},
		{
			name:       "unknown error",
			err:        errors.New("sensitive internal failure details"),
			wantStatus: http.StatusInternalServerError,
			wantCode:   "INTERNAL_ERROR",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			rec := httptest.NewRecorder()

			env.api.handleError(rec, tc.err)

			if tc.wantCode == "INTERNAL_ERROR" {
				detail := assertAPIError(t, rec, tc.wantStatus, tc.wantCode)
				if detail.Message != "Internal server error" {
					t.Fatalf("message = %q, want generic internal error", detail.Message)
				}
				if strings.Contains(rec.Body.String(), "sensitive internal failure details") {
					t.Fatalf("internal error details leaked in response: %s", rec.Body.String())
				}
				entries := env.logEntries(t)
				if len(entries) != 1 {
					t.Fatalf("log entries = %d, want 1", len(entries))
				}
				if entries[0]["msg"] != "request failed" {
					t.Fatalf("log msg = %v, want request failed", entries[0]["msg"])
				}
				if got, _ := entries[0]["error"].(string); !strings.Contains(got, "sensitive internal failure details") {
					t.Fatalf("logged error = %q, want original error", got)
				}
				return
			}

			assertAPIError(t, rec, tc.wantStatus, tc.wantCode)
			if entries := env.logEntries(t); len(entries) != 0 {
				t.Fatalf("known client error unexpectedly logged %d entries", len(entries))
			}
		})
	}
}

func TestUnknownRouteReturnsJSONNotFound(t *testing.T) {
	env := newTestEnv(t)

	rec := env.request(http.MethodGet, "/api/v1/does-not-exist?token=secret", "")

	assertAPIError(t, rec, http.StatusNotFound, "NOT_FOUND")
	if strings.Contains(rec.Body.String(), "does-not-exist") {
		t.Fatalf("404 body leaked request path: %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "/*") || strings.Contains(rec.Body.String(), "{id}") {
		t.Fatalf("404 body leaked a route pattern: %s", rec.Body.String())
	}
	if env.tokens.callCount() != 0 {
		t.Fatalf("token parser called %d times for unknown route, want 0", env.tokens.callCount())
	}

	records := env.metrics.requestRecords()
	if len(records) != 1 {
		t.Fatalf("metrics records = %d, want 1", len(records))
	}
	if records[0].path != "/api/v1/does-not-exist" {
		t.Fatalf("metrics path = %q, want raw request path", records[0].path)
	}
	if records[0].route == records[0].path {
		t.Fatalf("metrics route = raw path %q, want a route pattern", records[0].route)
	}
	if records[0].status != http.StatusNotFound {
		t.Fatalf("metrics status = %d, want 404", records[0].status)
	}

	for _, entry := range env.logEntries(t) {
		if entry["msg"] != "http request" {
			continue
		}
		if entry["path"] != "/api/v1/does-not-exist" {
			t.Fatalf("logged path = %v, want path without query string", entry["path"])
		}
	}
	if strings.Contains(env.logs.String(), "secret") {
		t.Fatalf("query string was logged: %s", env.logs.String())
	}
}

func TestMethodNotAllowedReturnsJSON(t *testing.T) {
	env := newTestEnv(t)

	rec := env.request(http.MethodPost, "/health/live", "{}")

	assertAPIError(t, rec, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED")
	if env.db.calls() != 0 {
		t.Fatalf("DB Ping called %d times, want 0", env.db.calls())
	}
	records := env.metrics.requestRecords()
	if len(records) != 1 || records[0].status != http.StatusMethodNotAllowed {
		t.Fatalf("metrics records = %+v, want one 405 request", records)
	}
}

func TestJSONDecodeErrorsAcrossAllBodyEndpoints(t *testing.T) {
	type endpoint struct {
		name           string
		method         string
		target         string
		authorization  string
		wantAuthAction string
		admin          bool
	}

	endpoints := []endpoint{
		{
			name:           "register",
			method:         http.MethodPost,
			target:         "/api/v1/auth/register",
			wantAuthAction: "register",
		},
		{
			name:           "login",
			method:         http.MethodPost,
			target:         "/api/v1/auth/login",
			wantAuthAction: "login",
		},
		{
			name:           "refresh",
			method:         http.MethodPost,
			target:         "/api/v1/auth/refresh",
			wantAuthAction: "refresh",
		},
		{
			name:          "invite",
			method:        http.MethodPost,
			target:        "/api/v1/invites",
			authorization: "Bearer valid-token",
			admin:         true,
		},
		{
			name:          "resolve track",
			method:        http.MethodPost,
			target:        "/api/v1/tracks/resolve-sync",
			authorization: "Bearer valid-token",
		},
		{
			name:          "reaction",
			method:        http.MethodPut,
			target:        "/api/v1/tracks/" + testTrackID.String() + "/reaction",
			authorization: "Bearer valid-token",
		},
		{
			name:          "events",
			method:        http.MethodPost,
			target:        "/api/v1/events",
			authorization: "Bearer valid-token",
		},
	}

	badBodies := []struct {
		name string
		body string
	}{
		{name: "empty body", body: ""},
		{name: "malformed JSON", body: `{"broken":`},
		{name: "unknown field", body: `{"unexpected":true}`},
		{name: "trailing JSON", body: `{"a":1} {"b":2}`},
		{name: "non-object JSON", body: `[1,2,3]`},
	}

	for _, ep := range endpoints {
		for _, bad := range badBodies {
			t.Run(ep.name+"/"+bad.name, func(t *testing.T) {
				env := newTestEnv(t)
				if ep.admin {
					env.tokens.principal.Role = domain.RoleAdmin
				}

				rec := env.requestWithBearer(ep.method, ep.target, bad.body, ep.authorization)

				assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")

				registerCalls, loginCalls, refreshCalls, inviteCalls := env.auth.calls()
				if registerCalls+loginCalls+refreshCalls+inviteCalls != 0 {
					t.Fatalf("auth service was called after JSON decode failure")
				}
				resolveCalls, reactionCalls, eventsCalls := env.store.calls()
				if resolveCalls+reactionCalls+eventsCalls != 0 {
					t.Fatalf("music store was called after JSON decode failure")
				}
				if len(env.metrics.eventCalls()) != 0 {
					t.Fatalf("music metrics changed after JSON decode failure")
				}

				attempts := env.metrics.attempts()
				if ep.wantAuthAction == "" {
					if len(attempts) != 0 {
						t.Fatalf("auth attempts = %+v, want none", attempts)
					}
				} else {
					want := []authAttempt{{action: ep.wantAuthAction, result: "failure"}}
					assertAuthAttempts(t, attempts, want)
				}
			})
		}
	}
}

func TestJSONBodySizeLimit(t *testing.T) {
	env := newTestEnv(t)
	body := `{"username":"` + strings.Repeat("a", maxRequestBodyBytes+1) + `"}`

	rec := env.request(http.MethodPost, "/api/v1/auth/login", body)

	assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")
	if _, loginCalls, _, _ := env.auth.calls(); loginCalls != 0 {
		t.Fatalf("login service called %d times, want 0", loginCalls)
	}
	assertAuthAttempts(t, env.metrics.attempts(), []authAttempt{{action: "login", result: "failure"}})
}

func TestEventsNestedUnknownFieldIsRejected(t *testing.T) {
	env := newTestEnv(t)
	body := fmt.Sprintf(
		`{"events":[{"track_id":%q,"event_type":"skip","listen_percent":10,"occurred_at":"2026-12-25T10:00:00Z","extra":1}]}`,
		testTrackID.String(),
	)

	rec := env.requestWithBearer(http.MethodPost, "/api/v1/events", body, "Bearer valid-token")

	assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")
	if _, _, eventsCalls := env.store.calls(); eventsCalls != 0 {
		t.Fatalf("IngestEvents called %d times, want 0", eventsCalls)
	}
}

func assertAuthAttempts(t *testing.T, got, want []authAttempt) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("auth attempts = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("auth attempts[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}
