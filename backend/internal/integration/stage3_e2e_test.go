package integration

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
)

type stage3WaveItem struct {
	RecommendationID string         `json:"recommendation_id"`
	TrackID          *string        `json:"track_id"`
	Artist           string         `json:"artist"`
	Title            string         `json:"title"`
	DurationSec      int            `json:"duration_sec"`
	CoverURL         string         `json:"cover_url"`
	SourceBucket     string         `json:"source_bucket"`
	GraphProvider    string         `json:"graph_provider"`
	Sources          []listedSource `json:"sources"`
}

type stage3WaveResponse struct {
	BatchID   string           `json:"batch_id"`
	ColdStart bool             `json:"cold_start"`
	Items     []stage3WaveItem `json:"items"`
}

type stage3Playlist struct {
	ID              string `json:"id"`
	OwnerID         string `json:"owner_id"`
	OwnerUsername   string `json:"owner_username"`
	Title           string `json:"title"`
	IsCollaborative bool   `json:"is_collaborative"`
	TrackCount      int    `json:"track_count"`
	CreatedAt       string `json:"created_at"`
	UpdatedAt       string `json:"updated_at"`
}

type stage3PlaylistList struct {
	Items []stage3Playlist `json:"items"`
}

type stage3PlaylistTrack struct {
	TrackID  string         `json:"track_id"`
	Position int            `json:"position"`
	Sources  []listedSource `json:"sources"`
}

type stage3PlaylistDetail struct {
	stage3Playlist
	Tracks []stage3PlaylistTrack `json:"tracks"`
}

type stage3PlaylistTrackAdded struct {
	TrackID  string `json:"track_id"`
	Position int    `json:"position"`
}

type stage3Lyrics struct {
	TrackID      string `json:"track_id"`
	SyncedLyrics string `json:"synced_lyrics"`
	PlainLyrics  string `json:"plain_lyrics"`
	Instrumental bool   `json:"instrumental"`
}

type stage3Stats struct {
	Days   int `json:"days"`
	Groups []struct {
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
	} `json:"groups"`
}

