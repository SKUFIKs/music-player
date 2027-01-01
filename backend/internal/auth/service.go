package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

const minJWTSecretLength = 32

const (
	maxUsernameLength     = 64
	maxPasswordLength     = 256
	maxDeviceNameLength   = 128
	maxInviteCodeLength   = 128
	maxConcurrentPassword = 4
)

// Service implements registration, login, refresh-token rotation and invites.
// It keeps no per-request state in memory.
type Service struct {
	repo          Repository
	secret        []byte
	accessTTL     time.Duration
	refreshTTL    time.Duration
	hasher        *argon2Hasher
	now           func() time.Time
	random        io.Reader
	passwordSlots chan struct{}
}

// NewService validates the dependencies and creates an auth service.
func NewService(
	repo Repository,
	jwtSecret string,
	accessTTL, refreshTTL time.Duration,
) (*Service, error) {
	if repo == nil {
		return nil, errors.New("auth: repository is required")
	}
	if len(jwtSecret) < minJWTSecretLength {
		return nil, fmt.Errorf("auth: jwt secret must be at least %d characters", minJWTSecretLength)
	}
	if accessTTL <= 0 {
		return nil, errors.New("auth: access token ttl must be positive")
	}
	if refreshTTL <= 0 {
		return nil, errors.New("auth: refresh token ttl must be positive")
	}

	return &Service{
		repo:          repo,
		secret:        []byte(jwtSecret),
		accessTTL:     accessTTL,
		refreshTTL:    refreshTTL,
		hasher:        newArgon2Hasher(defaultArgon2Params()),
		now:           time.Now,
		random:        rand.Reader,
		passwordSlots: make(chan struct{}, maxConcurrentPassword),
	}, nil
}

// Register creates a new user with a refresh token and returns an active session.
func (s *Service) Register(ctx context.Context, input RegisterInput) (Session, error) {
	inviteCode := NormalizeInviteCode(input.InviteCode)
	var problems []string
	if strings.TrimSpace(input.Username) == "" {
		problems = append(problems, "username is required")
	}
	if strings.TrimSpace(input.Password) == "" {
		problems = append(problems, "password is required")
	}
	if inviteCode == "" {
		problems = append(problems, "invite_code is required")
	}
	if len(input.Username) > maxUsernameLength {
		problems = append(problems, fmt.Sprintf("username must be at most %d characters", maxUsernameLength))
	}
	if len(input.Password) > maxPasswordLength {
		problems = append(problems, fmt.Sprintf("password must be at most %d characters", maxPasswordLength))
	}
	if len(inviteCode) > maxInviteCodeLength {
		problems = append(problems, fmt.Sprintf("invite_code must be at most %d characters", maxInviteCodeLength))
	}
	if len(input.DeviceName) > maxDeviceNameLength {
		problems = append(problems, fmt.Sprintf("device_name must be at most %d characters", maxDeviceNameLength))
	}
	if len(problems) > 0 {
		return Session{}, validationError(problems)
	}

	deviceName := normalizeDeviceName(input.DeviceName)
	now := s.currentTime()

	if err := s.repo.CheckInvite(ctx, inviteCode, now); err != nil {
		return Session{}, err
	}

	passwordHash, err := s.hashPassword(ctx, input.Password)
	if err != nil {
		return Session{}, fmt.Errorf("hash password: %w", err)
	}

	userID, err := uuid.NewV7()
	if err != nil {
		return Session{}, fmt.Errorf("generate user id: %w", err)
	}

	rawRefreshToken, err := generateOpaqueToken(s.random, refreshTokenEntropyBytes)
	if err != nil {
		return Session{}, fmt.Errorf("generate refresh token: %w", err)
	}

	refreshID, err := uuid.NewV7()
	if err != nil {
		return Session{}, fmt.Errorf("generate refresh token id: %w", err)
	}

	refreshToken := domain.RefreshToken{
		ID:         refreshID,
		UserID:     userID,
		TokenHash:  hashRefreshToken(rawRefreshToken),
		DeviceName: deviceName,
		ExpiresAt:  now.Add(s.refreshTTL).UTC(),
		CreatedAt:  now,
	}

	user, err := s.repo.RegisterUser(ctx, RegisterParams{
		UserID:       userID,
		Username:     input.Username,
		PasswordHash: passwordHash,
		InviteCode:   inviteCode,
		RefreshToken: refreshToken,
		Now:          now,
	})
	if err != nil {
		return Session{}, err
	}

	accessToken, err := issueAccessToken(s.secret, user.ID, user.Role, now, s.accessTTL)
	if err != nil {
		return Session{}, err
	}

	return Session{
		User:         user,
		AccessToken:  accessToken,
		RefreshToken: rawRefreshToken,
	}, nil
}

