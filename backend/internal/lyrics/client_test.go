package lyrics

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

type failingBody struct {
	err error
}

func (b failingBody) Read([]byte) (int, error) {
	return 0, b.err
}

func (b failingBody) Close() error {
	return nil
}

func mustNewClient(t *testing.T, opts ClientOptions) *Client {
	t.Helper()
	client, err := NewClient(opts)
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	return client
}

func TestNewClientDefaultsAndOptions(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://env-proxy.invalid:8888")
	t.Setenv("HTTPS_PROXY", "http://env-proxy.invalid:8888")

	client := mustNewClient(t, ClientOptions{})
	if got := client.baseURL.String(); got != "https://lrclib.net" {
		t.Fatalf("baseURL = %q, want https://lrclib.net", got)
	}
	if got := client.userAgent; got != "MusicPlayerBackend/1.0" {
		t.Fatalf("userAgent = %q, want MusicPlayerBackend/1.0", got)
	}
	if got := client.httpClient.Timeout; got != 10*time.Second {
		t.Fatalf("timeout = %s, want 10s", got)
	}
	transport, ok := client.httpClient.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("Transport type = %T, want *http.Transport", client.httpClient.Transport)
	}
	if transport.Proxy != nil {
		t.Fatal("empty proxy configuration must use a direct connection, not environment proxies")
	}

	t.Run("custom HTTP client is copied and timeout preserved", func(t *testing.T) {
		customTransport := roundTripFunc(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("not called")
		})
		custom := &http.Client{Transport: customTransport, Timeout: 3 * time.Second}
		client := mustNewClient(t, ClientOptions{
			BaseURL:    "https://lyrics.example.test/prefix/",
			HTTPClient: custom,
			UserAgent:  "CustomAgent/2.0",
		})
		if client.httpClient == custom {
			t.Fatal("client reused caller's *http.Client pointer, want a copy")
		}
		if custom.Timeout != 3*time.Second || client.httpClient.Timeout != 3*time.Second {
			t.Fatalf("timeouts = original:%s copy:%s, want both 3s", custom.Timeout, client.httpClient.Timeout)
		}
		if _, ok := client.httpClient.Transport.(roundTripFunc); !ok {
			t.Fatalf("custom transport type = %T, want preserved roundTripFunc", client.httpClient.Transport)
		}
		if got := client.baseURL.Path; got != "/prefix/" {
			t.Fatalf("base path = %q, want /prefix/", got)
		}
		if got := client.userAgent; got != "CustomAgent/2.0" {
			t.Fatalf("userAgent = %q, want CustomAgent/2.0", got)
		}
	})

	t.Run("explicit timeout overrides client timeout", func(t *testing.T) {
		custom := &http.Client{Timeout: 3 * time.Second}
		client := mustNewClient(t, ClientOptions{HTTPClient: custom, Timeout: 250 * time.Millisecond})
		if client.httpClient.Timeout != 250*time.Millisecond {
			t.Fatalf("timeout = %s, want 250ms", client.httpClient.Timeout)
		}
		if custom.Timeout != 3*time.Second {
			t.Fatalf("caller client timeout mutated to %s", custom.Timeout)
		}
	})

	t.Run("custom client with nil timeout gets default timeout", func(t *testing.T) {
		client := mustNewClient(t, ClientOptions{HTTPClient: &http.Client{}})
		if client.httpClient.Timeout != 10*time.Second {
			t.Fatalf("timeout = %s, want 10s", client.httpClient.Timeout)
		}
	})

	t.Run("http and https proxies are accepted", func(t *testing.T) {
		for _, raw := range []string{
			"http://proxy.example:8888",
			"https://user:secret@proxy.example:9443",
		} {
			client := mustNewClient(t, ClientOptions{ProxyURL: raw})
			tr, ok := client.httpClient.Transport.(*http.Transport)
			if !ok {
				t.Fatalf("Transport type = %T, want *http.Transport", client.httpClient.Transport)
			}
			if tr.Proxy == nil {
				t.Fatalf("proxy %q: Proxy is nil", raw)
			}
			req := httptest.NewRequest(http.MethodGet, "https://lrclib.net/api/get", nil)
			gotProxy, err := tr.Proxy(req)
			if err != nil {
				t.Fatalf("proxy func error = %v", err)
			}
			wantProxy, _ := url.Parse(raw)
			if gotProxy.String() != wantProxy.String() {
				t.Fatalf("proxy = %s, want %s", gotProxy, wantProxy)
			}
		}
	})

	t.Run("custom transport plus proxy is rejected only when transport is not HTTP", func(t *testing.T) {
		custom := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("not called")
		})}
		if _, err := NewClient(ClientOptions{
			HTTPClient: custom,
			ProxyURL:   "http://proxy.example:8888",
		}); err == nil {
			t.Fatal("NewClient(custom transport + proxy) error = nil, want error")
		}

		httpTransport := &http.Transport{}
		client, err := NewClient(ClientOptions{
			HTTPClient: &http.Client{Transport: httpTransport},
			ProxyURL:   "http://proxy.example:8888",
		})
		if err != nil {
			t.Fatalf("NewClient(*http.Transport + proxy) error = %v", err)
		}
		tr := client.httpClient.Transport.(*http.Transport)
		if tr == httpTransport {
			t.Fatal("transport was mutated instead of cloned")
		}
		if httpTransport.Proxy != nil {
			t.Fatal("original transport was mutated")
		}
		if tr.Proxy == nil {
			t.Fatal("cloned transport Proxy is nil")
		}
	})
}

