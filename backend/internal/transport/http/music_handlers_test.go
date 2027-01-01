package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/auth"
	"music-player-backend/internal/domain"
)

func TestResolveTrackSuccess(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		created bool
	}{
		{
			name: "created track with all metadata",
			body: `{"provider":"yt_music","external_id":"dQw4w9WgXcQ","artist":"Rick Astley",` +
				`"title":"Never Gonna Give You Up","album":"Whenever You Need Somebody",` +
				`"duration_sec":213,"cover_url":"https://example.test/cover.jpg"}`,
			created: true,
		},
		{
			name:    "existing track with required fields only",
			body:    `{"provider":"soundcloud","external_id":"sc-42","artist":"Artist","title":"Title","duration_sec":90}`,
			created: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.store.resolveFn = func(_ context.Context, input domain.TrackResolveInput) (uuid.UUID, bool, error) {
				wantProvider := domain.ProviderYTMusic
				wantExternalID := "dQw4w9WgXcQ"
				wantAlbum := "Whenever You Need Somebody"
				wantCover := "https://example.test/cover.jpg"
				wantDuration := 213
				if !tc.created {
					wantProvider = domain.ProviderSoundCloud
					wantExternalID = "sc-42"
					wantAlbum = ""
					wantCover = ""
					wantDuration = 90
				}
				if input.Provider != wantProvider ||
					input.ExternalID != wantExternalID ||
					input.Artist == "" ||
					input.Title == "" ||
					input.Album != wantAlbum ||
					input.DurationSec != wantDuration ||
					input.CoverURL != wantCover {
					t.Errorf("ResolveTrack input = %+v, want provider %q external_id %q duration %d",
						input, wantProvider, wantExternalID, wantDuration)
				}
				return testTrackID, tc.created, nil
			}

			rec := env.requestWithBearer(
				http.MethodPost,
				"/api/v1/tracks/resolve-sync",
				tc.body,
				"Bearer valid-token",
			)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
			}
			assertJSONContentType(t, rec)
			got := decodeBody[struct {
				TrackID string `json:"track_id"`
				Created bool   `json:"created"`
			}](t, rec)
			if got.TrackID != testTrackID.String() || got.Created != tc.created {
				t.Fatalf("response = %+v, want track_id %s created %v", got, testTrackID, tc.created)
			}

			resolveCalls, reactionCalls, eventsCalls := env.store.calls()
			if resolveCalls != 1 || reactionCalls != 0 || eventsCalls != 0 {
				t.Fatalf("store calls = resolve:%d reaction:%d events:%d", resolveCalls, reactionCalls, eventsCalls)
			}
			if len(env.metrics.attempts()) != 0 {
				t.Fatalf("auth attempts = %+v, want none", env.metrics.attempts())
			}
			if len(env.metrics.eventCalls()) != 0 {
				t.Fatalf("music event metrics = %+v, want none", env.metrics.eventCalls())
			}
		})
	}
}

func TestResolveTrackValidation(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{
			name: "missing provider",
			body: `{"external_id":"ext","artist":"Artist","title":"Title","duration_sec":120}`,
		},
		{
			name: "invalid provider",
			body: `{"provider":"spotify","external_id":"ext","artist":"Artist","title":"Title","duration_sec":120}`,
		},
		{
			name: "missing external id",
			body: `{"provider":"yt_music","artist":"Artist","title":"Title","duration_sec":120}`,
		},
		{
			name: "whitespace external id",
			body: `{"provider":"yt_music","external_id":"   ","artist":"Artist","title":"Title","duration_sec":120}`,
		},
		{
			name: "missing artist",
			body: `{"provider":"yt_music","external_id":"ext","title":"Title","duration_sec":120}`,
		},
		{
			name: "whitespace artist",
			body: `{"provider":"yt_music","external_id":"ext","artist":"  ","title":"Title","duration_sec":120}`,
		},
		{
			name: "missing title",
			body: `{"provider":"yt_music","external_id":"ext","artist":"Artist","duration_sec":120}`,
		},
		{
			name: "zero duration",
			body: `{"provider":"yt_music","external_id":"ext","artist":"Artist","title":"Title","duration_sec":0}`,
		},
		{
			name: "negative duration",
			body: `{"provider":"yt_music","external_id":"ext","artist":"Artist","title":"Title","duration_sec":-5}`,
		},
		{
			name: "wrong duration type",
			body: `{"provider":"yt_music","external_id":"ext","artist":"Artist","title":"Title","duration_sec":"120"}`,
		},
		{
			name: "unknown field",
			body: `{"provider":"yt_music","external_id":"ext","artist":"Artist","title":"Title","duration_sec":120,"stream_url":"https://temp.test/audio.m4a"}`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)

			rec := env.requestWithBearer(
				http.MethodPost,
				"/api/v1/tracks/resolve-sync",
				tc.body,
				"Bearer valid-token",
			)

			assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")
			if resolveCalls, _, _ := env.store.calls(); resolveCalls != 0 {
				t.Fatalf("ResolveTrack called %d times, want 0", resolveCalls)
			}
		})
	}
}

