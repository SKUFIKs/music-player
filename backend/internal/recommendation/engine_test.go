package recommendation

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

func deterministicID(seed string) uuid.UUID {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(seed))
}

func bucketCounts(items []PlannedItem) map[domain.RecoBucket]int {
	counts := make(map[domain.RecoBucket]int)
	for _, item := range items {
		counts[item.SourceBucket]++
	}
	return counts
}

func TestBuildWaveBucketProportionsForLimit20(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	current := testUser("10000000-0000-7000-8000-000000000010")
	friend := testUser("10000000-0000-7000-8000-000000000011")

	rootA := deterministicID("rootA")
	rootB := deterministicID("rootB")
	rootC := deterministicID("rootC")
	favRoot := deterministicID("favRoot")
	graphTracks := make([]uuid.UUID, 8)
	for i := range graphTracks {
		graphTracks[i] = deterministicID(fmt.Sprintf("graph-%d", i))
	}
	expTracks := []uuid.UUID{deterministicID("exp-1"), deterministicID("exp-2")}
	famTracks := make([]uuid.UUID, 5)
	for i := range famTracks {
		famTracks[i] = deterministicID(fmt.Sprintf("fam-%d", i))
	}
	socialTracks := make([]uuid.UUID, 4)
	for i := range socialTracks {
		socialTracks[i] = deterministicID(fmt.Sprintf("social-%d", i))
	}

	tracks := []TrackRecord{
		testTrack(rootA, "Root A", "Root A Track"),
		testTrack(rootB, "Root B", "Root B Track"),
		testTrack(rootC, "Root C", "Root C Track"),
		testTrack(favRoot, "Fam Artist", "Fam Root"),
	}
	for i, id := range graphTracks {
		tracks = append(tracks, testTrack(id, fmt.Sprintf("Graph Artist %d", i), fmt.Sprintf("Graph Track %d", i)))
	}
	for i, id := range expTracks {
		tracks = append(tracks, testTrack(id, fmt.Sprintf("Exp Artist %d", i), fmt.Sprintf("Exp Track %d", i)))
	}
	for i, id := range famTracks {
		tracks = append(tracks, testTrack(id, "Fam Artist", fmt.Sprintf("Fam Track %d", i)))
	}
	for i, id := range socialTracks {
		tracks = append(tracks, testTrack(id, fmt.Sprintf("Social Artist %d", i), fmt.Sprintf("Social Track %d", i)))
	}

	data := Dataset{
		UserID: current,
		Now:    now,
		Tracks: tracks,
		Reactions: []ReactionRecord{
			{UserID: current, TrackID: rootA, Reaction: domain.ReactionLike, UpdatedAt: now},
			{UserID: current, TrackID: rootB, Reaction: domain.ReactionLike, UpdatedAt: now},
			{UserID: current, TrackID: rootC, Reaction: domain.ReactionLike, UpdatedAt: now},
			{UserID: current, TrackID: favRoot, Reaction: domain.ReactionLike, UpdatedAt: now},
			{UserID: friend, TrackID: favRoot, Reaction: domain.ReactionLike, UpdatedAt: now},
		},
	}
	for i, id := range socialTracks {
		data.Reactions = append(data.Reactions, ReactionRecord{
			UserID: friend, TrackID: id, Reaction: domain.ReactionLike, UpdatedAt: now,
		})
		_ = i
	}

	for i, id := range graphTracks {
		target := TrackRecord{}
		for _, track := range tracks {
			if track.ID == id {
				target = track
				break
			}
		}
		data.SimilarEdges = append(data.SimilarEdges, domain.SimilarTrackEdge{
			SourceTrackID:     rootA,
			TargetArtist:      target.Artist,
			TargetTitle:       target.Title,
			MatchScore:        1,
			Provider:          domain.RecoProviderYTRelated,
			FetchedAt:         now,
			TargetExternalID:  fmt.Sprintf("ext-g-%d", i),
			TargetDurationSec: 180,
			TargetCoverURL:    "https://img.test/graph.jpg",
		})
	}
	// graphTracks[0] and graphTracks[1] are first-order middle nodes; their
	// outgoing edges produce exploration candidates.
	data.SimilarEdges = append(data.SimilarEdges,
		domain.SimilarTrackEdge{
			SourceTrackID: graphTracks[0], TargetArtist: "Exp Artist 0", TargetTitle: "Exp Track 0",
			MatchScore: 1, Provider: domain.RecoProviderYTRelated, FetchedAt: now,
			TargetExternalID: "ext-exp-0", TargetDurationSec: 200,
		},
		domain.SimilarTrackEdge{
			SourceTrackID: graphTracks[1], TargetArtist: "Exp Artist 1", TargetTitle: "Exp Track 1",
			MatchScore: 1, Provider: domain.RecoProviderYTRelated, FetchedAt: now,
			TargetExternalID: "ext-exp-1", TargetDurationSec: 200,
		},
	)

	profile := BuildTasteProfile(data)
	plan := BuildWavePlan(data, profile, 20, 14*24*time.Hour, nil)
	if plan.ColdStart {
		t.Fatal("wave unexpectedly cold_start")
	}
	if len(plan.Items) != 20 {
		t.Fatalf("items = %d, want 20; counts=%v", len(plan.Items), bucketCounts(plan.Items))
	}
	counts := bucketCounts(plan.Items)
	wantCounts := map[domain.RecoBucket]int{
		domain.RecoBucketGraphDiscovery: 8,
		domain.RecoBucketFamiliar:       6,
		domain.RecoBucketSocial:         4,
		domain.RecoBucketExploration:    2,
	}
	for bucket, want := range wantCounts {
		if counts[bucket] != want {
			t.Errorf("bucket %s count = %d, want %d", bucket, counts[bucket], want)
		}
	}

	seenTracks := make(map[uuid.UUID]struct{})
	for i, item := range plan.Items {
		if item.TrackID == nil {
			t.Errorf("items[%d].TrackID is nil, want canonical track", i)
			continue
		}
		if _, exists := seenTracks[*item.TrackID]; exists {
			t.Errorf("items[%d].TrackID %s is duplicated", i, item.TrackID)
		}
		seenTracks[*item.TrackID] = struct{}{}
		if item.Sources == nil {
			t.Errorf("items[%d].Sources is nil, want non-nil slice", i)
		}
		switch item.SourceBucket {
		case domain.RecoBucketGraphDiscovery:
			if item.GraphProvider != domain.RecoProviderYTRelated {
				t.Errorf("graph item provider = %q, want yt_related", item.GraphProvider)
			}
		case domain.RecoBucketFamiliar:
			if item.GraphProvider != domain.RecoProviderNone {
				t.Errorf("familiar item provider = %q, want none", item.GraphProvider)
			}
		case domain.RecoBucketSocial:
			if item.GraphProvider != domain.RecoProviderSocial {
				t.Errorf("social item provider = %q, want social", item.GraphProvider)
			}
		case domain.RecoBucketExploration:
			if item.GraphProvider != domain.RecoProviderYTRelated {
				t.Errorf("exploration item provider = %q, want yt_related", item.GraphProvider)
			}
		}
	}
}

