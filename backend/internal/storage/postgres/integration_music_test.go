package postgres

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

func TestIntegrationResolveTrack(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)

	invalidInput := domain.TrackResolveInput{
		Provider:    domain.Provider("spotify"),
		ExternalID:  "bad",
		Artist:      "Artist",
		Title:       "Title",
		DurationSec: 120,
	}
	if _, created, err := db.store.ResolveTrack(ctx, invalidInput); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("ResolveTrack(invalid) error = %v, want ErrValidation", err)
	} else if created {
		t.Fatal("ResolveTrack(invalid) created = true, want false")
	}
	if got := countRows(t, ctx, db, "tracks"); got != 0 {
		t.Fatalf("tracks count after invalid input = %d, want 0", got)
	}
	if got := countRows(t, ctx, db, "track_sources"); got != 0 {
		t.Fatalf("track_sources count after invalid input = %d, want 0", got)
	}

	input := domain.TrackResolveInput{
		Provider:    domain.ProviderYTMusic,
		ExternalID:  "ext-shared",
		Artist:      "Rick Astley",
		Title:       "Never Gonna Give You Up",
		Album:       "Whenever You Need Somebody",
		DurationSec: 213,
		CoverURL:    "https://img.example/cover.jpg",
	}
	trackID, created, err := db.store.ResolveTrack(ctx, input)
	if err != nil {
		t.Fatalf("ResolveTrack(new) error = %v", err)
	}
	if !created {
		t.Fatal("ResolveTrack(new) created = false, want true")
	}
	if trackID == uuid.Nil || trackID.Version() != uuid.Version(7) {
		t.Fatalf("ResolveTrack(new) track ID = %s (version %d), want UUIDv7", trackID, trackID.Version())
	}

	var (
		artist, title, album, coverURL, tags string
		durationSec                          int
		trackCreatedAt                       time.Time
	)
	err = db.pool.QueryRow(ctx, `
		SELECT artist, title, album, duration_sec, cover_url, tags::text, created_at
		FROM tracks
		WHERE id = $1
	`, trackID).Scan(&artist, &title, &album, &durationSec, &coverURL, &tags, &trackCreatedAt)
	if err != nil {
		t.Fatalf("query created track: %v", err)
	}
	if artist != input.Artist || title != input.Title || album != input.Album {
		t.Errorf("track metadata = (%q, %q, %q), want (%q, %q, %q)", artist, title, album, input.Artist, input.Title, input.Album)
	}
	if durationSec != input.DurationSec || coverURL != input.CoverURL {
		t.Errorf("track duration/cover = (%d, %q), want (%d, %q)", durationSec, coverURL, input.DurationSec, input.CoverURL)
	}
	if tags != "[]" {
		t.Errorf("track tags = %s, want []", tags)
	}
	if trackCreatedAt.IsZero() {
		t.Error("track created_at is zero")
	}

	var (
		sourceID      uuid.UUID
		sourceTrackID uuid.UUID
		provider      string
		externalID    string
		isVerified    bool
		brokenReports int
		sourceCreated time.Time
	)
	err = db.pool.QueryRow(ctx, `
		SELECT id, track_id, provider, external_id, is_verified, broken_reports_count, created_at
		FROM track_sources
		WHERE provider = $1 AND external_id = $2
	`, string(input.Provider), input.ExternalID).Scan(
		&sourceID,
		&sourceTrackID,
		&provider,
		&externalID,
		&isVerified,
		&brokenReports,
		&sourceCreated,
	)
	if err != nil {
		t.Fatalf("query created track source: %v", err)
	}
	if sourceID == uuid.Nil || sourceID.Version() != uuid.Version(7) {
		t.Errorf("track source ID = %s (version %d), want UUIDv7", sourceID, sourceID.Version())
	}
	if sourceTrackID != trackID {
		t.Errorf("track source track_id = %s, want %s", sourceTrackID, trackID)
	}
	if provider != string(input.Provider) || externalID != input.ExternalID {
		t.Errorf("track source key = (%q, %q), want (%q, %q)", provider, externalID, input.Provider, input.ExternalID)
	}
	if isVerified || brokenReports != 0 {
		t.Errorf("track source flags = (verified=%v, broken=%d), want (false, 0)", isVerified, brokenReports)
	}
	if sourceCreated.IsZero() {
		t.Error("track source created_at is zero")
	}

	// Repeating the resolve returns the same track and does not duplicate or
	// rewrite it.
	repeatInput := input
	repeatInput.Title = "Changed Title"
	repeatInput.Album = "Changed Album"
	repeatInput.DurationSec = 999
	repeatInput.CoverURL = "https://changed.example/cover.jpg"
	repeatedID, repeatedCreated, err := db.store.ResolveTrack(ctx, repeatInput)
	if err != nil {
		t.Fatalf("ResolveTrack(repeat) error = %v", err)
	}
	if repeatedCreated {
		t.Fatal("ResolveTrack(repeat) created = true, want false")
	}
	if repeatedID != trackID {
		t.Fatalf("ResolveTrack(repeat) track ID = %s, want %s", repeatedID, trackID)
	}
	if got := countRows(t, ctx, db, "tracks"); got != 1 {
		t.Errorf("tracks count after repeat = %d, want 1", got)
	}
	if got := countRows(t, ctx, db, "track_sources"); got != 1 {
		t.Errorf("track_sources count after repeat = %d, want 1", got)
	}
	if err := db.pool.QueryRow(ctx, `SELECT title FROM tracks WHERE id = $1`, trackID).Scan(&title); err != nil {
		t.Fatalf("query repeated track title: %v", err)
	}
	if title != input.Title {
		t.Errorf("repeat changed existing track title to %q, want %q", title, input.Title)
	}

	// The same external_id under another provider creates a separate canonical
	// track.
	scInput := input
	scInput.Provider = domain.ProviderSoundCloud
	scInput.Artist = "SoundCloud Artist"
	scInput.Title = "SoundCloud Track"
	scInput.Album = ""
	scInput.DurationSec = 180
	scInput.CoverURL = ""
	scTrackID, scCreated, err := db.store.ResolveTrack(ctx, scInput)
	if err != nil {
		t.Fatalf("ResolveTrack(soundcloud) error = %v", err)
	}
	if !scCreated {
		t.Fatal("ResolveTrack(soundcloud) created = false, want true")
	}
	if scTrackID == trackID {
		t.Fatalf("ResolveTrack(soundcloud) reused yt_music track ID %s", trackID)
	}
	if scTrackID.Version() != uuid.Version(7) {
		t.Errorf("soundcloud track ID version = %d, want 7", scTrackID.Version())
	}

	scRepeatedID, scRepeatedCreated, err := db.store.ResolveTrack(ctx, scInput)
	if err != nil {
		t.Fatalf("ResolveTrack(soundcloud repeat) error = %v", err)
	}
	if scRepeatedCreated || scRepeatedID != scTrackID {
		t.Errorf(
			"ResolveTrack(soundcloud repeat) = (%s, created=%v), want (%s, created=false)",
			scRepeatedID,
			scRepeatedCreated,
			scTrackID,
		)
	}
	if got := countRows(t, ctx, db, "tracks"); got != 2 {
		t.Errorf("tracks count after two providers = %d, want 2", got)
	}
	if got := countRows(t, ctx, db, "track_sources"); got != 2 {
		t.Errorf("track_sources count after two providers = %d, want 2", got)
	}

	var ytSourceTrack, scSourceTrack uuid.UUID
	if err := db.pool.QueryRow(ctx, `
		SELECT track_id FROM track_sources WHERE provider = $1 AND external_id = $2
	`, string(domain.ProviderYTMusic), input.ExternalID).Scan(&ytSourceTrack); err != nil {
		t.Fatalf("query yt_music source: %v", err)
	}
	if err := db.pool.QueryRow(ctx, `
		SELECT track_id FROM track_sources WHERE provider = $1 AND external_id = $2
	`, string(domain.ProviderSoundCloud), scInput.ExternalID).Scan(&scSourceTrack); err != nil {
		t.Fatalf("query soundcloud source: %v", err)
	}
	if ytSourceTrack != trackID || scSourceTrack != scTrackID {
		t.Errorf("provider source mapping = (yt=%s, sc=%s), want (%s, %s)", ytSourceTrack, scSourceTrack, trackID, scTrackID)
	}

	// Stream URLs are intentionally absent from the persistence schema.
	var streamColumns int
	err = db.pool.QueryRow(ctx, `
		SELECT count(*)
		FROM information_schema.columns
		WHERE table_schema = current_schema()
		  AND table_name IN ('tracks', 'track_sources')
		  AND column_name IN ('stream_url', 'audio_url', 'download_url', 'source_url')
	`).Scan(&streamColumns)
	if err != nil {
		t.Fatalf("check stream URL columns: %v", err)
	}
	if streamColumns != 0 {
		t.Errorf("schema has %d stream URL columns, want 0", streamColumns)
	}
}

