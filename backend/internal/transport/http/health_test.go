package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHealthLive(t *testing.T) {
	env := newTestEnv(t)

	req := httptest.NewRequest(http.MethodGet, "/health/live", nil)
	req.Header.Set("Authorization", "Bearer malformed")
	rec := env.serve(req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	assertJSONContentType(t, rec)
	if got := decodeBody[healthResponse](t, rec); got.Status != "ok" {
		t.Fatalf("status body = %q, want %q", got.Status, "ok")
	}

	if env.db.calls() != 0 {
		t.Fatalf("DB Ping called %d times, want 0", env.db.calls())
	}
	if env.tokens.callCount() != 0 {
		t.Fatalf("token parser called %d times, want 0", env.tokens.callCount())
	}

	records := env.metrics.requestRecords()
	if len(records) != 1 {
		t.Fatalf("metrics records = %d, want 1", len(records))
	}
	if records[0].route != "/health/live" || records[0].status != http.StatusOK {
		t.Fatalf("metrics record = %+v, want route /health/live and status 200", records[0])
	}
}

func TestHealthReadySuccess(t *testing.T) {
	env := newTestEnv(t)
	env.db.pingFn = func(ctx context.Context) error {
		deadline, ok := ctx.Deadline()
		if !ok {
			t.Error("Ping context has no deadline")
			return nil
		}
		remaining := time.Until(deadline)
		if remaining <= 0 || remaining > 1100*time.Millisecond {
			t.Errorf("Ping deadline remaining = %v, want approximately 1s", remaining)
		}
		return nil
	}

	rec := env.request(http.MethodGet, "/health/ready", "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	assertJSONContentType(t, rec)
	if got := decodeBody[healthResponse](t, rec); got.Status != "ok" {
		t.Fatalf("status body = %q, want %q", got.Status, "ok")
	}
	if env.db.calls() != 1 {
		t.Fatalf("DB Ping called %d times, want 1", env.db.calls())
	}
}

func TestHealthReadyPingFailure(t *testing.T) {
	env := newTestEnv(t)
	env.db.pingFn = func(context.Context) error {
		return errors.New("database is down")
	}

	rec := env.request(http.MethodGet, "/health/ready", "")

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusServiceUnavailable, rec.Body.String())
	}
	assertJSONContentType(t, rec)
	if got := decodeBody[healthResponse](t, rec); got.Status != "unavailable" {
		t.Fatalf("status body = %q, want %q", got.Status, "unavailable")
	}
	if got := rec.Body.String(); got != `{"status":"unavailable"}` {
		t.Fatalf("body = %q, want no internal error details", got)
	}
}

func TestHealthReadyTimeout(t *testing.T) {
	env := newTestEnv(t)
	env.db.pingFn = func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}

	start := time.Now()
	rec := env.request(http.MethodGet, "/health/ready", "")
	elapsed := time.Since(start)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusServiceUnavailable, rec.Body.String())
	}
	if got := decodeBody[healthResponse](t, rec); got.Status != "unavailable" {
		t.Fatalf("status body = %q, want %q", got.Status, "unavailable")
	}
	if elapsed < 900*time.Millisecond {
		t.Fatalf("readiness check returned after %v, want it to wait for the 1s timeout", elapsed)
	}
	if elapsed > 3*time.Second {
		t.Fatalf("readiness check took %v, want it bounded near 1s", elapsed)
	}
}

func TestHealthReadyRespectsRequestContextCancellation(t *testing.T) {
	env := newTestEnv(t)
	env.db.pingFn = func(ctx context.Context) error {
		if !errors.Is(ctx.Err(), context.Canceled) {
			t.Errorf("Ping context error = %v, want context.Canceled", ctx.Err())
		}
		return ctx.Err()
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest(http.MethodGet, "/health/ready", nil).WithContext(ctx)

	start := time.Now()
	rec := env.serve(req)
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("cancelled readiness check took %v, want immediate return", elapsed)
	}

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusServiceUnavailable, rec.Body.String())
	}
	if got := decodeBody[healthResponse](t, rec); got.Status != "unavailable" {
		t.Fatalf("status body = %q, want %q", got.Status, "unavailable")
	}
	if env.db.calls() != 1 {
		t.Fatalf("DB Ping called %d times, want 1", env.db.calls())
	}
}

func TestHealthReadyUnavailableWhenContextAlreadyCancelledEvenIfPingReturnsNil(t *testing.T) {
	env := newTestEnv(t)
	env.db.pingFn = func(context.Context) error {
		return nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest(http.MethodGet, "/health/ready", nil).WithContext(ctx)
	rec := env.serve(req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusServiceUnavailable, rec.Body.String())
	}
}

func TestHealthReadyWithoutDatabase(t *testing.T) {
	router := NewRouter(Dependencies{
		Logger:  newTestEnv(t).api.logger,
		Metrics: &fakeMetrics{},
	})

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health/ready", nil))

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusServiceUnavailable, rec.Body.String())
	}
	if got := decodeBody[healthResponse](t, rec); got.Status != "unavailable" {
		t.Fatalf("status body = %q, want %q", got.Status, "unavailable")
	}
}
