package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"music-player-backend/internal/domain"
	"music-player-backend/internal/recommendation"
)

var _ recommendation.Repository = (*Store)(nil)

const (
	defaultImpressionCooldown = 24 * time.Hour
)

var impressionCooldowns sync.Map

type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// SetImpressionCooldown configures how long recently served impressions stay
// in the recommendation cooldown window. Non-positive values restore the
// 24-hour default.
func (s *Store) SetImpressionCooldown(cooldown time.Duration) {
	if s == nil {
		return
	}
	if cooldown <= 0 {
		cooldown = defaultImpressionCooldown
	}
	impressionCooldowns.Store(s, cooldown)
}

// SetRecentServedCooldown is an alias for SetImpressionCooldown.
func (s *Store) SetRecentServedCooldown(cooldown time.Duration) {
	s.SetImpressionCooldown(cooldown)
}

func (s *Store) impressionCooldown() time.Duration {
	if s != nil {
		if value, ok := impressionCooldowns.Load(s); ok {
			if cooldown, ok := value.(time.Duration); ok && cooldown > 0 {
				return cooldown
			}
		}
	}
	return defaultImpressionCooldown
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
		UserDislikes:     make([]recommendation.UserDislikeRecord, 0),
		RecentServed:     make([]recommendation.ServedTrackRecord, 0),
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
		SELECT user_id, track_id, event_type, created_at, listened_ms, duration_ms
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
		if err := eventRows.Scan(
			&record.UserID,
			&record.TrackID,
			&eventType,
			&record.OccurredAt,
			&record.ListenedMs,
			&record.DurationMs,
		); err != nil {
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
		SELECT id, artist_id, artist, title, album, duration_sec, cover_url,
		       genres, tags, COALESCE(release_year, 0), popularity, updated_at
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
			&track.ArtistID,
			&track.Artist,
			&track.Title,
			&track.Album,
			&track.DurationSec,
			&track.CoverURL,
			&track.Genres,
			&track.Tags,
			&track.ReleaseYear,
			&track.Popularity,
			&track.UpdatedAt,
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

	dislikeRows, err := s.pool.Query(ctx, `
		SELECT user_id, track_id, COALESCE(artist_id, ''),
		       COALESCE(song_key, ''), COALESCE(external_id, ''), created_at
		FROM user_dislikes
		ORDER BY created_at ASC, user_id ASC
	`)
	if err != nil {
		return recommendation.Dataset{}, fmt.Errorf("load recommendation dislikes: %w", err)
	}
	for dislikeRows.Next() {
		var (
			record     recommendation.UserDislikeRecord
			trackID    *uuid.UUID
			artistID   string
			songKey    string
			externalID string
		)
		if err := dislikeRows.Scan(
			&record.UserID,
			&trackID,
			&artistID,
			&songKey,
			&externalID,
			&record.CreatedAt,
		); err != nil {
			dislikeRows.Close()
			return recommendation.Dataset{}, fmt.Errorf("scan recommendation dislike: %w", err)
		}
		record.TrackID = trackID
		record.ArtistID = artistID
		record.SongKey = songKey
		record.ExternalID = externalID
		dataset.UserDislikes = append(dataset.UserDislikes, record)
	}
	if err := dislikeRows.Err(); err != nil {
		dislikeRows.Close()
		return recommendation.Dataset{}, fmt.Errorf("iterate recommendation dislikes: %w", err)
	}
	dislikeRows.Close()

	servedCutoff := now.Add(-s.impressionCooldown())
	servedRows, err := s.pool.Query(ctx, `
		SELECT track_id, artist, title
		FROM recommendation_impressions
		WHERE user_id = $1 AND shown_at >= $2 AND shown_at <= $3
		ORDER BY shown_at DESC, id DESC
	`, userID, servedCutoff, now)
	if err != nil {
		return recommendation.Dataset{}, fmt.Errorf("load recent served recommendations: %w", err)
	}
	for servedRows.Next() {
		var record recommendation.ServedTrackRecord
		if err := servedRows.Scan(&record.TrackID, &record.Artist, &record.Title); err != nil {
			servedRows.Close()
			return recommendation.Dataset{}, fmt.Errorf("scan recent served recommendation: %w", err)
		}
		dataset.RecentServed = append(dataset.RecentServed, record)
	}
	if err := servedRows.Err(); err != nil {
		servedRows.Close()
		return recommendation.Dataset{}, fmt.Errorf("iterate recent served recommendations: %w", err)
	}
	servedRows.Close()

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

// RecommendationStats aggregates impression/outcome quality for the requested
// UTC calendar-day window, including summary, daily, bucket/provider groups
// and top recommended tracks.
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
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	from := today.AddDate(0, 0, -(days - 1))
	to := now

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{
		IsoLevel:   pgx.RepeatableRead,
		AccessMode: pgx.ReadOnly,
	})
	if err != nil {
		return domain.RecoStats{}, fmt.Errorf("begin recommendation stats transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	stats := domain.RecoStats{
		GeneratedAt: now,
		Period: domain.AdminPeriod{
			Days: days,
			From: from,
			To:   to,
		},
		Days:      days,
		Daily:     make([]domain.RecoDailyStat, 0, days),
		Groups:    make([]domain.RecoStatsGroup, 0),
		TopTracks: make([]domain.RecoTopTrackStat, 0),
	}

	if err := tx.QueryRow(ctx, `
		WITH imps AS (
			SELECT id, user_id, track_id
			FROM recommendation_impressions
			WHERE shown_at >= $1 AND shown_at <= $2
		)
		SELECT
			(SELECT count(*) FROM imps),
			(SELECT count(DISTINCT user_id) FROM imps),
			(SELECT count(DISTINCT track_id) FROM imps),
			(SELECT count(*) FROM listening_events e JOIN imps i ON i.id = e.recommendation_id
				WHERE e.created_at >= $1 AND e.created_at <= $2 AND e.event_type = 'play_complete'),
			(SELECT count(*) FROM listening_events e JOIN imps i ON i.id = e.recommendation_id
				WHERE e.created_at >= $1 AND e.created_at <= $2 AND e.event_type = 'skip'),
			(SELECT count(*) FROM listening_events e JOIN imps i ON i.id = e.recommendation_id
				WHERE e.created_at >= $1 AND e.created_at <= $2 AND e.event_type = 'like'),
			(SELECT count(*) FROM listening_events e JOIN imps i ON i.id = e.recommendation_id
				WHERE e.created_at >= $1 AND e.created_at <= $2 AND e.event_type = 'dislike')
	`, from, to).Scan(
		&stats.Summary.Impressions,
		&stats.Summary.UniqueUsers,
		&stats.Summary.UniqueTracks,
		&stats.Summary.PlayComplete,
		&stats.Summary.Skips,
		&stats.Summary.Likes,
		&stats.Summary.Dislikes,
	); err != nil {
		return domain.RecoStats{}, fmt.Errorf("query recommendation stats summary: %w", err)
	}
	setRecoRates(
		stats.Summary.Impressions,
		stats.Summary.PlayComplete,
		stats.Summary.Skips,
		stats.Summary.Likes,
		&stats.Summary.CompletionRate,
		&stats.Summary.SkipRate,
		&stats.Summary.LikeRate,
	)

	groupRows, err := tx.Query(ctx, `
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
	`, from, to)
	if err != nil {
		return domain.RecoStats{}, fmt.Errorf("query recommendation stats: %w", err)
	}
	for groupRows.Next() {
		var (
			group        domain.RecoStatsGroup
			sourceBucket string
			provider     string
		)
		if err := groupRows.Scan(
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
		setRecoRates(
			group.Impressions,
			group.PlayComplete,
			group.Skips,
			group.Likes,
			&group.CompletionRate,
			&group.SkipRate,
			&group.LikeRate,
		)
		stats.Groups = append(stats.Groups, group)
	}
	if err := groupRows.Err(); err != nil {
		groupRows.Close()
		return domain.RecoStats{}, fmt.Errorf("iterate recommendation stats: %w", err)
	}
	groupRows.Close()

	sort.SliceStable(stats.Groups, func(i, j int) bool {
		if stats.Groups[i].SourceBucket != stats.Groups[j].SourceBucket {
			return stats.Groups[i].SourceBucket < stats.Groups[j].SourceBucket
		}
		return stats.Groups[i].GraphProvider < stats.Groups[j].GraphProvider
	})

	dailyRows, err := tx.Query(ctx, `
		WITH day_series AS (
			SELECT generate_series(
				($1::timestamptz AT TIME ZONE 'UTC')::date,
				($2::timestamptz AT TIME ZONE 'UTC')::date,
				interval '1 day'
			)::date AS day
		),
		imps AS (
			SELECT id, shown_at
			FROM recommendation_impressions
			WHERE shown_at >= $1 AND shown_at <= $2
		),
		imp_daily AS (
			SELECT (shown_at AT TIME ZONE 'UTC')::date AS day, count(*)::int AS impressions
			FROM imps
			GROUP BY 1
		),
		ev_daily AS (
			SELECT
				(i.shown_at AT TIME ZONE 'UTC')::date AS day,
				count(*) FILTER (WHERE e.event_type = 'play_complete')::int AS play_complete,
				count(*) FILTER (WHERE e.event_type = 'skip')::int AS skips,
				count(*) FILTER (WHERE e.event_type = 'like')::int AS likes,
				count(*) FILTER (WHERE e.event_type = 'dislike')::int AS dislikes
			FROM imps i
			JOIN listening_events e ON e.recommendation_id = i.id
			WHERE e.created_at >= $1 AND e.created_at <= $2
			GROUP BY 1
		)
		SELECT
			to_char(ds.day, 'YYYY-MM-DD'),
			COALESCE(i.impressions, 0),
			COALESCE(ev.play_complete, 0),
			COALESCE(ev.skips, 0),
			COALESCE(ev.likes, 0),
			COALESCE(ev.dislikes, 0)
		FROM day_series ds
		LEFT JOIN imp_daily i ON i.day = ds.day
		LEFT JOIN ev_daily ev ON ev.day = ds.day
		ORDER BY ds.day ASC
	`, from, to)
	if err != nil {
		return domain.RecoStats{}, fmt.Errorf("query recommendation stats daily: %w", err)
	}
	for dailyRows.Next() {
		var item domain.RecoDailyStat
		if err := dailyRows.Scan(
			&item.Date,
			&item.Impressions,
			&item.PlayComplete,
			&item.Skips,
			&item.Likes,
			&item.Dislikes,
		); err != nil {
			dailyRows.Close()
			return domain.RecoStats{}, fmt.Errorf("scan recommendation stats daily: %w", err)
		}
		stats.Daily = append(stats.Daily, item)
	}
	if err := dailyRows.Err(); err != nil {
		dailyRows.Close()
		return domain.RecoStats{}, fmt.Errorf("iterate recommendation stats daily: %w", err)
	}
	dailyRows.Close()

	topRows, err := tx.Query(ctx, `
		WITH imps AS (
			SELECT id, track_id, artist, title, rank_position
			FROM recommendation_impressions
			WHERE shown_at >= $1 AND shown_at <= $2
		),
		imp_agg AS (
			SELECT
				track_id,
				artist,
				title,
				count(*)::int AS impressions,
				COALESCE(avg(rank_position), 0)::double precision AS average_rank
			FROM imps
			GROUP BY track_id, artist, title
		),
		ev_agg AS (
			SELECT
				i.track_id,
				i.artist,
				i.title,
				count(*) FILTER (WHERE e.event_type = 'play_complete')::int AS play_complete,
				count(*) FILTER (WHERE e.event_type = 'skip')::int AS skips,
				count(*) FILTER (WHERE e.event_type = 'like')::int AS likes,
				count(*) FILTER (WHERE e.event_type = 'dislike')::int AS dislikes
			FROM imps i
			JOIN listening_events e ON e.recommendation_id = i.id
			WHERE e.created_at >= $1 AND e.created_at <= $2
			GROUP BY i.track_id, i.artist, i.title
		)
		SELECT
			ia.track_id,
			ia.artist,
			ia.title,
			ia.impressions,
			COALESCE(ev.play_complete, 0),
			COALESCE(ev.skips, 0),
			COALESCE(ev.likes, 0),
			COALESCE(ev.dislikes, 0),
			ia.average_rank
		FROM imp_agg ia
		LEFT JOIN ev_agg ev
		       ON ev.track_id IS NOT DISTINCT FROM ia.track_id
		      AND ev.artist = ia.artist
		      AND ev.title = ia.title
		ORDER BY ia.impressions DESC, COALESCE(ev.play_complete, 0) DESC,
		         ia.artist ASC, ia.title ASC, ia.track_id ASC NULLS LAST
		LIMIT 10
	`, from, to)
	if err != nil {
		return domain.RecoStats{}, fmt.Errorf("query recommendation stats top tracks: %w", err)
	}
	for topRows.Next() {
		var item domain.RecoTopTrackStat
		if err := topRows.Scan(
			&item.TrackID,
			&item.Artist,
			&item.Title,
			&item.Impressions,
			&item.PlayComplete,
			&item.Skips,
			&item.Likes,
			&item.Dislikes,
			&item.AverageRank,
		); err != nil {
			topRows.Close()
			return domain.RecoStats{}, fmt.Errorf("scan recommendation stats top track: %w", err)
		}
		setRecoRates(
			item.Impressions,
			item.PlayComplete,
			item.Skips,
			item.Likes,
			&item.CompletionRate,
			&item.SkipRate,
			&item.LikeRate,
		)
		stats.TopTracks = append(stats.TopTracks, item)
	}
	if err := topRows.Err(); err != nil {
		topRows.Close()
		return domain.RecoStats{}, fmt.Errorf("iterate recommendation stats top tracks: %w", err)
	}
	topRows.Close()

	if err := tx.Commit(ctx); err != nil {
		return domain.RecoStats{}, fmt.Errorf("commit recommendation stats transaction: %w", err)
	}
	return stats, nil
}

func setRecoRates(
	impressions, playComplete, skips, likes int,
	completionRate, skipRate, likeRate *float64,
) {
	if impressions <= 0 {
		*completionRate = 0
		*skipRate = 0
		*likeRate = 0
		return
	}
	denominator := float64(impressions)
	*completionRate = float64(playComplete) / denominator
	*skipRate = float64(skips) / denominator
	*likeRate = float64(likes) / denominator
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
		eventType := domain.NormalizeEventType(event.EventType)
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
				user_id, track_id, event_type, listen_percent, listened_ms, duration_ms,
				created_at, recommendation_id, session_id
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		`,
			userID,
			event.TrackID,
			string(eventType),
			event.ListenPercent,
			event.ListenedMs,
			event.DurationMs,
			event.OccurredAt,
			uuidPtrArg(storedRecommendationID),
			uuidPtrArg(event.SessionID),
		)
		if err != nil {
			if isForeignKeyViolationOn(err, "listening_events_track_id_fkey") {
				return nil, domain.ErrTrackNotFound
			}
			return nil, fmt.Errorf("insert listening event: %w", err)
		}
		if eventType == domain.EventDislike {
			if err := addTrackDislike(ctx, tx, userID, event.TrackID, time.Now().UTC()); err != nil {
				return nil, err
			}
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
		if reaction == domain.ReactionDislike {
			if err := addTrackDislike(ctx, tx, userID, trackID, time.Now().UTC()); err != nil {
				return domain.RecoAttribution{}, err
			}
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

func addTrackDislike(
	ctx context.Context,
	tx pgx.Tx,
	userID, trackID uuid.UUID,
	createdAt time.Time,
) error {
	var (
		artist     string
		title      string
		artistID   string
		externalID string
	)
	err := tx.QueryRow(ctx, `
		SELECT
			t.artist,
			t.title,
			CASE
				WHEN btrim(t.artist_id) <> '' THEN t.artist_id
				ELSE lower(btrim(t.artist))
			END,
			COALESCE(yt.external_id, '')
		FROM tracks t
		LEFT JOIN LATERAL (
			SELECT ts.external_id
			FROM track_sources ts
			WHERE ts.track_id = t.id
			  AND ts.provider = 'yt_music'
			  AND btrim(ts.external_id) <> ''
			ORDER BY ts.is_verified DESC, ts.created_at ASC, ts.external_id ASC
			LIMIT 1
		) yt ON true
		WHERE t.id = $1
	`, trackID).Scan(&artist, &title, &artistID, &externalID)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrTrackNotFound
	}
	if err != nil {
		return fmt.Errorf("load disliked track metadata: %w", err)
	}
	artistID = strings.TrimSpace(artistID)
	externalID = strings.TrimSpace(externalID)
	songKey := recommendation.NormalizeSongKey(artist, title)

	var (
		songKeyArg    any
		externalIDArg any
	)
	if songKey != "" {
		songKeyArg = songKey
	}
	if externalID != "" {
		externalIDArg = externalID
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO user_dislikes (user_id, track_id, song_key, external_id, created_at)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT DO NOTHING
	`, userID, trackID, songKeyArg, externalIDArg, createdAt.UTC())
	if err != nil {
		if isForeignKeyViolationOn(err, "user_dislikes_user_id_fkey") {
			return domain.ErrUserNotFound
		}
		return fmt.Errorf("insert track dislike: %w", err)
	}
	if artistID == "" {
		return nil
	}

	var dislikeCount int
	if err := tx.QueryRow(ctx, `
		SELECT count(DISTINCT d.track_id)
		FROM user_dislikes d
		JOIN tracks t ON t.id = d.track_id
		WHERE d.user_id = $1
		  AND d.track_id IS NOT NULL
		  AND (
		      CASE
		          WHEN btrim(t.artist_id) <> '' THEN t.artist_id
		          ELSE lower(btrim(t.artist))
		      END
		  ) = $2
	`, userID, artistID).Scan(&dislikeCount); err != nil {
		return fmt.Errorf("count artist dislikes: %w", err)
	}
	if dislikeCount >= 3 {
		_, err = tx.Exec(ctx, `
			INSERT INTO user_dislikes (user_id, artist_id, created_at)
			VALUES ($1, $2, $3)
			ON CONFLICT DO NOTHING
		`, userID, artistID, createdAt.UTC())
		if err != nil {
			if isForeignKeyViolationOn(err, "user_dislikes_user_id_fkey") {
				return domain.ErrUserNotFound
			}
			return fmt.Errorf("insert artist dislike: %w", err)
		}
	}
	return nil
}

// BanArtist permanently adds an explicit artist-wide dislike for the user.
func (s *Store) BanArtist(ctx context.Context, userID uuid.UUID, artistID string) error {
	if userID == uuid.Nil {
		return fmt.Errorf("%w: user_id is required", domain.ErrValidation)
	}
	artistID = strings.TrimSpace(artistID)
	if artistID == "" {
		return fmt.Errorf("%w: artist_id is required", domain.ErrValidation)
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO user_dislikes (user_id, artist_id, created_at)
		VALUES ($1, $2, now())
		ON CONFLICT DO NOTHING
	`, userID, artistID)
	if err != nil {
		if isForeignKeyViolationOn(err, "user_dislikes_user_id_fkey") {
			return domain.ErrUserNotFound
		}
		return fmt.Errorf("insert explicit artist dislike: %w", err)
	}
	return nil
}

// LookupTrackIDByExternalID resolves a provider external id to the canonical
// track UUID.
func (s *Store) LookupTrackIDByExternalID(
	ctx context.Context,
	externalID string,
) (uuid.UUID, bool, error) {
	externalID = strings.TrimSpace(externalID)
	if externalID == "" {
		return uuid.Nil, false, nil
	}
	var trackID uuid.UUID
	err := s.pool.QueryRow(ctx, `
		SELECT track_id
		FROM track_sources
		WHERE external_id = $1
		ORDER BY created_at ASC, id ASC
		LIMIT 1
	`, externalID).Scan(&trackID)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	if err != nil {
		return uuid.Nil, false, fmt.Errorf("lookup track by external id: %w", err)
	}
	return trackID, true, nil
}

// LoadTracksByIDs loads a small set of tracks for live session updates.
func (s *Store) LoadTracksByIDs(
	ctx context.Context,
	trackIDs []uuid.UUID,
) ([]recommendation.TrackRecord, error) {
	if len(trackIDs) == 0 {
		return []recommendation.TrackRecord{}, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, artist_id, artist, title, album, duration_sec, cover_url,
		       genres, tags, COALESCE(release_year, 0), popularity, updated_at
		FROM tracks
		WHERE id = ANY($1)
		ORDER BY id ASC
	`, trackIDs)
	if err != nil {
		return nil, fmt.Errorf("load tracks by ids: %w", err)
	}
	defer rows.Close()

	out := make([]recommendation.TrackRecord, 0, len(trackIDs))
	for rows.Next() {
		var track recommendation.TrackRecord
		track.Sources = make([]domain.TrackSource, 0)
		if err := rows.Scan(
			&track.ID,
			&track.ArtistID,
			&track.Artist,
			&track.Title,
			&track.Album,
			&track.DurationSec,
			&track.CoverURL,
			&track.Genres,
			&track.Tags,
			&track.ReleaseYear,
			&track.Popularity,
			&track.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan track by id: %w", err)
		}
		out = append(out, track)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate tracks by ids: %w", err)
	}
	return out, nil
}

// ListUserIDs returns all users for periodic taste-profile recalculation.
func (s *Store) ListUserIDs(ctx context.Context) ([]uuid.UUID, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id FROM users ORDER BY created_at ASC, id ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("list user ids: %w", err)
	}
	defer rows.Close()

	out := make([]uuid.UUID, 0)
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan user id: %w", err)
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate user ids: %w", err)
	}
	return out, nil
}

