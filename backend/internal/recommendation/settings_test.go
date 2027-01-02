package recommendation

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

func TestQuotasForSettings(t *testing.T) {
	settings := domain.DefaultRecommendationSettings()
	settings.GraphDiscoveryWeight = 1
	settings.FamiliarWeight = 1
	settings.SocialWeight = 1
	settings.ExplorationWeight = 1
	quotas := quotasForLimitWithSettings(20, settings)
	if len(quotas) != 4 {
		t.Fatalf("quotas length = %d, want 4", len(quotas))
	}
	for i, quota := range quotas {
		if quota.Bucket != recoBucketOrder[i] || quota.Limit != 5 {
			t.Errorf("quotas[%d] = %+v, want bucket %s limit 5", i, quota, recoBucketOrder[i])
		}
	}

	settings.GraphDiscoveryWeight = 0
	settings.FamiliarWeight = 0
	settings.SocialWeight = 0
	settings.ExplorationWeight = 1
	quotas = quotasForLimitWithSettings(7, settings)
	want := []int{0, 0, 0, 7}
	for i, quota := range quotas {
		if quota.Limit != want[i] {
			t.Errorf("single-bucket quotas[%d] = %d, want %d", i, quota.Limit, want[i])
		}
	}
}

func TestTasteProfileUsesRuntimeSettings(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	userID := testUser("10000000-0000-7000-8000-000000000101")
	trackA := testUser("20000000-0000-7000-8000-000000000101")
	trackB := testUser("20000000-0000-7000-8000-000000000102")
	trackC := testUser("20000000-0000-7000-8000-000000000103")
	data := Dataset{
		UserID: userID,
		Now:    now,
		Tracks: []TrackRecord{
			testTrack(trackA, "Artist X", "Track A"),
			testTrack(trackB, "Artist Y", "Track B"),
			testTrack(trackC, "Artist Z", "Track C"),
		},
		Reactions: []ReactionRecord{
			{
				UserID:    userID,
				TrackID:   trackA,
				Reaction:  domain.ReactionLike,
				UpdatedAt: now.Add(-10 * 24 * time.Hour),
			},
		},
		Events: []EventRecord{
			{
				UserID:     userID,
				TrackID:    trackC,
				EventType:  domain.EventPlayComplete,
				OccurredAt: now.Add(-2 * time.Hour),
			},
			{
				UserID:     userID,
				TrackID:    trackB,
				EventType:  domain.EventSkip,
				OccurredAt: now.Add(-40 * time.Minute),
			},
			{
				UserID:     userID,
				TrackID:    trackB,
				EventType:  domain.EventSkip,
				OccurredAt: now.Add(-30 * time.Minute),
			},
		},
	}

	settings := domain.DefaultRecommendationSettings()
	settings.DecayLambda = 0
	settings.RecentPlayedHours = 1
	settings.SkipWindowMinutes = 60
	profile := BuildTasteProfileWithSettings(data, settings)

	if math.Abs(profile.TrackScores[trackA]-5) > 1e-9 {
		t.Errorf("trackA score with zero decay = %v, want 5", profile.TrackScores[trackA])
	}
	if _, ok := profile.RecentPlayedTrackIDs[trackC]; ok {
		t.Error("trackC must not be recent with recent_played_hours=1")
	}
	if _, ok := profile.PenalizedArtists["artist y"]; !ok {
		t.Error("artist Y must receive a skip penalty with skip_window_minutes=60")
	}

	settings.RecentPlayedHours = 48
	settings.SkipWindowMinutes = 15
	profile = BuildTasteProfileWithSettings(data, settings)
	if _, ok := profile.RecentPlayedTrackIDs[trackC]; !ok {
		t.Error("trackC must be recent with recent_played_hours=48")
	}
	if _, ok := profile.PenalizedArtists["artist y"]; ok {
		t.Error("artist Y must not receive a skip penalty with skip_window_minutes=15")
	}

	settings.ProfileHorizonDays = 5
	profile = BuildTasteProfileWithSettings(data, settings)
	if profile.TrackScores[trackA] != 0 {
		t.Errorf("trackA score outside 5-day horizon = %v, want 0", profile.TrackScores[trackA])
	}
}