func candidateForSelection(seed, artist, title string, provider domain.RecoProvider, score float64) candidate {
	c := candidate{
		artist:   artist,
		title:    title,
		sources:  []domain.TrackSource{},
		provider: provider,
		score:    score,
		bucket:   domain.RecoBucketFamiliar,
	}
	c.key = candidateIdentityKey(nil, artist, title, provider, seed)
	return c
}

func TestSelectionAntiClumpAndBackfill(t *testing.T) {
	profile := TasteProfile{
		TrackScores:      map[uuid.UUID]float64{},
		ArtistScores:     map[string]float64{},
		PenalizedArtists: map[string]struct{}{},
	}
	buckets := map[domain.RecoBucket][]candidate{
		domain.RecoBucketGraphDiscovery: {},
		domain.RecoBucketFamiliar: {
			candidateForSelection("a1", "Artist A", "A1", domain.RecoProviderNone, 100),
			candidateForSelection("a2", "Artist A", "A2", domain.RecoProviderNone, 99),
			candidateForSelection("a3", "Artist A", "A3", domain.RecoProviderNone, 98),
			candidateForSelection("b1", "Artist B", "B1", domain.RecoProviderNone, 50),
			candidateForSelection("b2", "Artist B", "B2", domain.RecoProviderNone, 49),
			candidateForSelection("c1", "Artist C", "C1", domain.RecoProviderNone, 40),
			candidateForSelection("d1", "Artist D", "D1", domain.RecoProviderNone, 30),
			candidateForSelection("a4", "Artist A", "A4", domain.RecoProviderNone, 20),
		},
		domain.RecoBucketSocial:      {},
		domain.RecoBucketExploration: {},
	}

	selected := selectBucketed(buckets, profile, 5)
	if len(selected) != 5 {
		t.Fatalf("selected = %d, want 5", len(selected))
	}
	assertNoArtistWithinWindow(t, selected, 4)
	titles := make([]string, len(selected))
	for i, cand := range selected {
		titles[i] = cand.title
	}
	want := []string{"A1", "B1", "C1", "D1", "A2"}
	for i := range want {
		if titles[i] != want[i] {
			t.Errorf("selected[%d] = %q, want %q (order=%v)", i, titles[i], want[i], titles)
		}
	}
}

