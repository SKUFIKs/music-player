package youtube

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeMetrics struct {
	mu    sync.Mutex
	count int
}

func (m *fakeMetrics) IncYouTubeResolveError() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.count++
}

func (m *fakeMetrics) value() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.count
}

func withFastStreamRetries(client *Client) {
	client.streamRetryDelays = []time.Duration{
		time.Millisecond,
		time.Millisecond,
		time.Millisecond,
		time.Millisecond,
		time.Millisecond,
	}
}

const searchFixture = `{
  "contents": {
    "tabbedSearchResultsRenderer": {
      "tabs": [{
        "tabRenderer": {
          "content": {
            "sectionListRenderer": {
              "contents": [{
                "musicShelfRenderer": {
                  "contents": [
                    {
                      "musicResponsiveListItemRenderer": {
                        "thumbnail": {"musicThumbnailRenderer": {"thumbnail": {"thumbnails": [
                          {"url": "https://yt3.googleusercontent.com/small", "width": 60, "height": 60},
                          {"url": "https://yt3.googleusercontent.com/large", "width": 120, "height": 120}
                        ]}}},
                        "flexColumns": [
                          {"musicResponsiveListItemFlexColumnRenderer": {"text": {"runs": [
                            {"text": "Never Gonna Give You Up", "navigationEndpoint": {"watchEndpoint": {"videoId": "lYBUbBu4W08"}}}
                          ]}}},
                          {"musicResponsiveListItemFlexColumnRenderer": {"text": {"runs": [
                            {"text": "Rick Astley"},
                            {"text": " • "},
                            {"text": "Whenever You Need Somebody"},
                            {"text": " • "},
                            {"text": "3:34"}
                          ]}}}
                        ],
                        "playlistItemData": {"videoId": "lYBUbBu4W08"}
                      }
                    },
                    {
                      "musicResponsiveListItemRenderer": {
                        "flexColumns": [
                          {"musicResponsiveListItemFlexColumnRenderer": {"text": {"runs": [{"text": "No video id"}]}}}
                        ]
                      }
                    }
                  ]
                }
              }]
            }
          }
        }
      }]
    }
  }
}`

func TestSearchSendsMusicSongsWebRemixRequestAndParsesTracks(t *testing.T) {
	var captured map[string]any
	var capturedHeaders http.Header
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/youtubei/v1/search" {
			t.Errorf("path = %s, want /youtubei/v1/search", r.URL.Path)
		}
		capturedHeaders = r.Header.Clone()
		if err := json.NewDecoder(r.Body).Decode(&captured); err != nil {
			t.Errorf("decode search request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, searchFixture)
	}))
	defer server.Close()

	client, err := NewClient(Config{MusicBaseURL: server.URL, PlayerBaseURL: server.URL})
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	tracks, err := client.Search(context.Background(), "  Rick Astley Never Gonna Give You Up  ")
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}

	contextMap, _ := captured["context"].(map[string]any)
	clientMap, _ := contextMap["client"].(map[string]any)
	if clientMap["clientName"] != "WEB_REMIX" {
		t.Errorf("clientName = %v, want WEB_REMIX", clientMap["clientName"])
	}
	if captured["params"] != musicSongsParams {
		t.Errorf("params = %v, want %s", captured["params"], musicSongsParams)
	}
	if captured["query"] != "Rick Astley Never Gonna Give You Up" {
		t.Errorf("query = %v", captured["query"])
	}
	if capturedHeaders.Get("X-YouTube-Client-Name") != "67" {
		t.Errorf("X-YouTube-Client-Name = %q, want 67", capturedHeaders.Get("X-YouTube-Client-Name"))
	}

	if len(tracks) != 1 {
		t.Fatalf("tracks = %d, want 1: %+v", len(tracks), tracks)
	}
	want := Track{
		VideoID:     "lYBUbBu4W08",
		Title:       "Never Gonna Give You Up",
		Artist:      "Rick Astley",
		DurationSec: 214,
		CoverURL:    "https://yt3.googleusercontent.com/large",
	}
	if tracks[0] != want {
		t.Fatalf("track = %+v, want %+v", tracks[0], want)
	}
}

