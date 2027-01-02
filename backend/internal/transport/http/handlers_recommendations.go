package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"music-player-backend/internal/auth"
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
	Settings(ctx context.Context) (domain.RecommendationSettings, error)
	UpdateSettings(
		ctx context.Context,
		settings domain.RecommendationSettings,
		updatedBy uuid.UUID,
	) (domain.RecommendationSettings, error)
}

type recommendationHandler struct {
	service        RecommendationService
	logger         *slog.Logger
	relatedLimiter *ipRateLimiter
}

type recommendationWaveResponse struct {
	BatchID   string                       `json:"batch_id"`
	SessionID string                       `json:"session_id,omitempty"`
	ColdStart bool                         `json:"cold_start"`
	Items     []recommendationItemResponse `json:"items"`
}

// SessionWaveService is the Stage 4 session-aware wave surface.
type SessionWaveService interface {
	GenerateSessionWave(
		ctx context.Context,
		userID uuid.UUID,
		sessionID string,
		limit int,
	) (domain.RecommendationWave, error)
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
	GeneratedAt string                     `json:"generated_at"`
	Period      adminPeriodResponse        `json:"period"`
	Days        int                        `json:"days"`
	Summary     recoStatsSummaryResponse   `json:"summary"`
	Daily       []recoDailyStatResponse    `json:"daily"`
	Groups      []recoStatsGroupResponse   `json:"groups"`
	TopTracks   []recoTopTrackStatResponse `json:"top_tracks"`
}

type recoStatsSummaryResponse struct {
	Impressions    int     `json:"impressions"`
	UniqueUsers    int     `json:"unique_users"`
	UniqueTracks   int     `json:"unique_tracks"`
	PlayComplete   int     `json:"play_complete"`
	Skips          int     `json:"skips"`
	Likes          int     `json:"likes"`
	Dislikes       int     `json:"dislikes"`
	CompletionRate float64 `json:"completion_rate"`
	SkipRate       float64 `json:"skip_rate"`
	LikeRate       float64 `json:"like_rate"`
}

type recoDailyStatResponse struct {
	Date         string `json:"date"`
	Impressions  int    `json:"impressions"`
	PlayComplete int    `json:"play_complete"`
	Skips        int    `json:"skips"`
	Likes        int    `json:"likes"`
	Dislikes     int    `json:"dislikes"`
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

type recoTopTrackStatResponse struct {
	TrackID        *string `json:"track_id"`
	Artist         string  `json:"artist"`
	Title          string  `json:"title"`
	Impressions    int     `json:"impressions"`
	PlayComplete   int     `json:"play_complete"`
	Skips          int     `json:"skips"`
	Likes          int     `json:"likes"`
	Dislikes       int     `json:"dislikes"`
	CompletionRate float64 `json:"completion_rate"`
	SkipRate       float64 `json:"skip_rate"`
	LikeRate       float64 `json:"like_rate"`
	AverageRank    float64 `json:"average_rank"`
}

type recommendationSettingsRequest struct {
	GraphDiscoveryWeight  *int     `json:"graph_discovery_weight"`
	FamiliarWeight        *int     `json:"familiar_weight"`
	SocialWeight          *int     `json:"social_weight"`
	ExplorationWeight     *int     `json:"exploration_weight"`
	DecayLambda           *float64 `json:"decay_lambda"`
	ProfileHorizonDays    *int     `json:"profile_horizon_days"`
	RecentPlayedHours     *int     `json:"recent_played_hours"`
	FamiliarUnplayedHours *int     `json:"familiar_unplayed_hours"`
	SkipWindowMinutes     *int     `json:"skip_window_minutes"`
	SkipPenaltyMultiplier *float64 `json:"skip_penalty_multiplier"`
	ColdStartMinPositive  *int     `json:"cold_start_min_positive"`
	AntiClumpWindow       *int     `json:"anti_clump_window"`
}

type recommendationSettingsEnvelope struct {
	Settings recommendationSettingsResponse `json:"settings"`
}

type recommendationSettingsResponse struct {
	GraphDiscoveryWeight  int     `json:"graph_discovery_weight"`
	FamiliarWeight        int     `json:"familiar_weight"`
	SocialWeight          int     `json:"social_weight"`
	ExplorationWeight     int     `json:"exploration_weight"`
	DecayLambda           float64 `json:"decay_lambda"`
	ProfileHorizonDays    int     `json:"profile_horizon_days"`
	RecentPlayedHours     int     `json:"recent_played_hours"`
	FamiliarUnplayedHours int     `json:"familiar_unplayed_hours"`
	SkipWindowMinutes     int     `json:"skip_window_minutes"`
	SkipPenaltyMultiplier float64 `json:"skip_penalty_multiplier"`
	ColdStartMinPositive  int     `json:"cold_start_min_positive"`
	AntiClumpWindow       int     `json:"anti_clump_window"`
	UpdatedAt             string  `json:"updated_at"`
	UpdatedByUsername     string  `json:"updated_by_username"`
}

func newRecommendationHandler(service RecommendationService, logger *slog.Logger) *recommendationHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &recommendationHandler{
		service:        service,
		logger:         logger,
		relatedLimiter: newIPRateLimiter(relatedRequestsPerMinute, relatedRateBurst),
	}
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
	r.Get("/api/v1/wave/next", h.handleWaveNext)
	r.Post("/api/v1/tracks/{id}/related", h.handleRelated)
	r.Get("/api/v1/admin/recommendations/stats", h.handleStats)
	r.Get("/api/v1/admin/recommendations/settings", h.handleGetSettings)
	r.Put("/api/v1/admin/recommendations/settings", h.handleUpdateSettings)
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
	r.With(authenticate).Get("/api/v1/wave/next", h.handleWaveNext)
	r.With(authenticate).Post("/api/v1/tracks/{id}/related", h.handleRelated)
	r.With(authenticate).Get("/api/v1/admin/recommendations/stats", h.handleStats)
	r.With(authenticate).Get("/api/v1/admin/recommendations/settings", h.handleGetSettings)
	r.With(authenticate).Put("/api/v1/admin/recommendations/settings", h.handleUpdateSettings)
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
	h.writeWaveResponse(w, r, wave)
}

