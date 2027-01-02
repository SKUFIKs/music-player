package httpapi

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"music-player-backend/internal/domain"
)

type adminOverviewResponse struct {
	GeneratedAt string                   `json:"generated_at"`
	Period      adminPeriodResponse      `json:"period"`
	Summary     adminSummaryResponse     `json:"summary"`
	Daily       []adminDailyResponse     `json:"daily"`
	Hourly      []adminHourlyResponse    `json:"hourly"`
	EventTypes  []adminEventTypeResponse `json:"event_types"`
	TopTracks   []adminTopTrackResponse  `json:"top_tracks"`
	TopArtists  []adminTopArtistResponse `json:"top_artists"`
}

type adminPeriodResponse struct {
	Days int    `json:"days"`
	From string `json:"from"`
	To   string `json:"to"`
}

type adminSummaryResponse struct {
	TotalUsers       int     `json:"total_users"`
	NewUsers         int     `json:"new_users"`
	ActiveListeners  int     `json:"active_listeners"`
	TotalEvents      int     `json:"total_events"`
	PlayComplete     int     `json:"play_complete"`
	Skips            int     `json:"skips"`
	Repeats          int     `json:"repeats"`
	Likes            int     `json:"likes"`
	Dislikes         int     `json:"dislikes"`
	CompletionRate   float64 `json:"completion_rate"`
	SkipRate         float64 `json:"skip_rate"`
	ListeningMinutes float64 `json:"listening_minutes"`
	TotalTracks      int     `json:"total_tracks"`
	TotalPlaylists   int     `json:"total_playlists"`
}

type adminDailyResponse struct {
	Date             string  `json:"date"`
	Events           int     `json:"events"`
	ActiveListeners  int     `json:"active_listeners"`
	PlayComplete     int     `json:"play_complete"`
	Skips            int     `json:"skips"`
	Repeats          int     `json:"repeats"`
	Likes            int     `json:"likes"`
	Dislikes         int     `json:"dislikes"`
	ListeningMinutes float64 `json:"listening_minutes"`
}

type adminHourlyResponse struct {
	Hour             int     `json:"hour"`
	Events           int     `json:"events"`
	ActiveListeners  int     `json:"active_listeners"`
	ListeningMinutes float64 `json:"listening_minutes"`
}

type adminEventTypeResponse struct {
	EventType string  `json:"event_type"`
	Count     int     `json:"count"`
	Share     float64 `json:"share"`
}

type adminTopTrackResponse struct {
	TrackID          string  `json:"track_id"`
	Artist           string  `json:"artist"`
	Title            string  `json:"title"`
	Events           int     `json:"events"`
	PlayComplete     int     `json:"play_complete"`
	Skips            int     `json:"skips"`
	Repeats          int     `json:"repeats"`
	Likes            int     `json:"likes"`
	Dislikes         int     `json:"dislikes"`
	UniqueListeners  int     `json:"unique_listeners"`
	ListeningMinutes float64 `json:"listening_minutes"`
}

type adminTopArtistResponse struct {
	Artist           string  `json:"artist"`
	Events           int     `json:"events"`
	PlayComplete     int     `json:"play_complete"`
	Skips            int     `json:"skips"`
	UniqueListeners  int     `json:"unique_listeners"`
	ListeningMinutes float64 `json:"listening_minutes"`
}

type adminListeningEventResponse struct {
	ID               int64   `json:"id"`
	CreatedAt        string  `json:"created_at"`
	UserID           string  `json:"user_id"`
	Username         string  `json:"username"`
	TrackID          string  `json:"track_id"`
	Artist           string  `json:"artist"`
	Title            string  `json:"title"`
	EventType        string  `json:"event_type"`
	ListenPercent    int     `json:"listen_percent"`
	RecommendationID *string `json:"recommendation_id"`
}

type adminListeningEventsResponse struct {
	Items  []adminListeningEventResponse `json:"items"`
	Total  int                           `json:"total"`
	Limit  int                           `json:"limit"`
	Offset int                           `json:"offset"`
}

type adminInviteItemResponse struct {
	Code              string  `json:"code"`
	Status            string  `json:"status"`
	CreatedByUsername string  `json:"created_by_username"`
	UsedByUsername    *string `json:"used_by_username"`
	ExpiresAt         string  `json:"expires_at"`
	UsedAt            *string `json:"used_at"`
	CreatedAt         string  `json:"created_at"`
}

type adminInvitesResponse struct {
	Items  []adminInviteItemResponse `json:"items"`
	Total  int                       `json:"total"`
	Limit  int                       `json:"limit"`
	Offset int                       `json:"offset"`
}

