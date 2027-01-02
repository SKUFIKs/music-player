package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

func TestArtistDislikeEndpoint(t *testing.T) {
	t.Run("requires authentication", func(t *testing.T) {
		env := newTestEnv(t)
		rec := env.request(http.MethodPost, "/api/v1/dislikes/artist/artist-1", "")
		assertAPIError(t, rec, http.StatusUnauthorized, "UNAUTHORIZED")
	})

	t.Run("bans artist for authenticated regular user", func(t *testing.T) {
		env := newTestEnv(t)
		rec := env.requestWithBearer(
			http.MethodPost,
			"/api/v1/dislikes/artist/artist-1",
			"",
			"Bearer valid-token",
		)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want 204; body = %s", rec.Code, rec.Body.String())
		}
		if rec.Body.Len() != 0 {
			t.Fatalf("204 response body = %q, want empty", rec.Body.String())
		}
		env.store.mu.Lock()
		defer env.store.mu.Unlock()
		if env.store.artistDislikeCalls != 1 {
			t.Fatalf("BanArtist calls = %d, want 1", env.store.artistDislikeCalls)
		}
		if env.store.lastArtistUser != testUserID || env.store.lastArtistID != "artist-1" {
			t.Fatalf(
				"BanArtist args = (%s, %q), want (%s, artist-1)",
				env.store.lastArtistUser,
				env.store.lastArtistID,
				testUserID,
			)
		}
	})

	t.Run("rejects overlong artist id", func(t *testing.T) {
		env := newTestEnv(t)
		rec := env.requestWithBearer(
			http.MethodPost,
			"/api/v1/dislikes/artist/"+strings.Repeat("a", maxArtistIDLength+1),
			"",
			"Bearer valid-token",
		)
		assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")
		env.store.mu.Lock()
		defer env.store.mu.Unlock()
		if env.store.artistDislikeCalls != 0 {
			t.Fatalf("BanArtist calls = %d, want 0", env.store.artistDislikeCalls)
		}
	})

	t.Run("rejects blank artist id", func(t *testing.T) {
		env := newTestEnv(t)
		rec := env.requestWithBearer(
			http.MethodPost,
			"/api/v1/dislikes/artist/%20",
			"",
			"Bearer valid-token",
		)
		assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")
		env.store.mu.Lock()
		defer env.store.mu.Unlock()
		if env.store.artistDislikeCalls != 0 {
			t.Fatalf("BanArtist calls = %d, want 0", env.store.artistDislikeCalls)
		}
	})

	t.Run("store error mapping", func(t *testing.T) {
		env := newTestEnv(t)
		env.store.artistDislikeFn = func(context.Context, uuid.UUID, string) error {
			return errors.New("artist dislike write failed")
		}
		rec := env.requestWithBearer(
			http.MethodPost,
			"/api/v1/dislikes/artist/artist-1",
			"",
			"Bearer valid-token",
		)
		assertAPIError(t, rec, http.StatusInternalServerError, "INTERNAL_ERROR")
	})
}

func TestEventsSoftSkipAccepted(t *testing.T) {
	env := newTestEnv(t)
	body := `{"events":[{"track_id":"` + testTrackID.String() + `",` +
		`"event_type":"soft_skip","listen_percent":35,"listened_ms":30000,` +
		`"duration_ms":180000,"occurred_at":"2027-01-01T12:00:00Z"}]}`
	rec := env.requestWithBearer(http.MethodPost, "/api/v1/events", body, "Bearer valid-token")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202; body = %s", rec.Code, rec.Body.String())
	}
	env.store.mu.Lock()
	events := append([]domain.ListeningEventInput(nil), env.store.lastEvents...)
	env.store.mu.Unlock()
	if len(events) != 1 || events[0].EventType != domain.EventSoftSkip {
		t.Fatalf("events = %+v, want one soft_skip", events)
	}
	if events[0].ListenPercent != 35 || events[0].ListenedMs != 30000 {
		t.Fatalf("soft_skip event = %+v", events[0])
	}
	metrics := env.metrics.eventCalls()
	if len(metrics) != 1 || metrics[0] != (musicEventCall{eventType: "soft_skip", count: 1}) {
		t.Fatalf("music event metrics = %+v, want soft_skip", metrics)
	}
}
