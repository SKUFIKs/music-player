package httpapi

import (
	"context"
	"encoding/csv"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

type fakeAdmin struct {
	mu sync.Mutex

	overviewFn func(context.Context, int) (domain.AdminOverview, error)
	invitesFn  func(context.Context, int, int) (domain.AdminInvitePage, error)
	eventsFn   func(
		context.Context,
		domain.AdminListeningEventFilter,
	) (domain.AdminListeningEventPage, error)
	listeningExportFn func(
		context.Context,
		int,
		func(domain.AdminListeningExportRow) error,
	) error
	recommendationExportFn func(
		context.Context,
		int,
		func(domain.AdminRecommendationExportRow) error,
	) error

	overviewCalls int
	invitesCalls  int
	eventsCalls   int
	lastDays      int
	lastLimit     int
	lastOffset    int
}

func (f *fakeAdmin) Overview(ctx context.Context, days int) (domain.AdminOverview, error) {
	f.mu.Lock()
	f.overviewCalls++
	f.lastDays = days
	fn := f.overviewFn
	f.mu.Unlock()
	if fn == nil {
		return domain.AdminOverview{}, nil
	}
	return fn(ctx, days)
}

func (f *fakeAdmin) ListInvites(
	ctx context.Context,
	limit, offset int,
) (domain.AdminInvitePage, error) {
	f.mu.Lock()
	f.invitesCalls++
	f.lastLimit = limit
	f.lastOffset = offset
	fn := f.invitesFn
	f.mu.Unlock()
	if fn == nil {
		return domain.AdminInvitePage{}, nil
	}
	return fn(ctx, limit, offset)
}

func (f *fakeAdmin) ListeningEvents(
	ctx context.Context,
	filter domain.AdminListeningEventFilter,
) (domain.AdminListeningEventPage, error) {
	f.mu.Lock()
	f.eventsCalls++
	fn := f.eventsFn
	f.mu.Unlock()
	if fn == nil {
		return domain.AdminListeningEventPage{
			Items:  []domain.AdminListeningEvent{},
			Limit:  filter.Limit,
			Offset: filter.Offset,
		}, nil
	}
	return fn(ctx, filter)
}

func (f *fakeAdmin) StreamListeningExport(
	ctx context.Context,
	days int,
	emit func(domain.AdminListeningExportRow) error,
) error {
	if f.listeningExportFn == nil {
		return nil
	}
	return f.listeningExportFn(ctx, days, emit)
}

func (f *fakeAdmin) StreamRecommendationExport(
	ctx context.Context,
	days int,
	emit func(domain.AdminRecommendationExportRow) error,
) error {
	if f.recommendationExportFn == nil {
		return nil
	}
	return f.recommendationExportFn(ctx, days, emit)
}

func (f *fakeAdmin) stats() (overviewCalls, invitesCalls, days, limit, offset int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.overviewCalls, f.invitesCalls, f.lastDays, f.lastLimit, f.lastOffset
}

func TestAdminEndpointsRequireAuthenticationAndAdminRole(t *testing.T) {
	endpoints := []string{
		"/api/v1/admin/overview",
		"/api/v1/admin/invites",
		"/api/v1/admin/listening/events",
		"/api/v1/admin/listening/export",
		"/api/v1/admin/recommendations/export",
	}

	for _, target := range endpoints {
		t.Run(target+"/no bearer", func(t *testing.T) {
			env := newTestEnv(t)
			rec := env.request(http.MethodGet, target, "")
			assertAPIError(t, rec, http.StatusUnauthorized, "UNAUTHORIZED")
			if overviewCalls, inviteCalls, _, _, _ := env.admin.stats(); overviewCalls+inviteCalls != 0 {
				t.Fatalf("admin service called without authentication")
			}
		})

		t.Run(target+"/invalid bearer", func(t *testing.T) {
			env := newTestEnv(t)
			env.tokens.err = errors.New("invalid token")
			rec := env.requestWithBearer(http.MethodGet, target, "", "Bearer invalid-token")
			assertAPIError(t, rec, http.StatusUnauthorized, "UNAUTHORIZED")
			if overviewCalls, inviteCalls, _, _, _ := env.admin.stats(); overviewCalls+inviteCalls != 0 {
				t.Fatalf("admin service called with invalid token")
			}
		})

		t.Run(target+"/non-admin", func(t *testing.T) {
			env := newTestEnv(t)
			env.tokens.principal.Role = domain.RoleUser
			rec := env.requestWithBearer(http.MethodGet, target, "", "Bearer valid-token")
			assertAPIError(t, rec, http.StatusForbidden, "FORBIDDEN")
			if overviewCalls, inviteCalls, _, _, _ := env.admin.stats(); overviewCalls+inviteCalls != 0 {
				t.Fatalf("admin service called by non-admin user")
			}
		})
	}
}

func TestAdminOverviewQueryValidation(t *testing.T) {
	targets := []string{
		"/api/v1/admin/overview?days=abc",
		"/api/v1/admin/overview?days=",
		"/api/v1/admin/overview?days=0",
		"/api/v1/admin/overview?days=-1",
		"/api/v1/admin/overview?days=366",
		"/api/v1/admin/overview?days=1.5",
	}

	for _, target := range targets {
		t.Run(target, func(t *testing.T) {
			env := newTestEnv(t)
			env.tokens.principal.Role = domain.RoleAdmin

			rec := env.requestWithBearer(http.MethodGet, target, "", "Bearer valid-token")

			assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")
			if overviewCalls, _, _, _, _ := env.admin.stats(); overviewCalls != 0 {
				t.Fatalf("Overview called %d times after invalid query", overviewCalls)
			}
			for _, entry := range env.logEntries(t) {
				if entry["msg"] == "request failed" {
					t.Fatalf("validation error was unexpectedly logged as request failure: %+v", entry)
				}
			}
		})
	}
}

func TestAdminOverviewDefaultsAndBounds(t *testing.T) {
	tests := []struct {
		target   string
		wantDays int
	}{
		{target: "/api/v1/admin/overview", wantDays: 30},
		{target: "/api/v1/admin/overview?days=1", wantDays: 1},
		{target: "/api/v1/admin/overview?days=7", wantDays: 7},
		{target: "/api/v1/admin/overview?days=365", wantDays: 365},
	}

	for _, tt := range tests {
		t.Run(tt.target, func(t *testing.T) {
			env := newTestEnv(t)
			env.tokens.principal.Role = domain.RoleAdmin

			rec := env.requestWithBearer(http.MethodGet, tt.target, "", "Bearer valid-token")

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
			}
			overviewCalls, _, days, _, _ := env.admin.stats()
			if overviewCalls != 1 {
				t.Fatalf("Overview calls = %d, want 1", overviewCalls)
			}
			if days != tt.wantDays {
				t.Errorf("Overview days = %d, want %d", days, tt.wantDays)
			}
		})
	}
}