func TestResolveAudioStreamSelectsPreferredFormatAndCaches(t *testing.T) {
	var playerCalls atomic.Int32
	var captured map[string]any
	var baseURL string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/youtubei/v1/player" {
			t.Errorf("path = %s, want /youtubei/v1/player", r.URL.Path)
		}
		playerCalls.Add(1)
		if err := json.NewDecoder(r.Body).Decode(&captured); err != nil {
			t.Errorf("decode player request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{
		  "playabilityStatus": {"status": "OK"},
		  "streamingData": {"adaptiveFormats": [
		    {"itag": 140, "url": "%s/media/m4a", "mimeType": "audio/mp4; codecs=\"mp4a.40.2\"", "bitrate": 128, "contentLength": "100"},
		    {"itag": 251, "url": "%s/media/opus", "mimeType": "audio/webm; codecs=\"opus\"", "bitrate": 160, "contentLength": "200"},
		    {"itag": 250, "url": "%s/media/opus-low", "mimeType": "audio/webm; codecs=\"opus\"", "bitrate": 70, "contentLength": "50"},
		    {"itag": 999, "mimeType": "audio/webm; codecs=\"opus\"", "bitrate": 160}
		  ]}
		}`, baseURL, baseURL, baseURL)
	}))
	defer server.Close()
	baseURL = server.URL

	client, err := NewClient(Config{
		MusicBaseURL:  server.URL,
		PlayerBaseURL: server.URL,
		CacheTTL:      time.Hour,
	})
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	stream, err := client.ResolveAudioStream(context.Background(), "lYBUbBu4W08")
	if err != nil {
		t.Fatalf("ResolveAudioStream() error = %v", err)
	}
	if stream.Itag != 140 || stream.Bitrate != 128 || stream.MimeType != `audio/mp4; codecs="mp4a.40.2"` {
		t.Fatalf("stream = %+v, want aac 128 itag 140", stream)
	}
	if stream.URL != server.URL+"/media/m4a" || stream.ContentLength != 100 {
		t.Fatalf("stream url/contentLength = %q/%d", stream.URL, stream.ContentLength)
	}

	contextMap, _ := captured["context"].(map[string]any)
	clientMap, _ := contextMap["client"].(map[string]any)
	if clientMap["clientName"] != "IOS_PRODUCER" || clientMap["clientVersion"] != "0.147.945" ||
		clientMap["hl"] != "en" || clientMap["gl"] != "US" {
		t.Errorf("player client context = %+v", clientMap)
	}
	if captured["videoId"] != "lYBUbBu4W08" {
		t.Errorf("videoId = %v", captured["videoId"])
	}

	if _, err := client.ResolveAudioStream(context.Background(), "lYBUbBu4W08"); err != nil {
		t.Fatalf("cached ResolveAudioStream() error = %v", err)
	}
	if calls := playerCalls.Load(); calls != 1 {
		t.Fatalf("player calls = %d, want 1 (cache hit)", calls)
	}
}

func TestOpenAudioStreamForwardsRangeAndRelays206(t *testing.T) {
	var capturedRange string
	mediaServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedRange = r.Header.Get("Range")
		if r.URL.Path != "/media/opus" {
			t.Errorf("media path = %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "audio/webm")
		w.Header().Set("Content-Range", "bytes 100-199/1000")
		w.Header().Set("Content-Length", "100")
		w.Header().Set("Accept-Ranges", "bytes")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = io.WriteString(w, strings.Repeat("a", 100))
	}))
	defer mediaServer.Close()

	playerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{
		  "playabilityStatus": {"status": "OK"},
		  "streamingData": {"adaptiveFormats": [
		    {"itag": 251, "url": "%s/media/opus", "mimeType": "audio/webm; codecs=\"opus\"", "bitrate": 160, "contentLength": "1000"}
		  ]}
		}`, mediaServer.URL)
	}))
	defer playerServer.Close()

	client, err := NewClient(Config{MusicBaseURL: playerServer.URL, PlayerBaseURL: playerServer.URL})
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	stream, err := client.OpenAudioStream(context.Background(), "lYBUbBu4W08", "bytes=100-199")
	if err != nil {
		t.Fatalf("OpenAudioStream() error = %v", err)
	}
	defer stream.Body.Close()

	if capturedRange != "bytes=100-199" {
		t.Fatalf("forwarded Range = %q", capturedRange)
	}
	if stream.StatusCode != http.StatusPartialContent {
		t.Fatalf("status = %d, want 206", stream.StatusCode)
	}
	if stream.ContentRange != "bytes 100-199/1000" || stream.ContentLength != 100 ||
		stream.ContentType != "audio/webm" || stream.AcceptRanges != "bytes" {
		t.Fatalf("stream headers = %+v", stream)
	}
	body, _ := io.ReadAll(stream.Body)
	if string(body) != strings.Repeat("a", 100) {
		t.Fatalf("body length = %d, want 100", len(body))
	}
}

