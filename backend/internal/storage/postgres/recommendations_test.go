package postgres

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

func ptrUUID(id uuid.UUID) *uuid.UUID {
	return &id
}

func TestIntegrationSaveImpressionsAndStats(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)
	user := insertTestUser(t, ctx, db, "reco-stats-user", domain.RoleUser)
	trackID := insertTestTrack(t, ctx, db, "Stats Artist", "Stats Track")
	now := time.Now().UTC().Truncate(time.Microsecond)

	invalid := []domain.RecommendationImpression{
		{ID: uuid.Nil, BatchID: mustUUIDv7(t), UserID: user.ID, Artist: "A", Title: "T", SourceBucket: domain.RecoBucketFamiliar, GraphProvider: domain.RecoProviderNone, RankPosition: 1, ShownAt: now},
		{ID: mustUUIDv7(t), BatchID: uuid.Nil, UserID: user.ID, Artist: "A", Title: "T", SourceBucket: domain.RecoBucketFamiliar, GraphProvider: domain.RecoProviderNone, RankPosition: 1, ShownAt: now},
		{ID: mustUUIDv7(t), BatchID: mustUUIDv7(t), UserID: uuid.Nil, Artist: "A", Title: "T", SourceBucket: domain.RecoBucketFamiliar, GraphProvider: domain.RecoProviderNone, RankPosition: 1, ShownAt: now},
		{ID: mustUUIDv7(t), BatchID: mustUUIDv7(t), UserID: user.ID, Artist: "A", Title: "T", SourceBucket: domain.RecoBucket("invalid"), GraphProvider: domain.RecoProviderNone, RankPosition: 1, ShownAt: now},
		{ID: mustUUIDv7(t), BatchID: mustUUIDv7(t), UserID: user.ID, Artist: "A", Title: "T", SourceBucket: domain.RecoBucketFamiliar, GraphProvider: domain.RecoProvider("invalid"), RankPosition: 1, ShownAt: now},
		{ID: mustUUIDv7(t), BatchID: mustUUIDv7(t), UserID: user.ID, Artist: "A", Title: "T", SourceBucket: domain.RecoBucketFamiliar, GraphProvider: domain.RecoProviderNone, RankPosition: 0, ShownAt: now},
		{ID: mustUUIDv7(t), BatchID: mustUUIDv7(t), UserID: user.ID, Artist: "A", Title: "T", SourceBucket: domain.RecoBucketFamiliar, GraphProvider: domain.RecoProviderNone, RankPosition: 1, ShownAt: time.Time{}},
		{ID: mustUUIDv7(t), BatchID: mustUUIDv7(t), UserID: user.ID, Artist: " ", Title: "T", SourceBucket: domain.RecoBucketFamiliar, GraphProvider: domain.RecoProviderNone, RankPosition: 1, ShownAt: now},
		{ID: mustUUIDv7(t), BatchID: mustUUIDv7(t), UserID: user.ID, Artist: "A", Title: " ", SourceBucket: domain.RecoBucketFamiliar, GraphProvider: domain.RecoProviderNone, RankPosition: 1, ShownAt: now},
		{ID: mustUUIDv7(t), BatchID: mustUUIDv7(t), UserID: user.ID, Artist: "A", Title: "T", SourceBucket: domain.RecoBucketFamiliar, GraphProvider: domain.RecoProviderNone, RankPosition: 1, PredictedScore: math.NaN(), ShownAt: now},
	}
	for i, impression := range invalid {
		if err := db.store.SaveImpressions(ctx, []domain.RecommendationImpression{impression}); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("SaveImpressions(invalid[%d]) error = %v, want ErrValidation", i, err)
		}
	}
	if got := countRows(t, ctx, db, "recommendation_impressions"); got != 0 {
		t.Fatalf("impression count after invalid saves = %d, want 0", got)
	}
	if err := db.store.SaveImpressions(ctx, nil); err != nil {
		t.Fatalf("SaveImpressions(nil) error = %v", err)
	}

	batchID := mustUUIDv7(t)
	makeImp := func(bucket domain.RecoBucket, provider domain.RecoProvider, track *uuid.UUID, shownAt time.Time) domain.RecommendationImpression {
		id := mustUUIDv7(t)
		return domain.RecommendationImpression{
			ID:             id,
			BatchID:        batchID,
			UserID:         user.ID,
			TrackID:        track,
			Artist:         "Artist " + string(bucket),
			Title:          "Title " + string(provider),
			SourceBucket:   bucket,
			GraphProvider:  provider,
			RankPosition:   1,
			PredictedScore: 1.5,
			ShownAt:        shownAt,
		}
	}
	graph0 := makeImp(domain.RecoBucketGraphDiscovery, domain.RecoProviderYTRelated, ptrUUID(trackID), now.Add(-time.Hour))
	graph1 := makeImp(domain.RecoBucketGraphDiscovery, domain.RecoProviderYTRelated, ptrUUID(trackID), now.Add(-2*time.Hour))
	graph2 := makeImp(domain.RecoBucketGraphDiscovery, domain.RecoProviderYTRelated, nil, now.Add(-3*time.Hour))
	graph3 := makeImp(domain.RecoBucketGraphDiscovery, domain.RecoProviderYTRelated, ptrUUID(trackID), now.Add(-4*time.Hour))
	familiar0 := makeImp(domain.RecoBucketFamiliar, domain.RecoProviderNone, ptrUUID(trackID), now.Add(-time.Hour))
	cold0 := makeImp(domain.RecoBucketColdStart, domain.RecoProviderChart, nil, now.Add(-time.Hour))
	old0 := makeImp(domain.RecoBucketGraphDiscovery, domain.RecoProviderYTRelated, ptrUUID(trackID), now.Add(-10*24*time.Hour))
	for i, impression := range []domain.RecommendationImpression{graph0, graph1, graph2, graph3, familiar0, cold0, old0} {
		impression.RankPosition = i + 1
		if err := db.store.SaveImpressions(ctx, []domain.RecommendationImpression{impression}); err != nil {
			t.Fatalf("SaveImpressions(valid[%d]) error = %v", i, err)
		}
	}
	if got := countRows(t, ctx, db, "recommendation_impressions"); got != 7 {
		t.Fatalf("impression count = %d, want 7", got)
	}

	var (
		scannedTrack    *uuid.UUID
		scannedBucket   string
		scannedProvider string
		scannedShown    time.Time
	)
	if err := db.pool.QueryRow(ctx, `
		SELECT track_id, source_bucket, graph_provider, shown_at
		FROM recommendation_impressions WHERE id = $1
	`, familiar0.ID).Scan(&scannedTrack, &scannedBucket, &scannedProvider, &scannedShown); err != nil {
		t.Fatalf("query saved impression: %v", err)
	}
	if scannedTrack == nil || *scannedTrack != trackID ||
		scannedBucket != "familiar" || scannedProvider != "none" ||
		!scannedShown.Equal(familiar0.ShownAt) {
		t.Errorf("saved impression = track:%v bucket:%q provider:%q shown:%s",
			scannedTrack, scannedBucket, scannedProvider, scannedShown)
	}
	if familiar0.ID.Version() != uuid.Version(7) || familiar0.BatchID.Version() != uuid.Version(7) {
		t.Error("impression/batch ids are not UUIDv7")
	}

	insertEvent := func(track uuid.UUID, eventType string, percent int, createdAt time.Time, recID *uuid.UUID) {
		t.Helper()
		_, err := db.pool.Exec(ctx, `
			INSERT INTO listening_events (user_id, track_id, event_type, listen_percent, created_at, recommendation_id)
			VALUES ($1, $2, $3, $4, $5, $6)
		`, user.ID, track, eventType, percent, createdAt, uuidPtrArg(recID))
		if err != nil {
			t.Fatalf("insert listening event %s: %v", eventType, err)
		}
	}
	eventTime := now.Add(-30 * time.Minute)
	insertEvent(trackID, "play_complete", 100, eventTime, &graph0.ID)
	insertEvent(trackID, "repeat", 100, eventTime, &graph0.ID) // ignored outcome type
	insertEvent(trackID, "skip", 10, eventTime, &graph1.ID)
	insertEvent(trackID, "like", 100, eventTime, &graph2.ID)
	insertEvent(trackID, "dislike", 0, eventTime, &graph3.ID)
	insertEvent(trackID, "play_complete", 100, eventTime, &familiar0.ID)
	insertEvent(trackID, "like", 100, eventTime, &familiar0.ID)
	insertEvent(trackID, "play_complete", 100, eventTime, nil)
	insertEvent(trackID, "play_complete", 100, now.Add(-9*24*time.Hour), &old0.ID)

	stats7, err := db.store.RecommendationStats(ctx, 7, now)
	if err != nil {
		t.Fatalf("RecommendationStats(7) error = %v", err)
	}
	if stats7.Days != 7 || len(stats7.Groups) != 3 {
		t.Fatalf("stats7 = %+v, want 3 groups", stats7)
	}
	wantOrder := []string{"cold_start", "familiar", "graph_discovery"}
	for i, want := range wantOrder {
		if string(stats7.Groups[i].SourceBucket) != want {
			t.Errorf("stats7.Groups[%d].SourceBucket = %q, want %q", i, stats7.Groups[i].SourceBucket, want)
		}
	}
	coldGroup := stats7.Groups[0]
	if coldGroup.GraphProvider != domain.RecoProviderChart ||
		coldGroup.Impressions != 1 ||
		coldGroup.PlayComplete != 0 ||
		coldGroup.CompletionRate != 0 ||
		coldGroup.SkipRate != 0 ||
		coldGroup.LikeRate != 0 {
		t.Errorf("cold group = %+v", coldGroup)
	}
	familiarGroup := stats7.Groups[1]
	if familiarGroup.GraphProvider != domain.RecoProviderNone ||
		familiarGroup.Impressions != 1 ||
		familiarGroup.PlayComplete != 1 ||
		familiarGroup.Likes != 1 ||
		familiarGroup.Skips != 0 ||
		familiarGroup.Dislikes != 0 ||
		familiarGroup.CompletionRate != 1 ||
		familiarGroup.LikeRate != 1 ||
		familiarGroup.SkipRate != 0 {
		t.Errorf("familiar group = %+v", familiarGroup)
	}
	graphGroup := stats7.Groups[2]
	if graphGroup.GraphProvider != domain.RecoProviderYTRelated ||
		graphGroup.Impressions != 4 ||
		graphGroup.PlayComplete != 1 ||
		graphGroup.Skips != 1 ||
		graphGroup.Likes != 1 ||
		graphGroup.Dislikes != 1 ||
		math.Abs(graphGroup.CompletionRate-0.25) > 1e-12 ||
		math.Abs(graphGroup.SkipRate-0.25) > 1e-12 ||
		math.Abs(graphGroup.LikeRate-0.25) > 1e-12 {
		t.Errorf("graph group = %+v", graphGroup)
	}

	stats30, err := db.store.RecommendationStats(ctx, 30, now)
	if err != nil {
		t.Fatalf("RecommendationStats(30) error = %v", err)
	}
	if len(stats30.Groups) != 3 {
		t.Fatalf("stats30 groups = %d, want 3", len(stats30.Groups))
	}
	graph30 := stats30.Groups[2]
	if graph30.Impressions != 5 || graph30.PlayComplete != 2 ||
		math.Abs(graph30.CompletionRate-0.4) > 1e-12 ||
		math.Abs(graph30.SkipRate-0.2) > 1e-12 ||
		math.Abs(graph30.LikeRate-0.2) > 1e-12 {
		t.Errorf("graph30 group = %+v", graph30)
	}

	for _, days := range []int{0, -1, domain.MaxRecoStatsDays + 1} {
		if _, err := db.store.RecommendationStats(ctx, days, now); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("RecommendationStats(%d) error = %v, want ErrValidation", days, err)
		}
	}
}

