package postgres

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"music-player-backend/internal/domain"
)

var _ domain.PlaylistRepository = (*Store)(nil)

// ListPlaylists returns the user's own playlists together with every
// collaborative playlist, ordered by updated_at DESC, id DESC.
func (s *Store) ListPlaylists(ctx context.Context, userID uuid.UUID) ([]domain.Playlist, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT p.id,
		       p.owner_id,
		       u.username,
		       p.title,
		       p.is_collaborative,
		       (SELECT count(*) FROM playlist_tracks pt WHERE pt.playlist_id = p.id),
		       p.created_at,
		       p.updated_at
		FROM playlists p
		JOIN users u ON u.id = p.owner_id
		WHERE p.owner_id = $1 OR p.is_collaborative = true
		ORDER BY p.updated_at DESC, p.id DESC
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("list playlists: %w", err)
	}
	defer rows.Close()

	items := make([]domain.Playlist, 0)
	for rows.Next() {
		var item domain.Playlist
		if err := rows.Scan(
			&item.ID,
			&item.OwnerID,
			&item.OwnerUsername,
			&item.Title,
			&item.IsCollaborative,
			&item.TrackCount,
			&item.CreatedAt,
			&item.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan playlist: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate playlists: %w", err)
	}
	return items, nil
}

// CreatePlaylist creates a playlist owned by ownerID.
func (s *Store) CreatePlaylist(
	ctx context.Context,
	ownerID uuid.UUID,
	input domain.PlaylistCreateInput,
) (domain.Playlist, error) {
	normalized, err := input.Normalize()
	if err != nil {
		return domain.Playlist{}, err
	}

	id, err := uuid.NewV7()
	if err != nil {
		return domain.Playlist{}, fmt.Errorf("generate playlist id: %w", err)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.Playlist{}, fmt.Errorf("begin playlist creation transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var ownerUsername string
	err = tx.QueryRow(ctx, `
		SELECT username
		FROM users
		WHERE id = $1
	`, ownerID).Scan(&ownerUsername)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Playlist{}, domain.ErrUserNotFound
		}
		return domain.Playlist{}, fmt.Errorf("load playlist owner: %w", err)
	}

	now := time.Now().UTC()
	var (
		createdAt time.Time
		updatedAt time.Time
	)
	err = tx.QueryRow(ctx, `
		INSERT INTO playlists (id, owner_id, title, is_collaborative, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $5)
		RETURNING created_at, updated_at
	`, id, ownerID, normalized.Title, normalized.IsCollaborative, now).Scan(&createdAt, &updatedAt)
	if err != nil {
		if isForeignKeyViolationOn(err, "playlists_owner_id_fkey") {
			return domain.Playlist{}, domain.ErrUserNotFound
		}
		return domain.Playlist{}, fmt.Errorf("insert playlist: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.Playlist{}, fmt.Errorf("commit playlist creation transaction: %w", err)
	}

	return domain.Playlist{
		ID:              id,
		OwnerID:         ownerID,
		OwnerUsername:   ownerUsername,
		Title:           normalized.Title,
		IsCollaborative: normalized.IsCollaborative,
		TrackCount:      0,
		CreatedAt:       createdAt,
		UpdatedAt:       updatedAt,
	}, nil
}

// GetPlaylist returns a playlist with its ordered tracks. A private playlist
// is visible only to its owner; a collaborative playlist is visible to any
// authenticated user.
func (s *Store) GetPlaylist(
	ctx context.Context,
	userID, playlistID uuid.UUID,
) (domain.PlaylistDetail, error) {
	var detail domain.PlaylistDetail
	err := s.pool.QueryRow(ctx, `
		SELECT p.id,
		       p.owner_id,
		       u.username,
		       p.title,
		       p.is_collaborative,
		       p.created_at,
		       p.updated_at
		FROM playlists p
		JOIN users u ON u.id = p.owner_id
		WHERE p.id = $1
	`, playlistID).Scan(
		&detail.ID,
		&detail.OwnerID,
		&detail.OwnerUsername,
		&detail.Title,
		&detail.IsCollaborative,
		&detail.CreatedAt,
		&detail.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.PlaylistDetail{}, domain.ErrPlaylistNotFound
		}
		return domain.PlaylistDetail{}, fmt.Errorf("load playlist: %w", err)
	}
	if detail.OwnerID != userID && !detail.IsCollaborative {
		return domain.PlaylistDetail{}, domain.ErrPlaylistForbidden
	}

	rows, err := s.pool.Query(ctx, `
		SELECT t.id,
		       t.artist,
		       t.title,
		       t.album,
		       t.duration_sec,
		       t.cover_url,
		       pt.position,
		       pt.added_by,
		       pt.added_at
		FROM playlist_tracks pt
		JOIN tracks t ON t.id = pt.track_id
		WHERE pt.playlist_id = $1
		ORDER BY pt.position ASC, pt.added_at ASC, pt.track_id ASC
	`, playlistID)
	if err != nil {
		return domain.PlaylistDetail{}, fmt.Errorf("list playlist tracks: %w", err)
	}

	detail.Tracks = make([]domain.PlaylistTrack, 0)
	for rows.Next() {
		track := domain.PlaylistTrack{
			Sources: make([]domain.TrackSource, 0),
		}
		if err := rows.Scan(
			&track.TrackID,
			&track.Artist,
			&track.Title,
			&track.Album,
			&track.DurationSec,
			&track.CoverURL,
			&track.Position,
			&track.AddedBy,
			&track.AddedAt,
		); err != nil {
			rows.Close()
			return domain.PlaylistDetail{}, fmt.Errorf("scan playlist track: %w", err)
		}
		detail.Tracks = append(detail.Tracks, track)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return domain.PlaylistDetail{}, fmt.Errorf("iterate playlist tracks: %w", err)
	}
	rows.Close()

	if err := s.loadPlaylistTrackSources(ctx, detail.Tracks); err != nil {
		return domain.PlaylistDetail{}, err
	}
	detail.TrackCount = len(detail.Tracks)
	return detail, nil
}

