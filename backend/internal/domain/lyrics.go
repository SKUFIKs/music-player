package domain

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// LyricsProviderLRCLIB is the provider identifier for lyrics fetched from
// LRCLIB and stored in the local cache.
const LyricsProviderLRCLIB = "lrclib"

// TrackLyrics is cached lyrics for a canonical track. SyncedLyrics and
// PlainLyrics may legitimately be empty (for example for instrumental tracks
// or a cached "not found" result); such results are cached to avoid repeated
// external requests.
type TrackLyrics struct {
	TrackID      uuid.UUID
	SyncedLyrics string
	PlainLyrics  string
	Instrumental bool
	Provider     string
	FetchedAt    time.Time
}

// Validate checks the cache record invariants. Lyric texts themselves are
// intentionally not validated or trimmed: empty values are valid cached
// results, and whitespace in synced LRC texts is significant.
func (l TrackLyrics) Validate() error {
	var problems []string
	if l.TrackID == uuid.Nil {
		problems = append(problems, "track_id is required")
	}
	if strings.TrimSpace(l.Provider) == "" {
		problems = append(problems, "provider is required")
	}
	if len(problems) > 0 {
		return fmt.Errorf("%w: %s", ErrValidation, strings.Join(problems, "; "))
	}
	return nil
}
