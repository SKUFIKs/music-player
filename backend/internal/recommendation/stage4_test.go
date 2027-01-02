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

func TestStage4WeightsAndTimeDecay(t *testing.T) {
	if got := Stage4DecayedWeight(3.0, 0, 0.02); got != 3.0 {
		t.Fatalf("day 0 decay = %v, want 3", got)
	}
	want := -5.0 * math.Exp(-0.02*10)
	if got := Stage4DecayedWeight(-5.0, 10, 0.02); math.Abs(got-want) > 1e-12 {
		t.Fatalf("decay(-5, 10) = %v, want %v", got, want)
	}
	if got := Stage4DecayedWeight(3.0, -5, 0.02); got != 3.0 {
		t.Fatalf("negative days must clamp to zero, got %v", got)
	}

	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	userID := testUser("10000000-0000-7000-8000-000000000101")
	trackA := testTrack(testUser("20000000-0000-7000-8000-000000000101"), "Artist A", "A")
	trackA.Genres = []string{"Rock"}
	trackB := testTrack(testUser("20000000-0000-7000-8000-000000000102"), "Artist B", "B")
	trackB.Genres = []string{"pop"}
	trackC := testTrack(testUser("20000000-0000-7000-8000-000000000103"), "Artist C", "C")
	trackC.Genres = []string{"rock"}

	data := Dataset{
		UserID: userID,
		Now:    now,
		Tracks: []TrackRecord{trackA, trackB, trackC},
		Reactions: []ReactionRecord{
			{UserID: userID, TrackID: trackC.ID, Reaction: domain.ReactionLike, UpdatedAt: now},
		},
		Events: []EventRecord{
			{UserID: userID, TrackID: trackA.ID, EventType: domain.EventPlayComplete, OccurredAt: now},
			{UserID: userID, TrackID: trackA.ID, EventType: domain.EventAddToPlaylist, OccurredAt: now},
			{UserID: userID, TrackID: trackB.ID, EventType: domain.EventSkip, OccurredAt: now},
			// Synthetic like duplicates the reaction row and must not double count.
			{UserID: userID, TrackID: trackC.ID, EventType: domain.EventLike, OccurredAt: now},
		},
	}
	profile := BuildStage4TasteProfile(data, userID, now, DefaultStage4ProfileConfig())

	if math.Abs(profile.TrackScores[trackA.ID]-4.0) > 1e-9 {
		t.Errorf("track A score = %v, want 4", profile.TrackScores[trackA.ID])
	}
	if math.Abs(profile.TrackScores[trackB.ID]-(-1.5)) > 1e-9 {
		t.Errorf("track B score = %v, want -1.5", profile.TrackScores[trackB.ID])
	}
	if math.Abs(profile.TrackScores[trackC.ID]-3.0) > 1e-9 {
		t.Errorf("track C score = %v, want 3 (synthetic like double counted?)", profile.TrackScores[trackC.ID])
	}
	if profile.TopGenres["rock"] <= profile.TopGenres["pop"] {
		t.Errorf("top genres = %+v, want rock above pop", profile.TopGenres)
	}
	if len(profile.RecentSeeds) == 0 || profile.RecentSeeds[0] != trackA.ID && profile.RecentSeeds[0] != trackC.ID {
		t.Errorf("recent seeds = %v, want positive seed", profile.RecentSeeds)
	}
	if _, ok := profile.FavoriteTrackIDs[trackB.ID]; ok {
		t.Error("skipped track must not become a favorite seed")
	}
}