func (a *api) handleAdminOverview(w http.ResponseWriter, r *http.Request) {
	if a.deps.Admin == nil {
		a.adminUnavailable(w)
		return
	}

	days, err := parseAdminDays(r)
	if err != nil {
		a.handleError(w, err)
		return
	}

	overview, err := a.deps.Admin.Overview(r.Context(), days)
	if err != nil {
		a.handleError(w, err)
		return
	}

	daily := make([]adminDailyResponse, 0, len(overview.Daily))
	for _, item := range overview.Daily {
		daily = append(daily, adminDailyResponse{
			Date:             item.Date,
			Events:           item.Events,
			ActiveListeners:  item.ActiveListeners,
			PlayComplete:     item.PlayComplete,
			Skips:            item.Skips,
			Repeats:          item.Repeats,
			Likes:            item.Likes,
			Dislikes:         item.Dislikes,
			ListeningMinutes: item.ListeningMinutes,
		})
	}

	hourly := make([]adminHourlyResponse, 0, len(overview.Hourly))
	for _, item := range overview.Hourly {
		hourly = append(hourly, adminHourlyResponse{
			Hour:             item.Hour,
			Events:           item.Events,
			ActiveListeners:  item.ActiveListeners,
			ListeningMinutes: item.ListeningMinutes,
		})
	}

	eventTypes := make([]adminEventTypeResponse, 0, len(overview.EventTypes))
	for _, item := range overview.EventTypes {
		eventTypes = append(eventTypes, adminEventTypeResponse{
			EventType: string(item.EventType),
			Count:     item.Count,
			Share:     item.Share,
		})
	}

	topTracks := make([]adminTopTrackResponse, 0, len(overview.TopTracks))
	for _, item := range overview.TopTracks {
		topTracks = append(topTracks, adminTopTrackResponse{
			TrackID:          item.TrackID.String(),
			Artist:           item.Artist,
			Title:            item.Title,
			Events:           item.Events,
			PlayComplete:     item.PlayComplete,
			Skips:            item.Skips,
			Repeats:          item.Repeats,
			Likes:            item.Likes,
			Dislikes:         item.Dislikes,
			UniqueListeners:  item.UniqueListeners,
			ListeningMinutes: item.ListeningMinutes,
		})
	}

	topArtists := make([]adminTopArtistResponse, 0, len(overview.TopArtists))
	for _, item := range overview.TopArtists {
		topArtists = append(topArtists, adminTopArtistResponse{
			Artist:           item.Artist,
			Events:           item.Events,
			PlayComplete:     item.PlayComplete,
			Skips:            item.Skips,
			UniqueListeners:  item.UniqueListeners,
			ListeningMinutes: item.ListeningMinutes,
		})
	}

	writeJSON(w, http.StatusOK, adminOverviewResponse{
		GeneratedAt: formatAdminTime(overview.GeneratedAt),
		Period: adminPeriodResponse{
			Days: overview.Period.Days,
			From: formatAdminTime(overview.Period.From),
			To:   formatAdminTime(overview.Period.To),
		},
		Summary: adminSummaryResponse{
			TotalUsers:       overview.Summary.TotalUsers,
			NewUsers:         overview.Summary.NewUsers,
			ActiveListeners:  overview.Summary.ActiveListeners,
			TotalEvents:      overview.Summary.TotalEvents,
			PlayComplete:     overview.Summary.PlayComplete,
			Skips:            overview.Summary.Skips,
			Repeats:          overview.Summary.Repeats,
			Likes:            overview.Summary.Likes,
			Dislikes:         overview.Summary.Dislikes,
			CompletionRate:   overview.Summary.CompletionRate,
			SkipRate:         overview.Summary.SkipRate,
			ListeningMinutes: overview.Summary.ListeningMinutes,
			TotalTracks:      overview.Summary.TotalTracks,
			TotalPlaylists:   overview.Summary.TotalPlaylists,
		},
		Daily:      daily,
		Hourly:     hourly,
		EventTypes: eventTypes,
		TopTracks:  topTracks,
		TopArtists: topArtists,
	})
}

func (a *api) handleAdminInvites(w http.ResponseWriter, r *http.Request) {
	if a.deps.Admin == nil {
		a.adminUnavailable(w)
		return
	}

	limit, offset, err := parseAdminInvitePagination(r)
	if err != nil {
		a.handleError(w, err)
		return
	}

	page, err := a.deps.Admin.ListInvites(r.Context(), limit, offset)
	if err != nil {
		a.handleError(w, err)
		return
	}

	items := make([]adminInviteItemResponse, 0, len(page.Items))
	for _, item := range page.Items {
		var usedAt *string
		if item.UsedAt != nil {
			value := formatAdminTime(*item.UsedAt)
			usedAt = &value
		}
		items = append(items, adminInviteItemResponse{
			Code:              item.Code,
			Status:            item.Status,
			CreatedByUsername: item.CreatedByUsername,
			UsedByUsername:    item.UsedByUsername,
			ExpiresAt:         formatAdminTime(item.ExpiresAt),
			UsedAt:            usedAt,
			CreatedAt:         formatAdminTime(item.CreatedAt),
		})
	}

	writeJSON(w, http.StatusOK, adminInvitesResponse{
		Items:  items,
		Total:  page.Total,
		Limit:  limit,
		Offset: offset,
	})
}

