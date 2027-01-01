package domain

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestRoleValid(t *testing.T) {
	for _, role := range []Role{RoleAdmin, RoleUser} {
		if !role.Valid() {
			t.Errorf("Role(%q).Valid() = false, want true", role)
		}
	}
	if Role("guest").Valid() {
		t.Error(`Role("guest").Valid() = true, want false`)
	}
}

func TestInviteCodeState(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	usedAt := now.Add(-time.Hour)
	invite := InviteCode{ExpiresAt: now.Add(time.Hour)}
	if invite.IsUsed() {
		t.Error("unused invite reported as used")
	}
	if invite.IsExpired(now) {
		t.Error("unexpired invite reported as expired")
	}

	invite.UsedAt = &usedAt
	if !invite.IsUsed() {
		t.Error("used invite reported as unused")
	}

	invite.ExpiresAt = now
	if !invite.IsExpired(now) {
		t.Error("invite expiring exactly at now must be treated as expired")
	}
}

func TestProviderValid(t *testing.T) {
	for _, provider := range []Provider{ProviderYTMusic, ProviderSoundCloud} {
		if !provider.Valid() {
			t.Errorf("Provider(%q).Valid() = false, want true", provider)
		}
	}
	if Provider("spotify").Valid() {
		t.Error(`Provider("spotify").Valid() = true, want false`)
	}
}

func TestTrackResolveInputValidate(t *testing.T) {
	valid := TrackResolveInput{
		Provider:    ProviderYTMusic,
		ExternalID:  "dQw4w9WgXcQ",
		Artist:      "Rick Astley",
		Title:       "Never Gonna Give You Up",
		DurationSec: 213,
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid input returned error: %v", err)
	}

	tests := []struct {
		name  string
		input func(*TrackResolveInput)
		want  string
	}{
		{name: "provider", input: func(in *TrackResolveInput) { in.Provider = "other" }, want: "provider"},
		{name: "external id", input: func(in *TrackResolveInput) { in.ExternalID = " " }, want: "external_id"},
		{name: "artist", input: func(in *TrackResolveInput) { in.Artist = "" }, want: "artist"},
		{name: "title", input: func(in *TrackResolveInput) { in.Title = "" }, want: "title"},
		{name: "duration", input: func(in *TrackResolveInput) { in.DurationSec = 0 }, want: "duration_sec"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := valid
			tt.input(&in)
			err := in.Validate()
			if !errors.Is(err, ErrValidation) {
				t.Fatalf("Validate() error = %v, want ErrValidation", err)
			}
			if !contains(err.Error(), tt.want) {
				t.Errorf("Validate() error = %q, want mention of %q", err, tt.want)
			}
		})
	}
}

func contains(s, substr string) bool {
	for i := 0; i+len(substr) <= len(s); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

func TestReactionValid(t *testing.T) {
	for _, reaction := range []Reaction{ReactionDislike, ReactionNone, ReactionLike} {
		if !reaction.Valid() {
			t.Errorf("Reaction(%d).Valid() = false, want true", reaction)
		}
	}
	for _, reaction := range []Reaction{-2, 2} {
		if reaction.Valid() {
			t.Errorf("Reaction(%d).Valid() = true, want false", reaction)
		}
	}
}

func TestEventTypeValid(t *testing.T) {
	for _, eventType := range []EventType{EventPlayComplete, EventSkip, EventRepeat, EventLike, EventDislike} {
		if !eventType.Valid() {
			t.Errorf("EventType(%q).Valid() = false, want true", eventType)
		}
	}
	if EventType("pause").Valid() {
		t.Error(`EventType("pause").Valid() = true, want false`)
	}
}

func TestListeningEventInputValidate(t *testing.T) {
	valid := ListeningEventInput{
		TrackID:       uuid.New(),
		EventType:     EventPlayComplete,
		ListenPercent: 100,
		OccurredAt:    time.Now().UTC(),
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid input returned error: %v", err)
	}

	tests := []struct {
		name  string
		input func(*ListeningEventInput)
		want  string
	}{
		{name: "track", input: func(in *ListeningEventInput) { in.TrackID = uuid.Nil }, want: "track_id"},
		{name: "type", input: func(in *ListeningEventInput) { in.EventType = "pause" }, want: "event_type"},
		{name: "negative percent", input: func(in *ListeningEventInput) { in.ListenPercent = -1 }, want: "listen_percent"},
		{name: "percent too large", input: func(in *ListeningEventInput) { in.ListenPercent = 101 }, want: "listen_percent"},
		{name: "time", input: func(in *ListeningEventInput) { in.OccurredAt = time.Time{} }, want: "occurred_at"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := valid
			tt.input(&in)
			err := in.Validate()
			if !errors.Is(err, ErrValidation) {
				t.Fatalf("Validate() error = %v, want ErrValidation", err)
			}
			if !contains(err.Error(), tt.want) {
				t.Errorf("Validate() error = %q, want mention of %q", err, tt.want)
			}
		})
	}
}
