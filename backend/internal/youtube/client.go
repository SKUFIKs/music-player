// Package youtube implements a small, dependency-free InnerTube client used
// by the backend to search YouTube Music and resolve progressive audio streams.
package youtube

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	DefaultMusicBaseURL  = "https://music.youtube.com"
	DefaultPlayerBaseURL = "https://www.youtube.com"
	DefaultCacheTTL      = 2 * time.Hour

	webRemixClientVersion  = "1.20241216.01.00"
	androidVRClientName    = "ANDROID_VR"
	androidVRClientVersion = "1.56.21"

	// Params selecting the "Songs" filter on YouTube Music (music_songs).
	musicSongsParams = "EgWKAQIIAWoKEAkQBRAKEAMQBA%3D%3D"

	webUserAgent       = "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:133.0) Gecko/20100101 Firefox/133.0"
	androidVRUserAgent = "com.google.android.apps.youtube.vr.oculus/1.56.21 " +
		"(Linux; U; Android 12; en_US; Quest 3 Build/SQ3A.220605.009.A1; Cronet/58.0.2991.0) gzip"
	iosUserAgent = "com.google.ios.youtube/20.10.4 " +
		"(iPhone16,2; U; CPU iOS 18_3_2 like Mac OS X;)"
	iosProducerClientVersion = "0.147.945"
	iosProducerUserAgent     = "com.google.ios.youtubeproducer/" + iosProducerClientVersion +
		" (iPhone16,2; U; CPU iOS 18_3_2 like Mac OS X;)"

	maxInnerTubeResponseBytes = 8 << 20
	maxErrorBodyBytes         = 4 << 10
	// googlevideo.com rejects empty/open-ended Range requests and intermittently
	// returns 403 for large ranges. Relay bounded 512 KiB chunks instead.
	streamChunkBytes = 512 << 10

	maxStreamAttempts       = 6
	resolveRetryBaseDelay   = 120 * time.Millisecond
	defaultStreamRetryBase  = 300 * time.Millisecond
	streamRetryBackoffLimit = 5 * time.Second
)

var (
	ErrEmptyQuery      = errors.New("youtube query is empty")
	ErrEmptyVideoID    = errors.New("youtube video id is empty")
	ErrNoAudioStream   = errors.New("no progressive audio stream found")
	ErrInvalidProxyURL = errors.New("YOUTUBE_PROXY_URL must be a valid http or https URL")
)

// Track is a YouTube Music search result.
type Track struct {
	VideoID     string `json:"video_id"`
	Title       string `json:"title"`
	Artist      string `json:"artist"`
	DurationSec int    `json:"duration_sec"`
	CoverURL    string `json:"cover_url"`
}

// AudioStream is a resolved progressive audio stream URL. URLs live only in
// memory and are never persisted or returned to API clients.
type AudioStream struct {
	URL           string
	MimeType      string
	Bitrate       int
	Itag          int
	ContentLength int64

	userAgent string
}

type playerProfile struct {
	clientID  string
	userAgent string
	client    innerTubeClient
}

// playerProfiles are tried in order. IOS_PRODUCER is primary because its
// direct audio URLs do not hit the 1 MiB GVS Range limit observed on
// PO-token-gated IOS streams. Standard IOS and ANDROID_VR remain fallbacks.
var playerProfiles = []playerProfile{
	{
		clientID:  "92",
		userAgent: iosProducerUserAgent,
		client: innerTubeClient{
			ClientName:    "IOS_PRODUCER",
			ClientVersion: iosProducerClientVersion,
			HL:            "en",
			GL:            "US",
			DeviceMake:    "Apple",
			DeviceModel:   "iPhone16,2",
			OSName:        "iPhone",
			OSVersion:     "18.3.2.22D82",
		},
	},
	{
		clientID:  "5",
		userAgent: iosUserAgent,
		client: innerTubeClient{
			ClientName:    "IOS",
			ClientVersion: "20.10.4",
			HL:            "en",
			GL:            "US",
			DeviceMake:    "Apple",
			DeviceModel:   "iPhone16,2",
			OSName:        "iPhone",
			OSVersion:     "18.3.2.22D82",
		},
	},
	{
		clientID:  "28",
		userAgent: androidVRUserAgent,
		client: innerTubeClient{
			ClientName:        androidVRClientName,
			ClientVersion:     androidVRClientVersion,
			HL:                "en",
			GL:                "US",
			DeviceMake:        "Oculus",
			DeviceModel:       "Quest 3",
			AndroidSDKVersion: 32,
			OSName:            "Android",
			OSVersion:         "12",
		},
	},
}

