package lyrics

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

type memoryTrackMetadata struct {
	artist      string
	title       string
	durationSec int
}

type memoryLyricsRepository struct {
	mu sync.Mutex

	tracks      map[uuid.UUID]memoryTrackMetadata
	cached      map[uuid.UUID]domain.TrackLyrics
	upsertCalls int
	upserted    []domain.TrackLyrics
}

func newMemoryLyricsRepository() *memoryLyricsRepository {
	return &memoryLyricsRepository{
		tracks: make(map[uuid.UUID]memoryTrackMetadata),
		cached: make(map[uuid.UUID]domain.TrackLyrics),
	}
}

func (r *memoryLyricsRepository) addTrack(
	trackID uuid.UUID,
	artist, title string,
	durationSec int,
) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tracks[trackID] = memoryTrackMetadata{
		artist:      artist,
		title:       title,
		durationSec: durationSec,
	}
}

func (r *memoryLyricsRepository) GetTrackMetadata(
	_ context.Context,
	trackID uuid.UUID,
) (string, string, int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	meta, ok := r.tracks[trackID]
	if !ok {
		return "", "", 0, domain.ErrTrackNotFound
	}
	return meta.artist, meta.title, meta.durationSec, nil
}

func (r *memoryLyricsRepository) GetCachedLyrics(
	_ context.Context,
	trackID uuid.UUID,
) (domain.TrackLyrics, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	cached, ok := r.cached[trackID]
	if !ok {
		return domain.TrackLyrics{}, false, nil
	}
	return cached, true, nil
}

func (r *memoryLyricsRepository) UpsertLyrics(
	_ context.Context,
	value domain.TrackLyrics,
) error {
	if err := value.Validate(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.upsertCalls++
	r.upserted = append(r.upserted, value)
	r.cached[value.TrackID] = value
	return nil
}

func (r *memoryLyricsRepository) cacheSnapshot(trackID uuid.UUID) (domain.TrackLyrics, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	value, ok := r.cached[trackID]
	return value, ok
}

func (r *memoryLyricsRepository) upsertCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.upsertCalls
}

func (r *memoryLyricsRepository) seedCached(value domain.TrackLyrics) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cached[value.TrackID] = value
}

