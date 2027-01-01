package httpapi

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/auth"
	"music-player-backend/internal/domain"
)

func TestRegisterSuccess(t *testing.T) {
	env := newTestEnv(t)
	const (
		password     = "correct-horse-battery-staple"
		inviteCode   = "INV-SECRET-123"
		accessToken  = "issued-access-token"
		refreshToken = "issued-refresh-token"
	)
	env.auth.registerFn = func(_ context.Context, input auth.RegisterInput) (auth.Session, error) {
		if input.Username != "alex" || input.Password != password ||
			input.InviteCode != inviteCode || input.DeviceName != "Pixel 8" {
			t.Errorf("unexpected Register input: %+v", input)
		}
		return auth.Session{
			User: domain.User{
				ID:       testUserID,
				Username: "alex",
				Role:     domain.RoleAdmin,
			},
			AccessToken:  accessToken,
			RefreshToken: refreshToken,
		}, nil
	}

	body := `{"username":"alex","password":"` + password +
		`","invite_code":"` + inviteCode + `","device_name":"Pixel 8"}`
	rec := env.request(http.MethodPost, "/api/v1/auth/register", body)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body = %s", rec.Code, rec.Body.String())
	}
	assertJSONContentType(t, rec)
	got := decodeBody[authSessionResponse](t, rec)
	want := authSessionResponse{
		User: userResponse{
			ID:       testUserID.String(),
			Username: "alex",
			Role:     "admin",
		},
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
	}
	if got != want {
		t.Fatalf("response = %+v, want %+v", got, want)
	}

	registerCalls, loginCalls, refreshCalls, inviteCalls := env.auth.calls()
	if registerCalls != 1 || loginCalls != 0 || refreshCalls != 0 || inviteCalls != 0 {
		t.Fatalf("auth calls = register:%d login:%d refresh:%d invite:%d", registerCalls, loginCalls, refreshCalls, inviteCalls)
	}
	assertAuthAttempts(t, env.metrics.attempts(), []authAttempt{{action: "register", result: "success"}})
	if env.tokens.callCount() != 0 {
		t.Fatalf("token parser called %d times, want 0", env.tokens.callCount())
	}

	logs := env.logs.String()
	for _, secret := range []string{password, inviteCode, accessToken, refreshToken} {
		if strings.Contains(logs, secret) {
			t.Fatalf("successful registration logged secret %q: %s", secret, logs)
		}
	}
}

func TestRegisterFailures(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		unknown    bool
	}{
		{
			name:       "validation",
			err:        errors.Join(errors.New("bad field"), domain.ErrValidation),
			wantStatus: http.StatusBadRequest,
			wantCode:   "VALIDATION_ERROR",
		},
		{
			name:       "invite not found",
			err:        domain.ErrInviteNotFound,
			wantStatus: http.StatusBadRequest,
			wantCode:   "INVALID_INVITE",
		},
		{
			name:       "invite expired",
			err:        domain.ErrInviteExpired,
			wantStatus: http.StatusBadRequest,
			wantCode:   "INVALID_INVITE",
		},
		{
			name:       "invite already used",
			err:        domain.ErrInviteAlreadyUsed,
			wantStatus: http.StatusConflict,
			wantCode:   "INVITE_ALREADY_USED",
		},
		{
			name:       "username taken",
			err:        domain.ErrUsernameTaken,
			wantStatus: http.StatusConflict,
			wantCode:   "USERNAME_TAKEN",
		},
		{
			name:       "unknown service error",
			err:        errors.New("database write failed: secret detail"),
			wantStatus: http.StatusInternalServerError,
			wantCode:   "INTERNAL_ERROR",
			unknown:    true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.auth.registerFn = func(context.Context, auth.RegisterInput) (auth.Session, error) {
				return auth.Session{}, tc.err
			}
			body := `{"username":"alex","password":"secret","invite_code":"INV-123","device_name":"Pixel 8"}`

			rec := env.request(http.MethodPost, "/api/v1/auth/register", body)

			detail := assertAPIError(t, rec, tc.wantStatus, tc.wantCode)
			if tc.unknown {
				if detail.Message != "Internal server error" {
					t.Fatalf("message = %q, want generic internal error", detail.Message)
				}
				if strings.Contains(rec.Body.String(), "secret detail") {
					t.Fatalf("internal error leaked: %s", rec.Body.String())
				}
				if !strings.Contains(env.logs.String(), "database write failed") {
					t.Fatalf("unknown error was not logged: %s", env.logs.String())
				}
			}
			assertAuthAttempts(t, env.metrics.attempts(), []authAttempt{{action: "register", result: "failure"}})
			if env.tokens.callCount() != 0 {
				t.Fatalf("token parser called %d times, want 0", env.tokens.callCount())
			}
		})
	}
}

