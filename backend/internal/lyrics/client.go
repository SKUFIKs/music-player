package lyrics

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const maxLRCLIBResponseBytes = 2 << 20 // 2 MiB

// ClientOptions configures the LRCLIB client. BaseURL, Timeout, UserAgent and
// HTTPClient are optional. ProxyURL accepts an optional http:// or https://
// proxy URL; an empty value configures a direct connection without consulting
// environment proxy variables.
type ClientOptions struct {
	BaseURL    string
	ProxyURL   string
	HTTPClient *http.Client
	Timeout    time.Duration
	UserAgent  string
	Metrics    Metrics
}

// Client is an LRCLIB API client. It never logs request URLs, query values or
// response bodies, and sanitizes transport errors so they cannot leak URLs,
// query parameters or proxy credentials.
type Client struct {
	baseURL    *url.URL
	httpClient *http.Client
	userAgent  string
	metrics    Metrics
}

// NewClient validates options and creates an LRCLIB client. Invalid base or
// proxy URLs are rejected without echoing their raw values (which may contain
// credentials).
func NewClient(opts ClientOptions) (*Client, error) {
	baseRaw := strings.TrimSpace(opts.BaseURL)
	if baseRaw == "" {
		baseRaw = DefaultBaseURL
	}
	base, err := url.Parse(baseRaw)
	if err != nil || base.Hostname() == "" || (base.Scheme != "http" && base.Scheme != "https") {
		return nil, errors.New("lyrics: LRCLIB base URL must be an absolute http or https URL")
	}
	base.RawQuery = ""
	base.Fragment = ""

	var proxyURL *url.URL
	if rawProxy := strings.TrimSpace(opts.ProxyURL); rawProxy != "" {
		parsed, parseErr := url.Parse(rawProxy)
		if parseErr != nil || parsed.Hostname() == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return nil, errors.New("lyrics: external API proxy must be an http or https URL")
		}
		proxyURL = parsed
	}

	if opts.Timeout < 0 {
		return nil, errors.New("lyrics: HTTP timeout must not be negative")
	}

	client := &http.Client{}
	if opts.HTTPClient != nil {
		copied := *opts.HTTPClient
		client = &copied
	}

	switch {
	case opts.HTTPClient == nil:
		transport := cloneDefaultTransport()
		if proxyURL != nil {
			transport.Proxy = http.ProxyURL(proxyURL)
		} else {
			// Empty proxy configuration means a direct connection; do not
			// inherit HTTP_PROXY/HTTPS_PROXY from the environment.
			transport.Proxy = nil
		}
		client.Transport = transport
	case proxyURL != nil:
		switch tr := client.Transport.(type) {
		case nil:
			transport := cloneDefaultTransport()
			transport.Proxy = http.ProxyURL(proxyURL)
			client.Transport = transport
		case *http.Transport:
			cloned := tr.Clone()
			cloned.Proxy = http.ProxyURL(proxyURL)
			client.Transport = cloned
		default:
			return nil, errors.New("lyrics: cannot apply proxy to a custom HTTP transport")
		}
	}

	timeout := opts.Timeout
	if timeout == 0 {
		if client.Timeout > 0 {
			timeout = client.Timeout
		} else {
			timeout = DefaultTimeout
		}
	}
	client.Timeout = timeout

	userAgent := strings.TrimSpace(opts.UserAgent)
	if userAgent == "" {
		userAgent = DefaultUserAgent
	}

	return &Client{
		baseURL:    base,
		httpClient: client,
		userAgent:  userAgent,
		metrics:    opts.Metrics,
	}, nil
}

func cloneDefaultTransport() *http.Transport {
	if defaultTransport, ok := http.DefaultTransport.(*http.Transport); ok {
		return defaultTransport.Clone()
	}
	return &http.Transport{}
}