// StreamResponse is an open upstream audio response ready to be relayed.
type StreamResponse struct {
	Body          io.ReadCloser
	StatusCode    int
	ContentType   string
	ContentLength int64
	ContentRange  string
	AcceptRanges  string
}

// Metrics receives low-cardinality YouTube resolution failure events.
type Metrics interface {
	IncYouTubeResolveError()
}

// Config configures the InnerTube client.
type Config struct {
	ProxyURL      string
	MusicBaseURL  string
	PlayerBaseURL string
	CacheTTL      time.Duration
	Now           func() time.Time
	Metrics       Metrics
	Logger        *slog.Logger
}

// UpstreamError describes a non-2xx response or an invalid InnerTube response.
type UpstreamError struct {
	Operation  string
	StatusCode int
	Message    string
}

func (e *UpstreamError) Error() string {
	if e.StatusCode != 0 {
		return fmt.Sprintf("youtube %s failed: status %d: %s", e.Operation, e.StatusCode, e.Message)
	}
	return fmt.Sprintf("youtube %s failed: %s", e.Operation, e.Message)
}

// PlayabilityError is returned when InnerTube reports a non-OK playability
// status (for example LOGIN_REQUIRED or VIDEO_UNAVAILABLE).
type PlayabilityError struct {
	VideoID string
	Status  string
	Reason  string
}

func (e *PlayabilityError) Error() string {
	if e.Reason == "" {
		return fmt.Sprintf("youtube video %s is not playable: %s", e.VideoID, e.Status)
	}
	return fmt.Sprintf("youtube video %s is not playable: %s (%s)", e.VideoID, e.Status, e.Reason)
}

type cachedStream struct {
	stream    AudioStream
	expiresAt time.Time
}

// Client is an InnerTube HTTP client with an in-memory audio URL cache.
type Client struct {
	apiClient     *http.Client
	streamClient  *http.Client
	musicBaseURL  string
	playerBaseURL string
	cacheTTL      time.Duration
	now           func() time.Time
	metrics       Metrics
	logger        *slog.Logger

	streamRetryDelays []time.Duration

	mu    sync.Mutex
	cache map[string]cachedStream
}

// NewClient builds an InnerTube client. When cfg.ProxyURL is empty requests go
// directly to YouTube; otherwise the HTTP/HTTPS proxy is used for both
// InnerTube API calls and googlevideo.com stream requests.
func NewClient(cfg Config) (*Client, error) {
	transport, err := newTransport(cfg.ProxyURL)
	if err != nil {
		return nil, err
	}
	streamTransport := transport.Clone()
	streamTransport.ResponseHeaderTimeout = 20 * time.Second

	musicBaseURL := strings.TrimRight(strings.TrimSpace(cfg.MusicBaseURL), "/")
	if musicBaseURL == "" {
		musicBaseURL = DefaultMusicBaseURL
	}
	playerBaseURL := strings.TrimRight(strings.TrimSpace(cfg.PlayerBaseURL), "/")
	if playerBaseURL == "" {
		playerBaseURL = DefaultPlayerBaseURL
	}
	cacheTTL := cfg.CacheTTL
	if cacheTTL <= 0 {
		cacheTTL = DefaultCacheTTL
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}

	return &Client{
		apiClient: &http.Client{
			Transport: transport,
			Timeout:   20 * time.Second,
		},
		streamClient: &http.Client{
			Transport: streamTransport,
			Timeout:   0,
		},
		musicBaseURL:  musicBaseURL,
		playerBaseURL: playerBaseURL,
		cacheTTL:      cacheTTL,
		now:           now,
		metrics:       cfg.Metrics,
		logger:        logger,
		cache:         make(map[string]cachedStream),
		streamRetryDelays: []time.Duration{
			defaultStreamRetryBase,
			600 * time.Millisecond,
			1200 * time.Millisecond,
			2400 * time.Millisecond,
			4000 * time.Millisecond,
		},
	}, nil
}

