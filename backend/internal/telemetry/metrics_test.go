package telemetry

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

func TestNewRegistersStandardCollectors(t *testing.T) {
	metrics := New(nil)
	if metrics.Registry == nil {
		t.Fatal("Registry is nil")
	}

	families, err := metrics.Registry.Gather()
	if err != nil {
		t.Fatalf("Gather() error = %v", err)
	}

	var hasGo, hasProcess, hasInFlight bool
	for _, family := range families {
		name := family.GetName()
		if strings.HasPrefix(name, "go_") {
			hasGo = true
		}
		if strings.HasPrefix(name, "process_") {
			hasProcess = true
		}
		if name == "http_requests_in_flight" {
			hasInFlight = true
		}
	}

	if !hasGo {
		t.Error("registry does not expose Go runtime collector metrics")
	}
	if (runtime.GOOS == "linux" || runtime.GOOS == "windows") && !hasProcess {
		t.Error("registry does not expose process collector metrics")
	}
	if !hasInFlight {
		t.Error("registry does not expose http_requests_in_flight")
	}
	if got := testutil.ToFloat64(metrics.httpRequestsInFlight); got != 0 {
		t.Fatalf("http_requests_in_flight = %v, want 0", got)
	}
}

func TestStreamAndYouTubeMetricsExposition(t *testing.T) {
	metrics := New(nil)
	metrics.IncStreamActiveConnections()
	metrics.IncStreamActiveConnections()
	metrics.DecStreamActiveConnections()
	metrics.AddStreamBytesProxied(1234)
	metrics.AddStreamBytesProxied(0)
	metrics.IncYouTubeResolveError()
	metrics.IncYouTubeResolveError()

	body := scrapeMetrics(t, metrics).Body.String()
	assertExpositionValue(t, body, "stream_active_connections", 1)
	assertExpositionValue(t, body, "stream_bytes_proxied_total", 1234)
	assertExpositionValue(t, body, "youtube_resolve_errors_total", 2)
}