func TestSelectionNeverViolatesAntiClumpWhenImpossible(t *testing.T) {
	profile := TasteProfile{
		TrackScores:      map[uuid.UUID]float64{},
		ArtistScores:     map[string]float64{},
		PenalizedArtists: map[string]struct{}{},
	}
	buckets := map[domain.RecoBucket][]candidate{
		domain.RecoBucketFamiliar: {
			candidateForSelection("a1", "Same Artist", "A1", domain.RecoProviderNone, 10),
			candidateForSelection("a2", "Same Artist", "A2", domain.RecoProviderNone, 9),
			candidateForSelection("a3", "Same Artist", "A3", domain.RecoProviderNone, 8),
		},
	}
	selected := selectBucketed(buckets, profile, 5)
	if len(selected) != 1 {
		t.Fatalf("selected = %d, want 1 when only one artist is available", len(selected))
	}
	assertNoArtistWithinWindow(t, selected, 4)
}

func assertNoArtistWithinWindow(t *testing.T, items []candidate, window int) {
	t.Helper()
	for i := range items {
		for j := i + 1; j < len(items) && j < i+window; j++ {
			if normalizeText(items[i].artist) == normalizeText(items[j].artist) {
				t.Errorf("artist %q repeated at positions %d and %d within window %d", items[i].artist, i, j, window)
			}
		}
	}
}

