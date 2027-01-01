package auth

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

func TestNewService(t *testing.T) {
	repo := &fakeRepository{}
	service, err := NewService(repo, serviceTestSecret, 15*time.Minute, 30*24*time.Hour)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	if service == nil {
		t.Fatal("NewService() = nil, want service")
	}
	if service.accessTTL != 15*time.Minute {
		t.Errorf("accessTTL = %s, want %s", service.accessTTL, 15*time.Minute)
	}
	if service.refreshTTL != 30*24*time.Hour {
		t.Errorf("refreshTTL = %s, want %s", service.refreshTTL, 30*24*time.Hour)
	}
	if string(service.secret) != serviceTestSecret {
		t.Error("service secret was not stored")
	}
	if service.hasher == nil || service.random == nil || service.now == nil {
		t.Error("service dependencies are not initialized")
	}

	tests := []struct {
		name       string
		repo       Repository
		secret     string
		accessTTL  time.Duration
		refreshTTL time.Duration
	}{
		{
			name:       "nil repository",
			repo:       nil,
			secret:     serviceTestSecret,
			accessTTL:  time.Minute,
			refreshTTL: time.Hour,
		},
		{
			name:       "empty secret",
			repo:       repo,
			secret:     "",
			accessTTL:  time.Minute,
			refreshTTL: time.Hour,
		},
		{
			name:       "short secret",
			repo:       repo,
			secret:     strings.Repeat("a", minJWTSecretLength-1),
			accessTTL:  time.Minute,
			refreshTTL: time.Hour,
		},
		{
			name:       "zero access ttl",
			repo:       repo,
			secret:     serviceTestSecret,
			accessTTL:  0,
			refreshTTL: time.Hour,
		},
		{
			name:       "negative access ttl",
			repo:       repo,
			secret:     serviceTestSecret,
			accessTTL:  -time.Minute,
			refreshTTL: time.Hour,
		},
		{
			name:       "zero refresh ttl",
			repo:       repo,
			secret:     serviceTestSecret,
			accessTTL:  time.Minute,
			refreshTTL: 0,
		},
		{
			name:       "negative refresh ttl",
			repo:       repo,
			secret:     serviceTestSecret,
			accessTTL:  time.Minute,
			refreshTTL: -time.Hour,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NewService(tt.repo, tt.secret, tt.accessTTL, tt.refreshTTL)
			if err == nil {
				t.Fatal("NewService() error = nil, want error")
			}
			if got != nil {
				t.Errorf("NewService() = %v, want nil service", got)
			}
		})
	}
}

func TestServiceRegisterValidation(t *testing.T) {
	tests := []struct {
		name      string
		input     RegisterInput
		wantParts []string
	}{
		{
			name:      "all fields empty",
			input:     RegisterInput{},
			wantParts: []string{"username", "password", "invite_code"},
		},
		{
			name: "whitespace username",
			input: RegisterInput{
				Username:   " \t ",
				Password:   "secret",
				InviteCode: "INV-123",
			},
			wantParts: []string{"username"},
		},
		{
			name: "whitespace password",
			input: RegisterInput{
				Username:   "alex",
				Password:   "   ",
				InviteCode: "INV-123",
			},
			wantParts: []string{"password"},
		},
		{
			name: "whitespace invite",
			input: RegisterInput{
				Username:   "alex",
				Password:   "secret",
				InviteCode: "\t",
			},
			wantParts: []string{"invite_code"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &fakeRepository{}
			service := newTestService(t, repo)

			session, err := service.Register(context.Background(), tt.input)
			if !errors.Is(err, domain.ErrValidation) {
				t.Fatalf("Register() error = %v, want ErrValidation", err)
			}
			for _, part := range tt.wantParts {
				if !strings.Contains(err.Error(), part) {
					t.Errorf("Register() error = %q, want mention of %q", err, part)
				}
			}
			assertEmptySession(t, session)
			if repo.registerCalls != 0 {
				t.Errorf("RegisterUser calls = %d, want 0", repo.registerCalls)
			}
		})
	}
}

