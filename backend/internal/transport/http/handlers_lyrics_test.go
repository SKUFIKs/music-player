package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	"music-player-backend/internal/lyrics"
)

type lyricsTestService struct {
	mu sync.Mutex

	calls       int
	lastTrackID uuid.UUID
	result      domain.TrackLyrics
	err         error
	fn          func(context.Context, uuid.UUID) (domain.TrackLyrics, error)
}

func (s *lyricsTestService) GetLyrics(
	ctx context.Context,
	trackID uuid.UUID,
) (domain.TrackLyrics, error) {
	s.mu.Lock()
	s.calls++
	s.lastTrackID = trackID
	fn := s.fn
	result := s.result
	err := s.err
	s.mu.Unlock()
	if fn != nil {
		return fn(ctx, trackID)
	}
	return result, err
}

func (s *lyricsTestService) callInfo() (int, uuid.UUID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls, s.lastTrackID
}

type lyricsTestTokenVerifier struct {
	mu        sync.Mutex
	principal auth.Principal
	err       error
	calls     int
	lastToken string
}

func (v *lyricsTestTokenVerifier) ParseAccessToken(raw string) (auth.Principal, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.calls++
	v.lastToken = raw
	if v.err != nil {
		return auth.Principal{}, v.err
	}
	return v.principal, nil
}

func (v *lyricsTestTokenVerifier) callCount() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.calls
}

func newLyricsTestLogger() (*slog.Logger, *bytes.Buffer) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	return logger, &logs
}

func newLyricsTestRouterWithPrincipal(
	h *LyricsHandler,
	principal *auth.Principal,
) http.Handler {
	r := chi.NewRouter()
	if principal != nil {
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				ctx := context.WithValue(req.Context(), principalContextKey{}, *principal)
				next.ServeHTTP(w, req.WithContext(ctx))
			})
		})
	}
	h.RegisterRoutes(r)
	return r
}

func newLyricsTestAuthenticatedRouter(
	h *LyricsHandler,
	verifier auth.TokenVerifier,
	logger *slog.Logger,
) http.Handler {
	a := &api{
		deps:   Dependencies{Tokens: verifier},
		logger: logger,
	}
	r := chi.NewRouter()
	r.Group(func(r chi.Router) {
		r.Use(a.authenticate)
		h.RegisterRoutes(r)
	})
	return r
}

func serveLyricsRequest(
	router http.Handler,
	target, bearer string,
) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	if bearer != "" {
		req.Header.Set("Authorization", bearer)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestLyricsHandlerRequiresPrincipal(t *testing.T) {
	logger, _ := newLyricsTestLogger()
	service := &lyricsTestService{}
	router := newLyricsTestRouterWithPrincipal(NewLyricsHandler(service, logger), nil)

	rec := serveLyricsRequest(
		router,
		"/api/v1/tracks/"+testTrackID.String()+"/lyrics",
		"",
	)

	assertAPIError(t, rec, http.StatusUnauthorized, "UNAUTHORIZED")
	if calls, _ := service.callInfo(); calls != 0 {
		t.Fatalf("service calls = %d, want 0 without principal", calls)
	}
}

func TestLyricsHandlerAuthenticateMiddleware(t *testing.T) {
	tests := []struct {
		name          string
		authorization string
		verifierErr   error
		wantStatus    int
		wantCode      string
		wantCalls     int
	}{
		{
			name:       "missing header",
			wantStatus: http.StatusUnauthorized,
			wantCode:   "UNAUTHORIZED",
		},
		{
			name:          "wrong scheme",
			authorization: "Basic abc",
			wantStatus:    http.StatusUnauthorized,
			wantCode:      "UNAUTHORIZED",
		},
		{
			name:          "empty bearer",
			authorization: "Bearer ",
			wantStatus:    http.StatusUnauthorized,
			wantCode:      "UNAUTHORIZED",
		},
		{
			name:          "invalid token",
			authorization: "Bearer invalid-token",
			verifierErr:   auth.ErrInvalidAccessToken,
			wantStatus:    http.StatusUnauthorized,
			wantCode:      "UNAUTHORIZED",
			wantCalls:     1,
		},
		{
			name:          "valid token",
			authorization: "Bearer valid-token",
			wantStatus:    http.StatusOK,
			wantCalls:     1,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			logger, _ := newLyricsTestLogger()
			service := &lyricsTestService{
				result: domain.TrackLyrics{
					TrackID:      testTrackID,
					SyncedLyrics: "[00:01.00] line",
					PlainLyrics:  "line",
				},
			}
			verifier := &lyricsTestTokenVerifier{
				principal: auth.Principal{UserID: testUserID, Role: domain.RoleUser},
				err:       tc.verifierErr,
			}
			router := newLyricsTestAuthenticatedRouter(
				NewLyricsHandler(service, logger),
				verifier,
				logger,
			)

			rec := serveLyricsRequest(
				router,
				"/api/v1/tracks/"+testTrackID.String()+"/lyrics",
				tc.authorization,
			)

			if tc.wantStatus != http.StatusOK {
				assertAPIError(t, rec, tc.wantStatus, tc.wantCode)
				if calls, _ := service.callInfo(); calls != 0 {
					t.Fatalf("service calls = %d, want 0", calls)
				}
			} else {
				if rec.Code != http.StatusOK {
					t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
				}
				assertJSONContentType(t, rec)
				if calls, _ := service.callInfo(); calls != 1 {
					t.Fatalf("service calls = %d, want 1", calls)
				}
			}
			if got := verifier.callCount(); got != tc.wantCalls {
				t.Fatalf("token verifier calls = %d, want %d", got, tc.wantCalls)
			}
		})
	}
}