func TestAntiClumpWindowSetting(t *testing.T) {
	profile := TasteProfile{
		TrackScores:      map[uuid.UUID]float64{},
		ArtistScores:     map[string]float64{},
		PenalizedArtists: map[string]struct{}{},
	}
	items := []candidate{
		candidateForSelection("a1", "Artist A", "Track 1", domain.RecoProviderNone, 4),
		candidateForSelection("a2", "Artist A", "Track 2", domain.RecoProviderNone, 3),
		candidateForSelection("a3", "Artist A", "Track 3", domain.RecoProviderNone, 2),
		candidateForSelection("a4", "Artist A", "Track 4", domain.RecoProviderNone, 1),
	}

	strict := domain.DefaultRecommendationSettings()
	selected := selectColdStartWithSettings(items, profile, 4, strict)
	if len(selected) != 1 {
		t.Errorf("strict anti-clump selected %d, want 1", len(selected))
	}

	relaxed := strict
	relaxed.AntiClumpWindow = 0
	selected = selectColdStartWithSettings(items, profile, 4, relaxed)
	if len(selected) != 4 {
		t.Errorf("anti_clump_window=0 selected %d, want 4", len(selected))
	}

	penalized := relaxed
	penalized.SkipPenaltyMultiplier = 0.5
	penalizedProfile := profile
	penalizedProfile.PenalizedArtists = map[string]struct{}{"artist a": {}}
	selected = selectColdStartWithSettings(items, penalizedProfile, 1, penalized)
	if len(selected) != 1 || math.Abs(selected[0].score-2) > 1e-9 {
		t.Errorf("penalized selected = %+v, want score 2", selected)
	}
}

func TestServiceSettingsMethods(t *testing.T) {
	repo := &fakeRepository{}
	service, err := NewService(repo, ServiceConfig{})
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	now := time.Date(2026, 12, 25, 15, 0, 0, 0, time.FixedZone("UTC+3", 3*60*60))
	service.now = func() time.Time { return now }

	got, err := service.Settings(context.Background())
	if err != nil {
		t.Fatalf("Settings() error = %v", err)
	}
	if got != domain.DefaultRecommendationSettings() {
		t.Errorf("Settings() = %+v, want defaults", got)
	}

	stored := domain.DefaultRecommendationSettings()
	stored.DecayLambda = 0.05
	repo.settings = stored
	got, err = service.Settings(context.Background())
	if err != nil {
		t.Fatalf("Settings() stored error = %v", err)
	}
	if got != stored {
		t.Errorf("Settings() = %+v, want %+v", got, stored)
	}

	repo.settingsErr = errors.New("settings db unavailable")
	if _, err := service.Settings(context.Background()); err == nil {
		t.Fatal("Settings() expected error")
	}
	repo.settingsErr = nil

	invalid := domain.DefaultRecommendationSettings()
	invalid.DecayLambda = -1
	if _, err := service.UpdateSettings(context.Background(), invalid, uuid.Nil); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("UpdateSettings(invalid) error = %v, want ErrValidation", err)
	}
	if repo.updateSettingsCalls != 0 {
		t.Errorf("UpdateRecommendationSettings calls = %d, want 0", repo.updateSettingsCalls)
	}

	valid := domain.DefaultRecommendationSettings()
	valid.DecayLambda = 0.05
	actor := uuid.New()
	repo.updateSettingsFn = func(
		settings domain.RecommendationSettings,
		updatedBy uuid.UUID,
		updatedAt time.Time,
	) (domain.RecommendationSettings, error) {
		settings.UpdatedAt = updatedAt
		settings.UpdatedByUsername = "root"
		if updatedBy != actor {
			t.Errorf("updatedBy = %s, want %s", updatedBy, actor)
		}
		return settings, nil
	}
	updated, err := service.UpdateSettings(context.Background(), valid, actor)
	if err != nil {
		t.Fatalf("UpdateSettings() error = %v", err)
	}
	if updated.DecayLambda != 0.05 || !updated.UpdatedAt.Equal(now.UTC()) ||
		updated.UpdatedByUsername != "root" || repo.lastUpdatedBy != actor ||
		!repo.lastSettingsNow.Equal(now.UTC()) {
		t.Errorf("UpdateSettings() = %+v", updated)
	}
}
