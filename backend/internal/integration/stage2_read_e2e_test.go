package integration

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

type profileResponse struct {
	ID        string `json:"id"`
	Username  string `json:"username"`
	Role      string `json:"role"`
	CreatedAt string `json:"created_at"`
}

type listedSource struct {
	Provider   string `json:"provider"`
	ExternalID string `json:"external_id"`
}

type likedTrackDTO struct {
	TrackID     string         `json:"track_id"`
	Artist      string         `json:"artist"`
	Title       string         `json:"title"`
	Album       string         `json:"album"`
	DurationSec int            `json:"duration_sec"`
	CoverURL    string         `json:"cover_url"`
	LikedAt     string         `json:"liked_at"`
	Sources     []listedSource `json:"sources"`
}

type libraryLikesDTO struct {
	Items  []likedTrackDTO `json:"items"`
	Total  int             `json:"total"`
	Limit  int             `json:"limit"`
	Offset int             `json:"offset"`
}

func (e *testEnv) createInvite(adminToken string) inviteResponse {
	e.t.Helper()
	resp := e.request(http.MethodPost, "/api/v1/invites", map[string]any{"expires_in_hours": 24}, adminToken)
	requireStatus(e.t, resp, http.StatusCreated)
	return decodeResponse[inviteResponse](e.t, resp)
}

func (e *testEnv) resolveTrack(
	token string,
	provider, externalID, artist, title, album string,
	duration int,
	coverURL string,
) uuid.UUID {
	e.t.Helper()
	resp := e.request(http.MethodPost, "/api/v1/tracks/resolve-sync", map[string]any{
		"provider":     provider,
		"external_id":  externalID,
		"artist":       artist,
		"title":        title,
		"album":        album,
		"duration_sec": duration,
		"cover_url":    coverURL,
	}, token)
	requireStatus(e.t, resp, http.StatusOK)
	out := decodeResponse[resolveTrackResponse](e.t, resp)
	return requireUUIDv7(e.t, out.TrackID, "resolved track id")
}

func (e *testEnv) setReaction(token string, trackID uuid.UUID, reaction int) {
	e.t.Helper()
	resp := e.request(
		http.MethodPut,
		"/api/v1/tracks/"+trackID.String()+"/reaction",
		map[string]any{"reaction": reaction},
		token,
	)
	requireStatus(e.t, resp, http.StatusNoContent)
}

func (e *testEnv) setReactionUpdatedAt(userID, trackID uuid.UUID, at time.Time) {
	e.t.Helper()
	tag, err := e.pool.Exec(context.Background(), `
		UPDATE user_track_reactions
		SET updated_at = $3
		WHERE user_id = $1 AND track_id = $2
	`, userID, trackID, at)
	if err != nil {
		e.t.Fatalf("set reaction updated_at: %v", err)
	}
	if tag.RowsAffected() != 1 {
		e.t.Fatalf("set reaction updated_at affected %d rows, want 1", tag.RowsAffected())
	}
}