func TestAdminOverviewSuccessSerialization(t *testing.T) {
	env := newTestEnv(t)
	env.tokens.principal.Role = domain.RoleAdmin

	from := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	generatedAt := time.Date(2026, 12, 25, 15, 0, 0, 0, time.FixedZone("UTC+3", 3*60*60))
	trackID := testTrackID
	env.admin.overviewFn = func(_ context.Context, days int) (domain.AdminOverview, error) {
		if days != 7 {
			t.Errorf("service days = %d, want 7", days)
		}
		return domain.AdminOverview{
			GeneratedAt: generatedAt,
			Period: domain.AdminPeriod{
				Days: 7,
				From: from,
				To:   to,
			},
			Summary: domain.AdminSummary{
				TotalUsers:       10,
				NewUsers:         3,
				ActiveListeners:  4,
				TotalEvents:      20,
				PlayComplete:     9,
				Skips:            6,
				Repeats:          2,
				Likes:            2,
				Dislikes:         1,
				CompletionRate:   0.6,
				SkipRate:         0.4,
				ListeningMinutes: 42.5,
				TotalTracks:      100,
				TotalPlaylists:   8,
			},
			Daily: []domain.AdminDailyStat{
				{
					Date:             "2026-12-25",
					Events:           20,
					ActiveListeners:  4,
					PlayComplete:     9,
					Skips:            6,
					Repeats:          2,
					Likes:            2,
					Dislikes:         1,
					ListeningMinutes: 42.5,
				},
			},
			Hourly: []domain.AdminHourlyStat{
				{Hour: 14, Events: 3, ActiveListeners: 2, ListeningMinutes: 4.5},
			},
			EventTypes: []domain.AdminEventTypeStat{
				{EventType: domain.EventPlayComplete, Count: 9, Share: 0.45},
			},
			TopTracks: []domain.AdminTopTrack{
				{
					TrackID:          trackID,
					Artist:           "Artist",
					Title:            "Title",
					Events:           12,
					PlayComplete:     5,
					Skips:            3,
					Repeats:          2,
					Likes:            1,
					Dislikes:         1,
					UniqueListeners:  3,
					ListeningMinutes: 12.25,
				},
			},
			TopArtists: []domain.AdminTopArtist{
				{
					Artist:           "Artist",
					Events:           12,
					PlayComplete:     5,
					Skips:            3,
					UniqueListeners:  3,
					ListeningMinutes: 12.25,
				},
			},
		}, nil
	}

	rec := env.requestWithBearer(http.MethodGet, "/api/v1/admin/overview?days=7", "", "Bearer valid-token")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
	assertJSONContentType(t, rec)
	body := decodeBody[adminOverviewResponse](t, rec)
	if body.GeneratedAt != "2026-12-25T12:00:00Z" {
		t.Errorf("generated_at = %q, want UTC RFC3339", body.GeneratedAt)
	}
	if body.Period.Days != 7 || body.Period.From != "2026-12-19T00:00:00Z" || body.Period.To != "2026-12-25T12:00:00Z" {
		t.Errorf("period = %+v", body.Period)
	}
	wantSummary := adminSummaryResponse{
		TotalUsers:       10,
		NewUsers:         3,
		ActiveListeners:  4,
		TotalEvents:      20,
		PlayComplete:     9,
		Skips:            6,
		Repeats:          2,
		Likes:            2,
		Dislikes:         1,
		CompletionRate:   0.6,
		SkipRate:         0.4,
		ListeningMinutes: 42.5,
		TotalTracks:      100,
		TotalPlaylists:   8,
	}
	if body.Summary != wantSummary {
		t.Errorf("summary = %+v, want %+v", body.Summary, wantSummary)
	}
	if len(body.Daily) != 1 || body.Daily[0].Date != "2026-12-25" || body.Daily[0].ListeningMinutes != 42.5 {
		t.Errorf("daily = %+v", body.Daily)
	}
	if len(body.Hourly) != 1 || body.Hourly[0].Hour != 14 || body.Hourly[0].Events != 3 ||
		body.Hourly[0].ActiveListeners != 2 || body.Hourly[0].ListeningMinutes != 4.5 {
		t.Errorf("hourly = %+v", body.Hourly)
	}
	if len(body.EventTypes) != 1 || body.EventTypes[0].EventType != "play_complete" || body.EventTypes[0].Count != 9 || body.EventTypes[0].Share != 0.45 {
		t.Errorf("event_types = %+v", body.EventTypes)
	}
	if len(body.TopTracks) != 1 {
		t.Fatalf("top_tracks = %+v, want 1 item", body.TopTracks)
	}
	top := body.TopTracks[0]
	if top.TrackID != trackID.String() || top.Artist != "Artist" || top.Title != "Title" ||
		top.Events != 12 || top.PlayComplete != 5 || top.Skips != 3 || top.Repeats != 2 ||
		top.Likes != 1 || top.Dislikes != 1 || top.UniqueListeners != 3 || top.ListeningMinutes != 12.25 {
		t.Errorf("top track = %+v", top)
	}
	if len(body.TopArtists) != 1 || body.TopArtists[0].Artist != "Artist" ||
		body.TopArtists[0].Events != 12 || body.TopArtists[0].PlayComplete != 5 ||
		body.TopArtists[0].Skips != 3 || body.TopArtists[0].UniqueListeners != 3 ||
		body.TopArtists[0].ListeningMinutes != 12.25 {
		t.Errorf("top artists = %+v", body.TopArtists)
	}
}