func TestNewClientRejectsInvalidBaseURLAndProxy(t *testing.T) {
	invalidBase := []string{
		"ftp://lrclib.net",
		"://bad",
		"https://",
		"http:///nohost",
		"not a url",
		"https://user:secret@/nohost",
	}
	for _, raw := range invalidBase {
		t.Run("base "+raw, func(t *testing.T) {
			_, err := NewClient(ClientOptions{BaseURL: raw})
			if err == nil {
				t.Fatalf("NewClient(BaseURL=%q) error = nil, want error", raw)
			}
			if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), raw) && strings.Contains(raw, "secret") {
				t.Fatalf("error leaked raw URL credentials: %v", err)
			}
		})
	}

	invalidProxy := []string{
		"socks5://user:secret@proxy.example:1080",
		"ftp://proxy.example:21",
		"://bad",
		"http://",
		"http:///nohost",
		"http://user:secret@:8888",
	}
	for _, raw := range invalidProxy {
		t.Run("proxy "+raw, func(t *testing.T) {
			_, err := NewClient(ClientOptions{ProxyURL: raw})
			if err == nil {
				t.Fatalf("NewClient(ProxyURL=%q) error = nil, want error", raw)
			}
			if strings.Contains(err.Error(), "secret") {
				t.Fatalf("error leaked proxy credentials: %v", err)
			}
		})
	}

	if _, err := NewClient(ClientOptions{Timeout: -time.Second}); err == nil {
		t.Fatal("NewClient(negative timeout) error = nil, want error")
	}
}

type capturedRequest struct {
	method    string
	path      string
	rawQuery  string
	query     url.Values
	userAgent string
	accept    string
	host      string
}

