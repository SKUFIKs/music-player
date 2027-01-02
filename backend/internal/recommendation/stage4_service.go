package recommendation

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

// GenerateSessionWave builds one Stage 4 wave for a live session and persists
// its impressions.
func (s *Service) GenerateSessionWave(
	ctx context.Context,
	userID uuid.UUID,
	sessionID string,
	limit int,
) (domain.RecommendationWave, error) {
	if userID == uuid.Nil {
		return domain.RecommendationWave{}, fmt.Errorf("%w: user id is required", domain.ErrValidation)
	}
	if err := domain.ValidateWaveLimit(limit); err != nil {
		return domain.RecommendationWave{}, err
	}
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		sessionID = uuid.NewString()
	}
	if len(sessionID) > 128 {
		return domain.RecommendationWave{}, fmt.Errorf("%w: session_id must not exceed 128 characters", domain.ErrValidation)
	}

	startedAt := time.Now()
	defer func() {
		s.metrics.ObserveWaveGeneration(time.Since(startedAt))
	}()

	now := s.now().UTC()
	data, err := s.repo.LoadDataset(ctx, userID, now)
	if err != nil {
		return domain.RecommendationWave{}, err
	}
	data.UserID = userID
	data.Now = now

	if s.enricher != nil {
		if enrichErr := s.enricher.Enrich(ctx, data); enrichErr != nil {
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

	profile := BuildStage4TasteProfile(data, userID, now, s.stage4.ProfileConfig)
	if err := s.saveStage4Profile(ctx, userID, profile); err != nil {
		s.logger.Warn("taste profile persistence skipped")
	}

	s.sessions.GetOrCreate(userID, sessionID)
	snapshot := s.sessions.Snapshot(userID, sessionID)
	pool := s.generator.GenerateWithLimit(data, profile, snapshot, now, limit)
	coldStart := profile.PositiveEventCount == 0 && len(profile.RecentSeeds) == 0

	ranked := s.ranker.Rank(pool, profile, snapshot, limit, now)
	if len(ranked) == 0 && s.chartProvider != nil {
		chartTracks, chartErr := s.chartProvider.ChartTracks(ctx)
		if chartErr != nil {
			s.logger.Warn("recommendation chart fallback skipped")
		} else if len(chartTracks) > 0 {
			chartPool := s.generator.ChartCandidates(data, profile, chartTracks)
			ranked = s.ranker.Rank(chartPool, profile, snapshot, limit, now)
			coldStart = true
		}
	}

	batchID, err := uuid.NewV7()
	if err != nil {
		return domain.RecommendationWave{}, err
	}
	wave := domain.RecommendationWave{
		BatchID:   batchID,
		SessionID: sessionID,
		ColdStart: coldStart,
		Items:     make([]domain.RecommendationItem, 0, len(ranked)),
	}
	impressions := make([]domain.RecommendationImpression, 0, len(ranked))
	servedKeys := make([]string, 0, len(ranked))
	recommendationIDs := make([]uuid.UUID, 0, len(ranked))
	seedsByRecommendation := make(map[uuid.UUID][]uuid.UUID)
	seedsByTrack := make(map[uuid.UUID][]uuid.UUID)

	for i, planned := range ranked {
		recommendationID, idErr := uuid.NewV7()
		if idErr != nil {
			return domain.RecommendationWave{}, idErr
		}
		var trackID *uuid.UUID
		if planned.trackID != nil {
			id := *planned.trackID
			trackID = &id
		}
		bucket := planned.bucket
		if coldStart {
			bucket = domain.RecoBucketColdStart
		}
		provider := planned.provider
		if provider == "" {
			provider = domain.RecoProviderNone
		}
		sources := copySources(planned.sources)
		wave.Items = append(wave.Items, domain.RecommendationItem{
			RecommendationID: recommendationID,
			TrackID:          trackID,
			Artist:           planned.artist,
			Title:            planned.title,
			DurationSec:      planned.durationSec,
			CoverURL:         planned.coverURL,
			SourceBucket:     bucket,
			GraphProvider:    provider,
			Sources:          sources,
			PredictedScore:   planned.score,
		})
		impressions = append(impressions, domain.RecommendationImpression{
			ID:             recommendationID,
			BatchID:        batchID,
			UserID:         userID,
			TrackID:        trackID,
			Artist:         planned.artist,
			Title:          planned.title,
			SourceBucket:   bucket,
			GraphProvider:  provider,
			RankPosition:   i + 1,
			PredictedScore: planned.score,
			ShownAt:        now,
		})
		servedKeys = append(servedKeys, candidatePoolKey(planned))
		recommendationIDs = append(recommendationIDs, recommendationID)
		if len(planned.seedIDs) > 0 {
			seedsByRecommendation[recommendationID] = append(
				[]uuid.UUID(nil),
				planned.seedIDs...,
			)
			if trackID != nil {
				seedsByTrack[*trackID] = mergeSeedIDs(
					seedsByTrack[*trackID],
					planned.seedIDs...,
				)
			}
		}
	}

	if len(impressions) > 0 {
		if err := s.repo.SaveImpressions(ctx, impressions); err != nil {
			return domain.RecommendationWave{}, err
		}
	}
	if len(servedKeys) > 0 {
		s.sessions.AddServed(userID, sessionID, servedKeys, recommendationIDs)
	}
	if len(seedsByRecommendation) > 0 || len(seedsByTrack) > 0 {
		s.sessions.AddServedSeeds(
			userID,
			sessionID,
			seedsByRecommendation,
			seedsByTrack,
		)
	}

	s.metrics.RecordWaveRequest(coldStart)
	type servedKey struct {
		bucket   string
		provider string
	}
	servedCounts := make(map[servedKey]int)
	for _, item := range wave.Items {
		servedCounts[servedKey{
			bucket:   string(item.SourceBucket),
			provider: string(item.GraphProvider),
		}]++
	}
	for key, count := range servedCounts {
		s.metrics.AddRecoItemsServed(key.bucket, key.provider, count)
	}
	return wave, nil
}

// HandleSessionEvents updates live session penalties/boosts.
func (s *Service) HandleSessionEvents(
	ctx context.Context,
	userID uuid.UUID,
	sessionID string,
	events []domain.ListeningEventInput,
) error {
	if s == nil || s.sessions == nil || len(events) == 0 {
		return nil
	}
	trackIDs := make([]uuid.UUID, 0, len(events))
	seen := make(map[uuid.UUID]struct{})
	for _, event := range events {
		if event.TrackID == uuid.Nil {
			continue
		}
		if _, exists := seen[event.TrackID]; exists {
			continue
		}
		seen[event.TrackID] = struct{}{}
		trackIDs = append(trackIDs, event.TrackID)
	}
	tracksByID, err := s.loadTracksForSession(ctx, userID, trackIDs)
	if err != nil {
		return err
	}
	s.sessions.RecordEvents(userID, sessionID, events, tracksByID)
	return nil
}

// HandleSessionReaction applies a live like boost using recommendation
// attribution when no explicit session_id is present.
func (s *Service) HandleSessionReaction(
	ctx context.Context,
	userID, trackID uuid.UUID,
	recommendationID *uuid.UUID,
	reaction domain.Reaction,
) error {
	if s == nil || s.sessions == nil || reaction != domain.ReactionLike {
		return nil
	}
	tracksByID, err := s.loadTracksForSession(ctx, userID, []uuid.UUID{trackID})
	if err != nil {
		return err
	}
	track, hasTrack := tracksByID[trackID]
	s.sessions.RecordReaction(userID, trackID, recommendationID, reaction, track, hasTrack)
	return nil
}

func (s *Service) loadTracksForSession(
	ctx context.Context,
	userID uuid.UUID,
	trackIDs []uuid.UUID,
) (map[uuid.UUID]TrackRecord, error) {
	out := make(map[uuid.UUID]TrackRecord, len(trackIDs))
	if len(trackIDs) == 0 {
		return out, nil
	}
	if loader, ok := s.repo.(SessionTrackLoader); ok {
		tracks, err := loader.LoadTracksByIDs(ctx, trackIDs)
		if err != nil {
			return nil, err
		}
		for _, track := range tracks {
			out[track.ID] = track
		}
		return out, nil
	}
	data, err := s.repo.LoadDataset(ctx, userID, s.now().UTC())
	if err != nil {
		return nil, err
	}
	for _, track := range data.Tracks {
		out[track.ID] = track
	}
	return out, nil
}

func (s *Service) saveStage4Profile(
	ctx context.Context,
	userID uuid.UUID,
	profile Stage4TasteProfile,
) error {
	store, ok := s.repo.(ProfileRepository)
	if !ok {
		return nil
	}
	return store.SaveUserProfile(
		ctx,
		userID,
		profile.TopGenres,
		profile.TopArtists,
		profile.RecentSeeds,
		profile.Now,
	)
}

// RefreshUserProfile recalculates and persists one user's Stage 4 profile.
func (s *Service) RefreshUserProfile(
	ctx context.Context,
	userID uuid.UUID,
	now time.Time,
) (Stage4TasteProfile, error) {
	if now.IsZero() {
		now = s.now().UTC()
	}
	data, err := s.repo.LoadDataset(ctx, userID, now)
	if err != nil {
		return Stage4TasteProfile{}, err
	}
	data.UserID = userID
	data.Now = now
	profile := BuildStage4TasteProfile(data, userID, now, s.stage4.ProfileConfig)
	if err := s.saveStage4Profile(ctx, userID, profile); err != nil {
		return Stage4TasteProfile{}, err
	}
	return profile, nil
}

// RefreshAllProfiles recalculates every user's profile.
func (s *Service) RefreshAllProfiles(ctx context.Context, now time.Time) error {
	directory, ok := s.repo.(ProfileDirectory)
	if !ok {
		return nil
	}
	userIDs, err := directory.ListUserIDs(ctx)
	if err != nil {
		return err
	}
	sort.Slice(userIDs, func(i, j int) bool {
		return userIDs[i].String() < userIDs[j].String()
	})
	var firstErr error
	for _, userID := range userIDs {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if _, refreshErr := s.RefreshUserProfile(ctx, userID, now); refreshErr != nil {
			s.logger.Warn("taste profile refresh skipped", "user_id", userID.String())
			if firstErr == nil {
				firstErr = refreshErr
			}
		}
	}
	return firstErr
}

// RunProfileWorker runs a periodic full profile recalculation.
func (s *Service) RunProfileWorker(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = time.Hour
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			if err := s.RefreshAllProfiles(ctx, now.UTC()); err != nil && ctx.Err() == nil {
				s.logger.Warn("periodic taste profile refresh failed")
			}
		}
	}
}
