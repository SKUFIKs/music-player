package httpapi

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const maxCoverBytes = 10 << 20

var defaultCoverHTTPClient = &http.Client{
	Timeout: 15 * time.Second,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many cover redirects")
		}
		if _, err := parseAllowedCoverURL(req.URL.String()); err != nil {
			return err
		}
		return nil
	},
}

func (a *api) handleCover(w http.ResponseWriter, r *http.Request) {
	if _, ok := principalFromContext(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Unauthorized")
		return
	}
	raw := strings.TrimSpace(r.URL.Query().Get("u"))
	if raw == "" {
		a.handleError(w, validationError("u is required"))
		return
	}
	target, err := parseAllowedCoverURL(raw)
	if err != nil {
		a.handleError(w, validationError("cover url host is not allowed"))
		return
	}

	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target.String(), nil)
	if err != nil {
		a.handleError(w, validationError("cover url is invalid"))
		return
	}
	req.Header.Set("User-Agent", "MusicPlayerBackend/1.0")
	req.Header.Set("Accept", "image/*,*/*;q=0.8")

	client := a.deps.CoverHTTPClient
	if client == nil {
		client = defaultCoverHTTPClient
	}
	resp, err := client.Do(req)
	if err != nil {
		a.logger.Warn("cover proxy request failed", "error", err)
		writeError(w, http.StatusBadGateway, "COVER_UPSTREAM_ERROR", "Failed to load cover")
		return
	}
	defer func() {
		_ = resp.Body.Close()
	}()
	if resp.StatusCode == http.StatusNotFound {
		writeError(w, http.StatusNotFound, "COVER_NOT_FOUND", "Cover not found")
		return
	}
	if resp.StatusCode != http.StatusOK {
		writeError(w, http.StatusBadGateway, "COVER_UPSTREAM_ERROR", "Failed to load cover")
		return
	}
	if resp.ContentLength > maxCoverBytes {
		writeError(w, http.StatusBadGateway, "COVER_UPSTREAM_ERROR", "Cover is too large")
		return
	}

	contentType := strings.TrimSpace(resp.Header.Get("Content-Type"))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "public, max-age=86400")
	if resp.ContentLength > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(resp.ContentLength, 10))
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, io.LimitReader(resp.Body, maxCoverBytes+1))
}