func TestLoginSuccess(t *testing.T) {
	env := newTestEnv(t)
	const (
		password     = "login-password-secret"
		accessToken  = "login-access-token"
		refreshToken = "login-refresh-token"
	)
	env.auth.loginFn = func(_ context.Context, input auth.LoginInput) (auth.Session, error) {
		if input.Username != "alex" || input.Password != password || input.DeviceName != "Desktop" {
			t.Errorf("unexpected Login input: %+v", input)
		}
		return auth.Session{
			User: domain.User{
				ID:       testUserID,
				Username: "alex",
				Role:     domain.RoleUser,
			},
			AccessToken:  accessToken,
			RefreshToken: refreshToken,
		}, nil
	}
	body := `{"username":"alex","password":"` + password + `","device_name":"Desktop"}`

	rec := env.request(http.MethodPost, "/api/v1/auth/login", body)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
	assertJSONContentType(t, rec)
	got := decodeBody[authSessionResponse](t, rec)
	want := authSessionResponse{
		User: userResponse{
			ID:       testUserID.String(),
			Username: "alex",
			Role:     "user",
		},
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
	}
	if got != want {
		t.Fatalf("response = %+v, want %+v", got, want)
	}

	registerCalls, loginCalls, refreshCalls, inviteCalls := env.auth.calls()
	if registerCalls != 0 || loginCalls != 1 || refreshCalls != 0 || inviteCalls != 0 {
		t.Fatalf("auth calls = register:%d login:%d refresh:%d invite:%d", registerCalls, loginCalls, refreshCalls, inviteCalls)
	}
	assertAuthAttempts(t, env.metrics.attempts(), []authAttempt{{action: "login", result: "success"}})
	logs := env.logs.String()
	for _, secret := range []string{password, accessToken, refreshToken} {
		if strings.Contains(logs, secret) {
			t.Fatalf("successful login logged secret %q: %s", secret, logs)
		}
	}
}

func TestLoginFailures(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		unknown    bool
	}{
		{
			name:       "invalid credentials",
			err:        domain.ErrInvalidCredentials,
			wantStatus: http.StatusUnauthorized,
			wantCode:   "INVALID_CREDENTIALS",
		},
		{
			name:       "validation",
			err:        domain.ErrValidation,
			wantStatus: http.StatusBadRequest,
			wantCode:   "VALIDATION_ERROR",
		},
		{
			name:       "unknown service error",
			err:        errors.New("unexpected login failure"),
			wantStatus: http.StatusInternalServerError,
			wantCode:   "INTERNAL_ERROR",
			unknown:    true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.auth.loginFn = func(context.Context, auth.LoginInput) (auth.Session, error) {
				return auth.Session{}, tc.err
			}

			rec := env.request(
				http.MethodPost,
				"/api/v1/auth/login",
				`{"username":"alex","password":"wrong","device_name":"Pixel 8"}`,
			)

			assertAPIError(t, rec, tc.wantStatus, tc.wantCode)
			assertAuthAttempts(t, env.metrics.attempts(), []authAttempt{{action: "login", result: "failure"}})
			if tc.unknown && !strings.Contains(env.logs.String(), "unexpected login failure") {
				t.Fatalf("unknown error was not logged: %s", env.logs.String())
			}
		})
	}
}

func TestRefreshSuccess(t *testing.T) {
	env := newTestEnv(t)
	const (
		oldRefresh = "old-refresh-token"
		newAccess  = "new-access-token"
		newRefresh = "new-refresh-token"
	)
	env.auth.refreshFn = func(_ context.Context, raw string) (auth.TokenPair, error) {
		if raw != oldRefresh {
			t.Errorf("Refresh token = %q, want %q", raw, oldRefresh)
		}
		return auth.TokenPair{
			AccessToken:  newAccess,
			RefreshToken: newRefresh,
		}, nil
	}

	rec := env.request(
		http.MethodPost,
		"/api/v1/auth/refresh",
		`{"refresh_token":"`+oldRefresh+`"}`,
	)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
	assertJSONContentType(t, rec)
	got := decodeBody[tokenPairResponse](t, rec)
	want := tokenPairResponse{AccessToken: newAccess, RefreshToken: newRefresh}
	if got != want {
		t.Fatalf("response = %+v, want %+v", got, want)
	}

	registerCalls, loginCalls, refreshCalls, inviteCalls := env.auth.calls()
	if registerCalls != 0 || loginCalls != 0 || refreshCalls != 1 || inviteCalls != 0 {
		t.Fatalf("auth calls = register:%d login:%d refresh:%d invite:%d", registerCalls, loginCalls, refreshCalls, inviteCalls)
	}
	assertAuthAttempts(t, env.metrics.attempts(), []authAttempt{{action: "refresh", result: "success"}})
	logs := env.logs.String()
	for _, secret := range []string{oldRefresh, newAccess, newRefresh} {
		if strings.Contains(logs, secret) {
			t.Fatalf("successful refresh logged secret %q: %s", secret, logs)
		}
	}
}