func TestWaveFiltersDislikeRecentSevenDaysAndUsesGraphMetadata(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	current := testUser("10000000-0000-7000-8000-000000000020")
	root := deterministicID("filter-root")
	disliked := deterministicID("filter-disliked")
	recent := deterministicID("filter-recent")
	played3d := deterministicID("filter-played-3d")
	played8d := deterministicID("filter-played-8d")
	neverPlayed := deterministicID("filter-never")

	data := Dataset{
		UserID: current,
		Now:    now,
		Tracks: []TrackRecord{
			testTrack(root, "Fav Artist", "Root"),
			testTrack(disliked, "Fav Artist", "Disliked"),
			testTrack(recent, "Fav Artist", "Recent"),
			testTrack(played3d, "Fav Artist", "Three Days"),
			testTrack(played8d, "Fav B", "Eight Days"),
			testTrack(neverPlayed, "Fav C", "Never Played"),
		},
		Reactions: []ReactionRecord{
			{UserID: current, TrackID: disliked, Reaction: domain.ReactionDislike, UpdatedAt: now},
			{UserID: current, TrackID: played8d, Reaction: domain.ReactionLike, UpdatedAt: now},
			{UserID: current, TrackID: neverPlayed, Reaction: domain.ReactionLike, UpdatedAt: now},
		},
		Events: []EventRecord{
			{UserID: current, TrackID: root, EventType: domain.EventRepeat, OccurredAt: now.Add(-10 * 24 * time.Hour)},
			{UserID: current, TrackID: root, EventType: domain.EventRepeat, OccurredAt: now.Add(-10 * 24 * time.Hour).Add(time.Minute)},
			{UserID: current, TrackID: root, EventType: domain.EventPlayComplete, OccurredAt: now.Add(-10 * 24 * time.Hour).Add(2 * time.Minute)},
			{UserID: current, TrackID: disliked, EventType: domain.EventPlayComplete, OccurredAt: now.Add(-9 * 24 * time.Hour)},
			{UserID: current, TrackID: recent, EventType: domain.EventPlayComplete, OccurredAt: now.Add(-time.Hour)},
			{UserID: current, TrackID: played3d, EventType: domain.EventPlayComplete, OccurredAt: now.Add(-3 * 24 * time.Hour)},
			{UserID: current, TrackID: played8d, EventType: domain.EventPlayComplete, OccurredAt: now.Add(-8 * 24 * time.Hour)},
		},
		SimilarEdges: []domain.SimilarTrackEdge{
			{
				SourceTrackID:     root,
				TargetArtist:      "External Artist",
				TargetTitle:       "External Song",
				MatchScore:        0.9,
				Provider:          domain.RecoProviderYTRelated,
				FetchedAt:         now,
				TargetExternalID:  "yt-ext-1",
				TargetDurationSec: 210,
				TargetCoverURL:    "https://img.test/ext.jpg",
			},
		},
	}

	profile := BuildTasteProfile(data)
	plan := BuildWavePlan(data, profile, 10, 14*24*time.Hour, nil)
	if plan.ColdStart {
		t.Fatal("profile with three positive events must not be cold_start")
	}

	byTrack := make(map[uuid.UUID]PlannedItem)
	var graphItem *PlannedItem
	for i := range plan.Items {
		item := plan.Items[i]
		if item.SourceBucket == domain.RecoBucketGraphDiscovery {
			copyItem := item
			graphItem = &copyItem
			continue
		}
		if item.TrackID != nil {
			byTrack[*item.TrackID] = item
		}
	}
	for _, excluded := range []uuid.UUID{disliked, recent, played3d} {
		if _, exists := byTrack[excluded]; exists {
			t.Errorf("excluded track %s was recommended", excluded)
		}
	}
	for _, included := range []uuid.UUID{root, played8d, neverPlayed} {
		if _, exists := byTrack[included]; !exists {
			t.Errorf("eligible familiar track %s is missing; items=%+v", included, plan.Items)
		}
	}

	if graphItem == nil {
		t.Fatal("graph_discovery item is missing")
	}
	if graphItem.TrackID != nil {
		t.Errorf("external graph target TrackID = %s, want nil", graphItem.TrackID)
	}
	if graphItem.Artist != "External Artist" || graphItem.Title != "External Song" {
		t.Errorf("graph target metadata = (%q,%q)", graphItem.Artist, graphItem.Title)
	}
	if graphItem.DurationSec != 210 || graphItem.CoverURL != "https://img.test/ext.jpg" {
		t.Errorf("graph target duration/cover = (%d,%q), want (210,https://img.test/ext.jpg)", graphItem.DurationSec, graphItem.CoverURL)
	}
	if len(graphItem.Sources) != 1 ||
		graphItem.Sources[0] != (domain.TrackSource{Provider: domain.ProviderYTMusic, ExternalID: "yt-ext-1"}) {
		t.Errorf("graph target sources = %+v, want yt_music/yt-ext-1", graphItem.Sources)
	}
	if graphItem.Score != 1 {
		t.Errorf("graph target score = %v, want 1 reference", graphItem.Score)
	}
}

