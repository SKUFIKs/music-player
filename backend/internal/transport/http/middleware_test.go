package httpapi

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/auth"
	"music-player-backend/internal/domain"
)

type spyResponseWriter struct {
	header   http.Header
	statuses []int
	body     strings.Builder
}

func newSpyResponseWriter() *spyResponseWriter {
	return &spyResponseWriter{header: make(http.Header)}
}

func (w *spyResponseWriter) Header() http.Header {
	return w.header
}

func (w *spyResponseWriter) WriteHeader(status int) {
	w.statuses = append(w.statuses, status)
}

func (w *spyResponseWriter) Write(data []byte) (int, error) {
	return w.body.Write(data)
}

func TestStatusRecorderDefaultsToOKOnFirstWrite(t *testing.T) {
	spy := newSpyResponseWriter()
	rec := newStatusRecorder(spy)

	if rec.status != http.StatusOK {
		t.Fatalf("default status = %d, want 200", rec.status)
	}

	if _, err := rec.Write([]byte("hello")); err != nil {
		t.Fatalf("Write returned error: %v", err)
	}

	if !rec.wroteHeader {
		t.Fatal("wroteHeader = false after Write, want true")
	}
	if rec.status != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.status)
	}
	if len(spy.statuses) != 1 || spy.statuses[0] != http.StatusOK {
		t.Fatalf("underlying WriteHeader calls = %v, want [200]", spy.statuses)
	}
	if spy.body.String() != "hello" {
		t.Fatalf("underlying body = %q, want hello", spy.body.String())
	}
}

func TestStatusRecorderWriteHeaderOnlyOnce(t *testing.T) {
	spy := newSpyResponseWriter()
	rec := newStatusRecorder(spy)

	rec.WriteHeader(http.StatusCreated)
	rec.WriteHeader(http.StatusInternalServerError)
	rec.WriteHeader(http.StatusNoContent)
	if _, err := rec.Write([]byte("payload")); err != nil {
		t.Fatalf("Write returned error: %v", err)
	}

	if len(spy.statuses) != 1 || spy.statuses[0] != http.StatusCreated {
		t.Fatalf("underlying WriteHeader calls = %v, want [201]", spy.statuses)
	}
	if rec.status != http.StatusCreated {
		t.Fatalf("recorded status = %d, want 201", rec.status)
	}
	if !rec.Written() {
		t.Fatal("Written() = false, want true")
	}
	if spy.body.String() != "payload" {
		t.Fatalf("underlying body = %q, want payload", spy.body.String())
	}
}

func TestLoggingMiddlewareLogsRequestFieldsAndImplicitStatus(t *testing.T) {
	env := newTestEnv(t)
	handler := env.api.loggingMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	req := httptest.NewRequest(http.MethodGet, "/some/path?token=query-secret", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	entries := env.logEntries(t)
	if len(entries) != 1 {
		t.Fatalf("log entries = %d, want 1", len(entries))
	}
	entry := entries[0]
	if entry["msg"] != "http request" {
		t.Fatalf("msg = %v, want http request", entry["msg"])
	}
	if entry["method"] != http.MethodGet {
		t.Fatalf("method = %v, want GET", entry["method"])
	}
	if entry["path"] != "/some/path" {
		t.Fatalf("path = %v, want /some/path", entry["path"])
	}
	if entry["status"] != float64(http.StatusOK) {
		t.Fatalf("status = %v, want 200", entry["status"])
	}
	if _, ok := entry["duration"]; !ok {
		t.Fatalf("duration field missing from log entry: %+v", entry)
	}
	if strings.Contains(env.logs.String(), "query-secret") {
		t.Fatalf("query string leaked into logs: %s", env.logs.String())
	}
}

func TestLoggingMiddlewarePreservesFirstExplicitStatus(t *testing.T) {
	env := newTestEnv(t)
	handler := env.api.loggingMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("created"))
	}))
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/created", nil))

	if rec.Code != http.StatusCreated {
		t.Fatalf("response status = %d, want 201", rec.Code)
	}
	entries := env.logEntries(t)
	if len(entries) != 1 || entries[0]["status"] != float64(http.StatusCreated) {
		t.Fatalf("log entries = %+v, want status 201", entries)
	}
}