func TestIntegrationServiceWithMockLRCLIB(t *testing.T) {
	const (
		artist   = "AC/DC & Символ + ? # = 100%"
		title    = "Back In Black (Live) / 50%"
		duration = 213
	)

	t.Run("synced success is cached and second call is a hit", func(t *testing.T) {
		var (
			mu       sync.Mutex
			requests []capturedRequest
		)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			requests = append(requests, capturedRequest{
				method:    r.Method,
				path:      r.URL.EscapedPath(),
				rawQuery:  r.URL.RawQuery,
				query:     r.URL.Query(),
				userAgent: r.Header.Get("User-Agent"),
			})
			mu.Unlock()
			_, _ = io.WriteString(w, `{"syncedLyrics":"[00:01.00] Back\n[00:02.00] Black","plainLyrics":"Back\nBlack","instrumental":false}`)
		}))
		defer server.Close()

		repo := newMemoryLyricsRepository()
		repo.addTrack(testTrackID, artist, title, duration)
		metrics := &fakeMetrics{}
		client := mustNewClient(t, ClientOptions{
			BaseURL: server.URL,
			Metrics: metrics,
			Timeout: time.Second,
		})
		service, err := NewService(repo, client, metrics, WithClock(fixedServiceNow))
		if err != nil {
			t.Fatalf("NewService() error = %v", err)
		}

		want := domain.TrackLyrics{
			TrackID:      testTrackID,
			SyncedLyrics: "[00:01.00] Back\n[00:02.00] Black",
			PlainLyrics:  "Back\nBlack",
			Instrumental: false,
			Provider:     domain.LyricsProviderLRCLIB,
			FetchedAt:    fixedServiceNowUTC(),
		}
		first, err := service.GetLyrics(context.Background(), testTrackID)
		if err != nil {
			t.Fatalf("first GetLyrics() error = %v", err)
		}
		assertLyricsEqual(t, first, want)
		if first.FetchedAt.Location() != time.UTC {
			t.Fatalf("FetchedAt location = %v, want UTC", first.FetchedAt.Location())
		}

		mu.Lock()
		if len(requests) != 1 {
			mu.Unlock()
			t.Fatalf("HTTP requests = %d, want 1", len(requests))
		}
		req := requests[0]
		mu.Unlock()
		if req.method != http.MethodGet || req.path != "/api/get" {
			t.Fatalf("request = %s %s, want GET /api/get", req.method, req.path)
		}
		if req.userAgent != DefaultUserAgent {
			t.Fatalf("User-Agent = %q, want %q", req.userAgent, DefaultUserAgent)
		}
		expectedQuery := url.Values{
			"artist_name": {artist},
			"track_name":  {title},
			"duration":    {"213"},
		}.Encode()
		if req.rawQuery != expectedQuery {
			t.Fatalf("raw query = %q, want %q", req.rawQuery, expectedQuery)
		}
		if req.query.Get("artist_name") != artist || req.query.Get("track_name") != title {
			t.Fatalf("decoded query = %v", req.query)
		}

		cached, found := repo.cacheSnapshot(testTrackID)
		if !found {
			t.Fatal("lyrics were not cached in repository")
		}
		assertLyricsEqual(t, cached, want)
		if got := repo.upsertCount(); got != 1 {
			t.Fatalf("upsert calls = %d, want 1", got)
		}
		assertMetricCalls(t,
			metrics.externalCalls(),
			metricCall{first: "lrclib", second: "success"},
		)
		assertMetricCalls(t, metrics.cacheCalls(), metricCall{first: "lyrics", second: "miss"})

		second, err := service.GetLyrics(context.Background(), testTrackID)
		if err != nil {
			t.Fatalf("second GetLyrics() error = %v", err)
		}
		assertLyricsEqual(t, second, want)

		mu.Lock()
		requestCount := len(requests)
		mu.Unlock()
		if requestCount != 1 {
			t.Fatalf("HTTP requests after cache hit = %d, want 1", requestCount)
		}
		if got := repo.upsertCount(); got != 1 {
			t.Fatalf("upsert calls after cache hit = %d, want 1", got)
		}
		assertMetricCalls(t,
			metrics.externalCalls(),
			metricCall{first: "lrclib", second: "success"},
		)
		assertMetricCalls(t,
			metrics.cacheCalls(),
			metricCall{first: "lyrics", second: "miss"},
			metricCall{first: "lyrics", second: "hit"},
		)
	})

	t.Run("plain fallback", func(t *testing.T) {
		var hits atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			hits.Add(1)
			_, _ = io.WriteString(w, `{"syncedLyrics":null,"plainLyrics":"Plain line 1\nPlain line 2","instrumental":false}`)
		}))
		defer server.Close()

		repo := newMemoryLyricsRepository()
		repo.addTrack(testTrackID, "Artist", "Title", 180)
		metrics := &fakeMetrics{}
		client := mustNewClient(t, ClientOptions{BaseURL: server.URL, Metrics: metrics})
		service, err := NewService(repo, client, metrics, WithClock(fixedServiceNow))
		if err != nil {
			t.Fatalf("NewService() error = %v", err)
		}

		want := domain.TrackLyrics{
			TrackID:     testTrackID,
			PlainLyrics: "Plain line 1\nPlain line 2",
			Provider:    domain.LyricsProviderLRCLIB,
			FetchedAt:   fixedServiceNowUTC(),
		}
		first, err := service.GetLyrics(context.Background(), testTrackID)
		if err != nil {
			t.Fatalf("first GetLyrics() error = %v", err)
		}
		assertLyricsEqual(t, first, want)
		if first.SyncedLyrics != "" {
			t.Fatalf("SyncedLyrics = %q, want empty", first.SyncedLyrics)
		}
		if first.Instrumental {
			t.Fatal("Instrumental = true, want false")
		}
		second, err := service.GetLyrics(context.Background(), testTrackID)
		if err != nil {
			t.Fatalf("second GetLyrics() error = %v", err)
		}
		assertLyricsEqual(t, second, want)
		if got := hits.Load(); got != 1 {
			t.Fatalf("HTTP requests = %d, want 1", got)
		}
	})

	t.Run("instrumental", func(t *testing.T) {
		var hits atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			hits.Add(1)
			_, _ = io.WriteString(w, `{"syncedLyrics":null,"plainLyrics":null,"instrumental":true}`)
		}))
		defer server.Close()

		repo := newMemoryLyricsRepository()
		repo.addTrack(testTrackID, "Artist", "Instrumental", 120)
		metrics := &fakeMetrics{}
		client := mustNewClient(t, ClientOptions{BaseURL: server.URL, Metrics: metrics})
		service, err := NewService(repo, client, metrics, WithClock(fixedServiceNow))
		if err != nil {
			t.Fatalf("NewService() error = %v", err)
		}

		want := domain.TrackLyrics{
			TrackID:      testTrackID,
			Instrumental: true,
			Provider:     domain.LyricsProviderLRCLIB,
			FetchedAt:    fixedServiceNowUTC(),
		}
		got, err := service.GetLyrics(context.Background(), testTrackID)
		if err != nil {
			t.Fatalf("GetLyrics() error = %v", err)
		}
		assertLyricsEqual(t, got, want)
		second, err := service.GetLyrics(context.Background(), testTrackID)
		if err != nil {
			t.Fatalf("second GetLyrics() error = %v", err)
		}
		assertLyricsEqual(t, second, want)
		if got := hits.Load(); got != 1 {
			t.Fatalf("HTTP requests = %d, want 1", got)
		}
		assertMetricCalls(t,
			metrics.externalCalls(),
			metricCall{first: "lrclib", second: "success"},
		)
		assertMetricCalls(t,
			metrics.cacheCalls(),
			metricCall{first: "lyrics", second: "miss"},
			metricCall{first: "lyrics", second: "hit"},
		)
	})

	t.Run("404 is cached and not repeated", func(t *testing.T) {
		var hits atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			hits.Add(1)
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"not found"}`)
		}))
		defer server.Close()

		repo := newMemoryLyricsRepository()
		repo.addTrack(testTrackID, "Artist", "Missing", 100)
		metrics := &fakeMetrics{}
		client := mustNewClient(t, ClientOptions{BaseURL: server.URL, Metrics: metrics})
		service, err := NewService(repo, client, metrics, WithClock(fixedServiceNow))
		if err != nil {
			t.Fatalf("NewService() error = %v", err)
		}

		want := domain.TrackLyrics{
			TrackID:      testTrackID,
			SyncedLyrics: "",
			PlainLyrics:  "",
			Instrumental: false,
			Provider:     domain.LyricsProviderLRCLIB,
			FetchedAt:    fixedServiceNowUTC(),
		}
		first, err := service.GetLyrics(context.Background(), testTrackID)
		if err != nil {
			t.Fatalf("first GetLyrics() error = %v", err)
		}
		assertLyricsEqual(t, first, want)

		cached, found := repo.cacheSnapshot(testTrackID)
		if !found {
			t.Fatal("404 result was not cached")
		}
		assertLyricsEqual(t, cached, want)

		second, err := service.GetLyrics(context.Background(), testTrackID)
		if err != nil {
			t.Fatalf("second GetLyrics() error = %v", err)
		}
		assertLyricsEqual(t, second, want)

		if got := hits.Load(); got != 1 {
			t.Fatalf("HTTP requests after cached 404 = %d, want 1", got)
		}
		if got := repo.upsertCount(); got != 1 {
			t.Fatalf("upsert calls = %d, want 1", got)
		}
		assertMetricCalls(t,
			metrics.externalCalls(),
			metricCall{first: "lrclib", second: "not_found"},
		)
		assertMetricCalls(t,
			metrics.cacheCalls(),
			metricCall{first: "lyrics", second: "miss"},
			metricCall{first: "lyrics", second: "hit"},
		)
	})

	t.Run("500 is not cached and maps to provider unavailable", func(t *testing.T) {
		var (
			fail atomic.Bool
			hits atomic.Int32
		)
		fail.Store(true)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			hits.Add(1)
			if fail.Load() {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = io.WriteString(w, "secret upstream error body")
				return
			}
			_, _ = io.WriteString(w, `{"syncedLyrics":"[00:01.00] recovered","plainLyrics":"recovered"}`)
		}))
		defer server.Close()

		repo := newMemoryLyricsRepository()
		repo.addTrack(testTrackID, "Artist", "Title", 180)
		metrics := &fakeMetrics{}
		client := mustNewClient(t, ClientOptions{BaseURL: server.URL, Metrics: metrics})
		service, err := NewService(repo, client, metrics, WithClock(fixedServiceNow))
		if err != nil {
			t.Fatalf("NewService() error = %v", err)
		}

		for attempt := 1; attempt <= 2; attempt++ {
			got, err := service.GetLyrics(context.Background(), testTrackID)
			if err == nil {
				t.Fatalf("attempt %d: GetLyrics() error = nil, want ErrProviderUnavailable", attempt)
			}
			if !errors.Is(err, ErrProviderUnavailable) {
				t.Fatalf("attempt %d: error = %v, want ErrProviderUnavailable", attempt, err)
			}
			if strings.Contains(err.Error(), "secret upstream error body") {
				t.Fatalf("attempt %d: error leaked upstream body: %v", attempt, err)
			}
			assertLyricsEqual(t, got, domain.TrackLyrics{})
			if _, found := repo.cacheSnapshot(testTrackID); found {
				t.Fatalf("attempt %d: provider error was cached", attempt)
			}
		}
		if got := repo.upsertCount(); got != 0 {
			t.Fatalf("upsert calls after failures = %d, want 0", got)
		}
		if got := hits.Load(); got != 2 {
			t.Fatalf("HTTP requests after two failures = %d, want 2", got)
		}
		assertMetricCalls(t,
			metrics.externalCalls(),
			metricCall{first: "lrclib", second: "error"},
			metricCall{first: "lrclib", second: "error"},
		)
		assertMetricCalls(t,
			metrics.cacheCalls(),
			metricCall{first: "lyrics", second: "miss"},
			metricCall{first: "lyrics", second: "miss"},
		)

		fail.Store(false)
		want := domain.TrackLyrics{
			TrackID:      testTrackID,
			SyncedLyrics: "[00:01.00] recovered",
			PlainLyrics:  "recovered",
			Provider:     domain.LyricsProviderLRCLIB,
			FetchedAt:    fixedServiceNowUTC(),
		}
		third, err := service.GetLyrics(context.Background(), testTrackID)
		if err != nil {
			t.Fatalf("third GetLyrics() error = %v", err)
		}
		assertLyricsEqual(t, third, want)
		if got := hits.Load(); got != 3 {
			t.Fatalf("HTTP requests after recovery = %d, want 3", got)
		}
		if got := repo.upsertCount(); got != 1 {
			t.Fatalf("upsert calls after recovery = %d, want 1", got)
		}
		assertMetricCalls(t,
			metrics.externalCalls(),
			metricCall{first: "lrclib", second: "error"},
			metricCall{first: "lrclib", second: "error"},
			metricCall{first: "lrclib", second: "success"},
		)

		fourth, err := service.GetLyrics(context.Background(), testTrackID)
		if err != nil {
			t.Fatalf("fourth GetLyrics() error = %v", err)
		}
		assertLyricsEqual(t, fourth, want)
		if got := hits.Load(); got != 3 {
			t.Fatalf("HTTP requests after cache hit = %d, want 3", got)
		}
		assertMetricCalls(t,
			metrics.cacheCalls(),
			metricCall{first: "lyrics", second: "miss"},
			metricCall{first: "lyrics", second: "miss"},
			metricCall{first: "lyrics", second: "miss"},
			metricCall{first: "lyrics", second: "hit"},
		)
	})

	t.Run("timeout is not cached and maps to provider unavailable", func(t *testing.T) {
		var (
			slow atomic.Bool
			hits atomic.Int32
		)
		slow.Store(true)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			if slow.Load() {
				select {
				case <-r.Context().Done():
				case <-time.After(time.Second):
				}
				return
			}
			_, _ = io.WriteString(w, `{"plainLyrics":"fast"}`)
		}))
		defer server.Close()

		repo := newMemoryLyricsRepository()
		repo.addTrack(testTrackID, "Artist", "Title", 180)
		metrics := &fakeMetrics{}
		client := mustNewClient(t, ClientOptions{
			BaseURL: server.URL,
			Metrics: metrics,
			Timeout: 30 * time.Millisecond,
		})
		service, err := NewService(repo, client, metrics, WithClock(fixedServiceNow))
		if err != nil {
			t.Fatalf("NewService() error = %v", err)
		}

		got, err := service.GetLyrics(context.Background(), testTrackID)
		if err == nil {
			t.Fatal("GetLyrics() error = nil, want ErrProviderUnavailable")
		}
		if !errors.Is(err, ErrProviderUnavailable) {
			t.Fatalf("error = %v, want ErrProviderUnavailable", err)
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("error = %v, want DeadlineExceeded cause", err)
		}
		if strings.Contains(err.Error(), server.URL) || strings.Contains(err.Error(), "artist_name") {
			t.Fatalf("error leaked request details: %v", err)
		}
		assertLyricsEqual(t, got, domain.TrackLyrics{})
		if _, found := repo.cacheSnapshot(testTrackID); found {
			t.Fatal("timeout result was cached")
		}
		if got := repo.upsertCount(); got != 0 {
			t.Fatalf("upsert calls after timeout = %d, want 0", got)
		}
		assertMetricCalls(t,
			metrics.externalCalls(),
			metricCall{first: "lrclib", second: "error"},
		)
		assertMetricCalls(t, metrics.cacheCalls(), metricCall{first: "lyrics", second: "miss"})

		slow.Store(false)
		want := domain.TrackLyrics{
			TrackID:     testTrackID,
			PlainLyrics: "fast",
			Provider:    domain.LyricsProviderLRCLIB,
			FetchedAt:   fixedServiceNowUTC(),
		}
		second, err := service.GetLyrics(context.Background(), testTrackID)
		if err != nil {
			t.Fatalf("second GetLyrics() error = %v", err)
		}
		assertLyricsEqual(t, second, want)
		if got := hits.Load(); got != 2 {
			t.Fatalf("HTTP requests = %d, want 2", got)
		}
		if got := repo.upsertCount(); got != 1 {
			t.Fatalf("upsert calls after recovery = %d, want 1", got)
		}
		assertMetricCalls(t,
			metrics.externalCalls(),
			metricCall{first: "lrclib", second: "error"},
			metricCall{first: "lrclib", second: "success"},
		)
		assertMetricCalls(t,
			metrics.cacheCalls(),
			metricCall{first: "lyrics", second: "miss"},
			metricCall{first: "lyrics", second: "miss"},
		)
	})

	t.Run("invalid JSON is not cached", func(t *testing.T) {
		var hits atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			hits.Add(1)
			_, _ = io.WriteString(w, `{"syncedLyrics":`)
		}))
		defer server.Close()

		repo := newMemoryLyricsRepository()
		repo.addTrack(testTrackID, "Artist", "Title", 180)
		metrics := &fakeMetrics{}
		client := mustNewClient(t, ClientOptions{BaseURL: server.URL, Metrics: metrics})
		service, err := NewService(repo, client, metrics)
		if err != nil {
			t.Fatalf("NewService() error = %v", err)
		}

		got, err := service.GetLyrics(context.Background(), testTrackID)
		if !errors.Is(err, ErrProviderUnavailable) {
			t.Fatalf("GetLyrics() error = %v, want ErrProviderUnavailable", err)
		}
		assertLyricsEqual(t, got, domain.TrackLyrics{})
		if _, found := repo.cacheSnapshot(testTrackID); found {
			t.Fatal("invalid JSON result was cached")
		}
		if got := repo.upsertCount(); got != 0 {
			t.Fatalf("upsert calls = %d, want 0", got)
		}
		if got := hits.Load(); got != 1 {
			t.Fatalf("HTTP requests = %d, want 1", got)
		}
		assertMetricCalls(t,
			metrics.externalCalls(),
			metricCall{first: "lrclib", second: "error"},
		)
		assertMetricCalls(t, metrics.cacheCalls(), metricCall{first: "lyrics", second: "miss"})
	})

	t.Run("cache hit does not perform HTTP", func(t *testing.T) {
		repo := newMemoryLyricsRepository()
		repo.addTrack(testTrackID, "Artist", "Title", 180)
		want := domain.TrackLyrics{
			TrackID:      testTrackID,
			SyncedLyrics: "[00:01.00] cached",
			PlainLyrics:  "cached",
			Instrumental: false,
			Provider:     domain.LyricsProviderLRCLIB,
			FetchedAt:    fixedServiceNowUTC(),
		}
		repo.seedCached(want)

		metrics := &fakeMetrics{}
		// Port 1 on loopback is not reachable; any HTTP attempt would fail.
		client := mustNewClient(t, ClientOptions{
			BaseURL: "http://127.0.0.1:1",
			Metrics: metrics,
			Timeout: 50 * time.Millisecond,
		})
		service, err := NewService(repo, client, metrics)
		if err != nil {
			t.Fatalf("NewService() error = %v", err)
		}

		got, err := service.GetLyrics(context.Background(), testTrackID)
		if err != nil {
			t.Fatalf("GetLyrics() error = %v", err)
		}
		assertLyricsEqual(t, got, want)
		if got := repo.upsertCount(); got != 0 {
			t.Fatalf("upsert calls = %d, want 0", got)
		}
		if calls := metrics.externalCalls(); len(calls) != 0 {
			t.Fatalf("external API metric calls = %+v, want none", calls)
		}
		assertMetricCalls(t, metrics.cacheCalls(), metricCall{first: "lyrics", second: "hit"})
	})
}

func TestIntegrationServiceRejectsUnknownTrack(t *testing.T) {
	repo := newMemoryLyricsRepository()
	metrics := &fakeMetrics{}
	// Any HTTP call would fail; unknown track must be rejected before fetching.
	client := mustNewClient(t, ClientOptions{
		BaseURL: "http://127.0.0.1:1",
		Metrics: metrics,
		Timeout: 50 * time.Millisecond,
	})
	service, err := NewService(repo, client, metrics)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}

	unknownID := uuid.MustParse("44444444-4444-7444-8444-444444444444")
	got, err := service.GetLyrics(context.Background(), unknownID)
	if !errors.Is(err, domain.ErrTrackNotFound) {
		t.Fatalf("GetLyrics() error = %v, want ErrTrackNotFound", err)
	}
	if errors.Is(err, ErrProviderUnavailable) {
		t.Fatalf("GetLyrics() error = %v, must not be provider unavailable", err)
	}
	assertLyricsEqual(t, got, domain.TrackLyrics{})
	if calls := metrics.externalCalls(); len(calls) != 0 {
		t.Fatalf("external API metric calls = %+v, want none", calls)
	}
	if calls := metrics.cacheCalls(); len(calls) != 0 {
		t.Fatalf("cache metric calls = %+v, want none", calls)
	}
}
