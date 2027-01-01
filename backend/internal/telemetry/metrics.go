// Package telemetry configures Prometheus metrics and HTTP instrumentation
// for the music player backend.
package telemetry

import (
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

const unknownRoute = "unknown"

// Metrics owns an isolated Prometheus registry and the application's metric
// collectors.
type Metrics struct {
	Registry *prometheus.Registry

	httpRequestsTotal    *prometheus.CounterVec
	httpRequestDuration  *prometheus.HistogramVec
	httpRequestsInFlight prometheus.Gauge
	authAttemptsTotal    *prometheus.CounterVec
	musicEventsIngested  *prometheus.CounterVec

	recoWaveRequests           *prometheus.CounterVec
	recoWaveGenerationDuration prometheus.Histogram
	recoItemsServed            *prometheus.CounterVec
	recoOutcomes               *prometheus.CounterVec
	recoRelatedIngested        *prometheus.CounterVec
	recoExternalAPIRequests    *prometheus.CounterVec
	recoCacheEvents            *prometheus.CounterVec

	streamActiveConnections prometheus.Gauge
	streamBytesProxiedTotal prometheus.Counter
	youtubeResolveErrors    prometheus.Counter
}

// New creates a metrics set backed by pool. A nil pool disables the database
// pool collector's samples while keeping the rest of the registry functional.
func New(pool *pgxpool.Pool) *Metrics {
	var stats func() poolStats
	if pool != nil {
		stats = func() poolStats {
			return pool.Stat()
		}
	}

	return newMetrics(stats)
}

func newMetrics(stats func() poolStats) *Metrics {
	registry := prometheus.NewRegistry()

	m := &Metrics{
		Registry: registry,
		httpRequestsTotal: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "http_requests_total",
				Help: "Total number of HTTP requests.",
			},
			[]string{"method", "route", "status"},
		),
		httpRequestDuration: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Name:    "http_request_duration_seconds",
				Help:    "HTTP request duration in seconds.",
				Buckets: prometheus.DefBuckets,
			},
			[]string{"method", "route"},
		),
		httpRequestsInFlight: prometheus.NewGauge(
			prometheus.GaugeOpts{
				Name: "http_requests_in_flight",
				Help: "Current number of HTTP requests being served.",
			},
		),
		authAttemptsTotal: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "auth_attempts_total",
				Help: "Total number of authentication attempts.",
			},
			[]string{"action", "result"},
		),
		musicEventsIngested: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "music_events_ingested_total",
				Help: "Total number of ingested music events.",
			},
			[]string{"event_type"},
		),
		recoWaveRequests: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "reco_wave_requests_total",
				Help: "Total number of recommendation wave requests.",
			},
			[]string{"cold_start"},
		),
		recoWaveGenerationDuration: prometheus.NewHistogram(
			prometheus.HistogramOpts{
				Name:    "reco_wave_generation_duration_seconds",
				Help:    "Duration of recommendation wave generation in seconds.",
				Buckets: prometheus.DefBuckets,
			},
		),
		recoItemsServed: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "reco_items_served_total",
				Help: "Total number of recommendation items served.",
			},
			[]string{"bucket", "provider"},
		),
		recoOutcomes: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "reco_outcomes_total",
				Help: "Total number of recommendation outcomes recorded.",
			},
			[]string{"bucket", "provider", "outcome"},
		),
		recoRelatedIngested: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "reco_related_ingested_total",
				Help: "Total number of related-track graph edges ingested.",
			},
			[]string{"provider"},
		),
		recoExternalAPIRequests: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "reco_external_api_requests_total",
				Help: "Total number of requests made to external recommendation APIs.",
			},
			[]string{"provider", "status"},
		),
		recoCacheEvents: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "reco_cache_events_total",
				Help: "Total number of recommendation cache events.",
			},
			[]string{"cache", "result"},
		),
		streamActiveConnections: prometheus.NewGauge(
			prometheus.GaugeOpts{
				Name: "stream_active_connections",
				Help: "Current number of active audio stream relay connections.",
			},
		),
		streamBytesProxiedTotal: prometheus.NewCounter(
			prometheus.CounterOpts{
				Name: "stream_bytes_proxied_total",
				Help: "Total number of audio bytes relayed from googlevideo.com.",
			},
		),
		youtubeResolveErrors: prometheus.NewCounter(
			prometheus.CounterOpts{
				Name: "youtube_resolve_errors_total",
				Help: "Total number of YouTube audio stream resolution errors.",
			},
		),
	}

	registry.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		m.httpRequestsTotal,
		m.httpRequestDuration,
		m.httpRequestsInFlight,
		newDBPoolCollector(stats),
		m.authAttemptsTotal,
		m.musicEventsIngested,
		m.recoWaveRequests,
		m.recoWaveGenerationDuration,
		m.recoItemsServed,
		m.recoOutcomes,
		m.recoRelatedIngested,
		m.recoExternalAPIRequests,
		m.recoCacheEvents,
		m.streamActiveConnections,
		m.streamBytesProxiedTotal,
		m.youtubeResolveErrors,
	)

	return m
}

