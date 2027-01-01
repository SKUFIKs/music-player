package domain

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestNormalizePlaylistTitle(t *testing.T) {
	tests := []struct {
		name      string
		raw       string
		wantTitle string
		wantErr   bool
	}{
		{name: "simple", raw: "Road", wantTitle: "Road"},
		{name: "trims spaces", raw: "  Road trip \t\n", wantTitle: "Road trip"},
		{name: "single character", raw: "a", wantTitle: "a"},
		{name: "200 ascii characters", raw: strings.Repeat("a", 200), wantTitle: strings.Repeat("a", 200)},
		{name: "200 cyrillic characters", raw: strings.Repeat("я", 200), wantTitle: strings.Repeat("я", 200)},
		{name: "200 emoji", raw: strings.Repeat("🎵", 200), wantTitle: strings.Repeat("🎵", 200)},
		{name: "trimmed 200 characters", raw: "  " + strings.Repeat("x", 200) + "  ", wantTitle: strings.Repeat("x", 200)},
		{name: "empty", raw: "", wantErr: true},
		{name: "whitespace only", raw: " \t\r\n ", wantErr: true},
		{name: "201 ascii characters", raw: strings.Repeat("a", 201), wantErr: true},
		{name: "201 cyrillic characters", raw: strings.Repeat("ж", 201), wantErr: true},
		{name: "201 emoji", raw: strings.Repeat("🎵", 201), wantErr: true},
		{name: "invalid utf8", raw: string([]byte{'a', 0xff}), wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NormalizePlaylistTitle(tc.raw)
			if tc.wantErr {
				if !errors.Is(err, ErrValidation) {
					t.Fatalf("NormalizePlaylistTitle() error = %v, want ErrValidation", err)
				}
				if got != "" {
					t.Fatalf("NormalizePlaylistTitle() result = %q, want empty on error", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("NormalizePlaylistTitle() error = %v", err)
			}
			if got != tc.wantTitle {
				t.Fatalf("NormalizePlaylistTitle() = %q, want %q", got, tc.wantTitle)
			}
		})
	}
}

func TestPlaylistCreateInputNormalize(t *testing.T) {
	got, err := (PlaylistCreateInput{
		Title:           "  Chill mix  ",
		IsCollaborative: true,
	}).Normalize()
	if err != nil {
		t.Fatalf("Normalize() error = %v", err)
	}
	if got.Title != "Chill mix" {
		t.Errorf("Title = %q, want Chill mix", got.Title)
	}
	if !got.IsCollaborative {
		t.Error("IsCollaborative = false, want true")
	}

	for _, raw := range []string{"", "   ", strings.Repeat("x", 201)} {
		if _, err := (PlaylistCreateInput{Title: raw}).Normalize(); !errors.Is(err, ErrValidation) {
			t.Errorf("Normalize(%q) error = %v, want ErrValidation", raw, err)
		}
	}
}

func TestPlaylistUpdateInputNormalize(t *testing.T) {
	title := "  New title  "
	got, err := (PlaylistUpdateInput{Title: &title}).Normalize()
	if err != nil {
		t.Fatalf("Normalize(title) error = %v", err)
	}
	if got.Title == nil || *got.Title != "New title" {
		t.Fatalf("Title = %v, want New title", got.Title)
	}
	if got.IsCollaborative != nil {
		t.Errorf("IsCollaborative = %v, want nil", got.IsCollaborative)
	}
	// The original pointer must not be mutated.
	if title != "  New title  " {
		t.Errorf("source title mutated to %q", title)
	}

	flag := false
	got, err = (PlaylistUpdateInput{IsCollaborative: &flag}).Normalize()
	if err != nil {
		t.Fatalf("Normalize(flag) error = %v", err)
	}
	if got.Title != nil || got.IsCollaborative == nil || *got.IsCollaborative {
		t.Fatalf("Normalize(flag) = %+v, want only IsCollaborative=false", got)
	}

	if _, err := (PlaylistUpdateInput{}).Normalize(); !errors.Is(err, ErrValidation) {
		t.Fatalf("Normalize(empty) error = %v, want ErrValidation", err)
	}

	for _, raw := range []string{"", "  ", strings.Repeat("y", 201)} {
		raw := raw
		if _, err := (PlaylistUpdateInput{Title: &raw}).Normalize(); !errors.Is(err, ErrValidation) {
			t.Errorf("Normalize(title=%q) error = %v, want ErrValidation", raw, err)
		}
	}
}

func TestPlaylistAddTrackInputValidate(t *testing.T) {
	validID := uuid.MustParse("33333333-3333-7333-8333-333333333333")
	if err := (PlaylistAddTrackInput{TrackID: validID}).Validate(); err != nil {
		t.Fatalf("Validate(valid) error = %v", err)
	}
	if err := (PlaylistAddTrackInput{}).Validate(); !errors.Is(err, ErrValidation) {
		t.Fatalf("Validate(empty) error = %v, want ErrValidation", err)
	}
}

func TestValidatePlaylistPosition(t *testing.T) {
	for _, position := range []int{1, 2, 100} {
		if err := ValidatePlaylistPosition(position); err != nil {
			t.Errorf("ValidatePlaylistPosition(%d) error = %v", position, err)
		}
	}
	for _, position := range []int{0, -1, -100} {
		if err := ValidatePlaylistPosition(position); !errors.Is(err, ErrValidation) {
			t.Errorf("ValidatePlaylistPosition(%d) error = %v, want ErrValidation", position, err)
		}
	}
}

func TestPlaylistModels(t *testing.T) {
	addedBy := uuid.MustParse("11111111-1111-7111-8111-111111111111")
	track := PlaylistTrack{
		TrackID:  uuid.MustParse("33333333-3333-7333-8333-333333333333"),
		Artist:   "Artist",
		Title:    "Title",
		Position: 1,
		AddedBy:  &addedBy,
		Sources:  []TrackSource{{Provider: ProviderYTMusic, ExternalID: "ext"}},
	}
	detail := PlaylistDetail{
		Playlist: Playlist{
			Title:      "Road",
			TrackCount: 1,
		},
		Tracks: []PlaylistTrack{track},
	}
	if detail.Title != "Road" || detail.TrackCount != 1 {
		t.Errorf("embedded Playlist fields not accessible: %+v", detail.Playlist)
	}
	if len(detail.Tracks) != 1 || detail.Tracks[0].AddedBy == nil || *detail.Tracks[0].AddedBy != addedBy {
		t.Errorf("detail.Tracks = %+v, want preserved track", detail.Tracks)
	}
	if !errors.Is(ErrPlaylistNotFound, ErrPlaylistNotFound) ||
		!errors.Is(ErrPlaylistForbidden, ErrPlaylistForbidden) ||
		!errors.Is(ErrPlaylistTrackExists, ErrPlaylistTrackExists) ||
		!errors.Is(ErrPlaylistTrackNotFound, ErrPlaylistTrackNotFound) {
		t.Fatal("playlist sentinel errors are not distinct")
	}
}
