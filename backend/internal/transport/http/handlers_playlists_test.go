package httpapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"music-player-backend/internal/auth"
	"music-player-backend/internal/domain"
	"music-player-backend/internal/storage/postgres"
)

// Compile-time check that the PostgreSQL store satisfies the handler contract.
var _ PlaylistStore = (*postgres.Store)(nil)

var (
	playlistTestID      = uuid.MustParse("44444444-4444-7444-8444-444444444444")
	playlistTestTrackID = uuid.MustParse("55555555-5555-7555-8555-555555555555")
)

type playlistStoreCall struct {
	method      string
	userID      uuid.UUID
	playlistID  uuid.UUID
	trackID     uuid.UUID
	createInput domain.PlaylistCreateInput
	updateInput domain.PlaylistUpdateInput
	addInput    domain.PlaylistAddTrackInput
}

type fakePlaylistStore struct {
	mu sync.Mutex

	calls []playlistStoreCall

	listFn   func(context.Context, uuid.UUID) ([]domain.Playlist, error)
	createFn func(context.Context, uuid.UUID, domain.PlaylistCreateInput) (domain.Playlist, error)
	getFn    func(context.Context, uuid.UUID, uuid.UUID) (domain.PlaylistDetail, error)
	updateFn func(context.Context, uuid.UUID, uuid.UUID, domain.PlaylistUpdateInput) (domain.Playlist, error)
	deleteFn func(context.Context, uuid.UUID, uuid.UUID) error
	addFn    func(context.Context, uuid.UUID, uuid.UUID, domain.PlaylistAddTrackInput) (domain.PlaylistTrackAdded, error)
	removeFn func(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) error
}

func clonePlaylistUpdateInput(in domain.PlaylistUpdateInput) domain.PlaylistUpdateInput {
	if in.Title != nil {
		value := *in.Title
		in.Title = &value
	}
	if in.IsCollaborative != nil {
		value := *in.IsCollaborative
		in.IsCollaborative = &value
	}
	return in
}

func (f *fakePlaylistStore) record(call playlistStoreCall) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
}

func (f *fakePlaylistStore) snapshot() []playlistStoreCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]playlistStoreCall(nil), f.calls...)
}

func (f *fakePlaylistStore) ListPlaylists(
	ctx context.Context,
	userID uuid.UUID,
) ([]domain.Playlist, error) {
	f.record(playlistStoreCall{method: "ListPlaylists", userID: userID})
	f.mu.Lock()
	fn := f.listFn
	f.mu.Unlock()
	if fn == nil {
		return []domain.Playlist{}, nil
	}
	return fn(ctx, userID)
}

func (f *fakePlaylistStore) CreatePlaylist(
	ctx context.Context,
	ownerID uuid.UUID,
	input domain.PlaylistCreateInput,
) (domain.Playlist, error) {
	f.record(playlistStoreCall{method: "CreatePlaylist", userID: ownerID, createInput: input})
	f.mu.Lock()
	fn := f.createFn
	f.mu.Unlock()
	if fn == nil {
		return domain.Playlist{}, nil
	}
	return fn(ctx, ownerID, input)
}

func (f *fakePlaylistStore) GetPlaylist(
	ctx context.Context,
	userID, playlistID uuid.UUID,
) (domain.PlaylistDetail, error) {
	f.record(playlistStoreCall{method: "GetPlaylist", userID: userID, playlistID: playlistID})
	f.mu.Lock()
	fn := f.getFn
	f.mu.Unlock()
	if fn == nil {
		return domain.PlaylistDetail{}, nil
	}
	return fn(ctx, userID, playlistID)
}

func (f *fakePlaylistStore) UpdatePlaylist(
	ctx context.Context,
	userID, playlistID uuid.UUID,
	input domain.PlaylistUpdateInput,
) (domain.Playlist, error) {
	f.record(playlistStoreCall{
		method:      "UpdatePlaylist",
		userID:      userID,
		playlistID:  playlistID,
		updateInput: clonePlaylistUpdateInput(input),
	})
	f.mu.Lock()
	fn := f.updateFn
	f.mu.Unlock()
	if fn == nil {
		return domain.Playlist{}, nil
	}
	return fn(ctx, userID, playlistID, input)
}

func (f *fakePlaylistStore) DeletePlaylist(
	ctx context.Context,
	userID, playlistID uuid.UUID,
) error {
	f.record(playlistStoreCall{method: "DeletePlaylist", userID: userID, playlistID: playlistID})
	f.mu.Lock()
	fn := f.deleteFn
	f.mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn(ctx, userID, playlistID)
}

func (f *fakePlaylistStore) AddTrackToPlaylist(
	ctx context.Context,
	userID, playlistID uuid.UUID,
	input domain.PlaylistAddTrackInput,
) (domain.PlaylistTrackAdded, error) {
	f.record(playlistStoreCall{
		method:     "AddTrackToPlaylist",
		userID:     userID,
		playlistID: playlistID,
		addInput:   input,
	})
	f.mu.Lock()
	fn := f.addFn
	f.mu.Unlock()
	if fn == nil {
		return domain.PlaylistTrackAdded{}, nil
	}
	return fn(ctx, userID, playlistID, input)
}

func (f *fakePlaylistStore) RemoveTrackFromPlaylist(
	ctx context.Context,
	userID, playlistID, trackID uuid.UUID,
) error {
	f.record(playlistStoreCall{
		method:     "RemoveTrackFromPlaylist",
		userID:     userID,
		playlistID: playlistID,
		trackID:    trackID,
	})
	f.mu.Lock()
	fn := f.removeFn
	f.mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn(ctx, userID, playlistID, trackID)
}

type playlistTestEnv struct {
	store   *fakePlaylistStore
	handler *PlaylistHandler
	router  http.Handler
	logs    *bytes.Buffer
}

