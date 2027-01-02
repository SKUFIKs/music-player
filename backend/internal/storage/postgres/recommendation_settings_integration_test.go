package postgres

import (
	"errors"
	"testing"
	"time"

	"music-player-backend/internal/domain"
)

func TestIntegrationRecommendationSettings(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	adminID := adminInsertUser(t, ctx, db, "settings-admin", domain.RoleAdmin, now.Add(-24*time.Hour))

	initial, err := db.store.GetRecommendationSettings(ctx)
	if err != nil {
		t.Fatalf("GetRecommendationSettings() error = %v", err)
	}
	defaults := domain.DefaultRecommendationSettings()
	if initial.GraphDiscoveryWeight != defaults.GraphDiscoveryWeight ||
		initial.FamiliarWeight != defaults.FamiliarWeight ||
		initial.SocialWeight != defaults.SocialWeight ||
		initial.ExplorationWeight != defaults.ExplorationWeight ||
		initial.DecayLambda != defaults.DecayLambda ||
		initial.ProfileHorizonDays != defaults.ProfileHorizonDays ||
		initial.RecentPlayedHours != defaults.RecentPlayedHours ||
		initial.FamiliarUnplayedHours != defaults.FamiliarUnplayedHours ||
		initial.SkipWindowMinutes != defaults.SkipWindowMinutes ||
		initial.SkipPenaltyMultiplier != defaults.SkipPenaltyMultiplier ||
		initial.ColdStartMinPositive != defaults.ColdStartMinPositive ||
		initial.AntiClumpWindow != defaults.AntiClumpWindow {
		t.Errorf("initial settings = %+v, want defaults %+v", initial, defaults)
	}

	updated := defaults
	updated.GraphDiscoveryWeight = 5
	updated.FamiliarWeight = 4
	updated.DecayLambda = 0.04
	updated.ProfileHorizonDays = 60
	updated.SkipPenaltyMultiplier = 0.35
	updated.AntiClumpWindow = 3
	saved, err := db.store.UpdateRecommendationSettings(ctx, updated, adminID, now)
	if err != nil {
		t.Fatalf("UpdateRecommendationSettings() error = %v", err)
	}
	if saved.GraphDiscoveryWeight != 5 || saved.FamiliarWeight != 4 ||
		saved.DecayLambda != 0.04 || saved.ProfileHorizonDays != 60 ||
		saved.SkipPenaltyMultiplier != 0.35 || saved.AntiClumpWindow != 3 ||
		saved.UpdatedByUsername != "settings-admin" || !saved.UpdatedAt.Equal(now) {
		t.Errorf("saved settings = %+v", saved)
	}

	reloaded, err := db.store.GetRecommendationSettings(ctx)
	if err != nil {
		t.Fatalf("reloaded GetRecommendationSettings() error = %v", err)
	}
	if reloaded != saved {
		t.Errorf("reloaded settings = %+v, want %+v", reloaded, saved)
	}

	invalid := defaults
	invalid.GraphDiscoveryWeight = 0
	invalid.FamiliarWeight = 0
	invalid.SocialWeight = 0
	invalid.ExplorationWeight = 0
	if _, err := db.store.UpdateRecommendationSettings(ctx, invalid, adminID, now); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("invalid UpdateRecommendationSettings() error = %v, want ErrValidation", err)
	}
}