func TestServiceRegisterSuccess(t *testing.T) {
	const password = "s3cret-password"
	tests := []struct {
		name       string
		deviceName string
		wantDevice string
		role       domain.Role
	}{
		{
			name:       "empty device becomes unknown",
			deviceName: "",
			wantDevice: "unknown",
			role:       domain.RoleAdmin,
		},
		{
			name:       "device is preserved",
			deviceName: "Pixel 8",
			wantDevice: "Pixel 8",
			role:       domain.RoleUser,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var gotParams RegisterParams
			repo := &fakeRepository{
				registerUserFn: func(_ context.Context, params RegisterParams) (domain.User, error) {
					gotParams = params
					return domain.User{
						ID:           params.UserID,
						Username:     params.Username,
						PasswordHash: params.PasswordHash,
						Role:         tt.role,
						CreatedAt:    params.Now,
					}, nil
				},
			}
			service := newTestService(t, repo)

			session, err := service.Register(context.Background(), RegisterInput{
				Username:   "alex",
				Password:   password,
				InviteCode: "INV-test-code",
				DeviceName: tt.deviceName,
			})
			if err != nil {
				t.Fatalf("Register() error = %v", err)
			}

			if repo.registerCalls != 1 {
				t.Errorf("RegisterUser calls = %d, want 1", repo.registerCalls)
			}
			if gotParams.UserID == uuid.Nil || gotParams.UserID.Version() != 7 {
				t.Errorf("user id = %s, want non-nil UUIDv7", gotParams.UserID)
			}
			if gotParams.RefreshToken.ID == uuid.Nil || gotParams.RefreshToken.ID.Version() != 7 {
				t.Errorf("refresh token id = %s, want non-nil UUIDv7", gotParams.RefreshToken.ID)
			}
			if gotParams.Username != "alex" {
				t.Errorf("username = %q, want alex", gotParams.Username)
			}
			if gotParams.InviteCode != "INV-test-code" {
				t.Errorf("invite code = %q, want INV-test-code", gotParams.InviteCode)
			}
			if !gotParams.Now.Equal(serviceTestNow) || gotParams.Now.Location() != time.UTC {
				t.Errorf("params.Now = %s, want UTC %s", gotParams.Now, serviceTestNow)
			}
			if gotParams.PasswordHash == password || !strings.HasPrefix(gotParams.PasswordHash, "$argon2id$") {
				t.Fatalf("password hash = %q, want Argon2id PHC hash", gotParams.PasswordHash)
			}
			ok, err := service.hasher.Verify(password, gotParams.PasswordHash)
			if err != nil || !ok {
				t.Fatalf("stored password hash verification = (%v, %v), want (true, nil)", ok, err)
			}

			refresh := gotParams.RefreshToken
			if refresh.UserID != gotParams.UserID {
				t.Errorf("refresh UserID = %s, want %s", refresh.UserID, gotParams.UserID)
			}
			if refresh.DeviceName != tt.wantDevice {
				t.Errorf("refresh DeviceName = %q, want %q", refresh.DeviceName, tt.wantDevice)
			}
			if refresh.TokenHash != hashRefreshToken(session.RefreshToken) {
				t.Errorf("stored refresh hash does not match returned refresh token")
			}
			if refresh.TokenHash == session.RefreshToken {
				t.Fatal("raw refresh token was stored as TokenHash")
			}
			if len(refresh.TokenHash) != 64 {
				t.Errorf("refresh TokenHash length = %d, want 64 hex characters", len(refresh.TokenHash))
			}
			if !refresh.ExpiresAt.Equal(serviceTestNow.Add(30*24*time.Hour)) || refresh.ExpiresAt.Location() != time.UTC {
				t.Errorf("refresh ExpiresAt = %s, want UTC %s", refresh.ExpiresAt, serviceTestNow.Add(30*24*time.Hour))
			}
			if !refresh.CreatedAt.Equal(serviceTestNow) || refresh.RevokedAt != nil {
				t.Errorf("refresh CreatedAt/RevokedAt = %s/%v, want %s/nil", refresh.CreatedAt, refresh.RevokedAt, serviceTestNow)
			}

			if session.User.ID != gotParams.UserID {
				t.Errorf("session user id = %s, want %s", session.User.ID, gotParams.UserID)
			}
			if session.User.Username != "alex" || session.User.Role != tt.role {
				t.Errorf("session user = %+v, want username alex and role %s", session.User, tt.role)
			}
			if session.RefreshToken == "" || session.RefreshToken == refresh.TokenHash {
				t.Fatalf("session refresh token = %q, want non-empty raw token", session.RefreshToken)
			}
			if session.AccessToken == "" {
				t.Fatal("session access token is empty")
			}
			principal, err := service.ParseAccessToken(session.AccessToken)
			if err != nil {
				t.Fatalf("ParseAccessToken() error = %v", err)
			}
			if principal.UserID != session.User.ID || principal.Role != tt.role {
				t.Errorf("principal = %+v, want user %s role %s", principal, session.User.ID, tt.role)
			}
		})
	}
}

func TestServiceRegisterRepositoryErrors(t *testing.T) {
	tests := []struct {
		name string
		want error
	}{
		{name: "invite not found", want: domain.ErrInviteNotFound},
		{name: "invite expired", want: domain.ErrInviteExpired},
		{name: "invite already used", want: domain.ErrInviteAlreadyUsed},
		{name: "username taken", want: domain.ErrUsernameTaken},
		{name: "storage failure", want: errors.New("database unavailable")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &fakeRepository{
				registerUserFn: func(context.Context, RegisterParams) (domain.User, error) {
					return domain.User{}, tt.want
				},
			}
			service := newTestService(t, repo)

			session, err := service.Register(context.Background(), RegisterInput{
				Username:   "alex",
				Password:   "secret",
				InviteCode: "INV-123",
			})
			if err != tt.want {
				t.Fatalf("Register() error = %v, want exact %v", err, tt.want)
			}
			assertEmptySession(t, session)
			if repo.registerCalls != 1 {
				t.Errorf("RegisterUser calls = %d, want 1", repo.registerCalls)
			}
		})
	}
}

func TestServiceRegisterHashAndRandomErrors(t *testing.T) {
	input := RegisterInput{
		Username:   "alex",
		Password:   "secret",
		InviteCode: "INV-123",
	}

	t.Run("salt generation", func(t *testing.T) {
		repo := &fakeRepository{}
		service := newTestService(t, repo)
		service.hasher.random = failingReader{err: errRandomSource}

		session, err := service.Register(context.Background(), input)
		if !errors.Is(err, errRandomSource) {
			t.Fatalf("Register() error = %v, want wrapped errRandomSource", err)
		}
		assertEmptySession(t, session)
		if repo.registerCalls != 0 {
			t.Errorf("RegisterUser calls = %d, want 0", repo.registerCalls)
		}
	})

	t.Run("refresh token generation", func(t *testing.T) {
		repo := &fakeRepository{}
		service := newTestService(t, repo)
		service.random = failingReader{err: errRandomSource}

		session, err := service.Register(context.Background(), input)
		if !errors.Is(err, errRandomSource) {
			t.Fatalf("Register() error = %v, want wrapped errRandomSource", err)
		}
		assertEmptySession(t, session)
		if repo.registerCalls != 0 {
			t.Errorf("RegisterUser calls = %d, want 0", repo.registerCalls)
		}
	})
}

