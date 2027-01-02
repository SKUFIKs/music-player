package recommendation

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"music-player-backend/internal/domain"
)

type fakeEnrichmentStore struct {
	mu          sync.Mutex
	relations   map[string]map[string]domain.ArtistRelation
	edges       []domain.SimilarTrackEdge
	listCalls   []artistListCall
	saved       [][]domain.ArtistRelation
	upsertCalls [][]domain.SimilarTrackEdge
	listErr     error
	saveErr     error
	upsertErr   error
}

type artistListCall struct {
	source     string
	freshAfter time.Time
}

func newFakeEnrichmentStore() *fakeEnrichmentStore {
	return &fakeEnrichmentStore{
		relations: make(map[string]map[string]domain.ArtistRelation),
	}
}

func (s *fakeEnrichmentStore) ListArtistRelations(
	_ context.Context,
	sourceArtistNorm string,
	freshAfter time.Time,
) ([]domain.ArtistRelation, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listCalls = append(s.listCalls, artistListCall{source: sourceArtistNorm, freshAfter: freshAfter})
	if s.listErr != nil {
		return nil, false, s.listErr
	}
	rows := make([]domain.ArtistRelation, 0)
	for _, row := range s.relations[sourceArtistNorm] {
		if row.FetchedAt.Before(freshAfter) {
			continue
		}
		rows = append(rows, row)
	}
	return rows, len(rows) > 0, nil
}

func (s *fakeEnrichmentStore) SaveArtistRelations(
	_ context.Context,
	relations []domain.ArtistRelation,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.saveErr != nil {
		return s.saveErr
	}
	batch := append([]domain.ArtistRelation(nil), relations...)
	s.saved = append(s.saved, batch)
	for _, row := range relations {
		if s.relations[row.SourceArtistNorm] == nil {
			s.relations[row.SourceArtistNorm] = make(map[string]domain.ArtistRelation)
		}
		s.relations[row.SourceArtistNorm][row.TargetArtistNorm] = row
	}
	return nil
}

func (s *fakeEnrichmentStore) UpsertSimilarEdges(
	_ context.Context,
	edges []domain.SimilarTrackEdge,
) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.upsertErr != nil {
		return 0, s.upsertErr
	}
	s.upsertCalls = append(s.upsertCalls, append([]domain.SimilarTrackEdge(nil), edges...))
	s.edges = append(s.edges, edges...)
	return len(edges), nil
}

func (s *fakeEnrichmentStore) seed(rows ...domain.ArtistRelation) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, row := range rows {
		if s.relations[row.SourceArtistNorm] == nil {
			s.relations[row.SourceArtistNorm] = make(map[string]domain.ArtistRelation)
		}
		s.relations[row.SourceArtistNorm][row.TargetArtistNorm] = row
	}
}

func (s *fakeEnrichmentStore) snapshot() (
	relations []domain.ArtistRelation,
	edges []domain.SimilarTrackEdge,
	listCalls []artistListCall,
	savedBatches int,
	upsertBatches int,
) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, byTarget := range s.relations {
		for _, row := range byTarget {
			relations = append(relations, row)
		}
	}
	return relations,
		append([]domain.SimilarTrackEdge(nil), s.edges...),
		append([]artistListCall(nil), s.listCalls...),
		len(s.saved),
		len(s.upsertCalls)
}

