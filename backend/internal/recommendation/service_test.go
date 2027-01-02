package recommendation

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

type fakeRepository struct {
	dataset Dataset

	loadCalls int
	lastUser  uuid.UUID
	lastNow   time.Time
	loadErr   error

	saved   []domain.RecommendationImpression
	saveErr error

	trackExists      bool
	trackExistsCalls int
	trackExistsErr   error

	upsertCalls    int
	upsertSourceID uuid.UUID
	upsertProvider domain.RecoProvider
	upsertItems    []domain.RelatedTrackInput
	upsertNow      time.Time
	upsertCount    int
	upsertErr      error

	edges       []domain.SimilarTrackEdge
	relations   []domain.ArtistRelation
	listCalls   int
	saveRelErr  error
	upsertEdges int
	edgesErr    error

	stats      domain.RecoStats
	statsCalls int
	statsDays  int
	statsNow   time.Time
	statsErr   error

	settings         domain.RecommendationSettings
	settingsErr      error
	updateSettingsFn func(
		domain.RecommendationSettings,
		uuid.UUID,
		time.Time,
	) (domain.RecommendationSettings, error)
	updateSettingsCalls int
	lastUpdatedBy       uuid.UUID
	lastSettingsNow     time.Time
}

func (f *fakeRepository) LoadDataset(
	_ context.Context,
	userID uuid.UUID,
	now time.Time,
) (Dataset, error) {
	f.loadCalls++
	f.lastUser = userID
	f.lastNow = now
	if f.loadErr != nil {
		return Dataset{}, f.loadErr
	}
	return f.dataset, nil
}

func (f *fakeRepository) SaveImpressions(
	_ context.Context,
	impressions []domain.RecommendationImpression,
) error {
	if f.saveErr != nil {
		return f.saveErr
	}
	f.saved = append(f.saved, impressions...)
	return nil
}

func (f *fakeRepository) TrackExists(_ context.Context, _ uuid.UUID) (bool, error) {
	f.trackExistsCalls++
	return f.trackExists, f.trackExistsErr
}

func (f *fakeRepository) UpsertRelatedTracks(
	_ context.Context,
	sourceTrackID uuid.UUID,
	provider domain.RecoProvider,
	items []domain.RelatedTrackInput,
	now time.Time,
) (int, error) {
	f.upsertCalls++
	f.upsertSourceID = sourceTrackID
	f.upsertProvider = provider
	f.upsertItems = append([]domain.RelatedTrackInput(nil), items...)
	f.upsertNow = now
	if f.upsertErr != nil {
		return 0, f.upsertErr
	}
	if f.upsertCount == 0 {
		return len(items), nil
	}
	return f.upsertCount, nil
}

func (f *fakeRepository) UpsertSimilarEdges(
	_ context.Context,
	edges []domain.SimilarTrackEdge,
) (int, error) {
	f.upsertEdges++
	if f.edgesErr != nil {
		return 0, f.edgesErr
	}
	f.edges = append(f.edges, edges...)
	return len(edges), nil
}

func (f *fakeRepository) ListArtistRelations(
	_ context.Context,
	_ string,
	_ time.Time,
) ([]domain.ArtistRelation, bool, error) {
	f.listCalls++
	return append([]domain.ArtistRelation(nil), f.relations...), len(f.relations) > 0, nil
}

func (f *fakeRepository) SaveArtistRelations(
	_ context.Context,
	relations []domain.ArtistRelation,
) error {
	if f.saveRelErr != nil {
		return f.saveRelErr
	}
	f.relations = append(f.relations, relations...)
	return nil
}

func (f *fakeRepository) RecommendationStats(
	_ context.Context,
	days int,
	now time.Time,
) (domain.RecoStats, error) {
	f.statsCalls++
	f.statsDays = days
	f.statsNow = now
	if f.statsErr != nil {
		return domain.RecoStats{}, f.statsErr
	}
	return f.stats, nil
}

