package postgres

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"music-player-backend/internal/domain"
	"music-player-backend/internal/recommendation"
)

var _ recommendation.Repository = (*Store)(nil)

type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// LoadDataset returns the bounded snapshot needed by recommendation.Service.
func (s *Store) LoadDataset(
	ctx context.Context,
	userID uuid.UUID,
	now time.Time,
) (recommendation.Dataset, error) {
	now = now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	dataset := recommendation.Dataset{
		UserID:           userID,
		Now:              now,
		Reactions:        make([]recommendation.ReactionRecord, 0),
		Events:           make([]recommendation.EventRecord, 0),
		Tracks:           make([]recommendation.TrackRecord, 0),
		SimilarEdges:     make([]domain.SimilarTrackEdge, 0),
		Playlists:        make([]recommendation.PlaylistRecord, 0),
		ListenedTrackIDs: make(map[uuid.UUID]struct{}),
	}

	reactionRows, err := s.pool.Query(ctx, `
		SELECT user_id, track_id, reaction, updated_at
		FROM user_track_reactions
		ORDER BY updated_at ASC, user_id ASC, track_id ASC
	`)
	if err != nil {
		return recommendation.Dataset{}, fmt.Errorf("load recommendation reactions: %w", err)
	}
	for reactionRows.Next() {
		var (
			record   recommendation.ReactionRecord
			reaction int16
		)
		if err := reactionRows.Scan(&record.UserID, &record.TrackID, &reaction, &record.UpdatedAt); err != nil {
			reactionRows.Close()
			return recommendation.Dataset{}, fmt.Errorf("scan recommendation reaction: %w", err)
		}
		record.Reaction = domain.Reaction(reaction)
		dataset.Reactions = append(dataset.Reactions, record)
	}
	if err := reactionRows.Err(); err != nil {
		reactionRows.Close()
		return recommendation.Dataset{}, fmt.Errorf("iterate recommendation reactions: %w", err)
	}
	reactionRows.Close()

	eventCutoff := now.Add(-domain.RecoProfileHorizonDays * 24 * time.Hour)
	eventRows, err := s.pool.Query(ctx, `
		SELECT user_id, track_id, event_type, created_at
		FROM listening_events
		WHERE created_at >= $1 AND created_at <= $2
		ORDER BY created_at ASC, id ASC
	`, eventCutoff, now)
	if err != nil {
		return recommendation.Dataset{}, fmt.Errorf("load recommendation events: %w", err)
	}
	for eventRows.Next() {
		var (
			record    recommendation.EventRecord
			eventType string
		)
		if err := eventRows.Scan(&record.UserID, &record.TrackID, &eventType, &record.OccurredAt); err != nil {
			eventRows.Close()
			return recommendation.Dataset{}, fmt.Errorf("scan recommendation event: %w", err)
		}
		record.EventType = domain.EventType(eventType)
		dataset.Events = append(dataset.Events, record)
	}
	if err := eventRows.Err(); err != nil {
		eventRows.Close()
		return recommendation.Dataset{}, fmt.Errorf("iterate recommendation events: %w", err)
	}
	eventRows.Close()

	listenedRows, err := s.pool.Query(ctx, `
		SELECT DISTINCT track_id
		FROM listening_events
		WHERE user_id = $1
	`, userID)
	if err != nil {
		return recommendation.Dataset{}, fmt.Errorf("load listened tracks: %w", err)
	}
	for listenedRows.Next() {
		var trackID uuid.UUID
		if err := listenedRows.Scan(&trackID); err != nil {
			listenedRows.Close()
			return recommendation.Dataset{}, fmt.Errorf("scan listened track: %w", err)
		}
		dataset.ListenedTrackIDs[trackID] = struct{}{}
	}
	if err := listenedRows.Err(); err != nil {
		listenedRows.Close()
		return recommendation.Dataset{}, fmt.Errorf("iterate listened tracks: %w", err)
	}
	listenedRows.Close()

	trackRows, err := s.pool.Query(ctx, `
		SELECT id, artist, title, album, duration_sec, cover_url
		FROM tracks
		ORDER BY id ASC
	`)
	if err != nil {
		return recommendation.Dataset{}, fmt.Errorf("load recommendation tracks: %w", err)
	}
	trackIndex := make(map[uuid.UUID]int)
	for trackRows.Next() {
		var track recommendation.TrackRecord
		track.Sources = make([]domain.TrackSource, 0)
		if err := trackRows.Scan(
			&track.ID,
			&track.Artist,
			&track.Title,
			&track.Album,
			&track.DurationSec,
			&track.CoverURL,
		); err != nil {
			trackRows.Close()
			return recommendation.Dataset{}, fmt.Errorf("scan recommendation track: %w", err)
		}
		trackIndex[track.ID] = len(dataset.Tracks)
		dataset.Tracks = append(dataset.Tracks, track)
	}
	if err := trackRows.Err(); err != nil {
		trackRows.Close()
		return recommendation.Dataset{}, fmt.Errorf("iterate recommendation tracks: %w", err)
	}
	trackRows.Close()

	if len(trackIndex) > 0 {
		sourceRows, err := s.pool.Query(ctx, `
			SELECT track_id, provider, external_id
			FROM track_sources
			ORDER BY track_id ASC, provider ASC, external_id ASC, id ASC
		`)
		if err != nil {
			return recommendation.Dataset{}, fmt.Errorf("load recommendation track sources: %w", err)
		}
		for sourceRows.Next() {
			var (
				trackID    uuid.UUID
				provider   string
				externalID string
			)
			if err := sourceRows.Scan(&trackID, &provider, &externalID); err != nil {
				sourceRows.Close()
				return recommendation.Dataset{}, fmt.Errorf("scan recommendation track source: %w", err)
			}
			if idx, ok := trackIndex[trackID]; ok {
				dataset.Tracks[idx].Sources = append(dataset.Tracks[idx].Sources, domain.TrackSource{
					Provider:   domain.Provider(provider),
					ExternalID: externalID,
				})
			}
		}
		if err := sourceRows.Err(); err != nil {
			sourceRows.Close()
			return recommendation.Dataset{}, fmt.Errorf("iterate recommendation track sources: %w", err)
		}
		sourceRows.Close()
	}

	edgeRows, err := s.pool.Query(ctx, `
		SELECT source_track_id, target_artist, target_title, match_score, provider, fetched_at,
		       target_external_id, target_duration_sec, target_cover_url
		FROM similar_tracks_cache
		ORDER BY source_track_id ASC, target_artist ASC, target_title ASC, provider ASC
	`)
	if err != nil {
		return recommendation.Dataset{}, fmt.Errorf("load similar track edges: %w", err)
	}
	for edgeRows.Next() {
		var (
			edge     domain.SimilarTrackEdge
			provider string
		)
		if err := edgeRows.Scan(
			&edge.SourceTrackID,
			&edge.TargetArtist,
			&edge.TargetTitle,
			&edge.MatchScore,
			&provider,
			&edge.FetchedAt,
			&edge.TargetExternalID,
			&edge.TargetDurationSec,
			&edge.TargetCoverURL,
		); err != nil {
			edgeRows.Close()
			return recommendation.Dataset{}, fmt.Errorf("scan similar track edge: %w", err)
		}
		edge.Provider = domain.RecoProvider(provider)
		dataset.SimilarEdges = append(dataset.SimilarEdges, edge)
	}
	if err := edgeRows.Err(); err != nil {
		edgeRows.Close()
		return recommendation.Dataset{}, fmt.Errorf("iterate similar track edges: %w", err)
	}
	edgeRows.Close()

	playlistRows, err := s.pool.Query(ctx, `
		SELECT id, owner_id
		FROM playlists
		WHERE owner_id = $1 OR is_collaborative = true
		ORDER BY id ASC
	`, userID)
	if err != nil {
		return recommendation.Dataset{}, fmt.Errorf("load playlists: %w", err)
	}
	playlistIndex := make(map[uuid.UUID]int)
	for playlistRows.Next() {
		var playlist recommendation.PlaylistRecord
		playlist.TrackIDs = make([]uuid.UUID, 0)
		if err := playlistRows.Scan(&playlist.ID, &playlist.OwnerID); err != nil {
			playlistRows.Close()
			return recommendation.Dataset{}, fmt.Errorf("scan playlist: %w", err)
		}
		playlistIndex[playlist.ID] = len(dataset.Playlists)
		dataset.Playlists = append(dataset.Playlists, playlist)
	}
	if err := playlistRows.Err(); err != nil {
		playlistRows.Close()
		return recommendation.Dataset{}, fmt.Errorf("iterate playlists: %w", err)
	}
	playlistRows.Close()

	playlistTrackRows, err := s.pool.Query(ctx, `
		SELECT playlist_id, track_id
		FROM playlist_tracks
		ORDER BY playlist_id ASC, position ASC, track_id ASC
	`)
	if err != nil {
		return recommendation.Dataset{}, fmt.Errorf("load playlist tracks: %w", err)
	}
	for playlistTrackRows.Next() {
		var playlistID, trackID uuid.UUID
		if err := playlistTrackRows.Scan(&playlistID, &trackID); err != nil {
			playlistTrackRows.Close()
			return recommendation.Dataset{}, fmt.Errorf("scan playlist track: %w", err)
		}
		if idx, ok := playlistIndex[playlistID]; ok {
			dataset.Playlists[idx].TrackIDs = append(dataset.Playlists[idx].TrackIDs, trackID)
		}
	}
	if err := playlistTrackRows.Err(); err != nil {
		playlistTrackRows.Close()
		return recommendation.Dataset{}, fmt.Errorf("iterate playlist tracks: %w", err)
	}
	playlistTrackRows.Close()

	return dataset, nil
}