func TestAdminOverviewEmptyArraysSerializeAsEmptyLists(t *testing.T) {
	env := newTestEnv(t)
	env.tokens.principal.Role = domain.RoleAdmin
	env.admin.overviewFn = func(context.Context, int) (domain.AdminOverview, error) {
		return domain.AdminOverview{}, nil
	}

	rec := env.requestWithBearer(http.MethodGet, "/api/v1/admin/overview", "", "Bearer valid-token")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
	raw := rec.Body.String()
	for _, fragment := range []string{`"daily":[]`, `"event_types":[]`, `"top_tracks":[]`} {
		if !strings.Contains(raw, fragment) {
			t.Errorf("body does not contain %s: %s", fragment, raw)
		}
	}
	if strings.Contains(raw, `"daily":null`) || strings.Contains(raw, `"event_types":null`) || strings.Contains(raw, `"top_tracks":null`) {
		t.Fatalf("empty arrays serialized as null: %s", raw)
	}
}

func TestAdminInvitesQueryValidation(t *testing.T) {
	targets := []string{
		"/api/v1/admin/invites?limit=abc",
		"/api/v1/admin/invites?limit=",
		"/api/v1/admin/invites?limit=0",
		"/api/v1/admin/invites?limit=-1",
		"/api/v1/admin/invites?limit=101",
		"/api/v1/admin/invites?limit=1.5",
		"/api/v1/admin/invites?offset=abc",
		"/api/v1/admin/invites?offset=",
		"/api/v1/admin/invites?offset=-1",
	}

	for _, target := range targets {
		t.Run(target, func(t *testing.T) {
			env := newTestEnv(t)
			env.tokens.principal.Role = domain.RoleAdmin

			rec := env.requestWithBearer(http.MethodGet, target, "", "Bearer valid-token")

			assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")
			if _, inviteCalls, _, _, _ := env.admin.stats(); inviteCalls != 0 {
				t.Fatalf("ListInvites called %d times after invalid query", inviteCalls)
			}
		})
	}
}