func (a *api) handleAdminListeningEvents(w http.ResponseWriter, r *http.Request) {
	if a.deps.Admin == nil {
		a.adminUnavailable(w)
		return
	}
	filter, err := parseAdminListeningFilter(r)
	if err != nil {
		a.handleError(w, err)
		return
	}
	page, err := a.deps.Admin.ListeningEvents(r.Context(), filter)
	if err != nil {
		a.handleError(w, err)
		return
	}
	items := make([]adminListeningEventResponse, 0, len(page.Items))
	for _, item := range page.Items {
		items = append(items, mapAdminListeningEvent(item))
	}
	writeJSON(w, http.StatusOK, adminListeningEventsResponse{
		Items:  items,
		Total:  page.Total,
		Limit:  page.Limit,
		Offset: page.Offset,
	})
}

func (a *api) handleAdminListeningExport(w http.ResponseWriter, r *http.Request) {
	if a.deps.Admin == nil {
		a.adminUnavailable(w)
		return
	}
	days, err := parseAdminDays(r)
	if err != nil {
		a.handleError(w, err)
		return
	}
	if _, err := parseAdminExportFormat(r); err != nil {
		a.handleError(w, err)
		return
	}

	var (
		writer  *csv.Writer
		started bool
	)
	start := func() error {
		if started {
			return nil
		}
		started = true
		setAdminCSVHeaders(w, fmt.Sprintf("listening-%dd.csv", days))
		writer = csv.NewWriter(w)
		return writer.Write([]string{
			"event_id",
			"created_at",
			"user_id",
			"username",
			"track_id",
			"artist",
			"title",
			"event_type",
			"listen_percent",
			"recommendation_id",
		})
	}

	streamErr := a.deps.Admin.StreamListeningExport(
		r.Context(),
		days,
		func(row domain.AdminListeningExportRow) error {
			if err := start(); err != nil {
				return err
			}
			recommendationID := ""
			if row.RecommendationID != nil {
				recommendationID = row.RecommendationID.String()
			}
			return writer.Write([]string{
				strconv.FormatInt(row.EventID, 10),
				row.CreatedAt.UTC().Format(time.RFC3339Nano),
				row.UserID.String(),
				csvSafe(row.Username),
				row.TrackID.String(),
				csvSafe(row.Artist),
				csvSafe(row.Title),
				string(row.EventType),
				strconv.Itoa(row.ListenPercent),
				recommendationID,
			})
		},
	)
	if streamErr != nil {
		if !started {
			a.handleError(w, streamErr)
			return
		}
		a.logAdminExportError("stream listening export", streamErr)
		return
	}
	if err := start(); err != nil {
		a.logAdminExportError("write listening export header", err)
		return
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		a.logAdminExportError("flush listening export", err)
	}
}

func (a *api) handleAdminRecommendationExport(w http.ResponseWriter, r *http.Request) {
	if a.deps.Admin == nil {
		a.adminUnavailable(w)
		return
	}
	days, err := parseAdminDays(r)
	if err != nil {
		a.handleError(w, err)
		return
	}
	if _, err := parseAdminExportFormat(r); err != nil {
		a.handleError(w, err)
		return
	}

	var (
		writer  *csv.Writer
		started bool
	)
	start := func() error {
		if started {
			return nil
		}
		started = true
		setAdminCSVHeaders(w, fmt.Sprintf("recommendations-%dd.csv", days))
		writer = csv.NewWriter(w)
		return writer.Write([]string{
			"shown_at",
			"user_id",
			"username",
			"recommendation_id",
			"batch_id",
			"track_id",
			"artist",
			"title",
			"source_bucket",
			"graph_provider",
			"rank_position",
			"predicted_score",
			"play_complete",
			"skips",
			"likes",
			"dislikes",
		})
	}

	streamErr := a.deps.Admin.StreamRecommendationExport(
		r.Context(),
		days,
		func(row domain.AdminRecommendationExportRow) error {
			if err := start(); err != nil {
				return err
			}
			trackID := ""
			if row.TrackID != nil {
				trackID = row.TrackID.String()
			}
			return writer.Write([]string{
				row.ShownAt.UTC().Format(time.RFC3339Nano),
				row.UserID.String(),
				csvSafe(row.Username),
				row.RecommendationID.String(),
				row.BatchID.String(),
				trackID,
				csvSafe(row.Artist),
				csvSafe(row.Title),
				string(row.SourceBucket),
				string(row.GraphProvider),
				strconv.Itoa(row.RankPosition),
				strconv.FormatFloat(row.PredictedScore, 'f', 6, 64),
				strconv.Itoa(row.PlayComplete),
				strconv.Itoa(row.Skips),
				strconv.Itoa(row.Likes),
				strconv.Itoa(row.Dislikes),
			})
		},
	)
	if streamErr != nil {
		if !started {
			a.handleError(w, streamErr)
			return
		}
		a.logAdminExportError("stream recommendations export", streamErr)
		return
	}
	if err := start(); err != nil {
		a.logAdminExportError("write recommendations export header", err)
		return
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		a.logAdminExportError("flush recommendations export", err)
	}
}

