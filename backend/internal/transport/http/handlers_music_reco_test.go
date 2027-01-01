package httpapi

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"music-player-backend/internal/auth"
	"music-player-backend/internal/domain"
)

type recoMusicStore struct {
	*fakeStore

	mu sync.Mutex

	reactionRecoFn func(context.Context, uuid.UUID, uuid.UUID, domain.Reaction, *uuid.UUID) (domain.RecoAttribution, error)
	eventsRecoFn   func(context.Context, uuid.UUID, []domain.ListeningEventInput) ([]domain.RecoAttribution, error)

	reactionRecoCalls int
	eventsRecoCalls   int

	lastRecoUser         uuid.UUID
	lastRecoTrackID      uuid.UUID
	lastRecoReaction     domain.Reaction
	lastReactionRecoID   *uuid.UUID
	lastEventsRecoUser   uuid.UUID
	lastEventsRecoEvents []domain.ListeningEventInput
}

func (s *recoMusicStore) SetReactionWithRecommendation(
	ctx context.Context,
	userID, trackID uuid.UUID,
	reaction domain.Reaction,
	recommendationID *uuid.UUID,
) (domain.RecoAttribution, error) {
	s.mu.Lock()
	s.reactionRecoCalls++
	s.lastRecoUser = userID
	s.lastRecoTrackID = trackID
	s.lastRecoReaction = reaction
	s.lastReactionRecoID = cloneUUIDPtr(recommendationID)
	fn := s.reactionRecoFn
	s.mu.Unlock()
	if fn == nil {
		return domain.RecoAttribution{}, nil
	}
	return fn(ctx, userID, trackID, reaction, recommendationID)
}

func (s *recoMusicStore) IngestEventsWithRecommendation(
	ctx context.Context,
	userID uuid.UUID,
	events []domain.ListeningEventInput,
) ([]domain.RecoAttribution, error) {
	s.mu.Lock()
	s.eventsRecoCalls++
	s.lastEventsRecoUser = userID
	s.lastEventsRecoEvents = cloneEvents(events)
	fn := s.eventsRecoFn
	s.mu.Unlock()
	if fn != nil {
		return fn(ctx, userID, events)
	}
	attributions := make([]domain.RecoAttribution, len(events))
	return attributions, nil
}

func (s *recoMusicStore) reactionSnapshot() (calls int, recoID *uuid.UUID, reaction domain.Reaction, trackID uuid.UUID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reactionRecoCalls, cloneUUIDPtr(s.lastReactionRecoID), s.lastRecoReaction, s.lastRecoTrackID
}

func (s *recoMusicStore) eventsSnapshot() (calls int, events []domain.ListeningEventInput, userID uuid.UUID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.eventsRecoCalls, cloneEvents(s.lastEventsRecoEvents), s.lastEventsRecoUser
}

func cloneUUIDPtr(value *uuid.UUID) *uuid.UUID {
	if value == nil {
		return nil
	}
	copyValue := *value
	return &copyValue
}

func cloneEvents(events []domain.ListeningEventInput) []domain.ListeningEventInput {
	out := make([]domain.ListeningEventInput, len(events))
	for i, event := range events {
		out[i] = event
		out[i].RecommendationID = cloneUUIDPtr(event.RecommendationID)
	}
	return out
}

type recordedRecoOutcome struct {
	bucket   string
	provider string
	outcome  string
}

type recoMetrics struct {
	*fakeMetrics
	mu       sync.Mutex
	outcomes []recordedRecoOutcome
}

func newRecoMetrics() *recoMetrics {
	return &recoMetrics{fakeMetrics: &fakeMetrics{}}
}

func (m *recoMetrics) RecordRecoOutcome(bucket, provider, outcome string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.outcomes = append(m.outcomes, recordedRecoOutcome{
		bucket: bucket, provider: provider, outcome: outcome,
	})
}

