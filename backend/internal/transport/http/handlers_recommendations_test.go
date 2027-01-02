package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"music-player-backend/internal/auth"
	"music-player-backend/internal/domain"
)

type fakeRecommendationService struct {
	mu sync.Mutex

	waveFn           func(context.Context, uuid.UUID, int) (domain.RecommendationWave, error)
	relatedFn        func(context.Context, uuid.UUID, domain.RecoProvider, []domain.RelatedTrackInput) (int, error)
	statsFn          func(context.Context, int) (domain.RecoStats, error)
	settingsFn       func(context.Context) (domain.RecommendationSettings, error)
	updateSettingsFn func(
		context.Context,
		domain.RecommendationSettings,
		uuid.UUID,
	) (domain.RecommendationSettings, error)

	waveCalls           int
	relatedCalls        int
	statsCalls          int
	settingsCalls       int
	updateSettingsCalls int

	lastUser      uuid.UUID
	lastLimit     int
	lastSourceID  uuid.UUID
	lastProvider  domain.RecoProvider
	lastItems     []domain.RelatedTrackInput
	lastDays      int
	lastSettings  domain.RecommendationSettings
	lastUpdatedBy uuid.UUID
}

func (f *fakeRecommendationService) GenerateWave(
	ctx context.Context,
	userID uuid.UUID,
	limit int,
) (domain.RecommendationWave, error) {
	f.mu.Lock()
	f.waveCalls++
	f.lastUser = userID
	f.lastLimit = limit
	fn := f.waveFn
	f.mu.Unlock()
	if fn == nil {
		return domain.RecommendationWave{}, nil
	}
	return fn(ctx, userID, limit)
}

func (f *fakeRecommendationService) IngestRelated(
	ctx context.Context,
	sourceTrackID uuid.UUID,
	provider domain.RecoProvider,
	items []domain.RelatedTrackInput,
) (int, error) {
	f.mu.Lock()
	f.relatedCalls++
	f.lastSourceID = sourceTrackID
	f.lastProvider = provider
	f.lastItems = append([]domain.RelatedTrackInput(nil), items...)
	fn := f.relatedFn
	f.mu.Unlock()
	if fn == nil {
		return len(items), nil
	}
	return fn(ctx, sourceTrackID, provider, items)
}

func (f *fakeRecommendationService) Stats(ctx context.Context, days int) (domain.RecoStats, error) {
	f.mu.Lock()
	f.statsCalls++
	f.lastDays = days
	fn := f.statsFn
	f.mu.Unlock()
	if fn == nil {
		return domain.RecoStats{}, nil
	}
	return fn(ctx, days)
}

func (f *fakeRecommendationService) Settings(
	ctx context.Context,
) (domain.RecommendationSettings, error) {
	f.mu.Lock()
	f.settingsCalls++
	fn := f.settingsFn
	f.mu.Unlock()
	if fn == nil {
		return domain.DefaultRecommendationSettings(), nil
	}
	return fn(ctx)
}

func (f *fakeRecommendationService) UpdateSettings(
	ctx context.Context,
	settings domain.RecommendationSettings,
	updatedBy uuid.UUID,
) (domain.RecommendationSettings, error) {
	f.mu.Lock()
	f.updateSettingsCalls++
	f.lastSettings = settings
	f.lastUpdatedBy = updatedBy
	fn := f.updateSettingsFn
	f.mu.Unlock()
	if fn == nil {
		return settings, nil
	}
	return fn(ctx, settings, updatedBy)
}

func (f *fakeRecommendationService) calls() (wave, related, stats int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.waveCalls, f.relatedCalls, f.statsCalls
}

func withPrincipal(req *http.Request, userID uuid.UUID, role domain.Role) *http.Request {
	ctx := context.WithValue(req.Context(), principalContextKey{}, auth.Principal{
		UserID: userID,
		Role:   role,
	})
	return req.WithContext(ctx)
}