func (f *fakeRepository) GetRecommendationSettings(
	_ context.Context,
) (domain.RecommendationSettings, error) {
	if f.settingsErr != nil {
		return domain.RecommendationSettings{}, f.settingsErr
	}
	return f.settings, nil
}

func (f *fakeRepository) UpdateRecommendationSettings(
	_ context.Context,
	settings domain.RecommendationSettings,
	updatedBy uuid.UUID,
	updatedAt time.Time,
) (domain.RecommendationSettings, error) {
	f.updateSettingsCalls++
	f.lastSettingsNow = updatedAt
	f.lastUpdatedBy = updatedBy
	if f.updateSettingsFn != nil {
		return f.updateSettingsFn(settings, updatedBy, updatedAt)
	}
	f.settings = settings
	return settings, nil
}

type fakeEnricher struct {
	calls int
	err   error
	fn    func(ctx context.Context, data Dataset) error
}

func (f *fakeEnricher) Enrich(ctx context.Context, data Dataset) error {
	f.calls++
	if f.fn != nil {
		if err := f.fn(ctx, data); err != nil {
			return err
		}
	}
	return f.err
}

type fakeChartProvider struct {
	calls  int
	tracks []ChartTrack
	err    error
}

func (f *fakeChartProvider) ChartTracks(_ context.Context) ([]ChartTrack, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return append([]ChartTrack(nil), f.tracks...), nil
}

func testService(t *testing.T, repo Repository, cfg ServiceConfig) *Service {
	t.Helper()
	svc, err := NewService(repo, cfg)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	return svc
}

func TestServiceGenerateWavePersistsImpressionsAndMetrics(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	userID := testUser("10000000-0000-7000-8000-000000000100")
	trackA := deterministicID("svc-a")
	trackB := deterministicID("svc-b")
	trackC := deterministicID("svc-c")
	repo := &fakeRepository{dataset: Dataset{
		UserID: userID,
		Now:    now,
		Tracks: []TrackRecord{
			testTrack(trackA, "Artist A", "Song A"),
			testTrack(trackB, "Artist B", "Song B"),
			testTrack(trackC, "Artist C", "Song C"),
		},
		Reactions: []ReactionRecord{
			{UserID: userID, TrackID: trackA, Reaction: domain.ReactionLike, UpdatedAt: now},
			{UserID: userID, TrackID: trackB, Reaction: domain.ReactionLike, UpdatedAt: now},
			{UserID: userID, TrackID: trackC, Reaction: domain.ReactionLike, UpdatedAt: now},
		},
	}}
	metrics := &recordingMetrics{}
	svc := testService(t, repo, ServiceConfig{
		Metrics: metrics,
		Now:     func() time.Time { return now },
	})

	wave, err := svc.GenerateWave(context.Background(), userID, 3)
	if err != nil {
		t.Fatalf("GenerateWave() error = %v", err)
	}
	if wave.ColdStart {
		t.Fatal("wave.ColdStart = true, want false")
	}
	if wave.BatchID == uuid.Nil || wave.BatchID.Version() != uuid.Version(7) {
		t.Fatalf("wave.BatchID = %s, want UUIDv7", wave.BatchID)
	}
	if len(wave.Items) != 3 {
		t.Fatalf("wave items = %d, want 3", len(wave.Items))
	}
	if repo.loadCalls != 1 || repo.lastUser != userID || !repo.lastNow.Equal(now) {
		t.Errorf("LoadDataset calls/user/now = %d/%s/%s", repo.loadCalls, repo.lastUser, repo.lastNow)
	}
	if len(repo.saved) != 3 {
		t.Fatalf("saved impressions = %d, want 3", len(repo.saved))
	}
	for i, item := range wave.Items {
		if item.RecommendationID == uuid.Nil || item.RecommendationID.Version() != uuid.Version(7) {
			t.Errorf("items[%d].RecommendationID = %s, want UUIDv7", i, item.RecommendationID)
		}
		if item.TrackID == nil {
			t.Errorf("items[%d].TrackID is nil", i)
		}
		if item.Sources == nil {
			t.Errorf("items[%d].Sources is nil", i)
		}
		if item.SourceBucket != domain.RecoBucketFamiliar || item.GraphProvider != domain.RecoProviderNone {
			t.Errorf("items[%d] bucket/provider = (%q,%q), want familiar/none", i, item.SourceBucket, item.GraphProvider)
		}
		impression := repo.saved[i]
		if impression.ID != item.RecommendationID ||
			impression.BatchID != wave.BatchID ||
			impression.UserID != userID ||
			impression.RankPosition != i+1 ||
			!impression.ShownAt.Equal(now) ||
			impression.SourceBucket != item.SourceBucket ||
			impression.GraphProvider != item.GraphProvider ||
			impression.PredictedScore != item.PredictedScore {
			t.Errorf("impression[%d] = %+v, item = %+v", i, impression, item)
		}
		if impression.TrackID == nil || item.TrackID == nil || *impression.TrackID != *item.TrackID {
			t.Errorf("impression[%d].TrackID = %v, want %v", i, impression.TrackID, item.TrackID)
		}
		if impression.ID.String() != item.RecommendationID.String() {
			t.Errorf("impression id mismatch")
		}
	}

	snapshot := metrics.snapshot()
	if len(snapshot.waveRequests) != 1 || snapshot.waveRequests[0] {
		t.Errorf("wave request metrics = %v, want [false]", snapshot.waveRequests)
	}
	if len(snapshot.generationDurations) != 1 || snapshot.generationDurations[0] < 0 {
		t.Errorf("generation durations = %v, want one non-negative observation", snapshot.generationDurations)
	}
	if len(snapshot.itemsServed) != 1 ||
		snapshot.itemsServed[0] != (servedMetricCall{bucket: "familiar", provider: "none", count: 3}) {
		t.Errorf("items served metrics = %+v, want familiar/none/3", snapshot.itemsServed)
	}
}

