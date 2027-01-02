package recommendation

import (
	"math"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

// TasteProfile is the decayed user profile used for ranking and filtering.
type TasteProfile struct {
	TrackScores          map[uuid.UUID]float64
	ArtistScores         map[string]float64
	LikedTrackIDs        map[uuid.UUID]struct{}
	DislikedTrackIDs     map[uuid.UUID]struct{}
	DislikedArtistKeys   map[string]struct{}
	DislikedSongKeys     map[string]struct{}
	DislikedExternalIDs  map[string]struct{}
	FavoriteTrackIDs     map[uuid.UUID]struct{}
	ListenedTrackIDs     map[uuid.UUID]struct{}
	RecentPlayedTrackIDs map[uuid.UUID]struct{}
	PenalizedArtists     map[string]struct{}
	PositiveEventCount   int
	Now                  time.Time
}

var (
	recoBucketOrder = []domain.RecoBucket{
		domain.RecoBucketGraphDiscovery,
		domain.RecoBucketFamiliar,
		domain.RecoBucketSocial,
		domain.RecoBucketExploration,
	}
	recoBucketWeights = [4]int{4, 3, 2, 1}
)

const recoTopArtistSetLimit = 10

// BucketQuota describes how many items a bucket should receive for a limit.
type BucketQuota struct {
	Bucket domain.RecoBucket
	Limit  int
}

// EventWeight returns the recommendation weight for an event or reaction.
func EventWeight(eventType domain.EventType) float64 {
	switch eventType {
	case domain.EventLike:
		return 5
	case domain.EventAddToPlaylist:
		return 5
	case domain.EventRepeat:
		return 3
	case domain.EventPlayComplete:
		return 2
	case domain.EventSkip:
		return -2.5
	case domain.EventSoftSkip:
		return -0.8
	case domain.EventDislike:
		return -10
	default:
		return 0
	}
}

// DecayedScore applies exp(-0.03 * daysAgo) to weight.
func DecayedScore(weight, daysAgo float64) float64 {
	return decayedScore(weight, daysAgo, domain.RecoDecayLambda)
}

func decayedScore(weight, daysAgo, lambda float64) float64 {
	if daysAgo < 0 {
		daysAgo = 0
	}
	return weight * math.Exp(-lambda*daysAgo)
}

// BuildTasteProfile computes the current user's decayed profile from the
// dataset. Likes and dislikes come only from reactions; their synthetic
// listening events are deliberately ignored to avoid double counting.
func BuildTasteProfile(data Dataset) TasteProfile {
	return BuildTasteProfileWithSettings(data, domain.DefaultRecommendationSettings())
}

// BuildTasteProfileWithSettings computes the profile using runtime settings.
func BuildTasteProfileWithSettings(
	data Dataset,
	settings domain.RecommendationSettings,
) TasteProfile {
	settings = effectiveRecoSettings(settings)
	now := data.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	return buildTasteProfileWithSettings(data, data.UserID, now, settings)
}

func buildTasteProfile(data Dataset, userID uuid.UUID, now time.Time) TasteProfile {
	return buildTasteProfileWithSettings(
		data,
		userID,
		now,
		domain.DefaultRecommendationSettings(),
	)
}

func buildTasteProfileWithSettings(
	data Dataset,
	userID uuid.UUID,
	now time.Time,
	settings domain.RecommendationSettings,
) TasteProfile {
	settings = effectiveRecoSettings(settings)
	profile := TasteProfile{
		TrackScores:          make(map[uuid.UUID]float64),
		ArtistScores:         make(map[string]float64),
		LikedTrackIDs:        make(map[uuid.UUID]struct{}),
		DislikedTrackIDs:     make(map[uuid.UUID]struct{}),
		DislikedArtistKeys:   make(map[string]struct{}),
		DislikedSongKeys:     make(map[string]struct{}),
		DislikedExternalIDs:  make(map[string]struct{}),
		FavoriteTrackIDs:     make(map[uuid.UUID]struct{}),
		ListenedTrackIDs:     make(map[uuid.UUID]struct{}),
		RecentPlayedTrackIDs: make(map[uuid.UUID]struct{}),
		PenalizedArtists:     make(map[string]struct{}),
		Now:                  now,
	}

	tracksByID := make(map[uuid.UUID]TrackRecord, len(data.Tracks))
	for _, track := range data.Tracks {
		tracksByID[track.ID] = track
	}

	recentCutoff := now.Add(-time.Duration(settings.RecentPlayedHours) * time.Hour)
	skipCutoff := now.Add(-time.Duration(settings.SkipWindowMinutes) * time.Minute)
	windows := make([]EventRecord, 0)
	for _, event := range data.Events {
		if event.UserID != userID {
			continue
		}
		profile.ListenedTrackIDs[event.TrackID] = struct{}{}
		if inTimeWindow(now, recentCutoff, event.OccurredAt) {
			profile.RecentPlayedTrackIDs[event.TrackID] = struct{}{}
		}
		if isPlaybackEvent(event.EventType) &&
			inTimeWindow(now, skipCutoff, event.OccurredAt) {
			windows = append(windows, event)
		}
	}
	if userID == data.UserID {
		for trackID := range data.ListenedTrackIDs {
			profile.ListenedTrackIDs[trackID] = struct{}{}
		}
	}

	for _, reaction := range data.Reactions {
		if reaction.UserID != userID {
			continue
		}
		switch reaction.Reaction {
		case domain.ReactionLike:
			profile.LikedTrackIDs[reaction.TrackID] = struct{}{}
		case domain.ReactionDislike:
			profile.DislikedTrackIDs[reaction.TrackID] = struct{}{}
		}
		if reaction.Reaction != domain.ReactionLike && reaction.Reaction != domain.ReactionDislike {
			continue
		}
		daysAgo, withinHorizon := profileAgeDaysWithHorizon(
			now,
			reaction.UpdatedAt,
			settings.ProfileHorizonDays,
		)
		if !withinHorizon {
			continue
		}
		weight := EventWeight(eventTypeForReaction(reaction.Reaction))
		profile.TrackScores[reaction.TrackID] += decayedScore(weight, daysAgo, settings.DecayLambda)
		if reaction.Reaction == domain.ReactionLike {
			profile.PositiveEventCount++
		}
	}

	// Stage 4 hard dislikes are stored separately so they survive when the
	// current reaction row is removed and can include whole artists.
	for _, dislike := range data.UserDislikes {
		if dislike.UserID != userID {
			continue
		}
		if dislike.TrackID != nil && *dislike.TrackID != uuid.Nil {
			profile.DislikedTrackIDs[*dislike.TrackID] = struct{}{}
		}
		if key := domain.NormalizeArtist(dislike.ArtistID); key != "" {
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
	for _, track := range data.Tracks {
		artistKeys := []string{
			domain.NormalizeArtist(track.ArtistID),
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

	for _, event := range data.Events {
		if event.UserID != userID {
			continue
		}
		switch event.EventType {
		case domain.EventRepeat, domain.EventPlayComplete, domain.EventSkip, domain.EventSoftSkip:
		default:
			// like/dislike are represented by user_track_reactions.
			continue
		}
		daysAgo, withinHorizon := profileAgeDaysWithHorizon(
			now,
			event.OccurredAt,
			settings.ProfileHorizonDays,
		)
		if !withinHorizon {
			continue
		}
		profile.TrackScores[event.TrackID] += decayedScore(
			EventWeight(event.EventType),
			daysAgo,
			settings.DecayLambda,
		)
		if event.EventType == domain.EventRepeat || event.EventType == domain.EventPlayComplete {
			profile.PositiveEventCount++
		}
	}

	for trackID, score := range profile.TrackScores {
		track, ok := tracksByID[trackID]
		if !ok {
			continue
		}
		artistKey := domain.NormalizeArtist(track.Artist)
		if artistKey == "" {
			continue
		}
		profile.ArtistScores[artistKey] += score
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

	markSessionPenalty(profile.PenalizedArtists, windows, tracksByID)
	return profile
}

func markSessionPenalty(
	penalized map[string]struct{},
	windowEvents []EventRecord,
	tracksByID map[uuid.UUID]TrackRecord,
) {
	if len(windowEvents) < 2 {
		return
	}
	sort.SliceStable(windowEvents, func(i, j int) bool {
		return windowEvents[i].OccurredAt.Before(windowEvents[j].OccurredAt)
	})

	penalizeRun := func(run []EventRecord) {
		if len(run) < 2 {
			return
		}
		for _, event := range run {
			track, ok := tracksByID[event.TrackID]
			if !ok {
				continue
			}
			if artistKey := domain.NormalizeArtist(track.Artist); artistKey != "" {
				penalized[artistKey] = struct{}{}
			}
		}
	}

	run := make([]EventRecord, 0, len(windowEvents))
	for _, event := range windowEvents {
		if event.EventType == domain.EventSkip {
			run = append(run, event)
			continue
		}
		penalizeRun(run)
		run = run[:0]
	}
	penalizeRun(run)
}

func eventTypeForReaction(reaction domain.Reaction) domain.EventType {
	if reaction == domain.ReactionDislike {
		return domain.EventDislike
	}
	return domain.EventLike
}

func isPlaybackEvent(eventType domain.EventType) bool {
	switch eventType {
	case domain.EventSkip, domain.EventPlayComplete, domain.EventRepeat:
		return true
	default:
		return false
	}
}

func profileAgeDays(now, at time.Time) (float64, bool) {
	return profileAgeDaysWithHorizon(now, at, domain.RecoProfileHorizonDays)
}

func profileAgeDaysWithHorizon(now, at time.Time, horizonDays int) (float64, bool) {
	if at.IsZero() {
		return 0, false
	}
	age := now.Sub(at)
	if age < 0 {
		age = 0
	}
	days := age.Hours() / 24
	return days, days <= float64(horizonDays)
}

func inTimeWindow(now, cutoff, at time.Time) bool {
	return !at.IsZero() && !at.Before(cutoff) && !at.After(now)
}

// TopArtists returns up to limit positive-score artists, highest first.
func TopArtists(profile TasteProfile, limit int) []string {
	if limit <= 0 {
		return nil
	}
	type scored struct {
		name  string
		score float64
	}
	artists := make([]scored, 0, len(profile.ArtistScores))
	for name, score := range profile.ArtistScores {
		if score > 0 && name != "" {
			artists = append(artists, scored{name: name, score: score})
		}
	}
	sort.SliceStable(artists, func(i, j int) bool {
		if artists[i].score != artists[j].score {
			return artists[i].score > artists[j].score
		}
		return artists[i].name < artists[j].name
	})
	if len(artists) > limit {
		artists = artists[:limit]
	}
	out := make([]string, len(artists))
	for i, artist := range artists {
		out[i] = artist.name
	}
	return out
}

// JaccardSimilarity returns |a ∩ b| / |a ∪ b|, or 0 for two empty sets.
func JaccardSimilarity(a, b map[string]struct{}) float64 {
	if len(a) == 0 && len(b) == 0 {
		return 0
	}
	intersection := 0
	for value := range a {
		if _, ok := b[value]; ok {
			intersection++
		}
	}
	union := len(a) + len(b) - intersection
	if union == 0 {
		return 0
	}
	return float64(intersection) / float64(union)
}

// SocialSimilarity averages like-set and top-artist Jaccard similarities.
func SocialSimilarity(current, other TasteProfile) float64 {
	currentLikes := make(map[string]struct{}, len(current.LikedTrackIDs))
	for id := range current.LikedTrackIDs {
		currentLikes[id.String()] = struct{}{}
	}
	otherLikes := make(map[string]struct{}, len(other.LikedTrackIDs))
	for id := range other.LikedTrackIDs {
		otherLikes[id.String()] = struct{}{}
	}

	currentArtists := make(map[string]struct{})
	for _, artist := range TopArtists(current, recoTopArtistSetLimit) {
		currentArtists[artist] = struct{}{}
	}
	otherArtists := make(map[string]struct{})
	for _, artist := range TopArtists(other, recoTopArtistSetLimit) {
		otherArtists[artist] = struct{}{}
	}

	likeJaccard := JaccardSimilarity(currentLikes, otherLikes)
	artistJaccard := JaccardSimilarity(currentArtists, otherArtists)
	return (likeJaccard + artistJaccard) / 2
}

// QuotasForLimit returns deterministic proportional bucket quotas. For
// limit=20 it returns 8/6/4/2.
func QuotasForLimit(limit int) []BucketQuota {
	return quotasForLimitWithSettings(limit, domain.DefaultRecommendationSettings())
}

func quotasForLimitWithSettings(
	limit int,
	settings domain.RecommendationSettings,
) []BucketQuota {
	settings = effectiveRecoSettings(settings)
	if limit <= 0 {
		return []BucketQuota{
			{Bucket: domain.RecoBucketGraphDiscovery},
			{Bucket: domain.RecoBucketFamiliar},
			{Bucket: domain.RecoBucketSocial},
			{Bucket: domain.RecoBucketExploration},
		}
	}

	weights := [4]int{
		settings.GraphDiscoveryWeight,
		settings.FamiliarWeight,
		settings.SocialWeight,
		settings.ExplorationWeight,
	}
	denominator := weights[0] + weights[1] + weights[2] + weights[3]
	if denominator <= 0 {
		weights = recoBucketWeights
		denominator = 10
	}
	quotas := make([]BucketQuota, len(recoBucketOrder))
	remainders := make([]int, len(recoBucketOrder))
	assigned := 0
	for i, bucket := range recoBucketOrder {
		numerator := limit * weights[i]
		quotas[i] = BucketQuota{Bucket: bucket, Limit: numerator / denominator}
		remainders[i] = numerator % denominator
		assigned += quotas[i].Limit
	}

	order := []int{0, 1, 2, 3}
	sort.SliceStable(order, func(i, j int) bool {
		if remainders[order[i]] != remainders[order[j]] {
			return remainders[order[i]] > remainders[order[j]]
		}
		return order[i] < order[j]
	})
	for i := 0; assigned < limit; i++ {
		quotas[order[i%len(order)]].Limit++
		assigned++
	}
	return quotas
}

func applyArtistPenalty(score float64, artist string, profile TasteProfile) float64 {
	return applyArtistPenaltyWithSettings(
		score,
		artist,
		profile,
		domain.DefaultRecommendationSettings(),
	)
}

func applyArtistPenaltyWithSettings(
	score float64,
	artist string,
	profile TasteProfile,
	settings domain.RecommendationSettings,
) float64 {
	settings = effectiveRecoSettings(settings)
	if _, ok := profile.PenalizedArtists[domain.NormalizeArtist(artist)]; ok {
		return score * settings.SkipPenaltyMultiplier
	}
	return score
}

func effectiveRecoSettings(settings domain.RecommendationSettings) domain.RecommendationSettings {
	if settings.IsZero() {
		return domain.DefaultRecommendationSettings()
	}
	return settings
}
