package recommendation

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

// ServiceConfig wires the wave service. Zero values select safe defaults:
// current UTC time, 14-day cache TTL, noop metrics, and Deezer disabled unless
// DeezerEnabled is set (matching config.RecoDeezerEnabled).
type ServiceConfig struct {
	Metrics          Metrics
	Logger           *slog.Logger
	Now              func() time.Time
	CacheTTL         time.Duration
	DeezerEnabled    bool
	ExternalAPIProxy string
	DeezerBaseURL    string
	DeezerHTTPClient *http.Client
	Enricher         GraphEnricher
	ChartProvider    ChartProvider
	Stage4           Stage4Config
	SessionStore     *SessionStore
}

// Service generates waves, persists their impressions, ingests related graph
// edges, and exposes recommendation quality stats.
type Service struct {
	repo          Repository
	metrics       Metrics
	logger        *slog.Logger
	now           func() time.Time
	cacheTTL      time.Duration
	engine        *Engine
	enricher      GraphEnricher
	chartProvider ChartProvider
	stage4        Stage4Config
	sessions      *SessionStore
	generator     *CandidateGenerator
	ranker        *TrackRanker
}

// NewService creates the recommendation service. When DeezerEnabled is true
// and Enricher/ChartProvider are not supplied, a rate-limited Deezer client
// backed by repo caches is constructed using ExternalAPIProxy.
func NewService(repo Repository, cfg ServiceConfig) (*Service, error) {
	if repo == nil {
		return nil, errors.New("recommendation repository is required")
	}
	metrics := cfg.Metrics
	if metrics == nil {
		metrics = noopMetrics{}
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	clock := cfg.Now
	if clock == nil {
		clock = time.Now
	}
	cacheTTL := cfg.CacheTTL
	if cacheTTL <= 0 {
		cacheTTL = domain.DefaultRecoCacheTTLDays * 24 * time.Hour
	}
	stage4Config := cfg.Stage4.withDefaults()
	sessions := cfg.SessionStore
	if sessions == nil {
		sessions = NewSessionStore(stage4Config.SessionTTL)
	}
	if cfg.Now != nil {
		sessions.SetClock(cfg.Now)
	}

	enricher := cfg.Enricher
	chartProvider := cfg.ChartProvider
	if cfg.DeezerEnabled {
		var client *DeezerClient
		if enricher == nil || chartProvider == nil {
			var err error
			client, err = NewDeezerClient(DeezerClientConfig{
				BaseURL:    cfg.DeezerBaseURL,
				ProxyURL:   cfg.ExternalAPIProxy,
				HTTPClient: cfg.DeezerHTTPClient,
				Metrics:    metrics,
			})
			if err != nil {
				return nil, err
			}
		}
		if enricher == nil && client != nil {
			deezerEnricher := NewDeezerEnricher(client, repo, metrics, logger)
			enricherTTL := cacheTTL
			if stage4Config.GraphTTL > 0 && stage4Config.GraphTTL < enricherTTL {
				enricherTTL = stage4Config.GraphTTL
			}
			deezerEnricher.SetCacheTTL(enricherTTL)
			enricher = deezerEnricher
		}
		if chartProvider == nil && client != nil {
			chartProvider = client
		}
	}

	return &Service{
		repo:          repo,
		metrics:       metrics,
		logger:        logger,
		now:           clock,
		cacheTTL:      cacheTTL,
		engine:        NewEngine(),
		enricher:      enricher,
		chartProvider: chartProvider,
		stage4:        stage4Config,
		sessions:      sessions,
		generator:     NewCandidateGenerator(stage4Config),
		ranker:        NewTrackRanker(stage4Config),
	}, nil
}

// GenerateWave builds and persists one recommendation wave. Every served item
// receives its own UUIDv7 recommendation id and is stored as an impression
// before the wave is returned.
func (s *Service) GenerateWave(
	ctx context.Context,
	userID uuid.UUID,
	limit int,
) (domain.RecommendationWave, error) {
	if userID == uuid.Nil {
		return domain.RecommendationWave{}, fmt.Errorf("%w: user id is required", domain.ErrValidation)
	}
	if err := domain.ValidateWaveLimit(limit); err != nil {
		return domain.RecommendationWave{}, err
	}

	startedAt := time.Now()
	defer func() {
		s.metrics.ObserveWaveGeneration(time.Since(startedAt))
	}()

	now := s.now().UTC()
	settings, err := s.repo.GetRecommendationSettings(ctx)
	if err != nil {
		return domain.RecommendationWave{}, err
	}
	settings = effectiveRecoSettings(settings)
	data, err := s.repo.LoadDataset(ctx, userID, now)
	if err != nil {
		return domain.RecommendationWave{}, err
	}
	data.UserID = userID
	data.Now = now

	if s.enricher != nil {
		if enrichErr := s.enricher.Enrich(ctx, data); enrichErr != nil {
			// Enrichment is best-effort and logs no request details.
			s.logger.Warn("recommendation graph enrichment skipped")
		} else {
			reloaded, loadErr := s.repo.LoadDataset(ctx, userID, now)
			if loadErr != nil {
				return domain.RecommendationWave{}, loadErr
			}
			reloaded.UserID = userID
			reloaded.Now = now
			data = reloaded
		}
	}

	profile := BuildTasteProfileWithSettings(data, settings)
	plan := s.engine.BuildWithSettings(data, profile, limit, s.cacheTTL, nil, settings)
	if plan.ColdStart && len(plan.Items) == 0 && s.chartProvider != nil {
		chartTracks, chartErr := s.chartProvider.ChartTracks(ctx)
		if chartErr != nil {
			s.logger.Warn("recommendation chart fallback skipped")
		} else if len(chartTracks) > 0 {
			plan = s.engine.BuildWithSettings(
				data,
				profile,
				limit,
				s.cacheTTL,
				chartTracks,
				settings,
			)
		}
	}

	batchID, err := uuid.NewV7()
	if err != nil {
		return domain.RecommendationWave{}, err
	}
	wave := domain.RecommendationWave{
		BatchID:   batchID,
		ColdStart: plan.ColdStart,
		Items:     make([]domain.RecommendationItem, 0, len(plan.Items)),
	}
	impressions := make([]domain.RecommendationImpression, 0, len(plan.Items))

	for i, planned := range plan.Items {
		recommendationID, idErr := uuid.NewV7()
		if idErr != nil {
			return domain.RecommendationWave{}, idErr
		}
		var trackID *uuid.UUID
		if planned.TrackID != nil {
			id := *planned.TrackID
			trackID = &id
		}
		sources := copySources(planned.Sources)
		wave.Items = append(wave.Items, domain.RecommendationItem{
			RecommendationID: recommendationID,
			TrackID:          trackID,
			Artist:           planned.Artist,
			Title:            planned.Title,
			DurationSec:      planned.DurationSec,
			CoverURL:         planned.CoverURL,
			SourceBucket:     planned.SourceBucket,
			GraphProvider:    planned.GraphProvider,
			Sources:          sources,
			PredictedScore:   planned.Score,
		})
		impressions = append(impressions, domain.RecommendationImpression{
			ID:             recommendationID,
			BatchID:        batchID,
			UserID:         userID,
			TrackID:        trackID,
			Artist:         planned.Artist,
			Title:          planned.Title,
			SourceBucket:   planned.SourceBucket,
			GraphProvider:  planned.GraphProvider,
			RankPosition:   i + 1,
			PredictedScore: planned.Score,
			ShownAt:        now,
		})
	}

	if len(impressions) > 0 {
		if err := s.repo.SaveImpressions(ctx, impressions); err != nil {
			return domain.RecommendationWave{}, err
		}
	}

	s.metrics.RecordWaveRequest(plan.ColdStart)
	type servedKey struct {
		bucket   string
		provider string
	}
	servedOrder := make([]servedKey, 0)
	servedCounts := make(map[servedKey]int)
	for _, item := range wave.Items {
		key := servedKey{bucket: string(item.SourceBucket), provider: string(item.GraphProvider)}
		if _, exists := servedCounts[key]; !exists {
			servedOrder = append(servedOrder, key)
		}
		servedCounts[key]++
	}
	for _, key := range servedOrder {
		s.metrics.AddRecoItemsServed(key.bucket, key.provider, servedCounts[key])
	}
	return wave, nil
}

// IngestRelated validates and upserts crowd-sourced related tracks.
func (s *Service) IngestRelated(
	ctx context.Context,
	sourceTrackID uuid.UUID,
	provider domain.RecoProvider,
	items []domain.RelatedTrackInput,
) (int, error) {
	if sourceTrackID == uuid.Nil {
		return 0, fmt.Errorf("%w: track id is required", domain.ErrValidation)
	}
	normalized := make([]domain.RelatedTrackInput, 0, len(items))
	for _, item := range items {
		normalized = append(normalized, domain.RelatedTrackInput{
			ExternalID:  strings.TrimSpace(item.ExternalID),
			Artist:      strings.TrimSpace(item.Artist),
			Title:       strings.TrimSpace(item.Title),
			DurationSec: item.DurationSec,
			CoverURL:    strings.TrimSpace(item.CoverURL),
		})
	}
	input := domain.IngestRelatedInput{Provider: provider, Items: normalized}
	if err := input.Validate(); err != nil {
		return 0, err
	}

	exists, err := s.repo.TrackExists(ctx, sourceTrackID)
	if err != nil {
		return 0, err
	}
	if !exists {
		return 0, domain.ErrTrackNotFound
	}
	count, err := s.repo.UpsertRelatedTracks(ctx, sourceTrackID, provider, normalized, s.now().UTC())
	if err != nil {
		return 0, err
	}
	s.metrics.AddRecoRelatedIngested(string(provider), count)
	return count, nil
}

// Stats returns grouped recommendation quality statistics for the last days.
func (s *Service) Stats(ctx context.Context, days int) (domain.RecoStats, error) {
	if err := domain.ValidateRecoStatsDays(days); err != nil {
		return domain.RecoStats{}, err
	}
	return s.repo.RecommendationStats(ctx, days, s.now().UTC())
}

// Settings returns the persisted runtime recommendation settings, or defaults
// when the repository has not populated a row yet.
func (s *Service) Settings(ctx context.Context) (domain.RecommendationSettings, error) {
	settings, err := s.repo.GetRecommendationSettings(ctx)
	if err != nil {
		return domain.RecommendationSettings{}, err
	}
	if settings.IsZero() {
		return domain.DefaultRecommendationSettings(), nil
	}
	return settings, nil
}

// UpdateSettings validates and persists runtime recommendation settings.
func (s *Service) UpdateSettings(
	ctx context.Context,
	settings domain.RecommendationSettings,
	updatedBy uuid.UUID,
) (domain.RecommendationSettings, error) {
	if err := settings.Validate(); err != nil {
		return domain.RecommendationSettings{}, err
	}
	updated, err := s.repo.UpdateRecommendationSettings(
		ctx,
		settings,
		updatedBy,
		s.now().UTC(),
	)
	if err != nil {
		return domain.RecommendationSettings{}, err
	}
	if updated.IsZero() {
		updated = settings
	}
	return updated, nil
}
