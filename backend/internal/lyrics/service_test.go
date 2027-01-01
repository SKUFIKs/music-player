package lyrics

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

var testTrackID = uuid.MustParse("33333333-3333-7333-8333-333333333333")

func newTestService(
	t *testing.T,
	repo Repository,
	fetcher Fetcher,
	metrics Metrics,
	opts ...ServiceOption,
) *Service {
	t.Helper()
	service, err := NewService(repo, fetcher, metrics, opts...)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	return service
}

func TestNewServiceDependenciesAndOptions(t *testing.T) {
	if _, err := NewService(nil, &fakeFetcher{}, nil); err == nil {
		t.Fatal("NewService(nil repo) error = nil, want error")
	}
	if _, err := NewService(&fakeRepository{}, nil, nil); err == nil {
		t.Fatal("NewService(nil fetcher) error = nil, want error")
	}

	repo := &fakeRepository{}
	fetcher := &fakeFetcher{}
	service, err := NewService(repo, fetcher, nil, WithClock(fixedServiceNow), nil)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	if got := service.now(); !got.Equal(fixedServiceNow()) {
		t.Fatalf("service.now() = %s, want %s", got, fixedServiceNow())
	}

	service, err = NewService(repo, fetcher, nil, WithClock(nil))
	if err != nil {
		t.Fatalf("NewService(WithClock(nil)) error = %v", err)
	}
	// A nil clock override must not install a nil function; the default clock
	// remains time.Now.
	if got := service.now(); got.IsZero() || got.Before(time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("service.now() = %s, want current time", got)
	}
}

func TestServiceGetLyricsCacheHit(t *testing.T) {
	repo := &fakeRepository{
		metadataArtist:   "Artist",
		metadataTitle:    "Title",
		metadataDuration: 180,
		cached: domain.TrackLyrics{
			TrackID:      testTrackID,
			SyncedLyrics: "[00:01.00] cached",
			PlainLyrics:  "cached",
			Provider:     domain.LyricsProviderLRCLIB,
			FetchedAt:    fixedServiceNowUTC(),
		},
		cachedFound: true,
	}
	fetcher := &fakeFetcher{}
	metrics := &fakeMetrics{}
	service := newTestService(t, repo, fetcher, metrics)

	got, err := service.GetLyrics(context.Background(), testTrackID)
	if err != nil {
		t.Fatalf("GetLyrics() error = %v", err)
	}
	assertLyricsEqual(t, got, repo.cached)

	if metadata, cache, upsert := repo.calls(); metadata != 1 || cache != 1 || upsert != 0 {
		t.Fatalf("repo calls = metadata:%d cache:%d upsert:%d, want 1/1/0", metadata, cache, upsert)
	}
	if calls, _, _, _ := fetcher.callInfo(); calls != 0 {
		t.Fatalf("fetcher calls = %d, want 0 on cache hit", calls)
	}
	assertMetricCalls(t, metrics.cacheCalls(), metricCall{first: "lyrics", second: "hit"})
	if calls := metrics.externalCalls(); len(calls) != 0 {
		t.Fatalf("external API metric calls = %+v, want none", calls)
	}
}