func TestServiceLoginValidation(t *testing.T) {
	tests := []struct {
		name      string
		input     LoginInput
		wantParts []string
	}{
		{
			name:      "all fields empty",
			input:     LoginInput{},
			wantParts: []string{"username", "password"},
		},
		{
			name:      "whitespace username",
			input:     LoginInput{Username: " ", Password: "secret"},
			wantParts: []string{"username"},
		},
		{
			name:      "whitespace password",
			input:     LoginInput{Username: "alex", Password: "\t"},
			wantParts: []string{"password"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &fakeRepository{}
			service := newTestService(t, repo)

			session, err := service.Login(context.Background(), tt.input)
			if !errors.Is(err, domain.ErrValidation) {
				t.Fatalf("Login() error = %v, want ErrValidation", err)
			}
			for _, part := range tt.wantParts {
				if !strings.Contains(err.Error(), part) {
					t.Errorf("Login() error = %q, want mention of %q", err, part)
				}
			}
			assertEmptySession(t, session)
			if repo.findCalls != 0 {
				t.Errorf("FindUserByUsername calls = %d, want 0", repo.findCalls)
			}
		})
	}
}

func TestServiceLoginSuccess(t *testing.T) {
	const password = "s3cret-password"
	tests := []struct {
		name       string
		deviceName string
		wantDevice string
	}{
		{name: "empty device becomes unknown", deviceName: "", wantDevice: "unknown"},
		{name: "device is preserved", deviceName: "Pixel 8", wantDevice: "Pixel 8"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var (
				user          domain.User
				foundUsername string
				savedToken    domain.RefreshToken
			)
			repo := &fakeRepository{
				findUserByUsernameFn: func(_ context.Context, username string) (domain.User, error) {
					foundUsername = username
					return user, nil
				},
				saveRefreshTokenFn: func(_ context.Context, token domain.RefreshToken) error {
					savedToken = token
					return nil
				},
			}
			service := newTestService(t, repo)
			user = domain.User{
				ID:           uuid.Must(uuid.NewV7()),
				Username:     "alex",
				PasswordHash: mustHashPassword(t, service.hasher, password),
				Role:         domain.RoleUser,
				CreatedAt:    serviceTestNow,
			}

			session, err := service.Login(context.Background(), LoginInput{
				Username:   "alex",
				Password:   password,
				DeviceName: tt.deviceName,
			})
			if err != nil {
				t.Fatalf("Login() error = %v", err)
			}
			if repo.findCalls != 1 || repo.saveCalls != 1 {
				t.Errorf("repository calls = find:%d save:%d, want 1/1", repo.findCalls, repo.saveCalls)
			}
			if foundUsername != "alex" {
				t.Errorf("FindUserByUsername username = %q, want alex", foundUsername)
			}
			if session.User != user {
				t.Errorf("session.User = %+v, want %+v", session.User, user)
			}
			if session.AccessToken == "" || session.RefreshToken == "" {
				t.Fatal("session tokens must not be empty")
			}
			if savedToken.ID == uuid.Nil || savedToken.ID.Version() != 7 {
				t.Errorf("saved refresh id = %s, want non-nil UUIDv7", savedToken.ID)
			}
			if savedToken.UserID != user.ID {
				t.Errorf("saved refresh UserID = %s, want %s", savedToken.UserID, user.ID)
			}
			if savedToken.DeviceName != tt.wantDevice {
				t.Errorf("saved refresh DeviceName = %q, want %q", savedToken.DeviceName, tt.wantDevice)
			}
			if savedToken.TokenHash != hashRefreshToken(session.RefreshToken) {
				t.Error("saved refresh hash does not match returned refresh token")
			}
			if savedToken.TokenHash == session.RefreshToken {
				t.Fatal("raw refresh token was passed to storage")
			}
			if !savedToken.ExpiresAt.Equal(serviceTestNow.Add(30*24*time.Hour)) || savedToken.ExpiresAt.Location() != time.UTC {
				t.Errorf("saved refresh ExpiresAt = %s, want UTC %s", savedToken.ExpiresAt, serviceTestNow.Add(30*24*time.Hour))
			}
			if !savedToken.CreatedAt.Equal(serviceTestNow) || savedToken.RevokedAt != nil {
				t.Errorf("saved refresh CreatedAt/RevokedAt = %s/%v, want %s/nil", savedToken.CreatedAt, savedToken.RevokedAt, serviceTestNow)
			}

			principal, err := service.ParseAccessToken(session.AccessToken)
			if err != nil {
				t.Fatalf("ParseAccessToken() error = %v", err)
			}
			if principal.UserID != user.ID || principal.Role != user.Role {
				t.Errorf("principal = %+v, want user %s role %s", principal, user.ID, user.Role)
			}
		})
	}
}

func TestServiceLoginErrors(t *testing.T) {
	const password = "s3cret-password"
	errStorage := errors.New("database unavailable")

	tests := []struct {
		name         string
		findErr      error
		storedHash   func(*testing.T, *Service) string
		password     string
		wantErr      error
		wantFindCall int
	}{
		{
			name:         "user not found",
			findErr:      domain.ErrUserNotFound,
			storedHash:   func(*testing.T, *Service) string { return "" },
			password:     password,
			wantErr:      domain.ErrInvalidCredentials,
			wantFindCall: 1,
		},
		{
			name:         "wrapped user not found",
			findErr:      fmt.Errorf("lookup: %w", domain.ErrUserNotFound),
			storedHash:   func(*testing.T, *Service) string { return "" },
			password:     password,
			wantErr:      domain.ErrInvalidCredentials,
			wantFindCall: 1,
		},
		{
			name:         "find storage error",
			findErr:      errStorage,
			storedHash:   func(*testing.T, *Service) string { return "" },
			password:     password,
			wantErr:      errStorage,
			wantFindCall: 1,
		},
		{
			name:         "wrong password",
			storedHash:   func(t *testing.T, s *Service) string { return mustHashPassword(t, s.hasher, password) },
			password:     "wrong-password",
			wantErr:      domain.ErrInvalidCredentials,
			wantFindCall: 1,
		},
		{
			name:         "corrupted password hash",
			storedHash:   func(*testing.T, *Service) string { return "$argon2id$broken" },
			password:     password,
			wantErr:      domain.ErrInvalidCredentials,
			wantFindCall: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var user domain.User
			repo := &fakeRepository{
				findUserByUsernameFn: func(context.Context, string) (domain.User, error) {
					if tt.findErr != nil {
						return domain.User{}, tt.findErr
					}
					return user, nil
				},
				saveRefreshTokenFn: func(context.Context, domain.RefreshToken) error {
					t.Fatal("SaveRefreshToken must not be called")
					return nil
				},
			}
			service := newTestService(t, repo)
			user = domain.User{
				ID:           uuid.Must(uuid.NewV7()),
				Username:     "alex",
				PasswordHash: tt.storedHash(t, service),
				Role:         domain.RoleUser,
			}

			session, err := service.Login(context.Background(), LoginInput{
				Username: "alex",
				Password: tt.password,
			})
			if err != tt.wantErr {
				t.Fatalf("Login() error = %v, want exact %v", err, tt.wantErr)
			}
			assertEmptySession(t, session)
			if repo.findCalls != tt.wantFindCall {
				t.Errorf("FindUserByUsername calls = %d, want %d", repo.findCalls, tt.wantFindCall)
			}
			if repo.saveCalls != 0 {
				t.Errorf("SaveRefreshToken calls = %d, want 0", repo.saveCalls)
			}
		})
	}
}

