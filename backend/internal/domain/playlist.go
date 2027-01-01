package domain

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	// PlaylistTitleMinLength is the minimum trimmed playlist title length in
	// Unicode characters.
	PlaylistTitleMinLength = 1
	// PlaylistTitleMaxLength is the maximum trimmed playlist title length in
	// Unicode characters.
	PlaylistTitleMaxLength = 200
	// FirstPlaylistPosition is the first track position inside a playlist.
	FirstPlaylistPosition = 1
)

var (
	ErrPlaylistNotFound      = errors.New("playlist not found")
	ErrPlaylistForbidden     = errors.New("playlist access forbidden")
	ErrPlaylistTrackExists   = errors.New("track already exists in playlist")
	ErrPlaylistTrackNotFound = errors.New("track not found in playlist")
)

// Playlist is a summary of a personal or collaborative playlist.
type Playlist struct {
	ID              uuid.UUID
	OwnerID         uuid.UUID
	OwnerUsername   string
	Title           string
	IsCollaborative bool
	TrackCount      int
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// PlaylistTrack is an ordered canonical track entry inside a playlist.
// Sources never contain temporary stream URLs.
type PlaylistTrack struct {
	TrackID     uuid.UUID
	Artist      string
	Title       string
	Album       string
	DurationSec int
	CoverURL    string
	Position    int
	AddedBy     *uuid.UUID
	AddedAt     time.Time
	Sources     []TrackSource
}

// PlaylistDetail is a playlist together with its ordered tracks.
type PlaylistDetail struct {
	Playlist
	Tracks []PlaylistTrack
}

// PlaylistCreateInput is the payload for creating a playlist.
type PlaylistCreateInput struct {
	Title           string
	IsCollaborative bool
}

// Normalize trims and validates the playlist title.
func (in PlaylistCreateInput) Normalize() (PlaylistCreateInput, error) {
	title, err := NormalizePlaylistTitle(in.Title)
	if err != nil {
		return PlaylistCreateInput{}, err
	}
	in.Title = title
	return in, nil
}

// PlaylistUpdateInput is a partial playlist update. Nil fields are left
// unchanged.
type PlaylistUpdateInput struct {
	Title           *string
	IsCollaborative *bool
}

// Normalize validates that at least one field is present and trims/validates
// the title when provided.
func (in PlaylistUpdateInput) Normalize() (PlaylistUpdateInput, error) {
	if in.Title == nil && in.IsCollaborative == nil {
		return PlaylistUpdateInput{}, fmt.Errorf(
			"%w: at least one of title or is_collaborative is required",
			ErrValidation,
		)
	}
	if in.Title != nil {
		title, err := NormalizePlaylistTitle(*in.Title)
		if err != nil {
			return PlaylistUpdateInput{}, err
		}
		in.Title = &title
	}
	return in, nil
}

// PlaylistAddTrackInput is the payload for adding a canonical track to a
// playlist.
type PlaylistAddTrackInput struct {
	TrackID uuid.UUID
}

// Validate checks the input track identifier.
func (in PlaylistAddTrackInput) Validate() error {
	if in.TrackID == uuid.Nil {
		return fmt.Errorf("%w: track_id is required", ErrValidation)
	}
	return nil
}

// PlaylistTrackAdded is the result of adding a track to a playlist.
type PlaylistTrackAdded struct {
	TrackID  uuid.UUID
	Position int
}

// NormalizePlaylistTitle trims surrounding whitespace and validates that the
// title has between 1 and 200 characters.
func NormalizePlaylistTitle(raw string) (string, error) {
	if !utf8.ValidString(raw) {
		return "", fmt.Errorf("%w: title must be valid UTF-8", ErrValidation)
	}
	title := strings.TrimSpace(raw)
	length := utf8.RuneCountInString(title)
	if length < PlaylistTitleMinLength || length > PlaylistTitleMaxLength {
		return "", fmt.Errorf(
			"%w: title must be between %d and %d characters",
			ErrValidation,
			PlaylistTitleMinLength,
			PlaylistTitleMaxLength,
		)
	}
	return title, nil
}

// ValidatePlaylistPosition checks that a playlist track position is valid.
func ValidatePlaylistPosition(position int) error {
	if position < FirstPlaylistPosition {
		return fmt.Errorf(
			"%w: position must be at least %d",
			ErrValidation,
			FirstPlaylistPosition,
		)
	}
	return nil
}

// PlaylistRepository is the persistence contract for playlist operations.
type PlaylistRepository interface {
	ListPlaylists(ctx context.Context, userID uuid.UUID) ([]Playlist, error)
	CreatePlaylist(ctx context.Context, ownerID uuid.UUID, input PlaylistCreateInput) (Playlist, error)
	GetPlaylist(ctx context.Context, userID, playlistID uuid.UUID) (PlaylistDetail, error)
	UpdatePlaylist(ctx context.Context, userID, playlistID uuid.UUID, input PlaylistUpdateInput) (Playlist, error)
	DeletePlaylist(ctx context.Context, userID, playlistID uuid.UUID) error
	AddTrackToPlaylist(ctx context.Context, userID, playlistID uuid.UUID, input PlaylistAddTrackInput) (PlaylistTrackAdded, error)
	RemoveTrackFromPlaylist(ctx context.Context, userID, playlistID, trackID uuid.UUID) error
}
