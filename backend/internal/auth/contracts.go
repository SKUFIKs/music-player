package auth

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

// ErrInvalidAccessToken is returned when a bearer access token is malformed,
// expired or signed with another key/algorithm.
var ErrInvalidAccessToken = errors.New("invalid access token")

type RegisterInput struct {
	Username   string
	Password   string
	InviteCode string
	DeviceName string
}

type LoginInput struct {
	Username   string
	Password   string
	DeviceName string
}

type Session struct {
	User         domain.User
	AccessToken  string
	RefreshToken string
}

type TokenPair struct {
	AccessToken  string
	RefreshToken string
}

type Principal struct {
	UserID uuid.UUID
	Role   domain.Role
}

// RegisterParams is the atomic persistence operation used during registration.
// The repository must validate and consume the invite, assign the first user
// the admin role, insert the user and store RefreshToken in one transaction.
type RegisterParams struct {
	UserID       uuid.UUID
	Username     string
	PasswordHash string
	InviteCode   string
	RefreshToken domain.RefreshToken
	Now          time.Time
}

// Repository is the persistence contract required by the auth service.
type Repository interface {
	RegisterUser(ctx context.Context, params RegisterParams) (domain.User, error)
	// CheckInvite cheaply verifies that an invite can be used before costly
	// password hashing. RegisterUser still consumes it atomically.
	CheckInvite(ctx context.Context, code string, now time.Time) error
	FindUserByUsername(ctx context.Context, username string) (domain.User, error)
	// FindUserByID returns the user with the given id or
	// domain.ErrUserNotFound when no such user exists.
	FindUserByID(ctx context.Context, id uuid.UUID) (domain.User, error)
	SaveRefreshToken(ctx context.Context, token domain.RefreshToken) error
	// RotateRefreshToken revokes oldTokenHash and inserts newToken atomically.
	// UserID and DeviceName for newToken are copied from the old token row.
	// It returns domain.ErrRefreshTokenInvalid if the old token is absent,
	// revoked or expired.
	RotateRefreshToken(ctx context.Context, oldTokenHash string, newToken domain.RefreshToken, now time.Time) (domain.User, error)
	CreateInvite(ctx context.Context, invite domain.InviteCode) error
}

// TokenVerifier validates access JWTs and extracts their principal.
type TokenVerifier interface {
	ParseAccessToken(raw string) (Principal, error)
}