func serveRecommendation(
	t *testing.T,
	handler http.Handler,
	method, target, body string,
	userID uuid.UUID,
	role domain.Role,
	withUser bool,
) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if withUser {
		req = withPrincipal(req, userID, role)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestRecommendationHandlerWave(t *testing.T) {
	userID := uuid.MustParse("11111111-1111-7111-8111-111111111111")
	batchID := uuid.MustParse("22222222-2222-7222-8222-222222222222")
	recID1 := uuid.MustParse("33333333-3333-7333-8333-333333333331")
	recID2 := uuid.MustParse("33333333-3333-7333-8333-333333333332")
	trackID := uuid.MustParse("44444444-4444-7444-8444-444444444444")

	service := &fakeRecommendationService{
		waveFn: func(context.Context, uuid.UUID, int) (domain.RecommendationWave, error) {
			return domain.RecommendationWave{
				BatchID:   batchID,
				ColdStart: false,
				Items: []domain.RecommendationItem{
					{
						RecommendationID: recID1,
						TrackID:          &trackID,
						Artist:           "Artist One",
						Title:            "Title One",
						DurationSec:      210,
						CoverURL:         "https://img.test/one.jpg",
						SourceBucket:     domain.RecoBucketGraphDiscovery,
						GraphProvider:    domain.RecoProviderYTRelated,
						PredictedScore:   7.5,
						Sources: []domain.TrackSource{
							{Provider: domain.ProviderYTMusic, ExternalID: "yt-1"},
							{Provider: domain.ProviderSoundCloud, ExternalID: "sc-1"},
						},
					},
					{
						RecommendationID: recID2,
						TrackID:          nil,
						Artist:           "Artist Two",
						Title:            "Title Two",
						DurationSec:      190,
						CoverURL:         "",
						SourceBucket:     domain.RecoBucketColdStart,
						GraphProvider:    domain.RecoProviderChart,
						Sources:          nil,
					},
				},
			}, nil
		},
	}
	handler := NewRecommendationHandler(service, nil)

	t.Run("unauthenticated", func(t *testing.T) {
		rec := serveRecommendation(t, handler, http.MethodGet, "/api/v1/recommendations/wave", "", userID, domain.RoleUser, false)
		assertAPIError(t, rec, http.StatusUnauthorized, "UNAUTHORIZED")
		if wave, _, _ := service.calls(); wave != 0 {
			t.Fatalf("service.GenerateWave calls = %d, want 0", wave)
		}
	})

	t.Run("response shape", func(t *testing.T) {
		rec := serveRecommendation(t, handler, http.MethodGet, "/api/v1/recommendations/wave?limit=7", "", userID, domain.RoleUser, true)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
		}
		assertJSONContentType(t, rec)
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		if body["batch_id"] != batchID.String() || body["cold_start"] != false {
			t.Errorf("wave envelope = %v", body)
		}
		items, ok := body["items"].([]any)
		if !ok || len(items) != 2 {
			t.Fatalf("items = %#v, want 2", body["items"])
		}
		first := items[0].(map[string]any)
		if first["recommendation_id"] != recID1.String() ||
			first["track_id"] != trackID.String() ||
			first["artist"] != "Artist One" ||
			first["title"] != "Title One" ||
			first["duration_sec"] != float64(210) ||
			first["cover_url"] != "https://img.test/one.jpg" ||
			first["source_bucket"] != "graph_discovery" ||
			first["graph_provider"] != "yt_related" {
			t.Errorf("first item = %v", first)
		}
		if _, exists := first["predicted_score"]; exists {
			t.Error("wave response exposes internal predicted_score")
		}
		sources := first["sources"].([]any)
		if len(sources) != 2 ||
			sources[0].(map[string]any)["provider"] != "yt_music" ||
			sources[0].(map[string]any)["external_id"] != "yt-1" ||
			sources[1].(map[string]any)["provider"] != "soundcloud" ||
			sources[1].(map[string]any)["external_id"] != "sc-1" {
			t.Errorf("first sources = %#v", first["sources"])
		}
		second := items[1].(map[string]any)
		if value, exists := second["track_id"]; !exists || value != nil {
			t.Errorf("second track_id = %#v, want explicit null", value)
		}
		emptySources, ok := second["sources"].([]any)
		if !ok || len(emptySources) != 0 {
			t.Errorf("second sources = %#v, want []", second["sources"])
		}
		for _, forbidden := range []string{"stream_url", "audio_url", "download_url", "password", "token"} {
			if strings.Contains(rec.Body.String(), forbidden) {
				t.Errorf("response leaks %q: %s", forbidden, rec.Body.String())
			}
		}
		if service.lastUser != userID || service.lastLimit != 7 {
			t.Errorf("service args user=%s limit=%d, want %s/7", service.lastUser, service.lastLimit, userID)
		}
	})
}

