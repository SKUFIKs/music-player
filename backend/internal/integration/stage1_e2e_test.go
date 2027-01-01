package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"music-player-backend/internal/admin"
	"music-player-backend/internal/auth"
	"music-player-backend/internal/lyrics"
	"music-player-backend/internal/recommendation"
	"music-player-backend/internal/storage/postgres"
	"music-player-backend/internal/telemetry"
	httpapi "music-player-backend/internal/transport/http"
	"music-player-backend/internal/youtube"
)

const (
	e2eJWTSecret       = "e2e-test-secret-at-least-32-characters-long"
	e2eBootstrapInvite = "INV-BOOTSTRAP-E2E"
)

type testEnv struct {
	t       *testing.T
	baseURL string
	pool    *pgxpool.Pool
	metrics *telemetry.Metrics
	client  *http.Client
}

type testResponse struct {
	status int
	body   []byte
}

type errorEnvelope struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

type userDTO struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Role     string `json:"role"`
}

type authResponse struct {
	User         userDTO `json:"user"`
	AccessToken  string  `json:"access_token"`
	RefreshToken string  `json:"refresh_token"`
}

type tokenPairResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
}

type inviteResponse struct {
	Code      string `json:"code"`
	ExpiresAt string `json:"expires_at"`
}

type resolveTrackResponse struct {
	TrackID string `json:"track_id"`
	Created bool   `json:"created"`
}

type eventsResponse struct {
	Ingested int `json:"ingested"`
}

type session struct {
	userID       uuid.UUID
	accessToken  string
	refreshToken string
}

type testEnvOptions struct {
	LyricsBaseURL  string
	YouTubeBaseURL string
}

func newTestEnv(t *testing.T) *testEnv {
	return newTestEnvWithOptions(t, testEnvOptions{})
}

func newTestEnvWithOptions(t *testing.T, opts testEnvOptions) *testEnv {
	t.Helper()

	baseURL := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL"))
	if baseURL == "" {
		t.Skip("TEST_DATABASE_URL is not set; skipping API integration test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	adminPool, err := postgres.OpenPool(ctx, baseURL)
	if err != nil {
		t.Fatalf("open admin PostgreSQL pool: %v", err)
	}

	schema := "e2e_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := adminPool.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); err != nil {
		adminPool.Close()
		t.Fatalf("create isolated schema: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cleanupCancel()
		if _, err := adminPool.Exec(
			cleanupCtx,
			"DROP SCHEMA IF EXISTS "+pgx.Identifier{schema}.Sanitize()+" CASCADE",
		); err != nil {
			t.Logf("drop isolated schema %s: %v", schema, err)
		}
		adminPool.Close()
	})

	dsn, err := dsnWithSearchPath(baseURL, schema)
	if err != nil {
		t.Fatalf("build schema DSN: %v", err)
	}
	if err := postgres.RunMigrations(ctx, dsn); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	pool, err := postgres.OpenPool(ctx, dsn)
	if err != nil {
		t.Fatalf("open isolated pool: %v", err)
	}
	t.Cleanup(pool.Close)

	if err := postgres.BootstrapAdminInvite(ctx, pool, e2eBootstrapInvite, time.Now().UTC()); err != nil {
		t.Fatalf("bootstrap invite: %v", err)
	}

	store := postgres.New(pool)
	authService, err := auth.NewService(store, e2eJWTSecret, 15*time.Minute, 30*24*time.Hour)
	if err != nil {
		t.Fatalf("create auth service: %v", err)
	}
	adminService, err := admin.NewService(store)
	if err != nil {
		t.Fatalf("create admin service: %v", err)
	}
	metrics := telemetry.New(pool)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	recoService, err := recommendation.NewService(store, recommendation.ServiceConfig{
		Metrics:       metrics,
		Logger:        logger,
		DeezerEnabled: false,
	})
	if err != nil {
		t.Fatalf("create recommendation service: %v", err)
	}

	lyricsBaseURL := opts.LyricsBaseURL
	if lyricsBaseURL == "" {
		lyricsBaseURL = "http://127.0.0.1:1"
	}
	lrclibClient, err := lyrics.NewClient(lyrics.ClientOptions{
		BaseURL: lyricsBaseURL,
		Metrics: metrics,
	})
	if err != nil {
		t.Fatalf("create LRCLIB client: %v", err)
	}
	lyricsService, err := lyrics.NewService(store, lrclibClient, metrics)
	if err != nil {
		t.Fatalf("create lyrics service: %v", err)
	}

	var youtubeClient *youtube.Client
	if opts.YouTubeBaseURL != "" {
		youtubeClient, err = youtube.NewClient(youtube.Config{
			MusicBaseURL:  opts.YouTubeBaseURL,
			PlayerBaseURL: opts.YouTubeBaseURL,
			Metrics:       metrics,
			Logger:        logger,
		})
		if err != nil {
			t.Fatalf("create YouTube client: %v", err)
		}
	}

	router := httpapi.NewRouter(httpapi.Dependencies{
		Logger:          logger,
		Metrics:         metrics,
		Auth:            authService,
		Tokens:          authService,
		Store:           store,
		DB:              pool,
		Recommendations: recoService,
		Playlists:       store,
		Lyrics:          lyricsService,
		Admin:           adminService,
		YouTube:         youtubeClient,
	})

	server := httptest.NewServer(router)
	t.Cleanup(server.Close)

	return &testEnv{
		t:       t,
		baseURL: server.URL,
		pool:    pool,
		metrics: metrics,
		client:  &http.Client{Timeout: 5 * time.Second},
	}
}

func dsnWithSearchPath(baseURL, schema string) (string, error) {
	if strings.HasPrefix(baseURL, "postgres://") || strings.HasPrefix(baseURL, "postgresql://") {
		parsed, err := url.Parse(baseURL)
		if err != nil {
			return "", fmt.Errorf("parse TEST_DATABASE_URL: %w", err)
		}
		query := parsed.Query()
		query.Set("search_path", schema)
		parsed.RawQuery = query.Encode()
		return parsed.String(), nil
	}
	return baseURL + " search_path=" + schema, nil
}

func (e *testEnv) request(method, path string, payload any, accessToken string) testResponse {
	e.t.Helper()

	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			e.t.Fatalf("marshal request payload: %v", err)
		}
		body = bytes.NewReader(data)
	}

	req, err := http.NewRequest(method, e.baseURL+path, body)
	if err != nil {
		e.t.Fatalf("create request %s %s: %v", method, path, err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if accessToken != "" {
		req.Header.Set("Authorization", "Bearer "+accessToken)
	}

	resp, err := e.client.Do(req)
	if err != nil {
		e.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			e.t.Errorf("close response body: %v", err)
		}
	}()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatalf("read %s %s response: %v", method, path, err)
	}
	return testResponse{status: resp.StatusCode, body: data}
}

