package httpapi

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAuthRateLimitPerClientAndRetryAfter(t *testing.T) {
	limiter := newIPRateLimiter(60, 2)
	a := &api{logger: slog.Default(), authLimiter: limiter}
	handler := a.authRateLimit(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	request := func(remote string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
		req.RemoteAddr = remote
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	if rec := request("203.0.113.10:1234"); rec.Code != http.StatusNoContent {
		t.Fatalf("first request status = %d, want 204", rec.Code)
	}
	if rec := request("203.0.113.10:1234"); rec.Code != http.StatusNoContent {
		t.Fatalf("second request status = %d, want 204", rec.Code)
	}
	third := request("203.0.113.10:1234")
	if third.Code != http.StatusTooManyRequests {
		t.Fatalf("third request status = %d, want 429", third.Code)
	}
	if third.Header().Get("Retry-After") == "" {
		t.Fatal("rate-limited response is missing Retry-After")
	}

	// A different client has an independent bucket.
	if rec := request("203.0.113.11:4321"); rec.Code != http.StatusNoContent {
		t.Fatalf("different client status = %d, want 204", rec.Code)
	}
}

func TestClientAddressHonorsForwardedIPOnlyFromLoopback(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	req.Header.Set("X-Real-IP", "198.51.100.7")
	if got := clientAddress(req); got != "198.51.100.7" {
		t.Fatalf("clientAddress(loopback + X-Real-IP) = %q, want 198.51.100.7", got)
	}

	req.RemoteAddr = "203.0.113.20:12345"
	if got := clientAddress(req); got != "203.0.113.20" {
		t.Fatalf("clientAddress(non-loopback) = %q, want 203.0.113.20", got)
	}
}
