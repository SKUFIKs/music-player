package recommendation

import (
	"math"
	"testing"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

func testTrack(id uuid.UUID, artist, title string) TrackRecord {
	return TrackRecord{
		ID:          id,
		Artist:      artist,
		Title:       title,
		Album:       "Album",
		DurationSec: 180,
		CoverURL:    "https://img.test/" + id.String() + ".jpg",
		Sources: []domain.TrackSource{
			{Provider: domain.ProviderYTMusic, ExternalID: "yt-" + id.String()},
		},
	}
}

func testUser(uuidString string) uuid.UUID {
	return uuid.MustParse(uuidString)
}

func TestEventWeightsAndDecay(t *testing.T) {
	tests := []struct {
		eventType domain.EventType
		want      float64
	}{
		{domain.EventLike, 5},
		{domain.EventRepeat, 3},
		{domain.EventPlayComplete, 2},
		{domain.EventSkip, -2.5},
		{domain.EventDislike, -10},
	}
	for _, tc := range tests {
		if got := EventWeight(tc.eventType); got != tc.want {
			t.Errorf("EventWeight(%q) = %v, want %v", tc.eventType, got, tc.want)
		}
	}

	if got := DecayedScore(5, 0); got != 5 {
		t.Errorf("DecayedScore day 0 = %v, want 5", got)
	}
	if got := DecayedScore(-2.5, 10); math.Abs(got-(-2.5*math.Exp(-0.3))) > 1e-12 {
		t.Errorf("DecayedScore(-2.5,10) = %v, want %v", got, -2.5*math.Exp(-0.3))
	}
	if got := DecayedScore(3, -5); got != 3 {
		t.Errorf("DecayedScore negative days = %v, want 3", got)
	}
}

func TestBuildTasteProfileDecayHorizonAndAttribution(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	userID := testUser("10000000-0000-7000-8000-000000000001")
	trackA := testUser("20000000-0000-7000-8000-000000000001")
	trackB := testUser("20000000-0000-7000-8000-000000000002")
	trackC := testUser("20000000-0000-7000-8000-000000000003")
	oldTime := now.Add(-100 * 24 * time.Hour)

	data := Dataset{
		UserID: userID,
		Now:    now,
		Tracks: []TrackRecord{
			testTrack(trackA, "Artist X", "Track A"),
			testTrack(trackB, "Artist Y", "Track B"),
			testTrack(trackC, "Artist X", "Track C"),
		},
		Reactions: []ReactionRecord{
			{UserID: userID, TrackID: trackA, Reaction: domain.ReactionLike, UpdatedAt: now},
			{UserID: userID, TrackID: trackB, Reaction: domain.ReactionDislike, UpdatedAt: now},
			{UserID: userID, TrackID: trackC, Reaction: domain.ReactionLike, UpdatedAt: oldTime},
		},
		Events: []EventRecord{
			{UserID: userID, TrackID: trackA, EventType: domain.EventRepeat, OccurredAt: now.Add(-10 * 24 * time.Hour)},
			{UserID: userID, TrackID: trackA, EventType: domain.EventPlayComplete, OccurredAt: now.Add(-24 * time.Hour)},
			{UserID: userID, TrackID: trackA, EventType: domain.EventLike, OccurredAt: now},
			{UserID: userID, TrackID: trackB, EventType: domain.EventSkip, OccurredAt: now.Add(-2 * time.Hour)},
			{UserID: userID, TrackID: trackA, EventType: domain.EventRepeat, OccurredAt: oldTime},
		},
	}

	profile := BuildTasteProfile(data)

	wantA := 5 +
		3*math.Exp(-0.03*10) +
		2*math.Exp(-0.03*1)
	if math.Abs(profile.TrackScores[trackA]-wantA) > 1e-9 {
		t.Errorf("trackA score = %v, want %v (synthetic like must not double count)", profile.TrackScores[trackA], wantA)
	}
	wantB := -10 + (-2.5 * math.Exp(-0.03*(2.0/24.0)))
	if math.Abs(profile.TrackScores[trackB]-wantB) > 1e-9 {
		t.Errorf("trackB score = %v, want %v", profile.TrackScores[trackB], wantB)
	}
	if got := profile.TrackScores[trackC]; got != 0 {
		t.Errorf("trackC score = %v, want 0 (outside horizon and no synthetic event)", got)
	}
	if math.Abs(profile.ArtistScores["artist x"]-wantA) > 1e-9 {
		t.Errorf("artist X score = %v, want %v", profile.ArtistScores["artist x"], wantA)
	}
	if math.Abs(profile.ArtistScores["artist y"]-wantB) > 1e-9 {
		t.Errorf("artist Y score = %v, want %v", profile.ArtistScores["artist y"], wantB)
	}
	if profile.PositiveEventCount != 3 {
		t.Errorf("PositiveEventCount = %d, want 3", profile.PositiveEventCount)
	}
	if _, ok := profile.DislikedTrackIDs[trackB]; !ok {
		t.Error("disliked track B missing from DislikedTrackIDs")
	}
	if _, ok := profile.LikedTrackIDs[trackC]; !ok {
		t.Error("old liked track C should remain in LikedTrackIDs")
	}
	if _, ok := profile.FavoriteTrackIDs[trackA]; !ok {
		t.Error("track A should be favorite")
	}
	if _, ok := profile.FavoriteTrackIDs[trackC]; !ok {
		t.Error("old liked track C should still be favorite")
	}
	if _, ok := profile.FavoriteTrackIDs[trackB]; ok {
		t.Error("disliked track B must not be favorite")
	}
	for _, recent := range []uuid.UUID{trackA, trackB} {
		if _, ok := profile.RecentPlayedTrackIDs[recent]; !ok {
			t.Errorf("track %s should be recent (within 48h)", recent)
		}
	}
}

func TestBuildTasteProfileSessionSkipPenalty(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	userID := testUser("10000000-0000-7000-8000-000000000002")
	var tracks []TrackRecord
	trackIDs := make([]uuid.UUID, 0, 8)
	artists := []string{"X", "Y", "Z", "W", "V", "U", "T", "S"}
	for i, artist := range artists {
		id := testUser(uuid.NewSHA1(uuid.NameSpaceOID, []byte(artist+"-session")).String())
		_ = i
		tracks = append(tracks, testTrack(id, "Artist "+artist, "Track "+artist))
		trackIDs = append(trackIDs, id)
	}
	events := []EventRecord{
		{UserID: userID, TrackID: trackIDs[0], EventType: domain.EventSkip, OccurredAt: now.Add(-10 * time.Minute)},
		{UserID: userID, TrackID: trackIDs[1], EventType: domain.EventSkip, OccurredAt: now.Add(-9 * time.Minute)},
		{UserID: userID, TrackID: trackIDs[4], EventType: domain.EventPlayComplete, OccurredAt: now.Add(-8*time.Minute - 30*time.Second)},
		// Z has a skip followed by playback, so no consecutive pair.
		{UserID: userID, TrackID: trackIDs[2], EventType: domain.EventSkip, OccurredAt: now.Add(-8 * time.Minute)},
		{UserID: userID, TrackID: trackIDs[2], EventType: domain.EventPlayComplete, OccurredAt: now.Add(-7 * time.Minute)},
		{UserID: userID, TrackID: trackIDs[2], EventType: domain.EventSkip, OccurredAt: now.Add(-6 * time.Minute)},
		// W's two skips happened outside the 15-minute window.
		{UserID: userID, TrackID: trackIDs[3], EventType: domain.EventSkip, OccurredAt: now.Add(-20 * time.Minute)},
		{UserID: userID, TrackID: trackIDs[3], EventType: domain.EventSkip, OccurredAt: now.Add(-19 * time.Minute)},
	}
	data := Dataset{UserID: userID, Now: now, Tracks: tracks, Events: events}
	profile := BuildTasteProfile(data)

	for _, artist := range []string{"artist x", "artist y"} {
		if _, ok := profile.PenalizedArtists[artist]; !ok {
			t.Errorf("artist %q should be penalized", artist)
		}
	}
	for _, artist := range []string{"artist z", "artist w"} {
		if _, ok := profile.PenalizedArtists[artist]; ok {
			t.Errorf("artist %q must not be penalized", artist)
		}
	}
}

func TestQuotasForLimit(t *testing.T) {
	tests := []struct {
		limit int
		want  []int
	}{
		{limit: 20, want: []int{8, 6, 4, 2}},
		{limit: 10, want: []int{4, 3, 2, 1}},
		{limit: 7, want: []int{3, 2, 1, 1}},
		{limit: 3, want: []int{1, 1, 1, 0}},
		{limit: 1, want: []int{1, 0, 0, 0}},
		{limit: 0, want: []int{0, 0, 0, 0}},
	}
	for _, tc := range tests {
		quotas := QuotasForLimit(tc.limit)
		if len(quotas) != 4 {
			t.Fatalf("QuotasForLimit(%d) len = %d, want 4", tc.limit, len(quotas))
		}
		sum := 0
		for i, quota := range quotas {
			if quota.Bucket != recoBucketOrder[i] {
				t.Errorf("QuotasForLimit(%d)[%d].Bucket = %q, want %q", tc.limit, i, quota.Bucket, recoBucketOrder[i])
			}
			if quota.Limit != tc.want[i] {
				t.Errorf("QuotasForLimit(%d)[%d] = %d, want %d", tc.limit, i, quota.Limit, tc.want[i])
			}
			sum += quota.Limit
		}
		if sum != tc.limit {
			t.Errorf("QuotasForLimit(%d) sum = %d, want %d", tc.limit, sum, tc.limit)
		}
	}
}

func TestJaccardAndSocialSimilarity(t *testing.T) {
	asSet := func(values ...string) map[string]struct{} {
		out := make(map[string]struct{}, len(values))
		for _, value := range values {
			out[value] = struct{}{}
		}
		return out
	}
	if got := JaccardSimilarity(nil, nil); got != 0 {
		t.Errorf("empty Jaccard = %v, want 0", got)
	}
	if got := JaccardSimilarity(asSet("a", "b"), asSet("b", "c")); math.Abs(got-1.0/3.0) > 1e-12 {
		t.Errorf("Jaccard = %v, want 1/3", got)
	}
	if got := JaccardSimilarity(asSet("a"), asSet("a")); got != 1 {
		t.Errorf("identical Jaccard = %v, want 1", got)
	}

	like1 := testUser("20000000-0000-7000-8000-000000000011")
	like2 := testUser("20000000-0000-7000-8000-000000000012")
	like3 := testUser("20000000-0000-7000-8000-000000000013")
	current := TasteProfile{
		LikedTrackIDs: map[uuid.UUID]struct{}{like1: {}, like2: {}},
		ArtistScores: map[string]float64{
			"x": 10, "y": 5, "z": 1,
		},
	}
	other := TasteProfile{
		LikedTrackIDs: map[uuid.UUID]struct{}{like2: {}, like3: {}},
		ArtistScores: map[string]float64{
			"x": 8, "w": 7, "y": 1,
		},
	}
	want := ((1.0 / 3.0) + 0.5) / 2
	if got := SocialSimilarity(current, other); math.Abs(got-want) > 1e-12 {
		t.Errorf("SocialSimilarity = %v, want %v", got, want)
	}
	if got := SocialSimilarity(TasteProfile{}, TasteProfile{}); got != 0 {
		t.Errorf("empty SocialSimilarity = %v, want 0", got)
	}
}

func TestTopArtistsOrdering(t *testing.T) {
	profile := TasteProfile{ArtistScores: map[string]float64{
		"b": 2, "a": 2, "c": 5, "negative": -1, "zero": 0,
	}}
	got := TopArtists(profile, 2)
	want := []string{"c", "a"}
	if len(got) != len(want) {
		t.Fatalf("TopArtists len = %d, want %d (%v)", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("TopArtists[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}
