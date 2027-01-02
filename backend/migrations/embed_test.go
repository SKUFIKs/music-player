package migrations

import (
	"io/fs"
	"strings"
	"testing"
)

func TestEmbeddedInitialMigration(t *testing.T) {
	const migrationName = "00001_init_schema.sql"

	entries, err := fs.Glob(FS, "*.sql")
	if err != nil {
		t.Fatalf("glob embedded migrations: %v", err)
	}

	found := false
	for _, entry := range entries {
		if entry == migrationName {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("embedded migrations %v do not contain %s", entries, migrationName)
	}

	content, err := fs.ReadFile(FS, migrationName)
	if err != nil {
		t.Fatalf("read embedded migration %s: %v", migrationName, err)
	}

	sql := string(content)
	upIndex := strings.Index(sql, "-- +goose Up")
	downIndex := strings.Index(sql, "-- +goose Down")
	if upIndex == -1 {
		t.Fatal("initial migration does not contain goose Up annotation")
	}
	if downIndex == -1 {
		t.Fatal("initial migration does not contain goose Down annotation")
	}
	if upIndex >= downIndex {
		t.Fatal("initial migration must define Up before Down")
	}

	for _, table := range []string{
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
	} {
		if !strings.Contains(sql[:downIndex], "CREATE TABLE "+table) {
			t.Errorf("Up migration does not create table %s", table)
		}
		if !strings.Contains(sql[downIndex:], "DROP TABLE IF EXISTS "+table+";") {
			t.Errorf("Down migration does not drop table %s", table)
		}
	}
}

func TestEmbeddedStage3Migration(t *testing.T) {
	const migrationName = "00002_stage3_reco_playlists_lyrics.sql"

	entries, err := fs.Glob(FS, "*.sql")
	if err != nil {
		t.Fatalf("glob embedded migrations: %v", err)
	}

	found := false
	for _, entry := range entries {
		if entry == migrationName {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("embedded migrations %v do not contain %s", entries, migrationName)
	}

	content, err := fs.ReadFile(FS, migrationName)
	if err != nil {
		t.Fatalf("read embedded migration %s: %v", migrationName, err)
	}

	sql := string(content)
	upIndex := strings.Index(sql, "-- +goose Up")
	downIndex := strings.Index(sql, "-- +goose Down")
	if upIndex == -1 {
		t.Fatal("stage 3 migration does not contain goose Up annotation")
	}
	if downIndex == -1 {
		t.Fatal("stage 3 migration does not contain goose Down annotation")
	}
	if upIndex >= downIndex {
		t.Fatal("stage 3 migration must define Up before Down")
	}

	up := sql[upIndex:downIndex]
	down := sql[downIndex:]

	for _, table := range []string{
		"artist_relations_cache",
		"recommendation_impressions",
		"track_lyrics",
	} {
		if !strings.Contains(up, "CREATE TABLE "+table) {
			t.Errorf("stage 3 Up migration does not create table %s", table)
		}
		if !strings.Contains(down, "DROP TABLE IF EXISTS "+table+";") {
			t.Errorf("stage 3 Down migration does not drop table %s", table)
		}
	}

	for _, fragment := range []string{
		"ALTER TABLE similar_tracks_cache",
		"ADD COLUMN IF NOT EXISTS target_external_id TEXT NOT NULL DEFAULT ''",
		"ADD COLUMN IF NOT EXISTS target_duration_sec INT NOT NULL DEFAULT 0",
		"ADD COLUMN IF NOT EXISTS target_cover_url TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE listening_events",
		"ADD COLUMN IF NOT EXISTS recommendation_id UUID REFERENCES recommendation_impressions(id) ON DELETE SET NULL",
		"CREATE INDEX idx_artist_relations_fetched",
		"CREATE INDEX idx_reco_impressions_user_time",
		"CREATE INDEX idx_reco_impressions_bucket_time",
		"CREATE INDEX idx_listening_events_reco_id",
	} {
		if !strings.Contains(up, fragment) {
			t.Errorf("stage 3 Up migration does not contain %q", fragment)
		}
	}

	for _, fragment := range []string{
		"DROP INDEX IF EXISTS idx_listening_events_reco_id",
		"ALTER TABLE listening_events DROP COLUMN IF EXISTS recommendation_id",
		"ALTER TABLE similar_tracks_cache",
		"DROP COLUMN IF EXISTS target_cover_url",
		"DROP COLUMN IF EXISTS target_duration_sec",
		"DROP COLUMN IF EXISTS target_external_id",
	} {
		if !strings.Contains(down, fragment) {
			t.Errorf("stage 3 Down migration does not contain %q", fragment)
		}
	}
}

func TestEmbeddedAdminAnalyticsIndexesMigration(t *testing.T) {
	const migrationName = "00003_admin_analytics_indexes.sql"

	content, err := fs.ReadFile(FS, migrationName)
	if err != nil {
		t.Fatalf("read embedded migration %s: %v", migrationName, err)
	}

	sql := string(content)
	upIndex := strings.Index(sql, "-- +goose Up")
	downIndex := strings.Index(sql, "-- +goose Down")
	if upIndex == -1 {
		t.Fatal("admin analytics migration does not contain goose Up annotation")
	}
	if downIndex == -1 {
		t.Fatal("admin analytics migration does not contain goose Down annotation")
	}
	if upIndex >= downIndex {
		t.Fatal("admin analytics migration must define Up before Down")
	}

	up := sql[upIndex:downIndex]
	down := sql[downIndex:]
	for _, index := range adminAnalyticsIndexes {
		if !strings.Contains(up, "CREATE INDEX IF NOT EXISTS "+index) {
			t.Errorf("Up migration does not create index %s", index)
		}
		if !strings.Contains(down, "DROP INDEX IF EXISTS "+index+";") {
			t.Errorf("Down migration does not drop index %s", index)
		}
	}
}

var adminAnalyticsIndexes = []string{
	"idx_listening_events_created_at",
	"idx_invite_codes_created_at",
}

func TestEmbeddedRefreshTokenFamilyMigration(t *testing.T) {
	const migrationName = "00004_refresh_token_families.sql"
	content, err := fs.ReadFile(FS, migrationName)
	if err != nil {
		t.Fatalf("read embedded migration %s: %v", migrationName, err)
	}
	sql := string(content)
	upIndex := strings.Index(sql, "-- +goose Up")
	downIndex := strings.Index(sql, "-- +goose Down")
	if upIndex == -1 || downIndex == -1 || upIndex >= downIndex {
		t.Fatal("refresh token family migration must define Up before Down")
	}
	up := sql[upIndex:downIndex]
	down := sql[downIndex:]
	for _, fragment := range []string{
		"ADD COLUMN family_id UUID",
		"ALTER COLUMN family_id SET NOT NULL",
		"CREATE INDEX idx_refresh_tokens_family_id",
	} {
		if !strings.Contains(up, fragment) {
			t.Errorf("refresh token family Up migration does not contain %q", fragment)
		}
	}
	for _, fragment := range []string{
		"DROP INDEX IF EXISTS idx_refresh_tokens_family_id",
		"DROP COLUMN family_id",
	} {
		if !strings.Contains(down, fragment) {
			t.Errorf("refresh token family Down migration does not contain %q", fragment)
		}
	}
}

func TestEmbeddedStage4RecommendationMigration(t *testing.T) {
	const migrationName = "00005_stage4_recommendation.sql"
	content, err := fs.ReadFile(FS, migrationName)
	if err != nil {
		t.Fatalf("read embedded migration %s: %v", migrationName, err)
	}
	sql := string(content)
	upIndex := strings.Index(sql, "-- +goose Up")
	downIndex := strings.Index(sql, "-- +goose Down")
	if upIndex == -1 || downIndex == -1 || upIndex >= downIndex {
		t.Fatal("stage 4 migration must define Up before Down")
	}
	up, down := sql[upIndex:downIndex], sql[downIndex:]

	for _, table := range []string{"user_dislikes", "user_profiles"} {
		if !strings.Contains(up, "CREATE TABLE IF NOT EXISTS "+table) {
			t.Errorf("stage 4 Up migration does not create table %s", table)
		}
		if !strings.Contains(down, "DROP TABLE IF EXISTS "+table+";") {
			t.Errorf("stage 4 Down migration does not drop table %s", table)
		}
	}
	for _, fragment := range []string{
		"ALTER TABLE tracks",
		"ADD COLUMN IF NOT EXISTS artist_id",
		"ADD COLUMN IF NOT EXISTS genres JSONB",
		"ADD COLUMN IF NOT EXISTS release_year",
		"ADD COLUMN IF NOT EXISTS popularity",
		"ALTER TABLE listening_events",
		"ADD COLUMN IF NOT EXISTS listened_ms",
		"ADD COLUMN IF NOT EXISTS duration_ms",
		"ADD COLUMN IF NOT EXISTS session_id",
		"add_to_playlist",
		"CREATE UNIQUE INDEX IF NOT EXISTS idx_user_dislikes_user_track",
		"CREATE UNIQUE INDEX IF NOT EXISTS idx_user_dislikes_user_artist",
		"CREATE INDEX IF NOT EXISTS idx_similar_tracks_source_fetched",
	} {
		if !strings.Contains(up, fragment) {
			t.Errorf("stage 4 Up migration does not contain %q", fragment)
		}
	}
}

func TestEmbeddedRecommendationSettingsMigration(t *testing.T) {
	const migrationName = "00006_recommendation_settings.sql"
	content, err := fs.ReadFile(FS, migrationName)
	if err != nil {
		t.Fatalf("read embedded migration %s: %v", migrationName, err)
	}
	sql := string(content)
	upIndex := strings.Index(sql, "-- +goose Up")
	downIndex := strings.Index(sql, "-- +goose Down")
	if upIndex == -1 || downIndex == -1 || upIndex >= downIndex {
		t.Fatal("recommendation settings migration must define Up before Down")
	}
	up, down := sql[upIndex:downIndex], sql[downIndex:]
	for _, fragment := range []string{
		"CREATE TABLE IF NOT EXISTS recommendation_settings",
		"graph_discovery_weight",
		"familiar_unplayed_hours",
		"skip_penalty_multiplier",
		"anti_clump_window",
		"INSERT INTO recommendation_settings",
		"idx_reco_impressions_shown_at",
		"idx_listening_events_type_created",
	} {
		if !strings.Contains(up, fragment) {
			t.Errorf("recommendation settings Up migration does not contain %q", fragment)
		}
	}
	for _, fragment := range []string{
		"DROP INDEX IF EXISTS idx_listening_events_type_created;",
		"DROP INDEX IF EXISTS idx_reco_impressions_shown_at;",
		"DROP TABLE IF EXISTS recommendation_settings;",
	} {
		if !strings.Contains(down, fragment) {
			t.Errorf("recommendation settings Down migration does not contain %q", fragment)
		}
	}
}

func TestEmbeddedStage4DislikeFiltersMigration(t *testing.T) {
	const migrationName = "00007_stage4_dislike_filters.sql"
	content, err := fs.ReadFile(FS, migrationName)
	if err != nil {
		t.Fatalf("read embedded migration %s: %v", migrationName, err)
	}
	sql := string(content)
	upIndex := strings.Index(sql, "-- +goose Up")
	downIndex := strings.Index(sql, "-- +goose Down")
	if upIndex == -1 || downIndex == -1 || upIndex >= downIndex {
		t.Fatal("stage 4 dislike filters migration must define Up before Down")
	}
	up, down := sql[upIndex:downIndex], sql[downIndex:]
	for _, fragment := range []string{
		"ADD COLUMN IF NOT EXISTS song_key TEXT",
		"ADD COLUMN IF NOT EXISTS external_id TEXT",
		"DROP CONSTRAINT IF EXISTS user_dislikes_check",
		"OR (song_key IS NOT NULL AND btrim(song_key) <> '')",
		"OR (external_id IS NOT NULL AND btrim(external_id) <> '')",
		"idx_user_dislikes_user_song_key",
		"idx_user_dislikes_user_external_id",
		"idx_user_dislikes_song_key",
		"idx_user_dislikes_external_id",
		"'soft_skip'",
		"listening_events_event_type_check",
	} {
		if !strings.Contains(up, fragment) {
			t.Errorf("stage 4 dislike filters Up migration does not contain %q", fragment)
		}
	}
	for _, fragment := range []string{
		"DROP INDEX IF EXISTS idx_user_dislikes_external_id",
		"DROP INDEX IF EXISTS idx_user_dislikes_song_key",
		"DROP INDEX IF EXISTS idx_user_dislikes_user_external_id",
		"DROP INDEX IF EXISTS idx_user_dislikes_user_song_key",
		"DROP COLUMN IF EXISTS external_id",
		"DROP COLUMN IF EXISTS song_key",
		"DELETE FROM listening_events WHERE event_type = 'soft_skip'",
		"listening_events_event_type_check",
	} {
		if !strings.Contains(down, fragment) {
			t.Errorf("stage 4 dislike filters Down migration does not contain %q", fragment)
		}
	}
}
