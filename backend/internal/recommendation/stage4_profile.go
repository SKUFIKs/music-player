package recommendation

import (
	"math"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

const (
	Stage4DefaultDecayLambda       = 0.02
	Stage4DefaultHorizonDays       = 90.0
	Stage4DefaultRecentSeedLimit   = 10
	Stage4DefaultProfileTopN       = 20
	Stage4DefaultCompleteWeight    = 1.0
	Stage4DefaultRepeatWeight      = 1.5
	Stage4DefaultLikeWeight        = 3.0
	Stage4DefaultAddPlaylistWeight = 3.0
	Stage4DefaultSkipWeight        = -1.5
	Stage4DefaultSoftSkipWeight    = -0.8
	Stage4DefaultDislikeWeight     = -5.0
)

// Stage4ProfileConfig contains configurable time-decay and event weights.
type Stage4ProfileConfig struct {
	DecayLambda       float64
	HorizonDays       float64
	CompleteWeight    float64
	RepeatWeight      float64
	LikeWeight        float64
	AddPlaylistWeight float64
	SkipWeight        float64
	SoftSkipWeight    float64
	DislikeWeight     float64
	RecentSeedLimit   int
	ProfileTopN       int
}

// DefaultStage4ProfileConfig returns the plan defaults (lambda=0.02 and
// weights 3.0/1.5/1.0/-1.5/-5.0).
func DefaultStage4ProfileConfig() Stage4ProfileConfig {
	return Stage4ProfileConfig{
		DecayLambda:       Stage4DefaultDecayLambda,
		HorizonDays:       Stage4DefaultHorizonDays,
		CompleteWeight:    Stage4DefaultCompleteWeight,
		RepeatWeight:      Stage4DefaultRepeatWeight,
		LikeWeight:        Stage4DefaultLikeWeight,
		AddPlaylistWeight: Stage4DefaultAddPlaylistWeight,
		SkipWeight:        Stage4DefaultSkipWeight,
		SoftSkipWeight:    Stage4DefaultSoftSkipWeight,
		DislikeWeight:     Stage4DefaultDislikeWeight,
		RecentSeedLimit:   Stage4DefaultRecentSeedLimit,
		ProfileTopN:       Stage4DefaultProfileTopN,
	}
}

func (cfg Stage4ProfileConfig) withDefaults() Stage4ProfileConfig {
	defaults := DefaultStage4ProfileConfig()
	if cfg.DecayLambda <= 0 || math.IsNaN(cfg.DecayLambda) || math.IsInf(cfg.DecayLambda, 0) {
		cfg.DecayLambda = defaults.DecayLambda
	}
	if cfg.HorizonDays <= 0 || math.IsNaN(cfg.HorizonDays) || math.IsInf(cfg.HorizonDays, 0) {
		cfg.HorizonDays = defaults.HorizonDays
	}
	if cfg.CompleteWeight == 0 {
		cfg.CompleteWeight = defaults.CompleteWeight
	}
	if cfg.RepeatWeight == 0 {
		cfg.RepeatWeight = defaults.RepeatWeight
	}
	if cfg.LikeWeight == 0 {
		cfg.LikeWeight = defaults.LikeWeight
	}
	if cfg.AddPlaylistWeight == 0 {
		cfg.AddPlaylistWeight = defaults.AddPlaylistWeight
	}
	if cfg.SkipWeight == 0 {
		cfg.SkipWeight = defaults.SkipWeight
	}
	if cfg.SoftSkipWeight == 0 {
		cfg.SoftSkipWeight = defaults.SoftSkipWeight
	}
	if cfg.DislikeWeight == 0 {
		cfg.DislikeWeight = defaults.DislikeWeight
	}
	if cfg.RecentSeedLimit <= 0 {
		cfg.RecentSeedLimit = defaults.RecentSeedLimit
	}
	if cfg.ProfileTopN <= 0 {
		cfg.ProfileTopN = defaults.ProfileTopN
	}
	return cfg
}

// Stage4TasteProfile is the decayed profile consumed by CandidateGenerator and
// TrackRanker. It intentionally keeps both score maps and the compact JSON
// shape persisted in user_profiles.
type Stage4TasteProfile struct {
	TrackScores          map[uuid.UUID]float64
	ArtistScores         map[string]float64
	GenreScores          map[string]float64
	LikedTrackIDs        map[uuid.UUID]struct{}
	DislikedTrackIDs     map[uuid.UUID]struct{}
	DislikedArtistKeys   map[string]struct{}
	DislikedSongKeys     map[string]struct{}
	DislikedExternalIDs  map[string]struct{}
	ListenedTrackIDs     map[uuid.UUID]struct{}
	RecentPlayedTrackIDs map[uuid.UUID]struct{}
	FavoriteTrackIDs     map[uuid.UUID]struct{}
	RecentSeeds          []uuid.UUID
	TopGenres            map[string]float64
	TopArtists           map[string]float64
	PositiveEventCount   int
	Now                  time.Time
}

// Stage4DecayedWeight applies baseWeight * exp(-lambda * days) with negative
// age clamped to zero.
func Stage4DecayedWeight(baseWeight, days, lambda float64) float64 {
	if days < 0 || math.IsNaN(days) {
		days = 0
	}
	if lambda < 0 || math.IsNaN(lambda) || math.IsInf(lambda, 0) {
		lambda = Stage4DefaultDecayLambda
	}
	return baseWeight * math.Exp(-lambda*days)
}

// BuildStage4TasteProfile computes the Stage 4 taste profile from the dataset.
func BuildStage4TasteProfile(
	data Dataset,
	userID uuid.UUID,
	now time.Time,
	cfg Stage4ProfileConfig,
) Stage4TasteProfile {
	cfg = cfg.withDefaults()
	if now.IsZero() {
		now = data.Now
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	now = now.UTC()

	profile := Stage4TasteProfile{
		TrackScores:          make(map[uuid.UUID]float64),
		ArtistScores:         make(map[string]float64),
		GenreScores:          make(map[string]float64),
		LikedTrackIDs:        make(map[uuid.UUID]struct{}),
		DislikedTrackIDs:     make(map[uuid.UUID]struct{}),
		DislikedArtistKeys:   make(map[string]struct{}),
		DislikedSongKeys:     make(map[string]struct{}),
		DislikedExternalIDs:  make(map[string]struct{}),
		ListenedTrackIDs:     make(map[uuid.UUID]struct{}),
		RecentPlayedTrackIDs: make(map[uuid.UUID]struct{}),
		FavoriteTrackIDs:     make(map[uuid.UUID]struct{}),
		RecentSeeds:          make([]uuid.UUID, 0, cfg.RecentSeedLimit),
		TopGenres:            make(map[string]float64),
		TopArtists:           make(map[string]float64),
		Now:                  now,
	}

	tracksByID := make(map[uuid.UUID]TrackRecord, len(data.Tracks))
	for _, track := range data.Tracks {
		tracksByID[track.ID] = track
	}

	recentCutoff := now.Add(-domain.RecoRecentPlayedHours * time.Hour)
	reactionByTrack := make(map[uuid.UUID]domain.Reaction)
	for _, reaction := range data.Reactions {
		if reaction.UserID != userID {
			continue
		}
		reactionByTrack[reaction.TrackID] = reaction.Reaction
	}

	// Reactions are the canonical current like/dislike state. Historical
	// listening events of the same type are counted only when no reaction row
	// exists, so the client and Stage 4 clients cannot double count.
	for _, reaction := range data.Reactions {
		if reaction.UserID != userID {
			continue
		}
		switch reaction.Reaction {
		case domain.ReactionLike:
			profile.LikedTrackIDs[reaction.TrackID] = struct{}{}
			profile.addWeightedTrack(
				reaction.TrackID,
				reaction.UpdatedAt,
				cfg.LikeWeight,
				now,
				cfg,
				true,
			)
		case domain.ReactionDislike:
			profile.DislikedTrackIDs[reaction.TrackID] = struct{}{}
			profile.addWeightedTrack(
				reaction.TrackID,
				reaction.UpdatedAt,
				cfg.DislikeWeight,
				now,
				cfg,
				false,
			)
		}
	}

	lastPositiveAt := make(map[uuid.UUID]time.Time)
	for _, reaction := range data.Reactions {
		if reaction.UserID == userID && reaction.Reaction == domain.ReactionLike {
			lastPositiveAt[reaction.TrackID] = reaction.UpdatedAt
		}
	}

	for _, event := range data.Events {
		if event.UserID != userID {
			continue
		}
		profile.ListenedTrackIDs[event.TrackID] = struct{}{}
		if inTimeWindow(now, recentCutoff, event.OccurredAt) {
			profile.RecentPlayedTrackIDs[event.TrackID] = struct{}{}
		}

		eventType := domain.NormalizeEventType(event.EventType)
		if eventType == domain.EventLike && reactionByTrack[event.TrackID] == domain.ReactionLike {
			continue
		}
		if eventType == domain.EventDislike && reactionByTrack[event.TrackID] == domain.ReactionDislike {
			continue
		}

		weight, positive, ok := stage4EventWeight(eventType, cfg)
		if !ok {
			continue
		}
		profile.addWeightedTrack(event.TrackID, event.OccurredAt, weight, now, cfg, positive)
		if positive && (lastPositiveAt[event.TrackID].IsZero() || event.OccurredAt.After(lastPositiveAt[event.TrackID])) {
			lastPositiveAt[event.TrackID] = event.OccurredAt
		}
		if eventType == domain.EventDislike {
			profile.DislikedTrackIDs[event.TrackID] = struct{}{}
		}
	}

	// Explicit hard-dislike rows may exist even when the reaction was removed.
	for _, dislike := range data.UserDislikes {
		if dislike.UserID != userID {
			continue
		}
		if dislike.TrackID != nil && *dislike.TrackID != uuid.Nil {
			profile.DislikedTrackIDs[*dislike.TrackID] = struct{}{}
		}
		if key := normalizeArtistKey(dislike.ArtistID); key != "" {
			profile.DislikedArtistKeys[key] = struct{}{}
		}
		if key := strings.TrimSpace(dislike.SongKey); key != "" {
			profile.DislikedSongKeys[key] = struct{}{}
		}
		if externalID := strings.TrimSpace(dislike.ExternalID); externalID != "" {
			profile.DislikedExternalIDs[externalID] = struct{}{}
		}
	}
	for trackID := range profile.DislikedTrackIDs {
		track, ok := tracksByID[trackID]
		if !ok {
			continue
		}
		profile.DislikedSongKeys[NormalizeSongKey(track.Artist, track.Title)] = struct{}{}
		for _, source := range track.Sources {
			if externalID := strings.TrimSpace(source.ExternalID); externalID != "" {
				profile.DislikedExternalIDs[externalID] = struct{}{}
			}
		}
	}
	if userID == data.UserID {
		for trackID := range data.ListenedTrackIDs {
			profile.ListenedTrackIDs[trackID] = struct{}{}
		}
	}

	for trackID, score := range profile.TrackScores {
		track, ok := tracksByID[trackID]
		if !ok {
			continue
		}
		if artistKey := trackArtistKey(track); artistKey != "" {
			profile.ArtistScores[artistKey] += score
		}
		for _, genre := range trackGenreKeys(track) {
			profile.GenreScores[genre] += score
		}
	}

	// Derive an artist ban when three distinct tracks by the same artist are
	// hard-disliked, even if the materialized user_dislikes artist row is not
	// present (for example after a data import).
	artistDislikeCounts := make(map[string]int)
	seenDislikedTracksByArtist := make(map[string]map[uuid.UUID]struct{})
	for trackID := range profile.DislikedTrackIDs {
		track, ok := tracksByID[trackID]
		if !ok {
			continue
		}
		artistKey := trackArtistKey(track)
		if artistKey == "" {
			continue
		}
		if seenDislikedTracksByArtist[artistKey] == nil {
			seenDislikedTracksByArtist[artistKey] = make(map[uuid.UUID]struct{})
		}
		seenDislikedTracksByArtist[artistKey][trackID] = struct{}{}
		artistDislikeCounts[artistKey] = len(seenDislikedTracksByArtist[artistKey])
	}
	for artistKey, count := range artistDislikeCounts {
		if count >= 3 {
			profile.DislikedArtistKeys[artistKey] = struct{}{}
		}
	}
	for _, track := range data.Tracks {
		artistKeys := []string{
			trackArtistKey(track),
			domain.NormalizeArtist(track.Artist),
		}
		banned := false
		for _, key := range artistKeys {
			if key == "" {
				continue
			}
			if _, ok := profile.DislikedArtistKeys[key]; ok {
				banned = true
				break
			}
		}
		if !banned {
			continue
		}
		for _, key := range artistKeys {
			if key != "" {
				profile.DislikedArtistKeys[key] = struct{}{}
			}
		}
	}

	for trackID, score := range profile.TrackScores {
		if score > 0 {
			if _, disliked := profile.DislikedTrackIDs[trackID]; !disliked {
				profile.FavoriteTrackIDs[trackID] = struct{}{}
			}
		}
	}
	for trackID := range profile.LikedTrackIDs {
		if _, disliked := profile.DislikedTrackIDs[trackID]; !disliked {
			profile.FavoriteTrackIDs[trackID] = struct{}{}
		}
	}
	for trackID := range profile.DislikedTrackIDs {
		delete(profile.FavoriteTrackIDs, trackID)
	}

	type seedCandidate struct {
		id    uuid.UUID
		last  time.Time
		score float64
	}
	seeds := make([]seedCandidate, 0, len(profile.FavoriteTrackIDs))
	for trackID := range profile.FavoriteTrackIDs {
		score := profile.TrackScores[trackID]
		if score <= 0 {
			if _, liked := profile.LikedTrackIDs[trackID]; !liked {
				continue
			}
			score = cfg.LikeWeight
		}
		seeds = append(seeds, seedCandidate{
			id:    trackID,
			last:  lastPositiveAt[trackID],
			score: score,
		})
	}
	sort.SliceStable(seeds, func(i, j int) bool {
		if !seeds[i].last.Equal(seeds[j].last) {
			return seeds[i].last.After(seeds[j].last)
		}
		if seeds[i].score != seeds[j].score {
			return seeds[i].score > seeds[j].score
		}
		return seeds[i].id.String() < seeds[j].id.String()
	})
	for _, seed := range seeds {
		if len(profile.RecentSeeds) >= cfg.RecentSeedLimit {
			break
		}
		profile.RecentSeeds = append(profile.RecentSeeds, seed.id)
	}

	profile.TopGenres = topPositiveWeights(profile.GenreScores, cfg.ProfileTopN)
	profile.TopArtists = topPositiveWeights(profile.ArtistScores, cfg.ProfileTopN)
	return profile
}

func (p *Stage4TasteProfile) addWeightedTrack(
	trackID uuid.UUID,
	at time.Time,
	baseWeight float64,
	now time.Time,
	cfg Stage4ProfileConfig,
	positive bool,
) {
	if at.IsZero() {
		return
	}
	age := now.Sub(at)
	if age < 0 {
		age = 0
	}
	days := age.Hours() / 24
	if days > cfg.HorizonDays {
		return
	}
	weight := Stage4DecayedWeight(baseWeight, days, cfg.DecayLambda)
	p.TrackScores[trackID] += weight
	if positive {
		p.PositiveEventCount++
	}
}

func stage4EventWeight(eventType domain.EventType, cfg Stage4ProfileConfig) (float64, bool, bool) {
	switch domain.NormalizeEventType(eventType) {
	case domain.EventPlayComplete:
		return cfg.CompleteWeight, true, true
	case domain.EventRepeat:
		return cfg.RepeatWeight, true, true
	case domain.EventLike:
		return cfg.LikeWeight, true, true
	case domain.EventAddToPlaylist:
		return cfg.AddPlaylistWeight, true, true
	case domain.EventSkip:
		return cfg.SkipWeight, false, true
	case domain.EventSoftSkip:
		return cfg.SoftSkipWeight, false, true
	case domain.EventDislike:
		return cfg.DislikeWeight, false, true
	default:
		return 0, false, false
	}
}

func topPositiveWeights(scores map[string]float64, limit int) map[string]float64 {
	type pair struct {
		key   string
		score float64
	}
	items := make([]pair, 0, len(scores))
	for key, score := range scores {
		if score > 0 && strings.TrimSpace(key) != "" {
			items = append(items, pair{key: key, score: score})
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].score != items[j].score {
			return items[i].score > items[j].score
		}
		return items[i].key < items[j].key
	})
	if limit > 0 && len(items) > limit {
		items = items[:limit]
	}
	out := make(map[string]float64, len(items))
	for _, item := range items {
		out[item.key] = item.score
	}
	return out
}

func trackArtistKey(track TrackRecord) string {
	if key := normalizeArtistKey(track.ArtistID); key != "" {
		return key
	}
	return domain.NormalizeArtist(track.Artist)
}

func normalizeArtistKey(value string) string {
	return domain.NormalizeArtist(strings.TrimSpace(value))
}

func trackGenreKeys(track TrackRecord) []string {
	seen := make(map[string]struct{}, len(track.Genres)+len(track.Tags))
	out := make([]string, 0, len(track.Genres)+len(track.Tags))
	appendGenres := func(values []string) {
		for _, raw := range values {
			key := strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(raw))), " ")
			if key == "" {
				continue
			}
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, key)
		}
	}
	appendGenres(track.Genres)
	appendGenres(track.Tags)
	return out
}
