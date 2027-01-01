package recommendation

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"music-player-backend/internal/domain"
)

func TestDeezerClientEndpointsAndMapping(t *testing.T) {
	var requestCount atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestCount.Add(1)
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", r.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/search/artist":
			if r.URL.Query().Get("q") != "Nobody" && r.URL.Query().Get("q") != "Rick Astley" {
				t.Errorf("unexpected search q = %q", r.URL.Query().Get("q"))
			}
			if r.URL.Query().Get("q") == "Nobody" {
				_, _ = io.WriteString(w, `{"data":[]}`)
				return
			}
			_, _ = io.WriteString(w, `{"data":[`+
				`{"id":999,"name":"Rick Astley Tribute"},`+
				`{"id":101,"name":"Rick Astley"},`+
				`{"id":0,"name":"bad"}]}`)
		case "/artist/101/related":
			if r.URL.Query().Get("limit") != "10" {
				t.Errorf("related limit = %q, want 10", r.URL.Query().Get("limit"))
			}
			_, _ = io.WriteString(w, `{"data":[`+
				`{"id":201,"name":"Artist Two"},`+
				`{"id":0,"name":"bad"},`+
				`{"id":202,"name":"  "},`+
				`{"id":203,"name":"Artist Three"}]}`)
		case "/artist/101/top":
			if r.URL.Query().Get("limit") != "3" {
				t.Errorf("top limit = %q, want 3", r.URL.Query().Get("limit"))
			}
			_, _ = io.WriteString(w, `{"data":[`+
				`{"id":500,"title":"Top Song","duration":212,"artist":{"id":101,"name":"Rick Astley"},`+
				`"album":{"cover_big":"https://img.test/big.jpg","cover_medium":"https://img.test/med.jpg"}},`+
				`{"id":0,"title":"bad","duration":10,"artist":{"name":"Bad"}},`+
				`{"id":501,"title":"Second Song","duration":180,"artist":{"id":101,"name":"Rick Astley"},`+
				`"album":{"cover_small":"https://img.test/small.jpg"}}]}`)
		case "/chart/0/tracks":
			_, _ = io.WriteString(w, `{"data":[`+
				`{"id":600,"title":"Chart Song","duration":199,"artist":{"id":1,"name":"Chart Artist"},`+
				`"album":{"cover_medium":"https://img.test/chart.jpg"}}]}`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
			http.NotFound(w, r)
		}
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
	ctx := context.Background()

	artist, err := client.SearchArtist(ctx, "Rick Astley")
	if err != nil {
		t.Fatalf("SearchArtist() error = %v", err)
	}
	if artist.ID != 101 || artist.Name != "Rick Astley" {
		t.Errorf("SearchArtist() = %+v, want exact-name id 101", artist)
	}

	related, err := client.RelatedArtists(ctx, 101)
	if err != nil {
		t.Fatalf("RelatedArtists() error = %v", err)
	}
	if len(related) != 2 || related[0].ID != 201 || related[1].ID != 203 {
		t.Errorf("RelatedArtists() = %+v, want 201/203", related)
	}

	top, err := client.ArtistTopTracks(ctx, 101, 3)
	if err != nil {
		t.Fatalf("ArtistTopTracks() error = %v", err)
	}
	if len(top) != 2 ||
		top[0].ID != 500 ||
		top[0].Title != "Top Song" ||
		top[0].DurationSec != 212 ||
		top[0].ArtistName != "Rick Astley" ||
		top[0].CoverURL != "https://img.test/big.jpg" ||
		top[1].ID != 501 ||
		top[1].CoverURL != "https://img.test/small.jpg" {
		t.Errorf("ArtistTopTracks() = %+v", top)
	}

	chart, err := client.ChartTracks(ctx)
	if err != nil {
		t.Fatalf("ChartTracks() error = %v", err)
	}
	if len(chart) != 1 ||
		chart[0].ExternalID != "600" ||
		chart[0].Artist != "Chart Artist" ||
		chart[0].Title != "Chart Song" ||
		chart[0].DurationSec != 199 ||
		chart[0].CoverURL != "https://img.test/chart.jpg" {
		t.Errorf("ChartTracks() = %+v", chart)
	}

	if _, err := client.SearchArtist(ctx, "Nobody"); !errors.Is(err, ErrDeezerNotFound) {
		t.Errorf("SearchArtist(none) error = %v, want ErrDeezerNotFound", err)
	}
	if _, err := client.RelatedArtists(ctx, 0); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("RelatedArtists(0) error = %v, want ErrValidation", err)
	}
	if _, err := client.ArtistTopTracks(ctx, -1, 5); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("ArtistTopTracks(-1) error = %v, want ErrValidation", err)
	}

	if got := metrics.countExternal("deezer", "200"); got != 5 {
		t.Errorf("deezer 200 metric calls = %d, want 5", got)
	}
	if got := requestCount.Load(); got != 5 {
		t.Errorf("server request count = %d, want 5 (validation errors must not send)", got)
	}
}