func TestStage2Me(t *testing.T) {
	env := newTestEnv(t)

	resp := env.request(http.MethodGet, "/api/v1/me", nil, "")
	requireErrorCode(t, resp, http.StatusUnauthorized, "UNAUTHORIZED")

	resp = env.request(http.MethodGet, "/api/v1/me", nil, "not-a-jwt")
	requireErrorCode(t, resp, http.StatusUnauthorized, "UNAUTHORIZED")

	admin, _ := env.register("alex", e2eBootstrapInvite)

	resp = env.request(http.MethodGet, "/api/v1/me", nil, admin.accessToken)
	requireStatus(t, resp, http.StatusOK)
	profile := decodeResponse[profileResponse](t, resp)
	if profile.ID != admin.userID.String() {
		t.Errorf("id = %q, want %q", profile.ID, admin.userID.String())
	}
	if profile.Username != "alex" {
		t.Errorf("username = %q, want alex", profile.Username)
	}
	if profile.Role != "admin" {
		t.Errorf("role = %q, want admin", profile.Role)
	}
	if !strings.HasSuffix(profile.CreatedAt, "Z") {
		t.Errorf("created_at = %q, want UTC RFC3339 with Z suffix", profile.CreatedAt)
	}
	if _, err := time.Parse(time.RFC3339, profile.CreatedAt); err != nil {
		t.Errorf("created_at %q is not RFC3339: %v", profile.CreatedAt, err)
	}
	var dbCreatedAt time.Time
	if err := env.pool.QueryRow(context.Background(), `
		SELECT created_at FROM users WHERE id = $1
	`, admin.userID).Scan(&dbCreatedAt); err != nil {
		t.Fatalf("query admin created_at: %v", err)
	}
	if want := dbCreatedAt.UTC().Format(time.RFC3339); profile.CreatedAt != want {
		t.Errorf("created_at = %q, want %q", profile.CreatedAt, want)
	}
	if strings.Contains(resp.bodyString(), "password") || strings.Contains(resp.bodyString(), "secret") {
		t.Errorf("profile response leaked sensitive fields: %s", resp.body)
	}

	invite := env.createInvite(admin.accessToken)
	bob, _ := env.register("bob", invite.Code)

	resp = env.request(http.MethodGet, "/api/v1/me", nil, bob.accessToken)
	requireStatus(t, resp, http.StatusOK)
	bobProfile := decodeResponse[profileResponse](t, resp)
	if bobProfile.ID != bob.userID.String() || bobProfile.Username != "bob" || bobProfile.Role != "user" {
		t.Errorf("bob profile = %+v", bobProfile)
	}
	if bobProfile.ID == admin.userID.String() {
		t.Error("bob profile returned admin id")
	}

	// A valid token whose user row was deleted must be rejected.
	if _, err := env.pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, bob.userID); err != nil {
		t.Fatalf("delete bob: %v", err)
	}
	resp = env.request(http.MethodGet, "/api/v1/me", nil, bob.accessToken)
	requireErrorCode(t, resp, http.StatusUnauthorized, "UNAUTHORIZED")

	// Deleting another user must not affect the admin session.
	resp = env.request(http.MethodGet, "/api/v1/me", nil, admin.accessToken)
	requireStatus(t, resp, http.StatusOK)
	if got := decodeResponse[profileResponse](t, resp); got.ID != admin.userID.String() {
		t.Errorf("admin id after bob deletion = %q, want %q", got.ID, admin.userID.String())
	}
	metricsBody := env.scrapeMetrics()
	for _, want := range []string{
		`http_requests_total{method="GET",route="/api/v1/me",status="200"} 3`,
		`http_requests_total{method="GET",route="/api/v1/me",status="401"} 3`,
	} {
		if !strings.Contains(metricsBody, want) {
			t.Errorf("metrics output does not contain %q", want)
		}
	}
}

func (r testResponse) bodyString() string {
	return string(r.body)
}