func decodeResponse[T any](t *testing.T, resp testResponse) T {
	t.Helper()

	var out T
	if err := json.Unmarshal(resp.body, &out); err != nil {
		t.Fatalf("decode response %q: %v", resp.body, err)
	}
	return out
}

func requireStatus(t *testing.T, resp testResponse, want int) {
	t.Helper()
	if resp.status != want {
		t.Fatalf("status = %d, want %d; body: %s", resp.status, want, resp.body)
	}
}

func requireErrorCode(t *testing.T, resp testResponse, status int, code string) {
	t.Helper()
	requireStatus(t, resp, status)
	envelope := decodeResponse[errorEnvelope](t, resp)
	if envelope.Error.Code != code {
		t.Errorf("error code = %q, want %q; body: %s", envelope.Error.Code, code, resp.body)
	}
	if envelope.Error.Message == "" {
		t.Error("error message is empty")
	}
}

func requireUUIDv7(t *testing.T, raw, label string) uuid.UUID {
	t.Helper()
	id, err := uuid.Parse(raw)
	if err != nil {
		t.Fatalf("%s %q is not UUID: %v", label, raw, err)
	}
	if id.Version() != 7 {
		t.Errorf("%s version = %d, want 7", label, id.Version())
	}
	return id
}

func (e *testEnv) register(username, inviteCode string) (session, authResponse) {
	e.t.Helper()
	resp := e.request(http.MethodPost, "/api/v1/auth/register", map[string]any{
		"username":    username,
		"password":    "secret",
		"invite_code": inviteCode,
		"device_name": "Pixel 8",
	}, "")
	requireStatus(e.t, resp, http.StatusCreated)

	authResp := decodeResponse[authResponse](e.t, resp)
	userID := requireUUIDv7(e.t, authResp.User.ID, "user id")
	return session{
		userID:       userID,
		accessToken:  authResp.AccessToken,
		refreshToken: authResp.RefreshToken,
	}, authResp
}

func (e *testEnv) scrapeMetrics() string {
	e.t.Helper()
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	e.metrics.Handler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		e.t.Fatalf("metrics status = %d, want 200", recorder.Code)
	}
	return recorder.Body.String()
}