func TestGraphDiscoveryRanksByReferencingFavoriteTracksAndExpiresCache(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	current := testUser("10000000-0000-7000-8000-000000000030")
	root1 := deterministicID("graph-ref-root1")
	root2 := deterministicID("graph-ref-root2")
	nonFavorite := deterministicID("graph-ref-nonfav")
	targetA := deterministicID("graph-ref-target-a")
	targetB := deterministicID("graph-ref-target-b")
	targetOld := deterministicID("graph-ref-target-old")
	data := Dataset{
		UserID: current,
		Now:    now,
		Tracks: []TrackRecord{
			testTrack(root1, "Root One", "Root One Track"),
			testTrack(root2, "Root Two", "Root Two Track"),
			testTrack(nonFavorite, "Other", "Other Track"),
			testTrack(targetA, "Target A", "Song A"),
			testTrack(targetB, "Target B", "Song B"),
			testTrack(targetOld, "Target Old", "Song Old"),
		},
		Reactions: []ReactionRecord{
			{UserID: current, TrackID: root1, Reaction: domain.ReactionLike, UpdatedAt: now},
			{UserID: current, TrackID: root2, Reaction: domain.ReactionLike, UpdatedAt: now},
		},
		SimilarEdges: []domain.SimilarTrackEdge{
			{SourceTrackID: root1, TargetArtist: "Target A", TargetTitle: "Song A", MatchScore: 1, Provider: domain.RecoProviderYTRelated, FetchedAt: now},
			{SourceTrackID: root2, TargetArtist: "Target A", TargetTitle: "Song A", MatchScore: 1, Provider: domain.RecoProviderYTRelated, FetchedAt: now},
			{SourceTrackID: root1, TargetArtist: "Target B", TargetTitle: "Song B", MatchScore: 1, Provider: domain.RecoProviderYTRelated, FetchedAt: now},
			{SourceTrackID: nonFavorite, TargetArtist: "Target B", TargetTitle: "Song B", MatchScore: 1, Provider: domain.RecoProviderYTRelated, FetchedAt: now},
			{SourceTrackID: root1, TargetArtist: "Target Old", TargetTitle: "Song Old", MatchScore: 1, Provider: domain.RecoProviderYTRelated, FetchedAt: now.Add(-20 * 24 * time.Hour)},
		},
	}
	profile := BuildTasteProfile(data)
	ci := newCatalogIndex(data, profile)
	candidates := (&Engine{}).buildGraphDiscovery(data, profile, ci, now, now.Add(-14*24*time.Hour))
	byTitle := make(map[string]candidate)
	for _, cand := range candidates {
		byTitle[cand.title] = cand
	}
	if got := byTitle["Song A"].score; got != 2 {
		t.Errorf("Song A score = %v, want 2 referencing favorites", got)
	}
	if got := byTitle["Song B"].score; got != 1 {
		t.Errorf("Song B score = %v, want 1 referencing favorite (non-favorite ignored)", got)
	}
	if _, exists := byTitle["Song Old"]; exists {
		t.Error("expired similar_tracks_cache edge must be ignored")
	}
	if len(candidates) != 2 {
		t.Errorf("graph candidates = %d, want 2", len(candidates))
	}
}