func TestLoggingMiddlewareRecordsOKWhenHandlerWritesNothing(t *testing.T) {
	env := newTestEnv(t)
	handler := env.api.loggingMiddleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/empty", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("response status = %d, want 200", rec.Code)
	}
	entries := env.logEntries(t)
	if len(entries) != 1 || entries[0]["status"] != float64(http.StatusOK) {
		t.Fatalf("log entries = %+v, want status 200", entries)
	}
}

func TestRecoverMiddlewareCatchesPanicBeforeWrite(t *testing.T) {
	env := newTestEnv(t)
	env.store.resolveFn = func(context.Context, domain.TrackResolveInput) (uuid.UUID, bool, error) {
		panic("boom before write")
	}
	body := `{"provider":"yt_music","external_id":"ext","artist":"Artist","title":"Title","duration_sec":120}`

	rec := env.requestWithBearer(
		http.MethodPost,
		"/api/v1/tracks/resolve-sync",
		body,
		"Bearer valid-token",
	)

	assertAPIError(t, rec, http.StatusInternalServerError, "INTERNAL_ERROR")
	if strings.Contains(rec.Body.String(), "boom before write") {
		t.Fatalf("panic value leaked into response: %s", rec.Body.String())
	}

	records := env.metrics.requestRecords()
	if len(records) != 1 {
		t.Fatalf("metrics records = %d, want 1", len(records))
	}
	if records[0].status != http.StatusInternalServerError {
		t.Fatalf("metrics status = %d, want 500; metrics middleware must be outside recover", records[0].status)
	}
	if records[0].route != "/api/v1/tracks/resolve-sync" {
		t.Fatalf("metrics route = %q, want /api/v1/tracks/resolve-sync", records[0].route)
	}

	var panicLogged, requestLogged bool
	for _, entry := range env.logEntries(t) {
		switch entry["msg"] {
		case "panic recovered":
			panicLogged = true
			if entry["panic"] != "boom before write" {
				t.Fatalf("logged panic = %v, want boom before write", entry["panic"])
			}
			if stack, _ := entry["stack"].(string); !strings.Contains(stack, "handlers_music.go") {
				t.Fatalf("stack trace does not point at handler: %q", stack)
			}
		case "http request":
			requestLogged = true
			if entry["status"] != float64(http.StatusInternalServerError) {
				t.Fatalf("request log status = %v, want 500", entry["status"])
			}
		}
	}
	if !panicLogged {
		t.Fatalf("panic was not logged: %s", env.logs.String())
	}
	if !requestLogged {
		t.Fatalf("request was not logged after recovered panic: %s", env.logs.String())
	}
}

