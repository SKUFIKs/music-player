package recommendation

import (
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

const (
	DefaultSessionTTL                 = 12 * time.Hour
	Stage4GenrePenaltyMultiplier      = 0.3
	Stage4GenreBoostMultiplier        = 1.3
	Stage4MaxGenreBoost               = 3.0
	Stage4SkipPenaltyThreshold        = 2
	Stage4SessionSeedLimit            = 10
	Stage4ArtistPenaltyMultiplier     = 0.4
	Stage4SeedPenaltyMultiplier       = 0.5
	Stage4StrongSeedPenaltyMultiplier = 0.25
)

// SessionSnapshot is an immutable view of the live session context passed to
// CandidateGenerator and TrackRanker.
type SessionSnapshot struct {
	SessionID       string
	ServedKeys      map[string]struct{}
	GenrePenalties  map[string]float64
	GenreBoosts     map[string]float64
	ArtistPenalties map[string]float64
	SeedPenalties   map[uuid.UUID]float64
	Seeds           []uuid.UUID
}

type sessionContext struct {
	userID                  uuid.UUID
	sessionID               string
	expiresAt               time.Time
	servedKeys              map[string]struct{}
	lastSkipGenres          map[string]struct{}
	consecutiveGenreSkips   int
	consecutiveNoGenreSkips int
	lastSkipSeedIDs         []uuid.UUID
	genrePenalties          map[string]float64
	genreBoosts             map[string]float64
	artistPenalties         map[string]float64
	seedPenalties           map[uuid.UUID]float64
	recSeeds                map[uuid.UUID][]uuid.UUID
	trackSeeds              map[uuid.UUID][]uuid.UUID
	seeds                   []uuid.UUID
}

// SessionStore keeps Stage 4 live wave contexts in memory with a TTL.
type SessionStore struct {
	mu       sync.Mutex
	ttl      time.Duration
	now      func() time.Time
	sessions map[string]*sessionContext
	recIndex map[uuid.UUID]string
}

// NewSessionStore creates an in-memory session store. Zero ttl selects 12 hours.
func NewSessionStore(ttl time.Duration) *SessionStore {
	if ttl <= 0 {
		ttl = DefaultSessionTTL
	}
	return &SessionStore{
		ttl:      ttl,
		now:      time.Now,
		sessions: make(map[string]*sessionContext),
		recIndex: make(map[uuid.UUID]string),
	}
}

func (s *SessionStore) SetClock(clock func() time.Time) {
	if s == nil || clock == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now = clock
}

func sessionKey(userID uuid.UUID, sessionID string) string {
	return userID.String() + "\x00" + strings.TrimSpace(sessionID)
}

// GetOrCreate returns the canonical key and refreshes the session TTL.
func (s *SessionStore) GetOrCreate(userID uuid.UUID, sessionID string) string {
	if s == nil || userID == uuid.Nil {
		return ""
	}
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clockLocked()
	s.cleanupLocked(now)
	key := sessionKey(userID, sessionID)
	ctx := s.sessions[key]
	if ctx == nil {
		ctx = newSessionContext(userID, sessionID, now, s.ttl)
		s.sessions[key] = ctx
	}
	ctx.expiresAt = now.Add(s.ttl)
	return key
}

// Snapshot returns a copy of the session state.
func (s *SessionStore) Snapshot(userID uuid.UUID, sessionID string) SessionSnapshot {
	if s == nil {
		return emptySessionSnapshot(sessionID)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clockLocked()
	s.cleanupLocked(now)
	ctx := s.sessions[sessionKey(userID, sessionID)]
	if ctx == nil {
		return emptySessionSnapshot(sessionID)
	}
	ctx.expiresAt = now.Add(s.ttl)
	return snapshotLocked(ctx)
}

func emptySessionSnapshot(sessionID string) SessionSnapshot {
	return SessionSnapshot{
		SessionID:       sessionID,
		ServedKeys:      make(map[string]struct{}),
		GenrePenalties:  make(map[string]float64),
		GenreBoosts:     make(map[string]float64),
		ArtistPenalties: make(map[string]float64),
		SeedPenalties:   make(map[uuid.UUID]float64),
		Seeds:           make([]uuid.UUID, 0),
	}
}

func snapshotLocked(ctx *sessionContext) SessionSnapshot {
	out := emptySessionSnapshot(ctx.sessionID)
	for key := range ctx.servedKeys {
		out.ServedKeys[key] = struct{}{}
	}
	for genre, value := range ctx.genrePenalties {
		out.GenrePenalties[genre] = value
	}
	for genre, value := range ctx.genreBoosts {
		out.GenreBoosts[genre] = value
	}
	for artist, value := range ctx.artistPenalties {
		out.ArtistPenalties[artist] = value
	}
	for seedID, value := range ctx.seedPenalties {
		out.SeedPenalties[seedID] = value
	}
	out.Seeds = append(out.Seeds, ctx.seeds...)
	return out
}

func newSessionContext(userID uuid.UUID, sessionID string, now time.Time, ttl time.Duration) *sessionContext {
	return &sessionContext{
		userID:          userID,
		sessionID:       sessionID,
		expiresAt:       now.Add(ttl),
		servedKeys:      make(map[string]struct{}),
		lastSkipGenres:  make(map[string]struct{}),
		genrePenalties:  make(map[string]float64),
		genreBoosts:     make(map[string]float64),
		artistPenalties: make(map[string]float64),
		seedPenalties:   make(map[uuid.UUID]float64),
		recSeeds:        make(map[uuid.UUID][]uuid.UUID),
		trackSeeds:      make(map[uuid.UUID][]uuid.UUID),
		seeds:           make([]uuid.UUID, 0, Stage4SessionSeedLimit),
	}
}

// AddServed records the keys and recommendation ids returned in a wave batch.
func (s *SessionStore) AddServed(
	userID uuid.UUID,
	sessionID string,
	keys []string,
	recommendationIDs []uuid.UUID,
) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clockLocked()
	s.cleanupLocked(now)
	key := sessionKey(userID, sessionID)
	ctx := s.sessions[key]
	if ctx == nil {
		return
	}
	ctx.expiresAt = now.Add(s.ttl)
	for _, item := range keys {
		if strings.TrimSpace(item) != "" {
			ctx.servedKeys[item] = struct{}{}
		}
	}
	for _, recommendationID := range recommendationIDs {
		if recommendationID != uuid.Nil {
			s.recIndex[recommendationID] = key
		}
	}
}

// AddServedSeeds records which seed tracks produced each served recommendation
// so a later skip can penalize the corresponding seed cluster.
func (s *SessionStore) AddServedSeeds(
	userID uuid.UUID,
	sessionID string,
	seedsByRecommendation map[uuid.UUID][]uuid.UUID,
	seedsByTrack map[uuid.UUID][]uuid.UUID,
) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clockLocked()
	s.cleanupLocked(now)
	ctx := s.sessions[sessionKey(userID, sessionID)]
	if ctx == nil {
		return
	}
	ctx.expiresAt = now.Add(s.ttl)
	for recommendationID, seeds := range seedsByRecommendation {
		if recommendationID == uuid.Nil || len(seeds) == 0 {
			continue
		}
		ctx.recSeeds[recommendationID] = mergeSeedIDs(ctx.recSeeds[recommendationID], seeds...)
	}
	for trackID, seeds := range seedsByTrack {
		if trackID == uuid.Nil || len(seeds) == 0 {
			continue
		}
		ctx.trackSeeds[trackID] = mergeSeedIDs(ctx.trackSeeds[trackID], seeds...)
	}
}