func TestAdminInvitesDefaultsAndBounds(t *testing.T) {
	tests := []struct {
		target     string
		wantLimit  int
		wantOffset int
	}{
		{target: "/api/v1/admin/invites", wantLimit: 20, wantOffset: 0},
		{target: "/api/v1/admin/invites?limit=1&offset=0", wantLimit: 1, wantOffset: 0},
		{target: "/api/v1/admin/invites?limit=100&offset=25", wantLimit: 100, wantOffset: 25},
	}

	for _, tt := range tests {
		t.Run(tt.target, func(t *testing.T) {
			env := newTestEnv(t)
			env.tokens.principal.Role = domain.RoleAdmin

			rec := env.requestWithBearer(http.MethodGet, tt.target, "", "Bearer valid-token")

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
			}
			_, inviteCalls, _, limit, offset := env.admin.stats()
			if inviteCalls != 1 {
				t.Fatalf("ListInvites calls = %d, want 1", inviteCalls)
			}
			if limit != tt.wantLimit || offset != tt.wantOffset {
				t.Errorf("ListInvites args = (%d, %d), want (%d, %d)", limit, offset, tt.wantLimit, tt.wantOffset)
			}
			body := decodeBody[adminInvitesResponse](t, rec)
			if body.Limit != tt.wantLimit || body.Offset != tt.wantOffset {
				t.Errorf("response limit/offset = %d/%d, want %d/%d", body.Limit, body.Offset, tt.wantLimit, tt.wantOffset)
			}
			if body.Items == nil {
				t.Error("items is nil, want empty list")
			}
		})
	}
}