func TestServiceGenerateWaveColdStartAndChartFallback(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	userID := testUser("10000000-0000-7000-8000-000000000101")

	t.Run("deezer disabled keeps empty cold wave", func(t *testing.T) {
		repo := &fakeRepository{dataset: Dataset{UserID: userID, Now: now}}
		metrics := &recordingMetrics{}
		svc := testService(t, repo, ServiceConfig{
			Metrics:       metrics,
			Now:           func() time.Time { return now },
			DeezerEnabled: false,
		})
		wave, err := svc.GenerateWave(context.Background(), userID, 5)
		if err != nil {
			t.Fatalf("GenerateWave() error = %v", err)
		}
		if !wave.ColdStart || wave.Items == nil || len(wave.Items) != 0 {
			t.Errorf("wave = %+v, want cold_start with non-nil empty items", wave)
		}
		if len(repo.saved) != 0 {
			t.Errorf("saved impressions = %d, want 0", len(repo.saved))
		}
		snapshot := metrics.snapshot()
		if len(snapshot.waveRequests) != 1 || !snapshot.waveRequests[0] {
			t.Errorf("wave requests = %v, want [true]", snapshot.waveRequests)
		}
		if len(snapshot.itemsServed) != 0 {
			t.Errorf("items served = %+v, want none", snapshot.itemsServed)
		}
	})

	t.Run("chart fills empty cold start", func(t *testing.T) {
		repo := &fakeRepository{dataset: Dataset{UserID: userID, Now: now}}
		metrics := &recordingMetrics{}
		enricher := &fakeEnricher{}
		chart := &fakeChartProvider{tracks: []ChartTrack{
			{ExternalID: "deezer-1", Artist: "Chart Artist", Title: "Chart Song", DurationSec: 190, CoverURL: "https://img.test/c.jpg"},
		}}
		svc := testService(t, repo, ServiceConfig{
			Metrics:       metrics,
			Now:           func() time.Time { return now },
			DeezerEnabled: true,
			Enricher:      enricher,
			ChartProvider: chart,
		})
		wave, err := svc.GenerateWave(context.Background(), userID, 5)
		if err != nil {
			t.Fatalf("GenerateWave() error = %v", err)
		}
		if enricher.calls != 1 || chart.calls != 1 {
			t.Errorf("enricher/chart calls = %d/%d, want 1/1", enricher.calls, chart.calls)
		}
		if repo.loadCalls != 2 {
			t.Errorf("LoadDataset calls = %d, want 2 after successful enrichment reload", repo.loadCalls)
		}
		if !wave.ColdStart || len(wave.Items) != 1 {
			t.Fatalf("wave = %+v, want cold_start with 1 chart item", wave)
		}
		item := wave.Items[0]
		if item.SourceBucket != domain.RecoBucketColdStart || item.GraphProvider != domain.RecoProviderChart {
			t.Errorf("chart item bucket/provider = (%q,%q), want cold_start/chart", item.SourceBucket, item.GraphProvider)
		}
		if item.TrackID != nil || len(item.Sources) != 0 {
			t.Errorf("external chart item track/sources = (%v,%v), want nil/empty", item.TrackID, item.Sources)
		}
		if len(repo.saved) != 1 || repo.saved[0].GraphProvider != domain.RecoProviderChart {
			t.Errorf("saved chart impressions = %+v", repo.saved)
		}
		snapshot := metrics.snapshot()
		if len(snapshot.waveRequests) != 1 || !snapshot.waveRequests[0] {
			t.Errorf("wave requests = %v, want [true]", snapshot.waveRequests)
		}
		if len(snapshot.itemsServed) != 1 ||
			snapshot.itemsServed[0] != (servedMetricCall{bucket: "cold_start", provider: "chart", count: 1}) {
			t.Errorf("items served = %+v, want cold_start/chart/1", snapshot.itemsServed)
		}
	})

	t.Run("chart error falls back to empty wave", func(t *testing.T) {
		repo := &fakeRepository{dataset: Dataset{UserID: userID, Now: now}}
		metrics := &recordingMetrics{}
		chart := &fakeChartProvider{err: errors.New("chart failed")}
		svc := testService(t, repo, ServiceConfig{
			Metrics:       metrics,
			Now:           func() time.Time { return now },
			DeezerEnabled: true,
			Enricher:      &fakeEnricher{},
			ChartProvider: chart,
		})
		wave, err := svc.GenerateWave(context.Background(), userID, 5)
		if err != nil {
			t.Fatalf("GenerateWave() error = %v, want nil when chart fails", err)
		}
		if !wave.ColdStart || len(wave.Items) != 0 {
			t.Errorf("wave = %+v, want empty cold_start", wave)
		}
		if chart.calls != 1 {
			t.Errorf("chart calls = %d, want 1", chart.calls)
		}
	})

	t.Run("database popular tracks avoid chart call", func(t *testing.T) {
		popular := deterministicID("svc-popular")
		track := testTrack(popular, "Popular Artist", "Popular Song")
		friend := testUser("10000000-0000-7000-8000-000000000102")
		repo := &fakeRepository{dataset: Dataset{
			UserID: userID,
			Now:    now,
			Tracks: []TrackRecord{track},
			Reactions: []ReactionRecord{
				{UserID: friend, TrackID: popular, Reaction: domain.ReactionLike, UpdatedAt: now},
			},
		}}
		chart := &fakeChartProvider{tracks: []ChartTrack{{ExternalID: "x", Artist: "A", Title: "T", DurationSec: 100}}}
		svc := testService(t, repo, ServiceConfig{
			Now:           func() time.Time { return now },
			DeezerEnabled: true,
			Enricher:      &fakeEnricher{},
			ChartProvider: chart,
		})
		wave, err := svc.GenerateWave(context.Background(), userID, 5)
		if err != nil {
			t.Fatalf("GenerateWave() error = %v", err)
		}
		if chart.calls != 0 {
			t.Errorf("chart calls = %d, want 0 when database has popular tracks", chart.calls)
		}
		if len(wave.Items) != 1 || wave.Items[0].GraphProvider != domain.RecoProviderNone {
			t.Errorf("wave items = %+v, want one popular cold_start item via none", wave.Items)
		}
	})
}

