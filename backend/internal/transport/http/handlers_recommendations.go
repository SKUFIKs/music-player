package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

// RecommendationService is the HTTP-facing recommendation service surface.
type RecommendationService interface {
	GenerateWave(ctx context.Context, userID uuid.UUID, limit int) (domain.RecommendationWave, error)
	IngestRelated(
		ctx context.Context,
		sourceTrackID uuid.UUID,
		provider domain.RecoProvider,
		items []domain.RelatedTrackInput,
	) (int, error)
	Stats(ctx context.Context, days int) (domain.RecoStats, error)
}

type recommendationHandler struct {
	service RecommendationService
	logger  *slog.Logger
}

type recommendationWaveResponse struct {
	BatchID   string                       `json:"batch_id"`
	ColdStart bool                         `json:"cold_start"`
	Items     []recommendationItemResponse `json:"items"`
}

type recommendationItemResponse struct {
	RecommendationID string                `json:"recommendation_id"`
	TrackID          *string               `json:"track_id"`
	Artist           string                `json:"artist"`
	Title            string                `json:"title"`
	DurationSec      int                   `json:"duration_sec"`
	CoverURL         string                `json:"cover_url"`
	SourceBucket     string                `json:"source_bucket"`
	GraphProvider    string                `json:"graph_provider"`
	Sources          []trackSourceResponse `json:"sources"`
}

type relatedRequest struct {
	Provider string               `json:"provider"`
	Items    []relatedItemRequest `json:"items"`
}

type relatedItemRequest struct {
	ExternalID  string `json:"external_id"`
	Artist      string `json:"artist"`
	Title       string `json:"title"`
	DurationSec int    `json:"duration_sec"`
	CoverURL    string `json:"cover_url"`
}

type relatedResponse struct {
	Ingested int `json:"ingested"`
}

type recoStatsResponse struct {
	Days   int                      `json:"days"`
	Groups []recoStatsGroupResponse `json:"groups"`
}

type recoStatsGroupResponse struct {
	SourceBucket   string  `json:"source_bucket"`
	GraphProvider  string  `json:"graph_provider"`
	Impressions    int     `json:"impressions"`
	PlayComplete   int     `json:"play_complete"`
	Skips          int     `json:"skips"`
	Likes          int     `json:"likes"`
	Dislikes       int     `json:"dislikes"`
	CompletionRate float64 `json:"completion_rate"`
	SkipRate       float64 `json:"skip_rate"`
	LikeRate       float64 `json:"like_rate"`
}

func newRecommendationHandler(service RecommendationService, logger *slog.Logger) *recommendationHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &recommendationHandler{service: service, logger: logger}
}

// NewRecommendationHandler builds a standalone handler for
// GET /api/v1/recommendations/wave,
// POST /api/v1/tracks/{id}/related and
// GET /api/v1/admin/recommendations/stats.
//
// The caller is responsible for wrapping the handler with authentication: the
// wave/related routes require any authenticated principal, while the stats
// route itself returns 401 without a principal and 403 for non-admin users.
func NewRecommendationHandler(service RecommendationService, logger *slog.Logger) http.Handler {
	h := newRecommendationHandler(service, logger)
	r := chi.NewRouter()
	r.Get("/api/v1/recommendations/wave", h.handleWave)
	r.Post("/api/v1/tracks/{id}/related", h.handleRelated)
	r.Get("/api/v1/admin/recommendations/stats", h.handleStats)
	r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "Resource not found")
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Method not allowed")
	})
	return r
}

// MountRecommendationRoutes registers the recommendation routes directly on an
// existing chi router and applies the supplied authentication middleware.
// This is the simplest integration point for NewRouter.
func MountRecommendationRoutes(
	r chi.Router,
	authenticate func(http.Handler) http.Handler,
	service RecommendationService,
	logger *slog.Logger,
) {
	if r == nil {
		return
	}
	if authenticate == nil {
		authenticate = func(next http.Handler) http.Handler { return next }
	}
	h := newRecommendationHandler(service, logger)
	r.With(authenticate).Get("/api/v1/recommendations/wave", h.handleWave)
	r.With(authenticate).Post("/api/v1/tracks/{id}/related", h.handleRelated)
	r.With(authenticate).Get("/api/v1/admin/recommendations/stats", h.handleStats)
}

