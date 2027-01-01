package telemetry

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

func TestRecoMetricsExposition(t *testing.T) {
	metrics := New(nil)

	metrics.RecordWaveRequest(false)
	metrics.RecordWaveRequest(false)
	metrics.RecordWaveRequest(true)
	metrics.ObserveWaveGeneration(120 * time.Millisecond)
	metrics.ObserveWaveGeneration(240 * time.Millisecond)
	metrics.ObserveWaveGeneration(-time.Second) // clamped to zero
	metrics.AddRecoItemsServed("graph_discovery", "yt_related", 8)
	metrics.AddRecoItemsServed("graph_discovery", "yt_related", 0)
	metrics.AddRecoItemsServed("graph_discovery", "yt_related", -5)
	metrics.AddRecoItemsServed("familiar", "none", 6)
	metrics.RecordRecoOutcome("graph_discovery", "yt_related", "play_complete")
	metrics.RecordRecoOutcome("graph_discovery", "yt_related", "play_complete")
	metrics.RecordRecoOutcome("social", "social", "like")
	metrics.AddRecoRelatedIngested("yt_related", 12)
	metrics.AddRecoRelatedIngested("deezer", 0)
	metrics.AddRecoRelatedIngested("deezer", -1)
	metrics.RecordExternalAPIRequest("deezer", "200")
	metrics.RecordExternalAPIRequest("deezer", "200")
	metrics.RecordExternalAPIRequest("lrclib", "404")
	metrics.RecordCacheEvent("similar", "hit")
	metrics.RecordCacheEvent("artist", "miss")

	body := scrapeMetrics(t, metrics).Body.String()
	required := []string{
		"# TYPE reco_wave_requests_total counter",
		"# TYPE reco_wave_generation_duration_seconds histogram",
		"# TYPE reco_items_served_total counter",
		"# TYPE reco_outcomes_total counter",
		"# TYPE reco_related_ingested_total counter",
		"# TYPE reco_external_api_requests_total counter",
		"# TYPE reco_cache_events_total counter",
		`reco_wave_requests_total{cold_start="false"} 2`,
		`reco_wave_requests_total{cold_start="true"} 1`,
		`reco_wave_generation_duration_seconds_count 3`,
		`reco_items_served_total{bucket="graph_discovery",provider="yt_related"} 8`,
		`reco_items_served_total{bucket="familiar",provider="none"} 6`,
		`reco_outcomes_total{bucket="graph_discovery",outcome="play_complete",provider="yt_related"} 2`,
		`reco_outcomes_total{bucket="social",outcome="like",provider="social"} 1`,
		`reco_related_ingested_total{provider="yt_related"} 12`,
		`reco_external_api_requests_total{provider="deezer",status="200"} 2`,
		`reco_external_api_requests_total{provider="lrclib",status="404"} 1`,
		`reco_cache_events_total{cache="similar",result="hit"} 1`,
		`reco_cache_events_total{cache="artist",result="miss"} 1`,
	}
	for _, want := range required {
		if !strings.Contains(body, want) {
			t.Errorf("GET /metrics missing %q", want)
		}
	}
	for _, forbidden := range []string{
		`reco_related_ingested_total{provider="deezer"}`,
		`reco_cache_events_total{cache="similar",result="miss"}`,
	} {
		if strings.Contains(body, forbidden) {
			t.Errorf("GET /metrics unexpectedly contains %q", forbidden)
		}
	}
}

func TestRecoMetricsValuesAndBuckets(t *testing.T) {
	metrics := New(nil)

	if got := testutil.ToFloat64(metrics.recoWaveRequests.WithLabelValues("true")); got != 0 {
		t.Fatalf("initial wave requests = %v, want 0", got)
	}
	metrics.RecordWaveRequest(true)
	metrics.RecordWaveRequest(false)
	metrics.AddRecoItemsServed("social", "social", 4)
	metrics.AddRecoItemsServed("social", "social", 1)
	metrics.RecordRecoOutcome("social", "social", "skip")
	metrics.RecordRecoOutcome("social", "social", "skip")
	metrics.AddRecoRelatedIngested("deezer", 3)
	metrics.RecordExternalAPIRequest("deezer", "503")
	metrics.RecordCacheEvent("lyrics", "miss")

	cases := []struct {
		name   string
		metric prometheus.Collector
		labels []string
		want   float64
	}{
		{"wave true", metrics.recoWaveRequests, []string{"true"}, 1},
		{"wave false", metrics.recoWaveRequests, []string{"false"}, 1},
		{"items served", metrics.recoItemsServed, []string{"social", "social"}, 5},
		{"outcomes", metrics.recoOutcomes, []string{"social", "social", "skip"}, 2},
		{"related", metrics.recoRelatedIngested, []string{"deezer"}, 3},
		{"external", metrics.recoExternalAPIRequests, []string{"deezer", "503"}, 1},
		{"cache", metrics.recoCacheEvents, []string{"lyrics", "miss"}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vec, ok := tc.metric.(interface {
				WithLabelValues(...string) prometheus.Counter
			})
			if !ok {
				t.Fatalf("%s is not a labelled counter vec", tc.name)
			}
			if got := testutil.ToFloat64(vec.WithLabelValues(tc.labels...)); got != tc.want {
				t.Fatalf("metric = %v, want %v", got, tc.want)
			}
		})
	}

	metrics.ObserveWaveGeneration(150 * time.Millisecond)
	body := scrapeMetrics(t, metrics).Body.String()
	if got := expositionValue(t, body, "reco_wave_generation_duration_seconds_sum"); got < 0.15 || got > 0.16 {
		t.Fatalf("generation duration sum = %v, want about 0.15", got)
	}
	bounds := recoHistogramBucketBounds(t, body, "reco_wave_generation_duration_seconds_bucket")
	if !reflect.DeepEqual(bounds, prometheus.DefBuckets) {
		t.Fatalf("reco histogram bucket bounds = %v, want %v", bounds, prometheus.DefBuckets)
	}
}

func TestRecoMetricsRegistryIsolation(t *testing.T) {
	first := New(nil)
	second := New(nil)

	first.RecordWaveRequest(false)
	first.RecordRecoOutcome("familiar", "none", "repeat")
	first.RecordExternalAPIRequest("deezer", "200")
	first.RecordCacheEvent("similar", "hit")

	firstBody := scrapeMetrics(t, first).Body.String()
	secondBody := scrapeMetrics(t, second).Body.String()

	if !strings.Contains(firstBody, "reco_wave_requests_total") {
		t.Fatal("first registry does not expose reco metrics")
	}
	for _, series := range []string{
		"reco_wave_requests_total",
		"reco_outcomes_total",
		"reco_external_api_requests_total",
		"reco_cache_events_total",
	} {
		if strings.Contains(secondBody, series) {
			t.Fatalf("second registry unexpectedly exposes %s from first", series)
		}
	}
}

func recoHistogramBucketBounds(t *testing.T, body, metricPrefix string) []float64 {
	t.Helper()
	var bounds []float64
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, metricPrefix+"{") {
			continue
		}
		le := expositionLabelValue(t, line, "le")
		if le == "+Inf" {
			continue
		}
		value, err := strconv.ParseFloat(le, 64)
		if err != nil {
			t.Fatalf("parse le=%q: %v", le, err)
		}
		bounds = append(bounds, value)
	}
	return bounds
}