func TestRecoverMiddlewareDoesNotOverwriteWrittenResponse(t *testing.T) {
	env := newTestEnv(t)
	handler := env.api.recoverMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"partial":true}`))
		panic("late panic")
	}))
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/partial", nil))

	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202", rec.Code)
	}
	if rec.Body.String() != `{"partial":true}` {
		t.Fatalf("body = %q, want original partial response", rec.Body.String())
	}
	entries := env.logEntries(t)
	if len(entries) != 1 || entries[0]["msg"] != "panic recovered" {
		t.Fatalf("log entries = %+v, want panic recovered", entries)
	}
}

func TestAuthenticateMiddlewareRejectsMissingAndMalformedAuthorization(t *testing.T) {
	tests := []struct {
		name   string
		values []string
	}{
		{name: "missing header"},
		{name: "wrong scheme", values: []string{"Basic token"}},
		{name: "token scheme", values: []string{"Token token"}},
		{name: "scheme only", values: []string{"Bearer"}},
		{name: "empty token", values: []string{"Bearer "}},
		{name: "extra field", values: []string{"Bearer token extra"}},
		{name: "double space", values: []string{"Bearer  token"}},
		{name: "leading space", values: []string{" Bearer token"}},
		{name: "trailing space", values: []string{"Bearer token "}},
		{name: "tab separator", values: []string{"Bearer\ttoken"}},
		{name: "multiple headers", values: []string{"Bearer one", "Bearer two"}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			called := false
			next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				called = true
			})
			handler := env.api.authenticate(next)
			req := httptest.NewRequest(http.MethodGet, "/protected", nil)
			for _, value := range tc.values {
				req.Header.Add("Authorization", value)
			}
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			assertAPIError(t, rec, http.StatusUnauthorized, "UNAUTHORIZED")
			if called {
				t.Fatal("next handler was called for malformed Authorization header")
			}
			if env.tokens.callCount() != 0 {
				t.Fatalf("token parser called %d times, want 0", env.tokens.callCount())
			}
		})
	}
}

func TestAuthenticateMiddlewareRejectsTokenVerifierErrors(t *testing.T) {
	tests := []struct {
		name string
		err  error
	}{
		{name: "invalid access token", err: auth.ErrInvalidAccessToken},
		{name: "wrapped verifier error", err: errors.New("verifier exploded")},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.tokens.err = tc.err
			called := false
			handler := env.api.authenticate(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				called = true
			}))
			req := httptest.NewRequest(http.MethodGet, "/protected", nil)
			req.Header.Set("Authorization", "Bearer broken-token")
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			assertAPIError(t, rec, http.StatusUnauthorized, "UNAUTHORIZED")
			if called {
				t.Fatal("next handler was called for invalid token")
			}
			if env.tokens.callCount() != 1 {
				t.Fatalf("token parser called %d times, want 1", env.tokens.callCount())
			}
		})
	}
}

func TestAuthenticateMiddlewareAcceptsCaseInsensitiveBearerAndStoresPrincipal(t *testing.T) {
	tests := []struct {
		name     string
		scheme   string
		rawToken string
	}{
		{name: "canonical scheme", scheme: "Bearer", rawToken: "opaque-token"},
		{name: "lowercase scheme", scheme: "bearer", rawToken: "opaque-token"},
		{name: "uppercase scheme", scheme: "BEARER", rawToken: "opaque-token"},
		{name: "mixed case scheme", scheme: "bEaReR", rawToken: "opaque-token"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			admin := auth.Principal{UserID: testAdminID, Role: domain.RoleAdmin}
			env.tokens.principal = admin
			var got auth.Principal
			called := false
			handler := env.api.authenticate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				principal, ok := principalFromContext(r.Context())
				if !ok {
					t.Error("principal missing from context")
				}
				got = principal
				w.WriteHeader(http.StatusNoContent)
			}))
			req := httptest.NewRequest(http.MethodGet, "/protected", nil)
			req.Header.Set("Authorization", tc.scheme+" "+tc.rawToken)
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusNoContent {
				t.Fatalf("status = %d, want 204; body = %s", rec.Code, rec.Body.String())
			}
			if !called {
				t.Fatal("next handler was not called")
			}
			if got != admin {
				t.Fatalf("principal = %+v, want %+v", got, admin)
			}
			if env.tokens.callCount() != 1 || env.tokens.calls[0] != tc.rawToken {
				t.Fatalf("token parser calls = %v, want [%q]", env.tokens.calls, tc.rawToken)
			}
		})
	}
}

func TestRequireAdminMiddleware(t *testing.T) {
	tests := []struct {
		name       string
		principal  *auth.Principal
		wantStatus int
		wantCalled bool
	}{
		{
			name:       "admin",
			principal:  &auth.Principal{UserID: testAdminID, Role: domain.RoleAdmin},
			wantStatus: http.StatusNoContent,
			wantCalled: true,
		},
		{
			name:       "regular user",
			principal:  &auth.Principal{UserID: testUserID, Role: domain.RoleUser},
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "missing principal",
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "invalid role",
			principal:  &auth.Principal{UserID: testUserID, Role: domain.Role("owner")},
			wantStatus: http.StatusForbidden,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			called := false
			handler := env.api.requireAdmin(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				called = true
				w.WriteHeader(http.StatusNoContent)
			}))
			ctx := context.Background()
			if tc.principal != nil {
				ctx = context.WithValue(ctx, principalContextKey{}, *tc.principal)
			}
			req := httptest.NewRequest(http.MethodPost, "/admin", nil).WithContext(ctx)
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			if tc.wantStatus == http.StatusForbidden {
				assertAPIError(t, rec, http.StatusForbidden, "FORBIDDEN")
			} else if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			if called != tc.wantCalled {
				t.Fatalf("next called = %v, want %v", called, tc.wantCalled)
			}
		})
	}
}

func TestNewRouterInstallsMetricsMiddlewareOnce(t *testing.T) {
	metrics := &fakeMetrics{}
	_ = NewRouter(Dependencies{
		Logger:  slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)),
		Metrics: metrics,
	})

	if got := metrics.middlewareCallCount(); got != 1 {
		t.Fatalf("Metrics.HTTPMiddleware called %d times, want 1", got)
	}
}

func TestNewRouterUsesDefaultLoggerWhenLoggerIsNil(t *testing.T) {
	oldDefault := slog.Default()
	defer slog.SetDefault(oldDefault)

	var logs bytes.Buffer
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))

	router := NewRouter(Dependencies{
		Logger:  nil,
		Metrics: &fakeMetrics{},
	})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health/live", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !strings.Contains(logs.String(), `"msg":"http request"`) {
		t.Fatalf("default slog logger did not receive request log: %s", logs.String())
	}
}

func TestNewRouterWithNilMetricsStillServes(t *testing.T) {
	router := NewRouter(Dependencies{
		Logger: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)),
		DB:     &fakeDB{},
	})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health/live", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
}

func TestMetricsReceiveResolvedRoutePatterns(t *testing.T) {
	env := newTestEnv(t)
	env.tokens.principal = auth.Principal{UserID: testAdminID, Role: domain.RoleAdmin}
	env.store.resolveFn = func(context.Context, domain.TrackResolveInput) (uuid.UUID, bool, error) {
		return testTrackID, true, nil
	}
	env.auth.inviteFn = func(context.Context, uuid.UUID, time.Duration) (domain.InviteCode, error) {
		return domain.InviteCode{Code: "INV-1", ExpiresAt: time.Now().Add(time.Hour)}, nil
	}

	requests := []struct {
		method     string
		target     string
		body       string
		wantRoute  string
		wantStatus int
	}{
		{
			method:     http.MethodPost,
			target:     "/api/v1/tracks/resolve-sync",
			body:       `{"provider":"soundcloud","external_id":"ext-1","artist":"Artist","title":"Title","duration_sec":90}`,
			wantRoute:  "/api/v1/tracks/resolve-sync",
			wantStatus: http.StatusOK,
		},
		{
			method:     http.MethodPut,
			target:     "/api/v1/tracks/" + testTrackID.String() + "/reaction",
			body:       `{"reaction":1}`,
			wantRoute:  "/api/v1/tracks/{id}/reaction",
			wantStatus: http.StatusNoContent,
		},
		{
			method:     http.MethodPost,
			target:     "/api/v1/events",
			body:       `{"events":[{"track_id":"` + testTrackID.String() + `","event_type":"skip","listen_percent":10,"occurred_at":"2026-12-25T10:00:00Z"}]}`,
			wantRoute:  "/api/v1/events",
			wantStatus: http.StatusAccepted,
		},
		{
			method:     http.MethodPost,
			target:     "/api/v1/invites",
			body:       `{"expires_in_hours":1}`,
			wantRoute:  "/api/v1/invites",
			wantStatus: http.StatusCreated,
		},
	}

	for _, item := range requests {
		rec := env.requestWithBearer(item.method, item.target, item.body, "Bearer valid-token")
		if rec.Code != item.wantStatus {
			t.Fatalf("%s %s status = %d, want %d; body = %s", item.method, item.target, rec.Code, item.wantStatus, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), item.wantRoute) || strings.Contains(rec.Body.String(), "{id}") {
			t.Fatalf("API response leaked route pattern %q: %s", item.wantRoute, rec.Body.String())
		}
	}

	records := env.metrics.requestRecords()
	if len(records) != len(requests) {
		t.Fatalf("metrics records = %d, want %d", len(records), len(requests))
	}
	for i, item := range requests {
		if records[i].route != item.wantRoute {
			t.Fatalf("metrics record %d route = %q, want %q", i, records[i].route, item.wantRoute)
		}
		if strings.Contains(item.wantRoute, "{") && records[i].route == records[i].path {
			t.Fatalf("metrics record %d used raw path instead of route pattern: %+v", i, records[i])
		}
	}
}