func TestRecommendationHandlerWaveLimitValidation(t *testing.T) {
	userID := uuid.MustParse("11111111-1111-7111-8111-111111111112")
	tests := []struct {
		name      string
		target    string
		wantLimit int
		wantCode  int
	}{
		{name: "default", target: "/api/v1/recommendations/wave", wantLimit: 20, wantCode: 200},
		{name: "minimum", target: "/api/v1/recommendations/wave?limit=1", wantLimit: 1, wantCode: 200},
		{name: "maximum", target: "/api/v1/recommendations/wave?limit=50", wantLimit: 50, wantCode: 200},
		{name: "leading zeroes", target: "/api/v1/recommendations/wave?limit=007", wantLimit: 7, wantCode: 200},
		{name: "unrelated query ignored", target: "/api/v1/recommendations/wave?limit=5&foo=bar", wantLimit: 5, wantCode: 200},
		{name: "zero", target: "/api/v1/recommendations/wave?limit=0", wantCode: 400},
		{name: "negative", target: "/api/v1/recommendations/wave?limit=-1", wantCode: 400},
		{name: "too large", target: "/api/v1/recommendations/wave?limit=51", wantCode: 400},
		{name: "non numeric", target: "/api/v1/recommendations/wave?limit=abc", wantCode: 400},
		{name: "empty", target: "/api/v1/recommendations/wave?limit=", wantCode: 400},
		{name: "fractional", target: "/api/v1/recommendations/wave?limit=1.5", wantCode: 400},
		{name: "space", target: "/api/v1/recommendations/wave?limit=%205", wantCode: 400},
		{name: "overflow", target: "/api/v1/recommendations/wave?limit=99999999999999999999999", wantCode: 400},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			service := &fakeRecommendationService{
				waveFn: func(context.Context, uuid.UUID, int) (domain.RecommendationWave, error) {
					return domain.RecommendationWave{BatchID: uuid.New(), Items: nil}, nil
				},
			}
			handler := NewRecommendationHandler(service, nil)
			rec := serveRecommendation(t, handler, http.MethodGet, tc.target, "", userID, domain.RoleUser, true)
			if tc.wantCode == http.StatusBadRequest {
				assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")
				if wave, _, _ := service.calls(); wave != 0 {
					t.Fatalf("service called on invalid query: %d", wave)
				}
				return
			}
			if rec.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d; body = %s", rec.Code, tc.wantCode, rec.Body.String())
			}
			if service.lastLimit != tc.wantLimit {
				t.Errorf("limit passed = %d, want %d", service.lastLimit, tc.wantLimit)
			}
			if !strings.Contains(rec.Body.String(), `"items":[]`) {
				t.Errorf("nil items encoded as %s, want []", rec.Body.String())
			}
		})
	}
}

func TestRecommendationHandlerWaveServiceErrors(t *testing.T) {
	userID := uuid.MustParse("11111111-1111-7111-8111-111111111113")
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		unknown    bool
	}{
		{name: "domain validation", err: errors.Join(domain.ErrValidation, errors.New("bad")), wantStatus: 400, wantCode: "VALIDATION_ERROR"},
		{name: "missing track", err: domain.ErrTrackNotFound, wantStatus: 404, wantCode: "TRACK_NOT_FOUND"},
		{name: "unknown", err: errors.New("wave engine exploded"), wantStatus: 500, wantCode: "INTERNAL_ERROR", unknown: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			service := &fakeRecommendationService{
				waveFn: func(context.Context, uuid.UUID, int) (domain.RecommendationWave, error) {
					return domain.RecommendationWave{}, tc.err
				},
			}
			logs := &bytes.Buffer{}
			logger := slog.New(slog.NewTextHandler(logs, nil))
			handler := NewRecommendationHandler(service, logger)
			rec := serveRecommendation(t, handler, http.MethodGet, "/api/v1/recommendations/wave", "", userID, domain.RoleUser, true)
			assertAPIError(t, rec, tc.wantStatus, tc.wantCode)
			if tc.unknown && !strings.Contains(logs.String(), "wave engine exploded") {
				t.Errorf("unknown error not logged: %s", logs.String())
			}
		})
	}

	t.Run("nil service", func(t *testing.T) {
		handler := NewRecommendationHandler(nil, nil)
		rec := serveRecommendation(t, handler, http.MethodGet, "/api/v1/recommendations/wave", "", userID, domain.RoleUser, true)
		assertAPIError(t, rec, http.StatusInternalServerError, "INTERNAL_ERROR")
	})
}