func TestOpenAudioStreamRetriesAfter403WithFreshResolve(t *testing.T) {
	var playerCalls atomic.Int32
	var mediaCalls atomic.Int32
	mediaServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := mediaCalls.Add(1)
		if call == 1 {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.URL.Path != "/media/fresh" {
			t.Errorf("second media path = %s, want /media/fresh", r.URL.Path)
		}
		w.Header().Set("Content-Type", "audio/webm")
		_, _ = io.WriteString(w, "fresh-stream")
	}))
	defer mediaServer.Close()

	playerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := playerCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if call == 1 {
			_, _ = fmt.Fprintf(w, `{
			  "playabilityStatus": {"status": "OK"},
			  "streamingData": {"adaptiveFormats": [
			    {"itag": 251, "url": "%s/media/expired", "mimeType": "audio/webm; codecs=\"opus\"", "bitrate": 160}
			  ]}
			}`, mediaServer.URL)
			return
		}
		_, _ = fmt.Fprintf(w, `{
		  "playabilityStatus": {"status": "OK"},
		  "streamingData": {"adaptiveFormats": [
		    {"itag": 251, "url": "%s/media/fresh", "mimeType": "audio/webm; codecs=\"opus\"", "bitrate": 160}
		  ]}
		}`, mediaServer.URL)
	}))
	defer playerServer.Close()

	metrics := &fakeMetrics{}
	client, err := NewClient(Config{
		MusicBaseURL:  playerServer.URL,
		PlayerBaseURL: playerServer.URL,
		Metrics:       metrics,
	})
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	withFastStreamRetries(client)
	stream, err := client.OpenAudioStream(context.Background(), "lYBUbBu4W08", "")
	if err != nil {
		t.Fatalf("OpenAudioStream() error = %v", err)
	}
	defer stream.Body.Close()
	body, _ := io.ReadAll(stream.Body)
	if string(body) != "fresh-stream" {
		t.Fatalf("body = %q, want fresh-stream", body)
	}
	if playerCalls.Load() != 2 {
		t.Fatalf("player calls = %d, want 2", playerCalls.Load())
	}
	if mediaCalls.Load() != 2 {
		t.Fatalf("media calls = %d, want 2", mediaCalls.Load())
	}
	if metrics.value() != 0 {
		t.Fatalf("resolve errors = %d, want 0 after successful retry", metrics.value())
	}

	// The cache now points at the fresh URL; a second open should not call the
	// player again.
	stream2, err := client.OpenAudioStream(context.Background(), "lYBUbBu4W08", "")
	if err != nil {
		t.Fatalf("second OpenAudioStream() error = %v", err)
	}
	_ = stream2.Body.Close()
	if playerCalls.Load() != 2 {
		t.Fatalf("player calls after cache hit = %d, want 2", playerCalls.Load())
	}
}