func TestRefreshFailures(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		err        error
		wantStatus int
		wantCode   string
		unknown    bool
	}{
		{
			name:       "invalid refresh token",
			body:       `{"refresh_token":"revoked-token"}`,
			err:        domain.ErrRefreshTokenInvalid,
			wantStatus: http.StatusUnauthorized,
			wantCode:   "INVALID_REFRESH_TOKEN",
		},
		{
			name:       "validation",
			body:       `{"refresh_token":""}`,
			err:        domain.ErrValidation,
			wantStatus: http.StatusBadRequest,
			wantCode:   "VALIDATION_ERROR",
		},
		{
			name:       "unknown service error",
			body:       `{"refresh_token":"some-token"}`,
			err:        errors.New("refresh storage unavailable"),
			wantStatus: http.StatusInternalServerError,
			wantCode:   "INTERNAL_ERROR",
			unknown:    true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.auth.refreshFn = func(context.Context, string) (auth.TokenPair, error) {
				return auth.TokenPair{}, tc.err
			}

			rec := env.request(http.MethodPost, "/api/v1/auth/refresh", tc.body)

			assertAPIError(t, rec, tc.wantStatus, tc.wantCode)
			assertAuthAttempts(t, env.metrics.attempts(), []authAttempt{{action: "refresh", result: "failure"}})
			if tc.unknown && !strings.Contains(env.logs.String(), "refresh storage unavailable") {
				t.Fatalf("unknown error was not logged: %s", env.logs.String())
			}
		})
	}
}

func TestCreateInviteSuccess(t *testing.T) {
	env := newTestEnv(t)
	env.tokens.principal = auth.Principal{UserID: testAdminID, Role: domain.RoleAdmin}
	expiresAt := time.Date(2026, 12, 28, 15, 0, 0, 0, time.FixedZone("UTC+3", 3*60*60))
	env.auth.inviteFn = func(_ context.Context, createdBy uuid.UUID, expiresIn time.Duration) (domain.InviteCode, error) {
		if createdBy != testAdminID {
			t.Errorf("createdBy = %s, want %s", createdBy, testAdminID)
		}
		if expiresIn != 72*time.Hour {
			t.Errorf("expiresIn = %v, want 72h", expiresIn)
		}
		return domain.InviteCode{Code: "INV-NEW-001", ExpiresAt: expiresAt}, nil
	}

	rec := env.requestWithBearer(
		http.MethodPost,
		"/api/v1/invites",
		`{"expires_in_hours":72}`,
		"Bearer admin-access-token",
	)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body = %s", rec.Code, rec.Body.String())
	}
	assertJSONContentType(t, rec)
	got := decodeBody[inviteResponse](t, rec)
	want := inviteResponse{Code: "INV-NEW-001", ExpiresAt: "2026-12-28T12:00:00Z"}
	if got != want {
		t.Fatalf("response = %+v, want %+v", got, want)
	}

	if env.auth.inviteCalls != 1 {
		t.Fatalf("CreateInvite calls = %d, want 1", env.auth.inviteCalls)
	}
	if len(env.metrics.attempts()) != 0 {
		t.Fatalf("auth attempts = %+v, want none for invite creation", env.metrics.attempts())
	}
	if strings.Contains(env.logs.String(), "admin-access-token") {
		t.Fatalf("bearer token leaked into logs: %s", env.logs.String())
	}
}