func dezerEnricherMockServer(t *testing.T, counts *sync.Map) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if counts != nil {
			value, _ := counts.LoadOrStore(r.URL.Path, new(atomic.Int32))
			value.(*atomic.Int32).Add(1)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/search/artist":
			if r.URL.Query().Get("q") != "Artist A" {
				t.Errorf("search q = %q, want Artist A", r.URL.Query().Get("q"))
			}
			_, _ = w.Write([]byte(`{"data":[{"id":101,"name":"Artist A"}]}`))
		case "/artist/101/related":
			_, _ = w.Write([]byte(`{"data":[` +
				`{"id":201,"name":"Related Two"},` +
				`{"id":202,"name":"Related Three"},` +
				`{"id":203,"name":"Related Four"},` +
				`{"id":204,"name":"Related Five"},` +
				`{"id":205,"name":"Related Six"},` +
				`{"id":206,"name":"Related Seven"}]}`))
		case "/artist/201/top":
			_, _ = w.Write([]byte(`{"data":[{"id":501,"title":"Edge 501","duration":201,"artist":{"name":"Related Two"},` +
				`"album":{"cover_medium":"https://img.test/501.jpg"}}]}`))
		case "/artist/202/top":
			_, _ = w.Write([]byte(`{"data":[{"id":502,"title":"Edge 502","duration":202,"artist":{"name":"Related Three"},` +
				`"album":{"cover_medium":"https://img.test/502.jpg"}}]}`))
		case "/artist/203/top":
			_, _ = w.Write([]byte(`{"data":[{"id":503,"title":"Edge 503","duration":203,"artist":{"name":"Related Four"},` +
				`"album":{"cover_medium":"https://img.test/503.jpg"}}]}`))
		case "/artist/204/top":
			_, _ = w.Write([]byte(`{"data":[{"id":504,"title":"Edge 504","duration":204,"artist":{"name":"Related Five"},` +
				`"album":{"cover_medium":"https://img.test/504.jpg"}}]}`))
		case "/artist/205/top":
			_, _ = w.Write([]byte(`{"data":[{"id":505,"title":"Edge 505","duration":205,"artist":{"name":"Related Six"},` +
				`"album":{"cover_medium":"https://img.test/505.jpg"}}]}`))
		default:
			t.Errorf("unexpected Deezer path %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
}

func TestDeezerEnricherFetchesCachesAndWritesEdges(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	current := testUser("10000000-0000-7000-8000-000000000080")
	anchor := deterministicID("enrich-anchor")
	data := Dataset{
		UserID: current,
		Now:    now,
		Tracks: []TrackRecord{testTrack(anchor, "Artist A", "Anchor Song")},
		Reactions: []ReactionRecord{
			{UserID: current, TrackID: anchor, Reaction: domain.ReactionLike, UpdatedAt: now},
		},
	}

	requestCounts := &sync.Map{}
	server := dezerEnricherMockServer(t, requestCounts)
	defer server.Close()
	metrics := &recordingMetrics{}
	client, err := NewDeezerClient(DeezerClientConfig{
		BaseURL:     server.URL,
		MinInterval: time.Millisecond,
		Metrics:     metrics,
	})
	if err != nil {
		t.Fatalf("NewDeezerClient() error = %v", err)
	}
	store := newFakeEnrichmentStore()
	enricher := NewDeezerEnricher(client, store, metrics, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)))
	enricher.SetCacheTTL(7 * 24 * time.Hour)

	if err := enricher.Enrich(context.Background(), data); err != nil {
		t.Fatalf("Enrich() error = %v", err)
	}

	relations, edges, listCalls, savedBatches, upsertBatches := store.snapshot()
	if len(listCalls) != 1 || listCalls[0].source != "artist a" ||
		!listCalls[0].freshAfter.Equal(now.Add(-7*24*time.Hour)) {
		t.Errorf("ListArtistRelations calls = %+v, want artist a fresh after now-7d", listCalls)
	}
	if len(relations) != 6 {
		t.Fatalf("cached relations = %d, want 6 (self + 5 related): %+v", len(relations), relations)
	}
	selfFound := false
	relatedIDs := make(map[int64]bool)
	for _, relation := range relations {
		if relation.TargetArtistNorm == "artist a" {
			selfFound = relation.DeezerArtistID == 101 && relation.MatchScore == 1
		} else {
			relatedIDs[relation.DeezerArtistID] = true
		}
		if !relation.FetchedAt.Equal(now) {
			t.Errorf("relation fetched_at = %s, want %s", relation.FetchedAt, now)
		}
	}
	if !selfFound {
		t.Error("self artist cache row with Deezer id 101 missing")
	}
	for _, id := range []int64{201, 202, 203, 204, 205} {
		if !relatedIDs[id] {
			t.Errorf("related artist %d missing from cache", id)
		}
	}
	if relatedIDs[206] {
		t.Error("related artist 206 should be beyond maxDeezerRelatedArtists")
	}
	if savedBatches != 1 || upsertBatches != 1 {
		t.Errorf("saved=%d upsert=%d batches, want 1/1", savedBatches, upsertBatches)
	}
	if len(edges) != 5 {
		t.Fatalf("upserted edges = %d, want 5", len(edges))
	}
	for i, edge := range edges {
		if edge.SourceTrackID != anchor ||
			edge.Provider != domain.RecoProviderDeezer ||
			edge.TargetExternalID != []string{"501", "502", "503", "504", "505"}[i] ||
			edge.TargetDurationSec != []int{201, 202, 203, 204, 205}[i] ||
			edge.TargetCoverURL != []string{"https://img.test/501.jpg", "https://img.test/502.jpg", "https://img.test/503.jpg", "https://img.test/504.jpg", "https://img.test/505.jpg"}[i] ||
			!edge.FetchedAt.Equal(now) {
			t.Errorf("edge[%d] = %+v", i, edge)
		}
	}
	if got := metrics.countExternal("deezer", "200"); got != 7 {
		t.Errorf("deezer 200 calls = %d, want 7 (search+related+5 top)", got)
	}
	if got := metrics.countCache("similar", "miss"); got != 1 {
		t.Errorf("similar miss cache events = %d, want 1", got)
	}
	if got := metrics.countCache("artist", "miss"); got != 1 {
		t.Errorf("artist miss cache events = %d, want 1", got)
	}
	snapshot := metrics.snapshot()
	if len(snapshot.relatedIngested) != 1 ||
		snapshot.relatedIngested[0].provider != "deezer" ||
		snapshot.relatedIngested[0].count != 5 {
		t.Errorf("related ingested metrics = %+v, want deezer/5", snapshot.relatedIngested)
	}

	// A fresh Deezer edge for the anchor makes the similar cache a hit and
	// skips all external work.
	withEdges := data
	withEdges.SimilarEdges = append([]domain.SimilarTrackEdge(nil), edges...)
	if err := enricher.Enrich(context.Background(), withEdges); err != nil {
		t.Fatalf("Enrich(cache hit) error = %v", err)
	}
	if got := metrics.countExternal("deezer", "200"); got != 7 {
		t.Errorf("deezer 200 calls after similar hit = %d, want still 7", got)
	}
	if got := metrics.countCache("similar", "hit"); got != 1 {
		t.Errorf("similar hit cache events = %d, want 1", got)
	}
	_, edgesAfterHit, _, _, upsertAfterHit := store.snapshot()
	if len(edgesAfterHit) != len(edges) || upsertAfterHit != 1 {
		t.Errorf("similar cache hit changed edges/upserts: edges=%d upserts=%d", len(edgesAfterHit), upsertAfterHit)
	}

	// Without the similar edges but with fresh artist relations, artist cache
	// hits and only top-track enrichment calls remain.
	if err := enricher.Enrich(context.Background(), data); err != nil {
		t.Fatalf("Enrich(artist cache hit) error = %v", err)
	}
	if got := metrics.countCache("artist", "hit"); got != 1 {
		t.Errorf("artist hit cache events = %d, want 1", got)
	}
	if got := metrics.countExternal("deezer", "200"); got != 12 {
		t.Errorf("deezer 200 calls after artist cache hit = %d, want 12 (7+5 top)", got)
	}
	countValue, _ := requestCounts.Load("/search/artist")
	if got := countValue.(*atomic.Int32).Load(); got != 1 {
		t.Errorf("search calls = %d, want 1 (artist cache hit must skip search)", got)
	}
	countValue, _ = requestCounts.Load("/artist/101/related")
	if got := countValue.(*atomic.Int32).Load(); got != 1 {
		t.Errorf("related calls = %d, want 1 (artist cache hit must skip related)", got)
	}
}

