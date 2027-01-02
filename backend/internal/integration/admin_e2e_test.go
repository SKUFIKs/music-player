package integration

import (
	"net/http"
	"testing"
	"time"
)

type adminOverviewDTO struct {
	GeneratedAt string `json:"generated_at"`
	Period      struct {
		Days int    `json:"days"`
		From string `json:"from"`
		To   string `json:"to"`
	} `json:"period"`
	Summary struct {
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
	} `json:"summary"`
	Daily []struct {
		Date             string  `json:"date"`
		Events           int     `json:"events"`
		ActiveListeners  int     `json:"active_listeners"`
		PlayComplete     int     `json:"play_complete"`
		Skips            int     `json:"skips"`
		Repeats          int     `json:"repeats"`
		Likes            int     `json:"likes"`
		Dislikes         int     `json:"dislikes"`
		ListeningMinutes float64 `json:"listening_minutes"`
	} `json:"daily"`
	EventTypes []struct {
		EventType string  `json:"event_type"`
		Count     int     `json:"count"`
		Share     float64 `json:"share"`
	} `json:"event_types"`
	TopTracks []struct {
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
	} `json:"top_tracks"`
}

type adminInviteItemDTO struct {
	Code              string  `json:"code"`
	Status            string  `json:"status"`
	CreatedByUsername string  `json:"created_by_username"`
	UsedByUsername    *string `json:"used_by_username"`
	ExpiresAt         string  `json:"expires_at"`
	UsedAt            *string `json:"used_at"`
	CreatedAt         string  `json:"created_at"`
}

type adminInvitesDTO struct {
	Items  []adminInviteItemDTO `json:"items"`
	Total  int                  `json:"total"`
	Limit  int                  `json:"limit"`
	Offset int                  `json:"offset"`
}