func (h *recommendationHandler) handleWave(w http.ResponseWriter, r *http.Request) {
	principal, ok := principalFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Unauthorized")
		return
	}
	if h.service == nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
		return
	}

	limit, err := parseWaveLimit(r)
	if err != nil {
		h.handleError(w, err)
		return
	}
	wave, err := h.service.GenerateWave(r.Context(), principal.UserID, limit)
	if err != nil {
		h.handleError(w, err)
		return
	}

	items := make([]recommendationItemResponse, 0, len(wave.Items))
	for _, item := range wave.Items {
		var trackID *string
		if item.TrackID != nil {
			value := item.TrackID.String()
			trackID = &value
		}
		sources := make([]trackSourceResponse, 0, len(item.Sources))
		for _, source := range item.Sources {
			sources = append(sources, trackSourceResponse{
				Provider:   string(source.Provider),
				ExternalID: source.ExternalID,
			})
		}
		items = append(items, recommendationItemResponse{
			RecommendationID: item.RecommendationID.String(),
			TrackID:          trackID,
			Artist:           item.Artist,
			Title:            item.Title,
			DurationSec:      item.DurationSec,
			CoverURL:         coverProxyURL(r, item.CoverURL),
			SourceBucket:     string(item.SourceBucket),
			GraphProvider:    string(item.GraphProvider),
			Sources:          sources,
		})
	}
	writeJSON(w, http.StatusOK, recommendationWaveResponse{
		BatchID:   wave.BatchID.String(),
		ColdStart: wave.ColdStart,
		Items:     items,
	})
}

func (h *recommendationHandler) handleRelated(w http.ResponseWriter, r *http.Request) {
	principal, ok := principalFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Unauthorized")
		return
	}
	if principal.Role != domain.RoleAdmin {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "Forbidden")
		return
	}
	if h.service == nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
		return
	}

	trackID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil || trackID == uuid.Nil {
		h.handleError(w, validationError("track id must be a valid UUID"))
		return
	}

	var req relatedRequest
	if err := decodeJSON(w, r, &req); err != nil {
		h.handleError(w, err)
		return
	}
	items := make([]domain.RelatedTrackInput, 0, len(req.Items))
	for _, item := range req.Items {
		items = append(items, domain.RelatedTrackInput{
			ExternalID:  strings.TrimSpace(item.ExternalID),
			Artist:      strings.TrimSpace(item.Artist),
			Title:       strings.TrimSpace(item.Title),
			DurationSec: item.DurationSec,
			CoverURL:    unwrapCoverProxyURL(strings.TrimSpace(item.CoverURL)),
		})
	}
	input := domain.IngestRelatedInput{
		Provider: domain.RecoProvider(strings.TrimSpace(req.Provider)),
		Items:    items,
	}
	if err := input.Validate(); err != nil {
		h.handleError(w, err)
		return
	}

	ingested, err := h.service.IngestRelated(
		r.Context(),
		trackID,
		input.Provider,
		input.Items,
	)
	if err != nil {
		h.handleError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, relatedResponse{Ingested: ingested})
}

func (h *recommendationHandler) handleStats(w http.ResponseWriter, r *http.Request) {
	principal, ok := principalFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Unauthorized")
		return
	}
	if principal.Role != domain.RoleAdmin {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "Forbidden")
		return
	}
	if h.service == nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
		return
	}

	days, err := parseRecoStatsDays(r)
	if err != nil {
		h.handleError(w, err)
		return
	}
	stats, err := h.service.Stats(r.Context(), days)
	if err != nil {
		h.handleError(w, err)
		return
	}

	groups := make([]recoStatsGroupResponse, 0, len(stats.Groups))
	for _, group := range stats.Groups {
		groups = append(groups, recoStatsGroupResponse{
			SourceBucket:   string(group.SourceBucket),
			GraphProvider:  string(group.GraphProvider),
			Impressions:    group.Impressions,
			PlayComplete:   group.PlayComplete,
			Skips:          group.Skips,
			Likes:          group.Likes,
			Dislikes:       group.Dislikes,
			CompletionRate: group.CompletionRate,
			SkipRate:       group.SkipRate,
			LikeRate:       group.LikeRate,
		})
	}
	writeJSON(w, http.StatusOK, recoStatsResponse{Days: days, Groups: groups})
}

func parseWaveLimit(r *http.Request) (int, error) {
	limit := domain.DefaultWaveLimit
	query := r.URL.Query()
	if query.Has("limit") {
		parsed, err := strconv.Atoi(query.Get("limit"))
		if err != nil {
			return 0, validationError("limit must be an integer")
		}
		limit = parsed
	}
	if err := domain.ValidateWaveLimit(limit); err != nil {
		return 0, err
	}
	return limit, nil
}

func parseRecoStatsDays(r *http.Request) (int, error) {
	days := domain.DefaultRecoStatsDays
	query := r.URL.Query()
	if query.Has("days") {
		parsed, err := strconv.Atoi(query.Get("days"))
		if err != nil {
			return 0, validationError("days must be an integer")
		}
		days = parsed
	}
	if err := domain.ValidateRecoStatsDays(days); err != nil {
		return 0, err
	}
	return days, nil
}

func (h *recommendationHandler) handleError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrValidation):
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
	case errors.Is(err, domain.ErrTrackNotFound):
		writeError(w, http.StatusNotFound, "TRACK_NOT_FOUND", "Track not found")
	case errors.Is(err, domain.ErrUserNotFound):
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Unauthorized")
	default:
		if h.logger != nil {
			h.logger.Error("recommendation request failed", "error", err)
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
	}
}