// loadPlaylistTrackSources loads canonical provider sources for tracks in a
// single batch and appends them in a stable (provider, external_id) order.
func (s *Store) loadPlaylistTrackSources(ctx context.Context, tracks []domain.PlaylistTrack) error {
	if len(tracks) == 0 {
		return nil
	}

	placeholders := make([]string, 0, len(tracks))
	args := make([]any, 0, len(tracks))
	indexByTrack := make(map[uuid.UUID]int, len(tracks))
	for i := range tracks {
		args = append(args, tracks[i].TrackID)
		placeholders = append(placeholders, "$"+strconv.Itoa(i+1))
		indexByTrack[tracks[i].TrackID] = i
		if tracks[i].Sources == nil {
			tracks[i].Sources = make([]domain.TrackSource, 0)
		}
	}

	rows, err := s.pool.Query(ctx, `
		SELECT track_id, provider, external_id
		FROM track_sources
		WHERE track_id IN (`+strings.Join(placeholders, ", ")+`)
		ORDER BY track_id ASC, provider ASC, external_id ASC, id ASC
	`, args...)
	if err != nil {
		return fmt.Errorf("list playlist track sources: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			trackID    uuid.UUID
			provider   string
			externalID string
		)
		if err := rows.Scan(&trackID, &provider, &externalID); err != nil {
			return fmt.Errorf("scan playlist track source: %w", err)
		}
		index, ok := indexByTrack[trackID]
		if !ok {
			continue
		}
		tracks[index].Sources = append(tracks[index].Sources, domain.TrackSource{
			Provider:   domain.Provider(provider),
			ExternalID: externalID,
		})
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate playlist track sources: %w", err)
	}
	return nil
}