func TestAdminOverviewAndInvitesE2E(t *testing.T) {
	env := newTestEnv(t)

	admin, adminAuth := env.register("alice", e2eBootstrapInvite)
	if adminAuth.User.Role != "admin" {
		t.Fatalf("first user role = %q, want admin", adminAuth.User.Role)
	}

	resp := env.request(http.MethodGet, "/api/v1/admin/overview", nil, "")
	requireErrorCode(t, resp, http.StatusUnauthorized, "UNAUTHORIZED")
	resp = env.request(http.MethodGet, "/api/v1/admin/invites", nil, "")
	requireErrorCode(t, resp, http.StatusUnauthorized, "UNAUTHORIZED")

	resp = env.request(http.MethodPost, "/api/v1/invites", map[string]any{"expires_in_hours": 24}, admin.accessToken)
	requireStatus(t, resp, http.StatusCreated)
	firstInvite := decodeResponse[inviteResponse](t, resp)
	bob, bobAuth := env.register("bob", firstInvite.Code)
	if bobAuth.User.Role != "user" {
		t.Fatalf("second user role = %q, want user", bobAuth.User.Role)
	}

	resp = env.request(http.MethodPost, "/api/v1/invites", map[string]any{"expires_in_hours": 48}, admin.accessToken)
	requireStatus(t, resp, http.StatusCreated)
	secondInvite := decodeResponse[inviteResponse](t, resp)

	for _, path := range []string{"/api/v1/admin/overview", "/api/v1/admin/invites"} {
		resp = env.request(http.MethodGet, path, nil, bob.accessToken)
		requireErrorCode(t, resp, http.StatusForbidden, "FORBIDDEN")
	}

	resolveTrack := func(externalID, artist, title string, durationSec int) string {
		t.Helper()
		resp := env.request(http.MethodPost, "/api/v1/tracks/resolve-sync", map[string]any{
			"provider":     "yt_music",
			"external_id":  externalID,
			"artist":       artist,
			"title":        title,
			"duration_sec": durationSec,
		}, admin.accessToken)
		requireStatus(t, resp, http.StatusOK)
		return decodeResponse[resolveTrackResponse](t, resp).TrackID
	}
	track1 := resolveTrack("admin-e2e-track-1", "Artist One", "Song One", 240)
	track2 := resolveTrack("admin-e2e-track-2", "Artist Two", "Song Two", 120)

	baseTime := time.Now().UTC().Add(-10 * time.Minute).Truncate(time.Second)
	eventsPayload := map[string]any{
		"events": []map[string]any{
			{
				"track_id":       track1,
				"event_type":     "play_complete",
				"listen_percent": 100,
				"occurred_at":    baseTime.Format(time.RFC3339),
			},
			{
				"track_id":       track1,
				"event_type":     "skip",
				"listen_percent": 50,
				"occurred_at":    baseTime.Add(10 * time.Second).Format(time.RFC3339),
			},
			{
				"track_id":       track1,
				"event_type":     "dislike",
				"listen_percent": 0,
				"occurred_at":    baseTime.Add(20 * time.Second).Format(time.RFC3339),
			},
			{
				"track_id":       track2,
				"event_type":     "repeat",
				"listen_percent": 100,
				"occurred_at":    baseTime.Add(30 * time.Second).Format(time.RFC3339),
			},
			{
				"track_id":       track2,
				"event_type":     "like",
				"listen_percent": 100,
				"occurred_at":    baseTime.Add(40 * time.Second).Format(time.RFC3339),
			},
		},
	}
	resp = env.request(http.MethodPost, "/api/v1/events", eventsPayload, bob.accessToken)
	requireStatus(t, resp, http.StatusAccepted)

	resp = env.request(http.MethodGet, "/api/v1/admin/overview?days=30", nil, admin.accessToken)
	requireStatus(t, resp, http.StatusOK)
	overview := decodeResponse[adminOverviewDTO](t, resp)
	if _, err := time.Parse(time.RFC3339, overview.GeneratedAt); err != nil {
		t.Errorf("generated_at %q is not RFC3339: %v", overview.GeneratedAt, err)
	}
	if overview.Period.Days != 30 {
		t.Errorf("period.days = %d, want 30", overview.Period.Days)
	}
	if _, err := time.Parse(time.RFC3339, overview.Period.From); err != nil {
		t.Errorf("period.from %q is not RFC3339: %v", overview.Period.From, err)
	}
	if _, err := time.Parse(time.RFC3339, overview.Period.To); err != nil {
		t.Errorf("period.to %q is not RFC3339: %v", overview.Period.To, err)
	}
	if len(overview.Daily) != 30 {
		t.Fatalf("daily length = %d, want 30", len(overview.Daily))
	}
	var dailyEvents, dailyMinutes float64
	for _, day := range overview.Daily {
		if _, err := time.Parse("2006-01-02", day.Date); err != nil {
			t.Errorf("daily date %q is not YYYY-MM-DD: %v", day.Date, err)
		}
		dailyEvents += float64(day.Events)
		dailyMinutes += day.ListeningMinutes
	}
	if dailyEvents != 5 {
		t.Errorf("sum of daily events = %v, want 5", dailyEvents)
	}
	if !almostEqual(dailyMinutes, 8.0) {
		t.Errorf("sum of daily listening minutes = %v, want 8", dailyMinutes)
	}

	summary := overview.Summary
	if summary.TotalUsers != 2 || summary.NewUsers != 2 {
		t.Errorf("user counts = total %d new %d, want 2/2", summary.TotalUsers, summary.NewUsers)
	}
	if summary.ActiveListeners != 1 {
		t.Errorf("active_listeners = %d, want 1", summary.ActiveListeners)
	}
	if summary.TotalEvents != 5 || summary.PlayComplete != 1 || summary.Skips != 1 ||
		summary.Repeats != 1 || summary.Likes != 1 || summary.Dislikes != 1 {
		t.Errorf("event summary = %+v", summary)
	}
	if !almostEqual(summary.CompletionRate, 0.5) || !almostEqual(summary.SkipRate, 0.5) {
		t.Errorf("rates = completion %v skip %v, want 0.5/0.5", summary.CompletionRate, summary.SkipRate)
	}
	if !almostEqual(summary.ListeningMinutes, 8.0) {
		t.Errorf("listening_minutes = %v, want 8", summary.ListeningMinutes)
	}
	if summary.TotalTracks != 2 || summary.TotalPlaylists != 0 {
		t.Errorf("catalog counts = tracks %d playlists %d, want 2/0", summary.TotalTracks, summary.TotalPlaylists)
	}

	wantEventTypes := []struct {
		eventType string
		count     int
		share     float64
	}{
		{"play_complete", 1, 0.2},
		{"skip", 1, 0.2},
		{"repeat", 1, 0.2},
		{"like", 1, 0.2},
		{"dislike", 1, 0.2},
		{"add_to_playlist", 0, 0},
	}
	if len(overview.EventTypes) != len(wantEventTypes) {
		t.Fatalf("event_types length = %d, want %d", len(overview.EventTypes), len(wantEventTypes))
	}
	for i, want := range wantEventTypes {
		item := overview.EventTypes[i]
		if item.EventType != want.eventType || item.Count != want.count || !almostEqual(item.Share, want.share) {
			t.Errorf(
				"event_types[%d] = %+v, want type %s count %d share %v",
				i,
				item,
				want.eventType,
				want.count,
				want.share,
			)
		}
	}

	if len(overview.TopTracks) != 2 {
		t.Fatalf("top_tracks length = %d, want 2", len(overview.TopTracks))
	}
	first, second := overview.TopTracks[0], overview.TopTracks[1]
	if first.TrackID != track1 || first.Artist != "Artist One" || first.Title != "Song One" ||
		first.Events != 3 || first.PlayComplete != 1 || first.Skips != 1 || first.Repeats != 0 ||
		first.Likes != 0 || first.Dislikes != 1 || first.UniqueListeners != 1 ||
		!almostEqual(first.ListeningMinutes, 6.0) {
		t.Errorf("first top track = %+v", first)
	}
	if second.TrackID != track2 || second.Artist != "Artist Two" || second.Title != "Song Two" ||
		second.Events != 2 || second.PlayComplete != 0 || second.Skips != 0 || second.Repeats != 1 ||
		second.Likes != 1 || second.Dislikes != 0 || second.UniqueListeners != 1 ||
		!almostEqual(second.ListeningMinutes, 2.0) {
		t.Errorf("second top track = %+v", second)
	}

	resp = env.request(http.MethodGet, "/api/v1/admin/invites?limit=2&offset=0", nil, admin.accessToken)
	requireStatus(t, resp, http.StatusOK)
	page := decodeResponse[adminInvitesDTO](t, resp)
	if page.Total != 3 || page.Limit != 2 || page.Offset != 0 || len(page.Items) != 2 {
		t.Fatalf("invites page = %+v, want total 3 limit 2 offset 0 items 2", page)
	}

	resp = env.request(http.MethodGet, "/api/v1/admin/invites?limit=100&offset=0", nil, admin.accessToken)
	requireStatus(t, resp, http.StatusOK)
	allInvites := decodeResponse[adminInvitesDTO](t, resp)
	if allInvites.Total != 3 || len(allInvites.Items) != 3 {
		t.Fatalf("all invites = %+v, want 3 items", allInvites)
	}
	byCode := make(map[string]adminInviteItemDTO, len(allInvites.Items))
	for _, item := range allInvites.Items {
		byCode[item.Code] = item
	}
	used := byCode[firstInvite.Code]
	if used.Status != "used" || used.CreatedByUsername != "alice" ||
		used.UsedByUsername == nil || *used.UsedByUsername != "bob" || used.UsedAt == nil {
		t.Errorf("used invite = %+v", used)
	}
	active := byCode[secondInvite.Code]
	if active.Status != "active" || active.CreatedByUsername != "alice" ||
		active.UsedByUsername != nil || active.UsedAt != nil {
		t.Errorf("active invite = %+v", active)
	}
	bootstrap := byCode[e2eBootstrapInvite]
	if bootstrap.Status != "used" || bootstrap.CreatedByUsername != "" ||
		bootstrap.UsedByUsername == nil || *bootstrap.UsedByUsername != "alice" {
		t.Errorf("bootstrap invite = %+v", bootstrap)
	}

	resp = env.request(http.MethodGet, "/api/v1/admin/invites?limit=2&offset=2", nil, admin.accessToken)
	requireStatus(t, resp, http.StatusOK)
	lastPage := decodeResponse[adminInvitesDTO](t, resp)
	if lastPage.Total != 3 || len(lastPage.Items) != 1 {
		t.Errorf("last invites page = %+v, want 1 item", lastPage)
	}
}

func almostEqual(a, b float64) bool {
	diff := a - b
	return diff > -1e-6 && diff < 1e-6
}