func TestServiceGenerateWaveEnrichmentReloadAndErrorFallback(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	userID := testUser("10000000-0000-7000-8000-000000000110")
	trackA := deterministicID("svc-enrich-a")
	trackB := deterministicID("svc-enrich-b")
	trackC := deterministicID("svc-enrich-c")
	enriched := Dataset{
		UserID: userID,
		Now:    now,
		Tracks: []TrackRecord{
			testTrack(trackA, "Artist A", "Song A"),
			testTrack(trackB, "Artist B", "Song B"),
			testTrack(trackC, "Artist C", "Song C"),
		},
		Reactions: []ReactionRecord{
			{UserID: userID, TrackID: trackA, Reaction: domain.ReactionLike, UpdatedAt: now},
			{UserID: userID, TrackID: trackB, Reaction: domain.ReactionLike, UpdatedAt: now},
			{UserID: userID, TrackID: trackC, Reaction: domain.ReactionLike, UpdatedAt: now},
		},
	}

	t.Run("successful enrichment reloads dataset", func(t *testing.T) {
		repo := &fakeRepository{dataset: Dataset{UserID: userID, Now: now}}
		enricher := &fakeEnricher{fn: func(_ context.Context, _ Dataset) error {
			repo.dataset = enriched
			return nil
		}}
		svc := testService(t, repo, ServiceConfig{
			Now:      func() time.Time { return now },
			Enricher: enricher,
		})
		wave, err := svc.GenerateWave(context.Background(), userID, 3)
		if err != nil {
			t.Fatalf("GenerateWave() error = %v", err)
		}
		if repo.loadCalls != 2 {
			t.Errorf("LoadDataset calls = %d, want 2", repo.loadCalls)
		}
		if wave.ColdStart || len(wave.Items) != 3 {
			t.Errorf("wave cold/items = %v/%d, want false/3 after reload", wave.ColdStart, len(wave.Items))
		}
	})

	t.Run("enrichment error does not fail wave or leak details", func(t *testing.T) {
		repo := &fakeRepository{dataset: enriched}
		var logs bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&logs, nil))
		enricher := &fakeEnricher{err: errors.New("http://secret.example token=abc")}
		svc := testService(t, repo, ServiceConfig{
			Metrics:  &recordingMetrics{},
			Logger:   logger,
			Now:      func() time.Time { return now },
			Enricher: enricher,
		})
		wave, err := svc.GenerateWave(context.Background(), userID, 3)
		if err != nil {
			t.Fatalf("GenerateWave() error = %v", err)
		}
		if repo.loadCalls != 1 {
			t.Errorf("LoadDataset calls = %d, want 1 after enrichment failure", repo.loadCalls)
		}
		if wave.ColdStart || len(wave.Items) != 3 {
			t.Errorf("wave cold/items = %v/%d, want false/3 from original dataset", wave.ColdStart, len(wave.Items))
		}
		for _, forbidden := range []string{"secret.example", "token=abc", "http://"} {
			if strings.Contains(logs.String(), forbidden) {
				t.Errorf("logs leak %q: %s", forbidden, logs.String())
			}
		}
	})
}