func TestOpenAudioStreamRecoversAfterSeveral403Retries(t *testing.T) {
	var playerCalls atomic.Int32
	var mediaCalls atomic.Int32
	mediaServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if mediaCalls.Add(1) <= 3 {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if got := r.Header.Get("Range"); got != "bytes=1048576-1572863" {
			t.Errorf("Range = %q, want bounded range", got)
		}
		w.Header().Set("Content-Type", "audio/webm")
		_, _ = io.WriteString(w, "recovered-after-403")
	}))
	defer mediaServer.Close()

	playerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := playerCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{
		  "playabilityStatus": {"status": "OK"},
		  "streamingData": {"adaptiveFormats": [
		    {"itag": 251, "url": "%s/media/attempt-%d", "mimeType": "audio/webm; codecs=\"opus\"", "bitrate": 160}
		  ]}
		}`, mediaServer.URL, call)
	}))
	defer playerServer.Close()

	metrics := &fakeMetrics{}
	client, err := NewClient(Config{
		MusicBaseURL:  playerServer.URL,
		PlayerBaseURL: playerServer.URL,
		Metrics:       metrics,
	})
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	withFastStreamRetries(client)
	stream, err := client.OpenAudioStream(
		context.Background(),
		"lYBUbBu4W08",
		"bytes=1048576-1572863",
	)
	if err != nil {
		t.Fatalf("OpenAudioStream() error = %v", err)
	}
	defer stream.Body.Close()
	body, _ := io.ReadAll(stream.Body)
	if string(body) != "recovered-after-403" {
		t.Fatalf("body = %q, want recovered-after-403", body)
	}
	if mediaCalls.Load() != 4 || playerCalls.Load() != 4 {
		t.Fatalf("calls media/player = %d/%d, want 4/4", mediaCalls.Load(), playerCalls.Load())
	}
	if metrics.value() != 0 {
		t.Fatalf("resolve errors = %d, want 0", metrics.value())
	}
}

func TestOpenAudioStreamExhausts403RetriesAndCountsError(t *testing.T) {
	var playerCalls atomic.Int32
	var mediaCalls atomic.Int32
	mediaServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mediaCalls.Add(1)
		w.WriteHeader(http.StatusGone)
	}))
	defer mediaServer.Close()
	playerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		playerCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{
		  "playabilityStatus": {"status": "OK"},
		  "streamingData": {"adaptiveFormats": [
		    {"itag": 251, "url": "%s/media/gone", "mimeType": "audio/webm; codecs=\"opus\"", "bitrate": 160}
		  ]}
		}`, mediaServer.URL)
	}))
	defer playerServer.Close()

	metrics := &fakeMetrics{}
	client, err := NewClient(Config{
		MusicBaseURL:  playerServer.URL,
		PlayerBaseURL: playerServer.URL,
		Metrics:       metrics,
	})
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	withFastStreamRetries(client)
	_, err = client.OpenAudioStream(context.Background(), "lYBUbBu4W08", "")
	var upstream *UpstreamError
	if !errors.As(err, &upstream) || upstream.StatusCode != http.StatusGone {
		t.Fatalf("OpenAudioStream() error = %v, want UpstreamError 410", err)
	}
	if int(mediaCalls.Load()) != maxStreamAttempts || int(playerCalls.Load()) != maxStreamAttempts {
		t.Fatalf(
			"calls media/player = %d/%d, want %d/%d",
			mediaCalls.Load(),
			playerCalls.Load(),
			maxStreamAttempts,
			maxStreamAttempts,
		)
	}
	if metrics.value() != 1 {
		t.Fatalf("resolve errors = %d, want 1", metrics.value())
	}
}