// UpdatePlaylist updates title and/or collaboration flag. Only the owner may
// update a playlist.
func (s *Store) UpdatePlaylist(
	ctx context.Context,
	userID, playlistID uuid.UUID,
	input domain.PlaylistUpdateInput,
) (domain.Playlist, error) {
	normalized, err := input.Normalize()
	if err != nil {
		return domain.Playlist{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.Playlist{}, fmt.Errorf("begin playlist update transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var (
		playlist        domain.Playlist
		currentTitle    string
		isCollaborative bool
	)
	err = tx.QueryRow(ctx, `
		SELECT p.id, p.owner_id, u.username, p.title, p.is_collaborative, p.created_at
		FROM playlists p
		JOIN users u ON u.id = p.owner_id
		WHERE p.id = $1
		FOR UPDATE OF p
	`, playlistID).Scan(
		&playlist.ID,
		&playlist.OwnerID,
		&playlist.OwnerUsername,
		&currentTitle,
		&isCollaborative,
		&playlist.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Playlist{}, domain.ErrPlaylistNotFound
		}
		return domain.Playlist{}, fmt.Errorf("lock playlist for update: %w", err)
	}
	if playlist.OwnerID != userID {
		return domain.Playlist{}, domain.ErrPlaylistForbidden
	}

	playlist.Title = currentTitle
	if normalized.Title != nil {
		playlist.Title = *normalized.Title
	}
	playlist.IsCollaborative = isCollaborative
	if normalized.IsCollaborative != nil {
		playlist.IsCollaborative = *normalized.IsCollaborative
	}

	now := time.Now().UTC()
	err = tx.QueryRow(ctx, `
		UPDATE playlists
		SET title = $2, is_collaborative = $3, updated_at = $4
		WHERE id = $1
		RETURNING updated_at
	`, playlistID, playlist.Title, playlist.IsCollaborative, now).Scan(&playlist.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Playlist{}, domain.ErrPlaylistNotFound
		}
		return domain.Playlist{}, fmt.Errorf("update playlist: %w", err)
	}

	if err := tx.QueryRow(ctx, `
		SELECT count(*)
		FROM playlist_tracks
		WHERE playlist_id = $1
	`, playlistID).Scan(&playlist.TrackCount); err != nil {
		return domain.Playlist{}, fmt.Errorf("count playlist tracks: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.Playlist{}, fmt.Errorf("commit playlist update transaction: %w", err)
	}
	return playlist, nil
}

// DeletePlaylist deletes a playlist owned by userID. Playlist track rows are
// removed by ON DELETE CASCADE.
func (s *Store) DeletePlaylist(ctx context.Context, userID, playlistID uuid.UUID) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin playlist deletion transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var ownerID uuid.UUID
	err = tx.QueryRow(ctx, `
		SELECT owner_id
		FROM playlists
		WHERE id = $1
		FOR UPDATE
	`, playlistID).Scan(&ownerID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrPlaylistNotFound
		}
		return fmt.Errorf("lock playlist for deletion: %w", err)
	}
	if ownerID != userID {
		return domain.ErrPlaylistForbidden
	}

	if _, err := tx.Exec(ctx, `DELETE FROM playlists WHERE id = $1`, playlistID); err != nil {
		return fmt.Errorf("delete playlist: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit playlist deletion transaction: %w", err)
	}
	return nil
}

