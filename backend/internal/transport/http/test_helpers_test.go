package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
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
)

var (
	testUserID  = uuid.MustParse("11111111-1111-7111-8111-111111111111")
	testAdminID = uuid.MustParse("22222222-2222-7222-8222-222222222222")
	testTrackID = uuid.MustParse("33333333-3333-7333-8333-333333333333")
)

type metricsRequest struct {
	method string
	path   string
	route  string
	status int
}

type authAttempt struct {
	action string
	result string
}

type musicEventCall struct {
	eventType string
	count     int
}

type fakeMetrics struct {
	mu                   sync.Mutex
	middlewareCalls      int
	requests             []metricsRequest
	authAttempts         []authAttempt
	musicEvents          []musicEventCall
	streamActive         int
	streamBytes          int64
	youtubeResolveErrors int
}

func (m *fakeMetrics) HTTPMiddleware(next http.Handler) http.Handler {
	m.mu.Lock()
	m.middlewareCalls++
	m.mu.Unlock()

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := newStatusRecorder(w)
		next.ServeHTTP(rec, r)

		route := ""
		if rctx := chi.RouteContext(r.Context()); rctx != nil {
			route = rctx.RoutePattern()
		}

		m.mu.Lock()
		m.requests = append(m.requests, metricsRequest{
			method: r.Method,
			path:   r.URL.Path,
			route:  route,
			status: rec.status,
		})
		m.mu.Unlock()
	})
}

func (m *fakeMetrics) RecordAuthAttempt(action, result string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.authAttempts = append(m.authAttempts, authAttempt{action: action, result: result})
}

func (m *fakeMetrics) AddMusicEvents(eventType string, count int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.musicEvents = append(m.musicEvents, musicEventCall{eventType: eventType, count: count})
}

func (m *fakeMetrics) IncStreamActiveConnections() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.streamActive++
}

func (m *fakeMetrics) DecStreamActiveConnections() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.streamActive--
}

func (m *fakeMetrics) AddStreamBytesProxied(count int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.streamBytes += count
}

func (m *fakeMetrics) IncYouTubeResolveError() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.youtubeResolveErrors++
}

func (m *fakeMetrics) middlewareCallCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.middlewareCalls
}

func (m *fakeMetrics) requestRecords() []metricsRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]metricsRequest(nil), m.requests...)
}

func (m *fakeMetrics) attempts() []authAttempt {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]authAttempt(nil), m.authAttempts...)
}

func (m *fakeMetrics) eventCalls() []musicEventCall {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]musicEventCall(nil), m.musicEvents...)
}

type fakeTokens struct {
	mu        sync.Mutex
	principal auth.Principal
	err       error
	calls     []string
}

func (f *fakeTokens) ParseAccessToken(raw string) (auth.Principal, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, raw)
	return f.principal, f.err
}

func (f *fakeTokens) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

type fakeAuth struct {
	mu sync.Mutex

	registerFn    func(context.Context, auth.RegisterInput) (auth.Session, error)
	loginFn       func(context.Context, auth.LoginInput) (auth.Session, error)
	refreshFn     func(context.Context, string) (auth.TokenPair, error)
	inviteFn      func(context.Context, uuid.UUID, time.Duration) (domain.InviteCode, error)
	currentUserFn func(context.Context, uuid.UUID) (domain.User, error)

	registerCalls    int
	loginCalls       int
	refreshCalls     int
	inviteCalls      int
	currentUserCalls int

	lastRegister      auth.RegisterInput
	lastLogin         auth.LoginInput
	lastRefresh       string
	lastInviter       uuid.UUID
	lastExpires       time.Duration
	lastCurrentUserID uuid.UUID
}

func (f *fakeAuth) Register(ctx context.Context, input auth.RegisterInput) (auth.Session, error) {
	f.mu.Lock()
	f.registerCalls++
	f.lastRegister = input
	fn := f.registerFn
	f.mu.Unlock()
	if fn == nil {
		return auth.Session{}, nil
	}
	return fn(ctx, input)
}

func (f *fakeAuth) Login(ctx context.Context, input auth.LoginInput) (auth.Session, error) {
	f.mu.Lock()
	f.loginCalls++
	f.lastLogin = input
	fn := f.loginFn
	f.mu.Unlock()
	if fn == nil {
		return auth.Session{}, nil
	}
	return fn(ctx, input)
}

func (f *fakeAuth) Refresh(ctx context.Context, refreshToken string) (auth.TokenPair, error) {
	f.mu.Lock()
	f.refreshCalls++
	f.lastRefresh = refreshToken
	fn := f.refreshFn
	f.mu.Unlock()
	if fn == nil {
		return auth.TokenPair{}, nil
	}
	return fn(ctx, refreshToken)
}