func TestOpenAudioStreamRetriesTransient502AndRecovers(t *testing.T) {
	var mediaCalls atomic.Int32
	mediaServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := mediaCalls.Add(1)
		if call <= 2 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "audio/mp4")
		_, _ = io.WriteString(w, "recovered-stream")
	}))
	defer mediaServer.Close()

	var playerCalls atomic.Int32
	playerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		playerCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{
		  "playabilityStatus": {"status": "OK"},
		  "streamingData": {"adaptiveFormats": [
		    {"itag": 140, "url": "%s/media/m4a", "mimeType": "audio/mp4; codecs=\"mp4a.40.2\"", "bitrate": 128}
		  ]}
		}`, mediaServer.URL)
	}))
	defer playerServer.Close()

	metrics := &fakeMetrics{}
	client, err := NewClient(Config{
		MusicBaseURL:  playerServer.URL,
		PlayerBaseURL: playerServer.URL,
		Metrics:       metrics,
	})
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	withFastStreamRetries(client)
	stream, err := client.OpenAudioStream(context.Background(), "lYBUbBu4W08", "bytes=100-199")
	if err != nil {
		t.Fatalf("OpenAudioStream() error = %v", err)
	}
	defer stream.Body.Close()
	body, _ := io.ReadAll(stream.Body)
	if string(body) != "recovered-stream" {
		t.Fatalf("body = %q, want recovered-stream", body)
	}
	if mediaCalls.Load() != 3 || playerCalls.Load() != 1 {
		t.Fatalf("calls media/player = %d/%d, want 3/1", mediaCalls.Load(), playerCalls.Load())
	}
	if metrics.value() != 0 {
		t.Fatalf("resolve errors = %d, want 0", metrics.value())
	}
}

func TestOpenAudioStreamRetriesTransientResolveFailure(t *testing.T) {
	mediaServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mp4")
		_, _ = io.WriteString(w, "ok")
	}))
	defer mediaServer.Close()

	var playerCalls atomic.Int32
	playerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := playerCalls.Add(1)
		if call <= 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{
		  "playabilityStatus": {"status": "OK"},
		  "streamingData": {"adaptiveFormats": [
		    {"itag": 140, "url": "%s/media/m4a", "mimeType": "audio/mp4; codecs=\"mp4a.40.2\"", "bitrate": 128}
		  ]}
		}`, mediaServer.URL)
	}))
	defer playerServer.Close()

	metrics := &fakeMetrics{}
	client, err := NewClient(Config{
		MusicBaseURL:  playerServer.URL,
		PlayerBaseURL: playerServer.URL,
		Metrics:       metrics,
	})
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	stream, err := client.OpenAudioStream(context.Background(), "lYBUbBu4W08", "")
	if err != nil {
		t.Fatalf("OpenAudioStream() error = %v", err)
	}
	_ = stream.Body.Close()
	if playerCalls.Load() != 4 {
		t.Fatalf("player calls = %d, want 4 (3 profiles failed, then recovery)", playerCalls.Load())
	}
	if metrics.value() != 1 {
		t.Fatalf("resolve errors = %d, want 1 after one failed resolve round", metrics.value())
	}
}

func TestResolveAudioStreamReportsPlayabilityError(t *testing.T) {
	playerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"playabilityStatus":{"status":"LOGIN_REQUIRED","reason":"Sign in"}}`)
	}))
	defer playerServer.Close()

	metrics := &fakeMetrics{}
	client, err := NewClient(Config{
		MusicBaseURL:  playerServer.URL,
		PlayerBaseURL: playerServer.URL,
		Metrics:       metrics,
	})
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	_, err = client.ResolveAudioStream(context.Background(), "lYBUbBu4W08")
	var playability *PlayabilityError
	if !errors.As(err, &playability) || playability.Status != "LOGIN_REQUIRED" {
		t.Fatalf("ResolveAudioStream() error = %v, want PlayabilityError", err)
	}
	if metrics.value() != 1 {
		t.Fatalf("resolve errors = %d, want 1", metrics.value())
	}
}

func TestResolveAudioStreamFallsBackToAndroidVRWhenIOSClientsAreBlocked(t *testing.T) {
	var androidCalls, iosCalls, producerCalls atomic.Int32
	var baseURL string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Context struct {
				Client struct {
					ClientName string `json:"clientName"`
				} `json:"client"`
			} `json:"context"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode player request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		switch payload.Context.Client.ClientName {
		case "IOS_PRODUCER":
			producerCalls.Add(1)
			_, _ = io.WriteString(w, `{"playabilityStatus":{"status":"LOGIN_REQUIRED","reason":"Sign in to confirm you're not a bot"}}`)
		case "IOS":
			iosCalls.Add(1)
			_, _ = io.WriteString(w, `{"playabilityStatus":{"status":"LOGIN_REQUIRED","reason":"Sign in to confirm you're not a bot"}}`)
		case "ANDROID_VR":
			androidCalls.Add(1)
			_, _ = fmt.Fprintf(w, `{
			  "playabilityStatus": {"status": "OK"},
			  "streamingData": {"adaptiveFormats": [
			    {"itag": 140, "url": "%s/media/m4a", "mimeType": "audio/mp4; codecs=\"mp4a.40.2\"", "bitrate": 131121},
			    {"itag": 251, "url": "%s/media/opus", "mimeType": "audio/webm; codecs=\"opus\"", "bitrate": 142256}
			  ]}
			}`, baseURL, baseURL)
		default:
			t.Errorf("unexpected clientName %q", payload.Context.Client.ClientName)
		}
	}))
	defer server.Close()
	baseURL = server.URL

	metrics := &fakeMetrics{}
	client, err := NewClient(Config{
		MusicBaseURL:  server.URL,
		PlayerBaseURL: server.URL,
		Metrics:       metrics,
	})
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	stream, err := client.ResolveAudioStream(context.Background(), "H-394VBVvE0")
	if err != nil {
		t.Fatalf("ResolveAudioStream() error = %v", err)
	}
	if androidCalls.Load() != 1 || iosCalls.Load() != 1 || producerCalls.Load() != 1 {
		t.Fatalf(
			"player calls android/ios/producer = %d/%d/%d, want 1/1/1",
			androidCalls.Load(),
			iosCalls.Load(),
			producerCalls.Load(),
		)
	}
	if stream.Itag != 140 || stream.URL != server.URL+"/media/m4a" {
		t.Fatalf("stream = %+v, want ANDROID_VR aac itag 140", stream)
	}
	if metrics.value() != 0 {
		t.Fatalf("resolve errors = %d, want 0 after ANDROID_VR fallback success", metrics.value())
	}

	stream2, err := client.ResolveAudioStream(context.Background(), "H-394VBVvE0")
	if err != nil {
		t.Fatalf("cached ResolveAudioStream() error = %v", err)
	}
	if stream2.URL != stream.URL || producerCalls.Load() != 1 || iosCalls.Load() != 1 {
		t.Fatalf("cache did not reuse ANDROID_VR stream: %+v", stream2)
	}
}