// RecordEvents applies batch telemetry to the matching live session(s).
func (s *SessionStore) RecordEvents(
	userID uuid.UUID,
	sessionID string,
	events []domain.ListeningEventInput,
	tracksByID map[uuid.UUID]TrackRecord,
) {
	if s == nil || userID == uuid.Nil || len(events) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clockLocked()
	s.cleanupLocked(now)

	fallbackKey := ""
	if strings.TrimSpace(sessionID) != "" {
		fallbackKey = sessionKey(userID, sessionID)
	}
	for _, event := range events {
		key := fallbackKey
		if key == "" || s.sessions[key] == nil {
			key = ""
			if event.RecommendationID != nil {
				candidate := s.recIndex[*event.RecommendationID]
				if ctx := s.sessions[candidate]; ctx != nil && ctx.userID == userID {
					key = candidate
				}
			}
		}
		ctx := s.sessions[key]
		if ctx == nil {
			if fallbackKey != "" && strings.TrimSpace(sessionID) != "" {
				ctx = newSessionContext(userID, strings.TrimSpace(sessionID), now, s.ttl)
				s.sessions[fallbackKey] = ctx
				key = fallbackKey
			}
		}
		if ctx == nil {
			continue
		}
		ctx.expiresAt = now.Add(s.ttl)
		track, hasTrack := tracksByID[event.TrackID]
		applySessionEvent(ctx, event, track, hasTrack)
	}
}