func TestResolveTrackStoreFailures(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		unknown    bool
	}{
		{
			name:       "store validation error",
			err:        fmt.Errorf("normalize metadata: %w", domain.ErrValidation),
			wantStatus: http.StatusBadRequest,
			wantCode:   "VALIDATION_ERROR",
		},
		{
			name:       "track not found",
			err:        domain.ErrTrackNotFound,
			wantStatus: http.StatusNotFound,
			wantCode:   "TRACK_NOT_FOUND",
		},
		{
			name:       "unknown store error",
			err:        errors.New("upsert failed on primary key"),
			wantStatus: http.StatusInternalServerError,
			wantCode:   "INTERNAL_ERROR",
			unknown:    true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.store.resolveFn = func(context.Context, domain.TrackResolveInput) (uuid.UUID, bool, error) {
				return uuid.Nil, false, tc.err
			}
			body := `{"provider":"yt_music","external_id":"ext","artist":"Artist","title":"Title","duration_sec":120}`

			rec := env.requestWithBearer(
				http.MethodPost,
				"/api/v1/tracks/resolve-sync",
				body,
				"Bearer valid-token",
			)

			assertAPIError(t, rec, tc.wantStatus, tc.wantCode)
			if tc.unknown && !strings.Contains(env.logs.String(), "upsert failed") {
				t.Fatalf("unknown error was not logged: %s", env.logs.String())
			}
		})
	}
}

func TestReactionValues(t *testing.T) {
	tests := []struct {
		name     string
		value    int
		reaction domain.Reaction
	}{
		{name: "like", value: 1, reaction: domain.ReactionLike},
		{name: "remove reaction", value: 0, reaction: domain.ReactionNone},
		{name: "dislike", value: -1, reaction: domain.ReactionDislike},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.store.reactionFn = func(
				_ context.Context,
				userID, trackID uuid.UUID,
				reaction domain.Reaction,
			) error {
				if userID != testUserID {
					t.Errorf("userID = %s, want %s", userID, testUserID)
				}
				if trackID != testTrackID {
					t.Errorf("trackID = %s, want %s", trackID, testTrackID)
				}
				if reaction != tc.reaction {
					t.Errorf("reaction = %d, want %d", reaction, tc.reaction)
				}
				return nil
			}

			rec := env.requestWithBearer(
				http.MethodPut,
				"/api/v1/tracks/"+testTrackID.String()+"/reaction",
				fmt.Sprintf(`{"reaction":%d}`, tc.value),
				"Bearer valid-token",
			)

			if rec.Code != http.StatusNoContent {
				t.Fatalf("status = %d, want 204; body = %s", rec.Code, rec.Body.String())
			}
			if rec.Body.Len() != 0 {
				t.Fatalf("204 response body = %q, want empty", rec.Body.String())
			}
			if got := rec.Header().Get("Content-Type"); got != "" {
				t.Fatalf("204 Content-Type = %q, want empty", got)
			}

			_, reactionCalls, _ := env.store.calls()
			if reactionCalls != 1 {
				t.Fatalf("SetReaction calls = %d, want 1", reactionCalls)
			}
			if len(env.metrics.attempts()) != 0 || len(env.metrics.eventCalls()) != 0 {
				t.Fatalf("unexpected domain metrics: attempts=%+v events=%+v", env.metrics.attempts(), env.metrics.eventCalls())
			}
		})
	}
}