// Login verifies credentials and stores a new refresh token for the device.
func (s *Service) Login(ctx context.Context, input LoginInput) (Session, error) {
	var problems []string
	if strings.TrimSpace(input.Username) == "" {
		problems = append(problems, "username is required")
	}
	if strings.TrimSpace(input.Password) == "" {
		problems = append(problems, "password is required")
	}
	if len(problems) > 0 {
		return Session{}, validationError(problems)
	}
	if len(input.Username) > maxUsernameLength {
		return Session{}, validationError([]string{
			fmt.Sprintf("username must be at most %d characters", maxUsernameLength),
		})
	}
	if len(input.Password) > maxPasswordLength {
		return Session{}, validationError([]string{
			fmt.Sprintf("password must be at most %d characters", maxPasswordLength),
		})
	}
	if len(input.DeviceName) > maxDeviceNameLength {
		return Session{}, validationError([]string{
			fmt.Sprintf("device_name must be at most %d characters", maxDeviceNameLength),
		})
	}

	deviceName := normalizeDeviceName(input.DeviceName)

	user, err := s.repo.FindUserByUsername(ctx, input.Username)
	if errors.Is(err, domain.ErrUserNotFound) {
		normalized := NormalizeUsernameForLookup(input.Username)
		if normalized != input.Username {
			user, err = s.repo.FindUserByUsername(ctx, normalized)
		}
	}
	if err != nil {
		if errors.Is(err, domain.ErrUserNotFound) {
			return Session{}, domain.ErrInvalidCredentials
		}
		return Session{}, err
	}

	matches, err := s.verifyPassword(ctx, input.Password, user.PasswordHash)
	if err != nil || !matches {
		return Session{}, domain.ErrInvalidCredentials
	}

	now := s.currentTime()

	rawRefreshToken, err := generateOpaqueToken(s.random, refreshTokenEntropyBytes)
	if err != nil {
		return Session{}, fmt.Errorf("generate refresh token: %w", err)
	}

	refreshID, err := uuid.NewV7()
	if err != nil {
		return Session{}, fmt.Errorf("generate refresh token id: %w", err)
	}

	refreshToken := domain.RefreshToken{
		ID:         refreshID,
		UserID:     user.ID,
		TokenHash:  hashRefreshToken(rawRefreshToken),
		DeviceName: deviceName,
		ExpiresAt:  now.Add(s.refreshTTL).UTC(),
		CreatedAt:  now,
	}

	accessToken, err := issueAccessToken(s.secret, user.ID, user.Role, now, s.accessTTL)
	if err != nil {
		return Session{}, err
	}

	if err := s.repo.SaveRefreshToken(ctx, refreshToken); err != nil {
		return Session{}, err
	}

	return Session{
		User:         user,
		AccessToken:  accessToken,
		RefreshToken: rawRefreshToken,
	}, nil
}