func TestClientFetchSuccessAndRequestEncoding(t *testing.T) {
	artist := "AC/DC & Символ + ? # = 100%"
	title := "Back In Black (Live) / 50%"
	const duration = 213

	var (
		mu       sync.Mutex
		captured capturedRequest
		count    int
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		count++
		captured = capturedRequest{
			method:    r.Method,
			path:      r.URL.EscapedPath(),
			rawQuery:  r.URL.RawQuery,
			query:     r.URL.Query(),
			userAgent: r.Header.Get("User-Agent"),
			accept:    r.Header.Get("Accept"),
			host:      r.Host,
		}
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{
			"id": 123,
			"trackName": "ignored",
			"syncedLyrics": "[00:01.00] Back\n[00:02.00] Black",
			"plainLyrics": "Back\nBlack",
			"instrumental": false,
			"extra": {"unknown": true}
		}`)
	}))
	defer server.Close()

	metrics := &fakeMetrics{}
	client := mustNewClient(t, ClientOptions{
		BaseURL: server.URL + "/",
		Metrics: metrics,
	})

	result, err := client.Fetch(context.Background(), artist, title, duration)
	if err != nil {
		t.Fatalf("Fetch() error = %v", err)
	}
	want := FetchResult{
		SyncedLyrics: "[00:01.00] Back\n[00:02.00] Black",
		PlainLyrics:  "Back\nBlack",
		Instrumental: false,
	}
	if result != want {
		t.Fatalf("Fetch() = %+v, want %+v", result, want)
	}

	mu.Lock()
	gotCount := count
	got := captured
	mu.Unlock()
	if gotCount != 1 {
		t.Fatalf("server requests = %d, want 1", gotCount)
	}
	if got.method != http.MethodGet {
		t.Errorf("method = %q, want GET", got.method)
	}
	if got.path != "/api/get" {
		t.Errorf("path = %q, want /api/get", got.path)
	}
	if got.host != strings.TrimPrefix(server.URL, "http://") {
		t.Errorf("host = %q, unexpected", got.host)
	}
	if got.userAgent != DefaultUserAgent {
		t.Errorf("User-Agent = %q, want %q", got.userAgent, DefaultUserAgent)
	}
	if got.accept != "application/json" {
		t.Errorf("Accept = %q, want application/json", got.accept)
	}

	expectedQuery := url.Values{
		"artist_name": {artist},
		"track_name":  {title},
		"duration":    {"213"},
	}.Encode()
	if got.rawQuery != expectedQuery {
		t.Errorf("raw query = %q, want %q", got.rawQuery, expectedQuery)
	}
	if got.query.Get("artist_name") != artist || got.query.Get("track_name") != title || got.query.Get("duration") != "213" {
		t.Errorf("decoded query = %v", got.query)
	}
	if strings.Contains(got.rawQuery, " ") || strings.Contains(got.rawQuery, "#") {
		t.Errorf("raw query contains unescaped characters: %q", got.rawQuery)
	}

	assertMetricCalls(t, metrics.externalCalls(), metricCall{first: "lrclib", second: "success"})
	if calls := metrics.cacheCalls(); len(calls) != 0 {
		t.Fatalf("cache metric calls = %+v, want none", calls)
	}
}

func TestClientFetchLyricsVariants(t *testing.T) {
	tests := []struct {
		name string
		body string
		want FetchResult
	}{
		{
			name: "synced and plain",
			body: `{"syncedLyrics":"[00:01.00] line","plainLyrics":"line","instrumental":false}`,
			want: FetchResult{SyncedLyrics: "[00:01.00] line", PlainLyrics: "line"},
		},
		{
			name: "plain fallback with null synced",
			body: `{"syncedLyrics":null,"plainLyrics":"Plain fallback\nsecond","instrumental":false}`,
			want: FetchResult{PlainLyrics: "Plain fallback\nsecond"},
		},
		{
			name: "instrumental",
			body: `{"syncedLyrics":null,"plainLyrics":null,"instrumental":true}`,
			want: FetchResult{Instrumental: true},
		},
		{
			name: "absent fields default to empty",
			body: `{}`,
			want: FetchResult{},
		},
		{
			name: "unicode and whitespace preserved",
			body: `{"syncedLyrics":"[00:01.00] Привет\n","plainLyrics":"\n","instrumental":false}`,
			want: FetchResult{SyncedLyrics: "[00:01.00] Привет\n", PlainLyrics: "\n"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()

			metrics := &fakeMetrics{}
			client := mustNewClient(t, ClientOptions{BaseURL: server.URL, Metrics: metrics})
			got, err := client.Fetch(context.Background(), "Artist", "Title", 180)
			if err != nil {
				t.Fatalf("Fetch() error = %v", err)
			}
			if got != tc.want {
				t.Fatalf("Fetch() = %+v, want %+v", got, tc.want)
			}
			assertMetricCalls(t, metrics.externalCalls(), metricCall{first: "lrclib", second: "success"})
		})
	}
}

func TestClientFetchNotFound(t *testing.T) {
	var (
		mu    sync.Mutex
		count int
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		count++
		mu.Unlock()
		if r.URL.Query().Get("artist_name") != "Artist" {
			t.Errorf("artist_name = %q", r.URL.Query().Get("artist_name"))
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `not-json {"instrumental":true}`)
	}))
	defer server.Close()

	metrics := &fakeMetrics{}
	client := mustNewClient(t, ClientOptions{BaseURL: server.URL, Metrics: metrics})
	result, err := client.Fetch(context.Background(), "Artist", "Title", 180)
	if err != nil {
		t.Fatalf("Fetch() error = %v", err)
	}
	want := FetchResult{NotFound: true}
	if result != want {
		t.Fatalf("Fetch() = %+v, want %+v", result, want)
	}
	assertMetricCalls(t, metrics.externalCalls(), metricCall{first: "lrclib", second: "not_found"})
}

func TestClientFetchHTTPErrorStatuses(t *testing.T) {
	statuses := []int{
		http.StatusBadRequest,
		http.StatusUnauthorized,
		http.StatusForbidden,
		http.StatusMethodNotAllowed,
		http.StatusTooManyRequests,
		http.StatusInternalServerError,
		http.StatusBadGateway,
		http.StatusServiceUnavailable,
		http.StatusGatewayTimeout,
	}
	for _, status := range statuses {
		t.Run(fmt.Sprintf("status %d", status), func(t *testing.T) {
			const secretBody = "secret-response-body-that-must-not-leak"
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(status)
				_, _ = io.WriteString(w, secretBody)
			}))
			defer server.Close()

			metrics := &fakeMetrics{}
			client := mustNewClient(t, ClientOptions{BaseURL: server.URL, Metrics: metrics})
			result, err := client.Fetch(context.Background(), "Secret Artist", "Secret Title", 180)
			if err == nil {
				t.Fatal("Fetch() error = nil, want status error")
			}
			if result != (FetchResult{}) {
				t.Fatalf("Fetch() result = %+v, want zero", result)
			}
			if !strings.Contains(err.Error(), fmt.Sprintf("HTTP status %d", status)) {
				t.Fatalf("error = %v, want HTTP status %d", err, status)
			}
			for _, forbidden := range []string{secretBody, "Secret Artist", "Secret Title", server.URL, "artist_name"} {
				if strings.Contains(err.Error(), forbidden) {
					t.Fatalf("error %q leaked %q", err, forbidden)
				}
			}
			assertMetricCalls(t, metrics.externalCalls(), metricCall{first: "lrclib", second: "error"})
		})
	}
}

func TestClientFetchInvalidJSONResponses(t *testing.T) {
	bodies := []struct {
		name string
		body string
	}{
		{name: "empty", body: ""},
		{name: "whitespace", body: " \n\t "},
		{name: "null", body: "null"},
		{name: "array", body: "[]"},
		{name: "truncated", body: `{"syncedLyrics":`},
		{name: "plain text", body: "not-json"},
		{name: "wrong instrumental type", body: `{"instrumental":"yes"}`},
		{name: "wrong synced type", body: `{"syncedLyrics":123}`},
		{name: "wrong plain type", body: `{"plainLyrics":{"x":1}}`},
		{name: "trailing garbage", body: `{"syncedLyrics":"ok"} trailing`},
	}

	for _, tc := range bodies {
		t.Run(tc.name, func(t *testing.T) {
			const marker = "secret-json-marker"
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, tc.body+marker)
			}))
			defer server.Close()

			metrics := &fakeMetrics{}
			client := mustNewClient(t, ClientOptions{BaseURL: server.URL, Metrics: metrics})
			result, err := client.Fetch(context.Background(), "Secret Artist", "Secret Title", 180)
			if err == nil {
				t.Fatal("Fetch() error = nil, want invalid JSON error")
			}
			if result != (FetchResult{}) {
				t.Fatalf("Fetch() result = %+v, want zero", result)
			}
			for _, forbidden := range []string{marker, "Secret Artist", "Secret Title", server.URL, "artist_name"} {
				if strings.Contains(err.Error(), forbidden) {
					t.Fatalf("error %q leaked %q", err, forbidden)
				}
			}
			assertMetricCalls(t, metrics.externalCalls(), metricCall{first: "lrclib", second: "error"})
		})
	}

	t.Run("oversized body", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"plainLyrics":"`+strings.Repeat("a", maxLRCLIBResponseBytes+1)+`"}`)
		}))
		defer server.Close()

		metrics := &fakeMetrics{}
		client := mustNewClient(t, ClientOptions{BaseURL: server.URL, Metrics: metrics})
		if _, err := client.Fetch(context.Background(), "Artist", "Title", 180); err == nil {
			t.Fatal("Fetch(oversized) error = nil, want error")
		}
		assertMetricCalls(t, metrics.externalCalls(), metricCall{first: "lrclib", second: "error"})
	})

	t.Run("body read error", func(t *testing.T) {
		custom := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       failingBody{err: errors.New("secret body read detail")},
				Request:    r,
			}, nil
		})}
		metrics := &fakeMetrics{}
		client := mustNewClient(t, ClientOptions{HTTPClient: custom, Metrics: metrics})
		_, err := client.Fetch(context.Background(), "Artist", "Title", 180)
		if err == nil {
			t.Fatal("Fetch(body read error) error = nil, want error")
		}
		if strings.Contains(err.Error(), "secret") {
			t.Fatalf("error leaked read detail: %v", err)
		}
		assertMetricCalls(t, metrics.externalCalls(), metricCall{first: "lrclib", second: "error"})
	})
}