func TestSocialJaccardUnlistenedAndCooccurrence(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	current := testUser("10000000-0000-7000-8000-000000000040")
	friend := testUser("10000000-0000-7000-8000-000000000041")
	stranger := testUser("10000000-0000-7000-8000-000000000042")

	shared := deterministicID("social-shared")
	currentA := deterministicID("social-current-a")
	currentB := deterministicID("social-current-b")
	targetA := deterministicID("social-target-a")
	targetListened := deterministicID("social-target-listened")
	targetDisliked := deterministicID("social-target-disliked")
	targetStranger := deterministicID("social-target-stranger")
	coRoot := deterministicID("co-root")
	coOne := deterministicID("co-one")
	coTwo := deterministicID("co-two")
	coDisliked := deterministicID("co-disliked")

	tracks := []TrackRecord{
		testTrack(shared, "Shared Artist", "Shared"),
		testTrack(currentA, "Current A", "Current A"),
		testTrack(currentB, "Current B", "Current B"),
		testTrack(targetA, "Shared Artist", "Target A"),
		testTrack(targetListened, "Friend Artist", "Listened"),
		testTrack(targetDisliked, "Friend Artist", "Disliked"),
		testTrack(targetStranger, "Stranger Artist", "Stranger"),
		testTrack(coRoot, "Co Root", "Co Root"),
		testTrack(coOne, "Co One", "Co One"),
		testTrack(coTwo, "Co Two", "Co Two"),
		testTrack(coDisliked, "Co Bad", "Co Bad"),
	}
	data := Dataset{
		UserID: current,
		Now:    now,
		Tracks: tracks,
		Reactions: []ReactionRecord{
			{UserID: current, TrackID: shared, Reaction: domain.ReactionLike, UpdatedAt: now},
			{UserID: current, TrackID: currentA, Reaction: domain.ReactionLike, UpdatedAt: now},
			{UserID: current, TrackID: currentB, Reaction: domain.ReactionLike, UpdatedAt: now},
			{UserID: current, TrackID: targetDisliked, Reaction: domain.ReactionDislike, UpdatedAt: now},
			{UserID: current, TrackID: coRoot, Reaction: domain.ReactionLike, UpdatedAt: now},
			{UserID: current, TrackID: coDisliked, Reaction: domain.ReactionDislike, UpdatedAt: now},
			{UserID: friend, TrackID: shared, Reaction: domain.ReactionLike, UpdatedAt: now},
			{UserID: friend, TrackID: targetA, Reaction: domain.ReactionLike, UpdatedAt: now},
			{UserID: friend, TrackID: targetListened, Reaction: domain.ReactionLike, UpdatedAt: now},
			{UserID: friend, TrackID: targetDisliked, Reaction: domain.ReactionLike, UpdatedAt: now},
			{UserID: stranger, TrackID: targetStranger, Reaction: domain.ReactionLike, UpdatedAt: now},
		},
		Playlists: []PlaylistRecord{
			{ID: deterministicID("pl-1"), TrackIDs: []uuid.UUID{coRoot, coOne, coTwo}},
			{ID: deterministicID("pl-2"), TrackIDs: []uuid.UUID{coRoot, coOne, coDisliked}},
		},
	}
	data.ListenedTrackIDs = map[uuid.UUID]struct{}{targetListened: {}}

	profile := BuildTasteProfile(data)
	ci := newCatalogIndex(data, profile)

	social := buildSocial(data, profile, ci, now)
	byTitleSocial := make(map[string]candidate)
	for _, cand := range social {
		byTitleSocial[cand.title] = cand
	}
	if _, exists := byTitleSocial["Target A"]; !exists {
		t.Error("unlistened friend like Target A is missing from social candidates")
	}
	if _, exists := byTitleSocial["Listened"]; exists {
		t.Error("already listened friend like must be excluded from social candidates")
	}
	if _, exists := byTitleSocial["Disliked"]; exists {
		t.Error("disliked track must be excluded from social candidates")
	}
	if _, exists := byTitleSocial["Stranger"]; exists {
		t.Error("track from zero-similarity user must be excluded")
	}
	if byTitleSocial["Target A"].provider != domain.RecoProviderSocial {
		t.Errorf("social provider = %q, want social", byTitleSocial["Target A"].provider)
	}
	if byTitleSocial["Target A"].score <= 0 {
		t.Errorf("social score = %v, want positive similarity", byTitleSocial["Target A"].score)
	}

	cooccurrence := buildCooccurrence(data, profile, ci)
	byTitleCo := make(map[string]candidate)
	for _, cand := range cooccurrence {
		byTitleCo[cand.title] = cand
	}
	if _, exists := byTitleCo["Co Bad"]; exists {
		t.Error("disliked co-occurrence candidate was not filtered")
	}
	if got := byTitleCo["Co One"].score; got != 1 {
		// Both playlists share the same favorite -> one distinct referencing
		// favorite track, not a duplicate count.
		t.Errorf("Co One score = %v, want 1 distinct favorite reference", got)
	}
	if got := byTitleCo["Co Two"].score; got != 1 {
		t.Errorf("Co Two score = %v, want 1", got)
	}
	if byTitleCo["Co One"].provider != domain.RecoProviderCooccurrence {
		t.Errorf("co-occurrence provider = %q, want cooccurrence", byTitleCo["Co One"].provider)
	}
}

