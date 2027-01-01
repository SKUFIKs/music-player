package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/auth"
	"music-player-backend/internal/domain"
)

func TestMeSuccess(t *testing.T) {
	env := newTestEnv(t)
	createdAt := time.Date(2026, 12, 26, 13, 0, 0, 0, time.FixedZone("UTC+3", 3*60*60))
	env.auth.currentUserFn = func(_ context.Context, userID uuid.UUID) (domain.User, error) {
		if userID != testUserID {
			t.Errorf("CurrentUser userID = %s, want %s", userID, testUserID)
		}
		return domain.User{
			ID:           testUserID,
			Username:     "alex",
			PasswordHash: "must-not-leak",
			Role:         domain.RoleAdmin,
			CreatedAt:    createdAt,
		}, nil
	}

	rec := env.requestWithBearer(http.MethodGet, "/api/v1/me", "", "Bearer valid-token")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
	assertJSONContentType(t, rec)
	got := decodeBody[userProfileResponse](t, rec)
	want := userProfileResponse{
		ID:        testUserID.String(),
		Username:  "alex",
		Role:      "admin",
		CreatedAt: "2026-12-26T10:00:00Z",
	}
	if got != want {
		t.Fatalf("response = %+v, want %+v", got, want)
	}
	if env.auth.currentUserCalls != 1 || env.auth.lastCurrentUserID != testUserID {
		t.Fatalf("CurrentUser calls = %d, last id = %s", env.auth.currentUserCalls, env.auth.lastCurrentUserID)
	}
	if env.tokens.callCount() != 1 {
		t.Fatalf("token parser calls = %d, want 1", env.tokens.callCount())
	}
	for _, unexpected := range []string{"must-not-leak", "password", "access_token"} {
		if strings.Contains(rec.Body.String(), unexpected) {
			t.Fatalf("response leaked %q: %s", unexpected, rec.Body.String())
		}
	}
	if len(env.metrics.attempts()) != 0 || len(env.metrics.eventCalls()) != 0 {
		t.Fatalf("unexpected domain metrics: attempts=%+v events=%+v", env.metrics.attempts(), env.metrics.eventCalls())
	}
	if records := env.metrics.requestRecords(); len(records) != 1 || records[0].route != "/api/v1/me" || records[0].status != http.StatusOK {
		t.Fatalf("metrics records = %+v, want GET /api/v1/me 200", records)
	}
}

func TestMeErrors(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		unknown    bool
	}{
		{
			name:       "user deleted",
			err:        domain.ErrUserNotFound,
			wantStatus: http.StatusUnauthorized,
			wantCode:   "UNAUTHORIZED",
		},
		{
			name:       "wrapped user not found",
			err:        fmt.Errorf("find user: %w", domain.ErrUserNotFound),
			wantStatus: http.StatusUnauthorized,
			wantCode:   "UNAUTHORIZED",
		},
		{
			name:       "validation error",
			err:        fmt.Errorf("%w: user_id is required", domain.ErrValidation),
			wantStatus: http.StatusBadRequest,
			wantCode:   "VALIDATION_ERROR",
		},
		{
			name:       "storage failure",
			err:        errors.New("select users failed: secret detail"),
			wantStatus: http.StatusInternalServerError,
			wantCode:   "INTERNAL_ERROR",
			unknown:    true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.auth.currentUserFn = func(context.Context, uuid.UUID) (domain.User, error) {
				return domain.User{}, tc.err
			}

			rec := env.requestWithBearer(http.MethodGet, "/api/v1/me", "", "Bearer valid-token")

			assertAPIError(t, rec, tc.wantStatus, tc.wantCode)
			if env.auth.currentUserCalls != 1 {
				t.Fatalf("CurrentUser calls = %d, want 1", env.auth.currentUserCalls)
			}
			if tc.unknown {
				if strings.Contains(rec.Body.String(), "secret detail") {
					t.Fatalf("internal error detail leaked: %s", rec.Body.String())
				}
				if !strings.Contains(env.logs.String(), "select users failed") {
					t.Fatalf("unknown error was not logged: %s", env.logs.String())
				}
			}
		})
	}
}