func TestIntegrationLoadDataset(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)
	alice := insertTestUser(t, ctx, db, "dataset-alice", domain.RoleUser)
	bob := insertTestUser(t, ctx, db, "dataset-bob", domain.RoleUser)
	track1 := insertTestTrack(t, ctx, db, "Artist 1", "Track 1")
	track2 := insertTestTrack(t, ctx, db, "Artist 2", "Track 2")
	track3 := insertTestTrack(t, ctx, db, "Artist 3", "Track 3")
	now := time.Now().UTC().Truncate(time.Microsecond)

	sources := []struct {
		trackID    uuid.UUID
		provider   string
		externalID string
	}{
		{track1, "yt_music", "yt-1"},
		{track1, "soundcloud", "sc-1"},
		{track3, "yt_music", "yt-3"},
	}
	for _, source := range sources {
		if _, err := db.pool.Exec(ctx, `
			INSERT INTO track_sources (id, track_id, provider, external_id)
			VALUES ($1, $2, $3, $4)
		`, mustUUIDv7(t), source.trackID, source.provider, source.externalID); err != nil {
			t.Fatalf("insert source %s/%s: %v", source.provider, source.externalID, err)
		}
	}

	reactions := []struct {
		userID   uuid.UUID
		trackID  uuid.UUID
		reaction int
		at       time.Time
	}{
		{alice.ID, track2, -1, now.Add(-2 * time.Hour)},
		{alice.ID, track1, 1, now.Add(-time.Hour)},
		{bob.ID, track3, 1, now.Add(-30 * time.Minute)},
	}
	for _, reaction := range reactions {
		if _, err := db.pool.Exec(ctx, `
			INSERT INTO user_track_reactions (user_id, track_id, reaction, updated_at)
			VALUES ($1, $2, $3, $4)
		`, reaction.userID, reaction.trackID, reaction.reaction, reaction.at); err != nil {
			t.Fatalf("insert reaction: %v", err)
		}
	}

	events := []struct {
		userID  uuid.UUID
		trackID uuid.UUID
		event   string
		at      time.Time
	}{
		{alice.ID, track2, "skip", now.Add(-100 * 24 * time.Hour)},
		{bob.ID, track3, "repeat", now.Add(-2 * 24 * time.Hour)},
		{alice.ID, track1, "play_complete", now.Add(-time.Hour)},
	}
	for _, event := range events {
		if _, err := db.pool.Exec(ctx, `
			INSERT INTO listening_events (user_id, track_id, event_type, listen_percent, created_at)
			VALUES ($1, $2, $3, 50, $4)
		`, event.userID, event.trackID, event.event, event.at); err != nil {
			t.Fatalf("insert event: %v", err)
		}
	}

	playlist1 := mustUUIDv7(t)
	playlist2 := mustUUIDv7(t)
	if _, err := db.pool.Exec(ctx, `
		INSERT INTO playlists (id, owner_id, title)
		VALUES ($1, $2, 'P1'), ($3, $4, 'P2')
	`, playlist1, alice.ID, playlist2, bob.ID); err != nil {
		t.Fatalf("insert playlists: %v", err)
	}
	for _, pt := range []struct {
		playlist uuid.UUID
		track    uuid.UUID
		position int
	}{
		{playlist1, track1, 1},
		{playlist1, track3, 2},
		{playlist2, track2, 1},
	} {
		if _, err := db.pool.Exec(ctx, `
			INSERT INTO playlist_tracks (playlist_id, track_id, added_by, position)
			VALUES ($1, $2, $3, $4)
		`, pt.playlist, pt.track, alice.ID, pt.position); err != nil {
			t.Fatalf("insert playlist track: %v", err)
		}
	}

	if _, err := db.pool.Exec(ctx, `
		INSERT INTO similar_tracks_cache (
			source_track_id, target_artist, target_title, match_score, provider, fetched_at,
			target_external_id, target_duration_sec, target_cover_url
		)
		VALUES
			($1, 'Target A', 'Target Title A', 0.8, 'yt_related', $3, 'ext-a', 200, 'https://img.test/a.jpg'),
			($2, 'Target B', 'Target Title B', 0.5, 'deezer', $4, 'dz-b', 150, '')
	`, track1, track2, now.Add(-time.Hour), now.Add(-2*time.Hour)); err != nil {
		t.Fatalf("insert similar edges: %v", err)
	}

	dataset, err := db.store.LoadDataset(ctx, alice.ID, now)
	if err != nil {
		t.Fatalf("LoadDataset() error = %v", err)
	}
	if dataset.UserID != alice.ID || !dataset.Now.Equal(now) {
		t.Errorf("dataset header user/now = %s/%s", dataset.UserID, dataset.Now)
	}
	if len(dataset.Reactions) != 3 {
		t.Fatalf("dataset reactions = %d, want 3", len(dataset.Reactions))
	}
	if dataset.Reactions[0].TrackID != track2 || dataset.Reactions[0].Reaction != domain.ReactionDislike ||
		dataset.Reactions[2].UserID != bob.ID || dataset.Reactions[2].Reaction != domain.ReactionLike {
		t.Errorf("dataset reactions = %+v", dataset.Reactions)
	}
	if len(dataset.Events) != 2 {
		t.Fatalf("dataset events = %d, want 2 within 90d: %+v", len(dataset.Events), dataset.Events)
	}
	if dataset.Events[0].TrackID != track3 || dataset.Events[0].UserID != bob.ID ||
		dataset.Events[0].EventType != domain.EventRepeat ||
		dataset.Events[1].TrackID != track1 || dataset.Events[1].UserID != alice.ID ||
		dataset.Events[1].EventType != domain.EventPlayComplete {
		t.Errorf("dataset events = %+v", dataset.Events)
	}
	if _, ok := dataset.ListenedTrackIDs[track1]; !ok {
		t.Error("ListenedTrackIDs missing recent track1")
	}
	if _, ok := dataset.ListenedTrackIDs[track2]; !ok {
		t.Error("ListenedTrackIDs missing all-time old track2")
	}
	if _, ok := dataset.ListenedTrackIDs[track3]; ok {
		t.Error("ListenedTrackIDs includes another user's track3")
	}
	if len(dataset.Tracks) != 3 {
		t.Fatalf("dataset tracks = %d, want 3", len(dataset.Tracks))
	}
	tracksByID := make(map[uuid.UUID]int)
	for i, track := range dataset.Tracks {
		tracksByID[track.ID] = i
	}
	t1 := dataset.Tracks[tracksByID[track1]]
	if len(t1.Sources) != 2 ||
		t1.Sources[0] != (domain.TrackSource{Provider: domain.ProviderSoundCloud, ExternalID: "sc-1"}) ||
		t1.Sources[1] != (domain.TrackSource{Provider: domain.ProviderYTMusic, ExternalID: "yt-1"}) {
		t.Errorf("track1 sources = %+v", t1.Sources)
	}
	t2 := dataset.Tracks[tracksByID[track2]]
	if t2.Sources == nil || len(t2.Sources) != 0 {
		t.Errorf("track2 sources = %#v, want non-nil empty", t2.Sources)
	}
	if len(dataset.SimilarEdges) != 2 {
		t.Fatalf("dataset similar edges = %d, want 2", len(dataset.SimilarEdges))
	}
	edgesBySource := make(map[uuid.UUID]domain.SimilarTrackEdge)
	for _, edge := range dataset.SimilarEdges {
		edgesBySource[edge.SourceTrackID] = edge
	}
	edge1 := edgesBySource[track1]
	if edge1.Provider != domain.RecoProviderYTRelated ||
		edge1.TargetArtist != "Target A" || edge1.TargetTitle != "Target Title A" ||
		edge1.TargetExternalID != "ext-a" || edge1.TargetDurationSec != 200 ||
		edge1.TargetCoverURL != "https://img.test/a.jpg" || math.Abs(edge1.MatchScore-0.8) > 1e-6 ||
		!edge1.FetchedAt.Equal(now.Add(-time.Hour)) {
		t.Errorf("edge1 = %+v", edge1)
	}
	edge2 := edgesBySource[track2]
	if edge2.Provider != domain.RecoProviderDeezer || edge2.TargetExternalID != "dz-b" ||
		edge2.TargetDurationSec != 150 || edge2.TargetCoverURL != "" {
		t.Errorf("edge2 = %+v", edge2)
	}
	if len(dataset.Playlists) != 1 {
		t.Fatalf("dataset playlists = %d, want 1 (only Alice's private playlist)", len(dataset.Playlists))
	}
	playlistsByID := make(map[uuid.UUID][]uuid.UUID)
	for _, playlist := range dataset.Playlists {
		playlistsByID[playlist.ID] = playlist.TrackIDs
	}
	if ids := playlistsByID[playlist1]; len(ids) != 2 || ids[0] != track1 || ids[1] != track3 {
		t.Errorf("playlist1 tracks = %v, want [%s %s]", ids, track1, track3)
	}
	if _, leaked := playlistsByID[playlist2]; leaked {
		t.Errorf("another user's private playlist %s leaked into dataset", playlist2)
	}
}