func TestNewClientValidatesAndAppliesProxyURL(t *testing.T) {
	if _, err := NewClient(Config{ProxyURL: "socks5://127.0.0.1:1080"}); !errors.Is(err, ErrInvalidProxyURL) {
		t.Fatalf("NewClient(socks5) error = %v, want ErrInvalidProxyURL", err)
	}
	client, err := NewClient(Config{ProxyURL: "http://127.0.0.1:8888"})
	if err != nil {
		t.Fatalf("NewClient(proxy) error = %v", err)
	}
	transport, ok := client.apiClient.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("transport type = %T", client.apiClient.Transport)
	}
	req, _ := http.NewRequest(http.MethodGet, "https://music.youtube.com", nil)
	proxyURL, err := transport.Proxy(req)
	if err != nil || proxyURL == nil || proxyURL.String() != "http://127.0.0.1:8888" {
		t.Fatalf("proxy = %v, err = %v, want http://127.0.0.1:8888", proxyURL, err)
	}

	direct, err := NewClient(Config{})
	if err != nil {
		t.Fatalf("NewClient(direct) error = %v", err)
	}
	directTransport := direct.apiClient.Transport.(*http.Transport)
	if directTransport.Proxy != nil {
		if proxyURL, _ := directTransport.Proxy(req); proxyURL != nil {
			t.Fatalf("direct proxy = %v, want nil", proxyURL)
		}
	}
}

func TestBoundedUpstreamRangeRewritesEmptyOpenEndedAndLargeRanges(t *testing.T) {
	const total = int64(4628560)
	tests := []struct {
		name   string
		header string
		want   string
	}{
		{name: "empty initial request", header: "", want: "bytes=0-524287"},
		{name: "open ended initial", header: "bytes=0-", want: "bytes=0-524287"},
		{name: "small explicit range preserved", header: "bytes=10-19", want: "bytes=10-19"},
		{name: "open ended offset", header: "bytes=100000-", want: "bytes=100000-624287"},
		{name: "large explicit range capped", header: "bytes=0-1048575", want: "bytes=0-524287"},
		{name: "end capped by content length", header: "bytes=4500000-", want: "bytes=4500000-4628559"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := boundedUpstreamRange(tc.header, total); got != tc.want {
				t.Fatalf("boundedUpstreamRange(%q) = %q, want %q", tc.header, got, tc.want)
			}
		})
	}
}