func TestServiceIngestRelatedValidationAndMetrics(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	sourceID := deterministicID("related-source")
	validItem := domain.RelatedTrackInput{
		ExternalID:  " ext-1 ",
		Artist:      " Artist ",
		Title:       " Title ",
		DurationSec: 180,
		CoverURL:    " https://img.test/c.jpg ",
	}

	invalidCases := []struct {
		name     string
		sourceID uuid.UUID
		provider domain.RecoProvider
		items    []domain.RelatedTrackInput
	}{
		{name: "nil source", sourceID: uuid.Nil, provider: domain.RecoProviderYTRelated, items: []domain.RelatedTrackInput{validItem}},
		{name: "wrong provider", sourceID: sourceID, provider: domain.RecoProviderDeezer, items: []domain.RelatedTrackInput{validItem}},
		{name: "empty items", sourceID: sourceID, provider: domain.RecoProviderYTRelated, items: nil},
		{name: "too many items", sourceID: sourceID, provider: domain.RecoProviderYTRelated, items: repeatRelated(validItem, 16)},
		{name: "duration too short", sourceID: sourceID, provider: domain.RecoProviderYTRelated, items: []domain.RelatedTrackInput{withRelatedDuration(validItem, 59)}},
		{name: "duration too long", sourceID: sourceID, provider: domain.RecoProviderYTRelated, items: []domain.RelatedTrackInput{withRelatedDuration(validItem, 601)}},
		{name: "missing external id", sourceID: sourceID, provider: domain.RecoProviderYTRelated, items: []domain.RelatedTrackInput{withRelatedField(validItem, "external")}},
		{name: "missing artist", sourceID: sourceID, provider: domain.RecoProviderYTRelated, items: []domain.RelatedTrackInput{withRelatedField(validItem, "artist")}},
		{name: "missing title", sourceID: sourceID, provider: domain.RecoProviderYTRelated, items: []domain.RelatedTrackInput{withRelatedField(validItem, "title")}},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRepository{}
			metrics := &recordingMetrics{}
			svc := testService(t, repo, ServiceConfig{Metrics: metrics, Now: func() time.Time { return now }})
			_, err := svc.IngestRelated(context.Background(), tc.sourceID, tc.provider, tc.items)
			if !errors.Is(err, domain.ErrValidation) {
				t.Fatalf("IngestRelated() error = %v, want ErrValidation", err)
			}
			if repo.trackExistsCalls != 0 || repo.upsertCalls != 0 {
				t.Errorf("repo touched on invalid input: trackExists=%d upsert=%d", repo.trackExistsCalls, repo.upsertCalls)
			}
			if got := len(metrics.snapshot().relatedIngested); got != 0 {
				t.Errorf("related metric calls = %d, want 0", got)
			}
		})
	}

	t.Run("missing track", func(t *testing.T) {
		repo := &fakeRepository{trackExists: false}
		svc := testService(t, repo, ServiceConfig{Now: func() time.Time { return now }})
		_, err := svc.IngestRelated(context.Background(), sourceID, domain.RecoProviderYTRelated, []domain.RelatedTrackInput{validItem})
		if !errors.Is(err, domain.ErrTrackNotFound) {
			t.Fatalf("IngestRelated() error = %v, want ErrTrackNotFound", err)
		}
		if repo.upsertCalls != 0 {
			t.Errorf("upsert calls = %d, want 0 when track missing", repo.upsertCalls)
		}
	})

	t.Run("success trims and records metric", func(t *testing.T) {
		repo := &fakeRepository{trackExists: true, upsertCount: 1}
		metrics := &recordingMetrics{}
		svc := testService(t, repo, ServiceConfig{Metrics: metrics, Now: func() time.Time { return now }})
		ingested, err := svc.IngestRelated(
			context.Background(),
			sourceID,
			domain.RecoProviderYTRelated,
			[]domain.RelatedTrackInput{validItem},
		)
		if err != nil {
			t.Fatalf("IngestRelated() error = %v", err)
		}
		if ingested != 1 {
			t.Errorf("ingested = %d, want 1", ingested)
		}
		if repo.upsertSourceID != sourceID ||
			repo.upsertProvider != domain.RecoProviderYTRelated ||
			!repo.upsertNow.Equal(now) ||
			len(repo.upsertItems) != 1 {
			t.Errorf("upsert call = source:%s provider:%s now:%s items:%+v",
				repo.upsertSourceID, repo.upsertProvider, repo.upsertNow, repo.upsertItems)
		}
		want := domain.RelatedTrackInput{
			ExternalID: "ext-1", Artist: "Artist", Title: "Title",
			DurationSec: 180, CoverURL: "https://img.test/c.jpg",
		}
		if repo.upsertItems[0] != want {
			t.Errorf("upsert item = %+v, want %+v", repo.upsertItems[0], want)
		}
		snapshot := metrics.snapshot()
		if len(snapshot.relatedIngested) != 1 ||
			snapshot.relatedIngested[0] != (relatedMetricCall{provider: "yt_related", count: 1}) {
			t.Errorf("related metric = %+v, want yt_related/1", snapshot.relatedIngested)
		}
	})

	t.Run("store errors propagate without metric", func(t *testing.T) {
		repo := &fakeRepository{trackExists: true, upsertErr: errors.New("db down")}
		metrics := &recordingMetrics{}
		svc := testService(t, repo, ServiceConfig{Metrics: metrics, Now: func() time.Time { return now }})
		if _, err := svc.IngestRelated(
			context.Background(), sourceID, domain.RecoProviderYTRelated, []domain.RelatedTrackInput{validItem},
		); err == nil {
			t.Fatal("IngestRelated() error = nil, want store error")
		}
		if got := len(metrics.snapshot().relatedIngested); got != 0 {
			t.Errorf("related metric calls = %d, want 0", got)
		}
	})
}

