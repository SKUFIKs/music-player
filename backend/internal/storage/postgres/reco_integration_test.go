package postgres

import (
	"math"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
	"music-player-backend/internal/recommendation"
	"music-player-backend/internal/telemetry"
)

func TestIntegrationStage3WaveAttributionAndStats(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)
	current := insertTestUser(t, ctx, db, "reco-e2e-current", domain.RoleUser)
	friend := insertTestUser(t, ctx, db, "reco-e2e-friend", domain.RoleUser)

	rootTrack := insertTestTrack(t, ctx, db, "Root Artist", "Root Song")
	famBTrack := insertTestTrack(t, ctx, db, "Fam B", "Fam B Song")
	famCTrack := insertTestTrack(t, ctx, db, "Fam C", "Fam C Song")
	extraTrack := insertTestTrack(t, ctx, db, "Extra Artist", "Extra Song")

	fixtureNow := time.Now().UTC()
	for _, trackID := range []uuid.UUID{rootTrack, famBTrack, famCTrack} {
		if _, err := db.pool.Exec(ctx, `
			INSERT INTO user_track_reactions (user_id, track_id, reaction, updated_at)
			VALUES ($1, $2, 1, $3)
		`, current.ID, trackID, fixtureNow); err != nil {
			t.Fatalf("insert fixture like: %v", err)
		}
	}

	metrics := telemetry.New(nil)
	service, err := recommendation.NewService(db.store, recommendation.ServiceConfig{
		Metrics:       metrics,
		Now:           func() time.Time { return time.Now().UTC() },
		DeezerEnabled: false,
	})
	if err != nil {
		t.Fatalf("recommendation.NewService() error = %v", err)
	}

	wave, err := service.GenerateWave(ctx, current.ID, 20)
	if err != nil {
		t.Fatalf("GenerateWave() error = %v", err)
	}
	if wave.ColdStart {
		t.Fatal("wave.ColdStart = true, want false")
	}
	if len(wave.Items) != 3 {
		t.Fatalf("wave items = %d, want 3 (%+v)", len(wave.Items), wave.Items)
	}
	if wave.BatchID.Version() != uuid.Version(7) {
		t.Errorf("batch id version = %d, want 7 (%s)", wave.BatchID.Version(), wave.BatchID)
	}
	for i, item := range wave.Items {
		if item.RecommendationID.Version() != uuid.Version(7) {
			t.Errorf("items[%d] recommendation id version = %d, want 7", i, item.RecommendationID.Version())
		}
		if item.TrackID == nil {
			t.Errorf("items[%d].TrackID is nil, want canonical familiar track", i)
		}
		if item.SourceBucket != domain.RecoBucketFamiliar || item.GraphProvider != domain.RecoProviderNone {
			t.Errorf("items[%d] bucket/provider = (%q,%q), want familiar/none", i, item.SourceBucket, item.GraphProvider)
		}
		if item.Sources == nil {
			t.Errorf("items[%d].Sources is nil", i)
		}
	}

	// Every served item must already have its persisted impression.
	if got := countRows(t, ctx, db, "recommendation_impressions"); got != 3 {
		t.Fatalf("recommendation_impressions rows = %d, want 3", got)
	}
	impressionByRec := make(map[uuid.UUID]domain.RecommendationImpression)
	rows, err := db.pool.Query(ctx, `
		SELECT id, batch_id, user_id, track_id, artist, title,
		       source_bucket, graph_provider, rank_position, predicted_score, shown_at
		FROM recommendation_impressions
		ORDER BY rank_position ASC
	`)
	if err != nil {
		t.Fatalf("query impressions: %v", err)
	}
	for rows.Next() {
		var (
			impression domain.RecommendationImpression
			bucket     string
			provider   string
		)
		if err := rows.Scan(
			&impression.ID,
			&impression.BatchID,
			&impression.UserID,
			&impression.TrackID,
			&impression.Artist,
			&impression.Title,
			&bucket,
			&provider,
			&impression.RankPosition,
			&impression.PredictedScore,
			&impression.ShownAt,
		); err != nil {
			rows.Close()
			t.Fatalf("scan impression: %v", err)
		}
		impression.SourceBucket = domain.RecoBucket(bucket)
		impression.GraphProvider = domain.RecoProvider(provider)
		if impression.BatchID != wave.BatchID || impression.UserID != current.ID {
			t.Errorf("impression batch/user = %s/%s, want %s/%s", impression.BatchID, impression.UserID, wave.BatchID, current.ID)
		}
		if impression.RankPosition < 1 || impression.RankPosition > len(wave.Items) {
			t.Errorf("impression rank = %d", impression.RankPosition)
		}
		if impression.ID.Version() != uuid.Version(7) {
			t.Errorf("impression id version = %d, want 7", impression.ID.Version())
		}
		impressionByRec[impression.ID] = impression
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		t.Fatalf("iterate impressions: %v", err)
	}
	rows.Close()
	for i, item := range wave.Items {
		impression, exists := impressionByRec[item.RecommendationID]
		if !exists {
			t.Fatalf("impression for item %d missing", i)
		}
		if impression.RankPosition != i+1 ||
			impression.TrackID == nil || item.TrackID == nil || *impression.TrackID != *item.TrackID ||
			impression.SourceBucket != item.SourceBucket ||
			impression.GraphProvider != item.GraphProvider ||
			math.Abs(impression.PredictedScore-item.PredictedScore) > 1e-4 {
			t.Errorf("impression[%d] = %+v, item = %+v", i, impression, item)
		}
	}

	now := time.Now().UTC()
	nullImpressionID := mustUUIDv7(t)
	if err := db.store.SaveImpressions(ctx, []domain.RecommendationImpression{{
		ID:             nullImpressionID,
		BatchID:        mustUUIDv7(t),
		UserID:         current.ID,
		TrackID:        nil,
		Artist:         "Chart Artist",
		Title:          "Chart Song",
		SourceBucket:   domain.RecoBucketColdStart,
		GraphProvider:  domain.RecoProviderChart,
		RankPosition:   1,
		PredictedScore: 1,
		ShownAt:        now,
	}}); err != nil {
		t.Fatalf("save null-track impression: %v", err)
	}
	foreignImpressionID := mustUUIDv7(t)
	if err := db.store.SaveImpressions(ctx, []domain.RecommendationImpression{{
		ID:             foreignImpressionID,
		BatchID:        mustUUIDv7(t),
		UserID:         friend.ID,
		TrackID:        ptrUUID(rootTrack),
		Artist:         "Root Artist",
		Title:          "Root Song",
		SourceBucket:   domain.RecoBucketFamiliar,
		GraphProvider:  domain.RecoProviderNone,
		RankPosition:   1,
		PredictedScore: 1,
		ShownAt:        now.Add(-10 * 24 * time.Hour),
	}}); err != nil {
		t.Fatalf("save foreign impression: %v", err)
	}

	first := wave.Items[0]
	second := wave.Items[1]
	third := wave.Items[2]
	if first.TrackID == nil || second.TrackID == nil || third.TrackID == nil {
		t.Fatal("wave items unexpectedly have nil tracks")
	}
	randomRecID := mustUUIDv7(t)
	eventTime := time.Now().UTC()
	events := []domain.ListeningEventInput{
		{
			TrackID: *first.TrackID, EventType: domain.EventPlayComplete, ListenPercent: 11,
			OccurredAt: eventTime, RecommendationID: &first.RecommendationID,
		},
		{
			TrackID: *first.TrackID, EventType: domain.EventSkip, ListenPercent: 22,
			OccurredAt: eventTime, RecommendationID: &foreignImpressionID,
		},
		{
			TrackID: *first.TrackID, EventType: domain.EventRepeat, ListenPercent: 33,
			OccurredAt: eventTime, RecommendationID: &second.RecommendationID,
		},
		{
			TrackID: extraTrack, EventType: domain.EventPlayComplete, ListenPercent: 44,
			OccurredAt: eventTime, RecommendationID: &nullImpressionID,
		},
		{
			TrackID: extraTrack, EventType: domain.EventSkip, ListenPercent: 55,
			OccurredAt: eventTime, RecommendationID: &randomRecID,
		},
	}
	attributions, err := db.store.IngestEventsWithRecommendation(ctx, current.ID, events)
	if err != nil {
		t.Fatalf("IngestEventsWithRecommendation() error = %v", err)
	}
	wantValid := []bool{true, false, false, true, false}
	if len(attributions) != len(wantValid) {
		t.Fatalf("attributions = %d, want %d", len(attributions), len(wantValid))
	}
	for i, want := range wantValid {
		if attributions[i].Valid != want {
			t.Errorf("attributions[%d].Valid = %v, want %v (%+v)", i, attributions[i].Valid, want, attributions[i])
		}
	}
	if !attributions[0].Valid ||
		attributions[0].Bucket != domain.RecoBucketFamiliar ||
		attributions[0].Provider != domain.RecoProviderNone {
		t.Errorf("attribution[0] = %+v, want familiar/none", attributions[0])
	}
	if !attributions[3].Valid ||
		attributions[3].Bucket != domain.RecoBucketColdStart ||
		attributions[3].Provider != domain.RecoProviderChart {
		t.Errorf("attribution[3] = %+v, want cold_start/chart", attributions[3])
	}

	// Verify exactly which recommendation_id values reached PostgreSQL.
	eventRows, err := db.pool.Query(ctx, `
		SELECT listen_percent, recommendation_id
		FROM listening_events
		WHERE user_id = $1
		ORDER BY listen_percent ASC
	`, current.ID)
	if err != nil {
		t.Fatalf("query attributed events: %v", err)
	}
	storedRecByPercent := make(map[int]*uuid.UUID)
	for eventRows.Next() {
		var (
			percent int
			recID   *uuid.UUID
		)
		if err := eventRows.Scan(&percent, &recID); err != nil {
			eventRows.Close()
			t.Fatalf("scan attributed event: %v", err)
		}
		storedRecByPercent[percent] = recID
	}
	if err := eventRows.Err(); err != nil {
		eventRows.Close()
		t.Fatalf("iterate attributed events: %v", err)
	}
	eventRows.Close()
	if len(storedRecByPercent) != 5 {
		t.Fatalf("stored attributed events = %d, want 5", len(storedRecByPercent))
	}
	wantStoredRec := map[int]*uuid.UUID{
		11: &first.RecommendationID,
		22: nil,
		33: nil,
		44: &nullImpressionID,
		55: nil,
	}
	for percent, want := range wantStoredRec {
		got := storedRecByPercent[percent]
		if want == nil {
			if got != nil {
				t.Errorf("event percent %d recommendation_id = %s, want NULL", percent, *got)
			}
		} else if got == nil || *got != *want {
			t.Errorf("event percent %d recommendation_id = %v, want %s", percent, got, *want)
		}
	}

	// A valid reaction is stored atomically with a synthetic like outcome event.
	beforeReactionEvents := countRows(t, ctx, db, "listening_events")
	reactionAttribution, err := db.store.SetReactionWithRecommendation(
		ctx,
		current.ID,
		*second.TrackID,
		domain.ReactionLike,
		&second.RecommendationID,
	)
	if err != nil {
		t.Fatalf("SetReactionWithRecommendation(valid like) error = %v", err)
	}
	if !reactionAttribution.Valid ||
		reactionAttribution.Bucket != domain.RecoBucketFamiliar ||
		reactionAttribution.Provider != domain.RecoProviderNone {
		t.Errorf("reaction attribution = %+v, want familiar/none valid", reactionAttribution)
	}
	if got := countRows(t, ctx, db, "listening_events"); got != beforeReactionEvents+1 {
		t.Errorf("listening_events after valid like = %d, want %d", got, beforeReactionEvents+1)
	}
	var (
		likePercent int
		likeRecID   *uuid.UUID
	)
	if err := db.pool.QueryRow(ctx, `
		SELECT listen_percent, recommendation_id
		FROM listening_events
		WHERE user_id = $1 AND recommendation_id = $2 AND event_type = 'like'
	`, current.ID, second.RecommendationID).Scan(&likePercent, &likeRecID); err != nil {
		t.Fatalf("query synthetic like event: %v", err)
	}
	if likePercent != 100 || likeRecID == nil || *likeRecID != second.RecommendationID {
		t.Errorf("synthetic like event = percent:%d rec:%v", likePercent, likeRecID)
	}

	// Removing a reaction with a valid recommendation id must not create an outcome.
	beforeReactionZeroEvents := countRows(t, ctx, db, "listening_events")
	zeroAttribution, err := db.store.SetReactionWithRecommendation(
		ctx,
		current.ID,
		*first.TrackID,
		domain.ReactionNone,
		&first.RecommendationID,
	)
	if err != nil {
		t.Fatalf("SetReactionWithRecommendation(reaction=0) error = %v", err)
	}
	if zeroAttribution.Valid {
		t.Errorf("reaction=0 attribution = %+v, want invalid", zeroAttribution)
	}
	if got := countRows(t, ctx, db, "listening_events"); got != beforeReactionZeroEvents {
		t.Errorf("listening_events after reaction=0 = %d, want %d", got, beforeReactionZeroEvents)
	}
	var rootReactionCount int
	if err := db.pool.QueryRow(ctx, `
		SELECT count(*) FROM user_track_reactions
		WHERE user_id = $1 AND track_id = $2
	`, current.ID, *first.TrackID).Scan(&rootReactionCount); err != nil {
		t.Fatalf("count root reaction: %v", err)
	}
	if rootReactionCount != 0 {
		t.Errorf("root reaction rows after remove = %d, want 0", rootReactionCount)
	}

	// A foreign recommendation id on reaction is ignored but reaction is saved.
	beforeInvalidReactionEvents := countRows(t, ctx, db, "listening_events")
	invalidReactionAttribution, err := db.store.SetReactionWithRecommendation(
		ctx,
		current.ID,
		extraTrack,
		domain.ReactionDislike,
		&foreignImpressionID,
	)
	if err != nil {
		t.Fatalf("SetReactionWithRecommendation(foreign) error = %v", err)
	}
	if invalidReactionAttribution.Valid {
		t.Errorf("foreign reaction attribution = %+v, want invalid", invalidReactionAttribution)
	}
	if got := countRows(t, ctx, db, "listening_events"); got != beforeInvalidReactionEvents {
		t.Errorf("listening_events after invalid reaction attribution = %d, want %d", got, beforeInvalidReactionEvents)
	}
	var (
		storedReaction  int16
		dislikeOutcomes int
	)
	if err := db.pool.QueryRow(ctx, `
		SELECT reaction FROM user_track_reactions
		WHERE user_id = $1 AND track_id = $2
	`, current.ID, extraTrack).Scan(&storedReaction); err != nil {
		t.Fatalf("query invalid-reco reaction: %v", err)
	}
	if storedReaction != int16(domain.ReactionDislike) {
		t.Errorf("stored reaction = %d, want dislike", storedReaction)
	}
	if err := db.pool.QueryRow(ctx, `
		SELECT count(*) FROM listening_events
		WHERE user_id = $1 AND event_type = 'dislike'
	`, current.ID).Scan(&dislikeOutcomes); err != nil {
		t.Fatalf("count synthetic dislike events: %v", err)
	}
	if dislikeOutcomes != 0 {
		t.Errorf("synthetic dislike outcomes = %d, want 0", dislikeOutcomes)
	}

	// Admin stats aggregate only attributed outcomes and the served impressions.
	stats, err := service.Stats(ctx, 7)
	if err != nil {
		t.Fatalf("Stats(7) error = %v", err)
	}
	if stats.Days != 7 || len(stats.Groups) != 2 {
		t.Fatalf("stats = %+v, want 2 groups", stats)
	}
	coldGroup := stats.Groups[0]
	if coldGroup.SourceBucket != domain.RecoBucketColdStart ||
		coldGroup.GraphProvider != domain.RecoProviderChart ||
		coldGroup.Impressions != 1 ||
		coldGroup.PlayComplete != 1 ||
		coldGroup.Skips != 0 ||
		coldGroup.Likes != 0 ||
		coldGroup.Dislikes != 0 ||
		coldGroup.CompletionRate != 1 ||
		coldGroup.SkipRate != 0 ||
		coldGroup.LikeRate != 0 {
		t.Errorf("cold stats group = %+v", coldGroup)
	}
	familiarGroup := stats.Groups[1]
	if familiarGroup.SourceBucket != domain.RecoBucketFamiliar ||
		familiarGroup.GraphProvider != domain.RecoProviderNone ||
		familiarGroup.Impressions != 3 ||
		familiarGroup.PlayComplete != 1 ||
		familiarGroup.Skips != 0 ||
		familiarGroup.Likes != 1 ||
		familiarGroup.Dislikes != 0 ||
		math.Abs(familiarGroup.CompletionRate-1.0/3.0) > 1e-12 ||
		familiarGroup.SkipRate != 0 ||
		math.Abs(familiarGroup.LikeRate-1.0/3.0) > 1e-12 {
		t.Errorf("familiar stats group = %+v", familiarGroup)
	}

	// Telemetry reflects wave serving; outcome metrics are recorded by the
	// HTTP transport (covered separately) via the same attribution objects.
	scrape := httptest.NewRecorder()
	metrics.Handler().ServeHTTP(scrape, httptest.NewRequest("GET", "/metrics", nil))
	metricsBody := scrape.Body.String()
	for _, want := range []string{
		`reco_wave_requests_total{cold_start="false"} 1`,
		`reco_items_served_total{bucket="familiar",provider="none"} 3`,
		`reco_wave_generation_duration_seconds_count 1`,
	} {
		if !strings.Contains(metricsBody, want) {
			t.Errorf("metrics exposition missing %q", want)
		}
	}
}
