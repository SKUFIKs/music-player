package postgres

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
	"music-player-backend/internal/recommendation"
)

func TestIntegrationDislikeMetadataAndArtistBan(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)
	user := insertTestUser(t, ctx, db, "stage4-dislike-learning", domain.RoleUser)
	now := time.Now().UTC().Truncate(time.Microsecond)

	resolve := func(externalID, title string) uuid.UUID {
		t.Helper()
		trackID, _, err := db.store.ResolveTrack(ctx, domain.TrackResolveInput{
			Provider:    domain.ProviderYTMusic,
			ExternalID:  externalID,
			Artist:      "Same Artist",
			Title:       title,
			DurationSec: 180,
		})
		if err != nil {
			t.Fatalf("resolve track %q: %v", title, err)
		}
		return trackID
	}

	songTitles := map[uuid.UUID]string{}
	tracks := make([]uuid.UUID, 0, 3)
	for _, item := range []struct {
		externalID string
		title      string
	}{
		{externalID: "yt-stage4-a", title: "Song One (Official Audio)"},
		{externalID: "yt-stage4-b", title: "Song Two"},
		{externalID: "yt-stage4-c", title: "Song Three"},
	} {
		trackID := resolve(item.externalID, item.title)
		tracks = append(tracks, trackID)
		songTitles[trackID] = item.title
	}

	// Reaction=-1 and /events dislike must both use the same dislike metadata
	// pipeline and trigger the artist ban after three distinct tracks.
	if _, err := db.store.SetReactionWithRecommendation(
		ctx,
		user.ID,
		tracks[0],
		domain.ReactionDislike,
		nil,
	); err != nil {
		t.Fatalf("SetReactionWithRecommendation(dislike): %v", err)
	}
	if _, err := db.store.IngestEventsWithRecommendation(
		ctx,
		user.ID,
		[]domain.ListeningEventInput{{
			TrackID:    tracks[1],
			EventType:  domain.EventDislike,
			OccurredAt: now,
		}},
	); err != nil {
		t.Fatalf("IngestEventsWithRecommendation(dislike): %v", err)
	}
	if err := db.store.SetReaction(ctx, user.ID, tracks[2], domain.ReactionDislike); err != nil {
		t.Fatalf("SetReaction(dislike): %v", err)
	}

	rows, err := db.pool.Query(ctx, `
		SELECT track_id, COALESCE(song_key, ''), COALESCE(external_id, '')
		FROM user_dislikes
		WHERE user_id = $1 AND track_id IS NOT NULL
	`, user.ID)
	if err != nil {
		t.Fatalf("query track dislikes: %v", err)
	}
	defer rows.Close()
	seenTracks := 0
	for rows.Next() {
		var (
			trackID    uuid.UUID
			songKey    string
			externalID string
		)
		if err := rows.Scan(&trackID, &songKey, &externalID); err != nil {
			t.Fatalf("scan track dislike: %v", err)
		}
		seenTracks++
		title, ok := songTitles[trackID]
		if !ok {
			t.Fatalf("unexpected disliked track %s", trackID)
		}
		if songKey == "" || songKey != recommendation.NormalizeSongKey("Same Artist", title) {
			t.Errorf("song_key for %q = %q, want normalized key", title, songKey)
		}
		if externalID != "yt-stage4-"+string(rune('a'+trackIDIndex(tracks, trackID))) {
			t.Errorf("external_id for %q = %q", title, externalID)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate track dislikes: %v", err)
	}
	if seenTracks != 3 {
		t.Fatalf("track dislike rows = %d, want 3", seenTracks)
	}

	var artistBanCount int
	if err := db.pool.QueryRow(ctx, `
		SELECT count(*)
		FROM user_dislikes
		WHERE user_id = $1 AND artist_id = 'same artist'
	`, user.ID).Scan(&artistBanCount); err != nil {
		t.Fatalf("count automatic artist ban: %v", err)
	}
	if artistBanCount != 1 {
		t.Fatalf("automatic artist bans = %d, want 1", artistBanCount)
	}

	if err := db.store.BanArtist(ctx, user.ID, "  Explicit Artist  "); err != nil {
		t.Fatalf("BanArtist() error = %v", err)
	}
	if err := db.store.BanArtist(ctx, user.ID, "Explicit Artist"); err != nil {
		t.Fatalf("BanArtist() duplicate error = %v", err)
	}
	var explicitCount int
	if err := db.pool.QueryRow(ctx, `
		SELECT count(*)
		FROM user_dislikes
		WHERE user_id = $1 AND artist_id = 'Explicit Artist'
	`, user.ID).Scan(&explicitCount); err != nil {
		t.Fatalf("count explicit artist ban: %v", err)
	}
	if explicitCount != 1 {
		t.Fatalf("explicit artist bans = %d, want 1", explicitCount)
	}

	if err := db.store.BanArtist(ctx, user.ID, "   "); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("BanArtist(blank) error = %v, want ErrValidation", err)
	}
	if err := db.store.BanArtist(ctx, uuid.Nil, "artist"); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("BanArtist(nil user) error = %v, want ErrValidation", err)
	}
	if err := db.store.BanArtist(ctx, uuid.New(), "artist"); !errors.Is(err, domain.ErrUserNotFound) {
		t.Errorf("BanArtist(missing user) error = %v, want ErrUserNotFound", err)
	}

	dataset, err := db.store.LoadDataset(ctx, user.ID, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("LoadDataset() error = %v", err)
	}
	if len(dataset.UserDislikes) != 5 {
		t.Fatalf("dataset dislikes = %d, want 5", len(dataset.UserDislikes))
	}
	loadedTrackDislikes := 0
	foundExplicitArtist := false
	for _, dislike := range dataset.UserDislikes {
		if dislike.TrackID != nil {
			loadedTrackDislikes++
			if dislike.SongKey != recommendation.NormalizeSongKey("Same Artist", songTitles[*dislike.TrackID]) ||
				dislike.ExternalID == "" {
				t.Errorf("loaded dislike metadata = %+v", dislike)
			}
		}
		if dislike.ArtistID == "Explicit Artist" {
			foundExplicitArtist = true
		}
	}
	if loadedTrackDislikes != 3 || !foundExplicitArtist {
		t.Fatalf(
			"loaded track dislikes = %d, explicit artist = %v",
			loadedTrackDislikes,
			foundExplicitArtist,
		)
	}
}