func TestRecommendationHandlerRelated(t *testing.T) {
	userID := uuid.MustParse("11111111-1111-7111-8111-111111111114")
	trackID := uuid.MustParse("44444444-4444-7444-8444-444444444445")
	validBody := `{"provider":"yt_related","items":[` +
		`{"external_id":" ext-1 ","artist":" Artist 1 ","title":" Title 1 ","duration_sec":180,"cover_url":" https://img.test/1.jpg "},` +
		`{"external_id":"ext-2","artist":"Artist 2","title":"Title 2","duration_sec":600}` +
		`]}`

	t.Run("unauthenticated", func(t *testing.T) {
		service := &fakeRecommendationService{}
		handler := NewRecommendationHandler(service, nil)
		rec := serveRecommendation(t, handler, http.MethodPost, "/api/v1/tracks/"+trackID.String()+"/related", validBody, userID, domain.RoleUser, false)
		assertAPIError(t, rec, http.StatusUnauthorized, "UNAUTHORIZED")
		if _, related, _ := service.calls(); related != 0 {
			t.Fatalf("service.IngestRelated calls = %d, want 0", related)
		}
	})

	t.Run("allowed for regular user", func(t *testing.T) {
		service := &fakeRecommendationService{
			relatedFn: func(context.Context, uuid.UUID, domain.RecoProvider, []domain.RelatedTrackInput) (int, error) {
				return 2, nil
			},
		}
		handler := NewRecommendationHandler(service, nil)
		rec := serveRecommendation(t, handler, http.MethodPost, "/api/v1/tracks/"+trackID.String()+"/related", validBody, userID, domain.RoleUser, true)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("status = %d, want 202; body = %s", rec.Code, rec.Body.String())
		}
		if _, related, _ := service.calls(); related != 1 {
			t.Fatalf("service.IngestRelated calls = %d, want 1", related)
		}
	})

	invalidCases := []struct {
		name   string
		target string
		body   string
	}{
		{name: "malformed track id", target: "/api/v1/tracks/not-a-uuid/related", body: validBody},
		{name: "nil track id", target: "/api/v1/tracks/" + uuid.Nil.String() + "/related", body: validBody},
		{name: "malformed json", body: `{"provider":`},
		{name: "unknown field", body: `{"provider":"yt_related","items":[],"extra":true}`},
		{name: "missing provider", body: `{"items":[{"external_id":"e","artist":"a","title":"t","duration_sec":120}]}`},
		{name: "wrong provider", body: `{"provider":"deezer","items":[{"external_id":"e","artist":"a","title":"t","duration_sec":120}]}`},
		{name: "missing items", body: `{"provider":"yt_related"}`},
		{name: "null items", body: `{"provider":"yt_related","items":null}`},
		{name: "empty items", body: `{"provider":"yt_related","items":[]}`},
		{name: "too many items", body: `{"provider":"yt_related","items":[` +
			strings.Repeat(`{"external_id":"e","artist":"a","title":"t","duration_sec":120},`, 15) +
			`{"external_id":"e","artist":"a","title":"t","duration_sec":120}]}`},
		{name: "duration 59", body: `{"provider":"yt_related","items":[{"external_id":"e","artist":"a","title":"t","duration_sec":59}]}`},
		{name: "duration 601", body: `{"provider":"yt_related","items":[{"external_id":"e","artist":"a","title":"t","duration_sec":601}]}`},
		{name: "missing duration", body: `{"provider":"yt_related","items":[{"external_id":"e","artist":"a","title":"t"}]}`},
		{name: "missing external id", body: `{"provider":"yt_related","items":[{"external_id":" ","artist":"a","title":"t","duration_sec":120}]}`},
		{name: "missing artist", body: `{"provider":"yt_related","items":[{"external_id":"e","artist":" ","title":"t","duration_sec":120}]}`},
		{name: "missing title", body: `{"provider":"yt_related","items":[{"external_id":"e","artist":"a","title":"","duration_sec":120}]}`},
		{name: "wrong duration type", body: `{"provider":"yt_related","items":[{"external_id":"e","artist":"a","title":"t","duration_sec":"120"}]}`},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			service := &fakeRecommendationService{}
			handler := NewRecommendationHandler(service, nil)
			target := tc.target
			if target == "" {
				target = "/api/v1/tracks/" + trackID.String() + "/related"
			}
			rec := serveRecommendation(t, handler, http.MethodPost, target, tc.body, userID, domain.RoleAdmin, true)
			assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")
			if _, related, _ := service.calls(); related != 0 {
				t.Fatalf("service.IngestRelated called %d times on invalid request", related)
			}
		})
	}

	t.Run("track not found", func(t *testing.T) {
		service := &fakeRecommendationService{
			relatedFn: func(context.Context, uuid.UUID, domain.RecoProvider, []domain.RelatedTrackInput) (int, error) {
				return 0, domain.ErrTrackNotFound
			},
		}
		handler := NewRecommendationHandler(service, nil)
		rec := serveRecommendation(t, handler, http.MethodPost, "/api/v1/tracks/"+trackID.String()+"/related", validBody, userID, domain.RoleAdmin, true)
		assertAPIError(t, rec, http.StatusNotFound, "TRACK_NOT_FOUND")
	})

	t.Run("unknown service error", func(t *testing.T) {
		service := &fakeRecommendationService{
			relatedFn: func(context.Context, uuid.UUID, domain.RecoProvider, []domain.RelatedTrackInput) (int, error) {
				return 0, errors.New("upsert exploded")
			},
		}
		logs := &bytes.Buffer{}
		handler := NewRecommendationHandler(service, slog.New(slog.NewTextHandler(logs, nil)))
		rec := serveRecommendation(t, handler, http.MethodPost, "/api/v1/tracks/"+trackID.String()+"/related", validBody, userID, domain.RoleAdmin, true)
		assertAPIError(t, rec, http.StatusInternalServerError, "INTERNAL_ERROR")
		if !strings.Contains(logs.String(), "upsert exploded") {
			t.Errorf("unknown error not logged: %s", logs.String())
		}
	})

	t.Run("success trims and passes payload", func(t *testing.T) {
		service := &fakeRecommendationService{
			relatedFn: func(context.Context, uuid.UUID, domain.RecoProvider, []domain.RelatedTrackInput) (int, error) {
				return 2, nil
			},
		}
		handler := NewRecommendationHandler(service, nil)
		rec := serveRecommendation(t, handler, http.MethodPost, "/api/v1/tracks/"+trackID.String()+"/related", validBody, userID, domain.RoleAdmin, true)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("status = %d, want 202; body = %s", rec.Code, rec.Body.String())
		}
		assertJSONContentType(t, rec)
		if got := decodeBody[relatedResponse](t, rec); got.Ingested != 2 {
			t.Errorf("ingested = %d, want 2", got.Ingested)
		}
		if service.lastSourceID != trackID || service.lastProvider != domain.RecoProviderYTRelated {
			t.Errorf("service args source=%s provider=%q", service.lastSourceID, service.lastProvider)
		}
		wantItems := []domain.RelatedTrackInput{
			{ExternalID: "ext-1", Artist: "Artist 1", Title: "Title 1", DurationSec: 180, CoverURL: "https://img.test/1.jpg"},
			{ExternalID: "ext-2", Artist: "Artist 2", Title: "Title 2", DurationSec: 600, CoverURL: ""},
		}
		if len(service.lastItems) != len(wantItems) {
			t.Fatalf("items = %+v, want %+v", service.lastItems, wantItems)
		}
		for i := range wantItems {
			if service.lastItems[i] != wantItems[i] {
				t.Errorf("items[%d] = %+v, want %+v", i, service.lastItems[i], wantItems[i])
			}
		}
	})

	t.Run("per-user rate limit", func(t *testing.T) {
		service := &fakeRecommendationService{}
		handler := NewRecommendationHandler(service, nil)
		for i := 0; i < relatedRateBurst; i++ {
			rec := serveRecommendation(
				t, handler, http.MethodPost,
				"/api/v1/tracks/"+trackID.String()+"/related",
				validBody, userID, domain.RoleUser, true,
			)
			if rec.Code != http.StatusAccepted {
				t.Fatalf("request %d status = %d, want 202; body = %s", i+1, rec.Code, rec.Body.String())
			}
		}
		limited := serveRecommendation(
			t, handler, http.MethodPost,
			"/api/v1/tracks/"+trackID.String()+"/related",
			validBody, userID, domain.RoleUser, true,
		)
		assertAPIError(t, limited, http.StatusTooManyRequests, "RATE_LIMITED")
		if limited.Header().Get("Retry-After") == "" {
			t.Fatal("rate-limited response is missing Retry-After")
		}
		if _, related, _ := service.calls(); related != relatedRateBurst {
			t.Fatalf("service.IngestRelated calls = %d, want %d", related, relatedRateBurst)
		}

		otherUser := uuid.MustParse("11111111-1111-7111-8111-111111111199")
		other := serveRecommendation(
			t, handler, http.MethodPost,
			"/api/v1/tracks/"+trackID.String()+"/related",
			validBody, otherUser, domain.RoleUser, true,
		)
		if other.Code != http.StatusAccepted {
			t.Fatalf("other user status = %d, want 202; body = %s", other.Code, other.Body.String())
		}
	})
}

