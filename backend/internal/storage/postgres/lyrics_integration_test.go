package postgres

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

func TestIntegrationLyricsRepositoryLifecycle(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)

	trackID := insertTestTrack(t, ctx, db, "AC/DC", "Back In Black")

	artist, title, durationSec, err := db.store.GetTrackMetadata(ctx, trackID)
	if err != nil {
		t.Fatalf("GetTrackMetadata() error = %v", err)
	}
	if artist != "AC/DC" || title != "Back In Black" || durationSec != 180 {
		t.Fatalf("GetTrackMetadata() = (%q, %q, %d), want (AC/DC, Back In Black, 180)",
			artist, title, durationSec)
	}

	unknownID := mustUUIDv7(t)
	if _, _, _, err := db.store.GetTrackMetadata(ctx, unknownID); !errors.Is(err, domain.ErrTrackNotFound) {
		t.Fatalf("GetTrackMetadata(unknown) error = %v, want ErrTrackNotFound", err)
	}
	if _, _, _, err := db.store.GetTrackMetadata(ctx, uuid.Nil); !errors.Is(err, domain.ErrTrackNotFound) {
		t.Fatalf("GetTrackMetadata(nil) error = %v, want ErrTrackNotFound", err)
	}

	cached, found, err := db.store.GetCachedLyrics(ctx, trackID)
	if err != nil {
		t.Fatalf("GetCachedLyrics() on empty cache error = %v", err)
	}
	if found {
		t.Fatalf("GetCachedLyrics() found = true on empty cache; got %+v", cached)
	}
	if _, found, err := db.store.GetCachedLyrics(ctx, unknownID); err != nil || found {
		t.Fatalf("GetCachedLyrics(unknown) = (found:%v, err:%v), want (false, nil)", found, err)
	}

	fetchedAt := time.Date(2026, 12, 26, 10, 15, 0, 0, time.UTC)
	first := domain.TrackLyrics{
		TrackID:      trackID,
		SyncedLyrics: "[00:01.00] Back\n[00:02.50] Привет",
		PlainLyrics:  "Back\nПривет",
		Instrumental: false,
		Provider:     domain.LyricsProviderLRCLIB,
		FetchedAt:    fetchedAt,
	}
	if err := db.store.UpsertLyrics(ctx, first); err != nil {
		t.Fatalf("UpsertLyrics() error = %v", err)
	}

	cached, found, err = db.store.GetCachedLyrics(ctx, trackID)
	if err != nil {
		t.Fatalf("GetCachedLyrics() after insert error = %v", err)
	}
	if !found {
		t.Fatal("GetCachedLyrics() found = false after insert")
	}
	assertStoreLyricsEqual(t, cached, first)

	// Upsert replaces the same row rather than inserting a duplicate.
	updatedAt := fetchedAt.Add(2 * time.Hour)
	updated := domain.TrackLyrics{
		TrackID:      trackID,
		SyncedLyrics: "",
		PlainLyrics:  "",
		Instrumental: true,
		Provider:     domain.LyricsProviderLRCLIB,
		FetchedAt:    updatedAt,
	}
	if err := db.store.UpsertLyrics(ctx, updated); err != nil {
		t.Fatalf("second UpsertLyrics() error = %v", err)
	}
	cached, found, err = db.store.GetCachedLyrics(ctx, trackID)
	if err != nil {
		t.Fatalf("GetCachedLyrics() after update error = %v", err)
	}
	if !found {
		t.Fatal("GetCachedLyrics() found = false after update")
	}
	assertStoreLyricsEqual(t, cached, updated)
	if got := countRows(t, ctx, db, "track_lyrics"); got != 1 {
		t.Fatalf("track_lyrics rows = %d, want 1", got)
	}
}