func TestClientFetchTransportErrorSanitization(t *testing.T) {
	t.Run("connection refused", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		baseURL := server.URL
		server.Close()

		metrics := &fakeMetrics{}
		client := mustNewClient(t, ClientOptions{BaseURL: baseURL, Metrics: metrics, Timeout: time.Second})
		result, err := client.Fetch(context.Background(), "Secret Artist", "Secret Title", 180)
		if err == nil {
			t.Fatal("Fetch() error = nil, want network error")
		}
		if result != (FetchResult{}) {
			t.Fatalf("Fetch() result = %+v, want zero", result)
		}
		for _, forbidden := range []string{
			baseURL, "127.0.0.1", "http://", "https://", "?", "artist_name",
			"Secret Artist", "Secret Title", "dial tcp",
		} {
			if strings.Contains(err.Error(), forbidden) {
				t.Fatalf("error %q leaked %q", err, forbidden)
			}
		}
		assertMetricCalls(t, metrics.externalCalls(), metricCall{first: "lrclib", second: "error"})
	})

	t.Run("url error containing credentials and query", func(t *testing.T) {
		custom := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return nil, &url.Error{
				Op:  "Get",
				URL: "https://lrclib.net/api/get?artist_name=Secret+Artist&track_name=Secret+Title",
				Err: errors.New("proxyconnect tcp: http://user:secretpass@proxy.local:8888 failed"),
			}
		})}
		metrics := &fakeMetrics{}
		client := mustNewClient(t, ClientOptions{HTTPClient: custom, Metrics: metrics})
		result, err := client.Fetch(context.Background(), "Secret Artist", "Secret Title", 180)
		if err == nil {
			t.Fatal("Fetch() error = nil, want transport error")
		}
		if result != (FetchResult{}) {
			t.Fatalf("Fetch() result = %+v, want zero", result)
		}
		if got, want := err.Error(), "lrclib request failed: network or transport error"; got != want {
			t.Fatalf("error = %q, want %q", got, want)
		}
		for _, forbidden := range []string{
			"Secret", "secretpass", "proxy.local", "lrclib.net", "artist_name", "http://", "https://",
		} {
			if strings.Contains(err.Error(), forbidden) {
				t.Fatalf("error %q leaked %q", err, forbidden)
			}
		}
		assertMetricCalls(t, metrics.externalCalls(), metricCall{first: "lrclib", second: "error"})
	})

	t.Run("custom round trip with net timeout", func(t *testing.T) {
		custom := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return nil, &net.OpError{Op: "dial", Net: "tcp", Err: timeoutError{}}
		})}
		metrics := &fakeMetrics{}
		client := mustNewClient(t, ClientOptions{HTTPClient: custom, Metrics: metrics})
		_, err := client.Fetch(context.Background(), "Artist", "Title", 180)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("error = %v, want DeadlineExceeded", err)
		}
		if strings.Contains(err.Error(), "dial tcp") || strings.Contains(err.Error(), "proxy") {
			t.Fatalf("error leaked transport details: %v", err)
		}
		assertMetricCalls(t, metrics.externalCalls(), metricCall{first: "lrclib", second: "error"})
	})
}

