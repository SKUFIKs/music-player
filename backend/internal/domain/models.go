package domain

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

type Role string

const (
	RoleAdmin Role = "admin"
	RoleUser  Role = "user"
)

func (r Role) Valid() bool {
	return r == RoleAdmin || r == RoleUser
}

type User struct {
	ID           uuid.UUID
	Username     string
	PasswordHash string
	Role         Role
	CreatedAt    time.Time
}

type InviteCode struct {
	Code      string
	CreatedBy *uuid.UUID
	UsedBy    *uuid.UUID
	ExpiresAt time.Time
	UsedAt    *time.Time
	CreatedAt time.Time
}

func (i InviteCode) IsUsed() bool {
	return i.UsedAt != nil
}

func (i InviteCode) IsExpired(now time.Time) bool {
	return !now.Before(i.ExpiresAt)
}

type RefreshToken struct {
	ID         uuid.UUID
	FamilyID   uuid.UUID
	UserID     uuid.UUID
	TokenHash  string
	DeviceName string
	ExpiresAt  time.Time
	RevokedAt  *time.Time
	CreatedAt  time.Time
}

type Provider string

const (
	ProviderYTMusic    Provider = "yt_music"
	ProviderSoundCloud Provider = "soundcloud"
)

func (p Provider) Valid() bool {
	return p == ProviderYTMusic || p == ProviderSoundCloud
}

type Track struct {
	ID          uuid.UUID
	Artist      string
	Title       string
	Album       string
	DurationSec int
	CoverURL    string
	Tags        []string
	CreatedAt   time.Time
}

type TrackResolveInput struct {
	Provider    Provider
	ExternalID  string
	Artist      string
	Title       string
	Album       string
	DurationSec int
	CoverURL    string
}

func (in TrackResolveInput) Validate() error {
	var problems []string
	switch {
	case !in.Provider.Valid():
		problems = append(problems, "provider must be yt_music or soundcloud")
	case strings.TrimSpace(in.ExternalID) == "":
		problems = append(problems, "external_id is required")
	}
	if strings.TrimSpace(in.Artist) == "" {
		problems = append(problems, "artist is required")
	}
	if strings.TrimSpace(in.Title) == "" {
		problems = append(problems, "title is required")
	}
	if in.DurationSec <= 0 {
		problems = append(problems, "duration_sec must be positive")
	}
	if len(problems) > 0 {
		return fmt.Errorf("%w: %s", ErrValidation, strings.Join(problems, "; "))
	}
	return nil
}

type Reaction int8

const (
	ReactionDislike Reaction = -1
	ReactionNone    Reaction = 0
	ReactionLike    Reaction = 1
)

func (r Reaction) Valid() bool {
	return r == ReactionDislike || r == ReactionNone || r == ReactionLike
}

type EventType string

const (
	EventPlayComplete EventType = "play_complete"
	EventSkip         EventType = "skip"
	EventRepeat       EventType = "repeat"
	EventLike         EventType = "like"
	EventDislike      EventType = "dislike"
	EventSoftSkip     EventType = "soft_skip"
	// EventAddToPlaylist is emitted when a user adds a track to a playlist.
	EventAddToPlaylist EventType = "add_to_playlist"
)

func (t EventType) Valid() bool {
	switch t {
	case EventPlayComplete, EventSkip, EventSoftSkip, EventRepeat, EventLike, EventDislike, EventAddToPlaylist:
		return true
	default:
		return false
	}
}

// NormalizeEventType maps external/legacy event names to canonical storage
// values. In particular, the Stage 4 `complete` event is stored as
// `play_complete` so existing analytics keep working.
func NormalizeEventType(t EventType) EventType {
	if t == EventType("complete") {
		return EventPlayComplete
	}
	return t
}

type ListeningEventInput struct {
	TrackID       uuid.UUID
	EventType     EventType
	ListenPercent int
	ListenedMs    int
	DurationMs    int
	OccurredAt    time.Time
	SessionID     *uuid.UUID
	// RecommendationID optionally attributes the event to a served
	// recommendation impression. It is persisted only when the impression is
	// valid for the user and track.
	RecommendationID *uuid.UUID
}

func (e ListeningEventInput) Validate() error {
	var problems []string
	if e.TrackID == uuid.Nil {
		problems = append(problems, "track_id is required")
	}
	if !NormalizeEventType(e.EventType).Valid() {
		problems = append(problems, "event_type is invalid")
	}
	if e.ListenPercent < 0 || e.ListenPercent > 100 {
		problems = append(problems, "listen_percent must be between 0 and 100")
	}
	if e.ListenedMs < 0 {
		problems = append(problems, "listened_ms must not be negative")
	}
	if e.DurationMs < 0 {
		problems = append(problems, "duration_ms must not be negative")
	}
	if e.OccurredAt.IsZero() {
		problems = append(problems, "occurred_at is required")
	}
	if len(problems) > 0 {
		return fmt.Errorf("%w: %s", ErrValidation, strings.Join(problems, "; "))
	}
	return nil
}