func TestIntegrationResolveTrackConcurrentRace(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)
	input := domain.TrackResolveInput{
		Provider:    domain.ProviderSoundCloud,
		ExternalID:  "race-external",
		Artist:      "Race Artist",
		Title:       "Race Track",
		DurationSec: 200,
	}

	type result struct {
		trackID uuid.UUID
		created bool
		err     error
	}
	const workers = 8
	results := make(chan result, workers)
	start := make(chan struct{})
	var wg sync.WaitGroup

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			trackID, created, err := db.store.ResolveTrack(ctx, input)
			results <- result{trackID: trackID, created: created, err: err}
		}()
	}

	close(start)
	wg.Wait()
	close(results)

	var (
		firstID  uuid.UUID
		createdN int
	)
	for i := 0; i < workers; i++ {
		res := <-results
		if res.err != nil {
			t.Fatalf("concurrent ResolveTrack() error = %v", res.err)
		}
		if res.trackID == uuid.Nil {
			t.Fatal("concurrent ResolveTrack() returned nil track ID")
		}
		if firstID == uuid.Nil {
			firstID = res.trackID
		} else if res.trackID != firstID {
			t.Errorf("concurrent ResolveTrack() returned track ID %s, want %s", res.trackID, firstID)
		}
		if res.created {
			createdN++
		}
	}
	if createdN != 1 {
		t.Errorf("concurrent ResolveTrack() created=true count = %d, want 1", createdN)
	}
	if got := countRows(t, ctx, db, "tracks"); got != 1 {
		t.Errorf("tracks count after concurrent resolve = %d, want 1", got)
	}
	if got := countRows(t, ctx, db, "track_sources"); got != 1 {
		t.Errorf("track_sources count after concurrent resolve = %d, want 1", got)
	}

	var sourceTrackID uuid.UUID
	if err := db.pool.QueryRow(ctx, `
		SELECT track_id
		FROM track_sources
		WHERE provider = $1 AND external_id = $2
	`, string(input.Provider), input.ExternalID).Scan(&sourceTrackID); err != nil {
		t.Fatalf("query raced track source: %v", err)
	}
	if sourceTrackID != firstID {
		t.Errorf("raced source track_id = %s, want %s", sourceTrackID, firstID)
	}
}