func TestMeRequiresBearerToken(t *testing.T) {
	tests := []struct {
		name          string
		authorization string
		tokenErr      error
	}{
		{name: "missing header"},
		{name: "invalid scheme", authorization: "Basic abc"},
		{name: "empty token", authorization: "Bearer "},
		{name: "invalid token", authorization: "Bearer bad-token", tokenErr: auth.ErrInvalidAccessToken},
		{name: "expired token", authorization: "Bearer expired-token", tokenErr: auth.ErrInvalidAccessToken},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.tokens.err = tc.tokenErr

			rec := env.requestWithBearer(http.MethodGet, "/api/v1/me", "", tc.authorization)

			assertAPIError(t, rec, http.StatusUnauthorized, "UNAUTHORIZED")
			if env.auth.currentUserCalls != 0 {
				t.Fatalf("CurrentUser called %d times without valid bearer", env.auth.currentUserCalls)
			}
		})
	}
}

func TestLibraryLikesSuccess(t *testing.T) {
	env := newTestEnv(t)
	likedAtOne := time.Date(2026, 12, 26, 13, 5, 0, 0, time.FixedZone("UTC+3", 3*60*60))
	likedAtTwo := time.Date(2026, 12, 26, 9, 0, 0, 123000000, time.UTC)
	secondTrackID := uuid.MustParse("44444444-4444-7444-8444-444444444444")

	env.store.listLikedFn = func(
		_ context.Context,
		userID uuid.UUID,
		limit, offset int,
	) ([]domain.LikedTrack, int, error) {
		if userID != testUserID {
			t.Errorf("userID = %s, want %s", userID, testUserID)
		}
		if limit != 50 || offset != 0 {
			t.Errorf("limit/offset = %d/%d, want 50/0", limit, offset)
		}
		return []domain.LikedTrack{
			{
				TrackID:     testTrackID,
				Artist:      "Rick Astley",
				Title:       "Never Gonna Give You Up",
				Album:       "Whenever You Need Somebody",
				DurationSec: 213,
				CoverURL:    "https://example.com/cover.jpg",
				LikedAt:     likedAtOne,
				Sources: []domain.TrackSource{
					{Provider: domain.ProviderYTMusic, ExternalID: "dQw4w9WgXcQ"},
					{Provider: domain.ProviderSoundCloud, ExternalID: "sc-123"},
				},
			},
			{
				TrackID:     secondTrackID,
				Artist:      "Artist Two",
				Title:       "Title Two",
				Album:       "",
				DurationSec: 90,
				CoverURL:    "",
				LikedAt:     likedAtTwo,
				Sources:     nil,
			},
		}, 7, nil
	}

	rec := env.requestWithBearer(http.MethodGet, "/api/v1/library/likes", "", "Bearer valid-token")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
	assertJSONContentType(t, rec)
	got := decodeBody[libraryLikesResponse](t, rec)
	if got.Total != 7 || got.Limit != 50 || got.Offset != 0 {
		t.Fatalf("pagination fields = total:%d limit:%d offset:%d, want 7/50/0", got.Total, got.Limit, got.Offset)
	}
	if len(got.Items) != 2 {
		t.Fatalf("items length = %d, want 2", len(got.Items))
	}
	wantFirst := likedTrackResponse{
		TrackID:     testTrackID.String(),
		Artist:      "Rick Astley",
		Title:       "Never Gonna Give You Up",
		Album:       "Whenever You Need Somebody",
		DurationSec: 213,
		CoverURL:    "https://example.com/cover.jpg",
		LikedAt:     "2026-12-26T10:05:00Z",
		Sources: []trackSourceResponse{
			{Provider: "yt_music", ExternalID: "dQw4w9WgXcQ"},
			{Provider: "soundcloud", ExternalID: "sc-123"},
		},
	}
	if fmt.Sprint(got.Items[0]) != fmt.Sprint(wantFirst) {
		t.Fatalf("items[0] = %+v, want %+v", got.Items[0], wantFirst)
	}
	wantSecond := likedTrackResponse{
		TrackID:     secondTrackID.String(),
		Artist:      "Artist Two",
		Title:       "Title Two",
		Album:       "",
		DurationSec: 90,
		CoverURL:    "",
		LikedAt:     "2026-12-26T09:00:00Z",
		Sources:     []trackSourceResponse{},
	}
	if fmt.Sprint(got.Items[1]) != fmt.Sprint(wantSecond) {
		t.Fatalf("items[1] = %+v, want %+v", got.Items[1], wantSecond)
	}
	if !strings.Contains(rec.Body.String(), `"sources":[]`) {
		t.Fatalf("nil sources serialized as null, body = %s", rec.Body.String())
	}
	if env.store.listLikedCalls != 1 || env.store.lastLikedUser != testUserID {
		t.Fatalf("ListLikedTracks calls = %d, last user = %s", env.store.listLikedCalls, env.store.lastLikedUser)
	}
	if _, reactionCalls, eventsCalls := env.store.calls(); reactionCalls != 0 || eventsCalls != 0 {
		t.Fatalf("unrelated store calls: reaction=%d events=%d", reactionCalls, eventsCalls)
	}
	if len(env.metrics.attempts()) != 0 || len(env.metrics.eventCalls()) != 0 {
		t.Fatalf("unexpected domain metrics: attempts=%+v events=%+v", env.metrics.attempts(), env.metrics.eventCalls())
	}
}