func TestServiceLoginSaveAndRandomErrors(t *testing.T) {
	const password = "s3cret-password"
	errSave := errors.New("cannot save refresh token")

	newUser := func(t *testing.T, service *Service) domain.User {
		t.Helper()
		return domain.User{
			ID:           uuid.Must(uuid.NewV7()),
			Username:     "alex",
			PasswordHash: mustHashPassword(t, service.hasher, password),
			Role:         domain.RoleUser,
		}
	}

	t.Run("save refresh token", func(t *testing.T) {
		var user domain.User
		repo := &fakeRepository{
			findUserByUsernameFn: func(context.Context, string) (domain.User, error) {
				return user, nil
			},
			saveRefreshTokenFn: func(context.Context, domain.RefreshToken) error {
				return errSave
			},
		}
		service := newTestService(t, repo)
		user = newUser(t, service)

		session, err := service.Login(context.Background(), LoginInput{
			Username: "alex",
			Password: password,
		})
		if err != errSave {
			t.Fatalf("Login() error = %v, want exact %v", err, errSave)
		}
		assertEmptySession(t, session)
		if repo.saveCalls != 1 {
			t.Errorf("SaveRefreshToken calls = %d, want 1", repo.saveCalls)
		}
	})

	t.Run("refresh token generation", func(t *testing.T) {
		var user domain.User
		repo := &fakeRepository{
			findUserByUsernameFn: func(context.Context, string) (domain.User, error) {
				return user, nil
			},
		}
		service := newTestService(t, repo)
		user = newUser(t, service)
		service.random = failingReader{err: errRandomSource}

		session, err := service.Login(context.Background(), LoginInput{
			Username: "alex",
			Password: password,
		})
		if !errors.Is(err, errRandomSource) {
			t.Fatalf("Login() error = %v, want wrapped errRandomSource", err)
		}
		assertEmptySession(t, session)
		if repo.saveCalls != 0 {
			t.Errorf("SaveRefreshToken calls = %d, want 0", repo.saveCalls)
		}
	})

	t.Run("access token generation for invalid repository user", func(t *testing.T) {
		var user domain.User
		repo := &fakeRepository{
			findUserByUsernameFn: func(context.Context, string) (domain.User, error) {
				return user, nil
			},
			saveRefreshTokenFn: func(context.Context, domain.RefreshToken) error {
				t.Fatal("SaveRefreshToken must not be called")
				return nil
			},
		}
		service := newTestService(t, repo)
		user = newUser(t, service)
		user.Role = domain.Role("unknown")

		session, err := service.Login(context.Background(), LoginInput{
			Username: "alex",
			Password: password,
		})
		if err == nil {
			t.Fatal("Login() error = nil, want access token role error")
		}
		assertEmptySession(t, session)
		if repo.saveCalls != 0 {
			t.Errorf("SaveRefreshToken calls = %d, want 0", repo.saveCalls)
		}
	})
}