func TestReactionInvalidIDAndBody(t *testing.T) {
	tests := []struct {
		name   string
		target string
		body   string
	}{
		{
			name:   "malformed UUID",
			target: "/api/v1/tracks/not-a-uuid/reaction",
			body:   `{"reaction":1}`,
		},
		{
			name:   "nil UUID",
			target: "/api/v1/tracks/00000000-0000-0000-0000-000000000000/reaction",
			body:   `{"reaction":1}`,
		},
		{
			name:   "missing reaction",
			target: "/api/v1/tracks/" + testTrackID.String() + "/reaction",
			body:   `{}`,
		},
		{
			name:   "null reaction",
			target: "/api/v1/tracks/" + testTrackID.String() + "/reaction",
			body:   `{"reaction":null}`,
		},
		{
			name:   "reaction above range",
			target: "/api/v1/tracks/" + testTrackID.String() + "/reaction",
			body:   `{"reaction":2}`,
		},
		{
			name:   "reaction below range",
			target: "/api/v1/tracks/" + testTrackID.String() + "/reaction",
			body:   `{"reaction":-2}`,
		},
		{
			name:   "reaction overflow wraps int8",
			target: "/api/v1/tracks/" + testTrackID.String() + "/reaction",
			body:   `{"reaction":257}`,
		},
		{
			name:   "negative reaction overflow wraps int8",
			target: "/api/v1/tracks/" + testTrackID.String() + "/reaction",
			body:   `{"reaction":-257}`,
		},
		{
			name:   "float reaction",
			target: "/api/v1/tracks/" + testTrackID.String() + "/reaction",
			body:   `{"reaction":1.0}`,
		},
		{
			name:   "string reaction",
			target: "/api/v1/tracks/" + testTrackID.String() + "/reaction",
			body:   `{"reaction":"1"}`,
		},
		{
			name:   "boolean reaction",
			target: "/api/v1/tracks/" + testTrackID.String() + "/reaction",
			body:   `{"reaction":true}`,
		},
		{
			name:   "unknown reaction field",
			target: "/api/v1/tracks/" + testTrackID.String() + "/reaction",
			body:   `{"reaction":1,"unexpected":true}`,
		},
		{
			name:   "malformed body",
			target: "/api/v1/tracks/" + testTrackID.String() + "/reaction",
			body:   `{"reaction":`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)

			rec := env.requestWithBearer(http.MethodPut, tc.target, tc.body, "Bearer valid-token")

			assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")
			if _, reactionCalls, _ := env.store.calls(); reactionCalls != 0 {
				t.Fatalf("SetReaction called %d times, want 0", reactionCalls)
			}
		})
	}
}

func TestReactionStoreFailures(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		unknown    bool
	}{
		{
			name:       "track not found",
			err:        domain.ErrTrackNotFound,
			wantStatus: http.StatusNotFound,
			wantCode:   "TRACK_NOT_FOUND",
		},
		{
			name:       "validation error",
			err:        fmt.Errorf("reaction write: %w", domain.ErrValidation),
			wantStatus: http.StatusBadRequest,
			wantCode:   "VALIDATION_ERROR",
		},
		{
			name:       "unknown store error",
			err:        errors.New("reaction transaction failed"),
			wantStatus: http.StatusInternalServerError,
			wantCode:   "INTERNAL_ERROR",
			unknown:    true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.store.reactionFn = func(context.Context, uuid.UUID, uuid.UUID, domain.Reaction) error {
				return tc.err
			}

			rec := env.requestWithBearer(
				http.MethodPut,
				"/api/v1/tracks/"+testTrackID.String()+"/reaction",
				`{"reaction":1}`,
				"Bearer valid-token",
			)

			assertAPIError(t, rec, tc.wantStatus, tc.wantCode)
			if tc.unknown && !strings.Contains(env.logs.String(), "reaction transaction failed") {
				t.Fatalf("unknown error was not logged: %s", env.logs.String())
			}
		})
	}
}