func newTransport(proxyURL string) (*http.Transport, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	// Empty YOUTUBE_PROXY_URL means direct requests, even if the process
	// environment contains HTTP_PROXY/HTTPS_PROXY.
	transport.Proxy = nil
	if strings.TrimSpace(proxyURL) == "" {
		return transport, nil
	}
	parsed, err := url.Parse(proxyURL)
	if err != nil {
		return nil, ErrInvalidProxyURL
	}
	scheme := strings.ToLower(parsed.Scheme)
	if (scheme != "http" && scheme != "https") || parsed.Host == "" || parsed.Hostname() == "" {
		return nil, ErrInvalidProxyURL
	}
	transport.Proxy = http.ProxyURL(parsed)
	return transport, nil
}

type innerTubeContext struct {
	Client innerTubeClient `json:"client"`
}

type innerTubeClient struct {
	ClientName        string `json:"clientName"`
	ClientVersion     string `json:"clientVersion"`
	HL                string `json:"hl,omitempty"`
	GL                string `json:"gl,omitempty"`
	DeviceMake        string `json:"deviceMake,omitempty"`
	DeviceModel       string `json:"deviceModel,omitempty"`
	AndroidSDKVersion int    `json:"androidSdkVersion,omitempty"`
	OSName            string `json:"osName,omitempty"`
	OSVersion         string `json:"osVersion,omitempty"`
}

type searchRequest struct {
	Context innerTubeContext `json:"context"`
	Query   string           `json:"query"`
	Params  string           `json:"params"`
}

type playerRequest struct {
	Context        innerTubeContext `json:"context"`
	VideoID        string           `json:"videoId"`
	ContentCheckOk bool             `json:"contentCheckOk"`
	RacyCheckOk    bool             `json:"racyCheckOk"`
}

type thumbnail struct {
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

type textRun struct {
	Text               string `json:"text"`
	NavigationEndpoint struct {
		WatchEndpoint struct {
			VideoID string `json:"videoId"`
		} `json:"watchEndpoint"`
	} `json:"navigationEndpoint"`
}

type flexColumn struct {
	MusicResponsiveListItemFlexColumnRenderer struct {
		Text struct {
			Runs []textRun `json:"runs"`
		} `json:"text"`
	} `json:"musicResponsiveListItemFlexColumnRenderer"`
}

type musicResponsiveListItemRenderer struct {
	Thumbnail struct {
		MusicThumbnailRenderer struct {
			Thumbnail struct {
				Thumbnails []thumbnail `json:"thumbnails"`
			} `json:"thumbnail"`
		} `json:"musicThumbnailRenderer"`
	} `json:"thumbnail"`
	FlexColumns      []flexColumn `json:"flexColumns"`
	PlaylistItemData struct {
		VideoID string `json:"videoId"`
	} `json:"playlistItemData"`
}

type sectionListRenderer struct {
	Contents []struct {
		MusicShelfRenderer struct {
			Contents []struct {
				MusicResponsiveListItemRenderer musicResponsiveListItemRenderer `json:"musicResponsiveListItemRenderer"`
			} `json:"contents"`
		} `json:"musicShelfRenderer"`
	} `json:"contents"`
}

type searchResponse struct {
	Contents struct {
		TabbedSearchResultsRenderer struct {
			Tabs []struct {
				TabRenderer struct {
					Content struct {
						SectionListRenderer sectionListRenderer `json:"sectionListRenderer"`
					} `json:"content"`
				} `json:"tabRenderer"`
			} `json:"tabs"`
		} `json:"tabbedSearchResultsRenderer"`
		SectionListRenderer sectionListRenderer `json:"sectionListRenderer"`
	} `json:"contents"`
}

// Search calls YouTube Music WEB_REMIX search with the music_songs filter.
func (c *Client) Search(ctx context.Context, query string) ([]Track, error) {
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return nil, ErrEmptyQuery
	}
	payload := searchRequest{
		Context: innerTubeContext{Client: innerTubeClient{
			ClientName:    "WEB_REMIX",
			ClientVersion: webRemixClientVersion,
			HL:            "en",
			GL:            "US",
		}},
		Query:  trimmed,
		Params: musicSongsParams,
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal youtube search request: %w", err)
	}
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		c.musicBaseURL+"/youtubei/v1/search?prettyPrint=false",
		bytes.NewReader(data),
	)
	if err != nil {
		return nil, fmt.Errorf("build youtube search request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", webUserAgent)
	req.Header.Set("X-YouTube-Client-Name", "67")
	req.Header.Set("X-YouTube-Client-Version", webRemixClientVersion)
	req.Header.Set("Origin", "https://music.youtube.com")
	req.Header.Set("Referer", "https://music.youtube.com/")

	resp, err := c.apiClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("youtube search request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &UpstreamError{
			Operation:  "search",
			StatusCode: resp.StatusCode,
			Message:    readErrorBody(resp.Body),
		}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxInnerTubeResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("read youtube search response: %w", err)
	}
	var parsed searchResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, &UpstreamError{Operation: "search", Message: "invalid JSON response"}
	}
	return parseSearchResponse(parsed), nil
}