func TestDeezerClientErrorsAreSanitizedAndMetriced(t *testing.T) {
	t.Run("http 503", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, `{"leak":"http://leak.example/token=secret"}`)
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
		_, err = client.ChartTracks(context.Background())
		if err == nil {
			t.Fatal("ChartTracks() error = nil, want status error")
		}
		if !strings.Contains(err.Error(), "status 503") {
			t.Errorf("error = %q, want status 503", err)
		}
		for _, forbidden := range []string{server.URL, "http://", "secret", "leak.example"} {
			if strings.Contains(err.Error(), forbidden) {
				t.Errorf("error leaks %q: %v", forbidden, err)
			}
		}
		if got := metrics.countExternal("deezer", "503"); got != 1 {
			t.Errorf("external 503 metric calls = %d, want 1", got)
		}
	})

	t.Run("api error envelope", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"error":{"code":4,"message":"quota token=secret http://leak.example"}}`)
		}))
		defer server.Close()
		client, err := NewDeezerClient(DeezerClientConfig{
			BaseURL:     server.URL,
			MinInterval: time.Millisecond,
		})
		if err != nil {
			t.Fatalf("NewDeezerClient() error = %v", err)
		}
		_, err = client.ChartTracks(context.Background())
		if err == nil || !strings.Contains(err.Error(), "code 4") {
			t.Fatalf("ChartTracks() error = %v, want API code 4", err)
		}
		for _, forbidden := range []string{"secret", "http://", "leak.example"} {
			if strings.Contains(err.Error(), forbidden) {
				t.Errorf("error leaks %q: %v", forbidden, err)
			}
		}
	})

	t.Run("timeout", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			time.Sleep(150 * time.Millisecond)
			_, _ = io.WriteString(w, `{"data":[]}`)
		}))
		defer server.Close()
		metrics := &recordingMetrics{}
		client, err := NewDeezerClient(DeezerClientConfig{
			BaseURL:     server.URL,
			Timeout:     20 * time.Millisecond,
			MinInterval: time.Millisecond,
			Metrics:     metrics,
		})
		if err != nil {
			t.Fatalf("NewDeezerClient() error = %v", err)
		}
		started := time.Now()
		_, err = client.ChartTracks(context.Background())
		if err == nil {
			t.Fatal("ChartTracks() error = nil, want timeout error")
		}
		if elapsed := time.Since(started); elapsed > time.Second {
			t.Errorf("timeout took %s, want well below 1s", elapsed)
		}
		if strings.Contains(err.Error(), server.URL) || strings.Contains(err.Error(), "http://") {
			t.Errorf("timeout error leaks URL: %v", err)
		}
		if got := metrics.countExternal("deezer", "error"); got != 1 {
			t.Errorf("external error metric calls = %d, want 1", got)
		}
	})
}

func TestDeezerClientUsesConfiguredProxy(t *testing.T) {
	var proxyRequests atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyRequests.Add(1)
		if r.URL.Host != "api.deezer.invalid" {
			t.Errorf("proxied request host = %q, want api.deezer.invalid", r.URL.Host)
		}
		if r.URL.Path != "/chart/0/tracks" {
			t.Errorf("proxied path = %q, want /chart/0/tracks", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"data":[`+
			`{"id":700,"title":"Via Proxy","duration":123,"artist":{"name":"Proxy Artist"},`+
			`"album":{"cover_medium":"https://img.test/proxy.jpg"}}]}`)
	}))
	defer proxy.Close()

	client, err := NewDeezerClient(DeezerClientConfig{
		BaseURL:     "http://api.deezer.invalid",
		ProxyURL:    proxy.URL,
		MinInterval: time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewDeezerClient(proxy) error = %v", err)
	}
	transport, ok := client.client.Transport.(*http.Transport)
	if !ok || transport.Proxy == nil {
		t.Fatal("client transport does not have Proxy configured via *http.Transport")
	}
	tracks, err := client.ChartTracks(context.Background())
	if err != nil {
		t.Fatalf("ChartTracks(via proxy) error = %v", err)
	}
	if len(tracks) != 1 || tracks[0].ExternalID != "700" || tracks[0].Title != "Via Proxy" {
		t.Errorf("ChartTracks(via proxy) = %+v", tracks)
	}
	if proxyRequests.Load() != 1 {
		t.Errorf("proxy requests = %d, want 1", proxyRequests.Load())
	}
}