func TestHTTPMiddlewareRecordsHTTPMetrics(t *testing.T) {
	metrics := New(nil)
	router := chi.NewRouter()
	router.Use(metrics.HTTPMiddleware)

	router.Get("/api/v1/tracks/{id}/reaction", func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(time.Millisecond)
		w.WriteHeader(http.StatusNoContent)
	})
	router.Post("/api/v1/tracks/{id}/reaction", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
	})
	router.Get("/ok", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "ok")
	})
	router.Get("/empty", func(http.ResponseWriter, *http.Request) {})
	router.Get("/fail", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	router.Get("/double-header", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.WriteHeader(http.StatusNoContent)
	})

	requests := []struct {
		name       string
		method     string
		target     string
		wantStatus int
		wantBody   string
		checkBody  bool
	}{
		{
			name:       "normalized route with 204",
			method:     http.MethodGet,
			target:     "/api/v1/tracks/track-one/reaction",
			wantStatus: http.StatusNoContent,
			checkBody:  true,
		},
		{
			name:       "same route pattern with another id",
			method:     http.MethodGet,
			target:     "/api/v1/tracks/track-two/reaction",
			wantStatus: http.StatusNoContent,
			checkBody:  true,
		},
		{
			name:       "post method",
			method:     http.MethodPost,
			target:     "/api/v1/tracks/track-three/reaction",
			wantStatus: http.StatusCreated,
			checkBody:  true,
		},
		{
			name:       "not found",
			method:     http.MethodGet,
			target:     "/missing/secret-404",
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "internal server error",
			method:     http.MethodGet,
			target:     "/fail",
			wantStatus: http.StatusInternalServerError,
			checkBody:  true,
		},
		{
			name:       "implicit 200 on write",
			method:     http.MethodGet,
			target:     "/ok",
			wantStatus: http.StatusOK,
			wantBody:   "ok",
			checkBody:  true,
		},
		{
			name:       "default 200 without write",
			method:     http.MethodGet,
			target:     "/empty",
			wantStatus: http.StatusOK,
			checkBody:  true,
		},
		{
			name:       "first write header wins",
			method:     http.MethodGet,
			target:     "/double-header",
			wantStatus: http.StatusInternalServerError,
			checkBody:  true,
		},
	}

	for _, tc := range requests {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.target, nil))

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			if tc.checkBody && rec.Body.String() != tc.wantBody {
				t.Fatalf("body = %q, want %q", rec.Body.String(), tc.wantBody)
			}
		})
	}

	counterCases := []struct {
		method string
		route  string
		status string
		want   float64
	}{
		{http.MethodGet, "/api/v1/tracks/{id}/reaction", "204", 2},
		{http.MethodPost, "/api/v1/tracks/{id}/reaction", "201", 1},
		{http.MethodGet, "unknown", "404", 1},
		{http.MethodGet, "/fail", "500", 1},
		{http.MethodGet, "/ok", "200", 1},
		{http.MethodGet, "/empty", "200", 1},
		{http.MethodGet, "/double-header", "500", 1},
	}
	for _, tc := range counterCases {
		got := testutil.ToFloat64(
			metrics.httpRequestsTotal.WithLabelValues(tc.method, tc.route, tc.status),
		)
		if got != tc.want {
			t.Errorf(
				"http_requests_total{method=%q,route=%q,status=%q} = %v, want %v",
				tc.method,
				tc.route,
				tc.status,
				got,
				tc.want,
			)
		}
	}

	if got := testutil.CollectAndCount(metrics.httpRequestsTotal); got != len(counterCases) {
		t.Fatalf("http_requests_total label sets = %d, want %d", got, len(counterCases))
	}
	if got := testutil.CollectAndCount(metrics.httpRequestDuration); got != len(counterCases) {
		t.Fatalf("http_request_duration_seconds label sets = %d, want %d", got, len(counterCases))
	}
	if got := testutil.ToFloat64(metrics.httpRequestsInFlight); got != 0 {
		t.Fatalf("http_requests_in_flight after requests = %v, want 0", got)
	}

	body := scrapeMetrics(t, metrics).Body.String()
	for _, raw := range []string{"track-one", "track-two", "track-three", "secret-404"} {
		if strings.Contains(body, raw) {
			t.Errorf("metrics exposition leaks raw request value %q", raw)
		}
	}

	assertExpositionValue(
		t,
		body,
		`http_requests_total{method="GET",route="/api/v1/tracks/{id}/reaction",status="204"}`,
		2,
	)
	assertExpositionValue(
		t,
		body,
		`http_requests_total{method="GET",route="unknown",status="404"}`,
		1,
	)
	assertExpositionValue(
		t,
		body,
		`http_request_duration_seconds_count{method="GET",route="/api/v1/tracks/{id}/reaction"}`,
		2,
	)
	assertExpositionValue(
		t,
		body,
		`http_request_duration_seconds_count{method="GET",route="unknown"}`,
		1,
	)

	sum := expositionValue(
		t,
		body,
		`http_request_duration_seconds_sum{method="GET",route="/api/v1/tracks/{id}/reaction"}`,
	)
	if sum <= 0 {
		t.Fatalf("http_request_duration_seconds_sum = %v, want > 0", sum)
	}

	bounds := histogramBucketBounds(
		t,
		body,
		http.MethodGet,
		"/api/v1/tracks/{id}/reaction",
	)
	if !reflect.DeepEqual(bounds, prometheus.DefBuckets) {
		t.Fatalf("histogram bucket bounds = %v, want %v", bounds, prometheus.DefBuckets)
	}
}

func TestHTTPMiddlewareWithoutChiContextUsesUnknownRoute(t *testing.T) {
	metrics := New(nil)
	handler := metrics.HTTPMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(
		rec,
		httptest.NewRequest(http.MethodGet, "/plain/secret-id?token=abc", nil),
	)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}

	got := testutil.ToFloat64(
		metrics.httpRequestsTotal.WithLabelValues(http.MethodGet, "unknown", "204"),
	)
	if got != 1 {
		t.Fatalf("http_requests_total for unknown route = %v, want 1", got)
	}
	if got := testutil.CollectAndCount(metrics.httpRequestsTotal); got != 1 {
		t.Fatalf("http_requests_total label sets = %d, want 1", got)
	}

	body := scrapeMetrics(t, metrics).Body.String()
	for _, raw := range []string{"secret-id", "token=abc"} {
		if strings.Contains(body, raw) {
			t.Errorf("metrics exposition leaks raw request value %q", raw)
		}
	}
}