// RecordReaction applies a live like boost using recommendation attribution.
func (s *SessionStore) RecordReaction(
	userID, trackID uuid.UUID,
	recommendationID *uuid.UUID,
	reaction domain.Reaction,
	track TrackRecord,
	hasTrack bool,
) {
	if s == nil || userID == uuid.Nil || reaction != domain.ReactionLike {
		return
	}
	if recommendationID == nil || *recommendationID == uuid.Nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clockLocked()
	s.cleanupLocked(now)
	key := s.recIndex[*recommendationID]
	ctx := s.sessions[key]
	if ctx == nil || ctx.userID != userID {
		return
	}
	ctx.expiresAt = now.Add(s.ttl)
	event := domain.ListeningEventInput{
		TrackID:    trackID,
		EventType:  domain.EventLike,
		OccurredAt: now,
	}
	applySessionEvent(ctx, event, track, hasTrack)
}

func applySessionEvent(
	ctx *sessionContext,
	event domain.ListeningEventInput,
	track TrackRecord,
	hasTrack bool,
) {
	eventType := domain.NormalizeEventType(event.EventType)
	genres := make([]string, 0)
	if hasTrack {
		genres = trackGenreKeys(track)
	}

	switch eventType {
	case domain.EventSkip:
		if hasTrack {
			applySessionArtistPenalty(ctx, track)
		}
		skipSeeds := sessionEventSeedIDs(ctx, event)
		applySeedPenalty(ctx, skipSeeds, Stage4SeedPenaltyMultiplier)
		if len(genres) == 0 {
			ctx.lastSkipGenres = make(map[string]struct{})
			ctx.consecutiveGenreSkips = 0
			ctx.consecutiveNoGenreSkips++
			if ctx.consecutiveNoGenreSkips >= Stage4SkipPenaltyThreshold {
				cluster := mergeSeedIDs(append([]uuid.UUID(nil), ctx.lastSkipSeedIDs...), skipSeeds...)
				applySeedPenalty(ctx, cluster, Stage4StrongSeedPenaltyMultiplier)
			}
			ctx.lastSkipSeedIDs = skipSeeds
			return
		}
		ctx.consecutiveNoGenreSkips = 0
		current := make(map[string]struct{}, len(genres))
		for _, genre := range genres {
			current[genre] = struct{}{}
		}
		shared := make([]string, 0)
		for genre := range current {
			if _, ok := ctx.lastSkipGenres[genre]; ok {
				shared = append(shared, genre)
			}
		}
		if len(shared) == 0 {
			ctx.lastSkipGenres = current
			ctx.consecutiveGenreSkips = 1
			ctx.lastSkipSeedIDs = skipSeeds
			return
		}
		ctx.lastSkipGenres = current
		ctx.consecutiveGenreSkips++
		if ctx.consecutiveGenreSkips >= Stage4SkipPenaltyThreshold {
			for _, genre := range shared {
				ctx.genrePenalties[genre] = Stage4GenrePenaltyMultiplier
			}
		}
		ctx.lastSkipSeedIDs = skipSeeds
	case domain.EventLike,
		domain.EventAddToPlaylist,
		domain.EventPlayComplete,
		domain.EventRepeat:
		ctx.lastSkipGenres = make(map[string]struct{})
		ctx.consecutiveGenreSkips = 0
		ctx.consecutiveNoGenreSkips = 0
		ctx.lastSkipSeedIDs = nil
		for _, genre := range genres {
			boost := ctx.genreBoosts[genre]
			if boost <= 0 {
				boost = 1
			}
			boost *= Stage4GenreBoostMultiplier
			if boost > Stage4MaxGenreBoost {
				boost = Stage4MaxGenreBoost
			}
			ctx.genreBoosts[genre] = boost
		}
		if event.TrackID != uuid.Nil {
			ctx.seeds = appendUniqueSeed(ctx.seeds, event.TrackID)
		}
	case domain.EventSoftSkip:
		ctx.lastSkipGenres = make(map[string]struct{})
		ctx.consecutiveGenreSkips = 0
		ctx.consecutiveNoGenreSkips = 0
		ctx.lastSkipSeedIDs = nil
	case domain.EventDislike:
		ctx.lastSkipGenres = make(map[string]struct{})
		ctx.consecutiveGenreSkips = 0
		ctx.consecutiveNoGenreSkips = 0
		ctx.lastSkipSeedIDs = nil
		ctx.seeds = removeSeed(ctx.seeds, event.TrackID)
	}
}