func TestIntegrationSetReaction(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)
	user := insertTestUser(t, ctx, db, "alex", domain.RoleUser)
	trackID := insertTestTrack(t, ctx, db, "Artist", "Track")

	if err := db.store.SetReaction(ctx, user.ID, trackID, domain.Reaction(2)); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("SetReaction(invalid) error = %v, want ErrValidation", err)
	}
	if got := countRows(t, ctx, db, "user_track_reactions"); got != 0 {
		t.Fatalf("reactions count after invalid reaction = %d, want 0", got)
	}

	missingTrackID := mustUUIDv7(t)
	for _, reaction := range []domain.Reaction{domain.ReactionLike, domain.ReactionNone} {
		err := db.store.SetReaction(ctx, user.ID, missingTrackID, reaction)
		if !errors.Is(err, domain.ErrTrackNotFound) {
			t.Errorf("SetReaction(missing track, %d) error = %v, want ErrTrackNotFound", reaction, err)
		}
	}

	if err := db.store.SetReaction(ctx, user.ID, trackID, domain.ReactionLike); err != nil {
		t.Fatalf("SetReaction(like) error = %v", err)
	}

	queryReaction := func() (int16, time.Time) {
		t.Helper()
		var (
			reaction  int16
			updatedAt time.Time
		)
		if err := db.pool.QueryRow(ctx, `
			SELECT reaction, updated_at
			FROM user_track_reactions
			WHERE user_id = $1 AND track_id = $2
		`, user.ID, trackID).Scan(&reaction, &updatedAt); err != nil {
			t.Fatalf("query reaction: %v", err)
		}
		return reaction, updatedAt
	}

	reaction, firstUpdatedAt := queryReaction()
	if reaction != int16(domain.ReactionLike) {
		t.Errorf("reaction after like = %d, want %d", reaction, domain.ReactionLike)
	}
	if firstUpdatedAt.IsZero() {
		t.Error("reaction updated_at is zero")
	}

	// Force an old timestamp to prove an upsert refreshes updated_at=now().
	oldTimestamp := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	if _, err := db.pool.Exec(ctx, `
		UPDATE user_track_reactions
		SET updated_at = $3
		WHERE user_id = $1 AND track_id = $2
	`, user.ID, trackID, oldTimestamp); err != nil {
		t.Fatalf("set old reaction timestamp: %v", err)
	}

	if err := db.store.SetReaction(ctx, user.ID, trackID, domain.ReactionDislike); err != nil {
		t.Fatalf("SetReaction(dislike upsert) error = %v", err)
	}
	reaction, updatedAt := queryReaction()
	if reaction != int16(domain.ReactionDislike) {
		t.Errorf("reaction after dislike = %d, want %d", reaction, domain.ReactionDislike)
	}
	if !updatedAt.After(oldTimestamp) {
		t.Errorf("reaction updated_at = %s, want after %s", updatedAt, oldTimestamp)
	}
	if got := countRows(t, ctx, db, "user_track_reactions"); got != 1 {
		t.Errorf("reactions count after upsert = %d, want 1", got)
	}

	if err := db.store.SetReaction(ctx, user.ID, trackID, domain.ReactionNone); err != nil {
		t.Fatalf("SetReaction(none) error = %v", err)
	}
	if got := countRows(t, ctx, db, "user_track_reactions"); got != 0 {
		t.Fatalf("reactions count after delete = %d, want 0", got)
	}
	// Removing an already absent reaction is an idempotent no-op.
	if err := db.store.SetReaction(ctx, user.ID, trackID, domain.ReactionNone); err != nil {
		t.Fatalf("SetReaction(none again) error = %v", err)
	}
}