func TestAdminInvitesSuccessSerialization(t *testing.T) {
	env := newTestEnv(t)
	env.tokens.principal.Role = domain.RoleAdmin

	expiresAt := time.Date(2026, 12, 28, 15, 0, 0, 0, time.FixedZone("UTC+3", 3*60*60))
	createdAt := time.Date(2026, 12, 25, 15, 0, 0, 0, time.FixedZone("UTC+3", 3*60*60))
	usedAt := time.Date(2026, 12, 25, 16, 0, 0, 0, time.FixedZone("UTC+3", 3*60*60))
	usedBy := "bob"
	env.admin.invitesFn = func(_ context.Context, limit, offset int) (domain.AdminInvitePage, error) {
		return domain.AdminInvitePage{
			Items: []domain.AdminInviteItem{
				{
					Code:              "INV-ACTIVE",
					Status:            "active",
					CreatedByUsername: "admin",
					UsedByUsername:    nil,
					ExpiresAt:         expiresAt,
					UsedAt:            nil,
					CreatedAt:         createdAt,
				},
				{
					Code:              "INV-USED",
					Status:            "used",
					CreatedByUsername: "",
					UsedByUsername:    &usedBy,
					ExpiresAt:         expiresAt,
					UsedAt:            &usedAt,
					CreatedAt:         createdAt,
				},
			},
			Total:  2,
			Limit:  limit,
			Offset: offset,
		}, nil
	}

	rec := env.requestWithBearer(http.MethodGet, "/api/v1/admin/invites?limit=10&offset=5", "", "Bearer valid-token")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
	assertJSONContentType(t, rec)
	raw := rec.Body.String()
	for _, fragment := range []string{`"used_by_username":null`, `"used_at":null`} {
		if !strings.Contains(raw, fragment) {
			t.Errorf("body does not contain null field %s: %s", fragment, raw)
		}
	}
	body := decodeBody[adminInvitesResponse](t, rec)
	if body.Total != 2 || body.Limit != 10 || body.Offset != 5 {
		t.Errorf("page metadata = %+v", body)
	}
	if len(body.Items) != 2 {
		t.Fatalf("items = %+v, want 2", body.Items)
	}
	active := body.Items[0]
	if active.Code != "INV-ACTIVE" || active.Status != "active" || active.CreatedByUsername != "admin" ||
		active.UsedByUsername != nil || active.UsedAt != nil ||
		active.ExpiresAt != "2026-12-28T12:00:00Z" || active.CreatedAt != "2026-12-25T12:00:00Z" {
		t.Errorf("active invite = %+v", active)
	}
	used := body.Items[1]
	if used.Code != "INV-USED" || used.Status != "used" || used.CreatedByUsername != "" ||
		used.UsedByUsername == nil || *used.UsedByUsername != "bob" ||
		used.UsedAt == nil || *used.UsedAt != "2026-12-25T13:00:00Z" {
		t.Errorf("used invite = %+v", used)
	}
}

func TestAdminNilServiceReturns500(t *testing.T) {
	for _, target := range []string{"/api/v1/admin/overview", "/api/v1/admin/invites"} {
		t.Run(target, func(t *testing.T) {
			env := newTestEnv(t)
			env.tokens.principal.Role = domain.RoleAdmin
			deps := env.api.deps
			deps.Admin = nil
			router := NewRouter(deps)

			req := httptest.NewRequest(http.MethodGet, target, nil)
			req.Header.Set("Authorization", "Bearer valid-token")
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			detail := assertAPIError(t, rec, http.StatusInternalServerError, "INTERNAL_ERROR")
			if detail.Message != "Internal server error" {
				t.Errorf("message = %q, want generic internal error", detail.Message)
			}
		})
	}
}