func (m *recoMetrics) outcomeSnapshot() []recordedRecoOutcome {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]recordedRecoOutcome(nil), m.outcomes...)
}

type musicRecoHTTPEnv struct {
	router  http.Handler
	store   *recoMusicStore
	metrics MetricsRecorder
	base    *fakeMetrics
	reco    *recoMetrics
	logs    *bytes.Buffer
}

func newMusicRecoHTTPEnv(
	t *testing.T,
	store *recoMusicStore,
	recoMetricsValue *recoMetrics,
) *musicRecoHTTPEnv {
	t.Helper()
	logs := &bytes.Buffer{}
	logger := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))

	var (
		metrics MetricsRecorder
		base    *fakeMetrics
		reco    *recoMetrics
	)
	if recoMetricsValue != nil {
		metrics = recoMetricsValue
		base = recoMetricsValue.fakeMetrics
		reco = recoMetricsValue
	} else {
		base = &fakeMetrics{}
		metrics = base
	}

	tokens := &fakeTokens{principal: auth.Principal{
		UserID: testUserID,
		Role:   domain.RoleUser,
	}}
	router := NewRouter(Dependencies{
		Logger:  logger,
		Metrics: metrics,
		Auth:    &fakeAuth{},
		Tokens:  tokens,
		Store:   store,
		DB:      &fakeDB{},
	})
	return &musicRecoHTTPEnv{
		router:  router,
		store:   store,
		metrics: metrics,
		base:    base,
		reco:    reco,
		logs:    logs,
	}
}

func newRecoMusicStore() *recoMusicStore {
	return &recoMusicStore{fakeStore: &fakeStore{}}
}

func (e *musicRecoHTTPEnv) request(method, target, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer valid-token")
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	return rec
}

