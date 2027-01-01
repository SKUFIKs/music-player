package domain

import (
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestValidateLikesPagination(t *testing.T) {
	tests := []struct {
		name    string
		limit   int
		offset  int
		wantErr bool
	}{
		{name: "defaults", limit: DefaultLikesLimit, offset: 0},
		{name: "minimum limit", limit: 1, offset: 0},
		{name: "maximum limit", limit: MaxLikesLimit, offset: 0},
		{name: "large offset", limit: 10, offset: 100000},
		{name: "zero limit", limit: 0, offset: 0, wantErr: true},
		{name: "negative limit", limit: -1, offset: 0, wantErr: true},
		{name: "limit above maximum", limit: MaxLikesLimit + 1, offset: 0, wantErr: true},
		{name: "negative offset", limit: 10, offset: -1, wantErr: true},
		{name: "both invalid", limit: 0, offset: -5, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateLikesPagination(tt.limit, tt.offset)
			if tt.wantErr {
				if !errors.Is(err, ErrValidation) {
					t.Fatalf("ValidateLikesPagination(%d, %d) error = %v, want ErrValidation", tt.limit, tt.offset, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("ValidateLikesPagination(%d, %d) error = %v, want nil", tt.limit, tt.offset, err)
			}
		})
	}
}

func TestLikedTrackModel(t *testing.T) {
	trackID := uuid.MustParse("33333333-3333-7333-8333-333333333333")
	track := LikedTrack{
		TrackID:     trackID,
		Artist:      "Rick Astley",
		Title:       "Never Gonna Give You Up",
		Album:       "Whenever You Need Somebody",
		DurationSec: 213,
		CoverURL:    "https://example.com/cover.jpg",
		Sources: []TrackSource{
			{Provider: ProviderYTMusic, ExternalID: "dQw4w9WgXcQ"},
			{Provider: ProviderSoundCloud, ExternalID: "sc-1"},
		},
	}

	if track.TrackID != trackID {
		t.Errorf("TrackID = %s, want %s", track.TrackID, trackID)
	}
	if len(track.Sources) != 2 {
		t.Fatalf("Sources length = %d, want 2", len(track.Sources))
	}
	if !track.Sources[0].Provider.Valid() || !track.Sources[1].Provider.Valid() {
		t.Errorf("sources contain invalid provider: %+v", track.Sources)
	}
	if track.Sources[0].ExternalID != "dQw4w9WgXcQ" || track.Sources[1].ExternalID != "sc-1" {
		t.Errorf("sources = %+v, want preserved external ids", track.Sources)
	}
}