func TestAdminServiceErrorsMapToResponses(t *testing.T) {
	t.Run("repository failure overview", func(t *testing.T) {
		env := newTestEnv(t)
		env.tokens.principal.Role = domain.RoleAdmin
		env.admin.overviewFn = func(context.Context, int) (domain.AdminOverview, error) {
			return domain.AdminOverview{}, errors.New("sensitive database failure")
		}

		rec := env.requestWithBearer(http.MethodGet, "/api/v1/admin/overview", "", "Bearer valid-token")

		detail := assertAPIError(t, rec, http.StatusInternalServerError, "INTERNAL_ERROR")
		if detail.Message != "Internal server error" {
			t.Errorf("message = %q, want generic internal error", detail.Message)
		}
		if strings.Contains(rec.Body.String(), "sensitive database failure") {
			t.Fatalf("internal error details leaked: %s", rec.Body.String())
		}
		entries := env.logEntries(t)
		if len(entries) == 0 {
			t.Fatal("expected error to be logged")
		}
		found := false
		for _, entry := range entries {
			if entry["msg"] == "request failed" {
				found = true
				if got, _ := entry["error"].(string); !strings.Contains(got, "sensitive database failure") {
					t.Errorf("logged error = %q, want original error", got)
				}
			}
		}
		if !found {
			t.Error("request failure was not logged")
		}
	})

	t.Run("repository failure invites", func(t *testing.T) {
		env := newTestEnv(t)
		env.tokens.principal.Role = domain.RoleAdmin
		env.admin.invitesFn = func(context.Context, int, int) (domain.AdminInvitePage, error) {
			return domain.AdminInvitePage{}, errors.New("sensitive database failure")
		}

		rec := env.requestWithBearer(http.MethodGet, "/api/v1/admin/invites", "", "Bearer valid-token")

		detail := assertAPIError(t, rec, http.StatusInternalServerError, "INTERNAL_ERROR")
		if detail.Message != "Internal server error" {
			t.Errorf("message = %q, want generic internal error", detail.Message)
		}
		if strings.Contains(rec.Body.String(), "sensitive database failure") {
			t.Fatalf("internal error details leaked: %s", rec.Body.String())
		}
	})

	t.Run("validation error from service", func(t *testing.T) {
		env := newTestEnv(t)
		env.tokens.principal.Role = domain.RoleAdmin
		env.admin.overviewFn = func(context.Context, int) (domain.AdminOverview, error) {
			return domain.AdminOverview{}, validationError("bad period")
		}

		rec := env.requestWithBearer(http.MethodGet, "/api/v1/admin/overview", "", "Bearer valid-token")

		assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")
	})
}

func TestAdminListeningEventsFilterAndSerialization(t *testing.T) {
	env := newTestEnv(t)
	env.tokens.principal.Role = domain.RoleAdmin
	userID := uuid.MustParse("11111111-1111-7111-8111-111111111111")
	trackID := uuid.MustParse("22222222-2222-7222-8222-222222222222")
	recommendationID := uuid.MustParse("33333333-3333-7333-8333-333333333333")
	createdAt := time.Date(2026, 12, 25, 12, 30, 0, 0, time.UTC)
	var gotFilter domain.AdminListeningEventFilter
	env.admin.eventsFn = func(
		_ context.Context,
		filter domain.AdminListeningEventFilter,
	) (domain.AdminListeningEventPage, error) {
		gotFilter = filter
		return domain.AdminListeningEventPage{
			Items: []domain.AdminListeningEvent{
				{
					ID:               42,
					CreatedAt:        createdAt,
					UserID:           userID,
					Username:         "alice",
					TrackID:          trackID,
					Artist:           "Artist",
					Title:            "Title",
					EventType:        domain.EventSkip,
					ListenPercent:    17,
					RecommendationID: &recommendationID,
				},
			},
			Total:  1,
			Limit:  5,
			Offset: 10,
		}, nil
	}

	rec := env.requestWithBearer(
		http.MethodGet,
		"/api/v1/admin/listening/events?days=7&limit=5&offset=10&event_type=skip&search=%20rock%20",
		"",
		"Bearer valid-token",
	)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
	if gotFilter.Days != 7 || gotFilter.Limit != 5 || gotFilter.Offset != 10 ||
		gotFilter.EventType != "skip" || gotFilter.Search != "rock" {
		t.Errorf("filter = %+v", gotFilter)
	}
	body := decodeBody[adminListeningEventsResponse](t, rec)
	if body.Total != 1 || body.Limit != 5 || body.Offset != 10 || len(body.Items) != 1 {
		t.Fatalf("page = %+v", body)
	}
	item := body.Items[0]
	if item.ID != 42 || item.CreatedAt != "2026-12-25T12:30:00Z" ||
		item.UserID != userID.String() || item.Username != "alice" ||
		item.TrackID != trackID.String() || item.Artist != "Artist" ||
		item.Title != "Title" || item.EventType != "skip" || item.ListenPercent != 17 ||
		item.RecommendationID == nil || *item.RecommendationID != recommendationID.String() {
		t.Errorf("event = %+v", item)
	}

	defaultsEnv := newTestEnv(t)
	defaultsEnv.tokens.principal.Role = domain.RoleAdmin
	rec = defaultsEnv.requestWithBearer(
		http.MethodGet,
		"/api/v1/admin/listening/events",
		"",
		"Bearer valid-token",
	)
	if rec.Code != http.StatusOK {
		t.Fatalf("defaults status = %d, want 200", rec.Code)
	}
}

