package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"music-player-backend/internal/domain"
	"music-player-backend/internal/lyrics"
)

// LyricsService loads lyrics for a canonical track.
type LyricsService interface {
	GetLyrics(ctx context.Context, trackID uuid.UUID) (domain.TrackLyrics, error)
}

// LyricsHandler serves the track lyrics endpoint. The caller must mount
// RegisterRoutes behind bearer authentication; the handler additionally
// verifies that an authenticated principal is present in the request context.
type LyricsHandler struct {
	service LyricsService
	logger  *slog.Logger
}

// NewLyricsHandler creates a handler backed by service.
func NewLyricsHandler(service LyricsService, logger *slog.Logger) *LyricsHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &LyricsHandler{
		service: service,
		logger:  logger,
	}
}

type trackLyricsResponse struct {
	TrackID      string `json:"track_id"`
	SyncedLyrics string `json:"synced_lyrics"`
	PlainLyrics  string `json:"plain_lyrics"`
	Instrumental bool   `json:"instrumental"`
}

// RegisterRoutes mounts the lyrics route on r at
// GET /api/v1/tracks/{id}/lyrics.
func (h *LyricsHandler) RegisterRoutes(r chi.Router) {
	r.Get("/api/v1/tracks/{id}/lyrics", h.handleGetLyrics)
}

func (h *LyricsHandler) handleGetLyrics(w http.ResponseWriter, r *http.Request) {
	if _, ok := principalFromContext(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Unauthorized")
		return
	}

	trackID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil || trackID == uuid.Nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "track id must be a valid UUID")
		return
	}

	if h.service == nil {
		h.logger.Error("lyrics request failed", "error", "lyrics service is not configured")
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
		return
	}

	result, err := h.service.GetLyrics(r.Context(), trackID)
	if err != nil {
		h.handleError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, trackLyricsResponse{
		TrackID:      trackID.String(),
		SyncedLyrics: result.SyncedLyrics,
		PlainLyrics:  result.PlainLyrics,
		Instrumental: result.Instrumental,
	})
}

func (h *LyricsHandler) handleError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrValidation):
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
	case errors.Is(err, domain.ErrTrackNotFound):
		writeError(w, http.StatusNotFound, "TRACK_NOT_FOUND", "Track not found")
	case errors.Is(err, lyrics.ErrProviderUnavailable):
		writeError(
			w,
			http.StatusBadGateway,
			"LYRICS_PROVIDER_UNAVAILABLE",
			"Lyrics provider is unavailable",
		)
	default:
		h.logger.Error("lyrics request failed", "error", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
	}
}