func playlistTestPrincipal() *auth.Principal {
	return &auth.Principal{
		UserID: testUserID,
		Role:   domain.RoleUser,
	}
}

func newPlaylistTestEnv(t *testing.T, principal *auth.Principal) *playlistTestEnv {
	t.Helper()

	logs := &bytes.Buffer{}
	logger := slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	store := &fakePlaylistStore{}
	handler := NewPlaylistHandler(store, logger)

	router := chi.NewRouter()
	router.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if principal != nil {
				r = r.WithContext(context.WithValue(r.Context(), principalContextKey{}, *principal))
			}
			next.ServeHTTP(w, r)
		})
	})
	router.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Method not allowed")
	})
	handler.RegisterRoutes(router)

	return &playlistTestEnv{
		store:   store,
		handler: handler,
		router:  router,
		logs:    logs,
	}
}

func (e *playlistTestEnv) request(method, target, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	return rec
}

type playlistErrorCase struct {
	name       string
	err        error
	wantStatus int
	wantCode   string
	unknown    bool
}

func playlistAssertError(t *testing.T, env *playlistTestEnv, rec *httptest.ResponseRecorder, tc playlistErrorCase) {
	t.Helper()
	assertAPIError(t, rec, tc.wantStatus, tc.wantCode)
	if tc.unknown {
		if strings.Contains(rec.Body.String(), "secret-detail") {
			t.Fatalf("internal error detail leaked in response: %s", rec.Body.String())
		}
		if !strings.Contains(env.logs.String(), "playlist request failed") {
			t.Fatalf("unknown error was not logged: %s", env.logs.String())
		}
		if !strings.Contains(env.logs.String(), "secret-detail") {
			t.Fatalf("log does not contain original error: %s", env.logs.String())
		}
	} else if env.logs.Len() != 0 {
		t.Fatalf("known client error unexpectedly logged: %s", env.logs.String())
	}
}

func TestPlaylistHandlerList(t *testing.T) {
	t.Run("items and UTC timestamps", func(t *testing.T) {
		env := newPlaylistTestEnv(t, playlistTestPrincipal())
		createdAt := time.Date(2026, 12, 26, 13, 0, 0, 0, time.FixedZone("UTC+3", 3*60*60))
		updatedAt := time.Date(2026, 12, 26, 15, 0, 0, 0, time.FixedZone("UTC+3", 3*60*60))
		env.store.listFn = func(_ context.Context, userID uuid.UUID) ([]domain.Playlist, error) {
			if userID != testUserID {
				t.Errorf("ListPlaylists userID = %s, want %s", userID, testUserID)
			}
			return []domain.Playlist{{
				ID:              playlistTestID,
				OwnerID:         testUserID,
				OwnerUsername:   "alice",
				Title:           "Дорога",
				IsCollaborative: true,
				TrackCount:      2,
				CreatedAt:       createdAt,
				UpdatedAt:       updatedAt,
			}}, nil
		}

		rec := env.request(http.MethodGet, "/api/v1/playlists", "")

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
		}
		assertJSONContentType(t, rec)
		want := `{"items":[{"id":"44444444-4444-7444-8444-444444444444","owner_id":"11111111-1111-7111-8111-111111111111","owner_username":"alice","title":"Дорога","is_collaborative":true,"track_count":2,"created_at":"2026-12-26T10:00:00Z","updated_at":"2026-12-26T12:00:00Z"}]}`
		if got := rec.Body.String(); got != want {
			t.Fatalf("body = %s, want %s", got, want)
		}
		calls := env.store.snapshot()
		if len(calls) != 1 || calls[0].method != "ListPlaylists" || calls[0].userID != testUserID {
			t.Fatalf("store calls = %+v", calls)
		}
	})

	t.Run("empty list serializes empty array", func(t *testing.T) {
		for _, nilSlice := range []bool{false, true} {
			env := newPlaylistTestEnv(t, playlistTestPrincipal())
			env.store.listFn = func(context.Context, uuid.UUID) ([]domain.Playlist, error) {
				if nilSlice {
					return nil, nil
				}
				return []domain.Playlist{}, nil
			}

			rec := env.request(http.MethodGet, "/api/v1/playlists", "")

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
			}
			if got := rec.Body.String(); got != `{"items":[]}` {
				t.Fatalf("body = %s, want {\"items\":[]}", got)
			}
		}
	})

	t.Run("store errors", func(t *testing.T) {
		cases := []playlistErrorCase{
			{
				name:       "validation",
				err:        fmt.Errorf("query: %w", domain.ErrValidation),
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
				name:       "unknown",
				err:        errors.New("storage exploded: secret-detail"),
				wantStatus: http.StatusInternalServerError,
				wantCode:   "INTERNAL_ERROR",
				unknown:    true,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				env := newPlaylistTestEnv(t, playlistTestPrincipal())
				env.store.listFn = func(context.Context, uuid.UUID) ([]domain.Playlist, error) {
					return nil, tc.err
				}

				rec := env.request(http.MethodGet, "/api/v1/playlists", "")

				playlistAssertError(t, env, rec, tc)
				if len(env.store.snapshot()) != 1 {
					t.Fatalf("store calls = %d, want 1", len(env.store.snapshot()))
				}
			})
		}
	})
}