func TestAdminListeningEventsQueryValidation(t *testing.T) {
	targets := []string{
		"/api/v1/admin/listening/events?days=0",
		"/api/v1/admin/listening/events?days=366",
		"/api/v1/admin/listening/events?limit=abc",
		"/api/v1/admin/listening/events?limit=0",
		"/api/v1/admin/listening/events?limit=101",
		"/api/v1/admin/listening/events?offset=-1",
		"/api/v1/admin/listening/events?event_type=pause",
		"/api/v1/admin/listening/events?search=" + strings.Repeat("a", domain.MaxAdminListeningSearchLen+1),
	}
	for _, target := range targets {
		t.Run(target, func(t *testing.T) {
			env := newTestEnv(t)
			env.tokens.principal.Role = domain.RoleAdmin
			called := false
			env.admin.eventsFn = func(
				context.Context,
				domain.AdminListeningEventFilter,
			) (domain.AdminListeningEventPage, error) {
				called = true
				return domain.AdminListeningEventPage{}, nil
			}

			rec := env.requestWithBearer(http.MethodGet, target, "", "Bearer valid-token")

			assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")
			if called {
				t.Fatal("service called after invalid query")
			}
		})
	}
}

func TestAdminListeningExportCSV(t *testing.T) {
	env := newTestEnv(t)
	env.tokens.principal.Role = domain.RoleAdmin
	userID := uuid.MustParse("11111111-1111-7111-8111-111111111111")
	trackID := uuid.MustParse("22222222-2222-7222-8222-222222222222")
	recommendationID := uuid.MustParse("33333333-3333-7333-8333-333333333333")
	createdAt := time.Date(2026, 12, 25, 12, 30, 0, 0, time.UTC)
	var gotDays int
	env.admin.listeningExportFn = func(
		_ context.Context,
		days int,
		emit func(domain.AdminListeningExportRow) error,
	) error {
		gotDays = days
		return emit(domain.AdminListeningExportRow{
			EventID:          42,
			CreatedAt:        createdAt,
			UserID:           userID,
			Username:         "=cmd",
			TrackID:          trackID,
			Artist:           "+evil",
			Title:            "-title",
			EventType:        domain.EventPlayComplete,
			ListenPercent:    100,
			RecommendationID: &recommendationID,
		})
	}

	rec := env.requestWithBearer(
		http.MethodGet,
		"/api/v1/admin/listening/export?days=7&format=csv",
		"",
		"Bearer valid-token",
	)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
	if gotDays != 7 {
		t.Errorf("days = %d, want 7", gotDays)
	}
	if got := rec.Header().Get("Content-Type"); got != "text/csv; charset=utf-8" {
		t.Errorf("content-type = %q", got)
	}
	if got := rec.Header().Get("Content-Disposition"); got != `attachment; filename="listening-7d.csv"` {
		t.Errorf("content-disposition = %q", got)
	}
	rows, err := csv.NewReader(strings.NewReader(rec.Body.String())).ReadAll()
	if err != nil {
		t.Fatalf("parse CSV: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2: %v", len(rows), rows)
	}
	wantHeader := []string{
		"event_id", "created_at", "user_id", "username", "track_id", "artist",
		"title", "event_type", "listen_percent", "recommendation_id",
	}
	if strings.Join(rows[0], ",") != strings.Join(wantHeader, ",") {
		t.Errorf("header = %v, want %v", rows[0], wantHeader)
	}
	wantRow := []string{
		"42",
		"2026-12-25T12:30:00Z",
		userID.String(),
		"'=cmd",
		trackID.String(),
		"'+evil",
		"'-title",
		"play_complete",
		"100",
		recommendationID.String(),
	}
	if strings.Join(rows[1], ",") != strings.Join(wantRow, ",") {
		t.Errorf("row = %v, want %v", rows[1], wantRow)
	}
}

