package httpapi

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
)

var allowedCoverHostSuffixes = []string{
	"ytimg.com",
	"googleusercontent.com",
	"ggpht.com",
	"dzcdn.net",
}

var errCoverHostNotAllowed = errors.New("cover host is not allowed")

func allowedCoverHost(host string) bool {
	normalized := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if normalized == "" {
		return false
	}
	for _, suffix := range allowedCoverHostSuffixes {
		if normalized == suffix || strings.HasSuffix(normalized, "."+suffix) {
			return true
		}
	}
	return false
}

func parseAllowedCoverURL(raw string) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, errCoverHostNotAllowed
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, errCoverHostNotAllowed
	}
	if parsed.User != nil || parsed.Hostname() == "" {
		return nil, errCoverHostNotAllowed
	}
	if !allowedCoverHost(parsed.Hostname()) {
		return nil, errCoverHostNotAllowed
	}
	return parsed, nil
}

func requestBaseURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if forwarded := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0]); forwarded == "http" || forwarded == "https" {
		scheme = forwarded
	}
	host := strings.TrimSpace(r.Host)
	if host == "" {
		host = "localhost"
	}
	return scheme + "://" + host
}

func coverProxyURLForBase(baseURL, raw string) string {
	return strings.TrimRight(baseURL, "/") + "/api/v1/covers?u=" + url.QueryEscape(raw)
}

// coverProxyURL rewrites an allowlisted external cover URL to the backend
// cover proxy. Unsupported hosts are returned unchanged so legacy metadata is
// not lost; already-proxied URLs are normalized to the current request host.
func coverProxyURL(r *http.Request, raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if parsed, err := url.Parse(trimmed); err == nil &&
		strings.HasSuffix(parsed.Path, "/api/v1/covers") {
		if inner := strings.TrimSpace(parsed.Query().Get("u")); inner != "" {
			if _, innerErr := parseAllowedCoverURL(inner); innerErr == nil {
				return coverProxyURLForBase(requestBaseURL(r), inner)
			}
			return trimmed
		}
	}
	if _, err := parseAllowedCoverURL(trimmed); err != nil {
		return raw
	}
	return coverProxyURLForBase(requestBaseURL(r), trimmed)
}

// unwrapCoverProxyURL returns the underlying external URL when the client
// sends back a cover URL previously rewritten by coverProxyURL.
func unwrapCoverProxyURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if parsed, err := url.Parse(trimmed); err == nil &&
		strings.HasSuffix(parsed.Path, "/api/v1/covers") {
		if inner := strings.TrimSpace(parsed.Query().Get("u")); inner != "" {
			return inner
		}
	}
	return raw
}