func TestLyricsHandlerSuccess(t *testing.T) {
	logger, logs := newLyricsTestLogger()
	service := &lyricsTestService{
		result: domain.TrackLyrics{
			TrackID:      testTrackID,
			SyncedLyrics: "[00:01.00] Привет \"мир\"\n[00:02.00] <line> & more",
			PlainLyrics:  "Привет \"мир\"\n<line> & more",
			Instrumental: true,
			Provider:     domain.LyricsProviderLRCLIB,
			FetchedAt:    time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC),
		},
	}
	principal := auth.Principal{UserID: testUserID, Role: domain.RoleUser}
	router := newLyricsTestRouterWithPrincipal(NewLyricsHandler(service, logger), &principal)

	rec := serveLyricsRequest(
		router,
		"/api/v1/tracks/"+testTrackID.String()+"/lyrics?ignored=1",
		"",
	)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
	assertJSONContentType(t, rec)
	got := decodeBody[trackLyricsResponse](t, rec)
	want := trackLyricsResponse{
		TrackID:      testTrackID.String(),
		SyncedLyrics: service.result.SyncedLyrics,
		PlainLyrics:  service.result.PlainLyrics,
		Instrumental: true,
	}
	if got != want {
		t.Fatalf("response = %+v, want %+v", got, want)
	}

	var rawObject map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &rawObject); err != nil {
		t.Fatalf("decode raw response: %v", err)
	}
	allowed := map[string]bool{
		"track_id":      true,
		"synced_lyrics": true,
		"plain_lyrics":  true,
		"instrumental":  true,
	}
	if len(rawObject) != len(allowed) {
		t.Fatalf("response keys = %v, want exactly %v", rawObject, allowed)
	}
	for key := range rawObject {
		if !allowed[key] {
			t.Fatalf("unexpected response field %q in %s", key, rec.Body.String())
		}
	}

	calls, lastID := service.callInfo()
	if calls != 1 || lastID != testTrackID {
		t.Fatalf("service calls = %d, lastTrackID = %s; want 1/%s", calls, lastID, testTrackID)
	}
	if strings.Contains(logs.String(), "Привет") || strings.Contains(logs.String(), "<line>") {
		t.Fatalf("handler logs leaked lyrics text: %s", logs.String())
	}
}

