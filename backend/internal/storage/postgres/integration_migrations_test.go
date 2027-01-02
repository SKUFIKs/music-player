package postgres

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pressly/goose/v3"

	"music-player-backend/migrations"
)

var stage1Tables = []string{
	"users",
	"invite_codes",
	"refresh_tokens",
	"tracks",
	"track_sources",
	"playlists",
	"playlist_tracks",
	"user_track_reactions",
	"listening_events",
	"similar_tracks_cache",
}

var stage3Tables = []string{
	"artist_relations_cache",
	"recommendation_impressions",
	"track_lyrics",
}

var stage4Tables = []string{
	"user_dislikes",
	"user_profiles",
}

var adminAnalyticsIndexes = []string{
	"idx_listening_events_created_at",
	"idx_invite_codes_created_at",
}

type migrationColumnSpec struct {
	table           string
	column          string
	dataType        string
	nullable        string
	defaultContains string
}

func migrationTableExists(t *testing.T, ctx context.Context, db *testDB, table string) bool {
	t.Helper()
	var exists bool
	err := db.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM information_schema.tables
			WHERE table_schema = current_schema()
			  AND table_name = $1
			  AND table_type = 'BASE TABLE'
		)
	`, table).Scan(&exists)
	if err != nil {
		t.Fatalf("check table %s existence: %v", table, err)
	}
	return exists
}

func assertMigrationTables(t *testing.T, ctx context.Context, db *testDB, tables []string, want bool) {
	t.Helper()
	for _, table := range tables {
		if got := migrationTableExists(t, ctx, db, table); got != want {
			t.Errorf("table %s present = %v, want %v", table, got, want)
		}
	}
}

func assertMigrationColumn(t *testing.T, ctx context.Context, db *testDB, spec migrationColumnSpec, want bool) {
	t.Helper()
	var (
		dataType string
		nullable string
		def      string
	)
	err := db.pool.QueryRow(ctx, `
		SELECT data_type, is_nullable, COALESCE(column_default, '')
		FROM information_schema.columns
		WHERE table_schema = current_schema()
		  AND table_name = $1
		  AND column_name = $2
	`, spec.table, spec.column).Scan(&dataType, &nullable, &def)
	if errors.Is(err, pgx.ErrNoRows) {
		if want {
			t.Errorf("column %s.%s is missing, want present", spec.table, spec.column)
		}
		return
	}
	if err != nil {
		t.Fatalf("inspect column %s.%s: %v", spec.table, spec.column, err)
	}
	if !want {
		t.Errorf("column %s.%s is present, want absent", spec.table, spec.column)
		return
	}
	if dataType != spec.dataType {
		t.Errorf("column %s.%s data_type = %q, want %q", spec.table, spec.column, dataType, spec.dataType)
	}
	if nullable != spec.nullable {
		t.Errorf("column %s.%s is_nullable = %q, want %q", spec.table, spec.column, nullable, spec.nullable)
	}
	if spec.defaultContains != "" && !strings.Contains(def, spec.defaultContains) {
		t.Errorf("column %s.%s default = %q, want to contain %q", spec.table, spec.column, def, spec.defaultContains)
	}
}

func migrationIndexExists(t *testing.T, ctx context.Context, db *testDB, index string) bool {
	t.Helper()
	var exists bool
	err := db.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM pg_indexes
			WHERE schemaname = current_schema()
			  AND indexname = $1
		)
	`, index).Scan(&exists)
	if err != nil {
		t.Fatalf("check index %s existence: %v", index, err)
	}
	return exists
}

