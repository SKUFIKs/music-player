package domain

import (
	"fmt"
	"time"

	"github.com/google/uuid"
)

const (
	// DefaultLikesLimit is the page size used when the client omits limit.
	DefaultLikesLimit = 50
	// MaxLikesLimit is the largest page size accepted by the library API.
	MaxLikesLimit = 100
)

// TrackSource is a stable provider identifier bound to a canonical track.
// It never contains temporary stream URLs.
type TrackSource struct {
	Provider   Provider
	ExternalID string
}

// LikedTrack is a canonical track liked by a user together with the moment
// the like was last set and all attached provider sources.
type LikedTrack struct {
	TrackID     uuid.UUID
	Artist      string
	Title       string
	Album       string
	DurationSec int
	CoverURL    string
	LikedAt     time.Time
	Sources     []TrackSource
}

// ValidateLikesPagination checks limit/offset rules shared by the HTTP
// transport and persistence implementations.
func ValidateLikesPagination(limit, offset int) error {
	if limit < 1 || limit > MaxLikesLimit {
		return fmt.Errorf("%w: limit must be between 1 and %d", ErrValidation, MaxLikesLimit)
	}
	if offset < 0 {
		return fmt.Errorf("%w: offset must be greater than or equal to 0", ErrValidation)
	}
	return nil
}