func TestCreateInviteAcceptsMaximumSafeDuration(t *testing.T) {
	env := newTestEnv(t)
	env.tokens.principal = auth.Principal{UserID: testAdminID, Role: domain.RoleAdmin}
	env.auth.inviteFn = func(_ context.Context, _ uuid.UUID, expiresIn time.Duration) (domain.InviteCode, error) {
		want := time.Duration(maxInviteDurationHours) * time.Hour
		if expiresIn != want {
			t.Errorf("expiresIn = %v, want %v", expiresIn, want)
		}
		if expiresIn <= 0 {
			t.Errorf("expiresIn overflowed to %v", expiresIn)
		}
		return domain.InviteCode{Code: "INV-MAX", ExpiresAt: time.Now().Add(time.Hour)}, nil
	}

	rec := env.requestWithBearer(
		http.MethodPost,
		"/api/v1/invites",
		`{"expires_in_hours":`+strconv.FormatInt(maxInviteDurationHours, 10)+`}`,
		"Bearer admin-access-token",
	)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body = %s", rec.Code, rec.Body.String())
	}
}

func TestCreateInviteValidation(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "missing hours", body: `{}`},
		{name: "null hours", body: `{"expires_in_hours":null}`},
		{name: "zero hours", body: `{"expires_in_hours":0}`},
		{name: "negative hours", body: `{"expires_in_hours":-1}`},
		{name: "duration overflow by one hour", body: `{"expires_in_hours":` + strconv.FormatInt(maxInviteDurationHours+1, 10) + `}`},
		{name: "max int64 hours", body: `{"expires_in_hours":` + strconv.FormatInt(math.MaxInt64, 10) + `}`},
		{name: "int64 overflow", body: `{"expires_in_hours":9223372036854775808}`},
		{name: "fractional hours", body: `{"expires_in_hours":1.5}`},
		{name: "string hours", body: `{"expires_in_hours":"72"}`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.tokens.principal = auth.Principal{UserID: testAdminID, Role: domain.RoleAdmin}

			rec := env.requestWithBearer(
				http.MethodPost,
				"/api/v1/invites",
				tc.body,
				"Bearer admin-access-token",
			)

			assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")
			if _, _, _, inviteCalls := env.auth.calls(); inviteCalls != 0 {
				t.Fatalf("CreateInvite called %d times, want 0", inviteCalls)
			}
			if len(env.metrics.attempts()) != 0 {
				t.Fatalf("auth attempts = %+v, want none", env.metrics.attempts())
			}
		})
	}
}

func TestCreateInviteAuthorization(t *testing.T) {
	tests := []struct {
		name          string
		authorization string
		tokenErr      error
		role          domain.Role
		wantStatus    int
		wantCode      string
	}{
		{
			name:       "missing bearer token",
			role:       domain.RoleAdmin,
			wantStatus: http.StatusUnauthorized,
			wantCode:   "UNAUTHORIZED",
		},
		{
			name:          "invalid bearer token",
			authorization: "Bearer invalid-token",
			tokenErr:      auth.ErrInvalidAccessToken,
			role:          domain.RoleAdmin,
			wantStatus:    http.StatusUnauthorized,
			wantCode:      "UNAUTHORIZED",
		},
		{
			name:          "regular user forbidden",
			authorization: "Bearer user-token",
			role:          domain.RoleUser,
			wantStatus:    http.StatusForbidden,
			wantCode:      "FORBIDDEN",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.tokens.principal = auth.Principal{UserID: testAdminID, Role: tc.role}
			env.tokens.err = tc.tokenErr

			rec := env.requestWithBearer(
				http.MethodPost,
				"/api/v1/invites",
				`{"expires_in_hours":72}`,
				tc.authorization,
			)

			assertAPIError(t, rec, tc.wantStatus, tc.wantCode)
			if _, _, _, inviteCalls := env.auth.calls(); inviteCalls != 0 {
				t.Fatalf("CreateInvite called %d times, want 0", inviteCalls)
			}
			if len(env.metrics.attempts()) != 0 {
				t.Fatalf("auth attempts = %+v, want none", env.metrics.attempts())
			}
		})
	}
}

func TestCreateInviteServiceFailures(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{
			name:       "validation from service",
			err:        domain.ErrValidation,
			wantStatus: http.StatusBadRequest,
			wantCode:   "VALIDATION_ERROR",
		},
		{
			name:       "unknown service error",
			err:        errors.New("invite persistence failed"),
			wantStatus: http.StatusInternalServerError,
			wantCode:   "INTERNAL_ERROR",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.tokens.principal = auth.Principal{UserID: testAdminID, Role: domain.RoleAdmin}
			env.auth.inviteFn = func(context.Context, uuid.UUID, time.Duration) (domain.InviteCode, error) {
				return domain.InviteCode{}, tc.err
			}

			rec := env.requestWithBearer(
				http.MethodPost,
				"/api/v1/invites",
				`{"expires_in_hours":72}`,
				"Bearer admin-access-token",
			)

			assertAPIError(t, rec, tc.wantStatus, tc.wantCode)
		})
	}
}