func (f *fakeAuth) CreateInvite(
	ctx context.Context,
	createdBy uuid.UUID,
	expiresIn time.Duration,
) (domain.InviteCode, error) {
	f.mu.Lock()
	f.inviteCalls++
	f.lastInviter = createdBy
	f.lastExpires = expiresIn
	fn := f.inviteFn
	f.mu.Unlock()
	if fn == nil {
		return domain.InviteCode{}, nil
	}
	return fn(ctx, createdBy, expiresIn)
}

func (f *fakeAuth) CurrentUser(ctx context.Context, userID uuid.UUID) (domain.User, error) {
	f.mu.Lock()
	f.currentUserCalls++
	f.lastCurrentUserID = userID
	fn := f.currentUserFn
	f.mu.Unlock()
	if fn == nil {
		return domain.User{}, nil
	}
	return fn(ctx, userID)
}

func (f *fakeAuth) calls() (register, login, refresh, invite int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.registerCalls, f.loginCalls, f.refreshCalls, f.inviteCalls
}

type fakeStore struct {
	mu sync.Mutex

	resolveFn          func(context.Context, domain.TrackResolveInput) (uuid.UUID, bool, error)
	reactionFn         func(context.Context, uuid.UUID, uuid.UUID, domain.Reaction) error
	artistDislikeFn    func(context.Context, uuid.UUID, string) error
	eventsFn           func(context.Context, uuid.UUID, []domain.ListeningEventInput) error
	listLikedFn        func(context.Context, uuid.UUID, int, int) ([]domain.LikedTrack, int, error)
	getTrackFn         func(context.Context, uuid.UUID) (domain.Track, error)
	findSourceFn       func(context.Context, uuid.UUID, domain.Provider) (domain.TrackSource, error)
	addSourceFn        func(context.Context, uuid.UUID, domain.Provider, string) error
	resolveTrackLookup func(string) (uuid.UUID, bool, error)

	resolveCalls       int
	reactionCalls      int
	artistDislikeCalls int
	eventsCalls        int
	listLikedCalls     int
	getTrackCalls      int
	findSourceCalls    int
	addSourceCalls     int
	lastAddedSource    struct {
		trackID    uuid.UUID
		provider   domain.Provider
		externalID string
	}

	lastResolveInput domain.TrackResolveInput
	lastReactionUser uuid.UUID
	lastReactionID   uuid.UUID
	lastReaction     domain.Reaction
	lastArtistUser   uuid.UUID
	lastArtistID     string
	lastEventsUser   uuid.UUID
	lastEvents       []domain.ListeningEventInput
	lastLikedUser    uuid.UUID
	lastLikedLimit   int
	lastLikedOffset  int
}

func (f *fakeStore) ResolveTrack(
	ctx context.Context,
	input domain.TrackResolveInput,
) (uuid.UUID, bool, error) {
	f.mu.Lock()
	f.resolveCalls++
	f.lastResolveInput = input
	fn := f.resolveFn
	f.mu.Unlock()
	if fn == nil {
		return uuid.Nil, false, nil
	}
	return fn(ctx, input)
}

func (f *fakeStore) SetReaction(
	ctx context.Context,
	userID, trackID uuid.UUID,
	reaction domain.Reaction,
) error {
	f.mu.Lock()
	f.reactionCalls++
	f.lastReactionUser = userID
	f.lastReactionID = trackID
	f.lastReaction = reaction
	fn := f.reactionFn
	f.mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn(ctx, userID, trackID, reaction)
}

func (f *fakeStore) IngestEvents(
	ctx context.Context,
	userID uuid.UUID,
	events []domain.ListeningEventInput,
) error {
	f.mu.Lock()
	f.eventsCalls++
	f.lastEventsUser = userID
	f.lastEvents = append([]domain.ListeningEventInput(nil), events...)
	fn := f.eventsFn
	f.mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn(ctx, userID, events)
}

func (f *fakeStore) BanArtist(
	ctx context.Context,
	userID uuid.UUID,
	artistID string,
) error {
	f.mu.Lock()
	f.artistDislikeCalls++
	f.lastArtistUser = userID
	f.lastArtistID = artistID
	fn := f.artistDislikeFn
	f.mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn(ctx, userID, artistID)
}

func (f *fakeStore) ListLikedTracks(
	ctx context.Context,
	userID uuid.UUID,
	limit, offset int,
) ([]domain.LikedTrack, int, error) {
	f.mu.Lock()
	f.listLikedCalls++
	f.lastLikedUser = userID
	f.lastLikedLimit = limit
	f.lastLikedOffset = offset
	fn := f.listLikedFn
	f.mu.Unlock()
	if fn == nil {
		return []domain.LikedTrack{}, 0, nil
	}
	return fn(ctx, userID, limit, offset)
}

