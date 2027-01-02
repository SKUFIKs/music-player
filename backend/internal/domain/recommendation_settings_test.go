package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestDefaultRecommendationSettingsValid(t *testing.T) {
	settings := DefaultRecommendationSettings()
	if settings.IsZero() {
		t.Fatal("DefaultRecommendationSettings().IsZero() = true")
	}
	if err := settings.Validate(); err != nil {
		t.Fatalf("default settings Validate() error = %v", err)
	}
	if settings.GraphDiscoveryWeight != 4 || settings.FamiliarWeight != 3 ||
		settings.SocialWeight != 2 || settings.ExplorationWeight != 1 {
		t.Errorf("default bucket weights = %+v", settings)
	}
}

func TestRecommendationSettingsValidation(t *testing.T) {
	valid := DefaultRecommendationSettings()
	tests := []struct {
		name   string
		mutate func(*RecommendationSettings)
		want   string
	}{
		{name: "negative weight", mutate: func(s *RecommendationSettings) { s.SocialWeight = -1 }, want: "social_weight"},
		{name: "weight high", mutate: func(s *RecommendationSettings) { s.FamiliarWeight = 101 }, want: "familiar_weight"},
		{
			name: "all weights zero",
			mutate: func(s *RecommendationSettings) {
				s.GraphDiscoveryWeight = 0
				s.FamiliarWeight = 0
				s.SocialWeight = 0
				s.ExplorationWeight = 0
			},
			want: "at least one",
		},
		{name: "decay low", mutate: func(s *RecommendationSettings) { s.DecayLambda = -0.01 }, want: "decay_lambda"},
		{name: "decay high", mutate: func(s *RecommendationSettings) { s.DecayLambda = 1.1 }, want: "decay_lambda"},
		{name: "horizon", mutate: func(s *RecommendationSettings) { s.ProfileHorizonDays = 0 }, want: "profile_horizon_days"},
		{name: "recent", mutate: func(s *RecommendationSettings) { s.RecentPlayedHours = 0 }, want: "recent_played_hours"},
		{name: "familiar", mutate: func(s *RecommendationSettings) { s.FamiliarUnplayedHours = 0 }, want: "familiar_unplayed_hours"},
		{name: "skip window", mutate: func(s *RecommendationSettings) { s.SkipWindowMinutes = 0 }, want: "skip_window_minutes"},
		{name: "penalty", mutate: func(s *RecommendationSettings) { s.SkipPenaltyMultiplier = 1.1 }, want: "skip_penalty_multiplier"},
		{name: "cold start", mutate: func(s *RecommendationSettings) { s.ColdStartMinPositive = -1 }, want: "cold_start_min_positive"},
		{name: "anti clump", mutate: func(s *RecommendationSettings) { s.AntiClumpWindow = 21 }, want: "anti_clump_window"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			invalid := valid
			tc.mutate(&invalid)
			err := invalid.Validate()
			if !errors.Is(err, ErrValidation) {
				t.Fatalf("Validate() error = %v, want ErrValidation", err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Validate() error = %q, want mention of %q", err, tc.want)
			}
		})
	}
}