func TestReactionAttributionHTTP(t *testing.T) {
	recommendationID := uuid.MustParse("66666666-6666-7666-8666-666666666666")

	t.Run("like with valid impression records outcome", func(t *testing.T) {
		store := newRecoMusicStore()
		store.reactionRecoFn = func(
			context.Context, uuid.UUID, uuid.UUID, domain.Reaction, *uuid.UUID,
		) (domain.RecoAttribution, error) {
			return domain.RecoAttribution{
				Valid:    true,
				Bucket:   domain.RecoBucketGraphDiscovery,
				Provider: domain.RecoProviderYTRelated,
			}, nil
		}
		metrics := newRecoMetrics()
		env := newMusicRecoHTTPEnv(t, store, metrics)

		rec := env.request(
			http.MethodPut,
			"/api/v1/tracks/"+testTrackID.String()+"/reaction",
			`{"reaction":1,"recommendation_id":"`+recommendationID.String()+`"}`,
		)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want 204; body = %s", rec.Code, rec.Body.String())
		}
		calls, gotID, reaction, trackID := store.reactionSnapshot()
		if calls != 1 || gotID == nil || *gotID != recommendationID ||
			reaction != domain.ReactionLike || trackID != testTrackID {
			t.Errorf("store call = calls:%d id:%v reaction:%d track:%s", calls, gotID, reaction, trackID)
		}
		if oldCalls := store.fakeStore.reactionCalls; oldCalls != 0 {
			t.Errorf("legacy SetReaction calls = %d, want 0", oldCalls)
		}
		outcomes := metrics.outcomeSnapshot()
		if len(outcomes) != 1 ||
			outcomes[0] != (recordedRecoOutcome{bucket: "graph_discovery", provider: "yt_related", outcome: "like"}) {
			t.Errorf("outcomes = %+v, want graph_discovery/yt_related/like", outcomes)
		}
	})

	t.Run("dislike outcome", func(t *testing.T) {
		store := newRecoMusicStore()
		store.reactionRecoFn = func(
			context.Context, uuid.UUID, uuid.UUID, domain.Reaction, *uuid.UUID,
		) (domain.RecoAttribution, error) {
			return domain.RecoAttribution{
				Valid: true, Bucket: domain.RecoBucketSocial, Provider: domain.RecoProviderSocial,
			}, nil
		}
		metrics := newRecoMetrics()
		env := newMusicRecoHTTPEnv(t, store, metrics)
		rec := env.request(
			http.MethodPut,
			"/api/v1/tracks/"+testTrackID.String()+"/reaction",
			`{"reaction":-1,"recommendation_id":"`+recommendationID.String()+`"}`,
		)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want 204", rec.Code)
		}
		outcomes := metrics.outcomeSnapshot()
		if len(outcomes) != 1 || outcomes[0].outcome != "dislike" ||
			outcomes[0].bucket != "social" || outcomes[0].provider != "social" {
			t.Errorf("outcomes = %+v, want social/social/dislike", outcomes)
		}
	})

	t.Run("reaction zero never records outcome", func(t *testing.T) {
		store := newRecoMusicStore()
		store.reactionRecoFn = func(
			context.Context, uuid.UUID, uuid.UUID, domain.Reaction, *uuid.UUID,
		) (domain.RecoAttribution, error) {
			return domain.RecoAttribution{}, nil
		}
		metrics := newRecoMetrics()
		env := newMusicRecoHTTPEnv(t, store, metrics)
		rec := env.request(
			http.MethodPut,
			"/api/v1/tracks/"+testTrackID.String()+"/reaction",
			`{"reaction":0,"recommendation_id":"`+recommendationID.String()+`"}`,
		)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want 204; body = %s", rec.Code, rec.Body.String())
		}
		if calls, _, reaction, _ := store.reactionSnapshot(); calls != 1 || reaction != domain.ReactionNone {
			t.Errorf("store call = calls:%d reaction:%d", calls, reaction)
		}
		if outcomes := metrics.outcomeSnapshot(); len(outcomes) != 0 {
			t.Errorf("outcomes = %+v, want none for reaction=0", outcomes)
		}
	})

	t.Run("missing null malformed and nil recommendation ids are ignored", func(t *testing.T) {
		bodies := []string{
			`{"reaction":1}`,
			`{"reaction":1,"recommendation_id":null}`,
			`{"reaction":1,"recommendation_id":""}`,
			`{"reaction":1,"recommendation_id":"not-a-uuid"}`,
			`{"reaction":1,"recommendation_id":"` + uuid.Nil.String() + `"}`,
		}
		for _, body := range bodies {
			t.Run(body, func(t *testing.T) {
				store := newRecoMusicStore()
				store.reactionRecoFn = func(
					context.Context, uuid.UUID, uuid.UUID, domain.Reaction, *uuid.UUID,
				) (domain.RecoAttribution, error) {
					return domain.RecoAttribution{}, nil
				}
				metrics := newRecoMetrics()
				env := newMusicRecoHTTPEnv(t, store, metrics)
				rec := env.request(
					http.MethodPut,
					"/api/v1/tracks/"+testTrackID.String()+"/reaction",
					body,
				)
				if rec.Code != http.StatusNoContent {
					t.Fatalf("status = %d, want 204; body = %s", rec.Code, rec.Body.String())
				}
				calls, gotID, reaction, _ := store.reactionSnapshot()
				if calls != 1 || gotID != nil || reaction != domain.ReactionLike {
					t.Errorf("store call = calls:%d id:%v reaction:%d, want nil recommendation id", calls, gotID, reaction)
				}
				if outcomes := metrics.outcomeSnapshot(); len(outcomes) != 0 {
					t.Errorf("outcomes = %+v, want none", outcomes)
				}
			})
		}
	})

	t.Run("wrong recommendation id type is validation error", func(t *testing.T) {
		store := newRecoMusicStore()
		metrics := newRecoMetrics()
		env := newMusicRecoHTTPEnv(t, store, metrics)
		rec := env.request(
			http.MethodPut,
			"/api/v1/tracks/"+testTrackID.String()+"/reaction",
			`{"reaction":1,"recommendation_id":123}`,
		)
		assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")
		if calls, _, _, _ := store.reactionSnapshot(); calls != 0 {
			t.Errorf("store called %d times, want 0", calls)
		}
	})

	t.Run("store failure propagates without outcome", func(t *testing.T) {
		store := newRecoMusicStore()
		store.reactionRecoFn = func(
			context.Context, uuid.UUID, uuid.UUID, domain.Reaction, *uuid.UUID,
		) (domain.RecoAttribution, error) {
			return domain.RecoAttribution{}, errors.New("reaction tx failed")
		}
		metrics := newRecoMetrics()
		env := newMusicRecoHTTPEnv(t, store, metrics)
		rec := env.request(
			http.MethodPut,
			"/api/v1/tracks/"+testTrackID.String()+"/reaction",
			`{"reaction":1,"recommendation_id":"`+recommendationID.String()+`"}`,
		)
		assertAPIError(t, rec, http.StatusInternalServerError, "INTERNAL_ERROR")
		if outcomes := metrics.outcomeSnapshot(); len(outcomes) != 0 {
			t.Errorf("outcomes recorded after store failure: %+v", outcomes)
		}
	})
}

