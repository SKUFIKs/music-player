package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
	"music-player-backend/internal/youtube"
)

type fakeYouTube struct {
	mu sync.Mutex

	searchFn func(context.Context, string) ([]youtube.Track, error)
	openFn   func(context.Context, string, string) (*youtube.StreamResponse, error)

	searchCalls []string
	openCalls   []struct {
		videoID string
		rangeH  string
	}
}

func (f *fakeYouTube) Search(ctx context.Context, query string) ([]youtube.Track, error) {
	f.mu.Lock()
	f.searchCalls = append(f.searchCalls, query)
	fn := f.searchFn
	f.mu.Unlock()
	if fn == nil {
		return []youtube.Track{}, nil
	}
	return fn(ctx, query)
}

func (f *fakeYouTube) OpenAudioStream(
	ctx context.Context,
	videoID string,
	rangeHeader string,
) (*youtube.StreamResponse, error) {
	f.mu.Lock()
	f.openCalls = append(f.openCalls, struct {
		videoID string
		rangeH  string
	}{videoID: videoID, rangeH: rangeHeader})
	fn := f.openFn
	f.mu.Unlock()
	if fn == nil {
		return nil, errors.New("open not configured")
	}
	return fn(ctx, videoID, rangeHeader)
}

func TestSearchRequiresAuthAndQuery(t *testing.T) {
	yt := &fakeYouTube{}
	env := newTestEnvWithClients(t, yt, nil)

	rec := env.request(http.MethodGet, "/api/v1/search?q=rick", "")
	assertAPIError(t, rec, http.StatusUnauthorized, "UNAUTHORIZED")
	if len(yt.searchCalls) != 0 {
		t.Fatalf("search called %d times without auth", len(yt.searchCalls))
	}

	rec = env.requestWithBearer(http.MethodGet, "/api/v1/search?q=%20%20", "", "Bearer token")
	assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")
}

func TestSearchRewritesCoverURLsToProxy(t *testing.T) {
	yt := &fakeYouTube{
		searchFn: func(context.Context, string) ([]youtube.Track, error) {
			return []youtube.Track{
				{
					VideoID:     "lYBUbBu4W08",
					Title:       "Never Gonna Give You Up",
					Artist:      "Rick Astley",
					DurationSec: 214,
					CoverURL:    "https://i.ytimg.com/vi/lYBUbBu4W08/hq.jpg",
				},
				{
					VideoID:     "dz000000001",
					Title:       "Deezer Cover",
					Artist:      "Artist",
					DurationSec: 100,
					CoverURL:    "https://cdn-images.dzcdn.net/images/cover/a.jpg",
				},
				{
					VideoID:     "other000001",
					Title:       "Other",
					Artist:      "Artist",
					DurationSec: 90,
					CoverURL:    "https://example.com/not-allowed.jpg",
				},
			}, nil
		},
	}
	env := newTestEnvWithClients(t, yt, nil)

	rec := env.requestWithBearer(http.MethodGet, "/api/v1/search?q=rick", "", "Bearer token")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
	body := decodeBody[searchTracksResponse](t, rec)
	if len(body.Items) != 3 {
		t.Fatalf("items = %d, want 3", len(body.Items))
	}
	if body.Items[0].CoverURL != "http://example.com/api/v1/covers?u="+
		url.QueryEscape("https://i.ytimg.com/vi/lYBUbBu4W08/hq.jpg") {
		t.Fatalf("cover_url = %q", body.Items[0].CoverURL)
	}
	if !strings.HasPrefix(body.Items[1].CoverURL, "http://example.com/api/v1/covers?u=") {
		t.Fatalf("dzcdn cover_url = %q, want proxied", body.Items[1].CoverURL)
	}
	if body.Items[2].CoverURL != "https://example.com/not-allowed.jpg" {
		t.Fatalf("non-allowlisted cover_url = %q, want unchanged", body.Items[2].CoverURL)
	}
	if len(yt.searchCalls) != 1 || yt.searchCalls[0] != "rick" {
		t.Fatalf("search calls = %v", yt.searchCalls)
	}
}