func TestStage1AuthLifecycleAndInvites(t *testing.T) {
	env := newTestEnv(t)

	resp := env.request(http.MethodGet, "/health/live", nil, "")
	requireStatus(t, resp, http.StatusOK)
	if !strings.Contains(string(resp.body), `"status":"ok"`) {
		t.Errorf("live body = %s, want status ok", resp.body)
	}
	resp = env.request(http.MethodGet, "/health/ready", nil, "")
	requireStatus(t, resp, http.StatusOK)

	resp = env.request(http.MethodPost, "/api/v1/invites", map[string]any{"expires_in_hours": 24}, "")
	requireErrorCode(t, resp, http.StatusUnauthorized, "UNAUTHORIZED")

	admin, adminAuth := env.register("alex", e2eBootstrapInvite)
	if adminAuth.User.Role != "admin" {
		t.Fatalf("first user role = %q, want admin", adminAuth.User.Role)
	}
	if adminAuth.User.Username != "alex" {
		t.Errorf("username = %q, want alex", adminAuth.User.Username)
	}
	if admin.accessToken == "" || admin.refreshToken == "" {
		t.Fatal("admin session tokens must not be empty")
	}

	resp = env.request(http.MethodPost, "/api/v1/auth/register", map[string]any{
		"username":    "alex2",
		"password":    "secret",
		"invite_code": e2eBootstrapInvite,
	}, "")
	requireErrorCode(t, resp, http.StatusConflict, "INVITE_ALREADY_USED")

	resp = env.request(http.MethodPost, "/api/v1/auth/register", map[string]any{
		"username":    "nobody",
		"password":    "secret",
		"invite_code": "INV-UNKNOWN",
	}, "")
	requireErrorCode(t, resp, http.StatusBadRequest, "INVALID_INVITE")

	resp = env.request(http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "alex",
		"password": "wrong",
	}, "")
	requireErrorCode(t, resp, http.StatusUnauthorized, "INVALID_CREDENTIALS")

	resp = env.request(http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username":    "alex",
		"password":    "secret",
		"device_name": "Laptop",
	}, "")
	requireStatus(t, resp, http.StatusOK)
	loginAuth := decodeResponse[authResponse](t, resp)
	if loginAuth.User.ID != adminAuth.User.ID || loginAuth.AccessToken == "" {
		t.Fatalf("login response mismatch: %+v", loginAuth)
	}

	resp = env.request(http.MethodPost, "/api/v1/invites", map[string]any{"expires_in_hours": 72}, admin.accessToken)
	requireStatus(t, resp, http.StatusCreated)
	invite := decodeResponse[inviteResponse](t, resp)
	if invite.Code == "" {
		t.Fatal("created invite code is empty")
	}
	expiresAt, err := time.Parse(time.RFC3339, invite.ExpiresAt)
	if err != nil {
		t.Fatalf("expires_at %q is not RFC3339: %v", invite.ExpiresAt, err)
	}
	hours := time.Until(expiresAt).Hours()
	if hours < 71 || hours > 73 {
		t.Errorf("invite expires in %.2f hours, want about 72", hours)
	}

	pastedInvite := "  inv-" + strings.ToUpper(strings.TrimPrefix(invite.Code, "INV-")) + "\u200b\n"
	bob, bobAuth := env.register("bob", pastedInvite)
	if bobAuth.User.Role != "user" {
		t.Fatalf("second user role = %q, want user", bobAuth.User.Role)
	}

	resp = env.request(http.MethodPost, "/api/v1/auth/register", map[string]any{
		"username":    "bob2",
		"password":    "secret",
		"invite_code": invite.Code,
	}, "")
	requireErrorCode(t, resp, http.StatusConflict, "INVITE_ALREADY_USED")

	resp = env.request(http.MethodPost, "/api/v1/invites", map[string]any{"expires_in_hours": 24}, bob.accessToken)
	requireErrorCode(t, resp, http.StatusForbidden, "FORBIDDEN")

	resp = env.request(http.MethodPost, "/api/v1/auth/refresh", map[string]any{
		"refresh_token": bob.refreshToken,
	}, "")
	requireStatus(t, resp, http.StatusOK)
	rotated := decodeResponse[tokenPairResponse](t, resp)
	if rotated.AccessToken == "" || rotated.RefreshToken == "" {
		t.Fatal("rotated token pair contains an empty token")
	}
	if rotated.RefreshToken == bob.refreshToken {
		t.Fatal("refresh token was not rotated")
	}
	bob.accessToken = rotated.AccessToken
	bob.refreshToken = rotated.RefreshToken

	resp = env.request(http.MethodPost, "/api/v1/auth/refresh", map[string]any{
		"refresh_token": bobAuth.RefreshToken,
	}, "")
	requireErrorCode(t, resp, http.StatusUnauthorized, "INVALID_REFRESH_TOKEN")

	metricsBody := env.scrapeMetrics()
	for _, want := range []string{
		`auth_attempts_total{action="login",result="failure"} 1`,
		`auth_attempts_total{action="register",result="success"} 2`,
		`http_requests_in_flight`,
	} {
		if !strings.Contains(metricsBody, want) {
			t.Errorf("metrics output does not contain %q", want)
		}
	}
}