func TestEventsAttributionHTTP(t *testing.T) {
	recID1 := uuid.MustParse("77777777-7777-7777-8777-777777777771")
	recID2 := uuid.MustParse("77777777-7777-7777-8777-777777777772")
	secondTrackID := uuid.MustParse("44444444-4444-7444-8444-444444444447")
	bodyWithTwo := `{"events":[` +
		`{"track_id":"` + testTrackID.String() + `","event_type":"play_complete","listen_percent":100,"occurred_at":"2026-12-25T10:00:00Z","recommendation_id":"` + recID1.String() + `"},` +
		`{"track_id":"` + secondTrackID.String() + `","event_type":"skip","listen_percent":15,"occurred_at":"2026-12-25T10:05:00Z","recommendation_id":"` + recID2.String() + `"}` +
		`]}`

	t.Run("all valid attributions record outcomes and music metrics", func(t *testing.T) {
		store := newRecoMusicStore()
		store.eventsRecoFn = func(
			_ context.Context,
			_ uuid.UUID,
			events []domain.ListeningEventInput,
		) ([]domain.RecoAttribution, error) {
			return []domain.RecoAttribution{
				{Valid: true, Bucket: domain.RecoBucketGraphDiscovery, Provider: domain.RecoProviderYTRelated},
				{Valid: true, Bucket: domain.RecoBucketSocial, Provider: domain.RecoProviderSocial},
			}, nil
		}
		metrics := newRecoMetrics()
		env := newMusicRecoHTTPEnv(t, store, metrics)
		rec := env.request(http.MethodPost, "/api/v1/events", bodyWithTwo)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("status = %d, want 202; body = %s", rec.Code, rec.Body.String())
		}
		calls, events, userID := store.eventsSnapshot()
		if calls != 1 || userID != testUserID || len(events) != 2 {
			t.Fatalf("store call = calls:%d user:%s events:%d", calls, userID, len(events))
		}
		if events[0].RecommendationID == nil || *events[0].RecommendationID != recID1 {
			t.Errorf("events[0].RecommendationID = %v, want %s", events[0].RecommendationID, recID1)
		}
		if events[1].RecommendationID == nil || *events[1].RecommendationID != recID2 {
			t.Errorf("events[1].RecommendationID = %v, want %s", events[1].RecommendationID, recID2)
		}
		outcomes := metrics.outcomeSnapshot()
		want := []recordedRecoOutcome{
			{bucket: "graph_discovery", provider: "yt_related", outcome: "play_complete"},
			{bucket: "social", provider: "social", outcome: "skip"},
		}
		if len(outcomes) != len(want) {
			t.Fatalf("outcomes = %+v, want %+v", outcomes, want)
		}
		for i := range want {
			if outcomes[i] != want[i] {
				t.Errorf("outcomes[%d] = %+v, want %+v", i, outcomes[i], want[i])
			}
		}
		musicEvents := metrics.fakeMetrics.eventCalls()
		if len(musicEvents) != 2 ||
			musicEvents[0] != (musicEventCall{eventType: "play_complete", count: 1}) ||
			musicEvents[1] != (musicEventCall{eventType: "skip", count: 1}) {
			t.Errorf("music event metrics = %+v", musicEvents)
		}
	})

	t.Run("mixed valid and invalid attribution records only valid", func(t *testing.T) {
		store := newRecoMusicStore()
		store.eventsRecoFn = func(
			context.Context, uuid.UUID, []domain.ListeningEventInput,
		) ([]domain.RecoAttribution, error) {
			return []domain.RecoAttribution{
				{Valid: true, Bucket: domain.RecoBucketFamiliar, Provider: domain.RecoProviderNone},
				{Valid: false},
			}, nil
		}
		metrics := newRecoMetrics()
		env := newMusicRecoHTTPEnv(t, store, metrics)
		rec := env.request(http.MethodPost, "/api/v1/events", bodyWithTwo)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("status = %d, want 202; body = %s", rec.Code, rec.Body.String())
		}
		outcomes := metrics.outcomeSnapshot()
		if len(outcomes) != 1 ||
			outcomes[0] != (recordedRecoOutcome{bucket: "familiar", provider: "none", outcome: "play_complete"}) {
			t.Errorf("outcomes = %+v, want only first valid outcome", outcomes)
		}
	})

	t.Run("malformed or missing recommendation ids pass nil and stay accepted", func(t *testing.T) {
		body := `{"events":[` +
			`{"track_id":"` + testTrackID.String() + `","event_type":"repeat","listen_percent":100,"occurred_at":"2026-12-25T10:00:00Z","recommendation_id":"bad"},` +
			`{"track_id":"` + testTrackID.String() + `","event_type":"skip","listen_percent":0,"occurred_at":"2026-12-25T10:01:00Z"}` +
			`]}`
		store := newRecoMusicStore()
		metrics := newRecoMetrics()
		env := newMusicRecoHTTPEnv(t, store, metrics)
		rec := env.request(http.MethodPost, "/api/v1/events", body)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("status = %d, want 202; body = %s", rec.Code, rec.Body.String())
		}
		_, events, _ := store.eventsSnapshot()
		if len(events) != 2 || events[0].RecommendationID != nil || events[1].RecommendationID != nil {
			t.Errorf("events recommendation ids = %v/%v, want nil/nil", events[0].RecommendationID, events[1].RecommendationID)
		}
		if got := len(metrics.outcomeSnapshot()); got != 0 {
			t.Errorf("outcomes = %d, want 0", got)
		}
	})

	t.Run("foreign or invalid impression still accepts events without outcomes", func(t *testing.T) {
		store := newRecoMusicStore()
		store.eventsRecoFn = func(
			_ context.Context,
			_ uuid.UUID,
			events []domain.ListeningEventInput,
		) ([]domain.RecoAttribution, error) {
			return make([]domain.RecoAttribution, len(events)), nil
		}
		metrics := newRecoMetrics()
		env := newMusicRecoHTTPEnv(t, store, metrics)
		rec := env.request(http.MethodPost, "/api/v1/events", bodyWithTwo)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("status = %d, want 202; body = %s", rec.Code, rec.Body.String())
		}
		if got := len(metrics.outcomeSnapshot()); got != 0 {
			t.Errorf("outcomes = %d, want 0", got)
		}
		if _, _, eventsCalls := store.fakeStore.calls(); eventsCalls != 0 {
			// legacy IngestEvents must not be called by the router
			t.Errorf("legacy IngestEvents calls = %d, want 0", eventsCalls)
		}
	})

	t.Run("wrong recommendation id type is 400 without store call", func(t *testing.T) {
		body := `{"events":[{"track_id":"` + testTrackID.String() +
			`","event_type":"skip","listen_percent":0,"occurred_at":"2026-12-25T10:00:00Z","recommendation_id":123}]}`
		store := newRecoMusicStore()
		metrics := newRecoMetrics()
		env := newMusicRecoHTTPEnv(t, store, metrics)
		rec := env.request(http.MethodPost, "/api/v1/events", body)
		assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")
		if calls, _, _ := store.eventsSnapshot(); calls != 0 {
			t.Errorf("store called %d times, want 0", calls)
		}
		if calls := metrics.fakeMetrics.eventCalls(); len(calls) != 0 {
			t.Errorf("music event metrics changed on validation failure: %+v", calls)
		}
	})

	t.Run("metrics without optional outcome interface do not panic", func(t *testing.T) {
		store := newRecoMusicStore()
		store.eventsRecoFn = func(
			_ context.Context, _ uuid.UUID, events []domain.ListeningEventInput,
		) ([]domain.RecoAttribution, error) {
			return []domain.RecoAttribution{
				{Valid: true, Bucket: domain.RecoBucketGraphDiscovery, Provider: domain.RecoProviderYTRelated},
				{Valid: false},
			}, nil
		}
		env := newMusicRecoHTTPEnv(t, store, nil)
		rec := env.request(http.MethodPost, "/api/v1/events", bodyWithTwo)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("status = %d, want 202; body = %s", rec.Code, rec.Body.String())
		}
		if got := len(env.base.eventCalls()); got != 2 {
			t.Errorf("legacy music event metrics = %d, want 2", got)
		}
	})

	t.Run("store failure does not increment outcomes", func(t *testing.T) {
		store := newRecoMusicStore()
		store.eventsRecoFn = func(
			context.Context, uuid.UUID, []domain.ListeningEventInput,
		) ([]domain.RecoAttribution, error) {
			return nil, errors.New("event insert failed")
		}
		metrics := newRecoMetrics()
		env := newMusicRecoHTTPEnv(t, store, metrics)
		rec := env.request(http.MethodPost, "/api/v1/events", bodyWithTwo)
		assertAPIError(t, rec, http.StatusInternalServerError, "INTERNAL_ERROR")
		if got := len(metrics.outcomeSnapshot()); got != 0 {
			t.Errorf("outcomes after store failure = %d, want 0", got)
		}
		if got := len(metrics.fakeMetrics.eventCalls()); got != 0 {
			t.Errorf("music event metrics after store failure = %d, want 0", got)
		}
	})
}

func TestReactionAndEventFallbackToLegacyStore(t *testing.T) {
	t.Run("legacy store still works", func(t *testing.T) {
		logs := &bytes.Buffer{}
		logger := slog.New(slog.NewTextHandler(logs, nil))
		store := &fakeStore{}
		baseMetrics := &fakeMetrics{}
		tokens := &fakeTokens{principal: auth.Principal{UserID: testUserID, Role: domain.RoleUser}}
		router := NewRouter(Dependencies{
			Logger: logger, Metrics: baseMetrics, Auth: &fakeAuth{}, Tokens: tokens,
			Store: store, DB: &fakeDB{},
		})
		req := httptest.NewRequest(
			http.MethodPut,
			"/api/v1/tracks/"+testTrackID.String()+"/reaction",
			strings.NewReader(`{"reaction":1,"recommendation_id":"`+uuid.NewString()+`"}`),
		)
		req.Header.Set("Authorization", "Bearer valid-token")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want 204; body = %s", rec.Code, rec.Body.String())
		}
		if _, reactionCalls, _ := store.calls(); reactionCalls != 1 {
			t.Errorf("legacy SetReaction calls = %d, want 1", reactionCalls)
		}
	})
}