// SaveImpressions stores served recommendation impressions atomically.
func (s *Store) SaveImpressions(
	ctx context.Context,
	impressions []domain.RecommendationImpression,
) error {
	if len(impressions) == 0 {
		return nil
	}
	for i, impression := range impressions {
		if err := validateImpression(impression); err != nil {
			return fmt.Errorf("impression %d: %w", i, err)
		}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin recommendation impressions transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	for _, impression := range impressions {
		_, err := tx.Exec(ctx, `
			INSERT INTO recommendation_impressions (
				id, batch_id, user_id, track_id, artist, title,
				source_bucket, graph_provider, rank_position, predicted_score, shown_at
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
		`,
			impression.ID,
			impression.BatchID,
			impression.UserID,
			uuidPtrArg(impression.TrackID),
			impression.Artist,
			impression.Title,
			string(impression.SourceBucket),
			string(impression.GraphProvider),
			impression.RankPosition,
			impression.PredictedScore,
			impression.ShownAt.UTC(),
		)
		if err != nil {
			if isForeignKeyViolationOn(err, "recommendation_impressions_user_id_fkey") {
				return domain.ErrUserNotFound
			}
			if isForeignKeyViolationOn(err, "recommendation_impressions_track_id_fkey") {
				return domain.ErrTrackNotFound
			}
			return fmt.Errorf("insert recommendation impression: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit recommendation impressions transaction: %w", err)
	}
	return nil
}

func validateImpression(impression domain.RecommendationImpression) error {
	var problems []string
	if impression.ID == uuid.Nil {
		problems = append(problems, "id is required")
	}
	if impression.BatchID == uuid.Nil {
		problems = append(problems, "batch_id is required")
	}
	if impression.UserID == uuid.Nil {
		problems = append(problems, "user_id is required")
	}
	if impression.TrackID != nil && *impression.TrackID == uuid.Nil {
		problems = append(problems, "track_id must not be the nil UUID")
	}
	if strings.TrimSpace(impression.Artist) == "" {
		problems = append(problems, "artist is required")
	}
	if strings.TrimSpace(impression.Title) == "" {
		problems = append(problems, "title is required")
	}
	if !impression.SourceBucket.Valid() {
		problems = append(problems, "source_bucket is invalid")
	}
	if !impression.GraphProvider.Valid() {
		problems = append(problems, "graph_provider is invalid")
	}
	if impression.RankPosition <= 0 {
		problems = append(problems, "rank_position must be positive")
	}
	if impression.ShownAt.IsZero() {
		problems = append(problems, "shown_at is required")
	}
	if math.IsNaN(impression.PredictedScore) || math.IsInf(impression.PredictedScore, 0) {
		problems = append(problems, "predicted_score must be finite")
	}
	if len(problems) > 0 {
		return fmt.Errorf("%w: %s", domain.ErrValidation, strings.Join(problems, "; "))
	}
	return nil
}

// TrackExists reports whether a canonical track exists.
func (s *Store) TrackExists(ctx context.Context, trackID uuid.UUID) (bool, error) {
	if trackID == uuid.Nil {
		return false, fmt.Errorf("%w: track_id is required", domain.ErrValidation)
	}
	var exists bool
	if err := s.pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM tracks WHERE id = $1)
	`, trackID).Scan(&exists); err != nil {
		return false, fmt.Errorf("check track existence: %w", err)
	}
	return exists, nil
}

// UpsertRelatedTracks validates and upserts crowd-sourced yt_related edges.
func (s *Store) UpsertRelatedTracks(
	ctx context.Context,
	sourceTrackID uuid.UUID,
	provider domain.RecoProvider,
	items []domain.RelatedTrackInput,
	now time.Time,
) (int, error) {
	if sourceTrackID == uuid.Nil {
		return 0, fmt.Errorf("%w: track_id is required", domain.ErrValidation)
	}
	input := domain.IngestRelatedInput{Provider: provider, Items: items}
	if err := input.Validate(); err != nil {
		return 0, err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin related tracks transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var exists bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM tracks WHERE id = $1)
	`, sourceTrackID).Scan(&exists); err != nil {
		return 0, fmt.Errorf("check related source track: %w", err)
	}
	if !exists {
		return 0, domain.ErrTrackNotFound
	}

	for _, item := range items {
		_, err := tx.Exec(ctx, `
			INSERT INTO similar_tracks_cache (
				source_track_id, target_artist, target_title, match_score, provider, fetched_at,
				target_external_id, target_duration_sec, target_cover_url
			)
			VALUES ($1, $2, $3, 1.0, $4, $5, $6, $7, $8)
			ON CONFLICT (source_track_id, target_artist, target_title, provider)
			DO UPDATE SET
				match_score = EXCLUDED.match_score,
				fetched_at = EXCLUDED.fetched_at,
				target_external_id = EXCLUDED.target_external_id,
				target_duration_sec = EXCLUDED.target_duration_sec,
				target_cover_url = EXCLUDED.target_cover_url
		`,
			sourceTrackID,
			strings.TrimSpace(item.Artist),
			strings.TrimSpace(item.Title),
			string(provider),
			now.UTC(),
			strings.TrimSpace(item.ExternalID),
			item.DurationSec,
			strings.TrimSpace(item.CoverURL),
		)
		if err != nil {
			if isForeignKeyViolationOn(err, "similar_tracks_cache_source_track_id_fkey") {
				return 0, domain.ErrTrackNotFound
			}
			return 0, fmt.Errorf("upsert related track edge: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("commit related tracks transaction: %w", err)
	}
	return len(items), nil
}

// UpsertSimilarEdges stores graph edges produced by external providers.
func (s *Store) UpsertSimilarEdges(
	ctx context.Context,
	edges []domain.SimilarTrackEdge,
) (int, error) {
	if len(edges) == 0 {
		return 0, nil
	}
	for i, edge := range edges {
		if edge.SourceTrackID == uuid.Nil {
			return 0, fmt.Errorf("%w: edge %d source_track_id is required", domain.ErrValidation, i)
		}
		if strings.TrimSpace(edge.TargetArtist) == "" || strings.TrimSpace(edge.TargetTitle) == "" {
			return 0, fmt.Errorf("%w: edge %d target artist/title is required", domain.ErrValidation, i)
		}
		if !edge.Provider.Valid() {
			return 0, fmt.Errorf("%w: edge %d provider is invalid", domain.ErrValidation, i)
		}
		if math.IsNaN(edge.MatchScore) || math.IsInf(edge.MatchScore, 0) {
			return 0, fmt.Errorf("%w: edge %d match_score must be finite", domain.ErrValidation, i)
		}
	}

	now := time.Now().UTC()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin similar edges transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	for _, edge := range edges {
		fetchedAt := edge.FetchedAt
		if fetchedAt.IsZero() {
			fetchedAt = now
		} else {
			fetchedAt = fetchedAt.UTC()
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO similar_tracks_cache (
				source_track_id, target_artist, target_title, match_score, provider, fetched_at,
				target_external_id, target_duration_sec, target_cover_url
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			ON CONFLICT (source_track_id, target_artist, target_title, provider)
			DO UPDATE SET
				match_score = EXCLUDED.match_score,
				fetched_at = EXCLUDED.fetched_at,
				target_external_id = EXCLUDED.target_external_id,
				target_duration_sec = EXCLUDED.target_duration_sec,
				target_cover_url = EXCLUDED.target_cover_url
		`,
			edge.SourceTrackID,
			strings.TrimSpace(edge.TargetArtist),
			strings.TrimSpace(edge.TargetTitle),
			edge.MatchScore,
			string(edge.Provider),
			fetchedAt,
			strings.TrimSpace(edge.TargetExternalID),
			edge.TargetDurationSec,
			strings.TrimSpace(edge.TargetCoverURL),
		)
		if err != nil {
			if isForeignKeyViolationOn(err, "similar_tracks_cache_source_track_id_fkey") {
				return 0, domain.ErrTrackNotFound
			}
			return 0, fmt.Errorf("upsert similar track edge: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("commit similar edges transaction: %w", err)
	}
	return len(edges), nil
}

// ListArtistRelations returns fresh cached relations for a normalized source
// artist. hit is true when at least one fresh row exists.
func (s *Store) ListArtistRelations(
	ctx context.Context,
	sourceArtistNorm string,
	freshAfter time.Time,
) ([]domain.ArtistRelation, bool, error) {
	normalized := domain.NormalizeArtist(sourceArtistNorm)
	if normalized == "" {
		return nil, false, fmt.Errorf("%w: source artist is required", domain.ErrValidation)
	}
	rows, err := s.pool.Query(ctx, `
		SELECT source_artist_norm, target_artist, target_artist_norm,
		       deezer_artist_id, match_score, fetched_at
		FROM artist_relations_cache
		WHERE source_artist_norm = $1 AND fetched_at >= $2
		ORDER BY match_score DESC, target_artist_norm ASC
	`, normalized, freshAfter.UTC())
	if err != nil {
		return nil, false, fmt.Errorf("list artist relations: %w", err)
	}
	defer rows.Close()

	out := make([]domain.ArtistRelation, 0)
	for rows.Next() {
		var row domain.ArtistRelation
		if err := rows.Scan(
			&row.SourceArtistNorm,
			&row.TargetArtist,
			&row.TargetArtistNorm,
			&row.DeezerArtistID,
			&row.MatchScore,
			&row.FetchedAt,
		); err != nil {
			return nil, false, fmt.Errorf("scan artist relation: %w", err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("iterate artist relations: %w", err)
	}
	return out, len(out) > 0, nil
}

// SaveArtistRelations upserts artist_relations_cache rows atomically.
func (s *Store) SaveArtistRelations(
	ctx context.Context,
	relations []domain.ArtistRelation,
) error {
	if len(relations) == 0 {
		return nil
	}
	for i := range relations {
		relations[i].SourceArtistNorm = domain.NormalizeArtist(relations[i].SourceArtistNorm)
		relations[i].TargetArtist = strings.TrimSpace(relations[i].TargetArtist)
		relations[i].TargetArtistNorm = domain.NormalizeArtist(relations[i].TargetArtistNorm)
		if relations[i].TargetArtistNorm == "" {
			relations[i].TargetArtistNorm = domain.NormalizeArtist(relations[i].TargetArtist)
		}
		if relations[i].SourceArtistNorm == "" ||
			relations[i].TargetArtist == "" ||
			relations[i].TargetArtistNorm == "" {
			return fmt.Errorf("%w: artist relation %d is missing artist names", domain.ErrValidation, i)
		}
		if math.IsNaN(float64(relations[i].MatchScore)) || math.IsInf(float64(relations[i].MatchScore), 0) {
			return fmt.Errorf("%w: artist relation %d match_score must be finite", domain.ErrValidation, i)
		}
	}

	now := time.Now().UTC()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin artist relations transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	for _, relation := range relations {
		fetchedAt := relation.FetchedAt
		if fetchedAt.IsZero() {
			fetchedAt = now
		} else {
			fetchedAt = fetchedAt.UTC()
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO artist_relations_cache (
				source_artist_norm, target_artist, target_artist_norm,
				deezer_artist_id, match_score, fetched_at
			)
			VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (source_artist_norm, target_artist_norm)
			DO UPDATE SET
				target_artist = EXCLUDED.target_artist,
				deezer_artist_id = EXCLUDED.deezer_artist_id,
				match_score = EXCLUDED.match_score,
				fetched_at = EXCLUDED.fetched_at
		`,
			relation.SourceArtistNorm,
			relation.TargetArtist,
			relation.TargetArtistNorm,
			relation.DeezerArtistID,
			relation.MatchScore,
			fetchedAt,
		)
		if err != nil {
			return fmt.Errorf("upsert artist relation: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit artist relations transaction: %w", err)
	}
	return nil
}

// RecommendationStats aggregates impression/outcome quality by bucket and
// graph provider for the requested day window.
func (s *Store) RecommendationStats(
	ctx context.Context,
	days int,
	now time.Time,
) (domain.RecoStats, error) {
	if err := domain.ValidateRecoStatsDays(days); err != nil {
		return domain.RecoStats{}, err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	now = now.UTC()
	cutoff := now.Add(-time.Duration(days) * 24 * time.Hour)

	rows, err := s.pool.Query(ctx, `
		WITH imps AS (
			SELECT id, source_bucket, graph_provider
			FROM recommendation_impressions
			WHERE shown_at >= $1 AND shown_at <= $2
		),
		imp_agg AS (
			SELECT source_bucket, graph_provider, count(*)::int AS impressions
			FROM imps
			GROUP BY source_bucket, graph_provider
		),
		ev_agg AS (
			SELECT
				i.source_bucket,
				i.graph_provider,
				count(*) FILTER (WHERE e.event_type = 'play_complete')::int AS play_complete,
				count(*) FILTER (WHERE e.event_type = 'skip')::int AS skips,
				count(*) FILTER (WHERE e.event_type = 'like')::int AS likes,
				count(*) FILTER (WHERE e.event_type = 'dislike')::int AS dislikes
			FROM imps i
			JOIN listening_events e ON e.recommendation_id = i.id
			WHERE e.created_at >= $1 AND e.created_at <= $2
			GROUP BY i.source_bucket, i.graph_provider
		)
		SELECT
			ia.source_bucket,
			ia.graph_provider,
			ia.impressions,
			COALESCE(ev.play_complete, 0),
			COALESCE(ev.skips, 0),
			COALESCE(ev.likes, 0),
			COALESCE(ev.dislikes, 0)
		FROM imp_agg ia
		LEFT JOIN ev_agg ev
		       ON ev.source_bucket = ia.source_bucket
		      AND ev.graph_provider = ia.graph_provider
		ORDER BY ia.source_bucket ASC, ia.graph_provider ASC
	`, cutoff, now)
	if err != nil {
		return domain.RecoStats{}, fmt.Errorf("query recommendation stats: %w", err)
	}
	defer rows.Close()

	groups := make([]domain.RecoStatsGroup, 0)
	for rows.Next() {
		var (
			group        domain.RecoStatsGroup
			sourceBucket string
			provider     string
		)
		if err := rows.Scan(
			&sourceBucket,
			&provider,
			&group.Impressions,
			&group.PlayComplete,
			&group.Skips,
			&group.Likes,
			&group.Dislikes,
		); err != nil {
			return domain.RecoStats{}, fmt.Errorf("scan recommendation stats: %w", err)
		}
		group.SourceBucket = domain.RecoBucket(sourceBucket)
		group.GraphProvider = domain.RecoProvider(provider)
		if group.Impressions > 0 {
			denominator := float64(group.Impressions)
			group.CompletionRate = float64(group.PlayComplete) / denominator
			group.SkipRate = float64(group.Skips) / denominator
			group.LikeRate = float64(group.Likes) / denominator
		}
		groups = append(groups, group)
	}
	if err := rows.Err(); err != nil {
		return domain.RecoStats{}, fmt.Errorf("iterate recommendation stats: %w", err)
	}

	sort.SliceStable(groups, func(i, j int) bool {
		if groups[i].SourceBucket != groups[j].SourceBucket {
			return groups[i].SourceBucket < groups[j].SourceBucket
		}
		return groups[i].GraphProvider < groups[j].GraphProvider
	})
	return domain.RecoStats{Days: days, Groups: groups}, nil
}

// ResolveImpression returns a valid impression owned by userID whose optional
// track matches trackID. Invalid ids/foreign/mismatched impressions are
// reported as (zero, false, nil).
func (s *Store) ResolveImpression(
	ctx context.Context,
	userID, trackID, recommendationID uuid.UUID,
) (domain.RecommendationImpression, bool, error) {
	if userID == uuid.Nil || recommendationID == uuid.Nil || trackID == uuid.Nil {
		return domain.RecommendationImpression{}, false, nil
	}
	return resolveImpression(ctx, s.pool, userID, trackID, recommendationID)
}

func resolveImpression(
	ctx context.Context,
	query rowQuerier,
	userID, trackID, recommendationID uuid.UUID,
) (domain.RecommendationImpression, bool, error) {
	var (
		impression    domain.RecommendationImpression
		trackValue    *uuid.UUID
		sourceBucket  string
		graphProvider string
	)
	err := query.QueryRow(ctx, `
		SELECT id, batch_id, user_id, track_id, artist, title,
		       source_bucket, graph_provider, rank_position, predicted_score, shown_at
		FROM recommendation_impressions
		WHERE id = $1 AND user_id = $2
		FOR KEY SHARE
	`, recommendationID, userID).Scan(
		&impression.ID,
		&impression.BatchID,
		&impression.UserID,
		&trackValue,
		&impression.Artist,
		&impression.Title,
		&sourceBucket,
		&graphProvider,
		&impression.RankPosition,
		&impression.PredictedScore,
		&impression.ShownAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.RecommendationImpression{}, false, nil
	}
	if err != nil {
		return domain.RecommendationImpression{}, false, fmt.Errorf("resolve recommendation impression: %w", err)
	}
	if trackValue != nil && *trackValue != trackID {
		return domain.RecommendationImpression{}, false, nil
	}
	impression.TrackID = trackValue
	impression.SourceBucket = domain.RecoBucket(sourceBucket)
	impression.GraphProvider = domain.RecoProvider(graphProvider)
	return impression, true, nil
}

// IngestEventsWithRecommendation inserts events atomically and keeps a
// recommendation_id only when the referenced impression is valid for this user
// and track. Invalid/foreign/mismatched ids are stored as NULL.
func (s *Store) IngestEventsWithRecommendation(
	ctx context.Context,
	userID uuid.UUID,
	events []domain.ListeningEventInput,
) ([]domain.RecoAttribution, error) {
	if len(events) == 0 {
		return []domain.RecoAttribution{}, nil
	}
	for i := range events {
		if err := events[i].Validate(); err != nil {
			return nil, fmt.Errorf("event %d: %w", i, err)
		}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin event ingestion transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	attributions := make([]domain.RecoAttribution, len(events))
	for i, event := range events {
		var storedRecommendationID *uuid.UUID
		if event.RecommendationID != nil && *event.RecommendationID != uuid.Nil {
			impression, valid, resolveErr := resolveImpression(
				ctx,
				tx,
				userID,
				event.TrackID,
				*event.RecommendationID,
			)
			if resolveErr != nil {
				return nil, resolveErr
			}
			if valid {
				id := *event.RecommendationID
				storedRecommendationID = &id
				attributions[i] = domain.RecoAttribution{
					Valid:    true,
					Bucket:   impression.SourceBucket,
					Provider: impression.GraphProvider,
				}
			}
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO listening_events (
				user_id, track_id, event_type, listen_percent, created_at, recommendation_id
			)
			VALUES ($1, $2, $3, $4, $5, $6)
		`,
			userID,
			event.TrackID,
			string(event.EventType),
			event.ListenPercent,
			event.OccurredAt,
			uuidPtrArg(storedRecommendationID),
		)
		if err != nil {
			if isForeignKeyViolationOn(err, "listening_events_track_id_fkey") {
				return nil, domain.ErrTrackNotFound
			}
			return nil, fmt.Errorf("insert listening event: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit event ingestion transaction: %w", err)
	}
	return attributions, nil
}

// SetReactionWithRecommendation atomically stores a reaction and, for a valid
// impression on like/dislike, records a synthetic outcome event in
// listening_events. Reaction=0 and invalid/foreign ids never create outcomes.
func (s *Store) SetReactionWithRecommendation(
	ctx context.Context,
	userID, trackID uuid.UUID,
	reaction domain.Reaction,
	recommendationID *uuid.UUID,
) (domain.RecoAttribution, error) {
	if !reaction.Valid() {
		return domain.RecoAttribution{}, fmt.Errorf("%w: reaction must be -1, 0 or 1", domain.ErrValidation)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.RecoAttribution{}, fmt.Errorf("begin reaction transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var trackExists bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM tracks WHERE id = $1)
	`, trackID).Scan(&trackExists); err != nil {
		return domain.RecoAttribution{}, fmt.Errorf("check reaction track existence: %w", err)
	}
	if !trackExists {
		return domain.RecoAttribution{}, domain.ErrTrackNotFound
	}

	if reaction == domain.ReactionNone {
		if _, err := tx.Exec(ctx, `
			DELETE FROM user_track_reactions
			WHERE user_id = $1 AND track_id = $2
		`, userID, trackID); err != nil {
			return domain.RecoAttribution{}, fmt.Errorf("delete track reaction: %w", err)
		}
	} else {
		_, err := tx.Exec(ctx, `
			INSERT INTO user_track_reactions (user_id, track_id, reaction, updated_at)
			VALUES ($1, $2, $3, now())
			ON CONFLICT (user_id, track_id) DO UPDATE
			SET reaction = EXCLUDED.reaction, updated_at = now()
		`, userID, trackID, int16(reaction))
		if err != nil {
			if isForeignKeyViolationOn(err, "user_track_reactions_track_id_fkey") {
				return domain.RecoAttribution{}, domain.ErrTrackNotFound
			}
			return domain.RecoAttribution{}, fmt.Errorf("upsert track reaction: %w", err)
		}
	}

	attribution := domain.RecoAttribution{}
	if reaction != domain.ReactionNone && recommendationID != nil && *recommendationID != uuid.Nil {
		impression, valid, resolveErr := resolveImpression(
			ctx,
			tx,
			userID,
			trackID,
			*recommendationID,
		)
		if resolveErr != nil {
			return domain.RecoAttribution{}, resolveErr
		}
		if valid {
			eventType := domain.EventLike
			listenPercent := 100
			if reaction == domain.ReactionDislike {
				eventType = domain.EventDislike
				listenPercent = 0
			}
			_, insertErr := tx.Exec(ctx, `
				INSERT INTO listening_events (
					user_id, track_id, event_type, listen_percent, created_at, recommendation_id
				)
				VALUES ($1, $2, $3, $4, now(), $5)
			`, userID, trackID, string(eventType), listenPercent, impression.ID)
			if insertErr != nil {
				if isForeignKeyViolationOn(insertErr, "listening_events_track_id_fkey") {
					return domain.RecoAttribution{}, domain.ErrTrackNotFound
				}
				return domain.RecoAttribution{}, fmt.Errorf("insert reaction outcome event: %w", insertErr)
			}
			attribution = domain.RecoAttribution{
				Valid:    true,
				Bucket:   impression.SourceBucket,
				Provider: impression.GraphProvider,
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.RecoAttribution{}, fmt.Errorf("commit reaction transaction: %w", err)
	}
	return attribution, nil
}