func TestEventsSuccess(t *testing.T) {
	env := newTestEnv(t)
	secondTrackID := uuid.MustParse("44444444-4444-7444-8444-444444444444")
	firstTime := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	secondTime := time.Date(2026, 12, 25, 13, 0, 0, 0, time.FixedZone("UTC+3", 3*60*60))
	thirdTime := firstTime.Add(123 * time.Millisecond)

	env.store.eventsFn = func(
		_ context.Context,
		userID uuid.UUID,
		events []domain.ListeningEventInput,
	) error {
		if userID != testUserID {
			t.Errorf("userID = %s, want %s", userID, testUserID)
		}
		if len(events) != 3 {
			t.Fatalf("events length = %d, want 3", len(events))
		}
		if events[0].TrackID != testTrackID ||
			events[0].EventType != domain.EventPlayComplete ||
			events[0].ListenPercent != 95 ||
			!events[0].OccurredAt.Equal(firstTime) {
			t.Errorf("events[0] = %+v, want play_complete 95%% at %v", events[0], firstTime)
		}
		if events[1].TrackID != testTrackID ||
			events[1].EventType != domain.EventSkip ||
			events[1].ListenPercent != 0 ||
			!events[1].OccurredAt.Equal(secondTime) {
			t.Errorf("events[1] = %+v, want skip 0%% at %v", events[1], secondTime)
		}
		if events[2].TrackID != secondTrackID ||
			events[2].EventType != domain.EventPlayComplete ||
			events[2].ListenPercent != 100 ||
			!events[2].OccurredAt.Equal(thirdTime) {
			t.Errorf("events[2] = %+v, want play_complete 100%% at %v", events[2], thirdTime)
		}
		return nil
	}

	body := `{"events":[` +
		`{"track_id":"` + testTrackID.String() + `","event_type":"play_complete","listen_percent":95,"occurred_at":"2026-12-25T10:00:00Z"},` +
		`{"track_id":"` + testTrackID.String() + `","event_type":"skip","listen_percent":0,"occurred_at":"2026-12-25T13:00:00+03:00"},` +
		`{"track_id":"` + secondTrackID.String() + `","event_type":"play_complete","listen_percent":100,"occurred_at":"2026-12-25T10:00:00.123Z"}` +
		`]}`

	rec := env.requestWithBearer(http.MethodPost, "/api/v1/events", body, "Bearer valid-token")

	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202; body = %s", rec.Code, rec.Body.String())
	}
	assertJSONContentType(t, rec)
	if got := decodeBody[eventsResponse](t, rec); got.Ingested != 3 {
		t.Fatalf("response ingested = %d, want 3", got.Ingested)
	}
	if _, _, eventsCalls := env.store.calls(); eventsCalls != 1 {
		t.Fatalf("IngestEvents calls = %d, want 1", eventsCalls)
	}

	wantMetricCalls := []musicEventCall{
		{eventType: "play_complete", count: 1},
		{eventType: "skip", count: 1},
		{eventType: "play_complete", count: 1},
	}
	gotMetricCalls := env.metrics.eventCalls()
	if len(gotMetricCalls) != len(wantMetricCalls) {
		t.Fatalf("music event metric calls = %+v, want %+v", gotMetricCalls, wantMetricCalls)
	}
	for i := range wantMetricCalls {
		if gotMetricCalls[i] != wantMetricCalls[i] {
			t.Fatalf("music event metric call %d = %+v, want %+v", i, gotMetricCalls[i], wantMetricCalls[i])
		}
	}
	if len(env.metrics.attempts()) != 0 {
		t.Fatalf("auth attempts = %+v, want none", env.metrics.attempts())
	}
}