func repeatRelated(item domain.RelatedTrackInput, n int) []domain.RelatedTrackInput {
	out := make([]domain.RelatedTrackInput, n)
	for i := range out {
		out[i] = item
	}
	return out
}

func withRelatedDuration(item domain.RelatedTrackInput, duration int) domain.RelatedTrackInput {
	item.DurationSec = duration
	return item
}

func withRelatedField(item domain.RelatedTrackInput, field string) domain.RelatedTrackInput {
	switch field {
	case "external":
		item.ExternalID = "  "
	case "artist":
		item.Artist = " "
	case "title":
		item.Title = ""
	}
	return item
}

func TestServiceStatsValidationAndConstructors(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	repo := &fakeRepository{stats: domain.RecoStats{
		Days: 7,
		Groups: []domain.RecoStatsGroup{
			{SourceBucket: domain.RecoBucketFamiliar, GraphProvider: domain.RecoProviderNone, Impressions: 2},
		},
	}}
	svc := testService(t, repo, ServiceConfig{Now: func() time.Time { return now }})

	for _, days := range []int{0, -1, domain.MaxRecoStatsDays + 1} {
		if _, err := svc.Stats(context.Background(), days); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("Stats(%d) error = %v, want ErrValidation", days, err)
		}
	}
	if repo.statsCalls != 0 {
		t.Errorf("stats repo calls after invalid days = %d, want 0", repo.statsCalls)
	}
	stats, err := svc.Stats(context.Background(), 7)
	if err != nil {
		t.Fatalf("Stats(7) error = %v", err)
	}
	if repo.statsCalls != 1 || repo.statsDays != 7 || !repo.statsNow.Equal(now) {
		t.Errorf("stats repo call = calls:%d days:%d now:%s", repo.statsCalls, repo.statsDays, repo.statsNow)
	}
	if len(stats.Groups) != 1 || stats.Days != 7 {
		t.Errorf("stats = %+v", stats)
	}

	if _, err := NewService(nil, ServiceConfig{}); err == nil {
		t.Error("NewService(nil) error = nil, want error")
	}
	if _, err := NewService(&fakeRepository{}, ServiceConfig{
		DeezerEnabled:    true,
		ExternalAPIProxy: "socks5://127.0.0.1:1080",
	}); err == nil {
		t.Error("NewService(invalid proxy) error = nil, want error")
	}

	defaults := testService(t, &fakeRepository{}, ServiceConfig{})
	if defaults.cacheTTL != domain.DefaultRecoCacheTTLDays*24*time.Hour {
		t.Errorf("default cacheTTL = %s, want 14d", defaults.cacheTTL)
	}
	if defaults.enricher != nil || defaults.chartProvider != nil {
		t.Error("default service unexpectedly constructed Deezer dependencies while disabled")
	}

	enabled := testService(t, &fakeRepository{}, ServiceConfig{
		DeezerEnabled:    true,
		ExternalAPIProxy: "http://user:pass@127.0.0.1:8888",
		DeezerBaseURL:    "http://127.0.0.1:1",
		CacheTTL:         7 * 24 * time.Hour,
	})
	if enabled.enricher == nil || enabled.chartProvider == nil {
		t.Error("DeezerEnabled service did not construct enricher/chart provider")
	}
	if _, err := NewService(&fakeRepository{}, ServiceConfig{
		DeezerEnabled: true,
	}); err != nil {
		t.Errorf("NewService(DeezerEnabled default base) error = %v", err)
	}
}