func TestStage3RecommendationsPlaylistsLyricsE2E(t *testing.T) {
	var lyricsRequests atomic.Int32
	lrclib := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lyricsRequests.Add(1)
		if r.Method != http.MethodGet || r.URL.Path != "/api/get" {
			t.Errorf("unexpected LRCLIB request %s %s", r.Method, r.URL.Path)
		}
		if r.URL.Query().Get("artist_name") != "Root Artist" ||
			r.URL.Query().Get("track_name") != "Root Song" ||
			r.URL.Query().Get("duration") != "180" {
			t.Errorf("unexpected LRCLIB query: %v", r.URL.Query())
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"syncedLyrics": "[00:01.00] Hello from LRCLIB",
			"plainLyrics":  "Hello from LRCLIB",
			"instrumental": false,
		})
	}))
	defer lrclib.Close()

	env := newTestEnvWithOptions(t, testEnvOptions{LyricsBaseURL: lrclib.URL})
	admin, _ := env.register("alice", e2eBootstrapInvite)
	bob, _ := env.register("bob", env.createInvite(admin.accessToken).Code)

	root := env.resolveTrack(admin.accessToken, "yt_music", "root-video", "Root Artist", "Root Song", "", 180, "https://cover.test/root.jpg")
	famB := env.resolveTrack(admin.accessToken, "yt_music", "fam-b", "Fam B", "Fam B Song", "", 190, "")
	famC := env.resolveTrack(admin.accessToken, "yt_music", "fam-c", "Fam C", "Fam C Song", "", 200, "")
	extra := env.resolveTrack(admin.accessToken, "yt_music", "extra-video", "Extra Artist", "Extra Song", "", 210, "")
	for _, trackID := range []uuid.UUID{root, famB, famC} {
		env.setReaction(admin.accessToken, trackID, 1)
	}

	resp := env.request(http.MethodGet, "/api/v1/recommendations/wave?limit=51", nil, admin.accessToken)
	requireErrorCode(t, resp, http.StatusBadRequest, "VALIDATION_ERROR")

	resp = env.request(http.MethodGet, "/api/v1/recommendations/wave?limit=20", nil, admin.accessToken)
	requireStatus(t, resp, http.StatusOK)
	wave := decodeResponse[stage3WaveResponse](t, resp)
	if wave.ColdStart {
		t.Fatal("wave.ColdStart = true, want false for a user with 3 positive reactions")
	}
	if len(wave.Items) != 3 {
		t.Fatalf("wave items = %d, want 3: %+v", len(wave.Items), wave.Items)
	}
	requireUUIDv7(t, wave.BatchID, "wave batch id")
	for i, item := range wave.Items {
		requireUUIDv7(t, item.RecommendationID, "recommendation id")
		if item.TrackID == nil {
			t.Fatalf("items[%d].track_id is nil", i)
		}
		if item.SourceBucket != "familiar" || item.GraphProvider != "none" {
			t.Errorf("items[%d] bucket/provider = %s/%s, want familiar/none", i, item.SourceBucket, item.GraphProvider)
		}
	}

	var impressions int
	if err := env.pool.QueryRow(context.Background(), `
		SELECT count(*) FROM recommendation_impressions WHERE batch_id = $1
	`, wave.BatchID).Scan(&impressions); err != nil {
		t.Fatalf("count impressions: %v", err)
	}
	if impressions != 3 {
		t.Errorf("impressions = %d, want 3", impressions)
	}

	relatedItems := []map[string]any{
		{
			"external_id":  "related-1",
			"artist":       "Related One",
			"title":        "Related Song One",
			"duration_sec": 210,
			"cover_url":    "https://cover.test/related-1.jpg",
		},
		{
			"external_id":  "related-2",
			"artist":       "Related Two",
			"title":        "Related Song Two",
			"duration_sec": 300,
		},
	}
	resp = env.request(http.MethodPost, "/api/v1/tracks/"+root.String()+"/related", map[string]any{
		"provider": "yt_related",
		"items":    relatedItems,
	}, admin.accessToken)
	requireStatus(t, resp, http.StatusAccepted)
	if ingested := decodeResponse[struct {
		Ingested int `json:"ingested"`
	}](t, resp); ingested.Ingested != 2 {
		t.Errorf("related ingested = %d, want 2", ingested.Ingested)
	}

	first := wave.Items[0]
	if first.TrackID == nil {
		t.Fatal("first wave item lost track_id")
	}
	now := time.Now().UTC().Truncate(time.Second)
	invalidRec := uuid.NewString()
	resp = env.request(http.MethodPost, "/api/v1/events", map[string]any{
		"events": []map[string]any{
			{
				"track_id":          *first.TrackID,
				"event_type":        "play_complete",
				"listen_percent":    95,
				"occurred_at":       now.Format(time.RFC3339),
				"recommendation_id": first.RecommendationID,
			},
			{
				"track_id":          extra.String(),
				"event_type":        "skip",
				"listen_percent":    10,
				"occurred_at":       now.Format(time.RFC3339),
				"recommendation_id": invalidRec,
			},
		},
	}, admin.accessToken)
	requireStatus(t, resp, http.StatusAccepted)

	var attributed int
	if err := env.pool.QueryRow(context.Background(), `
		SELECT count(*) FROM listening_events
		WHERE recommendation_id = $1 AND event_type = 'play_complete'
	`, first.RecommendationID).Scan(&attributed); err != nil {
		t.Fatalf("count attributed play_complete events: %v", err)
	}
	if attributed != 1 {
		t.Errorf("attributed play_complete events = %d, want 1", attributed)
	}
	if err := env.pool.QueryRow(context.Background(), `
		SELECT count(*) FROM listening_events WHERE recommendation_id = $1
	`, invalidRec).Scan(&attributed); err != nil {
		t.Fatalf("count invalid recommendation events: %v", err)
	}
	if attributed != 0 {
		t.Errorf("events stored with invalid recommendation_id = %d, want 0", attributed)
	}

	resp = env.request(
		http.MethodPut,
		"/api/v1/tracks/"+*first.TrackID+"/reaction",
		map[string]any{"reaction": 1, "recommendation_id": first.RecommendationID},
		admin.accessToken,
	)
	requireStatus(t, resp, http.StatusNoContent)
	if err := env.pool.QueryRow(context.Background(), `
		SELECT count(*) FROM listening_events
		WHERE recommendation_id = $1 AND event_type = 'like'
	`, first.RecommendationID).Scan(&attributed); err != nil {
		t.Fatalf("count attributed like event: %v", err)
	}
	if attributed != 1 {
		t.Errorf("attributed like events = %d, want 1", attributed)
	}

	resp = env.request(http.MethodGet, "/api/v1/admin/recommendations/stats?days=7", nil, admin.accessToken)
	requireStatus(t, resp, http.StatusOK)
	stats := decodeResponse[stage3Stats](t, resp)
	if stats.Days != 7 {
		t.Errorf("stats days = %d, want 7", stats.Days)
	}
	if len(stats.Groups) != 1 {
		t.Fatalf("stats groups = %+v, want one familiar/none group", stats.Groups)
	}
	group := stats.Groups[0]
	if group.SourceBucket != "familiar" || group.GraphProvider != "none" ||
		group.Impressions != 3 || group.PlayComplete != 1 || group.Likes != 1 ||
		group.Skips != 0 || group.Dislikes != 0 {
		t.Errorf("stats group = %+v", group)
	}
	if math.Abs(group.CompletionRate-1.0/3.0) > 1e-6 ||
		math.Abs(group.LikeRate-1.0/3.0) > 1e-6 ||
		group.SkipRate != 0 {
		t.Errorf("stats rates = completion %.6f skip %.6f like %.6f",
			group.CompletionRate, group.SkipRate, group.LikeRate)
	}
	resp = env.request(http.MethodGet, "/api/v1/admin/recommendations/stats?days=7", nil, bob.accessToken)
	requireErrorCode(t, resp, http.StatusForbidden, "FORBIDDEN")
	resp = env.request(http.MethodGet, "/api/v1/admin/recommendations/stats?days=0", nil, admin.accessToken)
	requireErrorCode(t, resp, http.StatusBadRequest, "VALIDATION_ERROR")

	// Playlists: owner/private/collaborative access, ordering, duplicate handling.
	resp = env.request(http.MethodPost, "/api/v1/playlists", map[string]any{
		"title": "Private list", "is_collaborative": false,
	}, admin.accessToken)
	requireStatus(t, resp, http.StatusCreated)
	privateList := decodeResponse[stage3Playlist](t, resp)
	if privateList.TrackCount != 0 || privateList.OwnerUsername != "alice" {
		t.Errorf("private playlist = %+v", privateList)
	}
	resp = env.request(http.MethodPost, "/api/v1/playlists", map[string]any{
		"title": "Shared list", "is_collaborative": true,
	}, admin.accessToken)
	requireStatus(t, resp, http.StatusCreated)
	shared := decodeResponse[stage3Playlist](t, resp)

	resp = env.request(http.MethodGet, "/api/v1/playlists", nil, bob.accessToken)
	requireStatus(t, resp, http.StatusOK)
	bobLists := decodeResponse[stage3PlaylistList](t, resp)
	if len(bobLists.Items) != 1 || bobLists.Items[0].ID != shared.ID {
		t.Errorf("bob playlists = %+v, want only shared %s", bobLists.Items, shared.ID)
	}
	resp = env.request(http.MethodGet, "/api/v1/playlists/"+privateList.ID, nil, bob.accessToken)
	requireErrorCode(t, resp, http.StatusForbidden, "FORBIDDEN")
	resp = env.request(http.MethodPatch, "/api/v1/playlists/"+shared.ID, map[string]any{"title": "Hijacked"}, bob.accessToken)
	requireErrorCode(t, resp, http.StatusForbidden, "FORBIDDEN")

	resp = env.request(http.MethodPost, "/api/v1/playlists/"+shared.ID+"/tracks", map[string]any{"track_id": root}, bob.accessToken)
	requireStatus(t, resp, http.StatusCreated)
	added := decodeResponse[stage3PlaylistTrackAdded](t, resp)
	if added.Position != 1 || added.TrackID != root.String() {
		t.Errorf("first added track = %+v", added)
	}
	resp = env.request(http.MethodPost, "/api/v1/playlists/"+shared.ID+"/tracks", map[string]any{"track_id": extra}, bob.accessToken)
	requireStatus(t, resp, http.StatusCreated)
	resp = env.request(http.MethodPost, "/api/v1/playlists/"+shared.ID+"/tracks", map[string]any{"track_id": extra}, bob.accessToken)
	requireErrorCode(t, resp, http.StatusConflict, "PLAYLIST_TRACK_EXISTS")
	resp = env.request(http.MethodPost, "/api/v1/playlists/"+privateList.ID+"/tracks", map[string]any{"track_id": root}, bob.accessToken)
	requireErrorCode(t, resp, http.StatusForbidden, "FORBIDDEN")

	resp = env.request(http.MethodDelete, "/api/v1/playlists/"+shared.ID+"/tracks/"+root.String(), nil, bob.accessToken)
	requireStatus(t, resp, http.StatusNoContent)
	resp = env.request(http.MethodGet, "/api/v1/playlists/"+shared.ID, nil, bob.accessToken)
	requireStatus(t, resp, http.StatusOK)
	detail := decodeResponse[stage3PlaylistDetail](t, resp)
	if detail.TrackCount != 1 || len(detail.Tracks) != 1 || detail.Tracks[0].Position != 1 || detail.Tracks[0].TrackID != extra.String() {
		t.Errorf("playlist detail after removal = %+v", detail)
	}
	resp = env.request(http.MethodPatch, "/api/v1/playlists/"+shared.ID, map[string]any{"title": "Renamed shared"}, admin.accessToken)
	requireStatus(t, resp, http.StatusOK)
	if renamed := decodeResponse[stage3Playlist](t, resp); renamed.Title != "Renamed shared" {
		t.Errorf("renamed playlist = %+v", renamed)
	}
	resp = env.request(http.MethodDelete, "/api/v1/playlists/"+shared.ID, nil, bob.accessToken)
	requireErrorCode(t, resp, http.StatusForbidden, "FORBIDDEN")
	resp = env.request(http.MethodDelete, "/api/v1/playlists/"+shared.ID, nil, admin.accessToken)
	requireStatus(t, resp, http.StatusNoContent)
	resp = env.request(http.MethodGet, "/api/v1/playlists/"+shared.ID, nil, admin.accessToken)
	requireErrorCode(t, resp, http.StatusNotFound, "PLAYLIST_NOT_FOUND")

	// Lyrics: external success is cached; second request never reaches LRCLIB.
	resp = env.request(http.MethodGet, "/api/v1/tracks/"+root.String()+"/lyrics", nil, admin.accessToken)
	requireStatus(t, resp, http.StatusOK)
	lyricsResult := decodeResponse[stage3Lyrics](t, resp)
	if lyricsResult.TrackID != root.String() ||
		lyricsResult.SyncedLyrics != "[00:01.00] Hello from LRCLIB" ||
		lyricsResult.PlainLyrics != "Hello from LRCLIB" ||
		lyricsResult.Instrumental {
		t.Errorf("lyrics response = %+v", lyricsResult)
	}
	resp = env.request(http.MethodGet, "/api/v1/tracks/"+root.String()+"/lyrics", nil, admin.accessToken)
	requireStatus(t, resp, http.StatusOK)
	if lyricsRequests.Load() != 1 {
		t.Errorf("LRCLIB requests = %d, want 1 (second request must hit cache)", lyricsRequests.Load())
	}
	resp = env.request(http.MethodGet, "/api/v1/tracks/"+uuid.NewString()+"/lyrics", nil, admin.accessToken)
	requireErrorCode(t, resp, http.StatusNotFound, "TRACK_NOT_FOUND")

	metricsBody := env.scrapeMetrics()
	for _, want := range []string{
		`reco_wave_requests_total{cold_start="false"} 1`,
		`reco_items_served_total{bucket="familiar",provider="none"} 3`,
		`reco_outcomes_total{bucket="familiar",outcome="play_complete",provider="none"} 1`,
		`reco_outcomes_total{bucket="familiar",outcome="like",provider="none"} 1`,
		`reco_related_ingested_total{provider="yt_related"} 2`,
		`reco_external_api_requests_total{provider="lrclib",status="success"} 1`,
		`reco_cache_events_total{cache="lyrics",result="miss"} 1`,
		`reco_cache_events_total{cache="lyrics",result="hit"} 1`,
	} {
		if !strings.Contains(metricsBody, want) {
			t.Errorf("metrics output does not contain %q", want)
		}
	}
}