func TestLyricsHandlerEmptyLyricsJSONShape(t *testing.T) {
	logger, _ := newLyricsTestLogger()
	service := &lyricsTestService{
		result: domain.TrackLyrics{
			TrackID:  testTrackID,
			Provider: domain.LyricsProviderLRCLIB,
		},
	}
	principal := auth.Principal{UserID: testUserID, Role: domain.RoleUser}
	router := newLyricsTestRouterWithPrincipal(NewLyricsHandler(service, logger), &principal)

	rec := serveLyricsRequest(
		router,
		"/api/v1/tracks/"+testTrackID.String()+"/lyrics",
		"",
	)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
	want := `{"track_id":"` + testTrackID.String() + `","synced_lyrics":"","plain_lyrics":"","instrumental":false}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("body = %s, want %s", got, want)
	}
}

func TestLyricsHandlerPathValidation(t *testing.T) {
	targets := []string{
		"/api/v1/tracks/not-a-uuid/lyrics",
		"/api/v1/tracks/123/lyrics",
		"/api/v1/tracks/00000000-0000-0000-0000-000000000000/lyrics",
		"/api/v1/tracks/33333333-3333-7333-8333-33333333333g/lyrics",
		"/api/v1/tracks/%20/lyrics",
		"/api/v1/tracks/33333333-3333-7333-8333-333333333333/lyrics/extra",
	}

	for _, target := range targets {
		t.Run(target, func(t *testing.T) {
			logger, _ := newLyricsTestLogger()
			service := &lyricsTestService{}
			principal := auth.Principal{UserID: testUserID, Role: domain.RoleUser}
			router := newLyricsTestRouterWithPrincipal(NewLyricsHandler(service, logger), &principal)

			rec := serveLyricsRequest(router, target, "")
			if target == "/api/v1/tracks/33333333-3333-7333-8333-333333333333/lyrics/extra" {
				// Not a registered route in this standalone router.
				if rec.Code != http.StatusNotFound {
					t.Fatalf("status = %d, want 404; body = %s", rec.Code, rec.Body.String())
				}
			} else {
				assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")
			}
			if calls, _ := service.callInfo(); calls != 0 {
				t.Fatalf("service calls = %d, want 0 for invalid path", calls)
			}
		})
	}
}

func TestLyricsHandlerErrorMapping(t *testing.T) {
	tests := []struct {
		name               string
		err                error
		wantStatus         int
		wantCode           string
		wantLogContains    string
		forbidLogContains  []string
		forbidBodyContains []string
	}{
		{
			name:       "track not found",
			err:        domain.ErrTrackNotFound,
			wantStatus: http.StatusNotFound,
			wantCode:   "TRACK_NOT_FOUND",
		},
		{
			name:       "wrapped track not found",
			err:        fmt.Errorf("load track: %w", domain.ErrTrackNotFound),
			wantStatus: http.StatusNotFound,
			wantCode:   "TRACK_NOT_FOUND",
		},
		{
			name:       "validation error",
			err:        fmt.Errorf("%w: track id is required", domain.ErrValidation),
			wantStatus: http.StatusBadRequest,
			wantCode:   "VALIDATION_ERROR",
		},
		{
			name: "provider unavailable",
			err: fmt.Errorf(
				"%w: %w",
				lyrics.ErrProviderUnavailable,
				errors.New("secret-provider-detail https://lrclib.net/api/get?artist_name=Secret"),
			),
			wantStatus:         http.StatusBadGateway,
			wantCode:           "LYRICS_PROVIDER_UNAVAILABLE",
			forbidLogContains:  []string{"secret-provider-detail", "Secret", "lrclib.net"},
			forbidBodyContains: []string{"secret-provider-detail", "Secret", "lrclib.net", "500"},
		},
		{
			name:               "unexpected error",
			err:                errors.New("storage failed: secret-row-detail"),
			wantStatus:         http.StatusInternalServerError,
			wantCode:           "INTERNAL_ERROR",
			wantLogContains:    "storage failed",
			forbidBodyContains: []string{"storage failed", "secret-row-detail"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			logger, logs := newLyricsTestLogger()
			service := &lyricsTestService{err: tc.err}
			principal := auth.Principal{UserID: testUserID, Role: domain.RoleUser}
			router := newLyricsTestRouterWithPrincipal(NewLyricsHandler(service, logger), &principal)

			rec := serveLyricsRequest(
				router,
				"/api/v1/tracks/"+testTrackID.String()+"/lyrics",
				"",
			)

			assertAPIError(t, rec, tc.wantStatus, tc.wantCode)
			if calls, _ := service.callInfo(); calls != 1 {
				t.Fatalf("service calls = %d, want 1", calls)
			}
			for _, forbidden := range tc.forbidBodyContains {
				if strings.Contains(rec.Body.String(), forbidden) {
					t.Fatalf("response body leaked %q: %s", forbidden, rec.Body.String())
				}
			}
			if tc.wantLogContains != "" && !strings.Contains(logs.String(), tc.wantLogContains) {
				t.Fatalf("logs = %q, want substring %q", logs.String(), tc.wantLogContains)
			}
			for _, forbidden := range tc.forbidLogContains {
				if strings.Contains(logs.String(), forbidden) {
					t.Fatalf("logs leaked %q: %s", forbidden, logs.String())
				}
			}
		})
	}
}

func TestLyricsHandlerNilService(t *testing.T) {
	logger, logs := newLyricsTestLogger()
	principal := auth.Principal{UserID: testUserID, Role: domain.RoleUser}
	router := newLyricsTestRouterWithPrincipal(NewLyricsHandler(nil, logger), &principal)

	rec := serveLyricsRequest(
		router,
		"/api/v1/tracks/"+testTrackID.String()+"/lyrics",
		"",
	)

	assertAPIError(t, rec, http.StatusInternalServerError, "INTERNAL_ERROR")
	if !strings.Contains(logs.String(), "not configured") {
		t.Fatalf("logs = %q, want configuration error", logs.String())
	}
}

// The remaining tests exercise the handler with the real lyrics.Service and
// lyrics.Client against a local mock LRCLIB HTTP server.

type lyricsTestTrack struct {
	artist      string
	title       string
	durationSec int
}

type lyricsTestRepository struct {
	tracks  map[uuid.UUID]lyricsTestTrack
	cached  map[uuid.UUID]domain.TrackLyrics
	upserts int
}

func newLyricsTestRepository() *lyricsTestRepository {
	return &lyricsTestRepository{
		tracks: make(map[uuid.UUID]lyricsTestTrack),
		cached: make(map[uuid.UUID]domain.TrackLyrics),
	}
}

func (r *lyricsTestRepository) addTrack(
	trackID uuid.UUID,
	artist, title string,
	durationSec int,
) {
	r.tracks[trackID] = lyricsTestTrack{artist: artist, title: title, durationSec: durationSec}
}

func (r *lyricsTestRepository) GetTrackMetadata(
	_ context.Context,
	trackID uuid.UUID,
) (string, string, int, error) {
	track, ok := r.tracks[trackID]
	if !ok {
		return "", "", 0, domain.ErrTrackNotFound
	}
	return track.artist, track.title, track.durationSec, nil
}

func (r *lyricsTestRepository) GetCachedLyrics(
	_ context.Context,
	trackID uuid.UUID,
) (domain.TrackLyrics, bool, error) {
	value, ok := r.cached[trackID]
	if !ok {
		return domain.TrackLyrics{}, false, nil
	}
	return value, true, nil
}

func (r *lyricsTestRepository) UpsertLyrics(
	_ context.Context,
	value domain.TrackLyrics,
) error {
	if err := value.Validate(); err != nil {
		return err
	}
	r.upserts++
	r.cached[value.TrackID] = value
	return nil
}

func TestLyricsHandlerWithRealServiceAndMockLRCLIB(t *testing.T) {
	t.Run("success then cache hit", func(t *testing.T) {
		var mockCalls int
		mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mockCalls++
			if r.URL.Path != "/api/get" {
				t.Errorf("mock path = %q, want /api/get", r.URL.Path)
			}
			if r.URL.Query().Get("artist_name") != "AC/DC" ||
				r.URL.Query().Get("track_name") != "Back In Black" ||
				r.URL.Query().Get("duration") != "213" {
				t.Errorf("mock query = %v", r.URL.Query())
			}
			if got := r.Header.Get("User-Agent"); got != "MusicPlayerBackend/1.0" {
				t.Errorf("User-Agent = %q, want MusicPlayerBackend/1.0", got)
			}
			_, _ = io.WriteString(w, `{"syncedLyrics":"[00:01.00] Back","plainLyrics":"Back","instrumental":false}`)
		}))
		defer mock.Close()

		repo := newLyricsTestRepository()
		repo.addTrack(testTrackID, "AC/DC", "Back In Black", 213)

		client, err := lyrics.NewClient(lyrics.ClientOptions{
			BaseURL: mock.URL,
			Timeout: time.Second,
		})
		if err != nil {
			t.Fatalf("lyrics.NewClient() error = %v", err)
		}
		service, err := lyrics.NewService(repo, client, nil)
		if err != nil {
			t.Fatalf("lyrics.NewService() error = %v", err)
		}
		logger, logs := newLyricsTestLogger()
		handler := NewLyricsHandler(service, logger)
		principal := auth.Principal{UserID: testUserID, Role: domain.RoleUser}
		router := newLyricsTestRouterWithPrincipal(handler, &principal)

		for attempt := 1; attempt <= 2; attempt++ {
			rec := serveLyricsRequest(
				router,
				"/api/v1/tracks/"+testTrackID.String()+"/lyrics",
				"",
			)
			if rec.Code != http.StatusOK {
				t.Fatalf("attempt %d: status = %d, want 200; body = %s", attempt, rec.Code, rec.Body.String())
			}
			assertJSONContentType(t, rec)
			got := decodeBody[trackLyricsResponse](t, rec)
			want := trackLyricsResponse{
				TrackID:      testTrackID.String(),
				SyncedLyrics: "[00:01.00] Back",
				PlainLyrics:  "Back",
				Instrumental: false,
			}
			if got != want {
				t.Fatalf("attempt %d: response = %+v, want %+v", attempt, got, want)
			}
		}
		if mockCalls != 1 {
			t.Fatalf("mock LRCLIB calls = %d, want 1", mockCalls)
		}
		if repo.upserts != 1 {
			t.Fatalf("repo upserts = %d, want 1", repo.upserts)
		}
		cached, ok := repo.cached[testTrackID]
		if !ok || cached.Provider != domain.LyricsProviderLRCLIB {
			t.Fatalf("cached = %+v (present=%v), want provider lrclib", cached, ok)
		}
		if strings.Contains(logs.String(), "Back") {
			t.Fatalf("logs leaked lyrics: %s", logs.String())
		}
	})

	t.Run("provider 500 maps to 502 and is not cached", func(t *testing.T) {
		mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, "secret-mock-body")
		}))
		defer mock.Close()

		repo := newLyricsTestRepository()
		repo.addTrack(testTrackID, "Artist", "Title", 180)

		client, err := lyrics.NewClient(lyrics.ClientOptions{BaseURL: mock.URL})
		if err != nil {
			t.Fatalf("lyrics.NewClient() error = %v", err)
		}
		service, err := lyrics.NewService(repo, client, nil)
		if err != nil {
			t.Fatalf("lyrics.NewService() error = %v", err)
		}
		logger, logs := newLyricsTestLogger()
		handler := NewLyricsHandler(service, logger)
		principal := auth.Principal{UserID: testUserID, Role: domain.RoleUser}
		router := newLyricsTestRouterWithPrincipal(handler, &principal)

		rec := serveLyricsRequest(
			router,
			"/api/v1/tracks/"+testTrackID.String()+"/lyrics",
			"",
		)

		assertAPIError(t, rec, http.StatusBadGateway, "LYRICS_PROVIDER_UNAVAILABLE")
		if strings.Contains(rec.Body.String(), "secret-mock-body") {
			t.Fatalf("response leaked upstream body: %s", rec.Body.String())
		}
		if strings.Contains(logs.String(), "secret-mock-body") {
			t.Fatalf("logs leaked upstream body: %s", logs.String())
		}
		if repo.upserts != 0 || len(repo.cached) != 0 {
			t.Fatalf("provider failure was cached: upserts=%d cached=%+v", repo.upserts, repo.cached)
		}
	})

	t.Run("unknown track maps to 404 without external request", func(t *testing.T) {
		var mockCalls int
		mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			mockCalls++
			w.WriteHeader(http.StatusOK)
		}))
		defer mock.Close()

		repo := newLyricsTestRepository()
		client, err := lyrics.NewClient(lyrics.ClientOptions{BaseURL: mock.URL})
		if err != nil {
			t.Fatalf("lyrics.NewClient() error = %v", err)
		}
		service, err := lyrics.NewService(repo, client, nil)
		if err != nil {
			t.Fatalf("lyrics.NewService() error = %v", err)
		}
		logger, _ := newLyricsTestLogger()
		handler := NewLyricsHandler(service, logger)
		principal := auth.Principal{UserID: testUserID, Role: domain.RoleUser}
		router := newLyricsTestRouterWithPrincipal(handler, &principal)

		rec := serveLyricsRequest(
			router,
			"/api/v1/tracks/"+testTrackID.String()+"/lyrics",
			"",
		)

		assertAPIError(t, rec, http.StatusNotFound, "TRACK_NOT_FOUND")
		if mockCalls != 0 {
			t.Fatalf("mock LRCLIB calls = %d, want 0 for unknown track", mockCalls)
		}
	})
}