func parseSearchResponse(parsed searchResponse) []Track {
	sections := make([]sectionListRenderer, 0, 2)
	for _, tab := range parsed.Contents.TabbedSearchResultsRenderer.Tabs {
		sections = append(sections, tab.TabRenderer.Content.SectionListRenderer)
	}
	sections = append(sections, parsed.Contents.SectionListRenderer)

	tracks := make([]Track, 0)
	seen := make(map[string]struct{})
	for _, section := range sections {
		for _, content := range section.Contents {
			for _, shelfItem := range content.MusicShelfRenderer.Contents {
				track, ok := mapSearchItem(shelfItem.MusicResponsiveListItemRenderer)
				if !ok {
					continue
				}
				if _, duplicate := seen[track.VideoID]; duplicate {
					continue
				}
				seen[track.VideoID] = struct{}{}
				tracks = append(tracks, track)
			}
		}
	}
	return tracks
}

func mapSearchItem(item musicResponsiveListItemRenderer) (Track, bool) {
	if len(item.FlexColumns) == 0 {
		return Track{}, false
	}
	firstRuns := item.FlexColumns[0].MusicResponsiveListItemFlexColumnRenderer.Text.Runs
	title := strings.TrimSpace(joinRunText(firstRuns))
	if title == "" {
		return Track{}, false
	}
	videoID := strings.TrimSpace(item.PlaylistItemData.VideoID)
	if videoID == "" {
		for _, column := range item.FlexColumns {
			for _, run := range column.MusicResponsiveListItemFlexColumnRenderer.Text.Runs {
				if candidate := strings.TrimSpace(run.NavigationEndpoint.WatchEndpoint.VideoID); candidate != "" {
					videoID = candidate
					break
				}
			}
			if videoID != "" {
				break
			}
		}
	}
	if videoID == "" {
		return Track{}, false
	}

	artist := ""
	durationSec := 0
	if len(item.FlexColumns) > 1 {
		runs := item.FlexColumns[1].MusicResponsiveListItemFlexColumnRenderer.Text.Runs
		parts := make([]string, 0, len(runs))
		for _, run := range runs {
			text := strings.TrimSpace(run.Text)
			if text == "" || text == "•" {
				continue
			}
			if seconds, ok := parseDuration(text); ok {
				durationSec = seconds
				continue
			}
			parts = append(parts, text)
		}
		if len(parts) > 0 {
			artist = parts[0]
		}
	}
	if artist == "" {
		artist = "Unknown artist"
	}

	return Track{
		VideoID:     videoID,
		Title:       title,
		Artist:      artist,
		DurationSec: durationSec,
		CoverURL:    bestThumbnail(item.Thumbnail.MusicThumbnailRenderer.Thumbnail.Thumbnails),
	}, true
}

func joinRunText(runs []textRun) string {
	var builder strings.Builder
	for _, run := range runs {
		builder.WriteString(run.Text)
	}
	return builder.String()
}

func parseDuration(raw string) (int, bool) {
	parts := strings.Split(strings.TrimSpace(raw), ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, false
	}
	total := 0
	for _, part := range parts {
		if part == "" || len(part) > 2 {
			return 0, false
		}
		value, err := strconv.Atoi(part)
		if err != nil || value < 0 {
			return 0, false
		}
		total = total*60 + value
	}
	return total, true
}

func bestThumbnail(thumbnails []thumbnail) string {
	bestURL := ""
	bestArea := -1
	for _, image := range thumbnails {
		imageURL := strings.TrimSpace(image.URL)
		if imageURL == "" {
			continue
		}
		area := image.Width * image.Height
		if area >= bestArea {
			bestArea = area
			bestURL = imageURL
		}
	}
	return bestURL
}

