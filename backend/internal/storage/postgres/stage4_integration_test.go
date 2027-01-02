package postgres

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

func TestIntegrationStage4EventsDislikesAndProfile(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)
	user := insertTestUser(t, ctx, db, "stage4-user", domain.RoleUser)
	now := time.Now().UTC().Truncate(time.Microsecond)

	trackIDs := make([]uuid.UUID, 0, 3)
	for i := 0; i < 3; i++ {
		id, _, err := db.store.ResolveTrack(ctx, domain.TrackResolveInput{
			Provider:    domain.ProviderYTMusic,
			ExternalID:  "stage4-ext-" + string(rune('a'+i)),
			Artist:      "Same Artist",
			Title:       "Song " + string(rune('A'+i)),
			DurationSec: 180,
		})
		if err != nil {
			t.Fatalf("resolve track %d: %v", i, err)
		}
		trackIDs = append(trackIDs, id)
	}
	if _, err := db.pool.Exec(ctx, `
		UPDATE tracks SET genres = '["rock"]'::jsonb, popularity = 42
		WHERE id = ANY($1)
	`, trackIDs); err != nil {
		t.Fatalf("update stage 4 track metadata: %v", err)
	}

	sessionID := uuid.MustParse("11111111-1111-4111-8111-111111111111")
	events := []domain.ListeningEventInput{
		{TrackID: trackIDs[0], EventType: domain.EventDislike, OccurredAt: now, SessionID: &sessionID},
		{TrackID: trackIDs[1], EventType: domain.EventDislike, OccurredAt: now.Add(time.Second), SessionID: &sessionID},
		{TrackID: trackIDs[2], EventType: domain.EventDislike, OccurredAt: now.Add(2 * time.Second), SessionID: &sessionID},
		{
			TrackID:       trackIDs[0],
			EventType:     domain.EventPlayComplete,
			ListenPercent: 88,
			ListenedMs:    185000,
			DurationMs:    210000,
			OccurredAt:    now.Add(3 * time.Second),
			SessionID:     &sessionID,
		},
	}
	if _, err := db.store.IngestEventsWithRecommendation(ctx, user.ID, events); err != nil {
		t.Fatalf("IngestEventsWithRecommendation: %v", err)
	}

	var (
		listenedMs int
		durationMs int
		storedSess uuid.UUID
	)
	if err := db.pool.QueryRow(ctx, `
		SELECT listened_ms, duration_ms, session_id
		FROM listening_events
		WHERE user_id = $1 AND event_type = 'play_complete'
	`, user.ID).Scan(&listenedMs, &durationMs, &storedSess); err != nil {
		t.Fatalf("query stage 4 event: %v", err)
	}
	if listenedMs != 185000 || durationMs != 210000 || storedSess != sessionID {
		t.Fatalf("stored event = (%d, %d, %s)", listenedMs, durationMs, storedSess)
	}

	var trackDislikes, artistDislikes int
	if err := db.pool.QueryRow(ctx, `
		SELECT
			count(*) FILTER (WHERE track_id IS NOT NULL),
			count(*) FILTER (WHERE artist_id IS NOT NULL)
		FROM user_dislikes
		WHERE user_id = $1
	`, user.ID).Scan(&trackDislikes, &artistDislikes); err != nil {
		t.Fatalf("count user dislikes: %v", err)
	}
	if trackDislikes != 3 || artistDislikes != 1 {
		t.Fatalf("dislikes = track:%d artist:%d, want 3/1", trackDislikes, artistDislikes)
	}

	dataset, err := db.store.LoadDataset(ctx, user.ID, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("LoadDataset: %v", err)
	}
	if len(dataset.UserDislikes) != 4 {
		t.Fatalf("dataset dislikes = %d, want 3 tracks + 1 artist", len(dataset.UserDislikes))
	}
	for _, track := range dataset.Tracks {
		if track.ID == trackIDs[0] && (len(track.Genres) != 1 || track.Genres[0] != "rock") {
			t.Fatalf("track genres = %v, want [rock]", track.Genres)
		}
	}

	if err := db.store.SaveUserProfile(
		ctx,
		user.ID,
		map[string]float64{"rock": 4.5},
		map[string]float64{"same artist": 2.5},
		[]uuid.UUID{trackIDs[0]},
		now,
	); err != nil {
		t.Fatalf("SaveUserProfile: %v", err)
	}
	var (
		rockWeight string
		artist     string
		seed       string
	)
	if err := db.pool.QueryRow(ctx, `
		SELECT top_genres->>'rock', top_artists->>'same artist', recent_seeds->>0
		FROM user_profiles
		WHERE user_id = $1
	`, user.ID).Scan(&rockWeight, &artist, &seed); err != nil {
		t.Fatalf("query saved profile: %v", err)
	}
	if rockWeight != "4.5" || artist != "2.5" || seed != trackIDs[0].String() {
		t.Fatalf("saved profile = rock:%q artist:%q seed:%q", rockWeight, artist, seed)
	}

	if err := db.store.SaveImpressions(ctx, []domain.RecommendationImpression{{
		ID:             mustUUIDv7(t),
		BatchID:        mustUUIDv7(t),
		UserID:         user.ID,
		TrackID:        &trackIDs[0],
		Artist:         "Feder",
		Title:          "Blind (feat. Emmi) (Radio Edit)",
		SourceBucket:   domain.RecoBucketGraphDiscovery,
		GraphProvider:  domain.RecoProviderDeezer,
		RankPosition:   1,
		PredictedScore: 0.9,
		ShownAt:        now,
	}}); err != nil {
		t.Fatalf("SaveImpressions: %v", err)
	}
	reloaded, err := db.store.LoadDataset(ctx, user.ID, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("LoadDataset after impression: %v", err)
	}
	if len(reloaded.RecentServed) != 1 || reloaded.RecentServed[0].Title != "Blind (feat. Emmi) (Radio Edit)" {
		t.Fatalf("recent served = %+v, want the saved impression", reloaded.RecentServed)
	}
}