func TestServiceRefreshSuccess(t *testing.T) {
	userID := uuid.Must(uuid.NewV7())
	user := domain.User{ID: userID, Username: "alex", Role: domain.RoleUser}
	var (
		gotOldHash string
		gotNew     domain.RefreshToken
		gotNow     time.Time
	)
	repo := &fakeRepository{
		rotateRefreshTokenFn: func(
			_ context.Context,
			oldHash string,
			newToken domain.RefreshToken,
			now time.Time,
		) (domain.User, error) {
			gotOldHash = oldHash
			gotNew = newToken
			gotNow = now
			return user, nil
		},
	}
	service := newTestService(t, repo)
	const oldRawToken = "old-refresh-token"

	pair, err := service.Refresh(context.Background(), oldRawToken)
	if err != nil {
		t.Fatalf("Refresh() error = %v", err)
	}
	if repo.rotateCalls != 1 {
		t.Errorf("RotateRefreshToken calls = %d, want 1", repo.rotateCalls)
	}
	if gotOldHash != hashRefreshToken(oldRawToken) {
		t.Errorf("old hash = %q, want %q", gotOldHash, hashRefreshToken(oldRawToken))
	}
	if !gotNow.Equal(serviceTestNow) || gotNow.Location() != time.UTC {
		t.Errorf("now = %s, want UTC %s", gotNow, serviceTestNow)
	}
	if gotNew.ID == uuid.Nil || gotNew.ID.Version() != 7 {
		t.Errorf("new refresh id = %s, want non-nil UUIDv7", gotNew.ID)
	}
	if gotNew.UserID != uuid.Nil || gotNew.DeviceName != "" {
		t.Errorf("new refresh UserID/DeviceName = %s/%q, want zero values for repository to fill", gotNew.UserID, gotNew.DeviceName)
	}
	if gotNew.TokenHash != hashRefreshToken(pair.RefreshToken) {
		t.Error("new refresh hash does not match returned refresh token")
	}
	if gotNew.TokenHash == gotOldHash {
		t.Fatal("refresh token hash was not rotated")
	}
	if gotNew.TokenHash == pair.RefreshToken {
		t.Fatal("raw refresh token was passed to repository")
	}
	if !gotNew.CreatedAt.Equal(serviceTestNow) || !gotNew.ExpiresAt.Equal(serviceTestNow.Add(30*24*time.Hour)) {
		t.Errorf("new refresh times = %s/%s, want %s/%s", gotNew.CreatedAt, gotNew.ExpiresAt, serviceTestNow, serviceTestNow.Add(30*24*time.Hour))
	}
	if gotNew.ExpiresAt.Location() != time.UTC {
		t.Errorf("new refresh ExpiresAt location = %s, want UTC", gotNew.ExpiresAt.Location())
	}
	if gotNew.RevokedAt != nil {
		t.Errorf("new refresh RevokedAt = %v, want nil", gotNew.RevokedAt)
	}
	if pair.RefreshToken == "" || pair.RefreshToken == oldRawToken {
		t.Fatalf("new raw refresh token = %q, want fresh token", pair.RefreshToken)
	}
	if pair.AccessToken == "" {
		t.Fatal("new access token is empty")
	}
	principal, err := service.ParseAccessToken(pair.AccessToken)
	if err != nil {
		t.Fatalf("ParseAccessToken() error = %v", err)
	}
	if principal.UserID != userID || principal.Role != domain.RoleUser {
		t.Errorf("principal = %+v, want user %s role %s", principal, userID, domain.RoleUser)
	}
}

func TestServiceRefreshErrors(t *testing.T) {
	errStorage := errors.New("database unavailable")

	tests := []struct {
		name    string
		wantErr error
	}{
		{name: "invalid refresh token", wantErr: domain.ErrRefreshTokenInvalid},
		{name: "storage failure", wantErr: errStorage},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &fakeRepository{
				rotateRefreshTokenFn: func(context.Context, string, domain.RefreshToken, time.Time) (domain.User, error) {
					return domain.User{}, tt.wantErr
				},
			}
			service := newTestService(t, repo)

			pair, err := service.Refresh(context.Background(), "old-token")
			if err != tt.wantErr {
				t.Fatalf("Refresh() error = %v, want exact %v", err, tt.wantErr)
			}
			if pair != (TokenPair{}) {
				t.Errorf("Refresh() pair = %+v on error, want zero value", pair)
			}
			if repo.rotateCalls != 1 {
				t.Errorf("RotateRefreshToken calls = %d, want 1", repo.rotateCalls)
			}
		})
	}

	t.Run("empty token", func(t *testing.T) {
		for _, raw := range []string{"", "   "} {
			repo := &fakeRepository{}
			service := newTestService(t, repo)

			pair, err := service.Refresh(context.Background(), raw)
			if err != domain.ErrRefreshTokenInvalid {
				t.Fatalf("Refresh(%q) error = %v, want exact ErrRefreshTokenInvalid", raw, err)
			}
			if pair != (TokenPair{}) {
				t.Errorf("Refresh(%q) pair = %+v, want zero value", raw, pair)
			}
			if repo.rotateCalls != 0 {
				t.Errorf("RotateRefreshToken calls = %d, want 0", repo.rotateCalls)
			}
		}
	})

	t.Run("random source failure", func(t *testing.T) {
		repo := &fakeRepository{}
		service := newTestService(t, repo)
		service.random = failingReader{err: errRandomSource}

		pair, err := service.Refresh(context.Background(), "old-token")
		if !errors.Is(err, errRandomSource) {
			t.Fatalf("Refresh() error = %v, want wrapped errRandomSource", err)
		}
		if pair != (TokenPair{}) {
			t.Errorf("Refresh() pair = %+v, want zero value", pair)
		}
		if repo.rotateCalls != 0 {
			t.Errorf("RotateRefreshToken calls = %d, want 0", repo.rotateCalls)
		}
	})

	t.Run("invalid user returned by repository", func(t *testing.T) {
		repo := &fakeRepository{
			rotateRefreshTokenFn: func(context.Context, string, domain.RefreshToken, time.Time) (domain.User, error) {
				return domain.User{ID: uuid.Must(uuid.NewV7()), Role: domain.Role("unknown")}, nil
			},
		}
		service := newTestService(t, repo)

		pair, err := service.Refresh(context.Background(), "old-token")
		if err == nil {
			t.Fatal("Refresh() error = nil, want access token role error")
		}
		if pair != (TokenPair{}) {
			t.Errorf("Refresh() pair = %+v, want zero value", pair)
		}
		if repo.rotateCalls != 1 {
			t.Errorf("RotateRefreshToken calls = %d, want 1", repo.rotateCalls)
		}
	})
}

