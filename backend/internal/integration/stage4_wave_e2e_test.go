package integration

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
)

type stage4WaveResponse struct {
	BatchID   string           `json:"batch_id"`
	SessionID string           `json:"session_id"`
	ColdStart bool             `json:"cold_start"`
	Items     []stage3WaveItem `json:"items"`
}

func TestStage4SessionWaveAndDislikePipelineE2E(t *testing.T) {
	env := newTestEnv(t)
	admin, _ := env.register("stage4-e2e", e2eBootstrapInvite)
	now := time.Now().UTC().Truncate(time.Second)
	sessionID := uuid.NewString()

	positive := make([]uuid.UUID, 0, 4)
	for i := 0; i < 4; i++ {
		id := env.resolveTrack(
			admin.accessToken, "yt_music", fmt.Sprintf("stage4-positive-%d", i),
			fmt.Sprintf("Positive Artist %d", i), fmt.Sprintf("Positive Song %d", i), "", 180+i, "",
		)
		positive = append(positive, id)
	}
	exploration := make([]uuid.UUID, 0, 4)
	for i := 0; i < 4; i++ {
		id := env.resolveTrack(
			admin.accessToken, "yt_music", fmt.Sprintf("stage4-explore-%d", i),
			fmt.Sprintf("Explore Artist %d", i), fmt.Sprintf("Explore Song %d", i), "", 200+i, "",
		)
		exploration = append(exploration, id)
	}
	blocked := make([]uuid.UUID, 0, 3)
	for i := 0; i < 3; i++ {
		id := env.resolveTrack(
			admin.accessToken, "yt_music", fmt.Sprintf("stage4-blocked-%d", i),
			"Blocked Artist", fmt.Sprintf("Blocked Song %d", i), "", 190+i, "",
		)
		blocked = append(blocked, id)
	}
	allTracks := append(append([]uuid.UUID{}, positive...), exploration...)
	allTracks = append(allTracks, blocked...)
	if _, err := env.pool.Exec(context.Background(), `
		UPDATE tracks
		SET genres = '["rock"]'::jsonb, popularity = 10, updated_at = now()
		WHERE id = ANY($1)
	`, allTracks); err != nil {
		t.Fatalf("tag stage 4 tracks: %v", err)
	}

	positiveEvents := make([]map[string]any, 0, len(positive))
	for i, trackID := range positive {
		eventType := "complete"
		if i == 0 {
			eventType = "add_to_playlist"
		}
		positiveEvents = append(positiveEvents, map[string]any{
			"track_id":    trackID.String(),
			"event_type":  eventType,
			"listened_ms": 180000,
			"duration_ms": 180000,
			"timestamp":   now.Add(time.Duration(i) * time.Second).Format(time.RFC3339),
		})
	}
	resp := env.request(http.MethodPost, "/api/v1/events", map[string]any{
		"session_id": sessionID,
		"events":     positiveEvents,
	}, admin.accessToken)
	requireStatus(t, resp, http.StatusAccepted)

	dislikeEvents := make([]map[string]any, 0, len(blocked))
	for i, trackID := range blocked {
		dislikeEvents = append(dislikeEvents, map[string]any{
			"track_id":    trackID.String(),
			"event_type":  "dislike",
			"listened_ms": 0,
			"duration_ms": 190000,
			"timestamp":   now.Add(time.Duration(10+i) * time.Second).Format(time.RFC3339),
		})
	}
	resp = env.request(http.MethodPost, "/api/v1/events", map[string]any{
		"events": dislikeEvents,
	}, admin.accessToken)
	requireStatus(t, resp, http.StatusAccepted)

	var artistBans int
	if err := env.pool.QueryRow(context.Background(), `
		SELECT count(*) FROM user_dislikes
		WHERE user_id = $1 AND artist_id = 'blocked artist'
	`, admin.userID).Scan(&artistBans); err != nil {
		t.Fatalf("query artist ban: %v", err)
	}
	if artistBans != 1 {
		t.Fatalf("artist bans = %d, want 1 after three dislikes", artistBans)
	}

	resp = env.request(
		http.MethodGet,
		"/api/v1/wave/next?session_id="+sessionID+"&limit=2",
		nil,
		admin.accessToken,
	)
	requireStatus(t, resp, http.StatusOK)
	first := decodeResponse[stage4WaveResponse](t, resp)
	if first.SessionID != sessionID || len(first.Items) != 2 {
		t.Fatalf("first wave = session:%q items:%d, want %q/2", first.SessionID, len(first.Items), sessionID)
	}
	firstIDs := make(map[string]struct{})
	for _, item := range first.Items {
		if item.Artist == "Blocked Artist" {
			t.Fatalf("blocked artist leaked into wave: %+v", item)
		}
		if item.TrackID == nil {
			t.Fatalf("wave item has nil track id: %+v", item)
		}
		firstIDs[*item.TrackID] = struct{}{}
	}

	var topGenres string
	if err := env.pool.QueryRow(context.Background(), `
		SELECT COALESCE(top_genres->>'rock', '')
		FROM user_profiles
		WHERE user_id = $1
	`, admin.userID).Scan(&topGenres); err != nil {
		t.Fatalf("query persisted profile: %v", err)
	}
	if topGenres == "" {
		t.Fatal("user_profiles.top_genres has no rock weight after wave generation")
	}

	resp = env.request(
		http.MethodGet,
		"/api/v1/wave/next?session_id="+sessionID+"&limit=10",
		nil,
		admin.accessToken,
	)
	requireStatus(t, resp, http.StatusOK)
	second := decodeResponse[stage4WaveResponse](t, resp)
	for _, item := range second.Items {
		if item.TrackID != nil {
			if _, repeated := firstIDs[*item.TrackID]; repeated {
				t.Fatalf("second wave repeated track %s from the same session", *item.TrackID)
			}
		}
	}
}
