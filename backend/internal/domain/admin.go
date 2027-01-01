package domain

import (
	"fmt"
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

// AdminOverview is the aggregate listening analytics payload for admins.
type AdminOverview struct {
	GeneratedAt time.Time
	Period      AdminPeriod
	Summary     AdminSummary
	Daily       []AdminDailyStat
	EventTypes  []AdminEventTypeStat
	TopTracks   []AdminTopTrack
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