func TestStage4ThreeTrackDislikesBanArtist(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	userID := testUser("10000000-0000-7000-8000-000000000102")
	var tracks []TrackRecord
	var events []EventRecord
	for i := 0; i < 3; i++ {
		id := testUser(uuid.NewSHA1(uuid.NameSpaceOID, []byte("dislike-artist-"+string(rune('a'+i)))).String())
		track := testTrack(id, "Same Artist", "Song")
		tracks = append(tracks, track)
		events = append(events, EventRecord{
			UserID:     userID,
			TrackID:    id,
			EventType:  domain.EventDislike,
			OccurredAt: now,
		})
	}
	profile := BuildStage4TasteProfile(
		Dataset{UserID: userID, Now: now, Tracks: tracks, Events: events},
		userID,
		now,
		DefaultStage4ProfileConfig(),
	)
	if _, banned := profile.DislikedArtistKeys["same artist"]; !banned {
		t.Fatalf("artist dislike keys = %v, want same artist banned after 3 dislikes", profile.DislikedArtistKeys)
	}
}

func rankerCandidate(id uuid.UUID, artist string, genres []string, similarity float64) candidate {
	c := candidate{
		trackID:    &id,
		artistID:   domain.NormalizeArtist(artist),
		artist:     artist,
		title:      "Track " + id.String(),
		genres:     genres,
		similarity: similarity,
		bucket:     domain.RecoBucketFamiliar,
		provider:   domain.RecoProviderNone,
	}
	c.key = candidateIdentityKey(c.trackID, c.artist, c.title, c.provider, c.externalID)
	return c
}

func TestStage4RankerHardFiltersAndScore(t *testing.T) {
	cfg := DefaultStage4Config()
	cfg.JitterFraction = 0
	ranker := NewTrackRanker(cfg)
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)

	cleanID := testUser("20000000-0000-7000-8000-000000000201")
	dislikedTrackID := testUser("20000000-0000-7000-8000-000000000202")
	recentID := testUser("20000000-0000-7000-8000-000000000203")
	dislikedArtistID := testUser("20000000-0000-7000-8000-000000000204")
	servedID := testUser("20000000-0000-7000-8000-000000000205")

	pool := []candidate{
		rankerCandidate(cleanID, "Artist A", []string{"rock"}, 0.5),
		rankerCandidate(dislikedTrackID, "Artist A", []string{"rock"}, 1),
		rankerCandidate(recentID, "Artist A", []string{"rock"}, 1),
		rankerCandidate(dislikedArtistID, "Blocked Artist", []string{"rock"}, 1),
		rankerCandidate(servedID, "Artist A", []string{"rock"}, 0.5),
	}
	profile := Stage4TasteProfile{
		DislikedTrackIDs:     map[uuid.UUID]struct{}{dislikedTrackID: {}},
		RecentPlayedTrackIDs: map[uuid.UUID]struct{}{recentID: {}},
		DislikedArtistKeys:   map[string]struct{}{"blocked artist": {}},
		TopGenres:            map[string]float64{"rock": 1},
		TopArtists:           map[string]float64{"artist a": 1},
		Now:                  now,
	}
	session := SessionSnapshot{
		ServedKeys: map[string]struct{}{
			candidatePoolKey(rankerCandidate(servedID, "Artist A", []string{"rock"}, 0.5)): {},
		},
	}
	ranked := ranker.Rank(pool, profile, session, 10, now)
	if len(ranked) != 1 {
		t.Fatalf("ranked len = %d, want 1 clean candidate", len(ranked))
	}
	if ranked[0].trackID == nil || *ranked[0].trackID != cleanID {
		t.Fatalf("ranked[0] = %+v, want clean track", ranked[0])
	}
	components := ranker.ComputeScore(ranked[0], profile, session, cfg)
	want := 0.4*1 + 0.3*1 + 0.3*0.5
	if math.Abs(components.BaseScore-want) > 1e-9 {
		t.Errorf("score = %v, want %v", components.BaseScore, want)
	}
	if math.Abs(ranked[0].score-want) > 1e-9 {
		t.Errorf("ranked score = %v, want %v", ranked[0].score, want)
	}
}