func TestRecommendationHandlerStats(t *testing.T) {
	userID := uuid.MustParse("11111111-1111-7111-8111-111111111115")
	stats := domain.RecoStats{
		Days: 7,
		Groups: []domain.RecoStatsGroup{
			{
				SourceBucket:   domain.RecoBucketGraphDiscovery,
				GraphProvider:  domain.RecoProviderYTRelated,
				Impressions:    10,
				PlayComplete:   5,
				Skips:          2,
				Likes:          1,
				Dislikes:       0,
				CompletionRate: 0.5,
				SkipRate:       0.2,
				LikeRate:       0.1,
			},
			{
				SourceBucket:  domain.RecoBucketFamiliar,
				GraphProvider: domain.RecoProviderNone,
			},
		},
	}
	service := &fakeRecommendationService{
		statsFn: func(context.Context, int) (domain.RecoStats, error) {
			return stats, nil
		},
	}
	handler := NewRecommendationHandler(service, nil)

	t.Run("no principal", func(t *testing.T) {
		rec := serveRecommendation(t, handler, http.MethodGet, "/api/v1/admin/recommendations/stats", "", userID, domain.RoleAdmin, false)
		assertAPIError(t, rec, http.StatusUnauthorized, "UNAUTHORIZED")
		if _, _, calls := service.calls(); calls != 0 {
			t.Fatalf("service.Stats calls = %d, want 0", calls)
		}
	})

	t.Run("non-admin forbidden", func(t *testing.T) {
		rec := serveRecommendation(t, handler, http.MethodGet, "/api/v1/admin/recommendations/stats", "", userID, domain.RoleUser, true)
		assertAPIError(t, rec, http.StatusForbidden, "FORBIDDEN")
		if _, _, calls := service.calls(); calls != 0 {
			t.Fatalf("service.Stats calls = %d, want 0", calls)
		}
	})

	t.Run("success defaults and rates", func(t *testing.T) {
		rec := serveRecommendation(t, handler, http.MethodGet, "/api/v1/admin/recommendations/stats", "", userID, domain.RoleAdmin, true)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
		}
		assertJSONContentType(t, rec)
		body := decodeBody[recoStatsResponse](t, rec)
		if body.Days != 7 || service.lastDays != 7 || len(body.Groups) != 2 {
			t.Fatalf("stats response = %+v, lastDays=%d", body, service.lastDays)
		}
		first := body.Groups[0]
		if first.SourceBucket != "graph_discovery" ||
			first.GraphProvider != "yt_related" ||
			first.Impressions != 10 ||
			first.PlayComplete != 5 ||
			first.Skips != 2 ||
			first.Likes != 1 ||
			first.Dislikes != 0 ||
			first.CompletionRate != 0.5 ||
			first.SkipRate != 0.2 ||
			first.LikeRate != 0.1 {
			t.Errorf("first group = %+v", first)
		}
		second := body.Groups[1]
		if second.SourceBucket != "familiar" ||
			second.GraphProvider != "none" ||
			second.Impressions != 0 ||
			second.CompletionRate != 0 ||
			second.SkipRate != 0 ||
			second.LikeRate != 0 {
			t.Errorf("empty group = %+v", second)
		}
		validJSON := rec.Body.Bytes()
		if !strings.Contains(string(validJSON), `"groups":[{`) {
			t.Errorf("groups not JSON array: %s", validJSON)
		}
	})

	t.Run("days query", func(t *testing.T) {
		for _, tc := range []struct {
			query     string
			wantDays  int
			wantError bool
		}{
			{query: "?days=1", wantDays: 1},
			{query: "?days=365", wantDays: 365},
			{query: "?days=7&days=9", wantDays: 7},
			{query: "?days=0", wantError: true},
			{query: "?days=366", wantError: true},
			{query: "?days=-2", wantError: true},
			{query: "?days=abc", wantError: true},
			{query: "?days=", wantError: true},
			{query: "?days=1.5", wantError: true},
		} {
			t.Run(tc.query, func(t *testing.T) {
				service := &fakeRecommendationService{
					statsFn: func(context.Context, int) (domain.RecoStats, error) {
						return domain.RecoStats{Days: 1, Groups: nil}, nil
					},
				}
				handler := NewRecommendationHandler(service, nil)
				rec := serveRecommendation(t, handler, http.MethodGet, "/api/v1/admin/recommendations/stats"+tc.query, "", userID, domain.RoleAdmin, true)
				if tc.wantError {
					assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")
					if _, _, calls := service.calls(); calls != 0 {
						t.Fatalf("service.Stats called on invalid days")
					}
					return
				}
				if rec.Code != http.StatusOK {
					t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
				}
				if service.lastDays != tc.wantDays {
					t.Errorf("days passed = %d, want %d", service.lastDays, tc.wantDays)
				}
				body := decodeBody[recoStatsResponse](t, rec)
				if body.Days != tc.wantDays {
					t.Errorf("response days = %d, want %d", body.Days, tc.wantDays)
				}
				if !strings.Contains(rec.Body.String(), `"groups":[]`) {
					t.Errorf("nil groups not encoded as []: %s", rec.Body.String())
				}
			})
		}
	})

	t.Run("service errors", func(t *testing.T) {
		tests := []struct {
			err        error
			wantStatus int
			wantCode   string
			unknown    bool
		}{
			{err: errors.Join(domain.ErrValidation, errors.New("bad")), wantStatus: 400, wantCode: "VALIDATION_ERROR"},
			{err: domain.ErrTrackNotFound, wantStatus: 404, wantCode: "TRACK_NOT_FOUND"},
			{err: errors.New("stats query exploded"), wantStatus: 500, wantCode: "INTERNAL_ERROR", unknown: true},
		}
		for _, tc := range tests {
			service := &fakeRecommendationService{
				statsFn: func(context.Context, int) (domain.RecoStats, error) {
					return domain.RecoStats{}, tc.err
				},
			}
			logs := &bytes.Buffer{}
			handler := NewRecommendationHandler(service, slog.New(slog.NewTextHandler(logs, nil)))
			rec := serveRecommendation(t, handler, http.MethodGet, "/api/v1/admin/recommendations/stats", "", userID, domain.RoleAdmin, true)
			assertAPIError(t, rec, tc.wantStatus, tc.wantCode)
			if tc.unknown && !strings.Contains(logs.String(), "stats query exploded") {
				t.Errorf("unknown error not logged: %s", logs.String())
			}
		}
	})
}

