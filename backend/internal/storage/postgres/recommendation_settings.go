package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"music-player-backend/internal/domain"
)

// GetRecommendationSettings returns the singleton settings row, falling back
// to defaults when the row has not been initialized yet.
func (s *Store) GetRecommendationSettings(
	ctx context.Context,
) (domain.RecommendationSettings, error) {
	var (
		settings domain.RecommendationSettings
		username string
	)
	err := s.pool.QueryRow(ctx, `
		SELECT
			rs.graph_discovery_weight,
			rs.familiar_weight,
			rs.social_weight,
			rs.exploration_weight,
			rs.decay_lambda,
			rs.profile_horizon_days,
			rs.recent_played_hours,
			rs.familiar_unplayed_hours,
			rs.skip_window_minutes,
			rs.skip_penalty_multiplier,
			rs.cold_start_min_positive,
			rs.anti_clump_window,
			rs.updated_at,
			COALESCE(u.username, '')
		FROM recommendation_settings rs
		LEFT JOIN users u ON u.id = rs.updated_by
		WHERE rs.id = 1
	`).Scan(
		&settings.GraphDiscoveryWeight,
		&settings.FamiliarWeight,
		&settings.SocialWeight,
		&settings.ExplorationWeight,
		&settings.DecayLambda,
		&settings.ProfileHorizonDays,
		&settings.RecentPlayedHours,
		&settings.FamiliarUnplayedHours,
		&settings.SkipWindowMinutes,
		&settings.SkipPenaltyMultiplier,
		&settings.ColdStartMinPositive,
		&settings.AntiClumpWindow,
		&settings.UpdatedAt,
		&username,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.DefaultRecommendationSettings(), nil
	}
	if err != nil {
		return domain.RecommendationSettings{}, fmt.Errorf("get recommendation settings: %w", err)
	}
	settings.UpdatedAt = settings.UpdatedAt.UTC()
	settings.UpdatedByUsername = username
	return settings, nil
}

// UpdateRecommendationSettings upserts the singleton settings row.
func (s *Store) UpdateRecommendationSettings(
	ctx context.Context,
	settings domain.RecommendationSettings,
	updatedBy uuid.UUID,
	updatedAt time.Time,
) (domain.RecommendationSettings, error) {
	if err := settings.Validate(); err != nil {
		return domain.RecommendationSettings{}, err
	}
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	var actor any
	if updatedBy != uuid.Nil {
		actor = updatedBy
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO recommendation_settings (
			id,
			graph_discovery_weight,
			familiar_weight,
			social_weight,
			exploration_weight,
			decay_lambda,
			profile_horizon_days,
			recent_played_hours,
			familiar_unplayed_hours,
			skip_window_minutes,
			skip_penalty_multiplier,
			cold_start_min_positive,
			anti_clump_window,
			updated_at,
			updated_by
		)
		VALUES (1, $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
		ON CONFLICT (id) DO UPDATE SET
			graph_discovery_weight = EXCLUDED.graph_discovery_weight,
			familiar_weight = EXCLUDED.familiar_weight,
			social_weight = EXCLUDED.social_weight,
			exploration_weight = EXCLUDED.exploration_weight,
			decay_lambda = EXCLUDED.decay_lambda,
			profile_horizon_days = EXCLUDED.profile_horizon_days,
			recent_played_hours = EXCLUDED.recent_played_hours,
			familiar_unplayed_hours = EXCLUDED.familiar_unplayed_hours,
			skip_window_minutes = EXCLUDED.skip_window_minutes,
			skip_penalty_multiplier = EXCLUDED.skip_penalty_multiplier,
			cold_start_min_positive = EXCLUDED.cold_start_min_positive,
			anti_clump_window = EXCLUDED.anti_clump_window,
			updated_at = EXCLUDED.updated_at,
			updated_by = EXCLUDED.updated_by
	`,
		settings.GraphDiscoveryWeight,
		settings.FamiliarWeight,
		settings.SocialWeight,
		settings.ExplorationWeight,
		settings.DecayLambda,
		settings.ProfileHorizonDays,
		settings.RecentPlayedHours,
		settings.FamiliarUnplayedHours,
		settings.SkipWindowMinutes,
		settings.SkipPenaltyMultiplier,
		settings.ColdStartMinPositive,
		settings.AntiClumpWindow,
		updatedAt.UTC(),
		actor,
	)
	if err != nil {
		return domain.RecommendationSettings{}, fmt.Errorf("update recommendation settings: %w", err)
	}
	return s.GetRecommendationSettings(ctx)
}