// AddTrackToPlaylist appends a canonical track to a playlist. The owner or,
// for a collaborative playlist, any authenticated user may add tracks. Track
// positions start at 1 and stay contiguous.
func (s *Store) AddTrackToPlaylist(
	ctx context.Context,
	userID, playlistID uuid.UUID,
	input domain.PlaylistAddTrackInput,
) (domain.PlaylistTrackAdded, error) {
	if err := input.Validate(); err != nil {
		return domain.PlaylistTrackAdded{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.PlaylistTrackAdded{}, fmt.Errorf("begin playlist track addition transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var (
		ownerID         uuid.UUID
		isCollaborative bool
	)
	err = tx.QueryRow(ctx, `
		SELECT owner_id, is_collaborative
		FROM playlists
		WHERE id = $1
		FOR UPDATE
	`, playlistID).Scan(&ownerID, &isCollaborative)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.PlaylistTrackAdded{}, domain.ErrPlaylistNotFound
		}
		return domain.PlaylistTrackAdded{}, fmt.Errorf("lock playlist for track addition: %w", err)
	}
	if ownerID != userID && !isCollaborative {
		return domain.PlaylistTrackAdded{}, domain.ErrPlaylistForbidden
	}

	var trackExists bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM tracks WHERE id = $1)
	`, input.TrackID).Scan(&trackExists); err != nil {
		return domain.PlaylistTrackAdded{}, fmt.Errorf("check track existence: %w", err)
	}
	if !trackExists {
		return domain.PlaylistTrackAdded{}, domain.ErrTrackNotFound
	}

	var alreadyExists bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM playlist_tracks
			WHERE playlist_id = $1 AND track_id = $2
		)
	`, playlistID, input.TrackID).Scan(&alreadyExists); err != nil {
		return domain.PlaylistTrackAdded{}, fmt.Errorf("check playlist track existence: %w", err)
	}
	if alreadyExists {
		return domain.PlaylistTrackAdded{}, domain.ErrPlaylistTrackExists
	}

	var lastPosition int
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(max(position), 0)
		FROM playlist_tracks
		WHERE playlist_id = $1
	`, playlistID).Scan(&lastPosition); err != nil {
		return domain.PlaylistTrackAdded{}, fmt.Errorf("load last playlist position: %w", err)
	}
	position := lastPosition + 1

	now := time.Now().UTC()
	if _, err := tx.Exec(ctx, `
		INSERT INTO playlist_tracks (playlist_id, track_id, added_by, position, added_at)
		VALUES ($1, $2, $3, $4, $5)
	`, playlistID, input.TrackID, userID, position, now); err != nil {
		switch {
		case isUniqueViolationOn(err, "playlist_tracks_pkey"):
			return domain.PlaylistTrackAdded{}, domain.ErrPlaylistTrackExists
		case isForeignKeyViolationOn(err, "playlist_tracks_track_id_fkey"):
			return domain.PlaylistTrackAdded{}, domain.ErrTrackNotFound
		case isForeignKeyViolationOn(err, "playlist_tracks_added_by_fkey"):
			return domain.PlaylistTrackAdded{}, domain.ErrUserNotFound
		case isForeignKeyViolationOn(err, "playlist_tracks_playlist_id_fkey"):
			return domain.PlaylistTrackAdded{}, domain.ErrPlaylistNotFound
		default:
			return domain.PlaylistTrackAdded{}, fmt.Errorf("insert playlist track: %w", err)
		}
	}

	if _, err := tx.Exec(ctx, `
		UPDATE playlists
		SET updated_at = $2
		WHERE id = $1
	`, playlistID, now); err != nil {
		return domain.PlaylistTrackAdded{}, fmt.Errorf("touch playlist after track addition: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.PlaylistTrackAdded{}, fmt.Errorf("commit playlist track addition transaction: %w", err)
	}
	return domain.PlaylistTrackAdded{
		TrackID:  input.TrackID,
		Position: position,
	}, nil
}

// RemoveTrackFromPlaylist removes a track and renumbers the remaining track
// positions starting from 1. The owner or, for a collaborative playlist, any
// authenticated user may remove tracks.
func (s *Store) RemoveTrackFromPlaylist(
	ctx context.Context,
	userID, playlistID, trackID uuid.UUID,
) error {
	if trackID == uuid.Nil {
		return fmt.Errorf("%w: track_id is required", domain.ErrValidation)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin playlist track removal transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var (
		ownerID         uuid.UUID
		isCollaborative bool
	)
	err = tx.QueryRow(ctx, `
		SELECT owner_id, is_collaborative
		FROM playlists
		WHERE id = $1
		FOR UPDATE
	`, playlistID).Scan(&ownerID, &isCollaborative)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrPlaylistNotFound
		}
		return fmt.Errorf("lock playlist for track removal: %w", err)
	}
	if ownerID != userID && !isCollaborative {
		return domain.ErrPlaylistForbidden
	}

	tag, err := tx.Exec(ctx, `
		DELETE FROM playlist_tracks
		WHERE playlist_id = $1 AND track_id = $2
	`, playlistID, trackID)
	if err != nil {
		return fmt.Errorf("delete playlist track: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrPlaylistTrackNotFound
	}

	if _, err := tx.Exec(ctx, `
		WITH ordered AS (
			SELECT track_id,
			       row_number() OVER (ORDER BY position ASC, added_at ASC, track_id ASC) AS new_position
			FROM playlist_tracks
			WHERE playlist_id = $1
		)
		UPDATE playlist_tracks AS pt
		SET position = ordered.new_position::int
		FROM ordered
		WHERE pt.playlist_id = $1
		  AND pt.track_id = ordered.track_id
		  AND pt.position <> ordered.new_position
	`, playlistID); err != nil {
		return fmt.Errorf("renumber playlist tracks: %w", err)
	}

	now := time.Now().UTC()
	if _, err := tx.Exec(ctx, `
		UPDATE playlists
		SET updated_at = $2
		WHERE id = $1
	`, playlistID, now); err != nil {
		return fmt.Errorf("touch playlist after track removal: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit playlist track removal transaction: %w", err)
	}
	return nil
}