func TestMountRecommendationRoutesWithAuthenticate(t *testing.T) {
	userID := uuid.MustParse("11111111-1111-7111-8111-111111111116")
	trackID := uuid.MustParse("44444444-4444-7444-8444-444444444446")
	service := &fakeRecommendationService{
		waveFn: func(context.Context, uuid.UUID, int) (domain.RecommendationWave, error) {
			return domain.RecommendationWave{BatchID: uuid.New(), Items: []domain.RecommendationItem{}}, nil
		},
		relatedFn: func(context.Context, uuid.UUID, domain.RecoProvider, []domain.RelatedTrackInput) (int, error) {
			return 1, nil
		},
		statsFn: func(context.Context, int) (domain.RecoStats, error) {
			return domain.RecoStats{Days: 7, Groups: []domain.RecoStatsGroup{}}, nil
		},
	}
	authenticate := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.Header.Get("Authorization") {
			case "Bearer user":
				r = withPrincipal(r, userID, domain.RoleUser)
			case "Bearer admin":
				r = withPrincipal(r, userID, domain.RoleAdmin)
			default:
				writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Unauthorized")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
	router := chi.NewRouter()
	MountRecommendationRoutes(router, authenticate, service, nil)

	t.Run("unauthenticated wrapper", func(t *testing.T) {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/recommendations/wave", nil))
		assertAPIError(t, rec, http.StatusUnauthorized, "UNAUTHORIZED")
	})

	t.Run("wave", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/recommendations/wave", nil)
		req.Header.Set("Authorization", "Bearer user")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("related", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/tracks/"+trackID.String()+"/related",
			strings.NewReader(`{"provider":"yt_related","items":[{"external_id":"e","artist":"a","title":"t","duration_sec":120}]}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer admin")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("status = %d, want 202; body = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("related regular user allowed", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/tracks/"+trackID.String()+"/related",
			strings.NewReader(`{"provider":"yt_related","items":[{"external_id":"e","artist":"a","title":"t","duration_sec":120}]}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer user")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("status = %d, want 202; body = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("stats admin", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/recommendations/stats", nil)
		req.Header.Set("Authorization", "Bearer admin")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("stats user forbidden", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/recommendations/stats", nil)
		req.Header.Set("Authorization", "Bearer user")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		assertAPIError(t, rec, http.StatusForbidden, "FORBIDDEN")
	})

	t.Run("settings admin", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/recommendations/settings", nil)
		req.Header.Set("Authorization", "Bearer admin")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("settings user forbidden", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/recommendations/settings", nil)
		req.Header.Set("Authorization", "Bearer user")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		assertAPIError(t, rec, http.StatusForbidden, "FORBIDDEN")
	})
}

func TestNewRecommendationHandlerStandaloneMount(t *testing.T) {
	userID := uuid.MustParse("11111111-1111-7111-8111-111111111117")
	service := &fakeRecommendationService{
		waveFn: func(context.Context, uuid.UUID, int) (domain.RecommendationWave, error) {
			return domain.RecommendationWave{BatchID: uuid.New(), Items: []domain.RecommendationItem{}}, nil
		},
	}
	root := chi.NewRouter()
	principalMiddleware := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(
				context.WithValue(r.Context(), principalContextKey{}, auth.Principal{UserID: userID, Role: domain.RoleUser}),
			))
		})
	}
	root.With(principalMiddleware).Mount("/", NewRecommendationHandler(service, nil))

	rec := httptest.NewRecorder()
	root.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/recommendations/wave", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("mounted NewRecommendationHandler status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
}