func TestHTTPMiddlewareTracksInFlightRequests(t *testing.T) {
	metrics := New(nil)
	started := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseHandler := func() {
		releaseOnce.Do(func() {
			close(release)
		})
	}
	defer releaseHandler()

	router := chi.NewRouter()
	router.Use(metrics.HTTPMiddleware)
	router.Get("/block", func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		<-release
		w.WriteHeader(http.StatusNoContent)
	})

	if got := testutil.ToFloat64(metrics.httpRequestsInFlight); got != 0 {
		t.Fatalf("http_requests_in_flight before request = %v, want 0", got)
	}

	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/block", nil))
		done <- rec
	}()

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("handler did not start")
	}

	if got := testutil.ToFloat64(metrics.httpRequestsInFlight); got != 1 {
		t.Fatalf("http_requests_in_flight during request = %v, want 1", got)
	}

	releaseHandler()

	select {
	case rec := <-done:
		if rec.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("request did not finish")
	}

	if got := testutil.ToFloat64(metrics.httpRequestsInFlight); got != 0 {
		t.Fatalf("http_requests_in_flight after request = %v, want 0", got)
	}
	if got := testutil.ToFloat64(
		metrics.httpRequestsTotal.WithLabelValues(http.MethodGet, "/block", "204"),
	); got != 1 {
		t.Fatalf("http_requests_total after request = %v, want 1", got)
	}
}

func TestRecordAuthAttempt(t *testing.T) {
	metrics := New(nil)

	if got := testutil.CollectAndCount(metrics.authAttemptsTotal); got != 0 {
		t.Fatalf("auth_attempts_total label sets before use = %d, want 0", got)
	}

	metrics.RecordAuthAttempt("login", "success")
	metrics.RecordAuthAttempt("login", "success")
	metrics.RecordAuthAttempt("login", "failure")
	metrics.RecordAuthAttempt("refresh", "failure")

	tests := []struct {
		action string
		result string
		want   float64
	}{
		{"login", "success", 2},
		{"login", "failure", 1},
		{"refresh", "failure", 1},
	}
	for _, tc := range tests {
		got := testutil.ToFloat64(metrics.authAttemptsTotal.WithLabelValues(tc.action, tc.result))
		if got != tc.want {
			t.Errorf(
				"auth_attempts_total{action=%q,result=%q} = %v, want %v",
				tc.action,
				tc.result,
				got,
				tc.want,
			)
		}
	}

	if got := testutil.CollectAndCount(metrics.authAttemptsTotal); got != len(tests) {
		t.Fatalf("auth_attempts_total label sets = %d, want %d", got, len(tests))
	}
}

func TestAddMusicEvents(t *testing.T) {
	metrics := New(nil)

	if got := testutil.CollectAndCount(metrics.musicEventsIngested); got != 0 {
		t.Fatalf("music_events_ingested_total label sets before use = %d, want 0", got)
	}

	metrics.AddMusicEvents("play", 3)
	metrics.AddMusicEvents("play", 2)
	metrics.AddMusicEvents("complete", 1)
	metrics.AddMusicEvents("play", 0)
	metrics.AddMusicEvents("play", -5)
	metrics.AddMusicEvents("ignored-zero", 0)
	metrics.AddMusicEvents("ignored-negative", -2)

	if got := testutil.ToFloat64(metrics.musicEventsIngested.WithLabelValues("play")); got != 5 {
		t.Errorf("music_events_ingested_total{event_type=%q} = %v, want 5", "play", got)
	}
	if got := testutil.ToFloat64(metrics.musicEventsIngested.WithLabelValues("complete")); got != 1 {
		t.Errorf("music_events_ingested_total{event_type=%q} = %v, want 1", "complete", got)
	}
	if got := testutil.CollectAndCount(metrics.musicEventsIngested); got != 2 {
		t.Fatalf("music_events_ingested_total label sets = %d, want 2", got)
	}
}