type timeoutError struct{}

func (timeoutError) Error() string   { return "i/o timeout secret host:1234" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }

func TestClientFetchTimeout(t *testing.T) {
	newBlockingServer := func(t *testing.T) *httptest.Server {
		t.Helper()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
			w.WriteHeader(http.StatusOK)
		}))
		t.Cleanup(server.Close)
		return server
	}

	t.Run("client timeout", func(t *testing.T) {
		server := newBlockingServer(t)
		metrics := &fakeMetrics{}
		client := mustNewClient(t, ClientOptions{
			BaseURL: server.URL,
			Metrics: metrics,
			Timeout: 30 * time.Millisecond,
		})

		started := time.Now()
		result, err := client.Fetch(context.Background(), "Secret Artist", "Secret Title", 180)
		if elapsed := time.Since(started); elapsed > time.Second {
			t.Fatalf("Fetch() took %s, want timeout within 1s", elapsed)
		}
		if err == nil {
			t.Fatal("Fetch() error = nil, want timeout error")
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("error = %v, want DeadlineExceeded", err)
		}
		if result != (FetchResult{}) {
			t.Fatalf("Fetch() result = %+v, want zero", result)
		}
		for _, forbidden := range []string{server.URL, "127.0.0.1", "http://", "?", "Secret Artist", "Secret Title", "artist_name"} {
			if strings.Contains(err.Error(), forbidden) {
				t.Fatalf("error %q leaked %q", err, forbidden)
			}
		}
		assertMetricCalls(t, metrics.externalCalls(), metricCall{first: "lrclib", second: "error"})
	})

	t.Run("context deadline", func(t *testing.T) {
		server := newBlockingServer(t)
		metrics := &fakeMetrics{}
		client := mustNewClient(t, ClientOptions{
			BaseURL: server.URL,
			Metrics: metrics,
			Timeout: 5 * time.Second,
		})
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		defer cancel()

		_, err := client.Fetch(ctx, "Artist", "Title", 180)
		if err == nil {
			t.Fatal("Fetch() error = nil, want deadline error")
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("error = %v, want DeadlineExceeded", err)
		}
		if strings.Contains(err.Error(), server.URL) || strings.Contains(err.Error(), "artist_name") {
			t.Fatalf("error leaked request details: %v", err)
		}
		assertMetricCalls(t, metrics.externalCalls(), metricCall{first: "lrclib", second: "error"})
	})
}