func TestSearchMapsUpstreamFailureToBadGateway(t *testing.T) {
	yt := &fakeYouTube{
		searchFn: func(context.Context, string) ([]youtube.Track, error) {
			return nil, errors.New("upstream down")
		},
	}
	env := newTestEnvWithClients(t, yt, nil)

	rec := env.requestWithBearer(http.MethodGet, "/api/v1/search?q=rick", "", "Bearer token")
	assertAPIError(t, rec, http.StatusBadGateway, "YOUTUBE_UPSTREAM_ERROR")
}

func TestStreamByVideoIDRelaysRangeResponseAndMetrics(t *testing.T) {
	yt := &fakeYouTube{
		openFn: func(_ context.Context, videoID, rangeHeader string) (*youtube.StreamResponse, error) {
			if videoID != "lYBUbBu4W08" {
				t.Errorf("videoID = %q", videoID)
			}
			if rangeHeader != "bytes=0-5" {
				t.Errorf("range = %q, want bytes=0-5", rangeHeader)
			}
			return &youtube.StreamResponse{
				Body:          io.NopCloser(strings.NewReader("abcdef")),
				StatusCode:    http.StatusPartialContent,
				ContentType:   "audio/webm",
				ContentLength: 6,
				ContentRange:  "bytes 0-5/100",
				AcceptRanges:  "bytes",
			}, nil
		},
	}
	env := newTestEnvWithClients(t, yt, nil)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/stream/lYBUbBu4W08", nil)
	req.Header.Set("Authorization", "Bearer token")
	req.Header.Set("Range", "bytes=0-5")

	rec := env.serve(req)

	if rec.Code != http.StatusPartialContent {
		t.Fatalf("status = %d, want 206; body = %s", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != "abcdef" {
		t.Fatalf("body = %q, want abcdef", rec.Body.String())
	}
	if rec.Header().Get("Content-Type") != "audio/webm" ||
		rec.Header().Get("Content-Length") != "6" ||
		rec.Header().Get("Content-Range") != "bytes 0-5/100" ||
		rec.Header().Get("Accept-Ranges") != "bytes" {
		t.Fatalf("headers = %v", rec.Header())
	}
	env.metrics.mu.Lock()
	defer env.metrics.mu.Unlock()
	if env.metrics.streamActive != 0 {
		t.Errorf("streamActive = %d, want 0 after response", env.metrics.streamActive)
	}
	if env.metrics.streamBytes != 6 {
		t.Errorf("streamBytes = %d, want 6", env.metrics.streamBytes)
	}
}

func TestStreamByVideoIDRejectsInvalidIDAndUpstreamError(t *testing.T) {
	yt := &fakeYouTube{
		openFn: func(context.Context, string, string) (*youtube.StreamResponse, error) {
			return nil, &youtube.UpstreamError{Operation: "stream", StatusCode: http.StatusGone}
		},
	}
	env := newTestEnvWithClients(t, yt, nil)

	rec := env.requestWithBearer(http.MethodGet, "/api/v1/stream/bad!id", "", "Bearer token")
	assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")

	rec = env.requestWithBearer(http.MethodGet, "/api/v1/stream/lYBUbBu4W08", "", "Bearer token")
	assertAPIError(t, rec, http.StatusBadGateway, "YOUTUBE_UPSTREAM_ERROR")
}

func TestTrackStreamUsesExistingYouTubeSource(t *testing.T) {
	yt := &fakeYouTube{
		openFn: func(_ context.Context, videoID, _ string) (*youtube.StreamResponse, error) {
			if videoID != "existingVid" {
				t.Errorf("videoID = %q, want existingVid", videoID)
			}
			return &youtube.StreamResponse{
				Body:          io.NopCloser(strings.NewReader("audio")),
				StatusCode:    http.StatusOK,
				ContentType:   "audio/mp4",
				ContentLength: 5,
				AcceptRanges:  "bytes",
			}, nil
		},
	}
	env := newTestEnvWithClients(t, yt, nil)
	env.store.findSourceFn = func(context.Context, uuid.UUID, domain.Provider) (domain.TrackSource, error) {
		return domain.TrackSource{Provider: domain.ProviderYTMusic, ExternalID: "existingVid"}, nil
	}

	rec := env.requestWithBearer(
		http.MethodGet,
		"/api/v1/tracks/"+testTrackID.String()+"/stream",
		"",
		"Bearer token",
	)
	if rec.Code != http.StatusOK || rec.Body.String() != "audio" {
		t.Fatalf("status/body = %d/%q", rec.Code, rec.Body.String())
	}
	if len(yt.searchCalls) != 0 || env.store.addSourceCalls != 0 || env.store.getTrackCalls != 0 {
		t.Fatalf("unexpected search/add/get calls: %v/%d/%d", yt.searchCalls, env.store.addSourceCalls, env.store.getTrackCalls)
	}
}

func TestTrackStreamAutoSearchesMatchesDurationAndSavesSource(t *testing.T) {
	yt := &fakeYouTube{
		searchFn: func(_ context.Context, query string) ([]youtube.Track, error) {
			if query != "Rick Astley Never Gonna Give You Up" {
				t.Errorf("query = %q", query)
			}
			return []youtube.Track{
				{VideoID: "far00000001", Title: "Never Gonna Give You Up", Artist: "Rick Astley", DurationSec: 230},
				{VideoID: "right000001", Title: "Never Gonna Give You Up", Artist: "Rick Astley", DurationSec: 213},
			}, nil
		},
		openFn: func(_ context.Context, videoID, _ string) (*youtube.StreamResponse, error) {
			if videoID != "right000001" {
				t.Errorf("videoID = %q, want right000001", videoID)
			}
			return &youtube.StreamResponse{
				Body:          io.NopCloser(strings.NewReader("stream")),
				StatusCode:    http.StatusOK,
				ContentType:   "audio/webm",
				ContentLength: 6,
				AcceptRanges:  "bytes",
			}, nil
		},
	}
	env := newTestEnvWithClients(t, yt, nil)
	env.store.findSourceFn = func(context.Context, uuid.UUID, domain.Provider) (domain.TrackSource, error) {
		return domain.TrackSource{}, domain.ErrTrackSourceNotFound
	}
	env.store.getTrackFn = func(context.Context, uuid.UUID) (domain.Track, error) {
		return domain.Track{
			ID:          testTrackID,
			Artist:      "Rick Astley",
			Title:       "Never Gonna Give You Up",
			DurationSec: 200,
		}, nil
	}

	rec := env.requestWithBearer(
		http.MethodGet,
		"/api/v1/tracks/"+testTrackID.String()+"/stream",
		"",
		"Bearer token",
	)
	if rec.Code != http.StatusOK || rec.Body.String() != "stream" {
		t.Fatalf("status/body = %d/%q; body=%s", rec.Code, rec.Body.String(), rec.Body.String())
	}
	if env.store.addSourceCalls != 1 {
		t.Fatalf("addSourceCalls = %d, want 1", env.store.addSourceCalls)
	}
	if env.store.lastAddedSource.trackID != testTrackID ||
		env.store.lastAddedSource.provider != domain.ProviderYTMusic ||
		env.store.lastAddedSource.externalID != "right000001" {
		t.Fatalf("saved source = %+v", env.store.lastAddedSource)
	}
}

func TestTrackStreamNoMatchingSourceAndNotFound(t *testing.T) {
	yt := &fakeYouTube{
		searchFn: func(context.Context, string) ([]youtube.Track, error) {
			return []youtube.Track{
				{VideoID: "far00000001", Title: "Song", Artist: "Artist", DurationSec: 300},
			}, nil
		},
	}
	env := newTestEnvWithClients(t, yt, nil)
	env.store.findSourceFn = func(context.Context, uuid.UUID, domain.Provider) (domain.TrackSource, error) {
		return domain.TrackSource{}, domain.ErrTrackSourceNotFound
	}
	env.store.getTrackFn = func(context.Context, uuid.UUID) (domain.Track, error) {
		return domain.Track{ID: testTrackID, Artist: "Artist", Title: "Song", DurationSec: 200}, nil
	}

	rec := env.requestWithBearer(
		http.MethodGet,
		"/api/v1/tracks/"+testTrackID.String()+"/stream",
		"",
		"Bearer token",
	)
	assertAPIError(t, rec, http.StatusNotFound, "TRACK_SOURCE_NOT_FOUND")

	env.store.getTrackFn = func(context.Context, uuid.UUID) (domain.Track, error) {
		return domain.Track{}, domain.ErrTrackNotFound
	}
	rec = env.requestWithBearer(
		http.MethodGet,
		"/api/v1/tracks/"+testTrackID.String()+"/stream",
		"",
		"Bearer token",
	)
	assertAPIError(t, rec, http.StatusNotFound, "TRACK_NOT_FOUND")
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestCoverProxyAllowlistCacheAndValidation(t *testing.T) {
	var captured *http.Request
	client := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			captured = req.Clone(req.Context())
			return &http.Response{
				StatusCode:    http.StatusOK,
				Header:        http.Header{"Content-Type": []string{"image/jpeg"}},
				Body:          io.NopCloser(strings.NewReader("img")),
				ContentLength: 3,
				Request:       req,
			}, nil
		}),
	}
	env := newTestEnvWithClients(t, nil, client)

	target := "https://i.ytimg.com/vi/lYBUbBu4W08/hqdefault.jpg"
	rec := env.requestWithBearer(
		http.MethodGet,
		"/api/v1/covers?u="+url.QueryEscape(target),
		"",
		"Bearer token",
	)
	if rec.Code != http.StatusOK || rec.Body.String() != "img" {
		t.Fatalf("status/body = %d/%q; body=%s", rec.Code, rec.Body.String(), rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "public, max-age=86400" {
		t.Fatalf("Cache-Control = %q", rec.Header().Get("Cache-Control"))
	}
	if rec.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("Content-Type = %q", rec.Header().Get("Content-Type"))
	}
	if captured == nil || captured.URL.String() != target {
		t.Fatalf("upstream URL = %v, want %s", captured, target)
	}

	for _, host := range []string{
		"https://yt3.googleusercontent.com/a.jpg",
		"https://lh3.googleusercontent.com/a.jpg",
		"https://e-cdns-images.dzcdn.net/images/cover/a.jpg",
		"https://i.ggpht.com/a.jpg",
	} {
		rec = env.requestWithBearer(
			http.MethodGet,
			"/api/v1/covers?u="+url.QueryEscape(host),
			"",
			"Bearer token",
		)
		if rec.Code != http.StatusOK {
			t.Fatalf("allowed host %s status = %d", host, rec.Code)
		}
	}

	rec = env.requestWithBearer(
		http.MethodGet,
		"/api/v1/covers?u="+url.QueryEscape("https://evil.example/cover.jpg"),
		"",
		"Bearer token",
	)
	assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")

	rec = env.requestWithBearer(http.MethodGet, "/api/v1/covers", "", "Bearer token")
	assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")
}

func TestCoverProxyURLHandlesAlreadyProxiedAndUnwrap(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "http://10.0.2.2:18080/api/v1/search?q=x", nil)
	raw := "https://i.ytimg.com/vi/abc/hq.jpg"
	proxied := coverProxyURL(req, raw)
	if proxied != "http://10.0.2.2:18080/api/v1/covers?u="+url.QueryEscape(raw) {
		t.Fatalf("proxied = %q", proxied)
	}
	if again := coverProxyURL(req, proxied); again != proxied {
		t.Fatalf("re-proxied = %q, want %q", again, proxied)
	}
	if unwrapped := unwrapCoverProxyURL(proxied); unwrapped != raw {
		t.Fatalf("unwrapped = %q, want %q", unwrapped, raw)
	}
}