func TestIntegrationIngestEvents(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)
	user := insertTestUser(t, ctx, db, "alex", domain.RoleUser)
	trackOne := insertTestTrack(t, ctx, db, "Artist One", "Track One")
	trackTwo := insertTestTrack(t, ctx, db, "Artist Two", "Track Two")

	if err := db.store.IngestEvents(ctx, uuid.Nil, nil); err != nil {
		t.Fatalf("IngestEvents(empty) error = %v, want nil no-op", err)
	}
	if err := db.store.IngestEvents(ctx, uuid.Nil, []domain.ListeningEventInput{}); err != nil {
		t.Fatalf("IngestEvents(empty slice) error = %v, want nil no-op", err)
	}

	firstTime := time.Date(2026, 12, 25, 10, 0, 0, 123456000, time.UTC)
	validEvent := domain.ListeningEventInput{
		TrackID:       trackOne,
		EventType:     domain.EventPlayComplete,
		ListenPercent: 95,
		OccurredAt:    firstTime,
	}
	invalidEvent := validEvent
	invalidEvent.EventType = domain.EventType("pause")
	err := db.store.IngestEvents(ctx, user.ID, []domain.ListeningEventInput{validEvent, invalidEvent})
	if !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("IngestEvents(invalid batch) error = %v, want ErrValidation", err)
	}
	if got := countRows(t, ctx, db, "listening_events"); got != 0 {
		t.Fatalf("events count after invalid batch = %d, want 0", got)
	}

	secondTime := time.Date(2026, 12, 25, 13, 5, 0, 0, time.FixedZone("UTC+3", 3*60*60))
	thirdTime := firstTime.Add(2 * time.Minute)
	events := []domain.ListeningEventInput{
		validEvent,
		{
			TrackID:       trackTwo,
			EventType:     domain.EventSkip,
			ListenPercent: 12,
			OccurredAt:    secondTime,
		},
		{
			TrackID:       trackOne,
			EventType:     domain.EventRepeat,
			ListenPercent: 100,
			OccurredAt:    thirdTime,
		},
	}
	if err := db.store.IngestEvents(ctx, user.ID, events); err != nil {
		t.Fatalf("IngestEvents(valid batch) error = %v", err)
	}

	rows, err := db.pool.Query(ctx, `
		SELECT user_id, track_id, event_type, listen_percent, created_at
		FROM listening_events
		ORDER BY id
	`)
	if err != nil {
		t.Fatalf("query ingested events: %v", err)
	}
	defer rows.Close()

	type storedEvent struct {
		userID        uuid.UUID
		trackID       uuid.UUID
		eventType     string
		listenPercent int16
		createdAt     time.Time
	}
	var stored []storedEvent
	for rows.Next() {
		var event storedEvent
		if err := rows.Scan(
			&event.userID,
			&event.trackID,
			&event.eventType,
			&event.listenPercent,
			&event.createdAt,
		); err != nil {
			t.Fatalf("scan ingested event: %v", err)
		}
		stored = append(stored, event)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate ingested events: %v", err)
	}
	if len(stored) != len(events) {
		t.Fatalf("stored events = %d, want %d", len(stored), len(events))
	}
	for i, want := range events {
		got := stored[i]
		if got.userID != user.ID {
			t.Errorf("event[%d].user_id = %s, want %s", i, got.userID, user.ID)
		}
		if got.trackID != want.TrackID {
			t.Errorf("event[%d].track_id = %s, want %s", i, got.trackID, want.TrackID)
		}
		if got.eventType != string(want.EventType) {
			t.Errorf("event[%d].event_type = %q, want %q", i, got.eventType, want.EventType)
		}
		if int(got.listenPercent) != want.ListenPercent {
			t.Errorf("event[%d].listen_percent = %d, want %d", i, got.listenPercent, want.ListenPercent)
		}
		if !got.createdAt.Equal(want.OccurredAt) {
			t.Errorf("event[%d].created_at = %s, want occurred_at %s", i, got.createdAt, want.OccurredAt)
		}
	}
}

func TestIntegrationIngestEventsRollsBackOnMissingTrack(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)
	user := insertTestUser(t, ctx, db, "alex", domain.RoleUser)
	trackID := insertTestTrack(t, ctx, db, "Artist", "Track")
	occurredAt := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)

	events := []domain.ListeningEventInput{
		{
			TrackID:       trackID,
			EventType:     domain.EventPlayComplete,
			ListenPercent: 100,
			OccurredAt:    occurredAt,
		},
		{
			TrackID:       mustUUIDv7(t),
			EventType:     domain.EventSkip,
			ListenPercent: 10,
			OccurredAt:    occurredAt.Add(time.Minute),
		},
	}
	err := db.store.IngestEvents(ctx, user.ID, events)
	if !errors.Is(err, domain.ErrTrackNotFound) {
		t.Fatalf("IngestEvents(missing track) error = %v, want ErrTrackNotFound", err)
	}
	if got := countRows(t, ctx, db, "listening_events"); got != 0 {
		t.Fatalf("events count after rollback = %d, want 0", got)
	}
}