func TestStage4RankerDiversityMovesDuplicatesBelow(t *testing.T) {
	cfg := DefaultStage4Config()
	cfg.JitterFraction = 0
	ranker := NewTrackRanker(cfg)
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	ids := []uuid.UUID{
		testUser("20000000-0000-7000-8000-000000000301"),
		testUser("20000000-0000-7000-8000-000000000302"),
		testUser("20000000-0000-7000-8000-000000000303"),
		testUser("20000000-0000-7000-8000-000000000304"),
		testUser("20000000-0000-7000-8000-000000000305"),
		testUser("20000000-0000-7000-8000-000000000306"),
	}
	pool := []candidate{
		rankerCandidate(ids[0], "Artist A", nil, 1.0),
		rankerCandidate(ids[1], "Artist A", nil, 0.95),
		rankerCandidate(ids[2], "Artist A", nil, 0.90),
		rankerCandidate(ids[3], "Artist B", nil, 0.85),
		rankerCandidate(ids[4], "Artist C", nil, 0.80),
		rankerCandidate(ids[5], "Artist D", nil, 0.75),
	}
	profile := Stage4TasteProfile{Now: now}
	ranked := ranker.Rank(pool, profile, SessionSnapshot{}, 5, now)
	if len(ranked) != 5 {
		t.Fatalf("ranked len = %d, want 5", len(ranked))
	}
	for i := 0; i < len(ranked); i++ {
		for j := i + 1; j < len(ranked) && j < i+4; j++ {
			if stage4ArtistKey(ranked[i]) == stage4ArtistKey(ranked[j]) {
				t.Fatalf(
					"artist %q repeated at positions %d and %d",
					stage4ArtistKey(ranked[i]),
					i,
					j,
				)
			}
		}
	}
	if got := stage4ArtistKey(ranked[0]); got != "artist a" {
		t.Fatalf("ranked[0] artist = %q, want artist a", got)
	}
	if got := stage4ArtistKey(ranked[3]); got != "artist d" {
		t.Fatalf("ranked[3] artist = %q, want artist d", got)
	}
	if got := stage4ArtistKey(ranked[4]); got != "artist a" {
		t.Fatalf("ranked[4] artist = %q, want moved duplicate artist a", got)
	}
}

func TestSessionStoreTwoSameGenreSkipsPenaltyAndLikeBoost(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	store := NewSessionStore(2 * time.Hour)
	store.SetClock(func() time.Time { return now })
	userID := testUser("10000000-0000-7000-8000-000000000401")
	trackRock1 := testTrack(testUser("20000000-0000-7000-8000-000000000401"), "A", "1")
	trackRock1.Genres = []string{"rock"}
	trackRock2 := testTrack(testUser("20000000-0000-7000-8000-000000000402"), "B", "2")
	trackRock2.Genres = []string{"rock"}
	trackPop := testTrack(testUser("20000000-0000-7000-8000-000000000403"), "C", "3")
	trackPop.Genres = []string{"pop"}
	tracks := map[uuid.UUID]TrackRecord{
		trackRock1.ID: trackRock1,
		trackRock2.ID: trackRock2,
		trackPop.ID:   trackPop,
	}

	sessionID := "session-skip"
	store.GetOrCreate(userID, sessionID)
	store.RecordEvents(userID, sessionID, []domain.ListeningEventInput{
		{TrackID: trackRock1.ID, EventType: domain.EventSkip, OccurredAt: now},
		{TrackID: trackPop.ID, EventType: domain.EventSkip, OccurredAt: now},
		{TrackID: trackRock2.ID, EventType: domain.EventSkip, OccurredAt: now},
	}, tracks)
	if got := store.Snapshot(userID, sessionID).GenrePenalties["rock"]; got != 0 {
		t.Fatalf("non-consecutive same-genre skips penalty = %v, want 0", got)
	}

	store.RecordEvents(userID, sessionID, []domain.ListeningEventInput{
		{TrackID: trackRock1.ID, EventType: domain.EventSkip, OccurredAt: now},
		{TrackID: trackRock2.ID, EventType: domain.EventSkip, OccurredAt: now},
	}, tracks)
	snapshot := store.Snapshot(userID, sessionID)
	if snapshot.GenrePenalties["rock"] != 0.3 {
		t.Fatalf("rock penalty = %v, want 0.3", snapshot.GenrePenalties["rock"])
	}

	recID := uuid.New()
	store.AddServed(userID, sessionID, []string{"track:x"}, []uuid.UUID{recID})
	store.RecordEvents(userID, sessionID, []domain.ListeningEventInput{
		{TrackID: trackRock1.ID, EventType: domain.EventPlayComplete, OccurredAt: now},
	}, tracks)
	snapshot = store.Snapshot(userID, sessionID)
	if math.Abs(snapshot.GenreBoosts["rock"]-1.3) > 1e-9 {
		t.Fatalf("rock boost = %v, want 1.3", snapshot.GenreBoosts["rock"])
	}

	store.RecordReaction(userID, trackPop.ID, &recID, domain.ReactionLike, trackPop, true)
	snapshot = store.Snapshot(userID, sessionID)
	if math.Abs(snapshot.GenreBoosts["pop"]-1.3) > 1e-9 {
		t.Fatalf("pop boost after like = %v, want 1.3", snapshot.GenreBoosts["pop"])
	}

	now = now.Add(3 * time.Hour)
	snapshot = store.Snapshot(userID, sessionID)
	if len(snapshot.GenrePenalties) != 0 || len(snapshot.GenreBoosts) != 0 {
		t.Fatalf("expired session still has live state: %+v", snapshot)
	}
}