func applySessionArtistPenalty(ctx *sessionContext, track TrackRecord) {
	keys := []string{
		trackArtistKey(track),
		domain.NormalizeArtist(track.Artist),
	}
	for _, key := range keys {
		if key == "" {
			continue
		}
		ctx.artistPenalties[key] = Stage4ArtistPenaltyMultiplier
	}
}

func sessionEventSeedIDs(ctx *sessionContext, event domain.ListeningEventInput) []uuid.UUID {
	seeds := make([]uuid.UUID, 0)
	if event.RecommendationID != nil {
		seeds = mergeSeedIDs(seeds, ctx.recSeeds[*event.RecommendationID]...)
	}
	if event.TrackID != uuid.Nil {
		seeds = mergeSeedIDs(seeds, ctx.trackSeeds[event.TrackID]...)
	}
	return seeds
}

func applySeedPenalty(ctx *sessionContext, seeds []uuid.UUID, multiplier float64) {
	if multiplier <= 0 || multiplier > 1 {
		return
	}
	for _, seedID := range seeds {
		if seedID == uuid.Nil {
			continue
		}
		existing := ctx.seedPenalties[seedID]
		if existing <= 0 || multiplier < existing {
			ctx.seedPenalties[seedID] = multiplier
		}
	}
}

func appendUniqueSeed(seeds []uuid.UUID, trackID uuid.UUID) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(seeds)+1)
	for _, id := range seeds {
		if id != trackID && id != uuid.Nil {
			out = append(out, id)
		}
	}
	out = append(out, trackID)
	if len(out) > Stage4SessionSeedLimit {
		out = out[len(out)-Stage4SessionSeedLimit:]
	}
	return out
}

func removeSeed(seeds []uuid.UUID, trackID uuid.UUID) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(seeds))
	for _, id := range seeds {
		if id != trackID {
			out = append(out, id)
		}
	}
	return out
}

func (s *SessionStore) clockLocked() time.Time {
	now := time.Now().UTC()
	if s.now != nil {
		now = s.now().UTC()
	}
	return now
}

func (s *SessionStore) cleanupLocked(now time.Time) {
	for key, ctx := range s.sessions {
		if !ctx.expiresAt.IsZero() && !now.Before(ctx.expiresAt) {
			delete(s.sessions, key)
		}
	}
	for recommendationID, key := range s.recIndex {
		if s.sessions[key] == nil {
			delete(s.recIndex, recommendationID)
		}
	}
}

// SessionCount returns the number of live sessions.
func (s *SessionStore) SessionCount() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cleanupLocked(s.clockLocked())
	return len(s.sessions)
}

// LiveGenres returns sorted genre keys currently present in boosts/penalties.
func (s *SessionStore) LiveGenres(userID uuid.UUID, sessionID string) []string {
	snapshot := s.Snapshot(userID, sessionID)
	seen := make(map[string]struct{})
	for genre := range snapshot.GenreBoosts {
		seen[genre] = struct{}{}
	}
	for genre := range snapshot.GenrePenalties {
		seen[genre] = struct{}{}
	}
	out := make([]string, 0, len(seen))
	for genre := range seen {
		out = append(out, genre)
	}
	sort.Strings(out)
	return out
}