func TestServiceRefreshRotationCycle(t *testing.T) {
	repo := newRotatingRepository()
	service := newTestService(t, repo)
	current := serviceTestNow
	service.now = func() time.Time { return current }

	session, err := service.Register(context.Background(), RegisterInput{
		Username:   "alex",
		Password:   "secret",
		InviteCode: "INV-bootstrap",
		DeviceName: "Pixel 8",
	})
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	firstRaw := session.RefreshToken
	if _, ok := repo.tokens[firstRaw]; ok {
		t.Fatal("repository map contains the raw refresh token as a key")
	}
	if _, ok := repo.tokens[hashRefreshToken(firstRaw)]; !ok {
		t.Fatal("repository does not contain the first refresh token hash")
	}

	current = serviceTestNow.Add(time.Minute)
	secondPair, err := service.Refresh(context.Background(), firstRaw)
	if err != nil {
		t.Fatalf("first Refresh() error = %v", err)
	}
	if len(repo.tokens) != 2 {
		t.Fatalf("stored tokens after first refresh = %d, want 2", len(repo.tokens))
	}
	firstStored := repo.tokens[hashRefreshToken(firstRaw)]
	if firstStored == nil || firstStored.token.RevokedAt == nil || !firstStored.token.RevokedAt.Equal(current) {
		t.Fatalf("first token RevokedAt = %+v, want %s", firstStored, current)
	}
	secondStored := repo.tokens[hashRefreshToken(secondPair.RefreshToken)]
	if secondStored == nil {
		t.Fatal("second refresh token is not stored")
	}
	if secondStored.token.UserID != session.User.ID || secondStored.token.DeviceName != "Pixel 8" {
		t.Errorf("rotated token identity = %s/%q, want %s/%q", secondStored.token.UserID, secondStored.token.DeviceName, session.User.ID, "Pixel 8")
	}
	if !secondStored.token.CreatedAt.Equal(current) || !secondStored.token.ExpiresAt.Equal(current.Add(30*24*time.Hour)) {
		t.Errorf("second token times = %s/%s, want %s/%s", secondStored.token.CreatedAt, secondStored.token.ExpiresAt, current, current.Add(30*24*time.Hour))
	}
	if secondPair.RefreshToken == firstRaw {
		t.Fatal("refresh token was not rotated")
	}
	principal, err := service.ParseAccessToken(secondPair.AccessToken)
	if err != nil {
		t.Fatalf("ParseAccessToken(secondPair) error = %v", err)
	}
	if principal.UserID != session.User.ID || principal.Role != session.User.Role {
		t.Errorf("principal = %+v, want user %s role %s", principal, session.User.ID, session.User.Role)
	}

	current = current.Add(time.Minute)
	thirdPair, err := service.Refresh(context.Background(), secondPair.RefreshToken)
	if err != nil {
		t.Fatalf("second Refresh() error = %v", err)
	}
	if len(repo.tokens) != 3 {
		t.Fatalf("stored tokens after second refresh = %d, want 3", len(repo.tokens))
	}
	if thirdPair.RefreshToken == secondPair.RefreshToken || thirdPair.RefreshToken == firstRaw {
		t.Fatal("third refresh token is not unique")
	}
	if secondStored.token.RevokedAt == nil || !secondStored.token.RevokedAt.Equal(current) {
		t.Errorf("second token RevokedAt = %v, want %s", secondStored.token.RevokedAt, current)
	}
	thirdStored := repo.tokens[hashRefreshToken(thirdPair.RefreshToken)]
	if thirdStored == nil || thirdStored.token.UserID != session.User.ID || thirdStored.token.DeviceName != "Pixel 8" {
		t.Fatalf("third token was not stored with copied identity: %+v", thirdStored)
	}
	if _, err := service.ParseAccessToken(thirdPair.AccessToken); err != nil {
		t.Fatalf("ParseAccessToken(thirdPair) error = %v", err)
	}

	for _, stale := range []string{firstRaw, secondPair.RefreshToken} {
		pair, err := service.Refresh(context.Background(), stale)
		if err != domain.ErrRefreshTokenInvalid {
			t.Fatalf("Refresh(revoked token) error = %v, want exact ErrRefreshTokenInvalid", err)
		}
		if pair != (TokenPair{}) {
			t.Errorf("Refresh(revoked token) pair = %+v, want zero value", pair)
		}
	}
	if len(repo.tokens) != 3 {
		t.Errorf("replaying revoked tokens changed stored token count: %d, want 3", len(repo.tokens))
	}

	current = current.Add(30*24*time.Hour + time.Second)
	pair, err := service.Refresh(context.Background(), thirdPair.RefreshToken)
	if err != domain.ErrRefreshTokenInvalid {
		t.Fatalf("Refresh(expired token) error = %v, want exact ErrRefreshTokenInvalid", err)
	}
	if pair != (TokenPair{}) {
		t.Errorf("Refresh(expired token) pair = %+v, want zero value", pair)
	}
}

func TestServiceCreateInviteValidation(t *testing.T) {
	validUser := uuid.Must(uuid.NewV7())
	tests := []struct {
		name      string
		createdBy uuid.UUID
		expiresIn time.Duration
		wantParts []string
	}{
		{
			name:      "nil creator",
			createdBy: uuid.Nil,
			expiresIn: time.Hour,
			wantParts: []string{"created_by"},
		},
		{
			name:      "zero expiry",
			createdBy: validUser,
			expiresIn: 0,
			wantParts: []string{"expires_in"},
		},
		{
			name:      "negative expiry",
			createdBy: validUser,
			expiresIn: -time.Hour,
			wantParts: []string{"expires_in"},
		},
		{
			name:      "both invalid",
			createdBy: uuid.Nil,
			expiresIn: 0,
			wantParts: []string{"created_by", "expires_in"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &fakeRepository{}
			service := newTestService(t, repo)

			invite, err := service.CreateInvite(context.Background(), tt.createdBy, tt.expiresIn)
			if !errors.Is(err, domain.ErrValidation) {
				t.Fatalf("CreateInvite() error = %v, want ErrValidation", err)
			}
			for _, part := range tt.wantParts {
				if !strings.Contains(err.Error(), part) {
					t.Errorf("CreateInvite() error = %q, want mention of %q", err, part)
				}
			}
			if invite != (domain.InviteCode{}) {
				t.Errorf("CreateInvite() = %+v, want zero invite", invite)
			}
			if repo.createInviteCalls != 0 {
				t.Errorf("CreateInvite repository calls = %d, want 0", repo.createInviteCalls)
			}
		})
	}
}

