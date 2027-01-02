package recommendation

import (
	"context"
	"io"
	"log/slog"
	"math"
	"testing"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

func TestNormalizeSongKeyVariantsAndNoiseWords(t *testing.T) {
	base := NormalizeSongKey("Feder", "Blind")
	if base != "feder|blind" {
		t.Fatalf("NormalizeSongKey base = %q, want feder|blind", base)
	}
	variants := []string{
		NormalizeSongKey("Feder", "Blind [Radio Edit] (feat. Emmi)"),
		NormalizeSongKey("Feder", "Blind (feat. Emmi) (Radio Edit)"),
		NormalizeSongKey("FEDER", "Blind (Official Audio)"),
		NormalizeSongKey("Feder", "Blind {4K Remastered Version}"),
		NormalizeSongKey("Feder", "Blind Official Video HD Lyrics"),
	}
	for _, variant := range variants {
		if variant != base {
			t.Errorf("NormalizeSongKey variant = %q, want %q", variant, base)
		}
	}
	if got := NormalizeSongKey("Artist Artist", "Song Song (Official Video)"); got != "artist|song" {
		t.Errorf("duplicate tokens not removed: %q", got)
	}
	if NormalizeSongKey("Artist A", "Blind") == base {
		t.Error("different artists must not share a song key")
	}
	if got := NormalizeSongKey("", ""); got != "" {
		t.Errorf("empty pair key = %q, want empty string", got)
	}
}

func TestStage4SoftSkipWeightIsNegativeAndDecays(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	userID := testUser("10000000-0000-7000-8000-000000000801")
	trackNow := testTrack(testUser("20000000-0000-7000-8000-000000000801"), "Artist Now", "Song Now")
	trackOld := testTrack(testUser("20000000-0000-7000-8000-000000000802"), "Artist Old", "Song Old")
	data := Dataset{
		UserID: userID,
		Now:    now,
		Tracks: []TrackRecord{trackNow, trackOld},
		Events: []EventRecord{
			{UserID: userID, TrackID: trackNow.ID, EventType: domain.EventSoftSkip, OccurredAt: now},
			{UserID: userID, TrackID: trackOld.ID, EventType: domain.EventSoftSkip, OccurredAt: now.Add(-10 * 24 * time.Hour)},
		},
	}
	profile := BuildStage4TasteProfile(data, userID, now, DefaultStage4ProfileConfig())
	if math.Abs(profile.TrackScores[trackNow.ID]-(-0.8)) > 1e-9 {
		t.Errorf("soft_skip score = %v, want -0.8", profile.TrackScores[trackNow.ID])
	}
	wantOld := -0.8 * math.Exp(-Stage4DefaultDecayLambda*10)
	if math.Abs(profile.TrackScores[trackOld.ID]-wantOld) > 1e-9 {
		t.Errorf("decayed soft_skip score = %v, want %v", profile.TrackScores[trackOld.ID], wantOld)
	}
	if profile.PositiveEventCount != 0 {
		t.Errorf("PositiveEventCount = %d, want 0 for soft skips", profile.PositiveEventCount)
	}
	if len(profile.FavoriteTrackIDs) != 0 {
		t.Errorf("soft-skips became favorites: %v", profile.FavoriteTrackIDs)
	}
	if weight := EventWeight(domain.EventSoftSkip); weight != -0.8 {
		t.Errorf("EventWeight(soft_skip) = %v, want -0.8", weight)
	}
}

func TestSessionStoreArtistSeedPenaltiesAndDefaultTTL(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	store := NewSessionStore(0)
	if store.ttl != 12*time.Hour {
		t.Fatalf("default session ttl = %s, want 12h", store.ttl)
	}
	store.SetClock(func() time.Time { return now })
	userID := testUser("10000000-0000-7000-8000-000000000811")
	sessionID := "session-penalties"
	seedID := testUser("20000000-0000-7000-8000-000000000811")
	seedID2 := testUser("20000000-0000-7000-8000-000000000812")
	track1 := testTrack(testUser("20000000-0000-7000-8000-000000000813"), "Artist One", "First")
	track2 := testTrack(testUser("20000000-0000-7000-8000-000000000814"), "Artist Two", "Second")
	tracks := map[uuid.UUID]TrackRecord{
		track1.ID: track1,
		track2.ID: track2,
	}

	store.GetOrCreate(userID, sessionID)
	rec1, rec2 := uuid.New(), uuid.New()
	store.AddServed(userID, sessionID, []string{"track:one"}, []uuid.UUID{rec1})
	store.AddServedSeeds(
		userID,
		sessionID,
		map[uuid.UUID][]uuid.UUID{rec1: {seedID}},
		map[uuid.UUID][]uuid.UUID{track1.ID: {seedID}},
	)
	store.RecordEvents(userID, sessionID, []domain.ListeningEventInput{
		{
			TrackID:          track1.ID,
			EventType:        domain.EventSkip,
			OccurredAt:       now,
			RecommendationID: &rec1,
		},
	}, tracks)
	snapshot := store.Snapshot(userID, sessionID)
	if snapshot.ArtistPenalties["artist one"] != 0.4 {
		t.Errorf("artist penalty = %v, want 0.4", snapshot.ArtistPenalties["artist one"])
	}
	if snapshot.SeedPenalties[seedID] != 0.5 {
		t.Errorf("seed penalty = %v, want 0.5", snapshot.SeedPenalties[seedID])
	}

	// A second consecutive skip without genres strengthens the seed cluster.
	store.AddServed(userID, sessionID, []string{"track:two"}, []uuid.UUID{rec2})
	store.AddServedSeeds(
		userID,
		sessionID,
		map[uuid.UUID][]uuid.UUID{rec2: {seedID2}},
		map[uuid.UUID][]uuid.UUID{track2.ID: {seedID2}},
	)
	store.RecordEvents(userID, sessionID, []domain.ListeningEventInput{
		{
			TrackID:          track2.ID,
			EventType:        domain.EventSkip,
			OccurredAt:       now,
			RecommendationID: &rec2,
		},
	}, tracks)
	snapshot = store.Snapshot(userID, sessionID)
	if snapshot.SeedPenalties[seedID] != 0.25 || snapshot.SeedPenalties[seedID2] != 0.25 {
		t.Errorf("seed cluster penalties = %v, want both 0.25", snapshot.SeedPenalties)
	}
	if snapshot.ArtistPenalties["artist two"] != 0.4 {
		t.Errorf("second artist penalty = %v, want 0.4", snapshot.ArtistPenalties["artist two"])
	}

	// Penalties persist until the session TTL expires.
	now = now.Add(12*time.Hour + time.Minute)
	expired := store.Snapshot(userID, sessionID)
	if len(expired.ArtistPenalties) != 0 || len(expired.SeedPenalties) != 0 {
		t.Errorf("expired session still has penalties: %+v", expired)
	}
}

func TestStage4RankerAppliesSessionArtistSeedAndGenrePenalties(t *testing.T) {
	cfg := DefaultStage4Config()
	cfg.JitterFraction = 0
	ranker := NewTrackRanker(cfg)
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	seedID := testUser("20000000-0000-7000-8000-000000000821")
	trackID := testUser("20000000-0000-7000-8000-000000000822")
	cand := rankerCandidate(trackID, "Artist A", []string{"rock"}, 0.5)
	cand.seedIDs = []uuid.UUID{seedID}
	profile := Stage4TasteProfile{
		TopGenres:  map[string]float64{"rock": 1},
		TopArtists: map[string]float64{"artist a": 1},
		Now:        now,
	}
	session := SessionSnapshot{
		ArtistPenalties: map[string]float64{"artist a": 0.4},
		SeedPenalties:   map[uuid.UUID]float64{seedID: 0.5},
		GenrePenalties:  map[string]float64{"rock": 0.3},
	}
	components := ranker.ComputeScore(cand, profile, session, cfg)
	if math.Abs(components.GenreMatch-0.3) > 1e-9 {
		t.Errorf("GenreMatch = %v, want 0.3", components.GenreMatch)
	}
	if math.Abs(components.ArtistWeight-1) > 1e-9 {
		t.Errorf("ArtistWeight = %v, want 1", components.ArtistWeight)
	}
	if math.Abs(components.Similarity-0.25) > 1e-9 {
		t.Errorf("Similarity = %v, want 0.25", components.Similarity)
	}
	wantBase := (0.4*0.3 + 0.3*1 + 0.3*0.25) * 0.4
	if math.Abs(components.BaseScore-wantBase) > 1e-9 {
		t.Errorf("BaseScore = %v, want %v", components.BaseScore, wantBase)
	}
	profile.TopArtists = nil
	withoutTopArtist := ranker.ComputeScore(cand, profile, session, cfg)
	wantWithoutTopArtist := (0.4*0.3 + 0.3*0.25) * 0.4
	if math.Abs(withoutTopArtist.BaseScore-wantWithoutTopArtist) > 1e-9 {
		t.Errorf(
			"BaseScore without top artist = %v, want %v (artist penalty must apply)",
			withoutTopArtist.BaseScore,
			wantWithoutTopArtist,
		)
	}
}

func TestCandidateGeneratorWithLimitAddsSecondLevelAndAdjacentGenres(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	userID := testUser("10000000-0000-7000-8000-000000000831")
	seed := testTrack(testUser("20000000-0000-7000-8000-000000000831"), "Seed Artist", "Seed")
	seed.Genres = []string{"rock"}
	middle := testTrack(testUser("20000000-0000-7000-8000-000000000832"), "Middle Artist", "Middle")
	middle.Genres = []string{"indie"}
	deep := testTrack(testUser("20000000-0000-7000-8000-000000000833"), "Deep Artist", "Deep")
	deep.Genres = []string{"indie"}
	deep.Popularity = 100
	adjacent := testTrack(testUser("20000000-0000-7000-8000-000000000834"), "Adjacent Artist", "Adjacent")
	adjacent.Genres = []string{"indie"}
	adjacent.Popularity = 50

	data := Dataset{
		UserID: userID,
		Now:    now,
		Tracks: []TrackRecord{seed, middle, deep, adjacent},
		SimilarEdges: []domain.SimilarTrackEdge{
			{
				SourceTrackID:     seed.ID,
				TargetArtist:      middle.Artist,
				TargetTitle:       middle.Title,
				MatchScore:        0.9,
				Provider:          domain.RecoProviderYTRelated,
				FetchedAt:         now,
				TargetExternalID:  "ext-middle",
				TargetDurationSec: 180,
			},
			{
				SourceTrackID:     middle.ID,
				TargetArtist:      deep.Artist,
				TargetTitle:       deep.Title,
				MatchScore:        0.8,
				Provider:          domain.RecoProviderDeezer,
				FetchedAt:         now,
				TargetExternalID:  "ext-deep",
				TargetDurationSec: 180,
			},
		},
	}
	profile := Stage4TasteProfile{
		TrackScores:      map[uuid.UUID]float64{seed.ID: 5},
		GenreScores:      map[string]float64{"rock": 5},
		ArtistScores:     map[string]float64{"seed artist": 5},
		TopGenres:        map[string]float64{"rock": 5},
		TopArtists:       map[string]float64{"seed artist": 5},
		FavoriteTrackIDs: map[uuid.UUID]struct{}{seed.ID: {}},
		ListenedTrackIDs: map[uuid.UUID]struct{}{seed.ID: {}},
		RecentSeeds:      []uuid.UUID{seed.ID},
		Now:              now,
	}
	cfg := DefaultStage4Config()
	cfg.PoolSize = 2
	generator := NewCandidateGenerator(cfg)
	pool := generator.GenerateWithLimit(data, profile, SessionSnapshot{}, now, 5)

	byTitle := make(map[string]candidate)
	for _, cand := range pool {
		byTitle[cand.title] = cand
	}
	deepCand, ok := byTitle["Deep"]
	if !ok {
		t.Fatalf("second-level graph candidate missing: %+v", pool)
	}
	if deepCand.bucket != domain.RecoBucketGraphDiscovery {
		t.Errorf("deep bucket = %q, want graph_discovery", deepCand.bucket)
	}
	if len(deepCand.seedIDs) == 0 || deepCand.seedIDs[0] != seed.ID {
		t.Errorf("deep seedIDs = %v, want original seed %s", deepCand.seedIDs, seed.ID)
	}
	if _, ok := byTitle["Adjacent"]; !ok {
		t.Errorf("adjacent-genre candidate missing: %+v", pool)
	}
}

func TestChartFallbackExcludesDislikedSongKeyAndExternalID(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	userID := testUser("10000000-0000-7000-8000-000000000841")
	data := Dataset{
		UserID: userID,
		Now:    now,
		UserDislikes: []UserDislikeRecord{
			{
				UserID:  userID,
				SongKey: NormalizeSongKey("Feder", "Blind [Radio Edit] (feat. Emmi)"),
			},
			{
				UserID:     userID,
				ExternalID: "disliked-external",
			},
		},
	}
	chartTracks := []ChartTrack{
		{
			ExternalID:  "chart-1",
			Artist:      "Feder",
			Title:       "Blind (Official Audio)",
			DurationSec: 180,
		},
		{
			ExternalID:  "disliked-external",
			Artist:      "Other Artist",
			Title:       "Other Song",
			DurationSec: 180,
		},
		{
			ExternalID:  "chart-3",
			Artist:      "Allowed Artist",
			Title:       "Allowed Song",
			DurationSec: 180,
		},
	}
	legacyProfile := BuildTasteProfile(data)
	plan := BuildWavePlan(data, legacyProfile, 5, 14*24*time.Hour, chartTracks)
	if len(plan.Items) != 1 || plan.Items[0].Title != "Allowed Song" {
		t.Fatalf("legacy chart fallback items = %+v, want only Allowed Song", plan.Items)
	}

	stage4Profile := BuildStage4TasteProfile(data, userID, now, DefaultStage4ProfileConfig())
	candidates := NewCandidateGenerator(DefaultStage4Config()).ChartCandidates(
		data,
		stage4Profile,
		chartTracks,
	)
	if len(candidates) != 1 || candidates[0].title != "Allowed Song" {
		t.Fatalf("stage4 chart candidates = %+v, want only Allowed Song", candidates)
	}
}

func TestArtistBanAliasesFilterCanonicalAndMetadataOnlyCandidates(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	userID := testUser("10000000-0000-7000-8000-000000000845")
	canonical := testTrack(testUser("20000000-0000-7000-8000-000000000845"), "Same Artist", "Known Song")
	canonical.ArtistID = "artist-uuid-1"

	data := Dataset{
		UserID: userID,
		Now:    now,
		Tracks: []TrackRecord{canonical},
		UserDislikes: []UserDislikeRecord{{
			UserID:   userID,
			ArtistID: "artist-uuid-1",
		}},
	}
	profile := BuildStage4TasteProfile(data, userID, now, DefaultStage4ProfileConfig())
	for _, key := range []string{"artist-uuid-1", "same artist"} {
		if _, ok := profile.DislikedArtistKeys[key]; !ok {
			t.Fatalf("DislikedArtistKeys = %v, want alias %q", profile.DislikedArtistKeys, key)
		}
	}

	chartTracks := []ChartTrack{{
		ExternalID:  "metadata-only",
		Artist:      "Same Artist",
		Title:       "Known Song (Official Audio)",
		DurationSec: 180,
	}}
	if candidates := NewCandidateGenerator(DefaultStage4Config()).ChartCandidates(
		data,
		profile,
		chartTracks,
	); len(candidates) != 0 {
		t.Fatalf("metadata-only candidate leaked past artist ban: %+v", candidates)
	}
	canonicalCandidate := candidateFromRecord(
		canonical,
		domain.RecoBucketFamiliar,
		domain.RecoProviderNone,
		1,
		"",
	)
	if !stage4Excluded(canonicalCandidate, profile, SessionSnapshot{}) {
		t.Fatal("canonical candidate leaked past artist ban")
	}

	legacyData := data
	legacyData.UserDislikes = []UserDislikeRecord{{
		UserID:   userID,
		ArtistID: "same artist",
	}}
	legacyProfile := BuildTasteProfile(legacyData)
	plan := BuildWavePlan(legacyData, legacyProfile, 5, 14*24*time.Hour, chartTracks)
	if len(plan.Items) != 0 {
		t.Fatalf("legacy chart fallback leaked banned artist: %+v", plan.Items)
	}
	legacyCandidate := candidateFromRecord(
		canonical,
		domain.RecoBucketFamiliar,
		domain.RecoProviderNone,
		1,
		"",
	)
	ci := newCatalogIndex(legacyData, legacyProfile)
	if !ci.isExcluded(legacyCandidate, legacyProfile) {
		t.Fatal("legacy catalog index leaked canonical banned artist")
	}
}

func TestServiceSessionSkipPenalizesArtistAndGraphSeed(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	userID := testUser("10000000-0000-7000-8000-000000000851")
	seed := testTrack(testUser("20000000-0000-7000-8000-000000000851"), "Seed Artist", "Seed")
	target := testTrack(testUser("20000000-0000-7000-8000-000000000852"), "Target Artist", "Target")
	data := Dataset{
		UserID: userID,
		Now:    now,
		Tracks: []TrackRecord{seed, target},
		Reactions: []ReactionRecord{
			{UserID: userID, TrackID: seed.ID, Reaction: domain.ReactionLike, UpdatedAt: now},
		},
		SimilarEdges: []domain.SimilarTrackEdge{
			{
				SourceTrackID:     seed.ID,
				TargetArtist:      target.Artist,
				TargetTitle:       target.Title,
				MatchScore:        0.9,
				Provider:          domain.RecoProviderYTRelated,
				FetchedAt:         now,
				TargetExternalID:  "target-ext",
				TargetDurationSec: 180,
			},
		},
	}
	repo := &fakeRepository{dataset: data}
	cfg := DefaultStage4Config()
	cfg.JitterFraction = 0
	service, err := NewService(repo, ServiceConfig{
		Now:    func() time.Time { return now },
		Stage4: cfg,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	sessionID := "22222222-2222-4222-8222-222222222222"
	wave, err := service.GenerateSessionWave(context.Background(), userID, sessionID, 5)
	if err != nil {
		t.Fatalf("GenerateSessionWave: %v", err)
	}
	var targetRecID *uuid.UUID
	for _, item := range wave.Items {
		if item.TrackID != nil && *item.TrackID == target.ID {
			id := item.RecommendationID
			targetRecID = &id
			break
		}
	}
	if targetRecID == nil {
		t.Fatalf("graph target missing from wave: %+v", wave.Items)
	}
	if err := service.HandleSessionEvents(
		context.Background(),
		userID,
		sessionID,
		[]domain.ListeningEventInput{
			{
				TrackID:          target.ID,
				EventType:        domain.EventSkip,
				OccurredAt:       now,
				RecommendationID: targetRecID,
			},
		},
	); err != nil {
		t.Fatalf("HandleSessionEvents: %v", err)
	}
	snapshot := service.sessions.Snapshot(userID, sessionID)
	if snapshot.ArtistPenalties["target artist"] != 0.4 {
		t.Errorf("artist penalties = %v, want target artist 0.4", snapshot.ArtistPenalties)
	}
	if snapshot.SeedPenalties[seed.ID] != 0.5 {
		t.Errorf("seed penalties = %v, want seed %s 0.5", snapshot.SeedPenalties, seed.ID)
	}
}
