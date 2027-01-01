package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	bootstrapInviteTTL = 30 * 24 * time.Hour

	// ASCII "music_rg". Serializes registration and bootstrap operations so
	// that the first-user admin check and invite consumption are atomic.
	registrationLockKey int64 = 0x6d757369635f7267
)

// BootstrapAdminInvite creates the initial invite code when the users table is
// empty. An empty code is a no-op, and repeated calls are idempotent.
func BootstrapAdminInvite(ctx context.Context, pool *pgxpool.Pool, code string, now time.Time) error {
	if strings.TrimSpace(code) == "" {
		return nil
	}
	if pool == nil {
		return errors.New("postgres pool is nil")
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin bootstrap transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, registrationLockKey); err != nil {
		return fmt.Errorf("acquire bootstrap lock: %w", err)
	}

	var hasUsers bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users)`).Scan(&hasUsers); err != nil {
		return fmt.Errorf("check for existing users: %w", err)
	}

	if hasUsers {
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("commit bootstrap transaction: %w", err)
		}
		return nil
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO invite_codes (code, created_by, expires_at)
		VALUES ($1, NULL, $2)
		ON CONFLICT (code) DO NOTHING
	`, code, now.Add(bootstrapInviteTTL)); err != nil {
		return fmt.Errorf("create bootstrap invite: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit bootstrap transaction: %w", err)
	}
	return nil
}
