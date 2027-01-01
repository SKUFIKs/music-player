package recommendation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"music-player-backend/internal/domain"
)

const (
	defaultDeezerBaseURL      = "https://api.deezer.com"
	defaultDeezerTimeout      = 5 * time.Second
	defaultDeezerMinInterval  = 350 * time.Millisecond
	maxDeezerResponseBytes    = 4 << 20
	deezerExternalAPIProvider = "deezer"
)

var (
	ErrDeezerNotFound = errors.New("deezer resource not found")
)

// DeezerClientConfig configures the Deezer Public API HTTP client.
type DeezerClientConfig struct {
	BaseURL     string
	ProxyURL    string
	Timeout     time.Duration
	HTTPClient  *http.Client
	MinInterval time.Duration
	Metrics     Metrics
}

// DeezerArtist is the subset of a Deezer artist object we need.
type DeezerArtist struct {
	ID   int64
	Name string
}

// DeezerTrack is the subset of a Deezer track object we need.
type DeezerTrack struct {
	ID          int64
	Title       string
	DurationSec int
	ArtistName  string
	CoverURL    string
}

// DeezerClient talks to the keyless Deezer Public API with serialized,
// rate-limited requests and an optional HTTP proxy.
type DeezerClient struct {
	baseURL     string
	client      *http.Client
	minInterval time.Duration
	metrics     Metrics

	rateMu      sync.Mutex
	nextAllowed time.Time
}

// NewDeezerClient creates a configured client.
func NewDeezerClient(cfg DeezerClientConfig) (*DeezerClient, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if baseURL == "" {
		baseURL = defaultDeezerBaseURL
	}
	parsedBase, err := url.Parse(baseURL)
	if err != nil || (parsedBase.Scheme != "http" && parsedBase.Scheme != "https") || parsedBase.Host == "" {
		return nil, errors.New("deezer base URL must be a valid http or https URL")
	}

	var proxyURL *url.URL
	if rawProxy := strings.TrimSpace(cfg.ProxyURL); rawProxy != "" {
		proxyURL, err = url.Parse(rawProxy)
		if err != nil ||
			(proxyURL.Scheme != "http" && proxyURL.Scheme != "https") ||
			proxyURL.Host == "" ||
			proxyURL.Hostname() == "" {
			return nil, errors.New("deezer proxy must be a valid http or https URL")
		}
	}

	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultDeezerTimeout
	}
	minInterval := cfg.MinInterval
	if minInterval <= 0 {
		minInterval = defaultDeezerMinInterval
	}
	metrics := cfg.Metrics
	if metrics == nil {
		metrics = noopMetrics{}
	}

	var httpClient http.Client
	if cfg.HTTPClient != nil {
		httpClient = *cfg.HTTPClient
	}
	httpClient.Timeout = timeout

	if proxyURL != nil {
		var transport *http.Transport
		if existing, ok := httpClient.Transport.(*http.Transport); ok && existing != nil {
			transport = existing.Clone()
		} else if httpClient.Transport == nil {
			if defaultTransport, ok := http.DefaultTransport.(*http.Transport); ok {
				transport = defaultTransport.Clone()
			} else {
				transport = &http.Transport{}
			}
		} else {
			transport = &http.Transport{}
		}
		transport.Proxy = http.ProxyURL(proxyURL)
		httpClient.Transport = transport
	} else if httpClient.Transport == nil {
		httpClient.Transport = http.DefaultTransport
	}

	return &DeezerClient{
		baseURL:     baseURL,
		client:      &httpClient,
		minInterval: minInterval,
		metrics:     metrics,
	}, nil
}

// SearchArtist resolves an artist name to the best Deezer artist id.
func (c *DeezerClient) SearchArtist(ctx context.Context, artist string) (DeezerArtist, error) {
	query := url.Values{}
	query.Set("q", artist)
	query.Set("limit", "5")

	var payload struct {
		Data []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"data"`
	}
	if err := c.getJSON(ctx, "/search/artist", query, &payload); err != nil {
		return DeezerArtist{}, err
	}
	want := domain.NormalizeArtist(artist)
	var first DeezerArtist
	for _, item := range payload.Data {
		if item.ID <= 0 || strings.TrimSpace(item.Name) == "" {
			continue
		}
		candidate := DeezerArtist{ID: item.ID, Name: strings.TrimSpace(item.Name)}
		if first.ID == 0 {
			first = candidate
		}
		if domain.NormalizeArtist(item.Name) == want {
			return candidate, nil
		}
	}
	if first.ID != 0 {
		return first, nil
	}
	return DeezerArtist{}, ErrDeezerNotFound
}

// RelatedArtists returns related artists for a Deezer artist id.
func (c *DeezerClient) RelatedArtists(ctx context.Context, artistID int64) ([]DeezerArtist, error) {
	if artistID <= 0 {
		return nil, domain.ErrValidation
	}
	query := url.Values{}
	query.Set("limit", "10")

	var payload struct {
		Data []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"data"`
	}
	path := "/artist/" + strconv.FormatInt(artistID, 10) + "/related"
	if err := c.getJSON(ctx, path, query, &payload); err != nil {
		return nil, err
	}
	out := make([]DeezerArtist, 0, len(payload.Data))
	for _, item := range payload.Data {
		if item.ID <= 0 || strings.TrimSpace(item.Name) == "" {
			continue
		}
		out = append(out, DeezerArtist{ID: item.ID, Name: strings.TrimSpace(item.Name)})
	}
	return out, nil
}