func TestLibraryLikesEmptyResultSerializesEmptyArray(t *testing.T) {
	env := newTestEnv(t)
	rec := env.requestWithBearer(http.MethodGet, "/api/v1/library/likes", "", "Bearer valid-token")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
	want := `{"items":[],"total":0,"limit":50,"offset":0}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("body = %s, want %s", got, want)
	}
}

func TestLibraryLikesPaginationQuery(t *testing.T) {
	tests := []struct {
		name       string
		target     string
		wantLimit  int
		wantOffset int
	}{
		{name: "defaults", target: "/api/v1/library/likes", wantLimit: 50, wantOffset: 0},
		{name: "explicit defaults", target: "/api/v1/library/likes?limit=50&offset=0", wantLimit: 50, wantOffset: 0},
		{name: "minimum limit", target: "/api/v1/library/likes?limit=1", wantLimit: 1, wantOffset: 0},
		{name: "maximum limit", target: "/api/v1/library/likes?limit=100", wantLimit: 100, wantOffset: 0},
		{name: "custom page", target: "/api/v1/library/likes?limit=7&offset=3", wantLimit: 7, wantOffset: 3},
		{name: "offset only", target: "/api/v1/library/likes?offset=25", wantLimit: 50, wantOffset: 25},
		{name: "leading zeroes", target: "/api/v1/library/likes?limit=007&offset=002", wantLimit: 7, wantOffset: 2},
		{name: "unrelated query param ignored", target: "/api/v1/library/likes?limit=5&sort=bad&offset=1", wantLimit: 5, wantOffset: 1},
		{name: "large offset", target: "/api/v1/library/likes?offset=1000000", wantLimit: 50, wantOffset: 1000000},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)

			rec := env.requestWithBearer(http.MethodGet, tc.target, "", "Bearer valid-token")

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
			}
			got := decodeBody[libraryLikesResponse](t, rec)
			if got.Limit != tc.wantLimit || got.Offset != tc.wantOffset {
				t.Fatalf("response limit/offset = %d/%d, want %d/%d", got.Limit, got.Offset, tc.wantLimit, tc.wantOffset)
			}
			if env.store.listLikedCalls != 1 ||
				env.store.lastLikedLimit != tc.wantLimit ||
				env.store.lastLikedOffset != tc.wantOffset ||
				env.store.lastLikedUser != testUserID {
				t.Fatalf("store call = calls:%d user:%s limit:%d offset:%d, want 1/%s/%d/%d",
					env.store.listLikedCalls, env.store.lastLikedUser,
					env.store.lastLikedLimit, env.store.lastLikedOffset,
					testUserID, tc.wantLimit, tc.wantOffset)
			}
		})
	}
}

func TestLibraryLikesInvalidPagination(t *testing.T) {
	tests := []struct {
		name   string
		target string
	}{
		{name: "zero limit", target: "/api/v1/library/likes?limit=0"},
		{name: "negative limit", target: "/api/v1/library/likes?limit=-1"},
		{name: "limit above maximum", target: "/api/v1/library/likes?limit=101"},
		{name: "non-numeric limit", target: "/api/v1/library/likes?limit=abc"},
		{name: "fractional limit", target: "/api/v1/library/likes?limit=1.5"},
		{name: "empty limit", target: "/api/v1/library/likes?limit="},
		{name: "space limit", target: "/api/v1/library/likes?limit=%205"},
		{name: "overflowing limit", target: "/api/v1/library/likes?limit=999999999999999999999999"},
		{name: "negative offset", target: "/api/v1/library/likes?offset=-1"},
		{name: "non-numeric offset", target: "/api/v1/library/likes?offset=abc"},
		{name: "fractional offset", target: "/api/v1/library/likes?offset=0.5"},
		{name: "empty offset", target: "/api/v1/library/likes?offset="},
		{name: "overflowing offset", target: "/api/v1/library/likes?offset=999999999999999999999999"},
		{name: "invalid limit with valid offset", target: "/api/v1/library/likes?limit=0&offset=10"},
		{name: "valid limit with invalid offset", target: "/api/v1/library/likes?limit=10&offset=-2"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)

			rec := env.requestWithBearer(http.MethodGet, tc.target, "", "Bearer valid-token")

			assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")
			if env.store.listLikedCalls != 0 {
				t.Fatalf("ListLikedTracks called %d times, want 0", env.store.listLikedCalls)
			}
			if len(env.metrics.attempts()) != 0 {
				t.Fatalf("auth attempts = %+v, want none", env.metrics.attempts())
			}
		})
	}
}

func TestLibraryLikesStoreErrors(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		unknown    bool
	}{
		{
			name:       "validation error",
			err:        fmt.Errorf("list likes: %w", domain.ErrValidation),
			wantStatus: http.StatusBadRequest,
			wantCode:   "VALIDATION_ERROR",
		},
		{
			name:       "user not found",
			err:        domain.ErrUserNotFound,
			wantStatus: http.StatusUnauthorized,
			wantCode:   "UNAUTHORIZED",
		},
		{
			name:       "storage failure",
			err:        errors.New("query track_sources failed: sensitive"),
			wantStatus: http.StatusInternalServerError,
			wantCode:   "INTERNAL_ERROR",
			unknown:    true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.store.listLikedFn = func(context.Context, uuid.UUID, int, int) ([]domain.LikedTrack, int, error) {
				return nil, 0, tc.err
			}

			rec := env.requestWithBearer(http.MethodGet, "/api/v1/library/likes", "", "Bearer valid-token")

			assertAPIError(t, rec, tc.wantStatus, tc.wantCode)
			if env.store.listLikedCalls != 1 {
				t.Fatalf("ListLikedTracks calls = %d, want 1", env.store.listLikedCalls)
			}
			if tc.unknown {
				if strings.Contains(rec.Body.String(), "sensitive") {
					t.Fatalf("internal error detail leaked: %s", rec.Body.String())
				}
				if !strings.Contains(env.logs.String(), "query track_sources failed") {
					t.Fatalf("unknown error was not logged: %s", env.logs.String())
				}
			}
		})
	}
}

func TestLibraryLikesRequiresBearerToken(t *testing.T) {
	tests := []struct {
		name          string
		authorization string
		tokenErr      error
	}{
		{name: "missing header"},
		{name: "invalid scheme", authorization: "Basic abc"},
		{name: "empty token", authorization: "Bearer "},
		{name: "invalid token", authorization: "Bearer bad-token", tokenErr: auth.ErrInvalidAccessToken},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.tokens.err = tc.tokenErr

			rec := env.requestWithBearer(http.MethodGet, "/api/v1/library/likes?limit=5", "", tc.authorization)

			assertAPIError(t, rec, http.StatusUnauthorized, "UNAUTHORIZED")
			if env.store.listLikedCalls != 0 {
				t.Fatalf("ListLikedTracks called %d times without valid bearer", env.store.listLikedCalls)
			}
		})
	}
}
