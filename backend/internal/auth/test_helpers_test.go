package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

var (
	serviceTestNow    = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	serviceTestSecret = "0123456789abcdef0123456789abcdef"
	errUnexpectedCall = errors.New("unexpected repository call")
	errRandomSource   = errors.New("random source failed")
)

type failingReader struct {
	err error
}

func (r failingReader) Read([]byte) (int, error) {
	return 0, r.err
}

type fakeRepository struct {
	registerCalls     int
	findCalls         int
	findIDCalls       int
	saveCalls         int
	rotateCalls       int
	createInviteCalls int

	registerUserFn       func(context.Context, RegisterParams) (domain.User, error)
	checkInviteFn        func(context.Context, string, time.Time) error
	findUserByUsernameFn func(context.Context, string) (domain.User, error)
	findUserByIDFn       func(context.Context, uuid.UUID) (domain.User, error)
	saveRefreshTokenFn   func(context.Context, domain.RefreshToken) error
	rotateRefreshTokenFn func(context.Context, string, domain.RefreshToken, time.Time) (domain.User, error)
	createInviteFn       func(context.Context, domain.InviteCode) error
}

func (f *fakeRepository) RegisterUser(ctx context.Context, params RegisterParams) (domain.User, error) {
	f.registerCalls++
	if f.registerUserFn == nil {
		return domain.User{}, errUnexpectedCall
	}
	return f.registerUserFn(ctx, params)
}

func (f *fakeRepository) CheckInvite(ctx context.Context, code string, now time.Time) error {
	if f.checkInviteFn == nil {
		return nil
	}
	return f.checkInviteFn(ctx, code, now)
}

func (f *fakeRepository) FindUserByUsername(ctx context.Context, username string) (domain.User, error) {
	f.findCalls++
	if f.findUserByUsernameFn == nil {
		return domain.User{}, errUnexpectedCall
	}
	return f.findUserByUsernameFn(ctx, username)
}

func (f *fakeRepository) FindUserByID(ctx context.Context, id uuid.UUID) (domain.User, error) {
	f.findIDCalls++
	if f.findUserByIDFn == nil {
		return domain.User{}, errUnexpectedCall
	}
	return f.findUserByIDFn(ctx, id)
}

func (f *fakeRepository) SaveRefreshToken(ctx context.Context, token domain.RefreshToken) error {
	f.saveCalls++
	if f.saveRefreshTokenFn == nil {
		return errUnexpectedCall
	}
	return f.saveRefreshTokenFn(ctx, token)
}

func (f *fakeRepository) RotateRefreshToken(
	ctx context.Context,
	oldTokenHash string,
	newToken domain.RefreshToken,
	now time.Time,
) (domain.User, error) {
	f.rotateCalls++
	if f.rotateRefreshTokenFn == nil {
		return domain.User{}, errUnexpectedCall
	}
	return f.rotateRefreshTokenFn(ctx, oldTokenHash, newToken, now)
}

func (f *fakeRepository) CreateInvite(ctx context.Context, invite domain.InviteCode) error {
	f.createInviteCalls++
	if f.createInviteFn == nil {
		return errUnexpectedCall
	}
	return f.createInviteFn(ctx, invite)
}

func fastTestArgon2Params() argon2Params {
	return argon2Params{
		memory:      64,
		iterations:  1,
		parallelism: 1,
		saltLength:  16,
		keyLength:   32,
	}
}

func newTestService(t *testing.T, repo Repository) *Service {
	t.Helper()

	service, err := NewService(repo, serviceTestSecret, 15*time.Minute, 30*24*time.Hour)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	service.hasher = newArgon2Hasher(fastTestArgon2Params())
	service.now = func() time.Time { return serviceTestNow }
	return service
}

func mustHashPassword(t *testing.T, hasher *argon2Hasher, password string) string {
	t.Helper()

	encoded, err := hasher.Hash(password)
	if err != nil {
		t.Fatalf("Hash(%q) error = %v", password, err)
	}
	return encoded
}