type playerFormat struct {
	Itag           int    `json:"itag"`
	URL            string `json:"url"`
	MimeType       string `json:"mimeType"`
	Bitrate        int    `json:"bitrate"`
	AverageBitrate int    `json:"averageBitrate"`
	ContentLength  string `json:"contentLength"`
}

type playerResponse struct {
	PlayabilityStatus struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
	} `json:"playabilityStatus"`
	StreamingData struct {
		AdaptiveFormats []playerFormat `json:"adaptiveFormats"`
	} `json:"streamingData"`
}

// ResolveAudioStream resolves and caches a progressive audio stream URL.
func (c *Client) ResolveAudioStream(ctx context.Context, videoID string) (AudioStream, error) {
	trimmed := strings.TrimSpace(videoID)
	if trimmed == "" {
		return AudioStream{}, ErrEmptyVideoID
	}
	if stream, ok := c.cachedStream(trimmed); ok {
		return stream, nil
	}
	stream, err := c.fetchPlayer(ctx, trimmed)
	if err != nil {
		return AudioStream{}, err
	}
	c.storeStream(trimmed, stream)
	return stream, nil
}

func (c *Client) fetchPlayer(ctx context.Context, videoID string) (AudioStream, error) {
	var lastErr error
	for _, profile := range playerProfiles {
		stream, err := c.fetchPlayerWithProfile(ctx, videoID, profile)
		if err == nil {
			return stream, nil
		}
		lastErr = err
	}
	c.recordResolveError()
	if lastErr == nil {
		lastErr = ErrNoAudioStream
	}
	return AudioStream{}, lastErr
}

func (c *Client) fetchPlayerWithProfile(
	ctx context.Context,
	videoID string,
	profile playerProfile,
) (AudioStream, error) {
	payload := playerRequest{
		Context:        innerTubeContext{Client: profile.client},
		VideoID:        videoID,
		ContentCheckOk: true,
		RacyCheckOk:    true,
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return AudioStream{}, fmt.Errorf("marshal youtube player request: %w", err)
	}
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		c.playerBaseURL+"/youtubei/v1/player?prettyPrint=false",
		bytes.NewReader(data),
	)
	if err != nil {
		return AudioStream{}, fmt.Errorf("build youtube player request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", profile.userAgent)
	req.Header.Set("X-YouTube-Client-Name", profile.clientID)
	req.Header.Set("X-YouTube-Client-Version", profile.client.ClientVersion)
	req.Header.Set("X-Goog-Api-Format-Version", "2")
	req.Header.Set("Origin", "https://www.youtube.com")

	resp, err := c.apiClient.Do(req)
	if err != nil {
		return AudioStream{}, fmt.Errorf("youtube player request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return AudioStream{}, &UpstreamError{
			Operation:  "player",
			StatusCode: resp.StatusCode,
			Message:    readErrorBody(resp.Body),
		}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxInnerTubeResponseBytes))
	if err != nil {
		return AudioStream{}, fmt.Errorf("read youtube player response: %w", err)
	}
	var parsed playerResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return AudioStream{}, &UpstreamError{Operation: "player", Message: "invalid JSON response"}
	}
	status := strings.TrimSpace(parsed.PlayabilityStatus.Status)
	if status != "" && !strings.EqualFold(status, "OK") {
		return AudioStream{}, &PlayabilityError{
			VideoID: videoID,
			Status:  status,
			Reason:  strings.TrimSpace(parsed.PlayabilityStatus.Reason),
		}
	}
	selected, ok := selectBestAudioFormat(parsed.StreamingData.AdaptiveFormats)
	if !ok {
		return AudioStream{}, ErrNoAudioStream
	}
	contentLength, _ := strconv.ParseInt(strings.TrimSpace(selected.ContentLength), 10, 64)
	return AudioStream{
		URL:           selected.URL,
		MimeType:      selected.MimeType,
		Bitrate:       selected.Bitrate,
		Itag:          selected.Itag,
		ContentLength: contentLength,
		userAgent:     profile.userAgent,
	}, nil
}