func (h *recommendationHandler) handleWaveNext(w http.ResponseWriter, r *http.Request) {
	principal, ok := principalFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Unauthorized")
		return
	}
	if h.service == nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
		return
	}
	sessionService, ok := h.service.(SessionWaveService)
	if !ok {
		writeError(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Session wave is not implemented")
		return
	}
	sessionID := strings.TrimSpace(r.URL.Query().Get("session_id"))
	if sessionID == "" {
		h.handleError(w, validationError("session_id is required"))
		return
	}
	if len(sessionID) > 128 {
		h.handleError(w, validationError("session_id must not exceed 128 characters"))
		return
	}
	limit, err := parseWaveNextLimit(r)
	if err != nil {
		h.handleError(w, err)
		return
	}
	wave, err := sessionService.GenerateSessionWave(r.Context(), principal.UserID, sessionID, limit)
	if err != nil {
		h.handleError(w, err)
		return
	}
	h.writeWaveResponse(w, r, wave)
}

func (h *recommendationHandler) writeWaveResponse(
	w http.ResponseWriter,
	r *http.Request,
	wave domain.RecommendationWave,
) {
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
		SessionID: wave.SessionID,
		ColdStart: wave.ColdStart,
		Items:     items,
	})
}

func parseWaveNextLimit(r *http.Request) (int, error) {
	limit := 10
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

func (h *recommendationHandler) handleRelated(w http.ResponseWriter, r *http.Request) {
	principal, ok := principalFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Unauthorized")
		return
	}
	if h.service == nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
		return
	}
	if h.relatedLimiter != nil {
		allowed, retryAfter := h.relatedLimiter.allow(principal.UserID.String(), time.Now())
		if !allowed {
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Too many related track requests")
			return
		}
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

	summary := recoStatsSummaryResponse{
		Impressions:    stats.Summary.Impressions,
		UniqueUsers:    stats.Summary.UniqueUsers,
		UniqueTracks:   stats.Summary.UniqueTracks,
		PlayComplete:   stats.Summary.PlayComplete,
		Skips:          stats.Summary.Skips,
		Likes:          stats.Summary.Likes,
		Dislikes:       stats.Summary.Dislikes,
		CompletionRate: stats.Summary.CompletionRate,
		SkipRate:       stats.Summary.SkipRate,
		LikeRate:       stats.Summary.LikeRate,
	}
	daily := make([]recoDailyStatResponse, 0, len(stats.Daily))
	for _, item := range stats.Daily {
		daily = append(daily, recoDailyStatResponse{
			Date:         item.Date,
			Impressions:  item.Impressions,
			PlayComplete: item.PlayComplete,
			Skips:        item.Skips,
			Likes:        item.Likes,
			Dislikes:     item.Dislikes,
		})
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
	topTracks := make([]recoTopTrackStatResponse, 0, len(stats.TopTracks))
	for _, item := range stats.TopTracks {
		var trackID *string
		if item.TrackID != nil {
			value := item.TrackID.String()
			trackID = &value
		}
		topTracks = append(topTracks, recoTopTrackStatResponse{
			TrackID:        trackID,
			Artist:         item.Artist,
			Title:          item.Title,
			Impressions:    item.Impressions,
			PlayComplete:   item.PlayComplete,
			Skips:          item.Skips,
			Likes:          item.Likes,
			Dislikes:       item.Dislikes,
			CompletionRate: item.CompletionRate,
			SkipRate:       item.SkipRate,
			LikeRate:       item.LikeRate,
			AverageRank:    item.AverageRank,
		})
	}
	writeJSON(w, http.StatusOK, recoStatsResponse{
		GeneratedAt: formatAdminTime(stats.GeneratedAt),
		Period: adminPeriodResponse{
			Days: stats.Period.Days,
			From: formatAdminTime(stats.Period.From),
			To:   formatAdminTime(stats.Period.To),
		},
		Days:      days,
		Summary:   summary,
		Daily:     daily,
		Groups:    groups,
		TopTracks: topTracks,
	})
}

func (h *recommendationHandler) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.authorizeAdmin(w, r); !ok {
		return
	}
	settings, err := h.service.Settings(r.Context())
	if err != nil {
		h.handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, settingsEnvelope(settings))
}

