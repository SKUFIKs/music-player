package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"music-player-backend/internal/config"
	"music-player-backend/internal/storage/postgres"
)

const testTimeout = 3 * time.Second

func setTestEnv(t *testing.T, httpAddr, metricsAddr, databaseURL string) {
	t.Helper()
	t.Setenv("HTTP_ADDR", httpAddr)
	t.Setenv("METRICS_ADDR", metricsAddr)
	t.Setenv("DATABASE_URL", databaseURL)
	t.Setenv("JWT_SECRET", strings.Repeat("s", config.MinJWTSecretLength))
	t.Setenv("JWT_ACCESS_TTL", "15m")
	t.Setenv("JWT_REFRESH_TTL", "720h")
	t.Setenv("LOG_LEVEL", "error")
	t.Setenv("BOOTSTRAP_ADMIN_INVITE", "INV-BOOTSTRAP-E2E")
}

func reserveAddress(t *testing.T) string {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve TCP address: %v", err)
	}
	addr := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatalf("release reserved TCP address: %v", err)
	}
	return addr
}

func waitForTCP(t *testing.T, addr string) {
	t.Helper()

	deadline := time.Now().Add(testTimeout)
	for {
		conn, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("server at %s did not start listening: %v", addr, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitForClosedTCP(t *testing.T, addr string) {
	t.Helper()

	deadline := time.Now().Add(testTimeout)
	for {
		conn, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if err != nil {
			return
		}
		_ = conn.Close()
		if time.Now().After(deadline) {
			t.Fatalf("server at %s is still accepting connections", addr)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitForRun(t *testing.T, errCh <-chan error) error {
	t.Helper()

	select {
	case err := <-errCh:
		return err
	case <-time.After(testTimeout):
		t.Fatal("run did not finish before timeout")
		return nil
	}
}

func httpGet(t *testing.T, target string) (int, string) {
	t.Helper()

	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(target)
	if err != nil {
		t.Fatalf("GET %s: %v", target, err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			t.Errorf("close response body: %v", err)
		}
	}()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read GET %s body: %v", target, err)
	}
	return resp.StatusCode, string(body)
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func isolatedDatabaseURL(t *testing.T) string {
	t.Helper()

	baseURL := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL"))
	if baseURL == "" {
		t.Skip("TEST_DATABASE_URL is not set; skipping database integration test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	admin, err := postgres.OpenPool(ctx, baseURL)
	if err != nil {
		t.Fatalf("open admin PostgreSQL pool: %v", err)
	}

	schema := "api_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); err != nil {
		admin.Close()
		t.Fatalf("create isolated schema: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cleanupCancel()
		if _, err := admin.Exec(
			cleanupCtx,
			"DROP SCHEMA IF EXISTS "+pgx.Identifier{schema}.Sanitize()+" CASCADE",
		); err != nil {
			t.Logf("drop isolated schema %s: %v", schema, err)
		}
		admin.Close()
	})

	parsed, err := url.Parse(baseURL)
	if err != nil {
		t.Fatalf("parse TEST_DATABASE_URL: %v", err)
	}
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	return parsed.String()
}

func TestRunRejectsInvalidConfig(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	t.Setenv("JWT_SECRET", "")

	err := run(context.Background())
	if err == nil {
		t.Fatal("run() returned nil error")
	}
	for _, want := range []error{config.ErrDatabaseURLRequired, config.ErrJWTSecretRequired} {
		if !errors.Is(err, want) {
			t.Errorf("run() error %q does not wrap %q", err, want)
		}
	}
}

func TestServeServersStartsBothServersAndShutsDownOnCancel(t *testing.T) {
	apiAddr := reserveAddress(t)
	metricsAddr := reserveAddress(t)

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		errCh <- serveServers(
			ctx,
			discardLogger(),
			serverSpec{name: "api", server: &http.Server{Addr: apiAddr, Handler: http.NotFoundHandler()}},
			serverSpec{name: "metrics", server: &http.Server{Addr: metricsAddr, Handler: http.NotFoundHandler()}},
		)
	}()

	waitForTCP(t, apiAddr)
	waitForTCP(t, metricsAddr)

	cancel()
	if err := waitForRun(t, errCh); err != nil {
		t.Fatalf("serveServers() returned error after shutdown: %v", err)
	}

	waitForClosedTCP(t, apiAddr)
	waitForClosedTCP(t, metricsAddr)
}

func TestServeServersReturnsErrorAndStopsOtherServerWhenBindFails(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("occupy TCP address: %v", err)
	}
	defer func() {
		if err := occupied.Close(); err != nil {
			t.Errorf("close occupied listener: %v", err)
		}
	}()

	metricsAddr := reserveAddress(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- serveServers(
			ctx,
			discardLogger(),
			serverSpec{name: "api", server: &http.Server{Addr: occupied.Addr().String(), Handler: http.NotFoundHandler()}},
			serverSpec{name: "metrics", server: &http.Server{Addr: metricsAddr, Handler: http.NotFoundHandler()}},
		)
	}()

	runErr := waitForRun(t, errCh)
	if runErr == nil {
		t.Fatal("serveServers() returned nil error when HTTP server could not bind")
	}
	if !strings.Contains(runErr.Error(), "HTTP server failed") {
		t.Errorf("serveServers() error = %q, want HTTP server failure", runErr)
	}

	waitForClosedTCP(t, metricsAddr)
}

func TestRunStartsWithDatabaseAndShutsDown(t *testing.T) {
	databaseURL := isolatedDatabaseURL(t)
	apiAddr := reserveAddress(t)
	metricsAddr := reserveAddress(t)
	setTestEnv(t, apiAddr, metricsAddr, databaseURL)

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		errCh <- run(ctx)
	}()

	waitForTCP(t, apiAddr)
	waitForTCP(t, metricsAddr)

	if status, body := httpGet(t, "http://"+apiAddr+"/health/live"); status != http.StatusOK || !strings.Contains(body, `"status":"ok"`) {
		t.Fatalf("live health = %d %s, want 200 ok", status, body)
	}
	if status, body := httpGet(t, "http://"+apiAddr+"/health/ready"); status != http.StatusOK || !strings.Contains(body, `"status":"ok"`) {
		t.Fatalf("ready health = %d %s, want 200 ok", status, body)
	}

	status, body := httpGet(t, "http://"+metricsAddr+"/metrics")
	if status != http.StatusOK {
		t.Fatalf("metrics status = %d, want 200; body: %s", status, body)
	}
	for _, metric := range []string{"go_goroutines", "http_requests_in_flight", "db_pool_conns"} {
		if !strings.Contains(body, metric) {
			t.Errorf("metrics output does not contain %q", metric)
		}
	}

	cancel()
	if err := waitForRun(t, errCh); err != nil {
		t.Fatalf("run() returned error after shutdown: %v", err)
	}
	waitForClosedTCP(t, apiAddr)
	waitForClosedTCP(t, metricsAddr)

	var count int
	admin, err := postgres.OpenPool(context.Background(), databaseURL)
	if err != nil {
		t.Fatalf("reopen test database: %v", err)
	}
	defer admin.Close()
	if err := admin.QueryRow(context.Background(), "SELECT count(*) FROM invite_codes WHERE code = $1", "INV-BOOTSTRAP-E2E").Scan(&count); err != nil {
		t.Fatalf("query bootstrap invite: %v", err)
	}
	if count != 1 {
		t.Errorf("bootstrap invites = %d, want 1", count)
	}
}