func TestAdminRecommendationExportCSV(t *testing.T) {
	env := newTestEnv(t)
	env.tokens.principal.Role = domain.RoleAdmin
	userID := uuid.MustParse("11111111-1111-7111-8111-111111111111")
	trackID := uuid.MustParse("22222222-2222-7222-8222-222222222222")
	recommendationID := uuid.MustParse("33333333-3333-7333-8333-333333333333")
	batchID := uuid.MustParse("44444444-4444-7444-8444-444444444444")
	shownAt := time.Date(2026, 12, 25, 12, 30, 0, 0, time.UTC)
	env.admin.recommendationExportFn = func(
		_ context.Context,
		days int,
		emit func(domain.AdminRecommendationExportRow) error,
	) error {
		if days != 30 {
			t.Errorf("days = %d, want 30", days)
		}
		return emit(domain.AdminRecommendationExportRow{
			ShownAt:          shownAt,
			UserID:           userID,
			Username:         "alice",
			RecommendationID: recommendationID,
			BatchID:          batchID,
			TrackID:          &trackID,
			Artist:           "Artist",
			Title:            "=Title",
			SourceBucket:     domain.RecoBucketFamiliar,
			GraphProvider:    domain.RecoProviderNone,
			RankPosition:     2,
			PredictedScore:   1.25,
			PlayComplete:     3,
			Skips:            1,
			Likes:            2,
			Dislikes:         0,
		})
	}

	rec := env.requestWithBearer(
		http.MethodGet,
		"/api/v1/admin/recommendations/export?days=30",
		"",
		"Bearer valid-token",
	)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Disposition"); got != `attachment; filename="recommendations-30d.csv"` {
		t.Errorf("content-disposition = %q", got)
	}
	rows, err := csv.NewReader(strings.NewReader(rec.Body.String())).ReadAll()
	if err != nil {
		t.Fatalf("parse CSV: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2: %v", len(rows), rows)
	}
	if len(rows[1]) != 16 {
		t.Fatalf("row columns = %d, want 16: %v", len(rows[1]), rows[1])
	}
	if rows[1][0] != "2026-12-25T12:30:00Z" || rows[1][2] != "alice" ||
		rows[1][3] != recommendationID.String() || rows[1][4] != batchID.String() ||
		rows[1][5] != trackID.String() || rows[1][7] != "'=Title" ||
		rows[1][8] != "familiar" || rows[1][9] != "none" ||
		rows[1][10] != "2" || rows[1][12] != "3" || rows[1][13] != "1" ||
		rows[1][14] != "2" || rows[1][15] != "0" {
		t.Errorf("row = %v", rows[1])
	}
}

func TestAdminExportRejectsUnsupportedFormat(t *testing.T) {
	for _, target := range []string{
		"/api/v1/admin/listening/export?format=json",
		"/api/v1/admin/recommendations/export?format=xlsx",
	} {
		t.Run(target, func(t *testing.T) {
			env := newTestEnv(t)
			env.tokens.principal.Role = domain.RoleAdmin
			called := false
			env.admin.listeningExportFn = func(
				context.Context,
				int,
				func(domain.AdminListeningExportRow) error,
			) error {
				called = true
				return nil
			}
			env.admin.recommendationExportFn = func(
				context.Context,
				int,
				func(domain.AdminRecommendationExportRow) error,
			) error {
				called = true
				return nil
			}

			rec := env.requestWithBearer(http.MethodGet, target, "", "Bearer valid-token")

			assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")
			if called {
				t.Fatal("export service called for unsupported format")
			}
		})
	}
}

func TestAdminExportReturnsJSONErrorWhenStreamFailsBeforeRows(t *testing.T) {
	env := newTestEnv(t)
	env.tokens.principal.Role = domain.RoleAdmin
	env.admin.listeningExportFn = func(
		context.Context,
		int,
		func(domain.AdminListeningExportRow) error,
	) error {
		return errors.New("database export failure")
	}

	rec := env.requestWithBearer(
		http.MethodGet,
		"/api/v1/admin/listening/export?days=7",
		"",
		"Bearer valid-token",
	)

	assertAPIError(t, rec, http.StatusInternalServerError, "INTERNAL_ERROR")
	if strings.Contains(rec.Body.String(), "database export failure") {
		t.Fatalf("internal error leaked: %s", rec.Body.String())
	}
}