// Refresh rotates an opaque refresh token and issues a new token pair.
func (s *Service) Refresh(ctx context.Context, refreshToken string) (TokenPair, error) {
	if strings.TrimSpace(refreshToken) == "" {
		return TokenPair{}, domain.ErrRefreshTokenInvalid
	}

	newRawToken, err := generateOpaqueToken(s.random, refreshTokenEntropyBytes)
	if err != nil {
		return TokenPair{}, fmt.Errorf("generate refresh token: %w", err)
	}

	newTokenID, err := uuid.NewV7()
	if err != nil {
		return TokenPair{}, fmt.Errorf("generate refresh token id: %w", err)
	}

	now := s.currentTime()
	newToken := domain.RefreshToken{
		ID:        newTokenID,
		TokenHash: hashRefreshToken(newRawToken),
		ExpiresAt: now.Add(s.refreshTTL).UTC(),
		CreatedAt: now,
	}

	user, err := s.repo.RotateRefreshToken(ctx, hashRefreshToken(refreshToken), newToken, now)
	if err != nil {
		return TokenPair{}, err
	}

	accessToken, err := issueAccessToken(s.secret, user.ID, user.Role, now, s.accessTTL)
	if err != nil {
		return TokenPair{}, err
	}

	return TokenPair{
		AccessToken:  accessToken,
		RefreshToken: newRawToken,
	}, nil
}

// CreateInvite creates an expiring registration invite code for an admin.
func (s *Service) CreateInvite(
	ctx context.Context,
	createdBy uuid.UUID,
	expiresIn time.Duration,
) (domain.InviteCode, error) {
	var problems []string
	if createdBy == uuid.Nil {
		problems = append(problems, "created_by is required")
	}
	if expiresIn <= 0 {
		problems = append(problems, "expires_in must be positive")
	}
	if len(problems) > 0 {
		return domain.InviteCode{}, validationError(problems)
	}

	code, err := generateInviteCode(s.random)
	if err != nil {
		return domain.InviteCode{}, fmt.Errorf("generate invite code: %w", err)
	}

	now := s.currentTime()
	creator := createdBy
	invite := domain.InviteCode{
		Code:      code,
		CreatedBy: &creator,
		ExpiresAt: now.Add(expiresIn).UTC(),
		CreatedAt: now,
	}

	if err := s.repo.CreateInvite(ctx, invite); err != nil {
		return domain.InviteCode{}, err
	}
	return invite, nil
}

// ParseAccessToken validates a raw HS256 access JWT and extracts its principal.
func (s *Service) ParseAccessToken(raw string) (Principal, error) {
	return parseAccessToken(s.secret, raw, s.currentTime())
}

// CurrentUser loads the authenticated user referenced by an access token.
// It returns domain.ErrValidation for a nil user id and
// domain.ErrUserNotFound when the user no longer exists.
func (s *Service) CurrentUser(ctx context.Context, userID uuid.UUID) (domain.User, error) {
	if userID == uuid.Nil {
		return domain.User{}, validationError([]string{"user_id is required"})
	}
	return s.repo.FindUserByID(ctx, userID)
}

func (s *Service) currentTime() time.Time {
	return s.now().UTC()
}

func (s *Service) hashPassword(ctx context.Context, password string) (string, error) {
	if err := s.acquirePasswordSlot(ctx); err != nil {
		return "", err
	}
	defer s.releasePasswordSlot()
	return s.hasher.Hash(password)
}

func (s *Service) verifyPassword(ctx context.Context, password, encodedHash string) (bool, error) {
	if err := s.acquirePasswordSlot(ctx); err != nil {
		return false, err
	}
	defer s.releasePasswordSlot()
	return s.hasher.Verify(password, encodedHash)
}

func (s *Service) acquirePasswordSlot(ctx context.Context) error {
	select {
	case s.passwordSlots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) releasePasswordSlot() {
	<-s.passwordSlots
}

func normalizeDeviceName(deviceName string) string {
	if strings.TrimSpace(deviceName) == "" {
		return "unknown"
	}
	return deviceName
}

func validationError(problems []string) error {
	return fmt.Errorf("%w: %s", domain.ErrValidation, strings.Join(problems, "; "))
}