func TestCandidateGeneratorBucketsHardExclusionsAndColdStart(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	userID := testUser("10000000-0000-7000-8000-000000000501")
	seed := testTrack(testUser("20000000-0000-7000-8000-000000000501"), "Seed Artist", "Seed")
	seed.Genres = []string{"rock"}
	graphTarget := testTrack(testUser("20000000-0000-7000-8000-000000000502"), "New Artist", "Graph")
	graphTarget.Genres = []string{"indie"}
	contentTarget := testTrack(testUser("20000000-0000-7000-8000-000000000503"), "Seed Artist", "Content")
	contentTarget.Genres = []string{"rock"}
	exploreTarget := testTrack(testUser("20000000-0000-7000-8000-000000000504"), "Fresh Artist", "Explore")
	exploreTarget.Genres = []string{"jazz"}
	exploreTarget.Popularity = 100
	disliked := testTrack(testUser("20000000-0000-7000-8000-000000000505"), "Seed Artist", "Disliked")
	disliked.Genres = []string{"rock"}
	served := testTrack(testUser("20000000-0000-7000-8000-000000000506"), "Seed Artist", "Served")
	served.Genres = []string{"rock"}

	data := Dataset{
		UserID: userID,
		Now:    now,
		Tracks: []TrackRecord{seed, graphTarget, contentTarget, exploreTarget, disliked, served},
		SimilarEdges: []domain.SimilarTrackEdge{
			{
				SourceTrackID: seed.ID,
				TargetArtist:  graphTarget.Artist,
				TargetTitle:   graphTarget.Title,
				MatchScore:    0.9,
				Provider:      domain.RecoProviderDeezer,
				FetchedAt:     now,
			},
		},
	}
	profile := Stage4TasteProfile{
		TrackScores:          map[uuid.UUID]float64{seed.ID: 5},
		GenreScores:          map[string]float64{"rock": 5},
		ArtistScores:         map[string]float64{"seed artist": 5},
		TopGenres:            map[string]float64{"rock": 5},
		TopArtists:           map[string]float64{"seed artist": 5},
		FavoriteTrackIDs:     map[uuid.UUID]struct{}{seed.ID: {}},
		ListenedTrackIDs:     map[uuid.UUID]struct{}{seed.ID: {}},
		RecentPlayedTrackIDs: map[uuid.UUID]struct{}{seed.ID: {}},
		DislikedTrackIDs:     map[uuid.UUID]struct{}{disliked.ID: {}},
		RecentSeeds:          []uuid.UUID{seed.ID},
		Now:                  now,
	}
	servedCand := candidateFromRecord(served, domain.RecoBucketFamiliar, domain.RecoProviderNone, 0, "")
	cfg := DefaultStage4Config()
	pool := NewCandidateGenerator(cfg).Generate(
		data,
		profile,
		SessionSnapshot{ServedKeys: map[string]struct{}{candidatePoolKey(servedCand): {}}},
		now,
	)
	byTitle := make(map[string]candidate)
	for _, cand := range pool {
		byTitle[cand.title] = cand
	}
	for _, want := range []string{"Graph", "Content", "Explore"} {
		if _, ok := byTitle[want]; !ok {
			t.Errorf("pool missing %q: %+v", want, byTitle)
		}
	}
	for _, excluded := range []string{"Seed", "Disliked", "Served"} {
		if _, ok := byTitle[excluded]; ok {
			t.Errorf("pool unexpectedly contains %q", excluded)
		}
	}

	coldData := Dataset{UserID: userID, Now: now, Tracks: []TrackRecord{exploreTarget}}
	coldPool := NewCandidateGenerator(cfg).Generate(
		coldData,
		Stage4TasteProfile{Now: now},
		SessionSnapshot{},
		now,
	)
	if len(coldPool) != 1 || coldPool[0].title != "Explore" {
		t.Fatalf("cold-start pool = %+v, want popular catalog track", coldPool)
	}
}

