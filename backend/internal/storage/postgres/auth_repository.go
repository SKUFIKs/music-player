package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"music-player-backend/internal/auth"
	"music-player-backend/internal/domain"
)

type dbExecutor interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
}

// CheckInvite verifies that an invite exists and is currently usable without
// consuming it. RegisterUser performs the authoritative check atomically.
func (s *Store) CheckInvite(ctx context.Context, code string, now time.Time) error {
	var (
		usedAt    *time.Time
		expiresAt time.Time
	)
	err := s.pool.QueryRow(ctx, `
		SELECT used_at, expires_at
		FROM invite_codes
		WHERE code = $1
	`, code).Scan(&usedAt, &expiresAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrInviteNotFound
		}
		return fmt.Errorf("check invite code: %w", err)
	}
	if usedAt != nil {
		return domain.ErrInviteAlreadyUsed
	}
	if !now.Before(expiresAt) {
		return domain.ErrInviteExpired
	}
	return nil
}

// RegisterUser atomically consumes an invite, creates the user and stores the
// initial refresh token.
func (s *Store) RegisterUser(ctx context.Context, params auth.RegisterParams) (domain.User, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.User{}, fmt.Errorf("begin registration transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, registrationLockKey); err != nil {
		return domain.User{}, fmt.Errorf("acquire registration lock: %w", err)
	}

	var (
		inviteUsedAt    *time.Time
		inviteExpiresAt time.Time
	)
	err = tx.QueryRow(ctx, `
		SELECT used_at, expires_at
		FROM invite_codes
		WHERE code = $1
		FOR UPDATE
	`, params.InviteCode).Scan(&inviteUsedAt, &inviteExpiresAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.User{}, domain.ErrInviteNotFound
		}
		return domain.User{}, fmt.Errorf("load invite code: %w", err)
	}
	if inviteUsedAt != nil {
		return domain.User{}, domain.ErrInviteAlreadyUsed
	}
	if !params.Now.Before(inviteExpiresAt) {
		return domain.User{}, domain.ErrInviteExpired
	}

	var isFirstUser bool
	if err := tx.QueryRow(ctx, `SELECT NOT EXISTS (SELECT 1 FROM users)`).Scan(&isFirstUser); err != nil {
		return domain.User{}, fmt.Errorf("check whether first user: %w", err)
	}

	role := domain.RoleUser
	if isFirstUser {
		role = domain.RoleAdmin
	}

	user := domain.User{
		ID:           params.UserID,
		Username:     params.Username,
		PasswordHash: params.PasswordHash,
		Role:         role,
		CreatedAt:    params.Now,
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO users (id, username, password_hash, role, created_at)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING created_at
	`, user.ID, user.Username, user.PasswordHash, string(user.Role), user.CreatedAt).Scan(&user.CreatedAt)
	if err != nil {
		if isUniqueViolationOn(err, "users_username_key") {
			return domain.User{}, domain.ErrUsernameTaken
		}
		return domain.User{}, fmt.Errorf("insert user: %w", err)
	}

	tag, err := tx.Exec(ctx, `
		UPDATE invite_codes
		SET used_by = $2, used_at = $3
		WHERE code = $1
	`, params.InviteCode, params.UserID, params.Now)
	if err != nil {
		return domain.User{}, fmt.Errorf("consume invite code: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return domain.User{}, domain.ErrInviteNotFound
	}

	token := params.RefreshToken
	token.UserID = params.UserID
	if err := insertRefreshToken(ctx, tx, token, params.Now); err != nil {
		return domain.User{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.User{}, fmt.Errorf("commit registration transaction: %w", err)
	}
	return user, nil
}

// FindUserByUsername returns a user by exact username.
func (s *Store) FindUserByUsername(ctx context.Context, username string) (domain.User, error) {
	user, err := scanUser(s.pool.QueryRow(ctx, `
		SELECT id, username, password_hash, role, created_at
		FROM users
		WHERE username = $1
	`, username))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.User{}, domain.ErrUserNotFound
		}
		return domain.User{}, fmt.Errorf("find user by username: %w", err)
	}
	return user, nil
}

// FindUserByID returns a user by primary key.
func (s *Store) FindUserByID(ctx context.Context, id uuid.UUID) (domain.User, error) {
	user, err := scanUser(s.pool.QueryRow(ctx, `
		SELECT id, username, password_hash, role, created_at
		FROM users
		WHERE id = $1
	`, id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.User{}, domain.ErrUserNotFound
		}
		return domain.User{}, fmt.Errorf("find user by id: %w", err)
	}
	return user, nil
}

// SaveRefreshToken persists a refresh token.
func (s *Store) SaveRefreshToken(ctx context.Context, token domain.RefreshToken) error {
	return insertRefreshToken(ctx, s.pool, token, time.Time{})
}

// RotateRefreshToken atomically revokes the active token and stores its
// replacement, returning the token owner.
func (s *Store) RotateRefreshToken(
	ctx context.Context,
	oldTokenHash string,
	newToken domain.RefreshToken,
	now time.Time,
) (domain.User, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.User{}, fmt.Errorf("begin refresh rotation transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var (
		oldTokenID uuid.UUID
		userID     uuid.UUID
		familyID   uuid.UUID
		deviceName string
		revokedAt  *time.Time
		expiresAt  time.Time
	)
	err = tx.QueryRow(ctx, `
		SELECT id, user_id, family_id, device_name, revoked_at, expires_at
		FROM refresh_tokens
		WHERE token_hash = $1
		FOR UPDATE
	`, oldTokenHash).Scan(
		&oldTokenID,
		&userID,
		&familyID,
		&deviceName,
		&revokedAt,
		&expiresAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.User{}, domain.ErrRefreshTokenInvalid
		}
		return domain.User{}, fmt.Errorf("load refresh token for rotation: %w", err)
	}

	if revokedAt != nil {
		// A rotated token presented again indicates theft or replay. Revoke the
		// whole token family before returning the generic invalid-token error.
		if _, err := tx.Exec(ctx, `
			UPDATE refresh_tokens
			SET revoked_at = $2
			WHERE family_id = $1 AND revoked_at IS NULL
		`, familyID, now); err != nil {
			return domain.User{}, fmt.Errorf("revoke refresh token family: %w", err)
		}
		if err := tx.Commit(ctx); err != nil {
			return domain.User{}, fmt.Errorf("commit refresh token reuse revocation: %w", err)
		}
		return domain.User{}, domain.ErrRefreshTokenInvalid
	}
	if !now.Before(expiresAt) {
		return domain.User{}, domain.ErrRefreshTokenInvalid
	}

	tag, err := tx.Exec(ctx, `
		UPDATE refresh_tokens
		SET revoked_at = $2
		WHERE id = $1
	`, oldTokenID, now)
	if err != nil {
		return domain.User{}, fmt.Errorf("revoke old refresh token: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return domain.User{}, domain.ErrRefreshTokenInvalid
	}

	rotated := newToken
	rotated.UserID = userID
	rotated.DeviceName = deviceName
	rotated.FamilyID = familyID
	if err := insertRefreshToken(ctx, tx, rotated, now); err != nil {
		return domain.User{}, err
	}

	user, err := scanUser(tx.QueryRow(ctx, `
		SELECT id, username, password_hash, role, created_at
		FROM users
		WHERE id = $1
	`, userID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.User{}, domain.ErrUserNotFound
		}
		return domain.User{}, fmt.Errorf("load user for rotated refresh token: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.User{}, fmt.Errorf("commit refresh rotation transaction: %w", err)
	}
	return user, nil
}

// CreateInvite stores a new invite code.
func (s *Store) CreateInvite(ctx context.Context, invite domain.InviteCode) error {
	createdAt := invite.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}

	_, err := s.pool.Exec(ctx, `
		INSERT INTO invite_codes (code, created_by, used_by, expires_at, used_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, invite.Code, uuidPtrArg(invite.CreatedBy), uuidPtrArg(invite.UsedBy), invite.ExpiresAt, timePtrArg(invite.UsedAt), createdAt)
	if err != nil {
		return fmt.Errorf("insert invite code: %w", err)
	}
	return nil
}

func insertRefreshToken(
	ctx context.Context,
	exec dbExecutor,
	token domain.RefreshToken,
	fallbackNow time.Time,
) error {
	id := token.ID
	if id == uuid.Nil {
		generated, err := uuid.NewV7()
		if err != nil {
			return fmt.Errorf("generate refresh token id: %w", err)
		}
		id = generated
	}
	familyID := token.FamilyID
	if familyID == uuid.Nil {
		familyID = id
	}

	deviceName := token.DeviceName
	if strings.TrimSpace(deviceName) == "" {
		deviceName = "unknown"
	}

	createdAt := token.CreatedAt
	if createdAt.IsZero() {
		if !fallbackNow.IsZero() {
			createdAt = fallbackNow
		} else {
			createdAt = time.Now().UTC()
		}
	}

	_, err := exec.Exec(ctx, `
		INSERT INTO refresh_tokens (
			id, user_id, token_hash, device_name, expires_at, revoked_at, created_at, family_id
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
	`, id, token.UserID, token.TokenHash, deviceName, token.ExpiresAt, timePtrArg(token.RevokedAt), createdAt, familyID)
	if err != nil {
		return fmt.Errorf("insert refresh token: %w", err)
	}
	return nil
}
