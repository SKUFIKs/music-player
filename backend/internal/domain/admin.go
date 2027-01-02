package domain

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	// DefaultAdminDays is the default reporting period for admin overview.
	DefaultAdminDays = 30
	// MaxAdminDays is the largest reporting period accepted by admin overview.
	MaxAdminDays = 365

	// DefaultAdminInviteLimit is the default page size for the admin invite list.
	DefaultAdminInviteLimit = 20
	// MaxAdminInviteLimit is the largest page size accepted by the admin invite list.
	MaxAdminInviteLimit = 100

	// DefaultAdminListeningLimit is the default page size for listening events.
	DefaultAdminListeningLimit = 25
	// MaxAdminListeningLimit is the largest page size accepted for listening events.
	MaxAdminListeningLimit = 100
	// MaxAdminListeningSearchLen limits the free-text event filter length.
	MaxAdminListeningSearchLen = 100
)

// ValidateAdminDays checks the days query parameter of the admin overview.
func ValidateAdminDays(days int) error {
	if days < 1 || days > MaxAdminDays {
		return fmt.Errorf("%w: days must be between 1 and %d", ErrValidation, MaxAdminDays)
	}
	return nil
}

// ValidateAdminInvitePagination checks limit/offset for the admin invite list.
func ValidateAdminInvitePagination(limit, offset int) error {
	if limit < 1 || limit > MaxAdminInviteLimit {
		return fmt.Errorf("%w: limit must be between 1 and %d", ErrValidation, MaxAdminInviteLimit)
	}
	if offset < 0 {
		return fmt.Errorf("%w: offset must be greater than or equal to 0", ErrValidation)
	}
	return nil
}

// AdminListeningEventFilter describes a page of raw listening events.
type AdminListeningEventFilter struct {
	Days      int
	Limit     int
	Offset    int
	EventType string
	Search    string
}

// Normalize trims free-text fields.
func (f AdminListeningEventFilter) Normalize() AdminListeningEventFilter {
	f.EventType = strings.TrimSpace(f.EventType)
	f.Search = strings.TrimSpace(f.Search)
	return f
}

// Validate checks filters for the admin listening-events page.
func (f AdminListeningEventFilter) Validate() error {
	if err := ValidateAdminDays(f.Days); err != nil {
		return err
	}
	if f.Limit < 1 || f.Limit > MaxAdminListeningLimit {
		return fmt.Errorf("%w: limit must be between 1 and %d", ErrValidation, MaxAdminListeningLimit)
	}
	if f.Offset < 0 {
		return fmt.Errorf("%w: offset must be greater than or equal to 0", ErrValidation)
	}
	if f.EventType != "" && !EventType(f.EventType).Valid() {
		return fmt.Errorf("%w: event_type is invalid", ErrValidation)
	}
	if len([]rune(f.Search)) > MaxAdminListeningSearchLen {
		return fmt.Errorf("%w: search must be at most %d characters", ErrValidation, MaxAdminListeningSearchLen)
	}
	return nil
}

// AdminOverview is the aggregate listening analytics payload for admins.
type AdminOverview struct {
	GeneratedAt time.Time
	Period      AdminPeriod
	Summary     AdminSummary
	Daily       []AdminDailyStat
	Hourly      []AdminHourlyStat
	EventTypes  []AdminEventTypeStat
	TopTracks   []AdminTopTrack
	TopArtists  []AdminTopArtist
}

type AdminPeriod struct {
	Days int
	From time.Time
	To   time.Time
}

type AdminSummary struct {
	TotalUsers       int
	NewUsers         int
	ActiveListeners  int
	TotalEvents      int
	PlayComplete     int
	Skips            int
	Repeats          int
	Likes            int
	Dislikes         int
	CompletionRate   float64
	SkipRate         float64
	ListeningMinutes float64
	TotalTracks      int
	TotalPlaylists   int
}

type AdminDailyStat struct {
	Date             string
	Events           int
	ActiveListeners  int
	PlayComplete     int
	Skips            int
	Repeats          int
	Likes            int
	Dislikes         int
	ListeningMinutes float64
}

type AdminHourlyStat struct {
	Hour             int
	Events           int
	ActiveListeners  int
	ListeningMinutes float64
}

type AdminEventTypeStat struct {
	EventType EventType
	Count     int
	Share     float64
}

type AdminTopTrack struct {
	TrackID          uuid.UUID
	Artist           string
	Title            string
	Events           int
	PlayComplete     int
	Skips            int
	Repeats          int
	Likes            int
	Dislikes         int
	UniqueListeners  int
	ListeningMinutes float64
}

type AdminTopArtist struct {
	Artist           string
	Events           int
	PlayComplete     int
	Skips            int
	UniqueListeners  int
	ListeningMinutes float64
}

// AdminListeningEvent is one raw listening event shown in the admin UI.
type AdminListeningEvent struct {
	ID               int64
	CreatedAt        time.Time
	UserID           uuid.UUID
	Username         string
	TrackID          uuid.UUID
	Artist           string
	Title            string
	EventType        EventType
	ListenPercent    int
	RecommendationID *uuid.UUID
}

type AdminListeningEventPage struct {
	Items  []AdminListeningEvent
	Total  int
	Limit  int
	Offset int
}

// AdminListeningExportRow is one CSV row of listening-event export.
type AdminListeningExportRow struct {
	EventID          int64
	CreatedAt        time.Time
	UserID           uuid.UUID
	Username         string
	TrackID          uuid.UUID
	Artist           string
	Title            string
	EventType        EventType
	ListenPercent    int
	RecommendationID *uuid.UUID
}

// AdminRecommendationExportRow is one CSV row of recommendation export.
type AdminRecommendationExportRow struct {
	ShownAt          time.Time
	UserID           uuid.UUID
	Username         string
	RecommendationID uuid.UUID
	BatchID          uuid.UUID
	TrackID          *uuid.UUID
	Artist           string
	Title            string
	SourceBucket     RecoBucket
	GraphProvider    RecoProvider
	RankPosition     int
	PredictedScore   float64
	PlayComplete     int
	Skips            int
	Likes            int
	Dislikes         int
}

type AdminInvitePage struct {
	Items  []AdminInviteItem
	Total  int
	Limit  int
	Offset int
}

type AdminInviteItem struct {
	Code              string
	Status            string
	CreatedByUsername string
	UsedByUsername    *string
	ExpiresAt         time.Time
	UsedAt            *time.Time
	CreatedAt         time.Time
}