// OpenAudioStream resolves the stream and performs the upstream GET with the
// client's Range header. googlevideo.com can temporarily answer individual
// bounded ranges with 403/410 even for freshly resolved URLs, so those
// responses invalidate the cache and retry with a fresh player resolve and
// exponential backoff. Transient 429/5xx and transport failures reuse the
// current URL with the same bounded backoff.
func (c *Client) OpenAudioStream(
	ctx context.Context,
	videoID string,
	rangeHeader string,
) (*StreamResponse, error) {
	trimmed := strings.TrimSpace(videoID)
	if trimmed == "" {
		return nil, ErrEmptyVideoID
	}
	stream, err := c.resolveStreamWithRetry(ctx, trimmed)
	if err != nil {
		return nil, err
	}

	needsFreshResolve := false
	var lastErr error
	for attempt := 1; attempt <= maxStreamAttempts; attempt++ {
		if attempt > 1 {
			if backoffErr := waitBackoff(ctx, c.streamRetryDelay(attempt)); backoffErr != nil {
				return nil, backoffErr
			}
			if needsFreshResolve {
				fresh, resolveErr := c.resolveStreamWithRetry(ctx, trimmed)
				if resolveErr != nil {
					return nil, resolveErr
				}
				stream = fresh
				needsFreshResolve = false
			}
		}
		resp, doErr := c.doUpstream(ctx, stream, rangeHeader)
		if doErr != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			lastErr = doErr
			if attempt < maxStreamAttempts {
				continue
			}
			break
		}
		if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusPartialContent {
			return streamResponseFrom(resp, stream.MimeType), nil
		}

		status := resp.StatusCode
		body := readErrorBody(resp.Body)
		drainAndClose(resp.Body)
		lastErr = &UpstreamError{Operation: "stream", StatusCode: status, Message: body}

		if status == http.StatusForbidden || status == http.StatusGone {
			c.invalidate(trimmed)
			needsFreshResolve = true
			if attempt == maxStreamAttempts {
				break
			}
			continue
		}

		if !isRetryableStreamStatus(status) || attempt == maxStreamAttempts {
			break
		}
	}

	c.recordResolveError()
	if lastErr == nil {
		lastErr = &UpstreamError{Operation: "stream", Message: "audio stream open failed"}
	}
	return nil, lastErr
}

func (c *Client) resolveStreamWithRetry(
	ctx context.Context,
	videoID string,
) (AudioStream, error) {
	const maxAttempts = 2
	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		stream, err := c.ResolveAudioStream(ctx, videoID)
		if err == nil {
			return stream, nil
		}
		if ctx.Err() != nil {
			return AudioStream{}, ctx.Err()
		}
		lastErr = err
		if attempt >= maxAttempts || !isRetryableResolveError(err) {
			break
		}
		if backoffErr := waitBackoff(ctx, resolveRetryBaseDelay); backoffErr != nil {
			return AudioStream{}, backoffErr
		}
	}
	return AudioStream{}, lastErr
}

func isRetryableStreamStatus(status int) bool {
	switch status {
	case http.StatusTooManyRequests,
		http.StatusRequestTimeout,
		http.StatusInternalServerError,
		http.StatusBadGateway,
		http.StatusServiceUnavailable,
		http.StatusGatewayTimeout:
		return true
	default:
		return false
	}
}

func isRetryableResolveError(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	if errors.Is(err, ErrEmptyVideoID) || errors.Is(err, ErrNoAudioStream) {
		return false
	}
	var playability *PlayabilityError
	if errors.As(err, &playability) {
		return false
	}
	var upstream *UpstreamError
	if errors.As(err, &upstream) {
		if upstream.StatusCode == 0 {
			return true
		}
		return isRetryableStreamStatus(upstream.StatusCode)
	}
	return true
}

func (c *Client) streamRetryDelay(attempt int) time.Duration {
	index := attempt - 2
	var delay time.Duration
	if index >= 0 && index < len(c.streamRetryDelays) {
		delay = c.streamRetryDelays[index]
	} else if len(c.streamRetryDelays) > 0 {
		delay = c.streamRetryDelays[len(c.streamRetryDelays)-1]
	} else {
		exponent := attempt - 2
		if exponent < 0 {
			exponent = 0
		}
		if exponent > 4 {
			exponent = 4
		}
		delay = defaultStreamRetryBase << exponent
	}
	if delay > streamRetryBackoffLimit {
		delay = streamRetryBackoffLimit
	}
	if delay < 10*time.Millisecond {
		return delay
	}
	// ±20% jitter prevents concurrent chunk retries from hammering the same
	// googlevideo edge in lockstep.
	span := int64(delay) / 5
	if span <= 0 {
		return delay
	}
	offset := rand.Int64N(span*2+1) - span
	jittered := delay + time.Duration(offset)
	if jittered < 0 {
		return 0
	}
	return jittered
}

