package recommendation

import (
	"strings"
	"testing"
	"time"

	"music-player-backend/internal/domain"
)

func TestLegacyWaveExcludesDislikedTrackWithReorderedMetadata(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	userID := testUser("10000000-0000-7000-8000-000000000701")
	seed := testTrack(testUser("20000000-0000-7000-8000-000000000701"), "Seed Artist", "Seed Song")
	disliked := testTrack(
		testUser("20000000-0000-7000-8000-000000000702"),
		"Feder",
		"Blind [Radio Edit] (feat. Emmi)",
	)
	data := Dataset{
		UserID: userID,
		Now:    now,
		Tracks: []TrackRecord{seed, disliked},
		Reactions: []ReactionRecord{
			{UserID: userID, TrackID: seed.ID, Reaction: domain.ReactionLike, UpdatedAt: now},
			{UserID: userID, TrackID: disliked.ID, Reaction: domain.ReactionDislike, UpdatedAt: now},
		},
		SimilarEdges: []domain.SimilarTrackEdge{
			{
				SourceTrackID: seed.ID,
				TargetArtist:  "Feder",
				TargetTitle:   "Blind (feat. Emmi) (Radio Edit)",
				MatchScore:    0.9,
				Provider:      domain.RecoProviderDeezer,
				FetchedAt:     now,
			},
		},
	}
	profile := BuildTasteProfile(data)
	plan := BuildWavePlan(data, profile, 10, 14*24*time.Hour, nil)
	for _, item := range plan.Items {
		if strings.Contains(strings.ToLower(item.Title), "blind") {
			t.Fatalf("disliked track metadata variant leaked into wave: %+v", item)
		}
	}
}

func TestLegacyWaveExcludesRecentlyServedTracks(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	userID := testUser("10000000-0000-7000-8000-000000000702")
	track := testTrack(testUser("20000000-0000-7000-8000-000000000703"), "Artist", "Track")
	trackID := track.ID
	data := Dataset{
		UserID: userID,
		Now:    now,
		Tracks: []TrackRecord{track},
		Reactions: []ReactionRecord{
			{UserID: userID, TrackID: track.ID, Reaction: domain.ReactionLike, UpdatedAt: now},
		},
		RecentServed: []ServedTrackRecord{
			{TrackID: &trackID, Artist: track.Artist, Title: track.Title},
		},
	}
	profile := BuildTasteProfile(data)
	plan := BuildWavePlan(data, profile, 10, 14*24*time.Hour, nil)
	if len(plan.Items) != 0 {
		t.Fatalf("recently served track repeated in legacy wave: %+v", plan.Items)
	}
}

func TestStage4GeneratorExcludesDislikedMetadataVariantAndRecentServed(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	userID := testUser("10000000-0000-7000-8000-000000000703")
	seed := testTrack(testUser("20000000-0000-7000-8000-000000000704"), "Seed Artist", "Seed")
	disliked := testTrack(testUser("20000000-0000-7000-8000-000000000705"), "Feder", "Blind [Radio Edit] (feat. Emmi)")
	served := testTrack(testUser("20000000-0000-7000-8000-000000000706"), "Served Artist", "Served Song")
	servedID := served.ID
	data := Dataset{
		UserID: userID,
		Now:    now,
		Tracks: []TrackRecord{seed, disliked, served},
		Reactions: []ReactionRecord{
			{UserID: userID, TrackID: seed.ID, Reaction: domain.ReactionLike, UpdatedAt: now},
			{UserID: userID, TrackID: disliked.ID, Reaction: domain.ReactionDislike, UpdatedAt: now},
		},
		RecentServed: []ServedTrackRecord{
			{TrackID: &servedID, Artist: served.Artist, Title: served.Title},
		},
	}
	stage4Profile := BuildStage4TasteProfile(data, userID, now, DefaultStage4ProfileConfig())
	pool := NewCandidateGenerator(DefaultStage4Config()).Generate(
		data,
		stage4Profile,
		SessionSnapshot{},
		now,
	)
	for _, cand := range pool {
		if strings.Contains(strings.ToLower(cand.title), "blind") {
			t.Fatalf("disliked metadata variant leaked into Stage 4 pool: %+v", cand)
		}
		if cand.trackID != nil && *cand.trackID == servedID {
			t.Fatalf("recently served track leaked into Stage 4 pool: %+v", cand)
		}
	}
}