func TestServiceGetLyricsCacheMissFetchesAndUpserts(t *testing.T) {
	tests := []struct {
		name   string
		result FetchResult
		want   domain.TrackLyrics
	}{
		{
			name: "synced and plain",
			result: FetchResult{
				SyncedLyrics: "[00:01.00] line",
				PlainLyrics:  "line",
			},
			want: domain.TrackLyrics{
				TrackID:      testTrackID,
				SyncedLyrics: "[00:01.00] line",
				PlainLyrics:  "line",
			},
		},
		{
			name: "plain fallback",
			result: FetchResult{
				PlainLyrics: "plain only",
			},
			want: domain.TrackLyrics{
				TrackID:     testTrackID,
				PlainLyrics: "plain only",
			},
		},
		{
			name: "instrumental",
			result: FetchResult{
				Instrumental: true,
			},
			want: domain.TrackLyrics{
				TrackID:      testTrackID,
				Instrumental: true,
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRepository{
				metadataArtist:   "AC/DC",
				metadataTitle:    "Back In Black",
				metadataDuration: 213,
			}
			fetcher := &fakeFetcher{result: tc.result}
			metrics := &fakeMetrics{}
			service := newTestService(t, repo, fetcher, metrics, WithClock(fixedServiceNow))

			got, err := service.GetLyrics(context.Background(), testTrackID)
			if err != nil {
				t.Fatalf("GetLyrics() error = %v", err)
			}

			want := tc.want
			want.Provider = domain.LyricsProviderLRCLIB
			want.FetchedAt = fixedServiceNowUTC()
			assertLyricsEqual(t, got, want)
			if got.FetchedAt.Location() != time.UTC {
				t.Fatalf("FetchedAt location = %v, want UTC", got.FetchedAt.Location())
			}

			calls, artist, title, duration := fetcher.callInfo()
			if calls != 1 {
				t.Fatalf("fetcher calls = %d, want 1", calls)
			}
			if artist != "AC/DC" || title != "Back In Black" || duration != 213 {
				t.Fatalf("fetcher args = (%q, %q, %d), want (AC/DC, Back In Black, 213)", artist, title, duration)
			}

			upserted := repo.upsertedLyrics()
			if len(upserted) != 1 {
				t.Fatalf("upsert calls = %d, want 1", len(upserted))
			}
			assertLyricsEqual(t, upserted[0], want)

			if metadata, cache, upsert := repo.calls(); metadata != 1 || cache != 1 || upsert != 1 {
				t.Fatalf("repo calls = metadata:%d cache:%d upsert:%d, want 1/1/1", metadata, cache, upsert)
			}
			assertMetricCalls(t, metrics.cacheCalls(), metricCall{first: "lyrics", second: "miss"})
			if calls := metrics.externalCalls(); len(calls) != 0 {
				t.Fatalf("external API metric calls = %+v, want none from service", calls)
			}
		})
	}
}

func TestServiceGetLyricsNotFoundIsCachedAndReused(t *testing.T) {
	repo := &fakeRepository{
		metadataArtist:   "Artist",
		metadataTitle:    "Instrumental",
		metadataDuration: 90,
	}
	fetcher := &fakeFetcher{
		result: FetchResult{
			SyncedLyrics: "must be ignored",
			PlainLyrics:  "must be ignored",
			Instrumental: true,
			NotFound:     true,
		},
	}
	metrics := &fakeMetrics{}
	service := newTestService(t, repo, fetcher, metrics, WithClock(fixedServiceNow))

	first, err := service.GetLyrics(context.Background(), testTrackID)
	if err != nil {
		t.Fatalf("first GetLyrics() error = %v", err)
	}
	want := domain.TrackLyrics{
		TrackID:   testTrackID,
		Provider:  domain.LyricsProviderLRCLIB,
		FetchedAt: fixedServiceNowUTC(),
	}
	assertLyricsEqual(t, first, want)
	if first.Instrumental {
		t.Fatal("instrumental = true for a not_found result, want false")
	}

	upserted := repo.upsertedLyrics()
	if len(upserted) != 1 {
		t.Fatalf("upsert calls = %d, want 1", len(upserted))
	}
	assertLyricsEqual(t, upserted[0], want)

	repo.setCached(upserted[0])
	second, err := service.GetLyrics(context.Background(), testTrackID)
	if err != nil {
		t.Fatalf("second GetLyrics() error = %v", err)
	}
	assertLyricsEqual(t, second, want)

	if calls, _, _, _ := fetcher.callInfo(); calls != 1 {
		t.Fatalf("fetcher calls = %d, want 1 (404 result must be reused from cache)", calls)
	}
	if metadata, cache, upsert := repo.calls(); metadata != 2 || cache != 2 || upsert != 1 {
		t.Fatalf("repo calls = metadata:%d cache:%d upsert:%d, want 2/2/1", metadata, cache, upsert)
	}
	assertMetricCalls(t,
		metrics.cacheCalls(),
		metricCall{first: "lyrics", second: "miss"},
		metricCall{first: "lyrics", second: "hit"},
	)
}