func TestEventsValidation(t *testing.T) {
	eventJSON := func(trackID, eventType string, percent int, occurredAt string) string {
		return fmt.Sprintf(
			`{"events":[{"track_id":%q,"event_type":%q,"listen_percent":%d,"occurred_at":%q}]}`,
			trackID, eventType, percent, occurredAt,
		)
	}

	tests := []struct {
		name string
		body string
	}{
		{name: "missing events field", body: `{}`},
		{name: "null events", body: `{"events":null}`},
		{name: "empty events batch", body: `{"events":[]}`},
		{name: "events wrong type", body: `{"events":{}}`},
		{
			name: "malformed track id",
			body: eventJSON("not-a-uuid", "skip", 10, "2026-12-25T10:00:00Z"),
		},
		{
			name: "nil track id",
			body: eventJSON(uuid.Nil.String(), "skip", 10, "2026-12-25T10:00:00Z"),
		},
		{
			name: "empty track id",
			body: eventJSON("", "skip", 10, "2026-12-25T10:00:00Z"),
		},
		{
			name: "numeric track id",
			body: `{"events":[{"track_id":123,"event_type":"skip","listen_percent":10,"occurred_at":"2026-12-25T10:00:00Z"}]}`,
		},
		{
			name: "invalid event type",
			body: eventJSON(testTrackID.String(), "pause", 10, "2026-12-25T10:00:00Z"),
		},
		{
			name: "empty event type",
			body: eventJSON(testTrackID.String(), "", 10, "2026-12-25T10:00:00Z"),
		},
		{
			name: "numeric event type",
			body: `{"events":[{"track_id":"` + testTrackID.String() + `","event_type":1,"listen_percent":10,"occurred_at":"2026-12-25T10:00:00Z"}]}`,
		},
		{
			name: "negative listen percent",
			body: eventJSON(testTrackID.String(), "skip", -1, "2026-12-25T10:00:00Z"),
		},
		{
			name: "listen percent above 100",
			body: eventJSON(testTrackID.String(), "skip", 101, "2026-12-25T10:00:00Z"),
		},
		{
			name: "listen percent string",
			body: `{"events":[{"track_id":"` + testTrackID.String() + `","event_type":"skip","listen_percent":"10","occurred_at":"2026-12-25T10:00:00Z"}]}`,
		},
		{
			name: "occurred_at with space instead of T",
			body: eventJSON(testTrackID.String(), "skip", 10, "2026-12-25 10:00:00Z"),
		},
		{
			name: "occurred_at date only",
			body: eventJSON(testTrackID.String(), "skip", 10, "2026-12-25"),
		},
		{
			name: "missing occurred_at",
			body: eventJSON(testTrackID.String(), "skip", 10, ""),
		},
		{
			name: "null occurred_at",
			body: `{"events":[{"track_id":"` + testTrackID.String() + `","event_type":"skip","listen_percent":10,"occurred_at":null}]}`,
		},
		{
			name: "numeric occurred_at",
			body: `{"events":[{"track_id":"` + testTrackID.String() + `","event_type":"skip","listen_percent":10,"occurred_at":1766656800}]}`,
		},
		{
			name: "one invalid event rejects whole batch",
			body: `{"events":[` +
				`{"track_id":"` + testTrackID.String() + `","event_type":"skip","listen_percent":10,"occurred_at":"2026-12-25T10:00:00Z"},` +
				`{"track_id":"` + testTrackID.String() + `","event_type":"skip","listen_percent":101,"occurred_at":"2026-12-25T10:00:00Z"}` +
				`]}`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)

			rec := env.requestWithBearer(http.MethodPost, "/api/v1/events", tc.body, "Bearer valid-token")

			assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")
			if _, _, eventsCalls := env.store.calls(); eventsCalls != 0 {
				t.Fatalf("IngestEvents called %d times, want 0", eventsCalls)
			}
			if calls := env.metrics.eventCalls(); len(calls) != 0 {
				t.Fatalf("music event metrics changed on validation failure: %+v", calls)
			}
			if len(env.metrics.attempts()) != 0 {
				t.Fatalf("auth attempts = %+v, want none", env.metrics.attempts())
			}
		})
	}
}

