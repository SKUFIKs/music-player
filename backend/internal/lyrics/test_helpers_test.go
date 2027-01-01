package lyrics

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

type metricCall struct {
	first  string
	second string
}

type fakeMetrics struct {
	mu       sync.Mutex
	external []metricCall
	cache    []metricCall
}

func (m *fakeMetrics) RecordExternalAPIRequest(provider, status string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.external = append(m.external, metricCall{first: provider, second: status})
}

func (m *fakeMetrics) RecordCacheEvent(cache, result string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cache = append(m.cache, metricCall{first: cache, second: result})
}

func (m *fakeMetrics) externalCalls() []metricCall {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]metricCall(nil), m.external...)
}

func (m *fakeMetrics) cacheCalls() []metricCall {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]metricCall(nil), m.cache...)
}

type fakeRepository struct {
	mu sync.Mutex

	metadataArtist   string
	metadataTitle    string
	metadataDuration int
	metadataErr      error

	cached      domain.TrackLyrics
	cachedFound bool
	cachedErr   error

	upsertErr error

	metadataCalls  int
	cacheCalls     int
	upsertCalls    int
	lastMetadataID uuid.UUID
	lastCacheID    uuid.UUID
	upserted       []domain.TrackLyrics
}

func (r *fakeRepository) GetTrackMetadata(
	_ context.Context,
	trackID uuid.UUID,
) (string, string, int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.metadataCalls++
	r.lastMetadataID = trackID
	if r.metadataErr != nil {
		return "", "", 0, r.metadataErr
	}
	return r.metadataArtist, r.metadataTitle, r.metadataDuration, nil
}

func (r *fakeRepository) GetCachedLyrics(
	_ context.Context,
	trackID uuid.UUID,
) (domain.TrackLyrics, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cacheCalls++
	r.lastCacheID = trackID
	if r.cachedErr != nil {
		return domain.TrackLyrics{}, false, r.cachedErr
	}
	if !r.cachedFound {
		return domain.TrackLyrics{}, false, nil
	}
	return r.cached, true, nil
}

func (r *fakeRepository) UpsertLyrics(_ context.Context, value domain.TrackLyrics) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.upsertCalls++
	r.upserted = append(r.upserted, value)
	return r.upsertErr
}

func (r *fakeRepository) setCached(value domain.TrackLyrics) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cached = value
	r.cachedFound = true
}

func (r *fakeRepository) calls() (metadata, cache, upsert int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.metadataCalls, r.cacheCalls, r.upsertCalls
}

func (r *fakeRepository) upsertedLyrics() []domain.TrackLyrics {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]domain.TrackLyrics(nil), r.upserted...)
}

type fakeFetcher struct {
	mu sync.Mutex

	fetchFn func(context.Context, string, string, int) (FetchResult, error)
	result  FetchResult
	err     error

	calls        int
	lastArtist   string
	lastTitle    string
	lastDuration int
}

func (f *fakeFetcher) Fetch(
	ctx context.Context,
	artist, title string,
	durationSec int,
) (FetchResult, error) {
	f.mu.Lock()
	f.calls++
	f.lastArtist = artist
	f.lastTitle = title
	f.lastDuration = durationSec
	fn := f.fetchFn
	result := f.result
	err := f.err
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, artist, title, durationSec)
	}
	return result, err
}

func (f *fakeFetcher) callInfo() (calls int, artist, title string, durationSec int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls, f.lastArtist, f.lastTitle, f.lastDuration
}

func fixedServiceNow() time.Time {
	return time.Date(2026, 12, 26, 15, 30, 0, 0, time.FixedZone("UTC+3", 3*60*60))
}

func fixedServiceNowUTC() time.Time {
	return fixedServiceNow().UTC()
}

func assertLyricsEqual(t *testing.T, got, want domain.TrackLyrics) {
	t.Helper()
	if got.TrackID != want.TrackID {
		t.Errorf("TrackID = %s, want %s", got.TrackID, want.TrackID)
	}
	if got.SyncedLyrics != want.SyncedLyrics {
		t.Errorf("SyncedLyrics = %q, want %q", got.SyncedLyrics, want.SyncedLyrics)
	}
	if got.PlainLyrics != want.PlainLyrics {
		t.Errorf("PlainLyrics = %q, want %q", got.PlainLyrics, want.PlainLyrics)
	}
	if got.Instrumental != want.Instrumental {
		t.Errorf("Instrumental = %v, want %v", got.Instrumental, want.Instrumental)
	}
	if got.Provider != want.Provider {
		t.Errorf("Provider = %q, want %q", got.Provider, want.Provider)
	}
	if !got.FetchedAt.Equal(want.FetchedAt) {
		t.Errorf("FetchedAt = %s, want %s", got.FetchedAt, want.FetchedAt)
	}
}

func assertMetricCalls(t *testing.T, got []metricCall, want ...metricCall) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("metric calls = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("metric call %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}