func TestServiceGetLyricsProviderFailureIsNotCached(t *testing.T) {
	causes := []struct {
		name string
		err  error
	}{
		{name: "http 5xx", err: errors.New("lrclib returned HTTP status 503")},
		{name: "rate limit", err: errors.New("lrclib returned HTTP status 429")},
		{name: "timeout", err: fmt.Errorf("lrclib request timed out: %w", context.DeadlineExceeded)},
		{name: "network", err: errors.New("lrclib request failed: network or transport error")},
		{name: "invalid json", err: errors.New("lrclib response is not valid JSON")},
	}

	for _, tc := range causes {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRepository{
				metadataArtist:   "Artist",
				metadataTitle:    "Title",
				metadataDuration: 180,
			}
			fetcher := &fakeFetcher{err: tc.err}
			metrics := &fakeMetrics{}
			service := newTestService(t, repo, fetcher, metrics, WithClock(fixedServiceNow))

			got, err := service.GetLyrics(context.Background(), testTrackID)
			if err == nil {
				t.Fatal("GetLyrics() error = nil, want ErrProviderUnavailable")
			}
			if !errors.Is(err, ErrProviderUnavailable) {
				t.Fatalf("GetLyrics() error = %v, want ErrProviderUnavailable", err)
			}
			if !errors.Is(err, tc.err) {
				t.Fatalf("GetLyrics() error = %v, want wrapped cause %v", err, tc.err)
			}
			assertLyricsEqual(t, got, domain.TrackLyrics{})
			if upserted := repo.upsertedLyrics(); len(upserted) != 0 {
				t.Fatalf("upserted = %+v, want none on provider failure", upserted)
			}
			assertMetricCalls(t, metrics.cacheCalls(), metricCall{first: "lyrics", second: "miss"})
		})
	}
}

func TestServiceGetLyricsFailureThenSuccessDoesNotCacheFailure(t *testing.T) {
	repo := &fakeRepository{
		metadataArtist:   "Artist",
		metadataTitle:    "Title",
		metadataDuration: 180,
	}
	fetcher := &fakeFetcher{}
	fetcher.fetchFn = func(context.Context, string, string, int) (FetchResult, error) {
		if calls, _, _, _ := fetcher.callInfo(); calls == 1 {
			return FetchResult{}, errors.New("lrclib returned HTTP status 500")
		}
		return FetchResult{SyncedLyrics: "[00:01.00] ok"}, nil
	}
	metrics := &fakeMetrics{}
	service := newTestService(t, repo, fetcher, metrics, WithClock(fixedServiceNow))

	if _, err := service.GetLyrics(context.Background(), testTrackID); !errors.Is(err, ErrProviderUnavailable) {
		t.Fatalf("first GetLyrics() error = %v, want ErrProviderUnavailable", err)
	}
	if upserted := repo.upsertedLyrics(); len(upserted) != 0 {
		t.Fatalf("upserted = %+v, want none after failure", upserted)
	}

	got, err := service.GetLyrics(context.Background(), testTrackID)
	if err != nil {
		t.Fatalf("second GetLyrics() error = %v", err)
	}
	want := domain.TrackLyrics{
		TrackID:      testTrackID,
		SyncedLyrics: "[00:01.00] ok",
		Provider:     domain.LyricsProviderLRCLIB,
		FetchedAt:    fixedServiceNowUTC(),
	}
	assertLyricsEqual(t, got, want)
	if calls, _, _, _ := fetcher.callInfo(); calls != 2 {
		t.Fatalf("fetcher calls = %d, want 2", calls)
	}
	if upserted := repo.upsertedLyrics(); len(upserted) != 1 {
		t.Fatalf("upsert calls = %d, want 1", len(upserted))
	}
	assertMetricCalls(t,
		metrics.cacheCalls(),
		metricCall{first: "lyrics", second: "miss"},
		metricCall{first: "lyrics", second: "miss"},
	)
}

func TestServiceGetLyricsTrackNotFound(t *testing.T) {
	repo := &fakeRepository{
		metadataErr: fmt.Errorf("lookup track: %w", domain.ErrTrackNotFound),
	}
	fetcher := &fakeFetcher{}
	metrics := &fakeMetrics{}
	service := newTestService(t, repo, fetcher, metrics)

	got, err := service.GetLyrics(context.Background(), testTrackID)
	if !errors.Is(err, domain.ErrTrackNotFound) {
		t.Fatalf("GetLyrics() error = %v, want ErrTrackNotFound", err)
	}
	if errors.Is(err, ErrProviderUnavailable) {
		t.Fatalf("GetLyrics() error = %v, must not be ErrProviderUnavailable", err)
	}
	assertLyricsEqual(t, got, domain.TrackLyrics{})
	if metadata, cache, upsert := repo.calls(); metadata != 1 || cache != 0 || upsert != 0 {
		t.Fatalf("repo calls = metadata:%d cache:%d upsert:%d, want 1/0/0", metadata, cache, upsert)
	}
	if calls, _, _, _ := fetcher.callInfo(); calls != 0 {
		t.Fatalf("fetcher calls = %d, want 0", calls)
	}
	if external, cache := metrics.externalCalls(), metrics.cacheCalls(); len(external) != 0 || len(cache) != 0 {
		t.Fatalf("metrics = external:%+v cache:%+v, want none", external, cache)
	}
}