func waitBackoff(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (c *Client) doUpstream(ctx context.Context, stream AudioStream, rangeHeader string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, stream.URL, nil)
	if err != nil {
		return nil, fmt.Errorf("build googlevideo request: %w", err)
	}
	userAgent := stream.userAgent
	if userAgent == "" {
		userAgent = androidVRUserAgent
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Range", boundedUpstreamRange(rangeHeader, stream.ContentLength))
	resp, err := c.streamClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("googlevideo request: %w", err)
	}
	return resp, nil
}

// boundedUpstreamRange translates the client's Range header into a non-empty,
// bounded Range that googlevideo.com reliably accepts. Empty/open-ended client
// ranges (used by ExoPlayer for the first request and sequential reads) become
// a bounded chunk starting at the requested offset.
func boundedUpstreamRange(rangeHeader string, contentLength int64) string {
	start := int64(0)
	end := int64(-1)
	value := strings.TrimSpace(rangeHeader)
	if strings.HasPrefix(strings.ToLower(value), "bytes=") {
		spec := strings.TrimSpace(value[len("bytes="):])
		if comma := strings.Index(spec, ","); comma >= 0 {
			spec = strings.TrimSpace(spec[:comma])
		}
		parts := strings.SplitN(spec, "-", 2)
		if len(parts) == 2 {
			if strings.TrimSpace(parts[0]) == "" {
				if suffix, err := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64); err == nil &&
					suffix > 0 && contentLength > 0 {
					start = contentLength - suffix
					if start < 0 {
						start = 0
					}
					end = contentLength - 1
				}
			} else if parsedStart, err := strconv.ParseInt(strings.TrimSpace(parts[0]), 10, 64); err == nil &&
				parsedStart >= 0 {
				start = parsedStart
				if strings.TrimSpace(parts[1]) != "" {
					if parsedEnd, endErr := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64); endErr == nil &&
						parsedEnd >= start {
						end = parsedEnd
					}
				}
			}
		}
	}
	maxEnd := start + streamChunkBytes - 1
	if end < 0 || end > maxEnd {
		end = maxEnd
	}
	if contentLength > 0 && end >= contentLength {
		end = contentLength - 1
	}
	if end < start {
		end = start
	}
	return fmt.Sprintf("bytes=%d-%d", start, end)
}

func streamResponseFrom(resp *http.Response, fallbackMimeType string) *StreamResponse {
	contentType := resp.Header.Get("Content-Type")
	if contentType == "" {
		contentType = fallbackMimeType
	}
	acceptRanges := resp.Header.Get("Accept-Ranges")
	if acceptRanges == "" {
		acceptRanges = "bytes"
	}
	return &StreamResponse{
		Body:          resp.Body,
		StatusCode:    resp.StatusCode,
		ContentType:   contentType,
		ContentLength: resp.ContentLength,
		ContentRange:  resp.Header.Get("Content-Range"),
		AcceptRanges:  acceptRanges,
	}
}

func (c *Client) cachedStream(videoID string) (AudioStream, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.cache[videoID]
	if !ok {
		return AudioStream{}, false
	}
	if !c.now().Before(entry.expiresAt) {
		delete(c.cache, videoID)
		return AudioStream{}, false
	}
	return entry.stream, true
}

func (c *Client) storeStream(videoID string, stream AudioStream) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cache[videoID] = cachedStream{
		stream:    stream,
		expiresAt: c.now().Add(c.cacheTTL),
	}
}

func (c *Client) invalidate(videoID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.cache, videoID)
}

func (c *Client) recordResolveError() {
	if c.metrics != nil {
		c.metrics.IncYouTubeResolveError()
	}
}

func readErrorBody(body io.Reader) string {
	if body == nil {
		return ""
	}
	data, err := io.ReadAll(io.LimitReader(body, maxErrorBodyBytes))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func drainAndClose(body io.ReadCloser) {
	if body == nil {
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(body, maxErrorBodyBytes))
	_ = body.Close()
}