func TestStage2LibraryLikes(t *testing.T) {
	env := newTestEnv(t)
	admin, _ := env.register("alex", e2eBootstrapInvite)
	bob, _ := env.register("bob", env.createInvite(admin.accessToken).Code)
	charlie, _ := env.register("charlie", env.createInvite(admin.accessToken).Code)

	resp := env.request(http.MethodGet, "/api/v1/library/likes", nil, "")
	requireErrorCode(t, resp, http.StatusUnauthorized, "UNAUTHORIZED")
	resp = env.request(http.MethodGet, "/api/v1/library/likes", nil, "bad-token")
	requireErrorCode(t, resp, http.StatusUnauthorized, "UNAUTHORIZED")

	resp = env.request(http.MethodGet, "/api/v1/library/likes", nil, charlie.accessToken)
	requireStatus(t, resp, http.StatusOK)
	if !strings.Contains(string(resp.body), `"items":[]`) {
		t.Errorf("empty likes body = %s, want items:[]", resp.body)
	}
	if got := decodeResponse[libraryLikesDTO](t, resp); got.Total != 0 || got.Limit != 50 || got.Offset != 0 {
		t.Errorf("empty likes pagination = %+v, want total 0 limit 50 offset 0", got)
	}

	track1 := env.resolveTrack(
		admin.accessToken, "yt_music", "yt-1", "Rick Astley",
		"Never Gonna Give You Up", "Whenever You Need Somebody", 213,
		"https://example.com/rick.jpg",
	)
	track2 := env.resolveTrack(
		admin.accessToken, "soundcloud", "sc-2", "Artist Two",
		"Title Two", "", 120, "",
	)
	track3 := env.resolveTrack(
		admin.accessToken, "yt_music", "yt-3", "Artist Three",
		"Title Three", "Album Three", 180, "https://example.com/3.jpg",
	)
	track4 := env.resolveTrack(
		admin.accessToken, "yt_music", "yt-4", "Artist Four",
		"Title Four", "Album Four", 150, "",
	)
	track5 := env.resolveTrack(
		admin.accessToken, "soundcloud", "sc-5", "Artist Five",
		"Title Five", "Album Five", 140, "",
	)

	// Attach a second provider source to track1 for the response check.
	if _, err := env.pool.Exec(context.Background(), `
		INSERT INTO track_sources (id, track_id, provider, external_id)
		VALUES ($1, $2, 'soundcloud', 'sc-shared')
	`, uuid.New(), track1); err != nil {
		t.Fatalf("insert second source: %v", err)
	}

	env.setReaction(admin.accessToken, track1, 1)
	env.setReaction(admin.accessToken, track2, 1)
	env.setReaction(admin.accessToken, track3, 1)
	env.setReaction(admin.accessToken, track4, -1)
	env.setReaction(bob.accessToken, track2, 1)
	env.setReaction(bob.accessToken, track5, 1)

	base := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	likedAt := map[uuid.UUID]time.Time{
		track1: base,
		track2: base.Add(time.Hour),
		track3: base.Add(2 * time.Hour),
		track4: base.Add(3 * time.Hour),
		track5: base.Add(4 * time.Hour),
	}
	env.setReactionUpdatedAt(admin.userID, track1, likedAt[track1])
	env.setReactionUpdatedAt(admin.userID, track2, likedAt[track2])
	env.setReactionUpdatedAt(admin.userID, track3, likedAt[track3])
	env.setReactionUpdatedAt(admin.userID, track4, likedAt[track4])
	env.setReactionUpdatedAt(bob.userID, track2, base.Add(90*time.Minute))
	env.setReactionUpdatedAt(bob.userID, track5, likedAt[track5])

	// Default page for the admin: newest like first, dislikes and other
	// users' likes excluded.
	resp = env.request(http.MethodGet, "/api/v1/library/likes", nil, admin.accessToken)
	requireStatus(t, resp, http.StatusOK)
	got := decodeResponse[libraryLikesDTO](t, resp)
	if got.Total != 3 || got.Limit != 50 || got.Offset != 0 {
		t.Fatalf("admin pagination = total:%d limit:%d offset:%d, want 3/50/0", got.Total, got.Limit, got.Offset)
	}
	if len(got.Items) != 3 {
		t.Fatalf("admin items = %d, want 3; body = %s", len(got.Items), resp.body)
	}
	wantOrder := []uuid.UUID{track3, track2, track1}
	for i, wantID := range wantOrder {
		if got.Items[i].TrackID != wantID.String() {
			t.Errorf("admin items[%d].track_id = %s, want %s", i, got.Items[i].TrackID, wantID)
		}
	}
	for _, item := range got.Items {
		if item.TrackID == track4.String() || item.TrackID == track5.String() {
			t.Errorf("admin likes included excluded track %s", item.TrackID)
		}
	}

	first := got.Items[2]
	if first.TrackID != track1.String() ||
		first.Artist != "Rick Astley" ||
		first.Title != "Never Gonna Give You Up" ||
		first.Album != "Whenever You Need Somebody" ||
		first.DurationSec != 213 ||
		first.CoverURL != "https://example.com/rick.jpg" ||
		first.LikedAt != likedAt[track1].Format(time.RFC3339) {
		t.Errorf("track1 payload = %+v", first)
	}
	wantSources := []listedSource{
		{Provider: "soundcloud", ExternalID: "sc-shared"},
		{Provider: "yt_music", ExternalID: "yt-1"},
	}
	if len(first.Sources) != len(wantSources) {
		t.Fatalf("track1 sources = %+v, want %+v", first.Sources, wantSources)
	}
	for i, want := range wantSources {
		if first.Sources[i] != want {
			t.Errorf("track1 sources[%d] = %+v, want %+v", i, first.Sources[i], want)
		}
	}
	if got.Items[1].TrackID != track2.String() || got.Items[1].LikedAt != likedAt[track2].Format(time.RFC3339) {
		t.Errorf("track2 item = %+v", got.Items[1])
	}
	if len(got.Items[1].Sources) != 1 ||
		got.Items[1].Sources[0] != (listedSource{Provider: "soundcloud", ExternalID: "sc-2"}) {
		t.Errorf("track2 sources = %+v", got.Items[1].Sources)
	}
	for _, forbidden := range []string{"stream_url", "stream", "audio_url", "download_url"} {
		if strings.Contains(string(resp.body), forbidden) {
			t.Errorf("response contains %q: %s", forbidden, resp.body)
		}
	}

	// Bob sees only his likes.
	resp = env.request(http.MethodGet, "/api/v1/library/likes", nil, bob.accessToken)
	requireStatus(t, resp, http.StatusOK)
	bobLikes := decodeResponse[libraryLikesDTO](t, resp)
	if bobLikes.Total != 2 || len(bobLikes.Items) != 2 {
		t.Fatalf("bob likes = %+v, want 2 items", bobLikes)
	}
	if bobLikes.Items[0].TrackID != track5.String() || bobLikes.Items[1].TrackID != track2.String() {
		t.Errorf("bob order = %s, %s; want %s, %s",
			bobLikes.Items[0].TrackID, bobLikes.Items[1].TrackID, track5, track2)
	}
	for _, item := range bobLikes.Items {
		if item.TrackID == track3.String() || item.TrackID == track1.String() {
			t.Errorf("bob likes included admin-only track %s", item.TrackID)
		}
	}

	// Pagination.
	pageCases := []struct {
		query      string
		wantIDs    []uuid.UUID
		wantLimit  int
		wantOffset int
	}{
		{query: "?limit=2&offset=0", wantIDs: []uuid.UUID{track3, track2}, wantLimit: 2, wantOffset: 0},
		{query: "?limit=2&offset=2", wantIDs: []uuid.UUID{track1}, wantLimit: 2, wantOffset: 2},
		{query: "?limit=1&offset=1", wantIDs: []uuid.UUID{track2}, wantLimit: 1, wantOffset: 1},
		{query: "?limit=100&offset=10", wantIDs: nil, wantLimit: 100, wantOffset: 10},
	}
	for _, pc := range pageCases {
		t.Run("pagination"+pc.query, func(t *testing.T) {
			resp := env.request(http.MethodGet, "/api/v1/library/likes"+pc.query, nil, admin.accessToken)
			requireStatus(t, resp, http.StatusOK)
			page := decodeResponse[libraryLikesDTO](t, resp)
			if page.Total != 3 || page.Limit != pc.wantLimit || page.Offset != pc.wantOffset {
				t.Fatalf("page meta = total:%d limit:%d offset:%d, want 3/%d/%d",
					page.Total, page.Limit, page.Offset, pc.wantLimit, pc.wantOffset)
			}
			if len(page.Items) != len(pc.wantIDs) {
				t.Fatalf("page items = %d, want %d", len(page.Items), len(pc.wantIDs))
			}
			for i, wantID := range pc.wantIDs {
				if page.Items[i].TrackID != wantID.String() {
					t.Errorf("page items[%d] = %s, want %s", i, page.Items[i].TrackID, wantID)
				}
			}
		})
	}

	// Invalid query parameters.
	for _, query := range []string{
		"?limit=0", "?limit=101", "?limit=abc", "?limit=",
		"?offset=-1", "?offset=abc", "?offset=",
	} {
		t.Run("invalid"+query, func(t *testing.T) {
			resp := env.request(http.MethodGet, "/api/v1/library/likes"+query, nil, admin.accessToken)
			requireErrorCode(t, resp, http.StatusBadRequest, "VALIDATION_ERROR")
		})
	}

	// Removing a like removes it from the library.
	env.setReaction(admin.accessToken, track2, 0)
	resp = env.request(http.MethodGet, "/api/v1/library/likes", nil, admin.accessToken)
	requireStatus(t, resp, http.StatusOK)
	afterRemoval := decodeResponse[libraryLikesDTO](t, resp)
	if afterRemoval.Total != 2 || len(afterRemoval.Items) != 2 ||
		afterRemoval.Items[0].TrackID != track3.String() ||
		afterRemoval.Items[1].TrackID != track1.String() {
		t.Errorf("likes after removal = %+v", afterRemoval)
	}

	// Deleted charlie has no likes; the other user's list stays unaffected.
	if _, err := env.pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, charlie.userID); err != nil {
		t.Fatalf("delete charlie: %v", err)
	}
	resp = env.request(http.MethodGet, "/api/v1/library/likes", nil, charlie.accessToken)
	requireStatus(t, resp, http.StatusOK)
	if deleted := decodeResponse[libraryLikesDTO](t, resp); deleted.Total != 0 || len(deleted.Items) != 0 {
		t.Errorf("deleted user likes = %+v, want empty list", deleted)
	}
}