func TestIntegrationRelatedAndArtistCaches(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)
	sourceTrack := insertTestTrack(t, ctx, db, "Source Artist", "Source Track")
	now := time.Now().UTC().Truncate(time.Microsecond)

	exists, err := db.store.TrackExists(ctx, sourceTrack)
	if err != nil || !exists {
		t.Fatalf("TrackExists(source) = (%v,%v), want (true,nil)", exists, err)
	}
	if _, err := db.store.TrackExists(ctx, uuid.Nil); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("TrackExists(nil) error = %v, want ErrValidation", err)
	}
	if exists, err := db.store.TrackExists(ctx, mustUUIDv7(t)); err != nil || exists {
		t.Errorf("TrackExists(missing) = (%v,%v), want (false,nil)", exists, err)
	}

	validItems := []domain.RelatedTrackInput{
		{ExternalID: " ext-1 ", Artist: " Artist One ", Title: " Title One ", DurationSec: 120, CoverURL: " https://img.test/1.jpg "},
		{ExternalID: "ext-2", Artist: "Artist Two", Title: "Title Two", DurationSec: 600},
	}
	invalidRelated := []struct {
		name     string
		sourceID uuid.UUID
		provider domain.RecoProvider
		items    []domain.RelatedTrackInput
	}{
		{name: "nil source", sourceID: uuid.Nil, provider: domain.RecoProviderYTRelated, items: validItems},
		{name: "wrong provider", sourceID: sourceTrack, provider: domain.RecoProviderDeezer, items: validItems},
		{name: "empty items", sourceID: sourceTrack, provider: domain.RecoProviderYTRelated},
		{name: "bad duration", sourceID: sourceTrack, provider: domain.RecoProviderYTRelated, items: []domain.RelatedTrackInput{
			{ExternalID: "e", Artist: "a", Title: "t", DurationSec: 59},
		}},
	}
	for _, tc := range invalidRelated {
		if _, err := db.store.UpsertRelatedTracks(ctx, tc.sourceID, tc.provider, tc.items, now); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("UpsertRelatedTracks(%s) error = %v, want ErrValidation", tc.name, err)
		}
	}
	if _, err := db.store.UpsertRelatedTracks(ctx, mustUUIDv7(t), domain.RecoProviderYTRelated, validItems, now); !errors.Is(err, domain.ErrTrackNotFound) {
		t.Errorf("UpsertRelatedTracks(missing source) error = %v, want ErrTrackNotFound", err)
	}
	if got := countRows(t, ctx, db, "similar_tracks_cache"); got != 0 {
		t.Fatalf("similar cache rows after invalid operations = %d, want 0", got)
	}

	count, err := db.store.UpsertRelatedTracks(ctx, sourceTrack, domain.RecoProviderYTRelated, validItems, now)
	if err != nil || count != 2 {
		t.Fatalf("UpsertRelatedTracks(valid) = (%d,%v), want (2,nil)", count, err)
	}
	if got := countRows(t, ctx, db, "similar_tracks_cache"); got != 2 {
		t.Fatalf("similar cache rows = %d, want 2", got)
	}
	var (
		targetArtist, targetTitle, provider, externalID, coverURL string
		storedMatch                                               float64
		duration                                                  int
		fetchedAt                                                 time.Time
	)
	if err := db.pool.QueryRow(ctx, `
		SELECT target_artist, target_title, match_score, provider, fetched_at,
		       target_external_id, target_duration_sec, target_cover_url
		FROM similar_tracks_cache
		WHERE source_track_id = $1 AND target_title = 'Title One'
	`, sourceTrack).Scan(&targetArtist, &targetTitle, &storedMatch, &provider, &fetchedAt, &externalID, &duration, &coverURL); err != nil {
		t.Fatalf("query related edge: %v", err)
	}
	if targetArtist != "Artist One" || targetTitle != "Title One" || storedMatch != 1 ||
		provider != "yt_related" || !fetchedAt.Equal(now) || externalID != "ext-1" ||
		duration != 120 || coverURL != "https://img.test/1.jpg" {
		t.Errorf("stored related edge = (%q,%q,%v,%q,%s,%q,%d,%q)",
			targetArtist, targetTitle, storedMatch, provider, fetchedAt, externalID, duration, coverURL)
	}

	updatedItems := []domain.RelatedTrackInput{
		{ExternalID: "ext-1-new", Artist: "Artist One", Title: "Title One", DurationSec: 181, CoverURL: "https://img.test/new.jpg"},
	}
	updatedAt := now.Add(time.Hour)
	if count, err := db.store.UpsertRelatedTracks(ctx, sourceTrack, domain.RecoProviderYTRelated, updatedItems, updatedAt); err != nil || count != 1 {
		t.Fatalf("UpsertRelatedTracks(update) = (%d,%v), want (1,nil)", count, err)
	}
	if got := countRows(t, ctx, db, "similar_tracks_cache"); got != 2 {
		t.Fatalf("similar cache rows after upsert = %d, want 2 (no duplicate)", got)
	}
	if err := db.pool.QueryRow(ctx, `
		SELECT match_score, fetched_at, target_external_id, target_duration_sec, target_cover_url
		FROM similar_tracks_cache
		WHERE source_track_id = $1 AND target_title = 'Title One'
	`, sourceTrack).Scan(&storedMatch, &fetchedAt, &externalID, &duration, &coverURL); err != nil {
		t.Fatalf("query updated related edge: %v", err)
	}
	if storedMatch != 1 || !fetchedAt.Equal(updatedAt) || externalID != "ext-1-new" ||
		duration != 181 || coverURL != "https://img.test/new.jpg" {
		t.Errorf("updated edge = (%v,%s,%q,%d,%q)", storedMatch, fetchedAt, externalID, duration, coverURL)
	}

	if count, err := db.store.UpsertSimilarEdges(ctx, nil); err != nil || count != 0 {
		t.Errorf("UpsertSimilarEdges(nil) = (%d,%v), want (0,nil)", count, err)
	}
	invalidEdges := [][]domain.SimilarTrackEdge{
		{{SourceTrackID: uuid.Nil, TargetArtist: "a", TargetTitle: "t", Provider: domain.RecoProviderDeezer}},
		{{SourceTrackID: sourceTrack, TargetArtist: "a", TargetTitle: "t", Provider: domain.RecoProvider("bad")}},
		{{SourceTrackID: sourceTrack, TargetArtist: " ", TargetTitle: "t", Provider: domain.RecoProviderDeezer}},
		{{SourceTrackID: sourceTrack, TargetArtist: "a", TargetTitle: "t", Provider: domain.RecoProviderDeezer, MatchScore: math.NaN()}},
	}
	for i, edges := range invalidEdges {
		if _, err := db.store.UpsertSimilarEdges(ctx, edges); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("UpsertSimilarEdges(invalid[%d]) error = %v, want ErrValidation", i, err)
		}
	}
	if _, err := db.store.UpsertSimilarEdges(ctx, []domain.SimilarTrackEdge{{
		SourceTrackID: mustUUIDv7(t), TargetArtist: "a", TargetTitle: "t",
		Provider: domain.RecoProviderDeezer, MatchScore: 0.5, FetchedAt: now,
	}}); !errors.Is(err, domain.ErrTrackNotFound) {
		t.Errorf("UpsertSimilarEdges(missing source) error = %v, want ErrTrackNotFound", err)
	}
	deezerEdges := []domain.SimilarTrackEdge{
		{
			SourceTrackID: sourceTrack, TargetArtist: "Deezer Artist", TargetTitle: "Deezer Song",
			MatchScore: 0.75, Provider: domain.RecoProviderDeezer, FetchedAt: now,
			TargetExternalID: "dz-1", TargetDurationSec: 222, TargetCoverURL: "https://img.test/dz.jpg",
		},
	}
	if count, err := db.store.UpsertSimilarEdges(ctx, deezerEdges); err != nil || count != 1 {
		t.Fatalf("UpsertSimilarEdges(valid) = (%d,%v), want (1,nil)", count, err)
	}
	if got := countRows(t, ctx, db, "similar_tracks_cache"); got != 3 {
		t.Fatalf("similar cache rows after deezer edge = %d, want 3", got)
	}
	var storedScore float64
	if err := db.pool.QueryRow(ctx, `
		SELECT match_score FROM similar_tracks_cache
		WHERE source_track_id = $1 AND provider = 'deezer' AND target_external_id = 'dz-1'
	`, sourceTrack).Scan(&storedScore); err != nil {
		t.Fatalf("query deezer edge: %v", err)
	}
	if storedScore != 0.75 {
		t.Errorf("deezer edge match_score = %v, want 0.75", storedScore)
	}

	rows, hit, err := db.store.ListArtistRelations(ctx, " Artist  X ", now.Add(-14*24*time.Hour))
	if err != nil || hit || rows == nil || len(rows) != 0 {
		t.Fatalf("ListArtistRelations(empty) = (%v,%v,%v), want non-nil empty/false/nil", rows, hit, err)
	}
	if err := db.store.SaveArtistRelations(ctx, nil); err != nil {
		t.Fatalf("SaveArtistRelations(nil) error = %v", err)
	}
	invalidRelations := [][]domain.ArtistRelation{
		{{SourceArtistNorm: "", TargetArtist: "A", TargetArtistNorm: "a"}},
		{{SourceArtistNorm: "a", TargetArtist: " ", TargetArtistNorm: "a"}},
		{{SourceArtistNorm: "a", TargetArtist: "A", TargetArtistNorm: "", DeezerArtistID: 1, MatchScore: math.NaN()}},
	}
	for i, relations := range invalidRelations {
		if err := db.store.SaveArtistRelations(ctx, relations); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("SaveArtistRelations(invalid[%d]) error = %v, want ErrValidation", i, err)
		}
	}
	artistRelations := []domain.ArtistRelation{
		{SourceArtistNorm: "Artist X", TargetArtist: "Artist X", TargetArtistNorm: "", DeezerArtistID: 101, MatchScore: 1, FetchedAt: now},
		{SourceArtistNorm: "Artist X", TargetArtist: "Related One", TargetArtistNorm: "RELATED  ONE", DeezerArtistID: 201, MatchScore: 0.9, FetchedAt: now},
		{SourceArtistNorm: "Artist X", TargetArtist: "Related Two", TargetArtistNorm: "related two", DeezerArtistID: 202, MatchScore: 0.5, FetchedAt: now},
	}
	if err := db.store.SaveArtistRelations(ctx, artistRelations); err != nil {
		t.Fatalf("SaveArtistRelations(valid) error = %v", err)
	}
	if got := countRows(t, ctx, db, "artist_relations_cache"); got != 3 {
		t.Fatalf("artist relations rows = %d, want 3", got)
	}
	rows, hit, err = db.store.ListArtistRelations(ctx, " Artist  X ", now.Add(-time.Hour))
	if err != nil || !hit || len(rows) != 3 {
		t.Fatalf("ListArtistRelations(fresh) = (%d,%v,%v), want 3/true/nil", len(rows), hit, err)
	}
	if rows[0].TargetArtistNorm != "artist x" || rows[0].DeezerArtistID != 101 ||
		rows[1].TargetArtistNorm != "related one" ||
		rows[2].TargetArtistNorm != "related two" {
		t.Errorf("ListArtistRelations order/rows = %+v", rows)
	}
	rows, hit, err = db.store.ListArtistRelations(ctx, "artist x", now.Add(time.Minute))
	if err != nil || hit || len(rows) != 0 {
		t.Errorf("ListArtistRelations(expired) = (%d,%v,%v), want 0/false/nil", len(rows), hit, err)
	}
	if err := db.store.SaveArtistRelations(ctx, []domain.ArtistRelation{
		{SourceArtistNorm: "artist x", TargetArtist: "Related One Updated", TargetArtistNorm: "related one", DeezerArtistID: 211, MatchScore: 0.8, FetchedAt: updatedAt},
	}); err != nil {
		t.Fatalf("SaveArtistRelations(update) error = %v", err)
	}
	if got := countRows(t, ctx, db, "artist_relations_cache"); got != 3 {
		t.Fatalf("artist relations rows after upsert = %d, want 3", got)
	}
}