func TestServiceGenerateWaveInputValidation(t *testing.T) {
	repo := &fakeRepository{}
	metrics := &recordingMetrics{}
	svc := testService(t, repo, ServiceConfig{Metrics: metrics})

	for _, tc := range []struct {
		name   string
		userID uuid.UUID
		limit  int
	}{
		{name: "nil user", userID: uuid.Nil, limit: 20},
		{name: "zero limit", userID: deterministicID("validation-user"), limit: 0},
		{name: "limit too large", userID: deterministicID("validation-user"), limit: 51},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.GenerateWave(context.Background(), tc.userID, tc.limit); !errors.Is(err, domain.ErrValidation) {
				t.Errorf("GenerateWave() error = %v, want ErrValidation", err)
			}
		})
	}
	if repo.loadCalls != 0 {
		t.Errorf("LoadDataset calls = %d, want 0", repo.loadCalls)
	}
	if snapshot := metrics.snapshot(); len(snapshot.waveRequests) != 0 || len(snapshot.generationDurations) != 0 {
		t.Errorf("metrics recorded on invalid input: %+v", snapshot)
	}
}

func TestServiceGenerateWavePropagatesLoadAndSaveErrors(t *testing.T) {
	userID := deterministicID("service-error-user")
	t.Run("load error", func(t *testing.T) {
		repo := &fakeRepository{loadErr: errors.New("load failed")}
		svc := testService(t, repo, ServiceConfig{})
		if _, err := svc.GenerateWave(context.Background(), userID, 20); err == nil {
			t.Fatal("GenerateWave() error = nil, want load error")
		}
	})
	t.Run("save error skips wave/served metrics", func(t *testing.T) {
		now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
		trackA := deterministicID("save-error-track-a")
		trackB := deterministicID("save-error-track-b")
		trackC := deterministicID("save-error-track-c")
		repo := &fakeRepository{
			dataset: Dataset{
				UserID: userID,
				Now:    now,
				Tracks: []TrackRecord{
					testTrack(trackA, "Artist A", "Title A"),
					testTrack(trackB, "Artist B", "Title B"),
					testTrack(trackC, "Artist C", "Title C"),
				},
				Reactions: []ReactionRecord{
					{UserID: userID, TrackID: trackA, Reaction: domain.ReactionLike, UpdatedAt: now},
					{UserID: userID, TrackID: trackB, Reaction: domain.ReactionLike, UpdatedAt: now},
					{UserID: userID, TrackID: trackC, Reaction: domain.ReactionLike, UpdatedAt: now},
				},
			},
			saveErr: errors.New("save failed"),
		}
		metrics := &recordingMetrics{}
		svc := testService(t, repo, ServiceConfig{Metrics: metrics, Now: func() time.Time { return now }})
		if _, err := svc.GenerateWave(context.Background(), userID, 1); err == nil {
			t.Fatal("GenerateWave() error = nil, want save error")
		}
		snapshot := metrics.snapshot()
		if len(snapshot.waveRequests) != 0 || len(snapshot.itemsServed) != 0 {
			t.Errorf("metrics recorded despite save failure: %+v", snapshot)
		}
		if len(snapshot.generationDurations) != 1 {
			t.Errorf("generation duration observations = %d, want 1", len(snapshot.generationDurations))
		}
	})
}