func TestPlaylistHandlerCreate(t *testing.T) {
	createdAt := time.Date(2026, 12, 26, 13, 0, 0, 0, time.FixedZone("UTC+3", 3*60*60))
	updatedAt := createdAt
	returned := domain.Playlist{
		ID:              playlistTestID,
		OwnerID:         testUserID,
		OwnerUsername:   "alice",
		Title:           "Дорога",
		IsCollaborative: true,
		TrackCount:      0,
		CreatedAt:       createdAt,
		UpdatedAt:       updatedAt,
	}
	wantSummary := `{"id":"44444444-4444-7444-8444-444444444444","owner_id":"11111111-1111-7111-8111-111111111111","owner_username":"alice","title":"Дорога","is_collaborative":true,"track_count":0,"created_at":"2026-12-26T10:00:00Z","updated_at":"2026-12-26T10:00:00Z"}`

	t.Run("success trims title and passes flags", func(t *testing.T) {
		env := newPlaylistTestEnv(t, playlistTestPrincipal())
		env.store.createFn = func(
			_ context.Context,
			ownerID uuid.UUID,
			input domain.PlaylistCreateInput,
		) (domain.Playlist, error) {
			if ownerID != testUserID {
				t.Errorf("ownerID = %s, want %s", ownerID, testUserID)
			}
			if input.Title != "Дорога" || !input.IsCollaborative {
				t.Errorf("input = %+v, want trimmed title and collaborative flag", input)
			}
			return returned, nil
		}

		rec := env.request(http.MethodPost, "/api/v1/playlists", `{"title":"  Дорога  ","is_collaborative":true}`)

		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d, want 201; body = %s", rec.Code, rec.Body.String())
		}
		assertJSONContentType(t, rec)
		if got := rec.Body.String(); got != wantSummary {
			t.Fatalf("body = %s, want %s", got, wantSummary)
		}
		calls := env.store.snapshot()
		if len(calls) != 1 || calls[0].method != "CreatePlaylist" ||
			calls[0].userID != testUserID || calls[0].createInput.Title != "Дорога" ||
			!calls[0].createInput.IsCollaborative {
			t.Fatalf("store calls = %+v", calls)
		}
	})

	t.Run("is_collaborative defaults to false", func(t *testing.T) {
		env := newPlaylistTestEnv(t, playlistTestPrincipal())
		env.store.createFn = func(
			_ context.Context,
			_ uuid.UUID,
			input domain.PlaylistCreateInput,
		) (domain.Playlist, error) {
			if input.Title != "Solo" || input.IsCollaborative {
				t.Errorf("input = %+v, want Solo/false", input)
			}
			playlist := returned
			playlist.Title = "Solo"
			playlist.IsCollaborative = false
			return playlist, nil
		}

		rec := env.request(http.MethodPost, "/api/v1/playlists", `{"title":"Solo"}`)

		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d, want 201; body = %s", rec.Code, rec.Body.String())
		}
		got := decodeBody[playlistResponse](t, rec)
		if got.Title != "Solo" || got.IsCollaborative {
			t.Fatalf("response = %+v, want Solo/false", got)
		}
	})

	t.Run("200 runes allowed including Cyrillic", func(t *testing.T) {
		env := newPlaylistTestEnv(t, playlistTestPrincipal())
		longTitle := strings.Repeat("я", 200)
		env.store.createFn = func(
			_ context.Context,
			_ uuid.UUID,
			input domain.PlaylistCreateInput,
		) (domain.Playlist, error) {
			if input.Title != longTitle {
				t.Errorf("input title length = %d runes, want 200", len([]rune(input.Title)))
			}
			playlist := returned
			playlist.Title = input.Title
			return playlist, nil
		}

		body := fmt.Sprintf(`{"title":"%s"}`, longTitle)
		rec := env.request(http.MethodPost, "/api/v1/playlists", body)

		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d, want 201; body = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("validation errors do not call store", func(t *testing.T) {
		cases := []struct {
			name string
			body string
		}{
			{name: "empty body", body: ""},
			{name: "malformed JSON", body: `{"title":`},
			{name: "empty object", body: `{}`},
			{name: "null title", body: `{"title":null}`},
			{name: "numeric title", body: `{"title":123}`},
			{name: "whitespace title", body: `{"title":"   \t\n"}`},
			{name: "201 ascii characters", body: fmt.Sprintf(`{"title":"%s"}`, strings.Repeat("a", 201))},
			{name: "201 cyrillic characters", body: fmt.Sprintf(`{"title":"%s"}`, strings.Repeat("ж", 201))},
			{name: "unknown field", body: `{"title":"Road","extra":true}`},
			{name: "trailing JSON", body: `{"title":"Road"} {"x":1}`},
			{name: "non-object JSON", body: `["Road"]`},
			{name: "wrong collaborative type", body: `{"title":"Road","is_collaborative":"yes"}`},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				env := newPlaylistTestEnv(t, playlistTestPrincipal())

				rec := env.request(http.MethodPost, "/api/v1/playlists", tc.body)

				assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")
				if len(env.store.snapshot()) != 0 {
					t.Fatalf("store was called %d times on validation failure", len(env.store.snapshot()))
				}
			})
		}
	})

	t.Run("store errors", func(t *testing.T) {
		cases := []playlistErrorCase{
			{
				name:       "validation",
				err:        fmt.Errorf("normalize: %w", domain.ErrValidation),
				wantStatus: http.StatusBadRequest,
				wantCode:   "VALIDATION_ERROR",
			},
			{
				name:       "owner missing",
				err:        domain.ErrUserNotFound,
				wantStatus: http.StatusUnauthorized,
				wantCode:   "UNAUTHORIZED",
			},
			{
				name:       "unknown",
				err:        errors.New("insert failed: secret-detail"),
				wantStatus: http.StatusInternalServerError,
				wantCode:   "INTERNAL_ERROR",
				unknown:    true,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				env := newPlaylistTestEnv(t, playlistTestPrincipal())
				env.store.createFn = func(
					context.Context,
					uuid.UUID,
					domain.PlaylistCreateInput,
				) (domain.Playlist, error) {
					return domain.Playlist{}, tc.err
				}

				rec := env.request(http.MethodPost, "/api/v1/playlists", `{"title":"Road"}`)

				playlistAssertError(t, env, rec, tc)
				if len(env.store.snapshot()) != 1 {
					t.Fatalf("store calls = %d, want 1", len(env.store.snapshot()))
				}
			})
		}
	})
}