func TestClientFetchProxyRouting(t *testing.T) {
	var (
		mu           sync.Mutex
		proxyCount   int
		proxyRequest string
		proxyHost    string
	)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		proxyCount++
		proxyRequest = r.URL.String()
		proxyHost = r.Host
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"syncedLyrics":"[00:01.00] via proxy","plainLyrics":"via proxy","instrumental":false}`)
	}))
	defer proxy.Close()

	metrics := &fakeMetrics{}
	client := mustNewClient(t, ClientOptions{
		BaseURL:  "http://lrclib.invalid",
		ProxyURL: proxy.URL,
		Metrics:  metrics,
		Timeout:  time.Second,
	})

	artist := "Artist Name"
	title := "Track Name"
	result, err := client.Fetch(context.Background(), artist, title, 180)
	if err != nil {
		t.Fatalf("Fetch() via proxy error = %v", err)
	}
	want := FetchResult{
		SyncedLyrics: "[00:01.00] via proxy",
		PlainLyrics:  "via proxy",
	}
	if result != want {
		t.Fatalf("Fetch() = %+v, want %+v", result, want)
	}

	mu.Lock()
	gotCount, gotRequest, gotHost := proxyCount, proxyRequest, proxyHost
	mu.Unlock()
	if gotCount != 1 {
		t.Fatalf("proxy requests = %d, want 1", gotCount)
	}
	if gotHost != "lrclib.invalid" {
		t.Fatalf("proxy request host = %q, want lrclib.invalid", gotHost)
	}
	parsedProxyURL, err := url.Parse(gotRequest)
	if err != nil {
		t.Fatalf("parse proxy request URL %q: %v", gotRequest, err)
	}
	if parsedProxyURL.Scheme != "http" || parsedProxyURL.Host != "lrclib.invalid" || parsedProxyURL.Path != "/api/get" {
		t.Fatalf("proxy request URL = %s, want http://lrclib.invalid/api/get?...", gotRequest)
	}
	query := parsedProxyURL.Query()
	if query.Get("artist_name") != artist || query.Get("track_name") != title || query.Get("duration") != "180" {
		t.Fatalf("proxy request query = %v", query)
	}
	assertMetricCalls(t, metrics.externalCalls(), metricCall{first: "lrclib", second: "success"})
}

func TestClientFetchCustomHTTPClient(t *testing.T) {
	var (
		mu       sync.Mutex
		captured *http.Request
	)
	custom := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		captured = r.Clone(r.Context())
		mu.Unlock()
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"plainLyrics":"custom client"}`)),
			Request:    r,
		}, nil
	})}

	client := mustNewClient(t, ClientOptions{
		BaseURL:    "https://lyrics.example.test/base/",
		HTTPClient: custom,
		UserAgent:  "TestAgent/1.0",
	})
	result, err := client.Fetch(context.Background(), "Artist", "Title", 180)
	if err != nil {
		t.Fatalf("Fetch() error = %v", err)
	}
	if result.PlainLyrics != "custom client" {
		t.Fatalf("result = %+v, want plain custom client", result)
	}

	mu.Lock()
	req := captured
	mu.Unlock()
	if req == nil {
		t.Fatal("custom transport was not called")
	}
	if req.URL.String() != "https://lyrics.example.test/base/api/get?artist_name=Artist&duration=180&track_name=Title" {
		t.Fatalf("request URL = %s", req.URL.String())
	}
	if req.Header.Get("User-Agent") != "TestAgent/1.0" {
		t.Fatalf("User-Agent = %q, want TestAgent/1.0", req.Header.Get("User-Agent"))
	}
}