// ArtistTopTracks returns top tracks for a Deezer artist id.
func (c *DeezerClient) ArtistTopTracks(ctx context.Context, artistID int64, limit int) ([]DeezerTrack, error) {
	if artistID <= 0 {
		return nil, domain.ErrValidation
	}
	if limit <= 0 {
		limit = 5
	}
	query := url.Values{}
	query.Set("limit", strconv.Itoa(limit))

	path := "/artist/" + strconv.FormatInt(artistID, 10) + "/top"
	tracks, err := c.fetchTracks(ctx, path, query)
	if err != nil {
		return nil, err
	}
	return tracks, nil
}

// ChartTracks returns the current Deezer tracks chart.
func (c *DeezerClient) ChartTracks(ctx context.Context) ([]ChartTrack, error) {
	query := url.Values{}
	query.Set("limit", "20")
	tracks, err := c.fetchTracks(ctx, "/chart/0/tracks", query)
	if err != nil {
		return nil, err
	}
	out := make([]ChartTrack, 0, len(tracks))
	for _, track := range tracks {
		out = append(out, ChartTrack{
			ExternalID:  strconv.FormatInt(track.ID, 10),
			Artist:      track.ArtistName,
			Title:       track.Title,
			DurationSec: track.DurationSec,
			CoverURL:    track.CoverURL,
		})
	}
	return out, nil
}

func (c *DeezerClient) fetchTracks(
	ctx context.Context,
	path string,
	query url.Values,
) ([]DeezerTrack, error) {
	var payload struct {
		Data []deezerTrackPayload `json:"data"`
	}
	if err := c.getJSON(ctx, path, query, &payload); err != nil {
		return nil, err
	}
	out := make([]DeezerTrack, 0, len(payload.Data))
	for _, raw := range payload.Data {
		if raw.ID <= 0 || strings.TrimSpace(raw.Title) == "" {
			continue
		}
		out = append(out, DeezerTrack{
			ID:          raw.ID,
			Title:       strings.TrimSpace(raw.Title),
			DurationSec: raw.Duration,
			ArtistName:  strings.TrimSpace(raw.Artist.Name),
			CoverURL:    raw.coverURL(),
		})
	}
	return out, nil
}

type deezerTrackPayload struct {
	ID       int64  `json:"id"`
	Title    string `json:"title"`
	Duration int    `json:"duration"`
	Artist   struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"artist"`
	Album struct {
		CoverXlarge string `json:"cover_xl"`
		CoverBig    string `json:"cover_big"`
		CoverMedium string `json:"cover_medium"`
		CoverSmall  string `json:"cover_small"`
	} `json:"album"`
}

func (t deezerTrackPayload) coverURL() string {
	for _, candidate := range []string{
		t.Album.CoverXlarge,
		t.Album.CoverBig,
		t.Album.CoverMedium,
		t.Album.CoverSmall,
	} {
		if value := strings.TrimSpace(candidate); value != "" {
			return value
		}
	}
	return ""
}

func (c *DeezerClient) getJSON(
	ctx context.Context,
	path string,
	query url.Values,
	dst any,
) error {
	// Serialize every external request and pace request starts to at most
	// 1/minInterval requests per second.
	c.rateMu.Lock()
	defer c.rateMu.Unlock()

	if c.minInterval > 0 {
		now := time.Now()
		if c.nextAllowed.After(now) {
			timer := time.NewTimer(time.Until(c.nextAllowed))
			select {
			case <-ctx.Done():
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				c.metrics.RecordExternalAPIRequest(deezerExternalAPIProvider, "error")
				return errors.New("deezer request canceled")
			case <-timer.C:
			}
		}
		c.nextAllowed = time.Now().Add(c.minInterval)
	}

	requestURL := c.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		requestURL += "?" + encoded
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		c.metrics.RecordExternalAPIRequest(deezerExternalAPIProvider, "error")
		return errors.New("deezer request creation failed")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "MusicPlayerBackend/1.0")

	resp, err := c.client.Do(req)
	if err != nil {
		c.metrics.RecordExternalAPIRequest(deezerExternalAPIProvider, "error")
		// Do not include the request URL or proxy details in returned errors.
		return errors.New("deezer request failed")
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	c.metrics.RecordExternalAPIRequest(
		deezerExternalAPIProvider,
		strconv.Itoa(resp.StatusCode),
	)
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxDeezerResponseBytes))
	if err != nil {
		return fmt.Errorf("deezer response read failed: status %d", resp.StatusCode)
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("deezer request failed: status %d", resp.StatusCode)
	}

	var envelope struct {
		Error *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return fmt.Errorf("deezer response decode failed: status %d", resp.StatusCode)
	}
	if envelope.Error != nil {
		return fmt.Errorf("deezer API error: code %d", envelope.Error.Code)
	}
	if err := json.Unmarshal(body, dst); err != nil {
		return fmt.Errorf("deezer response decode failed: status %d", resp.StatusCode)
	}
	return nil
}
