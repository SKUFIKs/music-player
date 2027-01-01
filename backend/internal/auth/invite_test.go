package auth

import (
	"context"
	"testing"
	"time"

	"music-player-backend/internal/domain"
)

func TestNormalizeInviteCode(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "canonical hex",
			raw:  "INV-6f51b1cde6ff9b415f246e4bc726ff7c",
			want: "INV-6f51b1cde6ff9b415f246e4bc726ff7c",
		},
		{
			name: "spaces invisible formatting and uppercase hex",
			raw:  " \u200b inv-6F51B1CDE6FF9B415F246E4BC726FF7C\u200e\n",
			want: "INV-6f51b1cde6ff9b415f246e4bc726ff7c",
		},
		{
			name: "cyrillic lookalike in hex suffix",
			raw:  "INV-d\u04413291d77879712b7758367b3a99637b",
			want: "INV-dc3291d77879712b7758367b3a99637b",
		},
		{
			name: "latin lookalike digits normalized",
			raw:  "INV-dc3291d77879712b7758367b3a99637O",
			want: "INV-dc3291d77879712b7758367b3a996370",
		},
		{
			name: "legacy mixed case preserved",
			raw:  " \u200bINV-fhjiZ67NkxRotqjNRpfW9EQf\n",
			want: "INV-fhjiZ67NkxRotqjNRpfW9EQf",
		},
		{
			name: "non standard code preserved after trimming",
			raw:  " INV-UNKNOWN ",
			want: "INV-UNKNOWN",
		},
		{
			name: "invisible only becomes empty",
			raw:  " \u200b\u200e\n",
			want: "",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := NormalizeInviteCode(tc.raw); got != tc.want {
				t.Fatalf("NormalizeInviteCode(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestRegisterNormalizesPastedInviteCode(t *testing.T) {
	const wantInvite = "INV-6f51b1cde6ff9b415f246e4bc726ff7c"
	rawInvite := " \u200b inv-6F51B1CDE6FF9B415F246E4BC726FF7C\u200e\n"
	var checkedInvite, storedInvite string
	repo := &fakeRepository{
		checkInviteFn: func(_ context.Context, code string, _ time.Time) error {
			checkedInvite = code
			return nil
		},
		registerUserFn: func(_ context.Context, params RegisterParams) (domain.User, error) {
			storedInvite = params.InviteCode
			return domain.User{
				ID:        params.UserID,
				Username:  params.Username,
				Role:      domain.RoleUser,
				CreatedAt: params.Now,
			}, nil
		},
	}
	service := newTestService(t, repo)

	session, err := service.Register(context.Background(), RegisterInput{
		Username:   "alex",
		Password:   "secret",
		InviteCode: rawInvite,
	})
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	if checkedInvite != wantInvite {
		t.Fatalf("CheckInvite code = %q, want %q", checkedInvite, wantInvite)
	}
	if storedInvite != wantInvite {
		t.Fatalf("RegisterUser code = %q, want %q", storedInvite, wantInvite)
	}
	if session.User.Username != "alex" || session.AccessToken == "" || session.RefreshToken == "" {
		t.Fatalf("unexpected session: %+v", session)
	}
}