func TestHandlerServesAllRegisteredMetrics(t *testing.T) {
	stats := fakePoolStats{acquired: 2, idle: 3, total: 5, max: 10}
	metrics := newMetrics(func() poolStats {
		return stats
	})

	router := chi.NewRouter()
	router.Use(metrics.HTTPMiddleware)
	router.Get("/ping", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	router.ServeHTTP(
		httptest.NewRecorder(),
		httptest.NewRequest(http.MethodGet, "/ping", nil),
	)
	metrics.RecordAuthAttempt("login", "success")
	metrics.AddMusicEvents("play", 2)

	scrape := scrapeMetrics(t, metrics)
	if scrape.Code != http.StatusOK {
		t.Fatalf("GET /metrics status = %d, want %d", scrape.Code, http.StatusOK)
	}
	if contentType := scrape.Header().Get("Content-Type"); !strings.HasPrefix(contentType, "text/plain") {
		t.Fatalf("GET /metrics Content-Type = %q, want text/plain", contentType)
	}

	body := scrape.Body.String()
	required := []string{
		"# TYPE http_requests_total counter",
		"# TYPE http_request_duration_seconds histogram",
		"# TYPE http_requests_in_flight gauge",
		"# TYPE db_pool_conns gauge",
		"# TYPE auth_attempts_total counter",
		"# TYPE music_events_ingested_total counter",
		`http_requests_total{method="GET",route="/ping",status="200"} 1`,
		`http_request_duration_seconds_count{method="GET",route="/ping"} 1`,
		`http_requests_in_flight 0`,
		`db_pool_conns{state="acquired"} 2`,
		`db_pool_conns{state="idle"} 3`,
		`db_pool_conns{state="total"} 5`,
		`db_pool_conns{state="max"} 10`,
		`auth_attempts_total{action="login",result="success"} 1`,
		`music_events_ingested_total{event_type="play"} 2`,
		"go_goroutines",
	}
	for _, want := range required {
		if !strings.Contains(body, want) {
			t.Errorf("GET /metrics response missing %q", want)
		}
	}
	if runtime.GOOS == "linux" || runtime.GOOS == "windows" {
		if !strings.Contains(body, "process_") {
			t.Error("GET /metrics response missing process collector metrics")
		}
	}
}

func TestMetricsRegistryIsolation(t *testing.T) {
	first := New(nil)
	second := New(nil)
	if first.Registry == second.Registry {
		t.Fatal("separate Metrics instances share the same registry")
	}

	first.RecordAuthAttempt("login", "success")

	firstCount, err := testutil.GatherAndCount(first.Registry, "auth_attempts_total")
	if err != nil {
		t.Fatalf("GatherAndCount(first) error = %v", err)
	}
	if firstCount != 1 {
		t.Fatalf("first registry auth_attempts_total sample count = %d, want 1", firstCount)
	}

	secondCount, err := testutil.GatherAndCount(second.Registry, "auth_attempts_total")
	if err != nil {
		t.Fatalf("GatherAndCount(second) error = %v", err)
	}
	if secondCount != 0 {
		t.Fatalf("second registry auth_attempts_total sample count = %d, want 0", secondCount)
	}

	firstBody := scrapeMetrics(t, first).Body.String()
	if !strings.Contains(firstBody, `auth_attempts_total{action="login",result="success"} 1`) {
		t.Error("first /metrics response missing auth_attempts_total sample")
	}

	secondBody := scrapeMetrics(t, second).Body.String()
	if strings.Contains(secondBody, "auth_attempts_total") {
		t.Error("second /metrics response unexpectedly contains auth_attempts_total")
	}
}

func scrapeMetrics(t *testing.T, metrics *Metrics) *httptest.ResponseRecorder {
	t.Helper()

	mux := http.NewServeMux()
	mux.Handle("/metrics", metrics.Handler())

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	return rec
}

func assertExpositionValue(t *testing.T, body, series string, want float64) {
	t.Helper()
	if got := expositionValue(t, body, series); got != want {
		t.Fatalf("%s = %v, want %v", series, got, want)
	}
}

func expositionValue(t *testing.T, body, series string) float64 {
	t.Helper()

	prefix := series + " "
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, prefix) {
			continue
		}

		raw := strings.TrimSpace(strings.TrimPrefix(line, prefix))
		value, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			t.Fatalf("parse value for %s: %v", series, err)
		}
		return value
	}

	t.Fatalf("series %s not found in metrics exposition", series)
	return 0
}

func histogramBucketBounds(t *testing.T, body, method, route string) []float64 {
	t.Helper()

	methodLabel := fmt.Sprintf(`method=%q`, method)
	routeLabel := fmt.Sprintf(`route=%q`, route)
	var bounds []float64

	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "http_request_duration_seconds_bucket{") {
			continue
		}
		if !strings.Contains(line, methodLabel) || !strings.Contains(line, routeLabel) {
			continue
		}

		le := expositionLabelValue(t, line, "le")
		if le == "+Inf" {
			continue
		}

		bound, err := strconv.ParseFloat(le, 64)
		if err != nil {
			t.Fatalf("parse histogram le=%q: %v", le, err)
		}
		bounds = append(bounds, bound)
	}

	return bounds
}

func expositionLabelValue(t *testing.T, line, name string) string {
	t.Helper()

	marker := name + `="`
	start := strings.Index(line, marker)
	if start < 0 {
		t.Fatalf("label %q not found in line %q", name, line)
	}
	start += len(marker)

	end := strings.IndexByte(line[start:], '"')
	if end < 0 {
		t.Fatalf("label %q is not terminated in line %q", name, line)
	}
	return line[start : start+end]
}