func TestDeezerClientConfigValidation(t *testing.T) {
	tests := []struct {
		name string
		cfg  DeezerClientConfig
	}{
		{name: "bad base scheme", cfg: DeezerClientConfig{BaseURL: "ftp://api.deezer.com"}},
		{name: "base without host", cfg: DeezerClientConfig{BaseURL: "http://"}},
		{name: "bad proxy scheme", cfg: DeezerClientConfig{ProxyURL: "socks5://127.0.0.1:1080"}},
		{name: "bad proxy host", cfg: DeezerClientConfig{ProxyURL: "http://"}},
		{name: "malformed proxy", cfg: DeezerClientConfig{ProxyURL: "http://[::1"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewDeezerClient(tc.cfg); err == nil {
				t.Fatal("NewDeezerClient() error = nil, want validation error")
			}
		})
	}
}

func TestDeezerClientRateLimitsAndSerializesRequests(t *testing.T) {
	var (
		requests    atomic.Int32
		concurrent  atomic.Int32
		maxObserved atomic.Int32
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		current := concurrent.Add(1)
		for {
			observed := maxObserved.Load()
			if current <= observed || maxObserved.CompareAndSwap(observed, current) {
				break
			}
		}
		time.Sleep(3 * time.Millisecond)
		concurrent.Add(-1)
		_, _ = io.WriteString(w, `{"data":[]}`)
	}))
	defer server.Close()

	interval := 25 * time.Millisecond
	client, err := NewDeezerClient(DeezerClientConfig{
		BaseURL:     server.URL,
		MinInterval: interval,
		Timeout:     2 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewDeezerClient() error = %v", err)
	}

	started := time.Now()
	var wg sync.WaitGroup
	errs := make(chan error, 3)
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, callErr := client.ChartTracks(context.Background())
			errs <- callErr
		}()
	}
	wg.Wait()
	close(errs)
	elapsed := time.Since(started)
	for err := range errs {
		if err != nil {
			t.Fatalf("ChartTracks() error = %v", err)
		}
	}
	if got := requests.Load(); got != 3 {
		t.Errorf("requests = %d, want 3", got)
	}
	if got := maxObserved.Load(); got != 1 {
		t.Errorf("max concurrent requests = %d, want 1 (serialized)", got)
	}
	if elapsed < 2*interval-10*time.Millisecond {
		t.Errorf("elapsed = %s, want at least %s (rate limit)", elapsed, 2*interval-10*time.Millisecond)
	}
}