func TestServiceCreateInviteSuccess(t *testing.T) {
	createdBy := uuid.Must(uuid.NewV7())
	localNow := time.Date(2026, 12, 25, 15, 0, 0, 0, time.FixedZone("UTC+3", 3*60*60))
	const ttl = 72 * time.Hour

	var stored []domain.InviteCode
	repo := &fakeRepository{
		createInviteFn: func(_ context.Context, invite domain.InviteCode) error {
			stored = append(stored, invite)
			return nil
		},
	}
	service := newTestService(t, repo)
	service.now = func() time.Time { return localNow }

	invite, err := service.CreateInvite(context.Background(), createdBy, ttl)
	if err != nil {
		t.Fatalf("CreateInvite() error = %v", err)
	}
	if repo.createInviteCalls != 1 {
		t.Errorf("CreateInvite repository calls = %d, want 1", repo.createInviteCalls)
	}
	wantNow := localNow.UTC()
	if !invite.CreatedAt.Equal(wantNow) || invite.CreatedAt.Location() != time.UTC {
		t.Errorf("CreatedAt = %s, want UTC %s", invite.CreatedAt, wantNow)
	}
	if !invite.ExpiresAt.Equal(wantNow.Add(ttl)) || invite.ExpiresAt.Location() != time.UTC {
		t.Errorf("ExpiresAt = %s, want UTC %s", invite.ExpiresAt, wantNow.Add(ttl))
	}
	if invite.CreatedBy == nil || *invite.CreatedBy != createdBy {
		t.Fatalf("CreatedBy = %v, want %s", invite.CreatedBy, createdBy)
	}
	if invite.CreatedBy == &createdBy {
		t.Error("CreatedBy points at the caller's variable instead of a copy")
	}
	if invite.UsedBy != nil || invite.UsedAt != nil {
		t.Errorf("new invite has UsedBy/UsedAt = %v/%v, want nil/nil", invite.UsedBy, invite.UsedAt)
	}
	if !strings.HasPrefix(invite.Code, "INV-") {
		t.Errorf("invite code = %q, want INV- prefix", invite.Code)
	}
	randomPart, err := hex.DecodeString(strings.TrimPrefix(invite.Code, "INV-"))
	if err != nil {
		t.Fatalf("invite code suffix is not hex: %v", err)
	}
	if len(randomPart) != inviteCodeEntropyBytes {
		t.Errorf("invite code entropy length = %d, want %d", len(randomPart), inviteCodeEntropyBytes)
	}
	if len(stored) != 1 {
		t.Fatalf("stored invites = %d, want 1", len(stored))
	}
	if stored[0].Code != invite.Code ||
		stored[0].CreatedBy == nil || *stored[0].CreatedBy != createdBy ||
		!stored[0].CreatedAt.Equal(invite.CreatedAt) ||
		!stored[0].ExpiresAt.Equal(invite.ExpiresAt) {
		t.Errorf("stored invite = %+v, want %+v", stored[0], invite)
	}

	createdBy = uuid.Nil
	if invite.CreatedBy == nil || *invite.CreatedBy == uuid.Nil {
		t.Error("CreatedBy changed after caller mutated its variable")
	}

	second, err := service.CreateInvite(context.Background(), uuid.Must(uuid.NewV7()), ttl)
	if err != nil {
		t.Fatalf("second CreateInvite() error = %v", err)
	}
	if second.Code == invite.Code {
		t.Fatal("two generated invite codes are identical")
	}
	if repo.createInviteCalls != 2 {
		t.Errorf("CreateInvite repository calls = %d, want 2", repo.createInviteCalls)
	}
}

func TestServiceCreateInviteErrors(t *testing.T) {
	createdBy := uuid.Must(uuid.NewV7())
	errSave := errors.New("cannot save invite")

	t.Run("random source failure", func(t *testing.T) {
		repo := &fakeRepository{}
		service := newTestService(t, repo)
		service.random = failingReader{err: errRandomSource}

		invite, err := service.CreateInvite(context.Background(), createdBy, time.Hour)
		if !errors.Is(err, errRandomSource) {
			t.Fatalf("CreateInvite() error = %v, want wrapped errRandomSource", err)
		}
		if invite != (domain.InviteCode{}) {
			t.Errorf("CreateInvite() = %+v, want zero invite", invite)
		}
		if repo.createInviteCalls != 0 {
			t.Errorf("CreateInvite repository calls = %d, want 0", repo.createInviteCalls)
		}
	})

	t.Run("repository failure", func(t *testing.T) {
		repo := &fakeRepository{
			createInviteFn: func(context.Context, domain.InviteCode) error {
				return errSave
			},
		}
		service := newTestService(t, repo)

		invite, err := service.CreateInvite(context.Background(), createdBy, time.Hour)
		if err != errSave {
			t.Fatalf("CreateInvite() error = %v, want exact %v", err, errSave)
		}
		if invite != (domain.InviteCode{}) {
			t.Errorf("CreateInvite() = %+v, want zero invite", invite)
		}
		if repo.createInviteCalls != 1 {
			t.Errorf("CreateInvite repository calls = %d, want 1", repo.createInviteCalls)
		}
	})
}

func TestServiceParseAccessToken(t *testing.T) {
	repo := &fakeRepository{}
	service := newTestService(t, repo)
	current := serviceTestNow
	service.now = func() time.Time { return current }
	userID := uuid.Must(uuid.NewV7())

	raw, err := issueAccessToken(service.secret, userID, domain.RoleAdmin, current, service.accessTTL)
	if err != nil {
		t.Fatalf("issueAccessToken() error = %v", err)
	}
	principal, err := service.ParseAccessToken(raw)
	if err != nil {
		t.Fatalf("ParseAccessToken() error = %v", err)
	}
	if principal.UserID != userID || principal.Role != domain.RoleAdmin {
		t.Errorf("principal = %+v, want user %s role admin", principal, userID)
	}

	current = current.Add(service.accessTTL)
	if _, err := service.ParseAccessToken(raw); !errors.Is(err, ErrInvalidAccessToken) {
		t.Fatalf("ParseAccessToken(expired) error = %v, want ErrInvalidAccessToken", err)
	}
	if _, err := service.ParseAccessToken("garbage"); !errors.Is(err, ErrInvalidAccessToken) {
		t.Fatalf("ParseAccessToken(garbage) error = %v, want ErrInvalidAccessToken", err)
	}
}