func TestServiceGetLyricsDependencyErrors(t *testing.T) {
	errBoom := errors.New("storage boom")

	tests := []struct {
		name           string
		setup          func(*fakeRepository, *fakeFetcher)
		wantCause      error
		wantMetadata   int
		wantCache      int
		wantFetch      int
		wantUpsert     int
		wantCacheEvent bool
	}{
		{
			name: "metadata error",
			setup: func(r *fakeRepository, _ *fakeFetcher) {
				r.metadataErr = errBoom
			},
			wantCause:    errBoom,
			wantMetadata: 1,
		},
		{
			name: "cache read error",
			setup: func(r *fakeRepository, _ *fakeFetcher) {
				r.cachedErr = errBoom
			},
			wantCause:    errBoom,
			wantMetadata: 1,
			wantCache:    1,
		},
		{
			name: "upsert error",
			setup: func(r *fakeRepository, f *fakeFetcher) {
				r.upsertErr = errBoom
				f.result = FetchResult{PlainLyrics: "plain"}
			},
			wantCause:      errBoom,
			wantMetadata:   1,
			wantCache:      1,
			wantFetch:      1,
			wantUpsert:     1,
			wantCacheEvent: true,
		},
		{
			name: "upsert track not found",
			setup: func(r *fakeRepository, f *fakeFetcher) {
				r.upsertErr = domain.ErrTrackNotFound
				f.result = FetchResult{PlainLyrics: "plain"}
			},
			wantCause:      domain.ErrTrackNotFound,
			wantMetadata:   1,
			wantCache:      1,
			wantFetch:      1,
			wantUpsert:     1,
			wantCacheEvent: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRepository{
				metadataArtist:   "Artist",
				metadataTitle:    "Title",
				metadataDuration: 180,
			}
			fetcher := &fakeFetcher{}
			tc.setup(repo, fetcher)
			metrics := &fakeMetrics{}
			service := newTestService(t, repo, fetcher, metrics, WithClock(fixedServiceNow))

			got, err := service.GetLyrics(context.Background(), testTrackID)
			if !errors.Is(err, tc.wantCause) {
				t.Fatalf("GetLyrics() error = %v, want cause %v", err, tc.wantCause)
			}
			if errors.Is(err, ErrProviderUnavailable) {
				t.Fatalf("GetLyrics() error = %v, must not be ErrProviderUnavailable", err)
			}
			assertLyricsEqual(t, got, domain.TrackLyrics{})

			metadata, cache, upsert := repo.calls()
			if metadata != tc.wantMetadata || cache != tc.wantCache || upsert != tc.wantUpsert {
				t.Fatalf("repo calls = metadata:%d cache:%d upsert:%d, want %d/%d/%d",
					metadata, cache, upsert, tc.wantMetadata, tc.wantCache, tc.wantUpsert)
			}
			if calls, _, _, _ := fetcher.callInfo(); calls != tc.wantFetch {
				t.Fatalf("fetcher calls = %d, want %d", calls, tc.wantFetch)
			}
			if tc.wantCacheEvent {
				assertMetricCalls(t, metrics.cacheCalls(), metricCall{first: "lyrics", second: "miss"})
			} else if calls := metrics.cacheCalls(); len(calls) != 0 {
				t.Fatalf("cache metric calls = %+v, want none", calls)
			}
		})
	}
}

func TestServiceGetLyricsNilMetrics(t *testing.T) {
	repo := &fakeRepository{
		metadataArtist:   "Artist",
		metadataTitle:    "Title",
		metadataDuration: 180,
	}
	fetcher := &fakeFetcher{result: FetchResult{PlainLyrics: "plain"}}
	service := newTestService(t, repo, fetcher, nil, WithClock(fixedServiceNow))

	got, err := service.GetLyrics(context.Background(), testTrackID)
	if err != nil {
		t.Fatalf("GetLyrics() error = %v", err)
	}
	if got.PlainLyrics != "plain" {
		t.Fatalf("PlainLyrics = %q, want plain", got.PlainLyrics)
	}
}