func TestDeezerEnricherExpiredArtistCacheRefetches(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	current := testUser("10000000-0000-7000-8000-000000000081")
	anchor := deterministicID("enrich-expired-anchor")
	data := Dataset{
		UserID: current,
		Now:    now,
		Tracks: []TrackRecord{testTrack(anchor, "Artist A", "Anchor Song")},
		Reactions: []ReactionRecord{
			{UserID: current, TrackID: anchor, Reaction: domain.ReactionLike, UpdatedAt: now},
		},
	}
	server := dezerEnricherMockServer(t, nil)
	defer server.Close()
	metrics := &recordingMetrics{}
	client, err := NewDeezerClient(DeezerClientConfig{BaseURL: server.URL, MinInterval: time.Millisecond, Metrics: metrics})
	if err != nil {
		t.Fatalf("NewDeezerClient() error = %v", err)
	}
	store := newFakeEnrichmentStore()
	store.seed(domain.ArtistRelation{
		SourceArtistNorm: "artist a",
		TargetArtist:     "Artist A",
		TargetArtistNorm: "artist a",
		DeezerArtistID:   999,
		MatchScore:       1,
		FetchedAt:        now.Add(-8 * 24 * time.Hour),
	})
	enricher := NewDeezerEnricher(client, store, metrics, nil)
	enricher.SetCacheTTL(7 * 24 * time.Hour)

	if err := enricher.Enrich(context.Background(), data); err != nil {
		t.Fatalf("Enrich() error = %v", err)
	}
	if got := metrics.countCache("artist", "miss"); got != 1 {
		t.Errorf("artist miss events = %d, want 1 for expired row", got)
	}
	if got := metrics.countCache("artist", "hit"); got != 0 {
		t.Errorf("artist hit events = %d, want 0 for expired row", got)
	}
	if got := metrics.countExternal("deezer", "200"); got != 7 {
		t.Errorf("deezer calls = %d, want 7 after cache expiry", got)
	}
	relations, _, _, _, _ := store.snapshot()
	for _, relation := range relations {
		if relation.TargetArtistNorm == "artist a" && relation.DeezerArtistID != 101 {
			t.Errorf("expired self relation not refreshed: %+v", relation)
		}
	}
}