func TestEventsStoreFailureDoesNotIncrementMetrics(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		unknown    bool
	}{
		{
			name:       "validation failure rolls back metrics",
			err:        fmt.Errorf("event batch: %w", domain.ErrValidation),
			wantStatus: http.StatusBadRequest,
			wantCode:   "VALIDATION_ERROR",
		},
		{
			name:       "storage failure leaves metrics unchanged",
			err:        errors.New("listening_events insert failed"),
			wantStatus: http.StatusInternalServerError,
			wantCode:   "INTERNAL_ERROR",
			unknown:    true,
		},
	}

	body := `{"events":[` +
		`{"track_id":"` + testTrackID.String() + `","event_type":"play_complete","listen_percent":100,"occurred_at":"2026-12-25T10:00:00Z"},` +
		`{"track_id":"` + testTrackID.String() + `","event_type":"like","listen_percent":50,"occurred_at":"2026-12-25T10:01:00Z"}` +
		`]}`

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.store.eventsFn = func(
				_ context.Context,
				userID uuid.UUID,
				events []domain.ListeningEventInput,
			) error {
				if userID != testUserID {
					t.Errorf("userID = %s, want %s", userID, testUserID)
				}
				if len(events) != 2 {
					t.Errorf("batch size = %d, want 2", len(events))
				}
				return tc.err
			}

			rec := env.requestWithBearer(http.MethodPost, "/api/v1/events", body, "Bearer valid-token")

			assertAPIError(t, rec, tc.wantStatus, tc.wantCode)
			if _, _, eventsCalls := env.store.calls(); eventsCalls != 1 {
				t.Fatalf("IngestEvents calls = %d, want 1", eventsCalls)
			}
			if calls := env.metrics.eventCalls(); len(calls) != 0 {
				t.Fatalf("music event metrics incremented despite store failure: %+v", calls)
			}
			if tc.unknown && !strings.Contains(env.logs.String(), "listening_events insert failed") {
				t.Fatalf("unknown error was not logged: %s", env.logs.String())
			}
		})
	}
}

func TestProtectedMusicRoutesRequireBearerToken(t *testing.T) {
	endpoints := []struct {
		name   string
		method string
		target string
		body   string
	}{
		{
			name:   "resolve track",
			method: http.MethodPost,
			target: "/api/v1/tracks/resolve-sync",
			body:   `{"provider":"yt_music","external_id":"ext","artist":"Artist","title":"Title","duration_sec":120}`,
		},
		{
			name:   "reaction",
			method: http.MethodPut,
			target: "/api/v1/tracks/" + testTrackID.String() + "/reaction",
			body:   `{"reaction":1}`,
		},
		{
			name:   "events",
			method: http.MethodPost,
			target: "/api/v1/events",
			body:   `{"events":[{"track_id":"` + testTrackID.String() + `","event_type":"skip","listen_percent":10,"occurred_at":"2026-12-25T10:00:00Z"}]}`,
		},
	}

	for _, ep := range endpoints {
		t.Run(ep.name+"/missing token", func(t *testing.T) {
			env := newTestEnv(t)

			rec := env.request(ep.method, ep.target, ep.body)

			assertAPIError(t, rec, http.StatusUnauthorized, "UNAUTHORIZED")
			if env.tokens.callCount() != 0 {
				t.Fatalf("token parser called %d times, want 0", env.tokens.callCount())
			}
			resolveCalls, reactionCalls, eventsCalls := env.store.calls()
			if resolveCalls+reactionCalls+eventsCalls != 0 {
				t.Fatalf("music store called without bearer token")
			}
		})

		t.Run(ep.name+"/invalid token", func(t *testing.T) {
			env := newTestEnv(t)
			env.tokens.err = auth.ErrInvalidAccessToken

			rec := env.requestWithBearer(ep.method, ep.target, ep.body, "Bearer invalid-token")

			assertAPIError(t, rec, http.StatusUnauthorized, "UNAUTHORIZED")
			if env.tokens.callCount() != 1 {
				t.Fatalf("token parser called %d times, want 1", env.tokens.callCount())
			}
			resolveCalls, reactionCalls, eventsCalls := env.store.calls()
			if resolveCalls+reactionCalls+eventsCalls != 0 {
				t.Fatalf("music store called with invalid bearer token")
			}
		})
	}
}
