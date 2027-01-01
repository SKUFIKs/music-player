package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"music-player-backend/internal/domain"
	"music-player-backend/internal/youtube"
)

var youtubeVideoIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

const maxConcurrentAudioStreams = 64

type searchTracksResponse struct {
	Items []youtube.Track `json:"items"`
}

// trackStreamStore is an optional extension implemented by postgres.Store.
type trackStreamStore interface {
	GetTrack(ctx context.Context, trackID uuid.UUID) (domain.Track, error)
	FindTrackSource(
		ctx context.Context,
		trackID uuid.UUID,
		provider domain.Provider,
	) (domain.TrackSource, error)
	AddTrackSource(
		ctx context.Context,
		trackID uuid.UUID,
		provider domain.Provider,
		externalID string,
	) error
}

func (a *api) handleSearch(w http.ResponseWriter, r *http.Request) {
	if _, ok := principalFromContext(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Unauthorized")
		return
	}
	if a.deps.YouTube == nil {
		writeError(w, http.StatusServiceUnavailable, "YOUTUBE_UNAVAILABLE", "YouTube client is not configured")
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if query == "" {
		a.handleError(w, validationError("q is required"))
		return
	}

	tracks, err := a.deps.YouTube.Search(r.Context(), query)
	if err != nil {
		a.logger.Warn("youtube search failed", "error", err)
		writeError(w, http.StatusBadGateway, "YOUTUBE_UPSTREAM_ERROR", "YouTube Music search failed")
		return
	}
	items := make([]youtube.Track, 0, len(tracks))
	for _, track := range tracks {
		track.CoverURL = coverProxyURL(r, track.CoverURL)
		items = append(items, track)
	}
	writeJSON(w, http.StatusOK, searchTracksResponse{Items: items})
}

func (a *api) handleStreamByVideoID(w http.ResponseWriter, r *http.Request) {
	if _, ok := principalFromContext(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Unauthorized")
		return
	}
	videoID := strings.TrimSpace(chi.URLParam(r, "videoId"))
	if !youtubeVideoIDPattern.MatchString(videoID) {
		a.handleError(w, validationError("video id is invalid"))
		return
	}
	a.relayAudioStream(w, r, videoID)
}

func (a *api) handleTrackStream(w http.ResponseWriter, r *http.Request) {
	if _, ok := principalFromContext(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Unauthorized")
		return
	}
	trackID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil || trackID == uuid.Nil {
		a.handleError(w, validationError("track id must be a valid UUID"))
		return
	}
	store, ok := a.deps.Store.(trackStreamStore)
	if !ok {
		a.logger.Error("music store does not implement track stream lookup")
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
		return
	}

	source, err := store.FindTrackSource(r.Context(), trackID, domain.ProviderYTMusic)
	switch {
	case err == nil:
		a.relayAudioStream(w, r, strings.TrimSpace(source.ExternalID))
		return
	case !errors.Is(err, domain.ErrTrackSourceNotFound):
		a.logger.Error("find track source failed", "error", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
		return
	}

	if a.deps.YouTube == nil {
		writeError(w, http.StatusServiceUnavailable, "YOUTUBE_UNAVAILABLE", "YouTube client is not configured")
		return
	}
	track, err := store.GetTrack(r.Context(), trackID)
	if errors.Is(err, domain.ErrTrackNotFound) {
		a.handleError(w, err)
		return
	}
	if err != nil {
		a.logger.Error("get track failed", "error", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
		return
	}

	query := strings.TrimSpace(track.Artist + " " + track.Title)
	candidates, err := a.deps.YouTube.Search(r.Context(), query)
	if err != nil {
		a.logger.Warn("youtube search failed for track stream", "track_id", trackID, "error", err)
		writeError(w, http.StatusBadGateway, "YOUTUBE_UPSTREAM_ERROR", "YouTube Music search failed")
		return
	}
	match, found := youtube.SelectBestMatch(
		track.Title,
		track.Artist,
		track.DurationSec,
		candidates,
	)
	if !found {
		writeError(
			w,
			http.StatusNotFound,
			"TRACK_SOURCE_NOT_FOUND",
			"No matching YouTube Music track found",
		)
		return
	}
	if err := store.AddTrackSource(
		r.Context(),
		trackID,
		domain.ProviderYTMusic,
		match.VideoID,
	); err != nil {
		if errors.Is(err, domain.ErrTrackNotFound) {
			a.handleError(w, err)
			return
		}
		// Saving the discovered source is best-effort: streaming can still
		// proceed using the resolved video id.
		a.logger.Warn(
			"persist auto-resolved track source failed",
			"track_id", trackID,
			"video_id", match.VideoID,
			"error", err,
		)
	}
	a.relayAudioStream(w, r, match.VideoID)
}

func (a *api) relayAudioStream(w http.ResponseWriter, r *http.Request, videoID string) {
	if !youtubeVideoIDPattern.MatchString(videoID) {
		a.handleError(w, validationError("video id is invalid"))
		return
	}
	if a.deps.YouTube == nil {
		writeError(w, http.StatusServiceUnavailable, "YOUTUBE_UNAVAILABLE", "YouTube client is not configured")
		return
	}
	if !a.acquireStreamSlot() {
		writeError(w, http.StatusTooManyRequests, "STREAM_LIMIT_REACHED", "Too many active audio streams")
		return
	}
	defer a.releaseStreamSlot()
	stream, err := a.deps.YouTube.OpenAudioStream(
		r.Context(),
		videoID,
		r.Header.Get("Range"),
	)
	if err != nil {
		a.logger.Warn("audio stream relay failed", "video_id", videoID, "error", err)
		if errors.Is(err, youtube.ErrEmptyVideoID) {
			a.handleError(w, validationError("video id is invalid"))
			return
		}
		writeError(
			w,
			http.StatusBadGateway,
			"YOUTUBE_UPSTREAM_ERROR",
			"Failed to open audio stream",
		)
		return
	}
	defer func() {
		_ = stream.Body.Close()
	}()

	// Long audio tracks must not be cut off by the server's global WriteTimeout.
	if controller := http.NewResponseController(w); controller != nil {
		_ = controller.SetWriteDeadline(time.Time{})
	}

	headers := w.Header()
	if stream.ContentType != "" {
		headers.Set("Content-Type", stream.ContentType)
	}
	if stream.ContentLength > 0 {
		headers.Set("Content-Length", strconv.FormatInt(stream.ContentLength, 10))
	}
	if stream.ContentRange != "" {
		headers.Set("Content-Range", stream.ContentRange)
	}
	headers.Set("Accept-Ranges", "bytes")
	headers.Set("Cache-Control", "no-store")
	w.WriteHeader(stream.StatusCode)

	a.deps.Metrics.IncStreamActiveConnections()
	defer a.deps.Metrics.DecStreamActiveConnections()

	writer := &streamCountingWriter{
		writer:  w,
		metrics: a.deps.Metrics,
	}
	if _, err := io.Copy(writer, stream.Body); err != nil && r.Context().Err() == nil {
		a.logger.Warn("audio stream relay interrupted", "video_id", videoID, "error", err)
	}
}

func (a *api) acquireStreamSlot() bool {
	if a.streamSlots == nil {
		return true
	}
	select {
	case a.streamSlots <- struct{}{}:
		return true
	default:
		return false
	}
}

func (a *api) releaseStreamSlot() {
	if a.streamSlots != nil {
		<-a.streamSlots
	}
}

type streamCountingWriter struct {
	writer  io.Writer
	metrics MetricsRecorder
}

func (w *streamCountingWriter) Write(p []byte) (int, error) {
	written, err := w.writer.Write(p)
	if written > 0 {
		w.metrics.AddStreamBytesProxied(int64(written))
	}
	return written, err
}
