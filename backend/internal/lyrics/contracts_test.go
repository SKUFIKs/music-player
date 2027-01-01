package lyrics

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

func TestTrackLyricsValidate(t *testing.T) {
	trackID := uuid.MustParse("33333333-3333-7333-8333-333333333333")
	tests := []struct {
		name    string
		lyrics  domain.TrackLyrics
		wantErr bool
	}{
		{
			name: "synced and plain lyrics",
			lyrics: domain.TrackLyrics{
				TrackID:      trackID,
				SyncedLyrics: "[00:01.00] line",
				PlainLyrics:  "line",
				Provider:     domain.LyricsProviderLRCLIB,
			},
		},
		{
			name: "empty lyrics are valid",
			lyrics: domain.TrackLyrics{
				TrackID:  trackID,
				Provider: domain.LyricsProviderLRCLIB,
			},
		},
		{
			name: "instrumental with empty lyrics is valid",
			lyrics: domain.TrackLyrics{
				TrackID:      trackID,
				Instrumental: true,
				Provider:     domain.LyricsProviderLRCLIB,
				FetchedAt:    time.Now().UTC(),
			},
		},
		{
			name: "nil track id",
			lyrics: domain.TrackLyrics{
				Provider: domain.LyricsProviderLRCLIB,
			},
			wantErr: true,
		},
		{
			name: "empty provider",
			lyrics: domain.TrackLyrics{
				TrackID: trackID,
			},
			wantErr: true,
		},
		{
			name: "whitespace provider",
			lyrics: domain.TrackLyrics{
				TrackID:  trackID,
				Provider: "   ",
			},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.lyrics.Validate()
			if tc.wantErr {
				if !errors.Is(err, domain.ErrValidation) {
					t.Fatalf("Validate() error = %v, want ErrValidation", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Validate() error = %v, want nil", err)
			}
		})
	}
}

func TestDomainLyricsProviderConstant(t *testing.T) {
	if domain.LyricsProviderLRCLIB != "lrclib" {
		t.Fatalf("LyricsProviderLRCLIB = %q, want lrclib", domain.LyricsProviderLRCLIB)
	}
	if providerLRCLIB != domain.LyricsProviderLRCLIB {
		t.Fatalf("providerLRCLIB = %q, want %q", providerLRCLIB, domain.LyricsProviderLRCLIB)
	}
}