func TestCooccurrenceCountsDistinctFavorites(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	current := testUser("10000000-0000-7000-8000-000000000050")
	fav1 := deterministicID("co-fav1")
	fav2 := deterministicID("co-fav2")
	target := deterministicID("co-target")
	data := Dataset{
		UserID: current,
		Now:    now,
		Tracks: []TrackRecord{
			testTrack(fav1, "Fav 1", "Fav 1"),
			testTrack(fav2, "Fav 2", "Fav 2"),
			testTrack(target, "Target", "Target"),
		},
		Reactions: []ReactionRecord{
			{UserID: current, TrackID: fav1, Reaction: domain.ReactionLike, UpdatedAt: now},
			{UserID: current, TrackID: fav2, Reaction: domain.ReactionLike, UpdatedAt: now},
		},
		Playlists: []PlaylistRecord{
			{ID: deterministicID("co-pl-1"), TrackIDs: []uuid.UUID{fav1, target}},
			{ID: deterministicID("co-pl-2"), TrackIDs: []uuid.UUID{fav2, target}},
		},
	}
	profile := BuildTasteProfile(data)
	ci := newCatalogIndex(data, profile)
	candidates := buildCooccurrence(data, profile, ci)
	if len(candidates) != 1 || candidates[0].title != "Target" || candidates[0].score != 2 {
		t.Fatalf("co-occurrence candidates = %+v, want Target score 2", candidates)
	}
}

func TestExplorationSecondOrderExcludesDirectTargets(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	current := testUser("10000000-0000-7000-8000-000000000060")
	root := deterministicID("exp-root")
	middle := deterministicID("exp-middle")
	direct := deterministicID("exp-direct")
	deep := deterministicID("exp-deep")
	data := Dataset{
		UserID: current,
		Now:    now,
		Tracks: []TrackRecord{
			testTrack(root, "Root", "Root"),
			testTrack(middle, "Middle", "Middle"),
			testTrack(direct, "Direct", "Direct"),
			testTrack(deep, "Deep", "Deep"),
		},
		Reactions: []ReactionRecord{
			{UserID: current, TrackID: root, Reaction: domain.ReactionLike, UpdatedAt: now},
		},
		SimilarEdges: []domain.SimilarTrackEdge{
			{SourceTrackID: root, TargetArtist: "Middle", TargetTitle: "Middle", MatchScore: 0.8, Provider: domain.RecoProviderYTRelated, FetchedAt: now},
			{SourceTrackID: root, TargetArtist: "Direct", TargetTitle: "Direct", MatchScore: 0.7, Provider: domain.RecoProviderYTRelated, FetchedAt: now},
			{SourceTrackID: middle, TargetArtist: "Direct", TargetTitle: "Direct", MatchScore: 0.6, Provider: domain.RecoProviderYTRelated, FetchedAt: now},
			{SourceTrackID: middle, TargetArtist: "Deep", TargetTitle: "Deep", MatchScore: 0.5, Provider: domain.RecoProviderDeezer, FetchedAt: now},
		},
	}
	profile := BuildTasteProfile(data)
	ci := newCatalogIndex(data, profile)
	candidates := buildExploration(data, profile, ci, now, now.Add(-14*24*time.Hour))
	if len(candidates) != 1 {
		t.Fatalf("exploration candidates = %d, want 1: %+v", len(candidates), candidates)
	}
	if candidates[0].title != "Deep" || candidates[0].provider != domain.RecoProviderDeezer {
		t.Errorf("exploration candidate = %+v, want Deep via deezer", candidates[0])
	}
	wantScore := 5.0 * 0.8 * 0.5
	if math.Abs(candidates[0].score-wantScore) > 1e-9 {
		t.Errorf("exploration score = %v, want %v", candidates[0].score, wantScore)
	}
}

