package postgres

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"music-player-backend/internal/domain"
)

type testDB struct {
	pool   *pgxpool.Pool
	store  *Store
	dsn    string
	schema string
}

func newTestDB(t *testing.T) *testDB {
	t.Helper()

	baseURL := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL"))
	if baseURL == "" {
		t.Skip("TEST_DATABASE_URL is not set; skipping PostgreSQL integration test")
	}

	setupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	admin, err := OpenPool(setupCtx, baseURL)
	if err != nil {
		t.Fatalf("open admin postgres pool: %v", err)
	}

	schema := "storage_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := admin.Exec(setupCtx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); err != nil {
		admin.Close()
		t.Fatalf("create isolated test schema: %v", err)
	}

	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cleanupCancel()
		if _, err := admin.Exec(
			cleanupCtx,
			"DROP SCHEMA IF EXISTS "+pgx.Identifier{schema}.Sanitize()+" CASCADE",
		); err != nil {
			t.Logf("drop isolated test schema %s: %v", schema, err)
		}
		admin.Close()
	})

	dsn, err := dsnWithSearchPath(baseURL, schema)
	if err != nil {
		t.Fatalf("build test schema DSN: %v", err)
	}

	pool, err := OpenPool(setupCtx, dsn)
	if err != nil {
		t.Fatalf("open isolated test pool: %v", err)
	}
	t.Cleanup(pool.Close)

	if err := RunMigrations(setupCtx, dsn); err != nil {
		t.Fatalf("run migrations in isolated test schema: %v", err)
	}

	return &testDB{
		pool:   pool,
		store:  New(pool),
		dsn:    dsn,
		schema: schema,
	}
}

func dsnWithSearchPath(baseURL, schema string) (string, error) {
	trimmed := strings.TrimSpace(baseURL)
	if strings.HasPrefix(trimmed, "postgres://") || strings.HasPrefix(trimmed, "postgresql://") {
		parsed, err := url.Parse(trimmed)
		if err != nil {
			return "", fmt.Errorf("parse TEST_DATABASE_URL: %w", err)
		}
		query := parsed.Query()
		query.Set("search_path", schema)
		parsed.RawQuery = query.Encode()
		return parsed.String(), nil
	}
	return trimmed + " search_path=" + schema, nil
}

func testContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func resetTestDB(t *testing.T, db *testDB) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	_, err := db.pool.Exec(ctx, `
		TRUNCATE TABLE
			track_lyrics,
			recommendation_impressions,
			artist_relations_cache,
			similar_tracks_cache,
			listening_events,
			user_track_reactions,
			playlist_tracks,
			playlists,
			track_sources,
			tracks,
			refresh_tokens,
			invite_codes,
			users
		RESTART IDENTITY CASCADE
	`)
	if err != nil {
		t.Fatalf("truncate test tables: %v", err)
	}
}

func fixedNow() time.Time {
	return time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
}

func mustUUIDv7(t *testing.T) uuid.UUID {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("generate UUIDv7: %v", err)
	}
	return id
}

func newRefreshToken(
	t *testing.T,
	userID uuid.UUID,
	tokenHash, deviceName string,
	expiresAt, createdAt time.Time,
) domain.RefreshToken {
	t.Helper()
	return domain.RefreshToken{
		ID:         mustUUIDv7(t),
		UserID:     userID,
		TokenHash:  tokenHash,
		DeviceName: deviceName,
		ExpiresAt:  expiresAt,
		CreatedAt:  createdAt,
	}
}

func createTestInvite(t *testing.T, ctx context.Context, db *testDB, code string, expiresAt time.Time) {
	t.Helper()
	if err := db.store.CreateInvite(ctx, domain.InviteCode{
		Code:      code,
		ExpiresAt: expiresAt,
	}); err != nil {
		t.Fatalf("create invite %q: %v", code, err)
	}
}

func insertTestUser(
	t *testing.T,
	ctx context.Context,
	db *testDB,
	username string,
	role domain.Role,
) domain.User {
	t.Helper()
	user := domain.User{
		ID:           mustUUIDv7(t),
		Username:     username,
		PasswordHash: "hash-" + username,
		Role:         role,
		CreatedAt:    fixedNow(),
	}
	_, err := db.pool.Exec(ctx, `
		INSERT INTO users (id, username, password_hash, role, created_at)
		VALUES ($1, $2, $3, $4, $5)
	`, user.ID, user.Username, user.PasswordHash, string(user.Role), user.CreatedAt)
	if err != nil {
		t.Fatalf("insert test user %q: %v", username, err)
	}
	return user
}

func insertTestTrack(t *testing.T, ctx context.Context, db *testDB, artist, title string) uuid.UUID {
	t.Helper()
	id := mustUUIDv7(t)
	_, err := db.pool.Exec(ctx, `
		INSERT INTO tracks (id, artist, title, duration_sec)
		VALUES ($1, $2, $3, $4)
	`, id, artist, title, 180)
	if err != nil {
		t.Fatalf("insert test track %q: %v", title, err)
	}
	return id
}

type inviteRecord struct {
	Code      string
	CreatedBy *uuid.UUID
	UsedBy    *uuid.UUID
	ExpiresAt time.Time
	UsedAt    *time.Time
	CreatedAt time.Time
}

func fetchInvite(t *testing.T, ctx context.Context, db *testDB, code string) inviteRecord {
	t.Helper()
	var record inviteRecord
	err := db.pool.QueryRow(ctx, `
		SELECT code, created_by, used_by, expires_at, used_at, created_at
		FROM invite_codes
		WHERE code = $1
	`, code).Scan(
		&record.Code,
		&record.CreatedBy,
		&record.UsedBy,
		&record.ExpiresAt,
		&record.UsedAt,
		&record.CreatedAt,
	)
	if err != nil {
		t.Fatalf("fetch invite %q: %v", code, err)
	}
	return record
}

func countRows(t *testing.T, ctx context.Context, db *testDB, table string) int {
	t.Helper()
	var count int
	query := "SELECT count(*) FROM " + pgx.Identifier{table}.Sanitize()
	if err := db.pool.QueryRow(ctx, query).Scan(&count); err != nil {
		t.Fatalf("count rows in %s: %v", table, err)
	}
	return count
}