func migrationConstraintExists(
	t *testing.T,
	ctx context.Context,
	db *testDB,
	constraint, table, kind, refTable, deleteAction string,
) bool {
	t.Helper()
	var exists bool
	err := db.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM pg_constraint
			WHERE conname = $1
			  AND conrelid = to_regclass($2)
			  AND contype = $3
			  AND ($4 = '' OR confrelid = to_regclass($4))
			  AND ($5 = '' OR confdeltype::text = $5)
		)
	`, constraint, table, kind, refTable, deleteAction).Scan(&exists)
	if err != nil {
		t.Fatalf("check constraint %s on %s: %v", constraint, table, err)
	}
	return exists
}

func assertStage3Columns(t *testing.T, ctx context.Context, db *testDB, want bool) {
	t.Helper()
	specs := []migrationColumnSpec{
		{table: "similar_tracks_cache", column: "target_external_id", dataType: "text", nullable: "NO", defaultContains: "''"},
		{table: "similar_tracks_cache", column: "target_duration_sec", dataType: "integer", nullable: "NO", defaultContains: "0"},
		{table: "similar_tracks_cache", column: "target_cover_url", dataType: "text", nullable: "NO", defaultContains: "''"},
		{table: "artist_relations_cache", column: "source_artist_norm", dataType: "text", nullable: "NO"},
		{table: "artist_relations_cache", column: "target_artist", dataType: "text", nullable: "NO"},
		{table: "artist_relations_cache", column: "target_artist_norm", dataType: "text", nullable: "NO"},
		{table: "artist_relations_cache", column: "deezer_artist_id", dataType: "bigint", nullable: "NO", defaultContains: "0"},
		{table: "artist_relations_cache", column: "match_score", dataType: "real", nullable: "NO", defaultContains: "0.5"},
		{table: "artist_relations_cache", column: "fetched_at", dataType: "timestamp with time zone", nullable: "NO", defaultContains: "now()"},
		{table: "recommendation_impressions", column: "id", dataType: "uuid", nullable: "NO"},
		{table: "recommendation_impressions", column: "batch_id", dataType: "uuid", nullable: "NO"},
		{table: "recommendation_impressions", column: "user_id", dataType: "uuid", nullable: "NO"},
		{table: "recommendation_impressions", column: "track_id", dataType: "uuid", nullable: "YES"},
		{table: "recommendation_impressions", column: "artist", dataType: "text", nullable: "NO"},
		{table: "recommendation_impressions", column: "title", dataType: "text", nullable: "NO"},
		{table: "recommendation_impressions", column: "source_bucket", dataType: "text", nullable: "NO"},
		{table: "recommendation_impressions", column: "graph_provider", dataType: "text", nullable: "NO"},
		{table: "recommendation_impressions", column: "rank_position", dataType: "smallint", nullable: "NO"},
		{table: "recommendation_impressions", column: "predicted_score", dataType: "real", nullable: "NO", defaultContains: "0"},
		{table: "recommendation_impressions", column: "shown_at", dataType: "timestamp with time zone", nullable: "NO", defaultContains: "now()"},
		{table: "listening_events", column: "recommendation_id", dataType: "uuid", nullable: "YES"},
		{table: "track_lyrics", column: "track_id", dataType: "uuid", nullable: "NO"},
		{table: "track_lyrics", column: "synced_lyrics", dataType: "text", nullable: "NO", defaultContains: "''"},
		{table: "track_lyrics", column: "plain_lyrics", dataType: "text", nullable: "NO", defaultContains: "''"},
		{table: "track_lyrics", column: "instrumental", dataType: "boolean", nullable: "NO", defaultContains: "false"},
		{table: "track_lyrics", column: "provider", dataType: "text", nullable: "NO", defaultContains: "lrclib"},
		{table: "track_lyrics", column: "fetched_at", dataType: "timestamp with time zone", nullable: "NO", defaultContains: "now()"},
	}
	for _, spec := range specs {
		assertMigrationColumn(t, ctx, db, spec, want)
	}
}

func assertStage3SchemaObjects(t *testing.T, ctx context.Context, db *testDB, want bool) {
	t.Helper()
	assertMigrationTables(t, ctx, db, stage3Tables, want)
	assertStage3Columns(t, ctx, db, want)

	for _, index := range []string{
		"idx_artist_relations_fetched",
		"idx_reco_impressions_user_time",
		"idx_reco_impressions_bucket_time",
		"idx_listening_events_reco_id",
	} {
		if got := migrationIndexExists(t, ctx, db, index); got != want {
			t.Errorf("index %s present = %v, want %v", index, got, want)
		}
	}

	constraints := []struct {
		name         string
		table        string
		kind         string
		refTable     string
		deleteAction string
	}{
		{
			name:  "artist_relations_cache_pkey",
			table: "artist_relations_cache",
			kind:  "p",
		},
		{
			name:  "recommendation_impressions_pkey",
			table: "recommendation_impressions",
			kind:  "p",
		},
		{
			name:         "recommendation_impressions_user_id_fkey",
			table:        "recommendation_impressions",
			kind:         "f",
			refTable:     "users",
			deleteAction: "c",
		},
		{
			name:         "recommendation_impressions_track_id_fkey",
			table:        "recommendation_impressions",
			kind:         "f",
			refTable:     "tracks",
			deleteAction: "n",
		},
		{
			name:         "listening_events_recommendation_id_fkey",
			table:        "listening_events",
			kind:         "f",
			refTable:     "recommendation_impressions",
			deleteAction: "n",
		},
		{
			name:         "track_lyrics_track_id_fkey",
			table:        "track_lyrics",
			kind:         "f",
			refTable:     "tracks",
			deleteAction: "c",
		},
		{
			name:  "track_lyrics_pkey",
			table: "track_lyrics",
			kind:  "p",
		},
	}
	for _, c := range constraints {
		if got := migrationConstraintExists(t, ctx, db, c.name, c.table, c.kind, c.refTable, c.deleteAction); got != want {
			t.Errorf("constraint %s on %s present = %v, want %v", c.name, c.table, got, want)
		}
	}
}

func assertAdminAnalyticsIndexes(t *testing.T, ctx context.Context, db *testDB, want bool) {
	t.Helper()
	for _, index := range adminAnalyticsIndexes {
		if got := migrationIndexExists(t, ctx, db, index); got != want {
			t.Errorf("index %s present = %v, want %v", index, got, want)
		}
	}
}

func assertStage4SchemaObjects(t *testing.T, ctx context.Context, db *testDB, want bool) {
	t.Helper()
	assertMigrationTables(t, ctx, db, stage4Tables, want)
	specs := []migrationColumnSpec{
		{table: "tracks", column: "artist_id", dataType: "text", nullable: "NO", defaultContains: "''"},
		{table: "tracks", column: "genres", dataType: "jsonb", nullable: "NO", defaultContains: "[]"},
		{table: "tracks", column: "release_year", dataType: "integer", nullable: "YES"},
		{table: "tracks", column: "popularity", dataType: "real", nullable: "NO", defaultContains: "0"},
		{table: "tracks", column: "updated_at", dataType: "timestamp with time zone", nullable: "NO", defaultContains: "now()"},
		{table: "listening_events", column: "listened_ms", dataType: "integer", nullable: "NO", defaultContains: "0"},
		{table: "listening_events", column: "duration_ms", dataType: "integer", nullable: "NO", defaultContains: "0"},
		{table: "listening_events", column: "session_id", dataType: "uuid", nullable: "YES"},
		{table: "user_dislikes", column: "user_id", dataType: "uuid", nullable: "NO"},
		{table: "user_dislikes", column: "track_id", dataType: "uuid", nullable: "YES"},
		{table: "user_dislikes", column: "artist_id", dataType: "text", nullable: "YES"},
		{table: "user_profiles", column: "user_id", dataType: "uuid", nullable: "NO"},
		{table: "user_profiles", column: "top_genres", dataType: "jsonb", nullable: "NO", defaultContains: "{}"},
		{table: "user_profiles", column: "top_artists", dataType: "jsonb", nullable: "NO", defaultContains: "{}"},
		{table: "user_profiles", column: "recent_seeds", dataType: "jsonb", nullable: "NO", defaultContains: "[]"},
	}
	for _, spec := range specs {
		assertMigrationColumn(t, ctx, db, spec, want)
	}
	for _, index := range []string{
		"idx_tracks_artist_id",
		"idx_tracks_genres_gin",
		"idx_tracks_popularity",
		"idx_tracks_release_year",
		"idx_listening_events_user_type_time",
		"idx_listening_events_session",
		"idx_user_dislikes_user_track",
		"idx_user_dislikes_user_artist",
		"idx_user_dislikes_user_time",
		"idx_user_profiles_updated_at",
		"idx_similar_tracks_source_fetched",
	} {
		if got := migrationIndexExists(t, ctx, db, index); got != want {
			t.Errorf("index %s present = %v, want %v", index, got, want)
		}
	}
}

func assertRecommendationSettingsSchema(t *testing.T, ctx context.Context, db *testDB, want bool) {
	t.Helper()
	if got := migrationTableExists(t, ctx, db, "recommendation_settings"); got != want {
		t.Errorf("recommendation_settings present = %v, want %v", got, want)
	}
	for _, index := range []string{
		"idx_reco_impressions_shown_at",
		"idx_listening_events_type_created",
	} {
		if got := migrationIndexExists(t, ctx, db, index); got != want {
			t.Errorf("index %s present = %v, want %v", index, got, want)
		}
	}
}

func assertStage4AdaptationSchema(t *testing.T, ctx context.Context, db *testDB, want bool) {
	t.Helper()
	if !migrationTableExists(t, ctx, db, "user_dislikes") {
		if want {
			t.Error("user_dislikes table is missing")
		}
		return
	}
	for _, spec := range []migrationColumnSpec{
		{table: "user_dislikes", column: "song_key", dataType: "text", nullable: "YES"},
		{table: "user_dislikes", column: "external_id", dataType: "text", nullable: "YES"},
	} {
		assertMigrationColumn(t, ctx, db, spec, want)
	}
	for _, index := range []string{
		"idx_user_dislikes_user_song_key",
		"idx_user_dislikes_user_external_id",
		"idx_user_dislikes_song_key",
		"idx_user_dislikes_external_id",
	} {
		if got := migrationIndexExists(t, ctx, db, index); got != want {
			t.Errorf("index %s present = %v, want %v", index, got, want)
		}
	}

	var dislikeDef, eventDef string
	if err := db.pool.QueryRow(ctx, `
		SELECT pg_get_constraintdef(oid)
		FROM pg_constraint
		WHERE conname = 'user_dislikes_check'
		  AND conrelid = to_regclass('user_dislikes')
	`).Scan(&dislikeDef); err != nil {
		t.Fatalf("read user_dislikes_check definition: %v", err)
	}
	if err := db.pool.QueryRow(ctx, `
		SELECT pg_get_constraintdef(oid)
		FROM pg_constraint
		WHERE conname = 'listening_events_event_type_check'
		  AND conrelid = to_regclass('listening_events')
	`).Scan(&eventDef); err != nil {
		t.Fatalf("read listening_events_event_type_check definition: %v", err)
	}
	for _, tc := range []struct {
		name  string
		def   string
		token string
	}{
		{name: "user_dislikes song_key", def: dislikeDef, token: "song_key"},
		{name: "user_dislikes external_id", def: dislikeDef, token: "external_id"},
		{name: "listening_events soft_skip", def: eventDef, token: "soft_skip"},
	} {
		if got := strings.Contains(tc.def, tc.token); got != want {
			t.Errorf("%s constraint contains %q = %v, want %v (definition: %s)", tc.name, tc.token, got, want, tc.def)
		}
	}
}

func assertRefreshTokenFamilyColumn(t *testing.T, ctx context.Context, db *testDB, want bool) {
	t.Helper()
	var exists bool
	if err := db.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM information_schema.columns
			WHERE table_schema = current_schema()
			  AND table_name = 'refresh_tokens'
			  AND column_name = 'family_id'
			  AND is_nullable = 'NO'
		)
	`).Scan(&exists); err != nil {
		t.Fatalf("check refresh_tokens.family_id column: %v", err)
	}
	if exists != want {
		t.Errorf("refresh_tokens.family_id present = %v, want %v", exists, want)
	}
	if got := migrationIndexExists(t, ctx, db, "idx_refresh_tokens_family_id"); got != want {
		t.Errorf("idx_refresh_tokens_family_id present = %v, want %v", got, want)
	}
}