func (a *api) adminUnavailable(w http.ResponseWriter) {
	if a.logger != nil {
		a.logger.Error("admin service is not configured")
	}
	writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
}

func parseAdminDays(r *http.Request) (int, error) {
	days := domain.DefaultAdminDays
	query := r.URL.Query()
	if query.Has("days") {
		parsed, err := strconv.Atoi(query.Get("days"))
		if err != nil {
			return 0, validationError("days must be an integer")
		}
		days = parsed
	}
	if err := domain.ValidateAdminDays(days); err != nil {
		return 0, err
	}
	return days, nil
}

func parseAdminInvitePagination(r *http.Request) (limit, offset int, err error) {
	query := r.URL.Query()

	limit = domain.DefaultAdminInviteLimit
	if query.Has("limit") {
		parsed, parseErr := strconv.Atoi(query.Get("limit"))
		if parseErr != nil {
			return 0, 0, validationError("limit must be an integer")
		}
		limit = parsed
	}

	offset = 0
	if query.Has("offset") {
		parsed, parseErr := strconv.Atoi(query.Get("offset"))
		if parseErr != nil {
			return 0, 0, validationError("offset must be an integer")
		}
		offset = parsed
	}

	if err := domain.ValidateAdminInvitePagination(limit, offset); err != nil {
		return 0, 0, err
	}
	return limit, offset, nil
}

func parseAdminListeningFilter(r *http.Request) (domain.AdminListeningEventFilter, error) {
	days, err := parseAdminDays(r)
	if err != nil {
		return domain.AdminListeningEventFilter{}, err
	}
	query := r.URL.Query()
	filter := domain.AdminListeningEventFilter{
		Days:      days,
		Limit:     domain.DefaultAdminListeningLimit,
		Offset:    0,
		EventType: query.Get("event_type"),
		Search:    query.Get("search"),
	}
	if query.Has("limit") {
		limit, parseErr := strconv.Atoi(query.Get("limit"))
		if parseErr != nil {
			return domain.AdminListeningEventFilter{}, validationError("limit must be an integer")
		}
		filter.Limit = limit
	}
	if query.Has("offset") {
		offset, parseErr := strconv.Atoi(query.Get("offset"))
		if parseErr != nil {
			return domain.AdminListeningEventFilter{}, validationError("offset must be an integer")
		}
		filter.Offset = offset
	}
	filter = filter.Normalize()
	if err := filter.Validate(); err != nil {
		return domain.AdminListeningEventFilter{}, err
	}
	return filter, nil
}

func parseAdminExportFormat(r *http.Request) (string, error) {
	query := r.URL.Query()
	format := "csv"
	if query.Has("format") {
		format = strings.ToLower(strings.TrimSpace(query.Get("format")))
	}
	if format != "csv" {
		return "", validationError("format must be csv")
	}
	return format, nil
}

func mapAdminListeningEvent(item domain.AdminListeningEvent) adminListeningEventResponse {
	var recommendationID *string
	if item.RecommendationID != nil {
		value := item.RecommendationID.String()
		recommendationID = &value
	}
	return adminListeningEventResponse{
		ID:               item.ID,
		CreatedAt:        formatAdminTime(item.CreatedAt),
		UserID:           item.UserID.String(),
		Username:         item.Username,
		TrackID:          item.TrackID.String(),
		Artist:           item.Artist,
		Title:            item.Title,
		EventType:        string(item.EventType),
		ListenPercent:    item.ListenPercent,
		RecommendationID: recommendationID,
	}
}

func setAdminCSVHeaders(w http.ResponseWriter, filename string) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}

func (a *api) logAdminExportError(message string, err error) {
	if a.logger != nil {
		a.logger.Error(message, "error", err)
	}
}

func csvSafe(value string) string {
	if value == "" {
		return value
	}
	switch value[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + value
	default:
		return value
	}
}

func formatAdminTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}