func TestColdStartPopularAndDeezerChartFallback(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	current := testUser("10000000-0000-7000-8000-000000000070")
	friend := testUser("10000000-0000-7000-8000-000000000071")
	popularA := deterministicID("cold-pop-a")
	popularB := deterministicID("cold-pop-b")
	disliked := deterministicID("cold-disliked")
	recent := deterministicID("cold-recent")
	chartCanonical := deterministicID("cold-chart-canonical")
	data := Dataset{
		UserID: current,
		Now:    now,
		Tracks: []TrackRecord{
			testTrack(popularA, "Popular A", "Song A"),
			testTrack(popularB, "Popular B", "Song B"),
			testTrack(disliked, "Disliked", "Song D"),
			testTrack(recent, "Recent", "Song R"),
			testTrack(chartCanonical, "Chart Canonical", "Chart Song"),
		},
		Reactions: []ReactionRecord{
			{UserID: current, TrackID: disliked, Reaction: domain.ReactionDislike, UpdatedAt: now},
			{UserID: friend, TrackID: popularA, Reaction: domain.ReactionLike, UpdatedAt: now},
			{UserID: friend, TrackID: popularB, Reaction: domain.ReactionLike, UpdatedAt: now},
			{UserID: friend, TrackID: disliked, Reaction: domain.ReactionLike, UpdatedAt: now},
		},
		Events: []EventRecord{
			{UserID: current, TrackID: recent, EventType: domain.EventSkip, OccurredAt: now.Add(-time.Hour)},
			{UserID: friend, TrackID: popularA, EventType: domain.EventRepeat, OccurredAt: now},
			{UserID: friend, TrackID: popularB, EventType: domain.EventPlayComplete, OccurredAt: now},
			{UserID: friend, TrackID: recent, EventType: domain.EventRepeat, OccurredAt: now},
		},
	}
	profile := BuildTasteProfile(data)
	if profile.PositiveEventCount >= domain.RecoColdStartMinPositive {
		t.Fatalf("profile positive count = %d, want cold start", profile.PositiveEventCount)
	}
	plan := BuildWavePlan(data, profile, 5, 14*24*time.Hour, nil)
	if !plan.ColdStart {
		t.Fatal("plan.ColdStart = false, want true")
	}
	if len(plan.Items) != 2 {
		t.Fatalf("popular cold-start items = %d, want 2: %+v", len(plan.Items), plan.Items)
	}
	if plan.Items[0].Title != "Song A" || plan.Items[1].Title != "Song B" {
		t.Errorf("popular order = %q, %q; want Song A, Song B", plan.Items[0].Title, plan.Items[1].Title)
	}
	for _, item := range plan.Items {
		if item.SourceBucket != domain.RecoBucketColdStart || item.GraphProvider != domain.RecoProviderNone {
			t.Errorf("popular item bucket/provider = (%q,%q), want cold_start/none", item.SourceBucket, item.GraphProvider)
		}
	}

	emptyData := Dataset{UserID: current, Now: now, Tracks: []TrackRecord{testTrack(chartCanonical, "Chart Canonical", "Chart Song")}}
	emptyProfile := BuildTasteProfile(emptyData)
	chartPlan := BuildWavePlan(emptyData, emptyProfile, 5, 14*24*time.Hour, []ChartTrack{
		{ExternalID: "deezer-1", Artist: "Deezer External", Title: "Deezer Song", DurationSec: 190, CoverURL: "https://img.test/chart.jpg"},
		{ExternalID: "deezer-2", Artist: "Chart Canonical", Title: "Chart Song", DurationSec: 200, CoverURL: "https://img.test/chart2.jpg"},
	})
	if !chartPlan.ColdStart || len(chartPlan.Items) != 2 {
		t.Fatalf("chart plan = %+v, want 2 cold_start items", chartPlan)
	}
	first := chartPlan.Items[0]
	if first.SourceBucket != domain.RecoBucketColdStart || first.GraphProvider != domain.RecoProviderChart {
		t.Errorf("chart item bucket/provider = (%q,%q), want cold_start/chart", first.SourceBucket, first.GraphProvider)
	}
	if first.TrackID != nil || len(first.Sources) != 0 {
		t.Errorf("external chart item track/sources = (%v,%v), want nil/empty", first.TrackID, first.Sources)
	}
	if first.DurationSec != 190 || first.CoverURL != "https://img.test/chart.jpg" {
		t.Errorf("external chart metadata = (%d,%q)", first.DurationSec, first.CoverURL)
	}
	second := chartPlan.Items[1]
	if second.TrackID == nil || *second.TrackID != chartCanonical {
		t.Errorf("canonical chart track id = %v, want %s", second.TrackID, chartCanonical)
	}
}