func TestPlaylistHandlerGet(t *testing.T) {
	addedBy := testUserID
	createdAt := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	updatedAt := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	addedAt1 := time.Date(2026, 12, 26, 11, 0, 0, 500000000, time.FixedZone("UTC+4", 4*60*60))
	addedAt2 := time.Date(2026, 12, 26, 15, 5, 0, 0, time.FixedZone("UTC+4", 4*60*60))
	detail := domain.PlaylistDetail{
		Playlist: domain.Playlist{
			ID:              playlistTestID,
			OwnerID:         testUserID,
			OwnerUsername:   "alice",
			Title:           "Дорога",
			IsCollaborative: true,
			TrackCount:      2,
			CreatedAt:       createdAt,
			UpdatedAt:       updatedAt,
		},
		Tracks: []domain.PlaylistTrack{
			{
				TrackID:     testTrackID,
				Artist:      "Artist 1",
				Title:       "Song 1",
				Album:       "Album 1",
				DurationSec: 201,
				CoverURL:    "https://cover/1.jpg",
				Position:    1,
				AddedBy:     &addedBy,
				AddedAt:     addedAt1,
				Sources:     []domain.TrackSource{},
			},
			{
				TrackID:     playlistTestTrackID,
				Artist:      "Artist 2",
				Title:       "Song 2",
				DurationSec: 202,
				Position:    2,
				AddedBy:     nil,
				AddedAt:     addedAt2,
				Sources: []domain.TrackSource{
					{Provider: domain.ProviderSoundCloud, ExternalID: "sc-1"},
					{Provider: domain.ProviderYTMusic, ExternalID: "yt-1"},
				},
			},
		},
	}
	wantDetail := `{"id":"44444444-4444-7444-8444-444444444444","owner_id":"11111111-1111-7111-8111-111111111111","owner_username":"alice","title":"Дорога","is_collaborative":true,"track_count":2,"created_at":"2026-12-26T10:00:00Z","updated_at":"2026-12-26T12:00:00Z","tracks":[{"track_id":"33333333-3333-7333-8333-333333333333","artist":"Artist 1","title":"Song 1","album":"Album 1","duration_sec":201,"cover_url":"https://cover/1.jpg","position":1,"added_by":"11111111-1111-7111-8111-111111111111","added_at":"2026-12-26T07:00:00Z","sources":[]},{"track_id":"55555555-5555-7555-8555-555555555555","artist":"Artist 2","title":"Song 2","album":"","duration_sec":202,"cover_url":"","position":2,"added_by":null,"added_at":"2026-12-26T11:05:00Z","sources":[{"provider":"soundcloud","external_id":"sc-1"},{"provider":"yt_music","external_id":"yt-1"}]}]}`

	t.Run("success detail", func(t *testing.T) {
		env := newPlaylistTestEnv(t, playlistTestPrincipal())
		env.store.getFn = func(
			_ context.Context,
			userID, playlistID uuid.UUID,
		) (domain.PlaylistDetail, error) {
			if userID != testUserID || playlistID != playlistTestID {
				t.Errorf("GetPlaylist args = (%s, %s), want (%s, %s)", userID, playlistID, testUserID, playlistTestID)
			}
			return detail, nil
		}

		rec := env.request(http.MethodGet, "/api/v1/playlists/"+playlistTestID.String(), "")

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
		}
		assertJSONContentType(t, rec)
		if got := rec.Body.String(); got != wantDetail {
			t.Fatalf("body = %s, want %s", got, wantDetail)
		}
		calls := env.store.snapshot()
		if len(calls) != 1 || calls[0].method != "GetPlaylist" ||
			calls[0].userID != testUserID || calls[0].playlistID != playlistTestID {
			t.Fatalf("store calls = %+v", calls)
		}
	})

	t.Run("empty tracks serialize as array", func(t *testing.T) {
		env := newPlaylistTestEnv(t, playlistTestPrincipal())
		empty := domain.PlaylistDetail{
			Playlist: domain.Playlist{
				ID:            playlistTestID,
				OwnerID:       testUserID,
				OwnerUsername: "alice",
				Title:         "Empty",
				CreatedAt:     createdAt,
				UpdatedAt:     updatedAt,
			},
			Tracks: nil,
		}
		env.store.getFn = func(context.Context, uuid.UUID, uuid.UUID) (domain.PlaylistDetail, error) {
			return empty, nil
		}

		rec := env.request(http.MethodGet, "/api/v1/playlists/"+playlistTestID.String(), "")

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"tracks":[]`) {
			t.Fatalf("nil tracks serialized incorrectly: %s", rec.Body.String())
		}
	})

	t.Run("invalid playlist id", func(t *testing.T) {
		for _, id := range []string{"not-a-uuid", uuid.Nil.String(), "123"} {
			env := newPlaylistTestEnv(t, playlistTestPrincipal())
			rec := env.request(http.MethodGet, "/api/v1/playlists/"+id, "")
			assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")
			if len(env.store.snapshot()) != 0 {
				t.Fatalf("store called for invalid id %q", id)
			}
		}
	})

	t.Run("store errors", func(t *testing.T) {
		cases := []playlistErrorCase{
			{
				name:       "not found",
				err:        fmt.Errorf("load: %w", domain.ErrPlaylistNotFound),
				wantStatus: http.StatusNotFound,
				wantCode:   "PLAYLIST_NOT_FOUND",
			},
			{
				name:       "forbidden",
				err:        domain.ErrPlaylistForbidden,
				wantStatus: http.StatusForbidden,
				wantCode:   "FORBIDDEN",
			},
			{
				name:       "validation",
				err:        domain.ErrValidation,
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
				name:       "unknown",
				err:        errors.New("load failed: secret-detail"),
				wantStatus: http.StatusInternalServerError,
				wantCode:   "INTERNAL_ERROR",
				unknown:    true,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				env := newPlaylistTestEnv(t, playlistTestPrincipal())
				env.store.getFn = func(context.Context, uuid.UUID, uuid.UUID) (domain.PlaylistDetail, error) {
					return domain.PlaylistDetail{}, tc.err
				}

				rec := env.request(http.MethodGet, "/api/v1/playlists/"+playlistTestID.String(), "")

				playlistAssertError(t, env, rec, tc)
				if len(env.store.snapshot()) != 1 {
					t.Fatalf("store calls = %d, want 1", len(env.store.snapshot()))
				}
			})
		}
	})
}

func TestPlaylistHandlerUpdate(t *testing.T) {
	summary := domain.Playlist{
		ID:              playlistTestID,
		OwnerID:         testUserID,
		OwnerUsername:   "alice",
		Title:           "New",
		IsCollaborative: false,
		TrackCount:      1,
		CreatedAt:       time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC),
		UpdatedAt:       time.Date(2026, 12, 26, 11, 0, 0, 0, time.UTC),
	}
	wantSummary := `{"id":"44444444-4444-7444-8444-444444444444","owner_id":"11111111-1111-7111-8111-111111111111","owner_username":"alice","title":"New","is_collaborative":false,"track_count":1,"created_at":"2026-12-26T10:00:00Z","updated_at":"2026-12-26T11:00:00Z"}`

	t.Run("title only", func(t *testing.T) {
		env := newPlaylistTestEnv(t, playlistTestPrincipal())
		env.store.updateFn = func(
			_ context.Context,
			userID, playlistID uuid.UUID,
			input domain.PlaylistUpdateInput,
		) (domain.Playlist, error) {
			if userID != testUserID || playlistID != playlistTestID {
				t.Errorf("args = (%s, %s), want (%s, %s)", userID, playlistID, testUserID, playlistTestID)
			}
			if input.Title == nil || *input.Title != "New" || input.IsCollaborative != nil {
				t.Errorf("input = %+v, want title New and nil flag", input)
			}
			return summary, nil
		}

		rec := env.request(http.MethodPatch, "/api/v1/playlists/"+playlistTestID.String(), `{"title":"  New  "}`)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
		}
		if got := rec.Body.String(); got != wantSummary {
			t.Fatalf("body = %s, want %s", got, wantSummary)
		}
		calls := env.store.snapshot()
		if len(calls) != 1 || calls[0].method != "UpdatePlaylist" ||
			calls[0].updateInput.Title == nil || *calls[0].updateInput.Title != "New" ||
			calls[0].updateInput.IsCollaborative != nil {
			t.Fatalf("store calls = %+v", calls)
		}
	})

	t.Run("collaborative false only", func(t *testing.T) {
		env := newPlaylistTestEnv(t, playlistTestPrincipal())
		env.store.updateFn = func(
			_ context.Context,
			_, _ uuid.UUID,
			input domain.PlaylistUpdateInput,
		) (domain.Playlist, error) {
			if input.Title != nil {
				t.Errorf("Title = %v, want nil", *input.Title)
			}
			if input.IsCollaborative == nil || *input.IsCollaborative {
				t.Errorf("IsCollaborative = %v, want pointer to false", input.IsCollaborative)
			}
			playlist := summary
			playlist.Title = "Existing"
			return playlist, nil
		}

		rec := env.request(http.MethodPatch, "/api/v1/playlists/"+playlistTestID.String(), `{"is_collaborative":false}`)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
		}
		calls := env.store.snapshot()
		if len(calls) != 1 || calls[0].updateInput.Title != nil ||
			calls[0].updateInput.IsCollaborative == nil || *calls[0].updateInput.IsCollaborative {
			t.Fatalf("store calls = %+v", calls)
		}
	})

	t.Run("both fields", func(t *testing.T) {
		env := newPlaylistTestEnv(t, playlistTestPrincipal())
		env.store.updateFn = func(
			_ context.Context,
			_, _ uuid.UUID,
			input domain.PlaylistUpdateInput,
		) (domain.Playlist, error) {
			if input.Title == nil || *input.Title != "Both" ||
				input.IsCollaborative == nil || !*input.IsCollaborative {
				t.Errorf("input = %+v, want Both/true", input)
			}
			return summary, nil
		}

		rec := env.request(
			http.MethodPatch,
			"/api/v1/playlists/"+playlistTestID.String(),
			`{"title":" Both ","is_collaborative":true}`,
		)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("validation errors do not call store", func(t *testing.T) {
		cases := []struct {
			name string
			body string
		}{
			{name: "empty body", body: ""},
			{name: "empty object", body: `{}`},
			{name: "null title only", body: `{"title":null}`},
			{name: "null collaborator only", body: `{"is_collaborative":null}`},
			{name: "null both", body: `{"title":null,"is_collaborative":null}`},
			{name: "empty title", body: `{"title":""}`},
			{name: "whitespace title", body: `{"title":"   "}`},
			{name: "201 characters", body: fmt.Sprintf(`{"title":"%s"}`, strings.Repeat("x", 201))},
			{name: "wrong title type", body: `{"title":42}`},
			{name: "wrong flag type", body: `{"is_collaborative":"yes"}`},
			{name: "unknown field", body: `{"title":"Road","owner_id":"x"}`},
			{name: "malformed JSON", body: `{"title":`},
			{name: "trailing JSON", body: `{"title":"Road"} []`},
			{name: "non-object JSON", body: `"Road"`},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				env := newPlaylistTestEnv(t, playlistTestPrincipal())

				rec := env.request(http.MethodPatch, "/api/v1/playlists/"+playlistTestID.String(), tc.body)

				assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")
				if len(env.store.snapshot()) != 0 {
					t.Fatalf("store called %d times on validation failure", len(env.store.snapshot()))
				}
			})
		}
	})

	t.Run("invalid playlist id", func(t *testing.T) {
		env := newPlaylistTestEnv(t, playlistTestPrincipal())
		rec := env.request(http.MethodPatch, "/api/v1/playlists/bad-id", `{"title":"Road"}`)
		assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")
		if len(env.store.snapshot()) != 0 {
			t.Fatal("store called for invalid playlist id")
		}
	})

	t.Run("store errors", func(t *testing.T) {
		cases := []playlistErrorCase{
			{
				name:       "not found",
				err:        fmt.Errorf("update: %w", domain.ErrPlaylistNotFound),
				wantStatus: http.StatusNotFound,
				wantCode:   "PLAYLIST_NOT_FOUND",
			},
			{
				name:       "forbidden",
				err:        domain.ErrPlaylistForbidden,
				wantStatus: http.StatusForbidden,
				wantCode:   "FORBIDDEN",
			},
			{
				name:       "validation",
				err:        fmt.Errorf("update: %w", domain.ErrValidation),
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
				name:       "unknown",
				err:        errors.New("update failed: secret-detail"),
				wantStatus: http.StatusInternalServerError,
				wantCode:   "INTERNAL_ERROR",
				unknown:    true,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				env := newPlaylistTestEnv(t, playlistTestPrincipal())
				env.store.updateFn = func(
					context.Context,
					uuid.UUID,
					uuid.UUID,
					domain.PlaylistUpdateInput,
				) (domain.Playlist, error) {
					return domain.Playlist{}, tc.err
				}

				rec := env.request(http.MethodPatch, "/api/v1/playlists/"+playlistTestID.String(), `{"title":"Road"}`)

				playlistAssertError(t, env, rec, tc)
				if len(env.store.snapshot()) != 1 {
					t.Fatalf("store calls = %d, want 1", len(env.store.snapshot()))
				}
			})
		}
	})
}

func TestPlaylistHandlerDelete(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		env := newPlaylistTestEnv(t, playlistTestPrincipal())

		rec := env.request(http.MethodDelete, "/api/v1/playlists/"+playlistTestID.String(), "")

		if rec.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want 204; body = %s", rec.Code, rec.Body.String())
		}
		if rec.Body.Len() != 0 {
			t.Fatalf("204 response has body %q, want empty", rec.Body.String())
		}
		calls := env.store.snapshot()
		if len(calls) != 1 || calls[0].method != "DeletePlaylist" ||
			calls[0].userID != testUserID || calls[0].playlistID != playlistTestID {
			t.Fatalf("store calls = %+v", calls)
		}
	})

	t.Run("invalid playlist id", func(t *testing.T) {
		env := newPlaylistTestEnv(t, playlistTestPrincipal())
		rec := env.request(http.MethodDelete, "/api/v1/playlists/nope", "")
		assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")
		if len(env.store.snapshot()) != 0 {
			t.Fatal("store called for invalid playlist id")
		}
	})

	t.Run("store errors", func(t *testing.T) {
		cases := []playlistErrorCase{
			{
				name:       "not found",
				err:        domain.ErrPlaylistNotFound,
				wantStatus: http.StatusNotFound,
				wantCode:   "PLAYLIST_NOT_FOUND",
			},
			{
				name:       "forbidden",
				err:        fmt.Errorf("delete: %w", domain.ErrPlaylistForbidden),
				wantStatus: http.StatusForbidden,
				wantCode:   "FORBIDDEN",
			},
			{
				name:       "validation",
				err:        domain.ErrValidation,
				wantStatus: http.StatusBadRequest,
				wantCode:   "VALIDATION_ERROR",
			},
			{
				name:       "unknown",
				err:        errors.New("delete failed: secret-detail"),
				wantStatus: http.StatusInternalServerError,
				wantCode:   "INTERNAL_ERROR",
				unknown:    true,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				env := newPlaylistTestEnv(t, playlistTestPrincipal())
				env.store.deleteFn = func(context.Context, uuid.UUID, uuid.UUID) error {
					return tc.err
				}

				rec := env.request(http.MethodDelete, "/api/v1/playlists/"+playlistTestID.String(), "")

				playlistAssertError(t, env, rec, tc)
				if len(env.store.snapshot()) != 1 {
					t.Fatalf("store calls = %d, want 1", len(env.store.snapshot()))
				}
			})
		}
	})
}

func TestPlaylistHandlerAddTrack(t *testing.T) {
	target := "/api/v1/playlists/" + playlistTestID.String() + "/tracks"
	validBody := fmt.Sprintf(`{"track_id":"%s"}`, playlistTestTrackID)

	t.Run("success", func(t *testing.T) {
		env := newPlaylistTestEnv(t, playlistTestPrincipal())
		env.store.addFn = func(
			_ context.Context,
			userID, playlistID uuid.UUID,
			input domain.PlaylistAddTrackInput,
		) (domain.PlaylistTrackAdded, error) {
			if userID != testUserID || playlistID != playlistTestID || input.TrackID != playlistTestTrackID {
				t.Errorf(
					"args = (user=%s playlist=%s track=%s), want (%s, %s, %s)",
					userID, playlistID, input.TrackID, testUserID, playlistTestID, playlistTestTrackID,
				)
			}
			return domain.PlaylistTrackAdded{TrackID: playlistTestTrackID, Position: 3}, nil
		}

		rec := env.request(http.MethodPost, target, validBody)

		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d, want 201; body = %s", rec.Code, rec.Body.String())
		}
		assertJSONContentType(t, rec)
		want := `{"track_id":"55555555-5555-7555-8555-555555555555","position":3}`
		if got := rec.Body.String(); got != want {
			t.Fatalf("body = %s, want %s", got, want)
		}
		calls := env.store.snapshot()
		if len(calls) != 1 || calls[0].method != "AddTrackToPlaylist" ||
			calls[0].userID != testUserID || calls[0].playlistID != playlistTestID ||
			calls[0].addInput.TrackID != playlistTestTrackID {
			t.Fatalf("store calls = %+v", calls)
		}
	})

	t.Run("validation errors do not call store", func(t *testing.T) {
		cases := []struct {
			name string
			body string
		}{
			{name: "empty body", body: ""},
			{name: "empty object", body: `{}`},
			{name: "null track", body: `{"track_id":null}`},
			{name: "empty track", body: `{"track_id":""}`},
			{name: "invalid uuid", body: `{"track_id":"abc"}`},
			{name: "nil uuid", body: `{"track_id":"00000000-0000-0000-0000-000000000000"}`},
			{name: "numeric track", body: `{"track_id":123}`},
			{name: "malformed JSON", body: `{"track_id":`},
			{name: "unknown field", body: fmt.Sprintf(`{"track_id":"%s","position":1}`, playlistTestTrackID)},
			{name: "trailing JSON", body: fmt.Sprintf(`{"track_id":"%s"} {}`, playlistTestTrackID)},
			{name: "non-object JSON", body: `"track"`},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				env := newPlaylistTestEnv(t, playlistTestPrincipal())

				rec := env.request(http.MethodPost, target, tc.body)

				assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")
				if len(env.store.snapshot()) != 0 {
					t.Fatalf("store called %d times on validation failure", len(env.store.snapshot()))
				}
			})
		}
	})

	t.Run("invalid playlist id", func(t *testing.T) {
		env := newPlaylistTestEnv(t, playlistTestPrincipal())
		rec := env.request(http.MethodPost, "/api/v1/playlists/bad/tracks", validBody)
		assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")
		if len(env.store.snapshot()) != 0 {
			t.Fatal("store called for invalid playlist id")
		}
	})

	t.Run("store errors", func(t *testing.T) {
		cases := []playlistErrorCase{
			{
				name:       "playlist not found",
				err:        fmt.Errorf("add: %w", domain.ErrPlaylistNotFound),
				wantStatus: http.StatusNotFound,
				wantCode:   "PLAYLIST_NOT_FOUND",
			},
			{
				name:       "forbidden",
				err:        domain.ErrPlaylistForbidden,
				wantStatus: http.StatusForbidden,
				wantCode:   "FORBIDDEN",
			},
			{
				name:       "track not found",
				err:        fmt.Errorf("add: %w", domain.ErrTrackNotFound),
				wantStatus: http.StatusNotFound,
				wantCode:   "TRACK_NOT_FOUND",
			},
			{
				name:       "duplicate track",
				err:        fmt.Errorf("add: %w", domain.ErrPlaylistTrackExists),
				wantStatus: http.StatusConflict,
				wantCode:   "PLAYLIST_TRACK_EXISTS",
			},
			{
				name:       "validation",
				err:        domain.ErrValidation,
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
				name:       "unknown",
				err:        errors.New("add failed: secret-detail"),
				wantStatus: http.StatusInternalServerError,
				wantCode:   "INTERNAL_ERROR",
				unknown:    true,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				env := newPlaylistTestEnv(t, playlistTestPrincipal())
				env.store.addFn = func(
					context.Context,
					uuid.UUID,
					uuid.UUID,
					domain.PlaylistAddTrackInput,
				) (domain.PlaylistTrackAdded, error) {
					return domain.PlaylistTrackAdded{}, tc.err
				}

				rec := env.request(http.MethodPost, target, validBody)

				playlistAssertError(t, env, rec, tc)
				if len(env.store.snapshot()) != 1 {
					t.Fatalf("store calls = %d, want 1", len(env.store.snapshot()))
				}
			})
		}
	})
}

func TestPlaylistHandlerRemoveTrack(t *testing.T) {
	target := "/api/v1/playlists/" + playlistTestID.String() + "/tracks/" + playlistTestTrackID.String()

	t.Run("success", func(t *testing.T) {
		env := newPlaylistTestEnv(t, playlistTestPrincipal())

		rec := env.request(http.MethodDelete, target, "")

		if rec.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want 204; body = %s", rec.Code, rec.Body.String())
		}
		if rec.Body.Len() != 0 {
			t.Fatalf("204 response has body %q, want empty", rec.Body.String())
		}
		calls := env.store.snapshot()
		if len(calls) != 1 || calls[0].method != "RemoveTrackFromPlaylist" ||
			calls[0].userID != testUserID || calls[0].playlistID != playlistTestID ||
			calls[0].trackID != playlistTestTrackID {
			t.Fatalf("store calls = %+v", calls)
		}
	})

	t.Run("invalid ids", func(t *testing.T) {
		targets := []string{
			"/api/v1/playlists/bad/tracks/" + playlistTestTrackID.String(),
			"/api/v1/playlists/" + playlistTestID.String() + "/tracks/bad",
			"/api/v1/playlists/bad/tracks/bad",
			"/api/v1/playlists/" + uuid.Nil.String() + "/tracks/" + playlistTestTrackID.String(),
			"/api/v1/playlists/" + playlistTestID.String() + "/tracks/" + uuid.Nil.String(),
		}
		for _, target := range targets {
			env := newPlaylistTestEnv(t, playlistTestPrincipal())
			rec := env.request(http.MethodDelete, target, "")
			assertAPIError(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")
			if len(env.store.snapshot()) != 0 {
				t.Fatalf("store called for invalid target %s", target)
			}
		}
	})

	t.Run("store errors", func(t *testing.T) {
		cases := []playlistErrorCase{
			{
				name:       "playlist not found",
				err:        fmt.Errorf("remove: %w", domain.ErrPlaylistNotFound),
				wantStatus: http.StatusNotFound,
				wantCode:   "PLAYLIST_NOT_FOUND",
			},
			{
				name:       "forbidden",
				err:        domain.ErrPlaylistForbidden,
				wantStatus: http.StatusForbidden,
				wantCode:   "FORBIDDEN",
			},
			{
				name:       "playlist track not found",
				err:        fmt.Errorf("remove: %w", domain.ErrPlaylistTrackNotFound),
				wantStatus: http.StatusNotFound,
				wantCode:   "PLAYLIST_TRACK_NOT_FOUND",
			},
			{
				name:       "validation",
				err:        domain.ErrValidation,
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
				name:       "unknown",
				err:        errors.New("remove failed: secret-detail"),
				wantStatus: http.StatusInternalServerError,
				wantCode:   "INTERNAL_ERROR",
				unknown:    true,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				env := newPlaylistTestEnv(t, playlistTestPrincipal())
				env.store.removeFn = func(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) error {
					return tc.err
				}

				rec := env.request(http.MethodDelete, target, "")

				playlistAssertError(t, env, rec, tc)
				if len(env.store.snapshot()) != 1 {
					t.Fatalf("store calls = %d, want 1", len(env.store.snapshot()))
				}
			})
		}
	})
}

func TestPlaylistHandlerRequiresPrincipal(t *testing.T) {
	body := fmt.Sprintf(`{"track_id":"%s"}`, playlistTestTrackID)
	endpoints := []struct {
		name   string
		method string
		target string
		body   string
	}{
		{name: "list", method: http.MethodGet, target: "/api/v1/playlists"},
		{name: "create", method: http.MethodPost, target: "/api/v1/playlists", body: `{"title":"Road"}`},
		{name: "get", method: http.MethodGet, target: "/api/v1/playlists/" + playlistTestID.String()},
		{name: "update", method: http.MethodPatch, target: "/api/v1/playlists/" + playlistTestID.String(), body: `{"title":"Road"}`},
		{name: "delete", method: http.MethodDelete, target: "/api/v1/playlists/" + playlistTestID.String()},
		{name: "add track", method: http.MethodPost, target: "/api/v1/playlists/" + playlistTestID.String() + "/tracks", body: body},
		{name: "remove track", method: http.MethodDelete, target: "/api/v1/playlists/" + playlistTestID.String() + "/tracks/" + playlistTestTrackID.String()},
	}

	principals := []struct {
		name      string
		principal *auth.Principal
	}{
		{name: "missing principal", principal: nil},
		{name: "nil user id", principal: &auth.Principal{Role: domain.RoleUser}},
	}
	for _, p := range principals {
		for _, ep := range endpoints {
			t.Run(p.name+"/"+ep.name, func(t *testing.T) {
				env := newPlaylistTestEnv(t, p.principal)

				rec := env.request(ep.method, ep.target, ep.body)

				assertAPIError(t, rec, http.StatusUnauthorized, "UNAUTHORIZED")
				if len(env.store.snapshot()) != 0 {
					t.Fatalf("store called %d times without principal", len(env.store.snapshot()))
				}
			})
		}
	}
}

func TestPlaylistHandlerMethodNotAllowed(t *testing.T) {
	endpoints := []struct {
		name   string
		method string
		target string
	}{
		{name: "put collection", method: http.MethodPut, target: "/api/v1/playlists"},
		{name: "delete collection", method: http.MethodDelete, target: "/api/v1/playlists"},
		{name: "post item", method: http.MethodPost, target: "/api/v1/playlists/" + playlistTestID.String()},
		{name: "put item", method: http.MethodPut, target: "/api/v1/playlists/" + playlistTestID.String()},
		{name: "get tracks collection", method: http.MethodGet, target: "/api/v1/playlists/" + playlistTestID.String() + "/tracks"},
		{name: "put tracks collection", method: http.MethodPut, target: "/api/v1/playlists/" + playlistTestID.String() + "/tracks"},
		{name: "get track item", method: http.MethodGet, target: "/api/v1/playlists/" + playlistTestID.String() + "/tracks/" + playlistTestTrackID.String()},
		{name: "post track item", method: http.MethodPost, target: "/api/v1/playlists/" + playlistTestID.String() + "/tracks/" + playlistTestTrackID.String()},
	}
	for _, ep := range endpoints {
		t.Run(ep.name, func(t *testing.T) {
			env := newPlaylistTestEnv(t, playlistTestPrincipal())

			rec := env.request(ep.method, ep.target, "")

			assertAPIError(t, rec, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED")
			if len(env.store.snapshot()) != 0 {
				t.Fatalf("store called %d times for method not allowed", len(env.store.snapshot()))
			}
		})
	}
}

func TestNewPlaylistHandlerNilLogger(t *testing.T) {
	store := &fakePlaylistStore{
		listFn: func(context.Context, uuid.UUID) ([]domain.Playlist, error) {
			return nil, errors.New("boom")
		},
	}
	handler := NewPlaylistHandler(store, nil)
	if handler == nil || handler.logger == nil || handler.store == nil {
		t.Fatalf("NewPlaylistHandler(nil logger) = %+v, want handler with default logger and store", handler)
	}
	router := chi.NewRouter()
	handler.RegisterRoutes(router)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/playlists", nil)
	req = req.WithContext(context.WithValue(req.Context(), principalContextKey{}, *playlistTestPrincipal()))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	assertAPIError(t, rec, http.StatusInternalServerError, "INTERNAL_ERROR")
}
