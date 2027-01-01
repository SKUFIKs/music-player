package auth

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

func TestNormalizeUsernameForLookup(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{name: "ascii unchanged", raw: "Disturbancer", want: "Disturbancer"},
		{name: "cyrillic lookalikes", raw: "D\u0456sturb\u0430ncer", want: "Disturbancer"},
		{name: "invisible and whitespace", raw: " \u200bDisturbancer\u200e\n", want: "Disturbancer"},
		{name: "internal spaces preserved", raw: "Disturb ancer", want: "Disturb ancer"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := NormalizeUsernameForLookup(tc.raw); got != tc.want {
				t.Fatalf("NormalizeUsernameForLookup(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestLoginFallsBackToNormalizedUsername(t *testing.T) {
	repo := &fakeRepository{
		findUserByUsernameFn: func(_ context.Context, username string) (domain.User, error) {
			if username == "Disturbancer" {
				return domain.User{
					ID:           uuid.New(),
					Username:     "Disturbancer",
					PasswordHash: mustHashPassword(t, newArgon2Hasher(fastTestArgon2Params()), "secret"),
					Role:         domain.RoleUser,
				}, nil
			}
			return domain.User{}, domain.ErrUserNotFound
		},
		saveRefreshTokenFn: func(context.Context, domain.RefreshToken) error {
			return nil
		},
	}
	service := newTestService(t, repo)
	session, err := service.Login(context.Background(), LoginInput{
		Username: "D\u0456sturb\u0430ncer",
		Password: "secret",
	})
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}
	if session.User.Username != "Disturbancer" || session.AccessToken == "" || session.RefreshToken == "" {
		t.Fatalf("unexpected session: %+v", session)
	}
	if repo.findCalls != 2 {
		t.Fatalf("FindUserByUsername calls = %d, want 2", repo.findCalls)
	}
}