// Fetch requests lyrics from GET {baseURL}/api/get using artist_name,
// track_name and duration query parameters.
//
// HTTP 200 with a JSON object is a success (null lyric fields become empty
// strings). HTTP 404 is returned as a successful FetchResult with NotFound set
// and empty lyrics; callers cache it. Other HTTP statuses, transport errors,
// timeouts, oversized bodies and malformed JSON are returned as errors and
// recorded with status "error".
func (c *Client) Fetch(
	ctx context.Context,
	artist, title string,
	durationSec int,
) (FetchResult, error) {
	endpoint := *c.baseURL
	endpoint.Path = strings.TrimRight(c.baseURL.Path, "/") + "/api/get"
	endpoint.RawPath = ""

	query := url.Values{}
	query.Set("artist_name", artist)
	query.Set("track_name", title)
	query.Set("duration", strconv.Itoa(durationSec))
	endpoint.RawQuery = query.Encode()
	endpoint.Fragment = ""

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return FetchResult{}, errors.New("lrclib request could not be created")
	}
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		c.recordExternalAPI(externalAPIStatusError)
		return FetchResult{}, sanitizeTransportError(err)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	switch resp.StatusCode {
	case http.StatusOK:
		return c.decodeSuccessResponse(resp.Body)
	case http.StatusNotFound:
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		c.recordExternalAPI(externalAPIStatusNotFound)
		return FetchResult{
			SyncedLyrics: "",
			PlainLyrics:  "",
			Instrumental: false,
			NotFound:     true,
		}, nil
	default:
		// Do not read or log the response body: it is untrusted and may echo
		// request data.
		c.recordExternalAPI(externalAPIStatusError)
		return FetchResult{}, fmt.Errorf("lrclib returned HTTP status %d", resp.StatusCode)
	}
}

type lrclibResponse struct {
	SyncedLyrics *string `json:"syncedLyrics"`
	PlainLyrics  *string `json:"plainLyrics"`
	Instrumental bool    `json:"instrumental"`
}

func (c *Client) decodeSuccessResponse(body io.Reader) (FetchResult, error) {
	raw, err := io.ReadAll(io.LimitReader(body, maxLRCLIBResponseBytes+1))
	if err != nil {
		c.recordExternalAPI(externalAPIStatusError)
		return FetchResult{}, errors.New("lrclib response could not be read")
	}
	if len(raw) > maxLRCLIBResponseBytes {
		c.recordExternalAPI(externalAPIStatusError)
		return FetchResult{}, errors.New("lrclib response is too large")
	}

	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		c.recordExternalAPI(externalAPIStatusError)
		return FetchResult{}, errors.New("lrclib response is not a valid JSON object")
	}

	var payload lrclibResponse
	if err := json.Unmarshal(trimmed, &payload); err != nil {
		c.recordExternalAPI(externalAPIStatusError)
		return FetchResult{}, errors.New("lrclib response is not valid JSON")
	}

	result := FetchResult{Instrumental: payload.Instrumental}
	if payload.SyncedLyrics != nil {
		result.SyncedLyrics = *payload.SyncedLyrics
	}
	if payload.PlainLyrics != nil {
		result.PlainLyrics = *payload.PlainLyrics
	}
	c.recordExternalAPI(externalAPIStatusSuccess)
	return result, nil
}

func (c *Client) recordExternalAPI(status string) {
	if c.metrics != nil {
		c.metrics.RecordExternalAPIRequest(providerLRCLIB, status)
	}
}

// sanitizeTransportError strips *url.Error and underlying network details so
// errors cannot carry the request URL (including artist/title query values) or
// proxy credentials into logs. Timeout/cancellation sentinels are preserved.
func sanitizeTransportError(err error) error {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("lrclib request timed out: %w", context.DeadlineExceeded)
	case errors.Is(err, context.Canceled):
		return fmt.Errorf("lrclib request canceled: %w", context.Canceled)
	}

	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return fmt.Errorf("lrclib request timed out: %w", context.DeadlineExceeded)
	}

	return errors.New("lrclib request failed: network or transport error")
}