func (h *recommendationHandler) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.authorizeAdmin(w, r)
	if !ok {
		return
	}
	var req recommendationSettingsRequest
	if err := decodeJSON(w, r, &req); err != nil {
		h.handleError(w, err)
		return
	}
	if req.GraphDiscoveryWeight == nil ||
		req.FamiliarWeight == nil ||
		req.SocialWeight == nil ||
		req.ExplorationWeight == nil ||
		req.DecayLambda == nil ||
		req.ProfileHorizonDays == nil ||
		req.RecentPlayedHours == nil ||
		req.FamiliarUnplayedHours == nil ||
		req.SkipWindowMinutes == nil ||
		req.SkipPenaltyMultiplier == nil ||
		req.ColdStartMinPositive == nil ||
		req.AntiClumpWindow == nil {
		h.handleError(w, validationError("all recommendation settings fields are required"))
		return
	}
	input := domain.RecommendationSettings{
		GraphDiscoveryWeight:  *req.GraphDiscoveryWeight,
		FamiliarWeight:        *req.FamiliarWeight,
		SocialWeight:          *req.SocialWeight,
		ExplorationWeight:     *req.ExplorationWeight,
		DecayLambda:           *req.DecayLambda,
		ProfileHorizonDays:    *req.ProfileHorizonDays,
		RecentPlayedHours:     *req.RecentPlayedHours,
		FamiliarUnplayedHours: *req.FamiliarUnplayedHours,
		SkipWindowMinutes:     *req.SkipWindowMinutes,
		SkipPenaltyMultiplier: *req.SkipPenaltyMultiplier,
		ColdStartMinPositive:  *req.ColdStartMinPositive,
		AntiClumpWindow:       *req.AntiClumpWindow,
	}
	if err := input.Validate(); err != nil {
		h.handleError(w, err)
		return
	}
	updated, err := h.service.UpdateSettings(r.Context(), input, principal.UserID)
	if err != nil {
		h.handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, settingsEnvelope(updated))
}

func (h *recommendationHandler) authorizeAdmin(
	w http.ResponseWriter,
	r *http.Request,
) (auth.Principal, bool) {
	principal, ok := principalFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Unauthorized")
		return principal, false
	}
	if principal.Role != domain.RoleAdmin {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "Forbidden")
		return principal, false
	}
	if h.service == nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
		return principal, false
	}
	return principal, true
}

func settingsEnvelope(
	settings domain.RecommendationSettings,
) recommendationSettingsEnvelope {
	return recommendationSettingsEnvelope{
		Settings: recommendationSettingsResponse{
			GraphDiscoveryWeight:  settings.GraphDiscoveryWeight,
			FamiliarWeight:        settings.FamiliarWeight,
			SocialWeight:          settings.SocialWeight,
			ExplorationWeight:     settings.ExplorationWeight,
			DecayLambda:           settings.DecayLambda,
			ProfileHorizonDays:    settings.ProfileHorizonDays,
			RecentPlayedHours:     settings.RecentPlayedHours,
			FamiliarUnplayedHours: settings.FamiliarUnplayedHours,
			SkipWindowMinutes:     settings.SkipWindowMinutes,
			SkipPenaltyMultiplier: settings.SkipPenaltyMultiplier,
			ColdStartMinPositive:  settings.ColdStartMinPositive,
			AntiClumpWindow:       settings.AntiClumpWindow,
			UpdatedAt:             formatAdminTime(settings.UpdatedAt),
			UpdatedByUsername:     settings.UpdatedByUsername,
		},
	}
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