func TestServiceCurrentUserSuccess(t *testing.T) {
	userID := uuid.Must(uuid.NewV7())
	want := domain.User{
		ID:           userID,
		Username:     "alex",
		PasswordHash: "stored-hash",
		Role:         domain.RoleAdmin,
		CreatedAt:    serviceTestNow,
	}
	var gotID uuid.UUID
	repo := &fakeRepository{
		findUserByIDFn: func(_ context.Context, id uuid.UUID) (domain.User, error) {
			gotID = id
			return want, nil
		},
	}
	service := newTestService(t, repo)

	got, err := service.CurrentUser(context.Background(), userID)
	if err != nil {
		t.Fatalf("CurrentUser() error = %v", err)
	}
	if got != want {
		t.Errorf("CurrentUser() = %+v, want %+v", got, want)
	}
	if gotID != userID {
		t.Errorf("FindUserByID id = %s, want %s", gotID, userID)
	}
	if repo.findIDCalls != 1 {
		t.Errorf("FindUserByID calls = %d, want 1", repo.findIDCalls)
	}
}

func TestServiceCurrentUserErrors(t *testing.T) {
	errStorage := errors.New("database unavailable")
	userID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name    string
		id      uuid.UUID
		repoErr error
		wantErr error
		calls   int
	}{
		{
			name:    "nil user id",
			id:      uuid.Nil,
			wantErr: domain.ErrValidation,
		},
		{
			name:    "user not found",
			id:      userID,
			repoErr: domain.ErrUserNotFound,
			wantErr: domain.ErrUserNotFound,
			calls:   1,
		},
		{
			name:    "wrapped user not found",
			id:      userID,
			repoErr: fmt.Errorf("lookup: %w", domain.ErrUserNotFound),
			wantErr: domain.ErrUserNotFound,
			calls:   1,
		},
		{
			name:    "storage failure",
			id:      userID,
			repoErr: errStorage,
			wantErr: errStorage,
			calls:   1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &fakeRepository{
				findUserByIDFn: func(context.Context, uuid.UUID) (domain.User, error) {
					return domain.User{}, tt.repoErr
				},
			}
			service := newTestService(t, repo)

			got, err := service.CurrentUser(context.Background(), tt.id)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("CurrentUser() error = %v, want %v", err, tt.wantErr)
			}
			if got != (domain.User{}) {
				t.Errorf("CurrentUser() = %+v, want zero user on error", got)
			}
			if repo.findIDCalls != tt.calls {
				t.Errorf("FindUserByID calls = %d, want %d", repo.findIDCalls, tt.calls)
			}
		})
	}
}

func TestNormalizeDeviceName(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{input: "", want: "unknown"},
		{input: "   ", want: "unknown"},
		{input: "\t\n", want: "unknown"},
		{input: "Pixel 8", want: "Pixel 8"},
	}
	for _, tt := range tests {
		if got := normalizeDeviceName(tt.input); got != tt.want {
			t.Errorf("normalizeDeviceName(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func assertEmptySession(t *testing.T, session Session) {
	t.Helper()
	if session.User != (domain.User{}) || session.AccessToken != "" || session.RefreshToken != "" {
		t.Errorf("session = %+v, want zero value", session)
	}
}

type rotatingRepository struct {
	user   domain.User
	tokens map[string]*storedRefreshToken
}

type storedRefreshToken struct {
	token domain.RefreshToken
}

func newRotatingRepository() *rotatingRepository {
	return &rotatingRepository{tokens: make(map[string]*storedRefreshToken)}
}

func (r *rotatingRepository) RegisterUser(_ context.Context, params RegisterParams) (domain.User, error) {
	r.user = domain.User{
		ID:           params.UserID,
		Username:     params.Username,
		PasswordHash: params.PasswordHash,
		Role:         domain.RoleAdmin,
		CreatedAt:    params.Now,
	}
	token := params.RefreshToken
	r.tokens[token.TokenHash] = &storedRefreshToken{token: token}
	return r.user, nil
}

func (r *rotatingRepository) FindUserByUsername(context.Context, string) (domain.User, error) {
	return domain.User{}, errUnexpectedCall
}

func (r *rotatingRepository) CheckInvite(context.Context, string, time.Time) error {
	return nil
}

func (r *rotatingRepository) FindUserByID(context.Context, uuid.UUID) (domain.User, error) {
	return domain.User{}, errUnexpectedCall
}

func (r *rotatingRepository) SaveRefreshToken(context.Context, domain.RefreshToken) error {
	return errUnexpectedCall
}

func (r *rotatingRepository) RotateRefreshToken(
	_ context.Context,
	oldTokenHash string,
	newToken domain.RefreshToken,
	now time.Time,
) (domain.User, error) {
	old, ok := r.tokens[oldTokenHash]
	if !ok || old.token.RevokedAt != nil || !now.Before(old.token.ExpiresAt) {
		return domain.User{}, domain.ErrRefreshTokenInvalid
	}

	revokedAt := now
	old.token.RevokedAt = &revokedAt
	newToken.UserID = old.token.UserID
	newToken.DeviceName = old.token.DeviceName
	r.tokens[newToken.TokenHash] = &storedRefreshToken{token: newToken}
	return r.user, nil
}

func (r *rotatingRepository) CreateInvite(context.Context, domain.InviteCode) error {
	return errUnexpectedCall
}