func TestRecommendationSettingsHandlers(t *testing.T) {
	userID := uuid.MustParse("11111111-1111-7111-8111-111111111118")
	updatedAt := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	settings := domain.DefaultRecommendationSettings()
	settings.UpdatedAt = updatedAt
	settings.UpdatedByUsername = "root"
	service := &fakeRecommendationService{
		settingsFn: func(context.Context) (domain.RecommendationSettings, error) {
			return settings, nil
		},
		updateSettingsFn: func(
			_ context.Context,
			input domain.RecommendationSettings,
			_ uuid.UUID,
		) (domain.RecommendationSettings, error) {
			input.UpdatedAt = updatedAt
			input.UpdatedByUsername = "root"
			return input, nil
		},
	}
	handler := NewRecommendationHandler(service, nil)

	t.Run("get unauthorized", func(t *testing.T) {
		rec := serveRecommendation(
			t,
			handler,
			http.MethodGet,
			"/api/v1/admin/recommendations/settings",
			"",
			userID,
			domain.RoleAdmin,
			false,
		)
		assertAPIError(t, rec, http.StatusUnauthorized, "UNAUTHORIZED")
	})

	t.Run("get non-admin forbidden", func(t *testing.T) {
		rec := serveRecommendation(
			t,
			handler,
			http.MethodGet,
			"/api/v1/admin/recommendations/settings",
			"",
			userID,
			domain.RoleUser,
			true,
		)
		assertAPIError(t, rec, http.StatusForbidden, "FORBIDDEN")
	})

	t.Run("get success", func(t *testing.T) {
		rec := serveRecommendation(
			t,
			handler,
			http.MethodGet,
			"/api/v1/admin/recommendations/settings",
			"",
			userID,
			domain.RoleAdmin,
			true,
		)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
		}
		assertJSONContentType(t, rec)
		body := decodeBody[recommendationSettingsEnvelope](t, rec)
		got := body.Settings
		if got.GraphDiscoveryWeight != 4 || got.FamiliarWeight != 3 ||
			got.SocialWeight != 2 || got.ExplorationWeight != 1 ||
			got.DecayLambda != 0.03 || got.ProfileHorizonDays != 90 ||
			got.RecentPlayedHours != 48 || got.FamiliarUnplayedHours != 168 ||
			got.SkipWindowMinutes != 15 || got.SkipPenaltyMultiplier != 0.2 ||
			got.ColdStartMinPositive != 3 || got.AntiClumpWindow != 4 ||
			got.UpdatedAt != "2026-12-25T12:00:00Z" || got.UpdatedByUsername != "root" {
			t.Errorf("settings = %+v", got)
		}
	})

	t.Run("put success", func(t *testing.T) {
		payload := `{
			"graph_discovery_weight": 5,
			"familiar_weight": 4,
			"social_weight": 2,
			"exploration_weight": 1,
			"decay_lambda": 0.04,
			"profile_horizon_days": 60,
			"recent_played_hours": 24,
			"familiar_unplayed_hours": 120,
			"skip_window_minutes": 10,
			"skip_penalty_multiplier": 0.35,
			"cold_start_min_positive": 4,
			"anti_clump_window": 3
		}`
		rec := serveRecommendation(
			t,
			handler,
			http.MethodPut,
			"/api/v1/admin/recommendations/settings",
			payload,
			userID,
			domain.RoleAdmin,
			true,
		)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
		}
		body := decodeBody[recommendationSettingsEnvelope](t, rec)
		if body.Settings.GraphDiscoveryWeight != 5 ||
			body.Settings.DecayLambda != 0.04 ||
			body.Settings.SkipPenaltyMultiplier != 0.35 ||
			body.Settings.AntiClumpWindow != 3 {
			t.Errorf("updated settings = %+v", body.Settings)
		}
		if service.updateSettingsCalls != 1 || service.lastUpdatedBy != userID {
			t.Errorf(
				"update calls = %d, updatedBy = %s",
				service.updateSettingsCalls,
				service.lastUpdatedBy,
			)
		}
		if service.lastSettings.GraphDiscoveryWeight != 5 ||
			service.lastSettings.ProfileHorizonDays != 60 ||
			service.lastSettings.SkipWindowMinutes != 10 {
			t.Errorf("service input = %+v", service.lastSettings)
		}
	})

	t.Run("put missing field validation", func(t *testing.T) {
		rec := serveRecommendation(
			t,
			handler,
			http.MethodPut,
			"/api/v1/admin/recommendations/settings",
			`{"graph_discovery_weight": 4}`,
			userID,
			domain.RoleAdmin,
			true,
		)
		assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")
	})

	t.Run("put invalid range validation", func(t *testing.T) {
		payload := `{
			"graph_discovery_weight": 0,
			"familiar_weight": 0,
			"social_weight": 0,
			"exploration_weight": 0,
			"decay_lambda": 0.04,
			"profile_horizon_days": 60,
			"recent_played_hours": 24,
			"familiar_unplayed_hours": 120,
			"skip_window_minutes": 10,
			"skip_penalty_multiplier": 0.35,
			"cold_start_min_positive": 4,
			"anti_clump_window": 3
		}`
		rec := serveRecommendation(
			t,
			handler,
			http.MethodPut,
			"/api/v1/admin/recommendations/settings",
			payload,
			userID,
			domain.RoleAdmin,
			true,
		)
		assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")
	})

	t.Run("put non-admin forbidden", func(t *testing.T) {
		rec := serveRecommendation(
			t,
			handler,
			http.MethodPut,
			"/api/v1/admin/recommendations/settings",
			`{}`,
			userID,
			domain.RoleUser,
			true,
		)
		assertAPIError(t, rec, http.StatusForbidden, "FORBIDDEN")
	})
}