func trackIDIndex(tracks []uuid.UUID, target uuid.UUID) int {
	for i, trackID := range tracks {
		if trackID == target {
			return i
		}
	}
	return -1
}

func TestIntegrationLoadDatasetRecentServedCooldown(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)
	user := insertTestUser(t, ctx, db, "stage4-cooldown", domain.RoleUser)
	now := time.Now().UTC().Truncate(time.Microsecond)

	for _, item := range []struct {
		title string
		shown time.Time
	}{
		{title: "Recent", shown: now.Add(-3 * time.Hour)},
		{title: "Old", shown: now.Add(-25 * time.Hour)},
	} {
		if err := db.store.SaveImpressions(ctx, []domain.RecommendationImpression{{
			ID:             mustUUIDv7(t),
			BatchID:        mustUUIDv7(t),
			UserID:         user.ID,
			Artist:         "Cooldown Artist",
			Title:          item.title,
			SourceBucket:   domain.RecoBucketFamiliar,
			GraphProvider:  domain.RecoProviderNone,
			RankPosition:   1,
			PredictedScore: 1,
			ShownAt:        item.shown,
		}}); err != nil {
			t.Fatalf("SaveImpressions(%q): %v", item.title, err)
		}
	}

	loadTitles := func() []string {
		t.Helper()
		dataset, err := db.store.LoadDataset(ctx, user.ID, now)
		if err != nil {
			t.Fatalf("LoadDataset() error = %v", err)
		}
		titles := make([]string, 0, len(dataset.RecentServed))
		for _, served := range dataset.RecentServed {
			titles = append(titles, served.Title)
		}
		return titles
	}

	if titles := loadTitles(); len(titles) != 1 || titles[0] != "Recent" {
		t.Fatalf("default cooldown titles = %v, want [Recent]", titles)
	}
	db.store.SetImpressionCooldown(2 * time.Hour)
	if titles := loadTitles(); len(titles) != 0 {
		t.Fatalf("2h cooldown titles = %v, want none", titles)
	}
	db.store.SetImpressionCooldown(48 * time.Hour)
	if titles := loadTitles(); len(titles) != 2 {
		t.Fatalf("48h cooldown titles = %v, want both impressions", titles)
	}
	db.store.SetImpressionCooldown(0)
	if titles := loadTitles(); len(titles) != 1 || titles[0] != "Recent" {
		t.Fatalf("reset cooldown titles = %v, want [Recent]", titles)
	}
}

func TestIntegrationSoftSkipEventPersists(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)
	user := insertTestUser(t, ctx, db, "stage4-soft-skip", domain.RoleUser)
	trackID, _, err := db.store.ResolveTrack(ctx, domain.TrackResolveInput{
		Provider:    domain.ProviderYTMusic,
		ExternalID:  "yt-soft-skip",
		Artist:      "Soft Artist",
		Title:       "Soft Song",
		DurationSec: 180,
	})
	if err != nil {
		t.Fatalf("ResolveTrack() error = %v", err)
	}
	_, err = db.store.IngestEventsWithRecommendation(ctx, user.ID, []domain.ListeningEventInput{{
		TrackID:       trackID,
		EventType:     domain.EventSoftSkip,
		ListenPercent: 35,
		ListenedMs:    30000,
		DurationMs:    180000,
		OccurredAt:    time.Now().UTC(),
	}})
	if err != nil {
		t.Fatalf("IngestEventsWithRecommendation(soft_skip) error = %v", err)
	}
	var storedType string
	if err := db.pool.QueryRow(ctx, `
		SELECT event_type
		FROM listening_events
		WHERE user_id = $1 AND track_id = $2
	`, user.ID, trackID).Scan(&storedType); err != nil {
		t.Fatalf("query stored soft_skip: %v", err)
	}
	if storedType != string(domain.EventSoftSkip) {
		t.Fatalf("stored event_type = %q, want soft_skip", storedType)
	}
}
