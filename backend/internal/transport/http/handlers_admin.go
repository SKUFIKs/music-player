package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"music-player-backend/internal/domain"
)

type adminOverviewResponse struct {
	GeneratedAt string                   `json:"generated_at"`
	Period      adminPeriodResponse      `json:"period"`
	Summary     adminSummaryResponse     `json:"summary"`
	Daily       []adminDailyResponse     `json:"daily"`
	EventTypes  []adminEventTypeResponse `json:"event_types"`
	TopTracks   []adminTopTrackResponse  `json:"top_tracks"`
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
		EventTypes: eventTypes,
		TopTracks:  topTracks,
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

func formatAdminTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}