// Handler returns an HTTP handler exposing the isolated registry in the
// Prometheus text format.
func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.Registry, promhttp.HandlerOpts{})
}

// HTTPMiddleware records request counts, durations, and the number of active
// requests. The route label is taken from chi's matched route pattern after the
// downstream handler completes, so raw URLs and path parameters are never used.
func (m *Metrics) HTTPMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		startedAt := time.Now()
		m.httpRequestsInFlight.Inc()
		defer m.httpRequestsInFlight.Dec()

		recorder := &statusRecorder{
			ResponseWriter: w,
			status:         http.StatusOK,
		}

		next.ServeHTTP(recorder, r)
		elapsed := time.Since(startedAt).Seconds()

		route := unknownRoute
		if routeCtx := chi.RouteContext(r.Context()); routeCtx != nil {
			if pattern := routeCtx.RoutePattern(); pattern != "" {
				route = pattern
			}
		}

		m.httpRequestsTotal.WithLabelValues(
			r.Method,
			route,
			strconv.Itoa(recorder.status),
		).Inc()
		m.httpRequestDuration.WithLabelValues(r.Method, route).Observe(elapsed)
	})
}

// RecordAuthAttempt increments the authentication attempts counter.
func (m *Metrics) RecordAuthAttempt(action, result string) {
	m.authAttemptsTotal.WithLabelValues(action, result).Inc()
}

// AddMusicEvents increments the ingested music events counter when count is
// positive.
func (m *Metrics) AddMusicEvents(eventType string, count int) {
	if count <= 0 {
		return
	}
	m.musicEventsIngested.WithLabelValues(eventType).Add(float64(count))
}

// RecordWaveRequest counts a served wave request by cold-start status.
func (m *Metrics) RecordWaveRequest(coldStart bool) {
	m.recoWaveRequests.WithLabelValues(strconv.FormatBool(coldStart)).Inc()
}

// ObserveWaveGeneration records the duration of wave generation.
func (m *Metrics) ObserveWaveGeneration(duration time.Duration) {
	seconds := duration.Seconds()
	if seconds < 0 {
		seconds = 0
	}
	m.recoWaveGenerationDuration.Observe(seconds)
}

// AddRecoItemsServed adds a positive count of served items for a bucket and
// provider.
func (m *Metrics) AddRecoItemsServed(bucket, provider string, count int) {
	if count <= 0 {
		return
	}
	m.recoItemsServed.WithLabelValues(bucket, provider).Add(float64(count))
}

// RecordRecoOutcome counts a recommendation-attributed outcome.
func (m *Metrics) RecordRecoOutcome(bucket, provider, outcome string) {
	m.recoOutcomes.WithLabelValues(bucket, provider, outcome).Inc()
}

// AddRecoRelatedIngested adds ingested graph edges for a provider.
func (m *Metrics) AddRecoRelatedIngested(provider string, count int) {
	if count <= 0 {
		return
	}
	m.recoRelatedIngested.WithLabelValues(provider).Add(float64(count))
}

// RecordExternalAPIRequest counts an external API request and its status.
func (m *Metrics) RecordExternalAPIRequest(provider, status string) {
	m.recoExternalAPIRequests.WithLabelValues(provider, status).Inc()
}

// RecordCacheEvent counts a cache hit or miss for a cache name.
func (m *Metrics) RecordCacheEvent(cache, result string) {
	m.recoCacheEvents.WithLabelValues(cache, result).Inc()
}

// IncStreamActiveConnections tracks an opened audio relay connection.
func (m *Metrics) IncStreamActiveConnections() {
	m.streamActiveConnections.Inc()
}

// DecStreamActiveConnections tracks a closed audio relay connection.
func (m *Metrics) DecStreamActiveConnections() {
	m.streamActiveConnections.Dec()
}

// AddStreamBytesProxied adds the number of audio bytes relayed to clients.
func (m *Metrics) AddStreamBytesProxied(count int64) {
	if count <= 0 {
		return
	}
	m.streamBytesProxiedTotal.Add(float64(count))
}

// IncYouTubeResolveError counts a failed YouTube audio stream resolve.
func (m *Metrics) IncYouTubeResolveError() {
	m.youtubeResolveErrors.Inc()
}

type statusRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

func (r *statusRecorder) WriteHeader(statusCode int) {
	if r.wroteHeader {
		return
	}
	r.status = statusCode
	r.wroteHeader = true
	r.ResponseWriter.WriteHeader(statusCode)
}

func (r *statusRecorder) Write(p []byte) (int, error) {
	if !r.wroteHeader {
		r.WriteHeader(http.StatusOK)
	}
	return r.ResponseWriter.Write(p)
}