func (f *fakeStore) GetTrack(ctx context.Context, trackID uuid.UUID) (domain.Track, error) {
	f.mu.Lock()
	f.getTrackCalls++
	fn := f.getTrackFn
	f.mu.Unlock()
	if fn == nil {
		return domain.Track{}, domain.ErrTrackNotFound
	}
	return fn(ctx, trackID)
}

func (f *fakeStore) FindTrackSource(
	ctx context.Context,
	trackID uuid.UUID,
	provider domain.Provider,
) (domain.TrackSource, error) {
	f.mu.Lock()
	f.findSourceCalls++
	fn := f.findSourceFn
	f.mu.Unlock()
	if fn == nil {
		return domain.TrackSource{}, domain.ErrTrackSourceNotFound
	}
	return fn(ctx, trackID, provider)
}

func (f *fakeStore) AddTrackSource(
	ctx context.Context,
	trackID uuid.UUID,
	provider domain.Provider,
	externalID string,
) error {
	f.mu.Lock()
	f.addSourceCalls++
	f.lastAddedSource.trackID = trackID
	f.lastAddedSource.provider = provider
	f.lastAddedSource.externalID = externalID
	fn := f.addSourceFn
	f.mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn(ctx, trackID, provider, externalID)
}

func (f *fakeStore) LookupTrackIDByExternalID(
	_ context.Context,
	externalID string,
) (uuid.UUID, bool, error) {
	if f.resolveTrackLookup == nil {
		return uuid.Nil, false, nil
	}
	return f.resolveTrackLookup(externalID)
}

func (f *fakeStore) calls() (resolve, reaction, events int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.resolveCalls, f.reactionCalls, f.eventsCalls
}

type fakeDB struct {
	mu        sync.Mutex
	pingFn    func(context.Context) error
	pingCalls int
}

func (f *fakeDB) Ping(ctx context.Context) error {
	f.mu.Lock()
	f.pingCalls++
	fn := f.pingFn
	f.mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn(ctx)
}

func (f *fakeDB) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.pingCalls
}

type testEnv struct {
	router  http.Handler
	api     *api
	metrics *fakeMetrics
	tokens  *fakeTokens
	auth    *fakeAuth
	store   *fakeStore
	db      *fakeDB
	admin   *fakeAdmin
	logs    *bytes.Buffer
}

func newTestEnv(t *testing.T) *testEnv {
	return newTestEnvWithClients(t, nil, nil)
}

func newTestEnvWithClients(
	t *testing.T,
	yt YouTubeClient,
	coverClient *http.Client,
) *testEnv {
	t.Helper()

	logs := &bytes.Buffer{}
	logger := slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	metrics := &fakeMetrics{}
	tokens := &fakeTokens{
		principal: auth.Principal{
			UserID: testUserID,
			Role:   domain.RoleUser,
		},
	}
	authService := &fakeAuth{}
	store := &fakeStore{}
	db := &fakeDB{}
	adminService := &fakeAdmin{}

	deps := Dependencies{
		Logger:          logger,
		Metrics:         metrics,
		Auth:            authService,
		Tokens:          tokens,
		Store:           store,
		DB:              db,
		Admin:           adminService,
		YouTube:         yt,
		CoverHTTPClient: coverClient,
	}

	return &testEnv{
		router:  NewRouter(deps),
		api:     &api{deps: deps, logger: logger},
		metrics: metrics,
		tokens:  tokens,
		auth:    authService,
		store:   store,
		db:      db,
		admin:   adminService,
		logs:    logs,
	}
}

func (e *testEnv) request(method, target, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	return e.serve(req)
}

func (e *testEnv) requestWithBearer(
	method, target, body, authorization string,
) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	return e.serve(req)
}

func (e *testEnv) serve(req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	return rec
}

func decodeBody[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var result T
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode response body %q: %v", rec.Body.String(), err)
	}
	return result
}

func assertJSONContentType(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q, want %q", got, "application/json")
	}
}

func assertAPIError(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantCode string) errorDetail {
	t.Helper()
	if rec.Code != wantStatus {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, wantStatus, rec.Body.String())
	}
	assertJSONContentType(t, rec)
	body := decodeBody[errorResponse](t, rec)
	if body.Error.Code != wantCode {
		t.Fatalf("error.code = %q, want %q; body = %s", body.Error.Code, wantCode, rec.Body.String())
	}
	if body.Error.Message == "" {
		t.Fatalf("error.message is empty; body = %s", rec.Body.String())
	}
	return body.Error
}

func (e *testEnv) logEntries(t *testing.T) []map[string]any {
	t.Helper()
	raw := strings.TrimSpace(e.logs.String())
	if raw == "" {
		return nil
	}

	lines := strings.Split(raw, "\n")
	entries := make([]map[string]any, 0, len(lines))
	for _, line := range lines {
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("decode log line %q: %v", line, err)
		}
		entries = append(entries, entry)
	}
	return entries
}
