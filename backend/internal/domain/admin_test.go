package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestAdminListeningEventFilter(t *testing.T) {
	filter := AdminListeningEventFilter{
		Days:      7,
		Limit:     DefaultAdminListeningLimit,
		EventType: " skip ",
		Search:    " rock ",
	}.Normalize()
	if filter.EventType != "skip" || filter.Search != "rock" {
		t.Errorf("Normalize() = %+v", filter)
	}
	if err := filter.Validate(); err != nil {
		t.Fatalf("valid filter error = %v", err)
	}

	tests := []struct {
		name   string
		mutate func(*AdminListeningEventFilter)
		want   string
	}{
		{name: "days low", mutate: func(f *AdminListeningEventFilter) { f.Days = 0 }, want: "days"},
		{name: "days high", mutate: func(f *AdminListeningEventFilter) { f.Days = 366 }, want: "days"},
		{name: "limit low", mutate: func(f *AdminListeningEventFilter) { f.Limit = 0 }, want: "limit"},
		{name: "limit high", mutate: func(f *AdminListeningEventFilter) { f.Limit = 101 }, want: "limit"},
		{name: "offset", mutate: func(f *AdminListeningEventFilter) { f.Offset = -1 }, want: "offset"},
		{name: "event type", mutate: func(f *AdminListeningEventFilter) { f.EventType = "pause" }, want: "event_type"},
		{
			name:   "search too long",
			mutate: func(f *AdminListeningEventFilter) { f.Search = strings.Repeat("x", MaxAdminListeningSearchLen+1) },
			want:   "search",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			invalid := filter
			tc.mutate(&invalid)
			err := invalid.Validate()
			if !errors.Is(err, ErrValidation) {
				t.Fatalf("Validate() error = %v, want ErrValidation", err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Validate() error = %q, want mention of %q", err, tc.want)
			}
		})
	}
}