// SaveUserProfile upserts aggregated top genres/artists and recent seeds.
func (s *Store) SaveUserProfile(
	ctx context.Context,
	userID uuid.UUID,
	topGenres, topArtists map[string]float64,
	recentSeeds []uuid.UUID,
	updatedAt time.Time,
) error {
	if userID == uuid.Nil {
		return fmt.Errorf("%w: user_id is required", domain.ErrValidation)
	}
	if topGenres == nil {
		topGenres = map[string]float64{}
	}
	if topArtists == nil {
		topArtists = map[string]float64{}
	}
	if recentSeeds == nil {
		recentSeeds = []uuid.UUID{}
	}
	genresJSON, err := json.Marshal(topGenres)
	if err != nil {
		return fmt.Errorf("marshal top genres: %w", err)
	}
	artistsJSON, err := json.Marshal(topArtists)
	if err != nil {
		return fmt.Errorf("marshal top artists: %w", err)
	}
	seedStrings := make([]string, 0, len(recentSeeds))
	for _, id := range recentSeeds {
		if id != uuid.Nil {
			seedStrings = append(seedStrings, id.String())
		}
	}
	seedsJSON, err := json.Marshal(seedStrings)
	if err != nil {
		return fmt.Errorf("marshal recent seeds: %w", err)
	}
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO user_profiles (user_id, top_genres, top_artists, recent_seeds, updated_at)
		VALUES ($1, $2::jsonb, $3::jsonb, $4::jsonb, $5)
		ON CONFLICT (user_id) DO UPDATE SET
			top_genres = EXCLUDED.top_genres,
			top_artists = EXCLUDED.top_artists,
			recent_seeds = EXCLUDED.recent_seeds,
			updated_at = EXCLUDED.updated_at
	`, userID, string(genresJSON), string(artistsJSON), string(seedsJSON), updatedAt.UTC())
	if err != nil {
		if isForeignKeyViolationOn(err, "user_profiles_user_id_fkey") {
			return domain.ErrUserNotFound
		}
		return fmt.Errorf("save user profile: %w", err)
	}
	return nil
}