func TestIntegrationMigrationsLifecycleAndIdempotency(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)

	assertDBVersion := func(t *testing.T, want int64) {
		t.Helper()
		var got int64
		err := db.pool.QueryRow(ctx, `
			SELECT version_id
			FROM goose_db_version
			WHERE is_applied
			ORDER BY id DESC
			LIMIT 1
		`).Scan(&got)
		if errors.Is(err, pgx.ErrNoRows) {
			got = 0
		} else if err != nil {
			t.Fatalf("read goose version: %v", err)
		}
		if got != want {
			t.Fatalf("goose version = %d, want %d", got, want)
		}
	}

	assertDBVersion(t, 7)
	assertMigrationTables(t, ctx, db, stage1Tables, true)
	assertStage3SchemaObjects(t, ctx, db, true)
	assertStage4AdaptationSchema(t, ctx, db, true)
	assertAdminAnalyticsIndexes(t, ctx, db, true)
	assertRefreshTokenFamilyColumn(t, ctx, db, true)

	// Verify defaults and relationships introduced by migration 00002.
	userID := uuid.MustParse("aaaaaaaa-aaaa-7aaa-8aaa-aaaaaaaaaaa1")
	trackA := uuid.MustParse("bbbbbbbb-bbbb-7bbb-8bbb-bbbbbbbbbbb1")
	trackB := uuid.MustParse("bbbbbbbb-bbbb-7bbb-8bbb-bbbbbbbbbbb2")
	trackC := uuid.MustParse("bbbbbbbb-bbbb-7bbb-8bbb-bbbbbbbbbbb3")
	impressionID := uuid.MustParse("cccccccc-cccc-7ccc-8ccc-ccccccccccc1")

	if _, err := db.pool.Exec(ctx, `
		INSERT INTO users (id, username, password_hash, role)
		VALUES ($1, 'migration-user', 'hash', 'user')
	`, userID); err != nil {
		t.Fatalf("insert migration test user: %v", err)
	}
	for _, track := range []struct {
		id    uuid.UUID
		title string
	}{
		{id: trackA, title: "Artist A"},
		{id: trackB, title: "Track Lyrics"},
		{id: trackC, title: "Impression Track"},
	} {
		if _, err := db.pool.Exec(ctx, `
			INSERT INTO tracks (id, artist, title, duration_sec)
			VALUES ($1, 'Artist', $2, 180)
		`, track.id, track.title); err != nil {
			t.Fatalf("insert migration test track %s: %v", track.title, err)
		}
	}

	// similar_tracks_cache new columns receive their defaults.
	if _, err := db.pool.Exec(ctx, `
		INSERT INTO similar_tracks_cache (source_track_id, target_artist, target_title, match_score, provider)
		VALUES ($1, 'Target Artist', 'Target Title', 0.75, 'yt_related')
	`, trackA); err != nil {
		t.Fatalf("insert legacy similar_tracks_cache row: %v", err)
	}
	var (
		targetExternalID string
		targetDuration   int
		targetCoverURL   string
	)
	if err := db.pool.QueryRow(ctx, `
		SELECT target_external_id, target_duration_sec, target_cover_url
		FROM similar_tracks_cache
		WHERE source_track_id = $1
	`, trackA).Scan(&targetExternalID, &targetDuration, &targetCoverURL); err != nil {
		t.Fatalf("query similar_tracks_cache defaults: %v", err)
	}
	if targetExternalID != "" || targetDuration != 0 || targetCoverURL != "" {
		t.Fatalf(
			"similar_tracks_cache defaults = (%q, %d, %q), want (\"\", 0, \"\")",
			targetExternalID, targetDuration, targetCoverURL,
		)
	}

	// artist_relations_cache defaults and composite primary key.
	if _, err := db.pool.Exec(ctx, `
		INSERT INTO artist_relations_cache (source_artist_norm, target_artist, target_artist_norm)
		VALUES ('artist a', 'Artist B', 'artist b')
	`); err != nil {
		t.Fatalf("insert artist_relations_cache row: %v", err)
	}
	var (
		deezerArtistID int64
		matchScore     float32
		fetchedAt      sql.NullTime
	)
	if err := db.pool.QueryRow(ctx, `
		SELECT deezer_artist_id, match_score, fetched_at
		FROM artist_relations_cache
		WHERE source_artist_norm = 'artist a' AND target_artist_norm = 'artist b'
	`).Scan(&deezerArtistID, &matchScore, &fetchedAt); err != nil {
		t.Fatalf("query artist_relations_cache defaults: %v", err)
	}
	if deezerArtistID != 0 || matchScore != 0.5 || !fetchedAt.Valid {
		t.Fatalf(
			"artist_relations_cache defaults = (%d, %v, valid=%v), want (0, 0.5, true)",
			deezerArtistID, matchScore, fetchedAt.Valid,
		)
	}
	if _, err := db.pool.Exec(ctx, `
		INSERT INTO artist_relations_cache (source_artist_norm, target_artist, target_artist_norm)
		VALUES ('artist a', 'Artist B', 'artist b')
	`); err == nil {
		t.Fatal("duplicate artist_relations_cache primary key insert succeeded")
	}

	// track_lyrics defaults and ON DELETE CASCADE from tracks.
	if _, err := db.pool.Exec(ctx, `INSERT INTO track_lyrics (track_id) VALUES ($1)`, trackB); err != nil {
		t.Fatalf("insert track_lyrics row: %v", err)
	}
	var (
		syncedLyrics, plainLyrics, lyricsProvider string
		instrumental                              bool
	)
	if err := db.pool.QueryRow(ctx, `
		SELECT synced_lyrics, plain_lyrics, instrumental, provider
		FROM track_lyrics
		WHERE track_id = $1
	`, trackB).Scan(&syncedLyrics, &plainLyrics, &instrumental, &lyricsProvider); err != nil {
		t.Fatalf("query track_lyrics defaults: %v", err)
	}
	if syncedLyrics != "" || plainLyrics != "" || instrumental || lyricsProvider != "lrclib" {
		t.Fatalf(
			"track_lyrics defaults = (%q, %q, %v, %q), want (\"\", \"\", false, \"lrclib\")",
			syncedLyrics, plainLyrics, instrumental, lyricsProvider,
		)
	}
	if _, err := db.pool.Exec(ctx, `DELETE FROM tracks WHERE id = $1`, trackB); err != nil {
		t.Fatalf("delete track with lyrics: %v", err)
	}
	if got := countRows(t, ctx, db, "track_lyrics"); got != 0 {
		t.Fatalf("track_lyrics rows after track delete = %d, want 0 (cascade)", got)
	}

	// recommendation_impressions CHECK constraints and listening_events SET NULL.
	if _, err := db.pool.Exec(ctx, `
		INSERT INTO recommendation_impressions (
			id, batch_id, user_id, track_id, artist, title,
			source_bucket, graph_provider, rank_position, predicted_score
		) VALUES ($1, $2, $3, $4, 'Artist', 'Title', 'graph_discovery', 'yt_related', 1, 1.5)
	`, impressionID, uuid.MustParse("dddddddd-dddd-7ddd-8ddd-ddddddddddd1"), userID, trackC); err != nil {
		t.Fatalf("insert recommendation_impressions row: %v", err)
	}
	if _, err := db.pool.Exec(ctx, `
		INSERT INTO recommendation_impressions (
			id, batch_id, user_id, artist, title, source_bucket, graph_provider, rank_position
		) VALUES ($1, $2, $3, 'Artist', 'Title', 'unknown_bucket', 'yt_related', 1)
	`, uuid.MustParse("eeeeeeee-eeee-7eee-8eee-eeeeeeeeeee1"), uuid.MustParse("dddddddd-dddd-7ddd-8ddd-ddddddddddd2"), userID); err == nil {
		t.Fatal("recommendation_impressions accepted invalid source_bucket")
	}
	if _, err := db.pool.Exec(ctx, `
		INSERT INTO recommendation_impressions (
			id, batch_id, user_id, artist, title, source_bucket, graph_provider, rank_position
		) VALUES ($1, $2, $3, 'Artist', 'Title', 'familiar', 'unknown_provider', 1)
	`, uuid.MustParse("eeeeeeee-eeee-7eee-8eee-eeeeeeeeeee2"), uuid.MustParse("dddddddd-dddd-7ddd-8ddd-ddddddddddd3"), userID); err == nil {
		t.Fatal("recommendation_impressions accepted invalid graph_provider")
	}

	if _, err := db.pool.Exec(ctx, `
		INSERT INTO listening_events (user_id, track_id, event_type, listen_percent, recommendation_id)
		VALUES ($1, $2, 'play_complete', 100, $3)
	`, userID, trackC, impressionID); err != nil {
		t.Fatalf("insert listening_events with recommendation_id: %v", err)
	}
	if _, err := db.pool.Exec(ctx, `DELETE FROM recommendation_impressions WHERE id = $1`, impressionID); err != nil {
		t.Fatalf("delete recommendation impression: %v", err)
	}
	var recommendationID *uuid.UUID
	if err := db.pool.QueryRow(ctx, `
		SELECT recommendation_id
		FROM listening_events
		WHERE user_id = $1 AND track_id = $2
	`, userID, trackC).Scan(&recommendationID); err != nil {
		t.Fatalf("query listening event after impression delete: %v", err)
	}
	if recommendationID != nil {
		t.Fatalf("listening_events.recommendation_id = %s after impression delete, want NULL", recommendationID)
	}

	// Migration 00007 accepts soft_skip events and metadata-only dislike rows.
	if _, err := db.pool.Exec(ctx, `
		INSERT INTO listening_events (user_id, track_id, event_type, listen_percent)
		VALUES ($1, $2, 'soft_skip', 35)
	`, userID, trackC); err != nil {
		t.Fatalf("insert soft_skip listening event: %v", err)
	}
	if _, err := db.pool.Exec(ctx, `
		INSERT INTO user_dislikes (user_id, song_key, external_id)
		VALUES ($1, 'artist|song', 'yt-migration')
	`, userID); err != nil {
		t.Fatalf("insert metadata-only dislike row: %v", err)
	}
	if _, err := db.pool.Exec(ctx, `
		INSERT INTO user_dislikes (user_id, song_key)
		VALUES ($1, 'artist|song')
	`, userID); err == nil {
		t.Fatal("duplicate user_id/song_key dislike row succeeded")
	}
	if _, err := db.pool.Exec(ctx, `
		INSERT INTO user_dislikes (user_id)
		VALUES ($1)
	`, userID); err == nil {
		t.Fatal("empty user_dislikes row succeeded")
	}

	// Repeated runs must be no-ops.
	if err := RunMigrations(ctx, db.dsn); err != nil {
		t.Fatalf("second RunMigrations() error = %v", err)
	}
	if err := RunMigrations(ctx, db.dsn); err != nil {
		t.Fatalf("third RunMigrations() error = %v", err)
	}
	assertDBVersion(t, 7)
	assertStage4AdaptationSchema(t, ctx, db, true)
	assertAdminAnalyticsIndexes(t, ctx, db, true)
	assertRefreshTokenFamilyColumn(t, ctx, db, true)
	if got := countRows(t, ctx, db, "users"); got != 1 {
		t.Fatalf("users after repeated migrations = %d, want 1", got)
	}
	if got := countRows(t, ctx, db, "similar_tracks_cache"); got != 1 {
		t.Fatalf("similar_tracks_cache after repeated migrations = %d, want 1", got)
	}

	sqlDB, err := sql.Open("pgx", db.dsn)
	if err != nil {
		t.Fatalf("open sql.DB for goose down/up: %v", err)
	}
	if err := sqlDB.PingContext(ctx); err != nil {
		_ = sqlDB.Close()
		t.Fatalf("ping sql.DB for goose down/up: %v", err)
	}

	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations.FS)
	if err != nil {
		_ = sqlDB.Close()
		t.Fatalf("create goose provider: %v", err)
	}
	defer func() {
		_ = provider.Close()
	}()

	// Rolling back 00007 removes metadata-only dislike fields and soft_skip
	// support while keeping stage 4 and all earlier schema objects intact.
	if _, err := provider.Down(ctx); err != nil {
		t.Fatalf("goose Down() from version 7 to 6 error = %v", err)
	}
	version, err := provider.GetDBVersion(ctx)
	if err != nil {
		t.Fatalf("goose GetDBVersion() after first Down: %v", err)
	}
	if version != 6 {
		t.Fatalf("goose version after first Down = %d, want 6", version)
	}
	assertStage4AdaptationSchema(t, ctx, db, false)
	assertRecommendationSettingsSchema(t, ctx, db, true)
	assertStage4SchemaObjects(t, ctx, db, true)
	assertRefreshTokenFamilyColumn(t, ctx, db, true)

	// Rolling back 00006 removes recommendation settings while keeping stage 4
	// and all earlier schema objects intact.
	if _, err := provider.Down(ctx); err != nil {
		t.Fatalf("goose Down() from version 6 to 5 error = %v", err)
	}
	version, err = provider.GetDBVersion(ctx)
	if err != nil {
		t.Fatalf("goose GetDBVersion() after second Down: %v", err)
	}
	if version != 5 {
		t.Fatalf("goose version after second Down = %d, want 5", version)
	}
	assertStage4AdaptationSchema(t, ctx, db, false)
	assertRecommendationSettingsSchema(t, ctx, db, false)
	assertStage4SchemaObjects(t, ctx, db, true)
	assertRefreshTokenFamilyColumn(t, ctx, db, true)

	// Rolling back 00005 removes stage 4 tables while preserving stage 3/4
	// baseline objects.
	if _, err := provider.Down(ctx); err != nil {
		t.Fatalf("goose Down() from version 5 to 4 error = %v", err)
	}
	version, err = provider.GetDBVersion(ctx)
	if err != nil {
		t.Fatalf("goose GetDBVersion() after third Down: %v", err)
	}
	if version != 4 {
		t.Fatalf("goose version after third Down = %d, want 4", version)
	}
	assertRecommendationSettingsSchema(t, ctx, db, false)
	assertStage4SchemaObjects(t, ctx, db, false)
	assertMigrationTables(t, ctx, db, stage1Tables, true)
	assertStage3SchemaObjects(t, ctx, db, true)
	assertAdminAnalyticsIndexes(t, ctx, db, true)
	assertRefreshTokenFamilyColumn(t, ctx, db, true)

	if err := db.pool.QueryRow(ctx, `
		SELECT target_external_id, target_duration_sec, target_cover_url
		FROM similar_tracks_cache
		WHERE source_track_id = $1
	`, trackA).Scan(&targetExternalID, &targetDuration, &targetCoverURL); err != nil {
		t.Fatalf("query similar_tracks_cache after Down to 4: %v", err)
	}
	if targetExternalID != "" || targetDuration != 0 || targetCoverURL != "" {
		t.Fatalf(
			"similar_tracks_cache defaults after Down to 4 = (%q, %d, %q), want (\"\", 0, \"\")",
			targetExternalID, targetDuration, targetCoverURL,
		)
	}

	// Re-applying 00005, 00006 and 00007 restores every migration object.
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("goose Up() to version 5 error = %v", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("goose Up() to version 6 error = %v", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("goose Up() to version 7 error = %v", err)
	}
	assertDBVersion(t, 7)
	assertStage4AdaptationSchema(t, ctx, db, true)
	assertRecommendationSettingsSchema(t, ctx, db, true)
	assertStage4SchemaObjects(t, ctx, db, true)
	assertMigrationTables(t, ctx, db, stage1Tables, true)
	assertStage3SchemaObjects(t, ctx, db, true)
	assertAdminAnalyticsIndexes(t, ctx, db, true)
	assertRefreshTokenFamilyColumn(t, ctx, db, true)

	// Rolling back 00007, 00006, 00005, 00004, 00003 and 00002 keeps stage 1 intact.
	for _, wantVersion := range []int64{6, 5, 4, 3, 2, 1} {
		if _, err := provider.Down(ctx); err != nil {
			t.Fatalf("goose Down() to version %d error = %v", wantVersion, err)
		}
		version, err = provider.GetDBVersion(ctx)
		if err != nil {
			t.Fatalf("goose GetDBVersion() after Down to %d: %v", wantVersion, err)
		}
		if version != wantVersion {
			t.Fatalf("goose version after Down = %d, want %d", version, wantVersion)
		}
	}
	assertStage4AdaptationSchema(t, ctx, db, false)
	assertRecommendationSettingsSchema(t, ctx, db, false)
	assertStage4SchemaObjects(t, ctx, db, false)
	assertMigrationTables(t, ctx, db, stage1Tables, true)
	assertStage3SchemaObjects(t, ctx, db, false)
	assertAdminAnalyticsIndexes(t, ctx, db, false)
	assertRefreshTokenFamilyColumn(t, ctx, db, false)

	// Re-applying all later migrations restores every object.
	for _, wantVersion := range []int64{2, 3, 4, 5, 6, 7} {
		if _, err := provider.Up(ctx); err != nil {
			t.Fatalf("goose Up() to version %d error = %v", wantVersion, err)
		}
	}
	assertDBVersion(t, 7)
	assertStage4AdaptationSchema(t, ctx, db, true)
	assertRecommendationSettingsSchema(t, ctx, db, true)
	assertStage4SchemaObjects(t, ctx, db, true)
	assertMigrationTables(t, ctx, db, stage1Tables, true)
	assertStage3SchemaObjects(t, ctx, db, true)
	assertAdminAnalyticsIndexes(t, ctx, db, true)
	assertRefreshTokenFamilyColumn(t, ctx, db, true)

	// Rolling back all migrations removes the whole schema, and Up restores it.
	for _, wantVersion := range []int64{6, 5, 4, 3, 2, 1, 0} {
		if _, err := provider.Down(ctx); err != nil {
			t.Fatalf("goose Down() to version %d error = %v", wantVersion, err)
		}
		version, err = provider.GetDBVersion(ctx)
		if err != nil {
			t.Fatalf("goose GetDBVersion() after Down to version %d: %v", wantVersion, err)
		}
		if version != wantVersion {
			t.Fatalf("goose version after Down = %d, want %d", version, wantVersion)
		}
	}
	assertRecommendationSettingsSchema(t, ctx, db, false)
	assertStage4SchemaObjects(t, ctx, db, false)
	assertMigrationTables(t, ctx, db, stage1Tables, false)
	assertStage3SchemaObjects(t, ctx, db, false)
	assertAdminAnalyticsIndexes(t, ctx, db, false)
	assertRefreshTokenFamilyColumn(t, ctx, db, false)

	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("goose Up() from empty schema error = %v", err)
	}
	assertDBVersion(t, 7)
	assertStage4AdaptationSchema(t, ctx, db, true)
	assertRecommendationSettingsSchema(t, ctx, db, true)
	assertStage4SchemaObjects(t, ctx, db, true)
	assertMigrationTables(t, ctx, db, stage1Tables, true)
	assertStage3SchemaObjects(t, ctx, db, true)
	assertAdminAnalyticsIndexes(t, ctx, db, true)
	assertRefreshTokenFamilyColumn(t, ctx, db, true)
}
