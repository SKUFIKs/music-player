package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"testing"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

type fakeSessionWaveService struct {
	*fakeRecommendationService

	sessionMu    sync.Mutex
	sessionFn    func(context.Context, uuid.UUID, string, int) (domain.RecommendationWave, error)
	sessionCalls int
	lastSession  string
	lastLimit    int
}

func (f *fakeSessionWaveService) GenerateSessionWave(
	ctx context.Context,
	userID uuid.UUID,
	sessionID string,
	limit int,
) (domain.RecommendationWave, error) {
	f.sessionMu.Lock()
	f.sessionCalls++
	f.lastSession = sessionID
	f.lastLimit = limit
	fn := f.sessionFn
	f.sessionMu.Unlock()
	if fn != nil {
		return fn(ctx, userID, sessionID, limit)
	}
	return domain.RecommendationWave{
		BatchID:   uuid.New(),
		SessionID: sessionID,
	}, nil
}

func TestWaveNextEndpoint(t *testing.T) {
	userID := uuid.MustParse("11111111-1111-7111-8111-111111111111")
	service := &fakeSessionWaveService{
		fakeRecommendationService: &fakeRecommendationService{},
		sessionFn: func(
			_ context.Context,
			_ uuid.UUID,
			sessionID string,
			_ int,
		) (domain.RecommendationWave, error) {
			return domain.RecommendationWave{
				BatchID:   uuid.MustParse("22222222-2222-7222-8222-222222222222"),
				SessionID: sessionID,
			}, nil
		},
	}
	handler := NewRecommendationHandler(service, nil)

	t.Run("requires session id", func(t *testing.T) {
		rec := serveRecommendation(t, handler, http.MethodGet, "/api/v1/wave/next", "", userID, domain.RoleUser, true)
		assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")
	})

	t.Run("default limit ten and response session id", func(t *testing.T) {
		rec := serveRecommendation(
			t, handler, http.MethodGet,
			"/api/v1/wave/next?session_id=11111111-1111-4111-8111-111111111111",
			"", userID, domain.RoleUser, true,
		)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
		}
		var body recommendationWaveResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if body.SessionID != "11111111-1111-4111-8111-111111111111" {
			t.Fatalf("session_id = %q", body.SessionID)
		}
		if service.lastLimit != 10 || service.lastSession != body.SessionID {
			t.Fatalf("called with limit=%d session=%q", service.lastLimit, service.lastSession)
		}
	})

	t.Run("custom limit", func(t *testing.T) {
		rec := serveRecommendation(
			t, handler, http.MethodGet,
			"/api/v1/wave/next?session_id=session-1&limit=7",
			"", userID, domain.RoleUser, true,
		)
		if rec.Code != http.StatusOK || service.lastLimit != 7 {
			t.Fatalf("status = %d limit = %d", rec.Code, service.lastLimit)
		}
	})
}

func TestEventsStage4PayloadNormalization(t *testing.T) {
	env := newTestEnv(t)
	body := `{"session_id":"11111111-1111-4111-8111-111111111111","events":[` +
		`{"track_id":"` + testTrackID.String() + `","event_type":"complete",` +
		`"listened_ms":185000,"duration_ms":210000,"timestamp":"2027-01-01T12:00:00Z"}]}`
	rec := env.requestWithBearer(http.MethodPost, "/api/v1/events", body, "Bearer valid-token")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202; body = %s", rec.Code, rec.Body.String())
	}
	env.store.mu.Lock()
	events := append([]domain.ListeningEventInput(nil), env.store.lastEvents...)
	env.store.mu.Unlock()
	if len(events) != 1 {
		t.Fatalf("events len = %d, want 1", len(events))
	}
	event := events[0]
	if event.EventType != domain.EventPlayComplete {
		t.Errorf("event_type = %q, want play_complete", event.EventType)
	}
	if event.ListenPercent != 88 {
		t.Errorf("listen_percent = %d, want derived 88", event.ListenPercent)
	}
	if event.ListenedMs != 185000 || event.DurationMs != 210000 {
		t.Errorf("durations = %d/%d", event.ListenedMs, event.DurationMs)
	}
	if event.SessionID == nil || event.SessionID.String() != "11111111-1111-4111-8111-111111111111" {
		t.Errorf("session_id = %v", event.SessionID)
	}
}

func TestEventsStage4ExternalTrackIDResolution(t *testing.T) {
	env := newTestEnv(t)
	resolvedID := uuid.MustParse("44444444-4444-7444-8444-444444444444")
	env.store.resolveTrackLookup = func(externalID string) (uuid.UUID, bool, error) {
		if externalID != "ext_123" {
			t.Errorf("external id = %q", externalID)
		}
		return resolvedID, true, nil
	}
	body := `{"events":[{"track_id":"ext_123","event_type":"skip",` +
		`"listened_ms":5000,"duration_ms":180000,"timestamp":"2027-01-01T12:00:00Z"}]}`
	rec := env.requestWithBearer(http.MethodPost, "/api/v1/events", body, "Bearer valid-token")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202; body = %s", rec.Code, rec.Body.String())
	}
}