func TestStage1TracksReactionsAndEvents(t *testing.T) {
	env := newTestEnv(t)
	admin, _ := env.register("alex", e2eBootstrapInvite)

	resolvePayload := map[string]any{
		"provider":     "yt_music",
		"external_id":  "dQw4w9WgXcQ",
		"artist":       "Rick Astley",
		"title":        "Never Gonna Give You Up",
		"album":        "Whenever You Need Somebody",
		"duration_sec": 213,
		"cover_url":    "https://example.com/cover.jpg",
	}

	resp := env.request(http.MethodPost, "/api/v1/tracks/resolve-sync", resolvePayload, "")
	requireErrorCode(t, resp, http.StatusUnauthorized, "UNAUTHORIZED")

	resp = env.request(http.MethodPost, "/api/v1/tracks/resolve-sync", resolvePayload, admin.accessToken)
	requireStatus(t, resp, http.StatusOK)
	first := decodeResponse[resolveTrackResponse](t, resp)
	if !first.Created {
		t.Fatal("first resolve created = false, want true")
	}
	trackID := requireUUIDv7(t, first.TrackID, "track id")

	resp = env.request(http.MethodPost, "/api/v1/tracks/resolve-sync", resolvePayload, admin.accessToken)
	requireStatus(t, resp, http.StatusOK)
	repeat := decodeResponse[resolveTrackResponse](t, resp)
	if repeat.Created || repeat.TrackID != first.TrackID {
		t.Fatalf("repeated resolve = %+v, want created=false and track_id=%s", repeat, first.TrackID)
	}

	secondPayload := map[string]any{
		"provider":     "soundcloud",
		"external_id":  "track-2",
		"artist":       "Artist",
		"title":        "Second Track",
		"duration_sec": 120,
	}
	resp = env.request(http.MethodPost, "/api/v1/tracks/resolve-sync", secondPayload, admin.accessToken)
	requireStatus(t, resp, http.StatusOK)
	second := decodeResponse[resolveTrackResponse](t, resp)
	secondTrackID := requireUUIDv7(t, second.TrackID, "second track id")
	if !second.Created || secondTrackID == trackID {
		t.Fatalf("second track resolve = %+v", second)
	}

	resp = env.request(http.MethodPut, "/api/v1/tracks/"+trackID.String()+"/reaction", map[string]any{"reaction": 1}, admin.accessToken)
	requireStatus(t, resp, http.StatusNoContent)
	resp = env.request(http.MethodPut, "/api/v1/tracks/"+trackID.String()+"/reaction", map[string]any{"reaction": -1}, admin.accessToken)
	requireStatus(t, resp, http.StatusNoContent)
	resp = env.request(http.MethodPut, "/api/v1/tracks/"+trackID.String()+"/reaction", map[string]any{}, admin.accessToken)
	requireErrorCode(t, resp, http.StatusBadRequest, "VALIDATION_ERROR")
	resp = env.request(http.MethodPut, "/api/v1/tracks/"+trackID.String()+"/reaction", map[string]any{"reaction": 2}, admin.accessToken)
	requireErrorCode(t, resp, http.StatusBadRequest, "VALIDATION_ERROR")
	resp = env.request(http.MethodPut, "/api/v1/tracks/"+uuid.NewString()+"/reaction", map[string]any{"reaction": 1}, admin.accessToken)
	requireErrorCode(t, resp, http.StatusNotFound, "TRACK_NOT_FOUND")
	resp = env.request(http.MethodPut, "/api/v1/tracks/"+trackID.String()+"/reaction", map[string]any{"reaction": 0}, admin.accessToken)
	requireStatus(t, resp, http.StatusNoContent)

	occurredFirst := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Second)
	occurredSecond := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	eventsPayload := map[string]any{
		"events": []map[string]any{
			{
				"track_id":       trackID.String(),
				"event_type":     "play_complete",
				"listen_percent": 95,
				"occurred_at":    occurredFirst.Format(time.RFC3339),
			},
			{
				"track_id":       secondTrackID.String(),
				"event_type":     "repeat",
				"listen_percent": 100,
				"occurred_at":    occurredSecond.Format(time.RFC3339),
			},
		},
	}
	resp = env.request(http.MethodPost, "/api/v1/events", eventsPayload, admin.accessToken)
	requireStatus(t, resp, http.StatusAccepted)
	ingested := decodeResponse[eventsResponse](t, resp)
	if ingested.Ingested != 2 {
		t.Errorf("ingested = %d, want 2", ingested.Ingested)
	}

	rows, err := env.pool.Query(context.Background(), `
		SELECT track_id, event_type, listen_percent, created_at
		FROM listening_events
		ORDER BY id
	`)
	if err != nil {
		t.Fatalf("query listening events: %v", err)
	}
	defer rows.Close()

	type storedEvent struct {
		trackID       uuid.UUID
		eventType     string
		listenPercent int
		createdAt     time.Time
	}
	var stored []storedEvent
	for rows.Next() {
		var event storedEvent
		if err := rows.Scan(&event.trackID, &event.eventType, &event.listenPercent, &event.createdAt); err != nil {
			t.Fatalf("scan listening event: %v", err)
		}
		stored = append(stored, event)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate listening events: %v", err)
	}
	if len(stored) != 2 {
		t.Fatalf("stored events = %d, want 2", len(stored))
	}
	if stored[0].trackID != trackID || stored[0].eventType != "play_complete" || stored[0].listenPercent != 95 {
		t.Errorf("first stored event = %+v", stored[0])
	}
	if stored[1].trackID != secondTrackID || stored[1].eventType != "repeat" || stored[1].listenPercent != 100 {
		t.Errorf("second stored event = %+v", stored[1])
	}
	if !stored[0].createdAt.Equal(occurredFirst) {
		t.Errorf("first created_at = %s, want occurred_at %s", stored[0].createdAt, occurredFirst)
	}
	if !stored[1].createdAt.Equal(occurredSecond) {
		t.Errorf("second created_at = %s, want occurred_at %s", stored[1].createdAt, occurredSecond)
	}

	rollbackPayload := map[string]any{
		"events": []map[string]any{
			{
				"track_id":       trackID.String(),
				"event_type":     "skip",
				"listen_percent": 10,
				"occurred_at":    occurredFirst.Format(time.RFC3339),
			},
			{
				"track_id":       uuid.NewString(),
				"event_type":     "skip",
				"listen_percent": 10,
				"occurred_at":    occurredFirst.Format(time.RFC3339),
			},
		},
	}
	resp = env.request(http.MethodPost, "/api/v1/events", rollbackPayload, admin.accessToken)
	requireErrorCode(t, resp, http.StatusNotFound, "TRACK_NOT_FOUND")

	resp = env.request(http.MethodPost, "/api/v1/events", map[string]any{"events": []any{}}, admin.accessToken)
	requireErrorCode(t, resp, http.StatusBadRequest, "VALIDATION_ERROR")

	var eventCount int
	if err := env.pool.QueryRow(context.Background(), "SELECT count(*) FROM listening_events").Scan(&eventCount); err != nil {
		t.Fatalf("count listening events: %v", err)
	}
	if eventCount != 2 {
		t.Errorf("event count after rollback = %d, want 2", eventCount)
	}

	var reactionCount int
	if err := env.pool.QueryRow(context.Background(), "SELECT count(*) FROM user_track_reactions").Scan(&reactionCount); err != nil {
		t.Fatalf("count reactions: %v", err)
	}
	if reactionCount != 0 {
		t.Errorf("reaction count after removal = %d, want 0", reactionCount)
	}

	metricsBody := env.scrapeMetrics()
	for _, want := range []string{
		`music_events_ingested_total{event_type="play_complete"} 1`,
		`music_events_ingested_total{event_type="repeat"} 1`,
		`http_requests_total{method="POST",route="/api/v1/tracks/resolve-sync",status="200"} 3`,
	} {
		if !strings.Contains(metricsBody, want) {
			t.Errorf("metrics output does not contain %q", want)
		}
	}
	if strings.Contains(metricsBody, "dQw4w9WgXcQ") {
		t.Error("metrics output contains a raw track identifier")
	}
}