func TestServiceGenerateSessionWaveAvoidsServedTracksAndUpdatesSession(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	userID := testUser("10000000-0000-7000-8000-000000000601")
	tracks := make([]TrackRecord, 0, 4)
	for i := 0; i < 4; i++ {
		id := testUser(uuid.NewSHA1(uuid.NameSpaceOID, []byte("session-wave-"+string(rune('a'+i)))).String())
		track := testTrack(id, "Artist "+string(rune('A'+i)), "Song "+string(rune('A'+i)))
		track.Genres = []string{"rock"}
		track.Popularity = float64(10 - i)
		tracks = append(tracks, track)
	}
	repo := &fakeRepository{dataset: Dataset{
		UserID: userID,
		Now:    now,
		Tracks: tracks,
	}}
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
	sessionID := "11111111-1111-4111-8111-111111111111"
	first, err := service.GenerateSessionWave(context.Background(), userID, sessionID, 2)
	if err != nil {
		t.Fatalf("first wave: %v", err)
	}
	if first.SessionID != sessionID || len(first.Items) != 2 {
		t.Fatalf("first wave = %+v, want 2 items and session id", first)
	}
	second, err := service.GenerateSessionWave(context.Background(), userID, sessionID, 10)
	if err != nil {
		t.Fatalf("second wave: %v", err)
	}
	if len(second.Items) != 2 {
		t.Fatalf("second wave items = %d, want remaining 2 tracks", len(second.Items))
	}
	firstIDs := make(map[uuid.UUID]struct{})
	for _, item := range first.Items {
		if item.TrackID != nil {
			firstIDs[*item.TrackID] = struct{}{}
		}
	}
	for _, item := range second.Items {
		if item.TrackID != nil {
			if _, repeated := firstIDs[*item.TrackID]; repeated {
				t.Errorf("second wave repeated already served track %s", *item.TrackID)
			}
		}
	}
	if len(repo.saved) != 4 {
		t.Fatalf("saved impressions = %d, want 4", len(repo.saved))
	}

	if err := service.HandleSessionEvents(
		context.Background(),
		userID,
		sessionID,
		[]domain.ListeningEventInput{
			{TrackID: tracks[0].ID, EventType: domain.EventSkip, OccurredAt: now},
			{TrackID: tracks[1].ID, EventType: domain.EventSkip, OccurredAt: now},
		},
	); err != nil {
		t.Fatalf("HandleSessionEvents: %v", err)
	}
	snapshot := service.sessions.Snapshot(userID, sessionID)
	if snapshot.GenrePenalties["rock"] != 0.3 {
		t.Fatalf("session rock penalty = %v, want 0.3", snapshot.GenrePenalties["rock"])
	}
}