func TestIntegrationLyricsRepositoryEmptyAndInstrumentalResults(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)

	trackID := insertTestTrack(t, ctx, db, "Artist", "Missing")
	fetchedAt := time.Date(2026, 12, 26, 11, 0, 0, 0, time.UTC)

	// A cached LRCLIB 404: empty strings and instrumental=false.
	empty := domain.TrackLyrics{
		TrackID:      trackID,
		SyncedLyrics: "",
		PlainLyrics:  "",
		Instrumental: false,
		Provider:     domain.LyricsProviderLRCLIB,
		FetchedAt:    fetchedAt,
	}
	if err := db.store.UpsertLyrics(ctx, empty); err != nil {
		t.Fatalf("UpsertLyrics(empty) error = %v", err)
	}
	cached, found, err := db.store.GetCachedLyrics(ctx, trackID)
	if err != nil {
		t.Fatalf("GetCachedLyrics(empty) error = %v", err)
	}
	if !found {
		t.Fatal("GetCachedLyrics(empty) found = false")
	}
	assertStoreLyricsEqual(t, cached, empty)

	// Instrumental updates the same cache row.
	instrumental := domain.TrackLyrics{
		TrackID:      trackID,
		SyncedLyrics: "",
		PlainLyrics:  "",
		Instrumental: true,
		Provider:     domain.LyricsProviderLRCLIB,
		FetchedAt:    fetchedAt.Add(time.Minute),
	}
	if err := db.store.UpsertLyrics(ctx, instrumental); err != nil {
		t.Fatalf("UpsertLyrics(instrumental) error = %v", err)
	}
	cached, found, err = db.store.GetCachedLyrics(ctx, trackID)
	if err != nil || !found {
		t.Fatalf("GetCachedLyrics(instrumental) = (found:%v, err:%v), want (true, nil)", found, err)
	}
	assertStoreLyricsEqual(t, cached, instrumental)
	if got := countRows(t, ctx, db, "track_lyrics"); got != 1 {
		t.Fatalf("track_lyrics rows = %d, want 1", got)
	}

	// Zero FetchedAt defaults to the current UTC time.
	before := time.Now().UTC().Add(-time.Second)
	zeroFetched := domain.TrackLyrics{
		TrackID:     trackID,
		PlainLyrics: "plain",
		Provider:    domain.LyricsProviderLRCLIB,
	}
	if err := db.store.UpsertLyrics(ctx, zeroFetched); err != nil {
		t.Fatalf("UpsertLyrics(zero fetched_at) error = %v", err)
	}
	after := time.Now().UTC().Add(time.Second)
	cached, found, err = db.store.GetCachedLyrics(ctx, trackID)
	if err != nil || !found {
		t.Fatalf("GetCachedLyrics(zero fetched_at) = (found:%v, err:%v), want (true, nil)", found, err)
	}
	if cached.FetchedAt.IsZero() || cached.FetchedAt.Before(before) || cached.FetchedAt.After(after) {
		t.Fatalf("FetchedAt = %s, want between %s and %s", cached.FetchedAt, before, after)
	}
	if cached.FetchedAt.Location() != time.UTC {
		t.Fatalf("FetchedAt location = %v, want UTC", cached.FetchedAt.Location())
	}
	if cached.PlainLyrics != "plain" || cached.Instrumental {
		t.Fatalf("cached = %+v, want plain lyrics, non-instrumental", cached)
	}
}

func TestIntegrationLyricsRepositoryCascadeAndValidation(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)

	trackID := insertTestTrack(t, ctx, db, "Artist", "Cascade")
	value := domain.TrackLyrics{
		TrackID:      trackID,
		SyncedLyrics: "[00:01.00] line",
		PlainLyrics:  "line",
		Provider:     domain.LyricsProviderLRCLIB,
		FetchedAt:    fixedNow(),
	}
	if err := db.store.UpsertLyrics(ctx, value); err != nil {
		t.Fatalf("UpsertLyrics() error = %v", err)
	}
	if got := countRows(t, ctx, db, "track_lyrics"); got != 1 {
		t.Fatalf("track_lyrics rows = %d, want 1", got)
	}

	if _, err := db.pool.Exec(ctx, `DELETE FROM tracks WHERE id = $1`, trackID); err != nil {
		t.Fatalf("delete track: %v", err)
	}
	if _, found, err := db.store.GetCachedLyrics(ctx, trackID); err != nil || found {
		t.Fatalf("GetCachedLyrics(after track delete) = (found:%v, err:%v), want (false, nil)", found, err)
	}
	if got := countRows(t, ctx, db, "track_lyrics"); got != 0 {
		t.Fatalf("track_lyrics rows after track delete = %d, want 0", got)
	}
	if _, _, _, err := db.store.GetTrackMetadata(ctx, trackID); !errors.Is(err, domain.ErrTrackNotFound) {
		t.Fatalf("GetTrackMetadata(after delete) error = %v, want ErrTrackNotFound", err)
	}

	// Upsert for a non-existent track maps the foreign key violation.
	unknownID := mustUUIDv7(t)
	err := db.store.UpsertLyrics(ctx, domain.TrackLyrics{
		TrackID:  unknownID,
		Provider: domain.LyricsProviderLRCLIB,
	})
	if !errors.Is(err, domain.ErrTrackNotFound) {
		t.Fatalf("UpsertLyrics(unknown track) error = %v, want ErrTrackNotFound", err)
	}

	invalid := []domain.TrackLyrics{
		{Provider: domain.LyricsProviderLRCLIB},
		{TrackID: trackID},
		{TrackID: trackID, Provider: "   "},
	}
	for i, item := range invalid {
		if err := db.store.UpsertLyrics(ctx, item); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("invalid[%d] UpsertLyrics() error = %v, want ErrValidation", i, err)
		}
	}
	if got := countRows(t, ctx, db, "track_lyrics"); got != 0 {
		t.Fatalf("track_lyrics rows after invalid writes = %d, want 0", got)
	}
}

func assertStoreLyricsEqual(t *testing.T, got, want domain.TrackLyrics) {
	t.Helper()
	if got.TrackID != want.TrackID {
		t.Errorf("TrackID = %s, want %s", got.TrackID, want.TrackID)
	}
	if got.SyncedLyrics != want.SyncedLyrics {
		t.Errorf("SyncedLyrics = %q, want %q", got.SyncedLyrics, want.SyncedLyrics)
	}
	if got.PlainLyrics != want.PlainLyrics {
		t.Errorf("PlainLyrics = %q, want %q", got.PlainLyrics, want.PlainLyrics)
	}
	if got.Instrumental != want.Instrumental {
		t.Errorf("Instrumental = %v, want %v", got.Instrumental, want.Instrumental)
	}
	if got.Provider != want.Provider {
		t.Errorf("Provider = %q, want %q", got.Provider, want.Provider)
	}
	if !got.FetchedAt.Equal(want.FetchedAt) {
		t.Errorf("FetchedAt = %s, want %s", got.FetchedAt, want.FetchedAt)
	}
}
