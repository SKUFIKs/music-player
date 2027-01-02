package postgres

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"music-player-backend/internal/domain"
)

// ResolveTrack idempotently resolves a provider/external_id pair to a
// canonical track, creating the track and source when they do not exist.
func (s *Store) ResolveTrack(
	ctx context.Context,
	input domain.TrackResolveInput,
) (trackID uuid.UUID, created bool, err error) {
	if err := input.Validate(); err != nil {
		return uuid.Nil, false, err
	}

	existingID, err := s.lookupTrackID(ctx, input.Provider, input.ExternalID)
	if err == nil {
		return existingID, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, fmt.Errorf("look up track source: %w", err)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return uuid.Nil, false, fmt.Errorf("begin track resolve transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	err = tx.QueryRow(ctx, `
		SELECT track_id
		FROM track_sources
		WHERE provider = $1 AND external_id = $2
	`, string(input.Provider), input.ExternalID).Scan(&existingID)
	if err == nil {
		if err := tx.Commit(ctx); err != nil {
			return uuid.Nil, false, fmt.Errorf("commit existing track source lookup: %w", err)
		}
		return existingID, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, fmt.Errorf("look up track source in transaction: %w", err)
	}

	newTrackID, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, false, fmt.Errorf("generate track id: %w", err)
	}
	sourceID, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, false, fmt.Errorf("generate track source id: %w", err)
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO tracks (id, artist_id, artist, title, album, duration_sec, cover_url)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`,
		newTrackID,
		domain.NormalizeArtist(input.Artist),
		input.Artist,
		input.Title,
		input.Album,
		input.DurationSec,
		input.CoverURL,
	)
	if err != nil {
		return uuid.Nil, false, fmt.Errorf("insert track: %w", err)
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO track_sources (id, track_id, provider, external_id)
		VALUES ($1, $2, $3, $4)
	`, sourceID, newTrackID, string(input.Provider), input.ExternalID)
	if err != nil {
		if isUniqueViolation(err) {
			// Another transaction won the race for (provider, external_id).
			// Roll back the orphan track and read the committed source.
			_ = tx.Rollback(ctx)
			existingID, readErr := s.lookupTrackID(ctx, input.Provider, input.ExternalID)
			if readErr == nil {
				return existingID, false, nil
			}
			return uuid.Nil, false, fmt.Errorf("insert track source after conflict: %w", err)
		}
		return uuid.Nil, false, fmt.Errorf("insert track source: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return uuid.Nil, false, fmt.Errorf("commit track resolve transaction: %w", err)
	}
	return newTrackID, true, nil
}

func (s *Store) lookupTrackID(ctx context.Context, provider domain.Provider, externalID string) (uuid.UUID, error) {
	var trackID uuid.UUID
	err := s.pool.QueryRow(ctx, `
		SELECT track_id
		FROM track_sources
		WHERE provider = $1 AND external_id = $2
	`, string(provider), externalID).Scan(&trackID)
	return trackID, err
}

// GetTrack loads canonical track metadata by its internal UUID.
func (s *Store) GetTrack(ctx context.Context, trackID uuid.UUID) (domain.Track, error) {
	var track domain.Track
	err := s.pool.QueryRow(ctx, `
		SELECT id, artist, title, album, duration_sec, cover_url
		FROM tracks
		WHERE id = $1
	`, trackID).Scan(
		&track.ID,
		&track.Artist,
		&track.Title,
		&track.Album,
		&track.DurationSec,
		&track.CoverURL,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Track{}, domain.ErrTrackNotFound
	}
	if err != nil {
		return domain.Track{}, fmt.Errorf("get track: %w", err)
	}
	return track, nil
}

// FindTrackSource returns the provider source bound to a track, or
// domain.ErrTrackSourceNotFound when the track has no source for provider.
func (s *Store) FindTrackSource(
	ctx context.Context,
	trackID uuid.UUID,
	provider domain.Provider,
) (domain.TrackSource, error) {
	var source domain.TrackSource
	var providerValue string
	err := s.pool.QueryRow(ctx, `
		SELECT provider, external_id
		FROM track_sources
		WHERE track_id = $1 AND provider = $2
		ORDER BY created_at ASC, id ASC
		LIMIT 1
	`, trackID, string(provider)).Scan(&providerValue, &source.ExternalID)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.TrackSource{}, domain.ErrTrackSourceNotFound
	}
	if err != nil {
		return domain.TrackSource{}, fmt.Errorf("find track source: %w", err)
	}
	source.Provider = domain.Provider(providerValue)
	return source, nil
}

// AddTrackSource idempotently binds a provider external id to a canonical
// track. If the (provider, external_id) pair is already bound to another
// track, the existing binding is left untouched.
func (s *Store) AddTrackSource(
	ctx context.Context,
	trackID uuid.UUID,
	provider domain.Provider,
	externalID string,
) error {
	sourceID, err := uuid.NewV7()
	if err != nil {
		return fmt.Errorf("generate track source id: %w", err)
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO track_sources (id, track_id, provider, external_id)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (provider, external_id) DO NOTHING
	`, sourceID, trackID, string(provider), externalID)
	if err != nil {
		if isForeignKeyViolation(err) {
			return domain.ErrTrackNotFound
		}
		return fmt.Errorf("add track source: %w", err)
	}
	return nil
}

func isForeignKeyViolation(err error) bool {
	var pgErr interface{ SQLState() string }
	if errors.As(err, &pgErr) {
		return pgErr.SQLState() == "23503"
	}
	return false
}

// SetReaction stores, updates or removes a user's reaction to a track.
func (s *Store) SetReaction(
	ctx context.Context,
	userID, trackID uuid.UUID,
	reaction domain.Reaction,
) error {
	_, err := s.SetReactionWithRecommendation(ctx, userID, trackID, reaction, nil)
	return err
}

// ListLikedTracks returns canonical tracks the user liked (reaction = 1),
// ordered by reaction update time descending with a deterministic tie-breaker,
// together with every attached provider source. The total count ignores
// limit/offset.
func (s *Store) ListLikedTracks(
	ctx context.Context,
	userID uuid.UUID,
	limit, offset int,
) ([]domain.LikedTrack, int, error) {
	if err := domain.ValidateLikesPagination(limit, offset); err != nil {
		return nil, 0, err
	}

	var total int
	if err := s.pool.QueryRow(ctx, `
		SELECT count(*)
		FROM user_track_reactions
		WHERE user_id = $1 AND reaction = 1
	`, userID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count liked tracks: %w", err)
	}

	rows, err := s.pool.Query(ctx, `
		SELECT t.id, t.artist, t.title, t.album, t.duration_sec, t.cover_url, r.updated_at
		FROM user_track_reactions r
		JOIN tracks t ON t.id = r.track_id
		WHERE r.user_id = $1 AND r.reaction = 1
		ORDER BY r.updated_at DESC, r.track_id DESC
		LIMIT $2 OFFSET $3
	`, userID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list liked tracks: %w", err)
	}

	items := make([]domain.LikedTrack, 0)
	for rows.Next() {
		item := domain.LikedTrack{
			Sources: make([]domain.TrackSource, 0),
		}
		if err := rows.Scan(
			&item.TrackID,
			&item.Artist,
			&item.Title,
			&item.Album,
			&item.DurationSec,
			&item.CoverURL,
			&item.LikedAt,
		); err != nil {
			rows.Close()
			return nil, 0, fmt.Errorf("scan liked track: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, 0, fmt.Errorf("iterate liked tracks: %w", err)
	}
	rows.Close()

	if len(items) == 0 {
		return items, total, nil
	}

	placeholders := make([]string, 0, len(items))
	args := make([]any, 0, len(items))
	indexByTrack := make(map[uuid.UUID]int, len(items))
	for i, item := range items {
		args = append(args, item.TrackID)
		placeholders = append(placeholders, "$"+strconv.Itoa(i+1))
		indexByTrack[item.TrackID] = i
	}

	sourceRows, err := s.pool.Query(ctx, `
		SELECT track_id, provider, external_id
		FROM track_sources
		WHERE track_id IN (`+strings.Join(placeholders, ", ")+`)
		ORDER BY track_id ASC, provider ASC, external_id ASC, id ASC
	`, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("list liked track sources: %w", err)
	}
	defer sourceRows.Close()

	for sourceRows.Next() {
		var (
			trackID    uuid.UUID
			provider   string
			externalID string
		)
		if err := sourceRows.Scan(&trackID, &provider, &externalID); err != nil {
			return nil, 0, fmt.Errorf("scan liked track source: %w", err)
		}
		index, ok := indexByTrack[trackID]
		if !ok {
			continue
		}
		items[index].Sources = append(items[index].Sources, domain.TrackSource{
			Provider:   domain.Provider(provider),
			ExternalID: externalID,
		})
	}
	if err := sourceRows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate liked track sources: %w", err)
	}

	return items, total, nil
}

// IngestEvents validates and inserts a batch of listening events atomically.
func (s *Store) IngestEvents(
	ctx context.Context,
	userID uuid.UUID,
	events []domain.ListeningEventInput,
) error {
	_, err := s.IngestEventsWithRecommendation(ctx, userID, events)
	return err
}