func TestDeezerEnricherGracefulFallback(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	current := testUser("10000000-0000-7000-8000-000000000082")
	anchor := deterministicID("enrich-fallback-anchor")
	data := Dataset{
		UserID: current,
		Now:    now,
		Tracks: []TrackRecord{testTrack(anchor, "Artist A", "Anchor Song")},
		Reactions: []ReactionRecord{
			{UserID: current, TrackID: anchor, Reaction: domain.ReactionLike, UpdatedAt: now},
		},
	}

	t.Run("external failure is swallowed and sanitized", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"leak":"http://secret.example/token=abc"}`))
		}))
		defer server.Close()
		metrics := &recordingMetrics{}
		client, err := NewDeezerClient(DeezerClientConfig{
			BaseURL:     server.URL,
			MinInterval: time.Millisecond,
			Metrics:     metrics,
		})
		if err != nil {
			t.Fatalf("NewDeezerClient() error = %v", err)
		}
		store := newFakeEnrichmentStore()
		var logs bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&logs, nil))
		enricher := NewDeezerEnricher(client, store, metrics, logger)

		if err := enricher.Enrich(context.Background(), data); err != nil {
			t.Fatalf("Enrich() error = %v, want nil graceful fallback", err)
		}
		_, edges, _, saved, upserts := store.snapshot()
		if len(edges) != 0 || upserts != 0 {
			t.Errorf("failed enrichment stored edges=%d upserts=%d", len(edges), upserts)
		}
		if saved != 0 {
			t.Errorf("failed search saved %d relation batches, want 0", saved)
		}
		if got := metrics.countExternal("deezer", "503"); got != 1 {
			t.Errorf("external 503 calls = %d, want 1", got)
		}
		for _, forbidden := range []string{server.URL, "secret", "http://", "token=abc"} {
			if strings.Contains(logs.String(), forbidden) {
				t.Errorf("logs leak %q: %s", forbidden, logs.String())
			}
		}
	})

	t.Run("nil client is a no-op", func(t *testing.T) {
		store := newFakeEnrichmentStore()
		metrics := &recordingMetrics{}
		enricher := NewDeezerEnricher(nil, store, metrics, nil)
		if err := enricher.Enrich(context.Background(), data); err != nil {
			t.Fatalf("Enrich(nil client) error = %v", err)
		}
		_, _, listCalls, saved, upserts := store.snapshot()
		if len(listCalls) != 0 || saved != 0 || upserts != 0 {
			t.Errorf("nil client touched store: list=%d saved=%d upserts=%d", len(listCalls), saved, upserts)
		}
		if got := len(metrics.snapshot().externalRequests); got != 0 {
			t.Errorf("nil client made %d external requests", got)
		}
	})

	t.Run("store error is swallowed before external call", func(t *testing.T) {
		store := newFakeEnrichmentStore()
		store.listErr = errors.New("db unavailable")
		metrics := &recordingMetrics{}
		client, err := NewDeezerClient(DeezerClientConfig{BaseURL: "http://127.0.0.1:1", MinInterval: time.Millisecond, Metrics: metrics})
		if err != nil {
			t.Fatalf("NewDeezerClient() error = %v", err)
		}
		enricher := NewDeezerEnricher(client, store, metrics, nil)
		if err := enricher.Enrich(context.Background(), data); err != nil {
			t.Fatalf("Enrich() error = %v, want nil", err)
		}
		if got := len(metrics.snapshot().externalRequests); got != 0 {
			t.Errorf("store error still made %d external calls, want 0", got)
		}
	})

	t.Run("empty profile makes no calls", func(t *testing.T) {
		store := newFakeEnrichmentStore()
		metrics := &recordingMetrics{}
		client, err := NewDeezerClient(DeezerClientConfig{BaseURL: "http://127.0.0.1:1", MinInterval: time.Millisecond, Metrics: metrics})
		if err != nil {
			t.Fatalf("NewDeezerClient() error = %v", err)
		}
		enricher := NewDeezerEnricher(client, store, metrics, nil)
		empty := Dataset{UserID: current, Now: now, Tracks: data.Tracks}
		if err := enricher.Enrich(context.Background(), empty); err != nil {
			t.Fatalf("Enrich(empty) error = %v", err)
		}
		if got := len(metrics.snapshot().externalRequests); got != 0 {
			t.Errorf("empty profile made %d external calls, want 0", got)
		}
	})
}
