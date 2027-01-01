package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"music-player-backend/internal/domain"
	"music-player-backend/internal/lyrics"
)

var _ lyrics.Repository = (*Store)(nil)

// GetTrackMetadata returns canonical metadata needed to query an external
// lyrics provider.
func (s *Store) GetTrackMetadata(
	ctx context.Context,
	trackID uuid.UUID,
) (artist, title string, durationSec int, err error) {
	err = s.pool.QueryRow(ctx, `
		SELECT artist, title, duration_sec
		FROM tracks
		WHERE id = $1
	`, trackID).Scan(&artist, &title, &durationSec)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", "", 0, domain.ErrTrackNotFound
		}
		return "", "", 0, fmt.Errorf("get track metadata: %w", err)
	}
	return artist, title, durationSec, nil
}

// GetCachedLyrics loads cached lyrics for a track and reports whether a cache
// record exists. Missing rows are cache misses, not errors.
func (s *Store) GetCachedLyrics(
	ctx context.Context,
	trackID uuid.UUID,
) (domain.TrackLyrics, bool, error) {
	var cached domain.TrackLyrics
	err := s.pool.QueryRow(ctx, `
		SELECT track_id, synced_lyrics, plain_lyrics, instrumental, provider, fetched_at
		FROM track_lyrics
		WHERE track_id = $1
	`, trackID).Scan(
		&cached.TrackID,
		&cached.SyncedLyrics,
		&cached.PlainLyrics,
		&cached.Instrumental,
		&cached.Provider,
		&cached.FetchedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.TrackLyrics{}, false, nil
		}
		return domain.TrackLyrics{}, false, fmt.Errorf("get cached lyrics: %w", err)
	}
	cached.FetchedAt = cached.FetchedAt.UTC()
	return cached, true, nil
}

// UpsertLyrics inserts or replaces cached lyrics for a track. A zero FetchedAt
// defaults to the current UTC time.
func (s *Store) UpsertLyrics(ctx context.Context, cached domain.TrackLyrics) error {
	if err := cached.Validate(); err != nil {
		return err
	}

	fetchedAt := cached.FetchedAt
	if fetchedAt.IsZero() {
		fetchedAt = time.Now()
	}
	fetchedAt = fetchedAt.UTC()

	_, err := s.pool.Exec(ctx, `
		INSERT INTO track_lyrics (
			track_id, synced_lyrics, plain_lyrics, instrumental, provider, fetched_at
		)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (track_id) DO UPDATE
		SET synced_lyrics = EXCLUDED.synced_lyrics,
			plain_lyrics = EXCLUDED.plain_lyrics,
			instrumental = EXCLUDED.instrumental,
			provider = EXCLUDED.provider,
			fetched_at = EXCLUDED.fetched_at
	`, cached.TrackID, cached.SyncedLyrics, cached.PlainLyrics, cached.Instrumental, cached.Provider, fetchedAt)
	if err != nil {
		if isForeignKeyViolationOn(err, "track_lyrics_track_id_fkey") {
			return domain.ErrTrackNotFound
		}
		return fmt.Errorf("upsert lyrics: %w", err)
	}
	return nil
}
