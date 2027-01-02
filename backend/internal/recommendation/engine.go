package recommendation

import (
	"math"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

// PlannedItem is a wave item before ids and impressions are assigned.
type PlannedItem struct {
	TrackID       *uuid.UUID
	Artist        string
	Title         string
	DurationSec   int
	CoverURL      string
	SourceBucket  domain.RecoBucket
	GraphProvider domain.RecoProvider
	Sources       []domain.TrackSource
	Score         float64
}

// WavePlan is the pure engine result consumed by Service.GenerateWave.
type WavePlan struct {
	ColdStart bool
	Items     []PlannedItem
}

type candidate struct {
	key          string
	trackID      *uuid.UUID
	artistID     string
	artist       string
	title        string
	durationSec  int
	coverURL     string
	sources      []domain.TrackSource
	genres       []string
	popularity   float64
	releaseYear  int
	bucket       domain.RecoBucket
	provider     domain.RecoProvider
	score        float64
	similarity   float64
	externalID   string
	seedIDs      []uuid.UUID
	edgeMatchSum float64
}

type catalogIndex struct {
	tracks              map[uuid.UUID]TrackRecord
	byNormPair          map[string]TrackRecord
	ytExternalToID      map[string]uuid.UUID
	dislikedPairs       map[string]struct{}
	dislikedSongs       map[string]struct{}
	dislikedExternalIDs map[string]struct{}
	recentPairs         map[string]struct{}
	recentSongs         map[string]struct{}
	servedTracks        map[uuid.UUID]struct{}
	servedSongs         map[string]struct{}
}

// Engine builds recommendation waves from a database snapshot.
type Engine struct{}

// NewEngine creates a stateless wave engine.
func NewEngine() *Engine {
	return &Engine{}
}

// BuildWavePlan is a package-level convenience wrapper around Engine.Build.
func BuildWavePlan(
	data Dataset,
	profile TasteProfile,
	limit int,
	cacheTTL time.Duration,
	chartTracks []ChartTrack,
) WavePlan {
	return NewEngine().Build(data, profile, limit, cacheTTL, chartTracks)
}

// Build assembles the wave buckets, applies filters and anti-clumping, and
// returns the selected items in serving order.
func (e *Engine) Build(
	data Dataset,
	profile TasteProfile,
	limit int,
	cacheTTL time.Duration,
	chartTracks []ChartTrack,
) WavePlan {
	return e.BuildWithSettings(
		data,
		profile,
		limit,
		cacheTTL,
		chartTracks,
		domain.DefaultRecommendationSettings(),
	)
}

// BuildWithSettings assembles the wave using runtime recommendation settings.
func (e *Engine) BuildWithSettings(
	data Dataset,
	profile TasteProfile,
	limit int,
	cacheTTL time.Duration,
	chartTracks []ChartTrack,
	settings domain.RecommendationSettings,
) WavePlan {
	settings = effectiveRecoSettings(settings)
	coldStart := profile.PositiveEventCount < settings.ColdStartMinPositive
	if limit <= 0 {
		return WavePlan{ColdStart: coldStart, Items: []PlannedItem{}}
	}

	now := data.Now
	if now.IsZero() {
		now = profile.Now
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if cacheTTL <= 0 {
		cacheTTL = domain.DefaultRecoCacheTTLDays * 24 * time.Hour
	}
	freshAfter := now.Add(-cacheTTL)

	ci := newCatalogIndex(data, profile)
	selected := make([]candidate, 0, limit)
	if coldStart {
		popular := e.buildPopularWithSettings(data, profile, ci, now, settings)
		selected = selectColdStartWithSettings(popular, profile, limit, settings)
		if len(selected) == 0 && len(chartTracks) > 0 {
			chart := buildChartCandidates(chartTracks, profile, ci)
			selected = selectColdStartWithSettings(chart, profile, limit, settings)
		}
	} else {
		buckets := map[domain.RecoBucket][]candidate{
			domain.RecoBucketGraphDiscovery: e.buildGraphDiscovery(data, profile, ci, now, freshAfter),
			domain.RecoBucketFamiliar: buildFamiliarWithSettings(
				data,
				profile,
				ci,
				now,
				settings,
			),
			domain.RecoBucketSocial: buildSocialWithSettings(
				data,
				profile,
				ci,
				now,
				settings,
			),
			domain.RecoBucketExploration: buildExploration(data, profile, ci, now, freshAfter),
		}
		selected = selectBucketedWithSettings(buckets, profile, limit, settings)
	}

	items := make([]PlannedItem, 0, len(selected))
	for _, c := range selected {
		var trackID *uuid.UUID
		if c.trackID != nil {
			id := *c.trackID
			trackID = &id
		}
		items = append(items, PlannedItem{
			TrackID:       trackID,
			Artist:        c.artist,
			Title:         c.title,
			DurationSec:   c.durationSec,
			CoverURL:      c.coverURL,
			SourceBucket:  c.bucket,
			GraphProvider: c.provider,
			Sources:       copySources(c.sources),
			Score:         c.score,
		})
	}
	return WavePlan{ColdStart: coldStart, Items: items}
}

func newCatalogIndex(data Dataset, profile TasteProfile) catalogIndex {
	ci := catalogIndex{
		tracks:              make(map[uuid.UUID]TrackRecord, len(data.Tracks)),
		byNormPair:          make(map[string]TrackRecord, len(data.Tracks)),
		ytExternalToID:      make(map[string]uuid.UUID),
		dislikedPairs:       make(map[string]struct{}),
		dislikedSongs:       make(map[string]struct{}),
		dislikedExternalIDs: make(map[string]struct{}),
		recentPairs:         make(map[string]struct{}),
		recentSongs:         make(map[string]struct{}),
		servedTracks:        make(map[uuid.UUID]struct{}),
		servedSongs:         make(map[string]struct{}),
	}

	for _, track := range data.Tracks {
		ci.tracks[track.ID] = track
		pair := normPairKey(track.Artist, track.Title)
		existing, ok := ci.byNormPair[pair]
		if !ok || track.ID.String() < existing.ID.String() {
			ci.byNormPair[pair] = track
		}
		for _, source := range track.Sources {
			if source.Provider != domain.ProviderYTMusic || strings.TrimSpace(source.ExternalID) == "" {
				continue
			}
			existingID, exists := ci.ytExternalToID[source.ExternalID]
			if !exists || track.ID.String() < existingID.String() {
				ci.ytExternalToID[source.ExternalID] = track.ID
			}
		}
	}

	for id := range profile.DislikedTrackIDs {
		if track, ok := ci.tracks[id]; ok {
			ci.dislikedPairs[normPairKey(track.Artist, track.Title)] = struct{}{}
			ci.dislikedSongs[NormalizeSongKey(track.Artist, track.Title)] = struct{}{}
			for _, source := range track.Sources {
				if externalID := strings.TrimSpace(source.ExternalID); externalID != "" {
					ci.dislikedExternalIDs[externalID] = struct{}{}
				}
			}
		}
	}
	for songKey := range profile.DislikedSongKeys {
		if key := strings.TrimSpace(songKey); key != "" {
			ci.dislikedSongs[key] = struct{}{}
		}
	}
	for externalID := range profile.DislikedExternalIDs {
		if key := strings.TrimSpace(externalID); key != "" {
			ci.dislikedExternalIDs[key] = struct{}{}
		}
	}
	for _, dislike := range data.UserDislikes {
		if dislike.UserID != uuid.Nil && data.UserID != uuid.Nil && dislike.UserID != data.UserID {
			continue
		}
		if trackID := dislike.TrackID; trackID != nil {
			if track, ok := ci.tracks[*trackID]; ok {
				ci.dislikedPairs[normPairKey(track.Artist, track.Title)] = struct{}{}
				ci.dislikedSongs[NormalizeSongKey(track.Artist, track.Title)] = struct{}{}
				for _, source := range track.Sources {
					if externalID := strings.TrimSpace(source.ExternalID); externalID != "" {
						ci.dislikedExternalIDs[externalID] = struct{}{}
					}
				}
			}
		}
		if songKey := strings.TrimSpace(dislike.SongKey); songKey != "" {
			ci.dislikedSongs[songKey] = struct{}{}
		}
		if externalID := strings.TrimSpace(dislike.ExternalID); externalID != "" {
			ci.dislikedExternalIDs[externalID] = struct{}{}
		}
	}
	for id := range profile.RecentPlayedTrackIDs {
		if track, ok := ci.tracks[id]; ok {
			ci.recentPairs[normPairKey(track.Artist, track.Title)] = struct{}{}
			ci.recentSongs[NormalizeSongKey(track.Artist, track.Title)] = struct{}{}
		}
	}
	for _, served := range data.RecentServed {
		if served.TrackID != nil && *served.TrackID != uuid.Nil {
			ci.servedTracks[*served.TrackID] = struct{}{}
		}
		if key := NormalizeSongKey(served.Artist, served.Title); key != "" {
			ci.servedSongs[key] = struct{}{}
		}
	}
	return ci
}

func (ci catalogIndex) resolveEdgeTarget(edge domain.SimilarTrackEdge) (TrackRecord, bool) {
	if edge.Provider == domain.RecoProviderYTRelated && strings.TrimSpace(edge.TargetExternalID) != "" {
		if trackID, ok := ci.ytExternalToID[strings.TrimSpace(edge.TargetExternalID)]; ok {
			if track, exists := ci.tracks[trackID]; exists {
				return track, true
			}
		}
	}
	if track, ok := ci.byNormPair[normPairKey(edge.TargetArtist, edge.TargetTitle)]; ok {
		return track, true
	}
	return TrackRecord{}, false
}

func (ci catalogIndex) resolveCanonicalPair(artist, title string) (TrackRecord, bool) {
	track, ok := ci.byNormPair[normPairKey(artist, title)]
	return track, ok
}

func (ci catalogIndex) isExcluded(c candidate, profile TasteProfile) bool {
	if c.trackID != nil {
		if _, ok := profile.DislikedTrackIDs[*c.trackID]; ok {
			return true
		}
		if _, ok := profile.RecentPlayedTrackIDs[*c.trackID]; ok {
			return true
		}
		if _, ok := ci.servedTracks[*c.trackID]; ok {
			return true
		}
	}
	for _, artistKey := range []string{
		domain.NormalizeArtist(c.artistID),
		domain.NormalizeArtist(c.artist),
	} {
		if artistKey == "" {
			continue
		}
		if _, ok := profile.DislikedArtistKeys[artistKey]; ok {
			return true
		}
	}
	pair := normPairKey(c.artist, c.title)
	if _, ok := ci.dislikedPairs[pair]; ok {
		return true
	}
	if _, ok := ci.recentPairs[pair]; ok {
		return true
	}
	songKey := NormalizeSongKey(c.artist, c.title)
	if _, ok := ci.dislikedSongs[songKey]; ok {
		return true
	}
	if _, ok := profile.DislikedSongKeys[songKey]; ok {
		return true
	}
	if _, ok := ci.recentSongs[songKey]; ok {
		return true
	}
	if _, ok := ci.servedSongs[songKey]; ok {
		return true
	}
	if externalID := strings.TrimSpace(c.externalID); externalID != "" {
		if _, ok := profile.DislikedExternalIDs[externalID]; ok {
			return true
		}
		if _, ok := ci.dislikedExternalIDs[externalID]; ok {
			return true
		}
	}
	for _, source := range c.sources {
		externalID := strings.TrimSpace(source.ExternalID)
		if externalID == "" {
			continue
		}
		if _, ok := profile.DislikedExternalIDs[externalID]; ok {
			return true
		}
		if _, ok := ci.dislikedExternalIDs[externalID]; ok {
			return true
		}
	}
	if key := normalizeArtistKey(c.artistID); key != "" {
		if _, ok := profile.DislikedArtistKeys[key]; ok {
			return true
		}
	}
	if key := domain.NormalizeArtist(c.artist); key != "" {
		if _, ok := profile.DislikedArtistKeys[key]; ok {
			return true
		}
	}
	return false
}

func candidateFromRecord(
	track TrackRecord,
	bucket domain.RecoBucket,
	provider domain.RecoProvider,
	score float64,
	externalID string,
) candidate {
	trackID := track.ID
	c := candidate{
		trackID:     &trackID,
		artistID:    trackArtistKey(track),
		artist:      strings.TrimSpace(track.Artist),
		title:       strings.TrimSpace(track.Title),
		durationSec: track.DurationSec,
		coverURL:    strings.TrimSpace(track.CoverURL),
		sources:     copySources(track.Sources),
		genres:      trackGenreKeys(track),
		popularity:  track.Popularity,
		releaseYear: track.ReleaseYear,
		bucket:      bucket,
		provider:    provider,
		score:       score,
		externalID:  strings.TrimSpace(externalID),
	}
	c.key = candidateIdentityKey(c.trackID, c.artist, c.title, c.provider, c.externalID)
	return c
}

func candidateFromEdge(
	edge domain.SimilarTrackEdge,
	canonical *TrackRecord,
	bucket domain.RecoBucket,
) (candidate, bool) {
	if canonical != nil {
		c := candidateFromRecord(*canonical, bucket, edge.Provider, 0, edge.TargetExternalID)
		if c.coverURL == "" {
			c.coverURL = strings.TrimSpace(edge.TargetCoverURL)
		}
		return c, c.artist != "" && c.title != ""
	}

	artist := strings.TrimSpace(edge.TargetArtist)
	title := strings.TrimSpace(edge.TargetTitle)
	if artist == "" || title == "" {
		return candidate{}, false
	}
	sources := make([]domain.TrackSource, 0)
	if edge.Provider == domain.RecoProviderYTRelated && strings.TrimSpace(edge.TargetExternalID) != "" {
		sources = append(sources, domain.TrackSource{
			Provider:   domain.ProviderYTMusic,
			ExternalID: strings.TrimSpace(edge.TargetExternalID),
		})
	}
	c := candidate{
		artistID:    domain.NormalizeArtist(artist),
		artist:      artist,
		title:       title,
		durationSec: edge.TargetDurationSec,
		coverURL:    strings.TrimSpace(edge.TargetCoverURL),
		sources:     sources,
		similarity:  clamp01(edge.MatchScore),
		bucket:      bucket,
		provider:    edge.Provider,
		externalID:  strings.TrimSpace(edge.TargetExternalID),
	}
	c.key = candidateIdentityKey(nil, artist, title, edge.Provider, c.externalID)
	return c, true
}

func (e *Engine) buildGraphDiscovery(
	data Dataset,
	profile TasteProfile,
	ci catalogIndex,
	now, freshAfter time.Time,
) []candidate {
	type graphAggregate struct {
		candidate candidate
		sources   map[uuid.UUID]struct{}
		matchSum  float64
	}
	aggregates := make(map[string]*graphAggregate)

	for _, edge := range data.SimilarEdges {
		if edge.Provider != domain.RecoProviderYTRelated && edge.Provider != domain.RecoProviderDeezer {
			continue
		}
		if !edgeIsFresh(edge, freshAfter) {
			continue
		}
		if _, favorite := profile.FavoriteTrackIDs[edge.SourceTrackID]; !favorite {
			continue
		}
		if _, disliked := profile.DislikedTrackIDs[edge.SourceTrackID]; disliked {
			continue
		}

		canonical, hasCanonical := ci.resolveEdgeTarget(edge)
		var canonicalPtr *TrackRecord
		if hasCanonical {
			copyTrack := canonical
			canonicalPtr = &copyTrack
		}
		cand, ok := candidateFromEdge(edge, canonicalPtr, domain.RecoBucketGraphDiscovery)
		if !ok || ci.isExcluded(cand, profile) {
			continue
		}

		targetKey := candidateIdentityKey(cand.trackID, cand.artist, cand.title, cand.provider, cand.externalID)
		aggregateKey := string(edge.Provider) + "|" + targetKey
		aggregate, exists := aggregates[aggregateKey]
		if !exists {
			aggregate = &graphAggregate{
				candidate: cand,
				sources:   make(map[uuid.UUID]struct{}),
			}
			aggregates[aggregateKey] = aggregate
		}
		aggregate.sources[edge.SourceTrackID] = struct{}{}
		aggregate.matchSum += edge.MatchScore
	}

	byCooccurrence := buildCooccurrence(data, profile, ci)
	for key, aggregate := range aggregates {
		cand := aggregate.candidate
		cand.score = float64(len(aggregate.sources))
		cand.edgeMatchSum = aggregate.matchSum
		if len(aggregate.sources) > 0 {
			cand.similarity = clamp01(aggregate.matchSum / float64(len(aggregate.sources)))
		}
		aggregates[key].candidate = cand
	}
	out := make([]candidate, 0, len(aggregates)+len(byCooccurrence))
	for _, aggregate := range aggregates {
		out = append(out, aggregate.candidate)
	}
	out = append(out, byCooccurrence...)
	return out
}

func buildCooccurrence(data Dataset, profile TasteProfile, ci catalogIndex) []candidate {
	type cooccurrenceAggregate struct {
		candidate candidate
		favorites map[uuid.UUID]struct{}
	}
	aggregates := make(map[string]*cooccurrenceAggregate)

	for _, playlist := range data.Playlists {
		if len(playlist.TrackIDs) < 2 {
			continue
		}
		for _, favoriteID := range playlist.TrackIDs {
			if _, favorite := profile.FavoriteTrackIDs[favoriteID]; !favorite {
				continue
			}
			for _, targetID := range playlist.TrackIDs {
				if targetID == favoriteID {
					continue
				}
				track, exists := ci.tracks[targetID]
				if !exists {
					continue
				}
				cand := candidateFromRecord(
					track,
					domain.RecoBucketGraphDiscovery,
					domain.RecoProviderCooccurrence,
					0,
					"",
				)
				if ci.isExcluded(cand, profile) {
					continue
				}
				entry, ok := aggregates[cand.key]
				if !ok {
					entry = &cooccurrenceAggregate{
						candidate: cand,
						favorites: make(map[uuid.UUID]struct{}),
					}
					aggregates[cand.key] = entry
				}
				entry.favorites[favoriteID] = struct{}{}
			}
		}
	}

	out := make([]candidate, 0, len(aggregates))
	for _, aggregate := range aggregates {
		aggregate.candidate.score = float64(len(aggregate.favorites))
		out = append(out, aggregate.candidate)
	}
	return out
}

func buildFamiliar(data Dataset, profile TasteProfile, ci catalogIndex, now time.Time) []candidate {
	return buildFamiliarWithSettings(
		data,
		profile,
		ci,
		now,
		domain.DefaultRecommendationSettings(),
	)
}

func buildFamiliarWithSettings(
	data Dataset,
	profile TasteProfile,
	ci catalogIndex,
	now time.Time,
	settings domain.RecommendationSettings,
) []candidate {
	settings = effectiveRecoSettings(settings)
	lastPlayed := make(map[uuid.UUID]time.Time)
	for _, event := range data.Events {
		if event.UserID != data.UserID || event.OccurredAt.After(now) {
			continue
		}
		if event.OccurredAt.After(lastPlayed[event.TrackID]) {
			lastPlayed[event.TrackID] = event.OccurredAt
		}
	}
	unplayedCutoff := now.Add(-time.Duration(settings.FamiliarUnplayedHours) * time.Hour)

	out := make([]candidate, 0, len(data.Tracks))
	for _, track := range data.Tracks {
		artistKey := domain.NormalizeArtist(track.Artist)
		artistScore := profile.ArtistScores[artistKey]
		_, liked := profile.LikedTrackIDs[track.ID]
		if artistScore <= 0 && !liked {
			continue
		}
		if played, ok := lastPlayed[track.ID]; ok && played.After(unplayedCutoff) {
			continue
		}

		score := artistScore + math.Max(profile.TrackScores[track.ID], 0)
		if score <= 0 {
			if !liked {
				continue
			}
			score = 0.1
		}
		cand := candidateFromRecord(track, domain.RecoBucketFamiliar, domain.RecoProviderNone, score, "")
		if ci.isExcluded(cand, profile) {
			continue
		}
		out = append(out, cand)
	}
	return out
}

func buildSocial(data Dataset, profile TasteProfile, ci catalogIndex, now time.Time) []candidate {
	return buildSocialWithSettings(
		data,
		profile,
		ci,
		now,
		domain.DefaultRecommendationSettings(),
	)
}

func buildSocialWithSettings(
	data Dataset,
	profile TasteProfile,
	ci catalogIndex,
	now time.Time,
	settings domain.RecommendationSettings,
) []candidate {
	settings = effectiveRecoSettings(settings)
	otherUsers := make(map[uuid.UUID]struct{})
	for _, reaction := range data.Reactions {
		if reaction.UserID != data.UserID && reaction.UserID != uuid.Nil {
			otherUsers[reaction.UserID] = struct{}{}
		}
	}
	for _, event := range data.Events {
		if event.UserID != data.UserID && event.UserID != uuid.Nil {
			otherUsers[event.UserID] = struct{}{}
		}
	}

	userIDs := make([]uuid.UUID, 0, len(otherUsers))
	for id := range otherUsers {
		userIDs = append(userIDs, id)
	}
	sort.Slice(userIDs, func(i, j int) bool {
		return userIDs[i].String() < userIDs[j].String()
	})

	type socialAggregate struct {
		candidate candidate
		score     float64
	}
	aggregates := make(map[string]*socialAggregate)
	for _, otherID := range userIDs {
		otherProfile := buildTasteProfileWithSettings(data, otherID, now, settings)
		similarity := SocialSimilarity(profile, otherProfile)
		if similarity <= 0 {
			continue
		}
		for trackID := range otherProfile.LikedTrackIDs {
			if _, listened := profile.ListenedTrackIDs[trackID]; listened {
				continue
			}
			if _, liked := profile.LikedTrackIDs[trackID]; liked {
				continue
			}
			if _, disliked := profile.DislikedTrackIDs[trackID]; disliked {
				continue
			}
			track, exists := ci.tracks[trackID]
			if !exists {
				continue
			}
			cand := candidateFromRecord(track, domain.RecoBucketSocial, domain.RecoProviderSocial, 0, "")
			if ci.isExcluded(cand, profile) {
				continue
			}
			entry, ok := aggregates[cand.key]
			if !ok {
				entry = &socialAggregate{candidate: cand}
				aggregates[cand.key] = entry
			}
			entry.score += similarity
		}
	}

	out := make([]candidate, 0, len(aggregates))
	for _, aggregate := range aggregates {
		aggregate.candidate.score = aggregate.score
		out = append(out, aggregate.candidate)
	}
	return out
}

func buildExploration(
	data Dataset,
	profile TasteProfile,
	ci catalogIndex,
	now, freshAfter time.Time,
) []candidate {
	edgesBySource := make(map[uuid.UUID][]domain.SimilarTrackEdge)
	for _, edge := range data.SimilarEdges {
		if edge.Provider != domain.RecoProviderYTRelated && edge.Provider != domain.RecoProviderDeezer {
			continue
		}
		if !edgeIsFresh(edge, freshAfter) {
			continue
		}
		edgesBySource[edge.SourceTrackID] = append(edgesBySource[edge.SourceTrackID], edge)
	}

	directTracks := make(map[uuid.UUID]struct{})
	directPairs := make(map[string]struct{})
	for sourceID := range profile.FavoriteTrackIDs {
		for _, edge := range edgesBySource[sourceID] {
			if canonical, ok := ci.resolveEdgeTarget(edge); ok {
				directTracks[canonical.ID] = struct{}{}
				directPairs[normPairKey(canonical.Artist, canonical.Title)] = struct{}{}
			} else {
				directPairs[normPairKey(edge.TargetArtist, edge.TargetTitle)] = struct{}{}
			}
		}
	}

	type explorationAggregate struct {
		candidate candidate
		score     float64
	}
	aggregates := make(map[string]*explorationAggregate)

	favoriteIDs := make([]uuid.UUID, 0, len(profile.FavoriteTrackIDs))
	for id := range profile.FavoriteTrackIDs {
		favoriteIDs = append(favoriteIDs, id)
	}
	sort.Slice(favoriteIDs, func(i, j int) bool {
		return favoriteIDs[i].String() < favoriteIDs[j].String()
	})

	for _, sourceID := range favoriteIDs {
		sourceWeight := profile.TrackScores[sourceID]
		if sourceWeight <= 0 {
			sourceWeight = 1
		}
		for _, firstEdge := range edgesBySource[sourceID] {
			middle, ok := ci.resolveEdgeTarget(firstEdge)
			if !ok {
				continue
			}
			if _, isFavoriteMiddle := profile.FavoriteTrackIDs[middle.ID]; isFavoriteMiddle {
				// A favorite in the middle is already represented by first-order
				// graph discovery; second-order paths continue through it.
			}
			for _, secondEdge := range edgesBySource[middle.ID] {
				canonical, hasCanonical := ci.resolveEdgeTarget(secondEdge)
				var canonicalPtr *TrackRecord
				if hasCanonical {
					if _, isDirect := directTracks[canonical.ID]; isDirect {
						continue
					}
					if _, isFavorite := profile.FavoriteTrackIDs[canonical.ID]; isFavorite {
						continue
					}
					copyTrack := canonical
					canonicalPtr = &copyTrack
				}
				if _, isDirect := directPairs[normPairKey(secondEdge.TargetArtist, secondEdge.TargetTitle)]; isDirect {
					continue
				}

				cand, ok := candidateFromEdge(secondEdge, canonicalPtr, domain.RecoBucketExploration)
				if !ok || ci.isExcluded(cand, profile) {
					continue
				}
				aggregateKey := string(secondEdge.Provider) + "|" + cand.key
				entry, exists := aggregates[aggregateKey]
				if !exists {
					entry = &explorationAggregate{candidate: cand}
					aggregates[aggregateKey] = entry
				}
				entry.score += sourceWeight * positiveEdgeScore(firstEdge.MatchScore) * positiveEdgeScore(secondEdge.MatchScore)
			}
		}
	}

	out := make([]candidate, 0, len(aggregates))
	for _, aggregate := range aggregates {
		aggregate.candidate.score = aggregate.score
		out = append(out, aggregate.candidate)
	}
	return out
}

func (e *Engine) buildPopular(data Dataset, profile TasteProfile, ci catalogIndex, now time.Time) []candidate {
	return e.buildPopularWithSettings(
		data,
		profile,
		ci,
		now,
		domain.DefaultRecommendationSettings(),
	)
}

func (e *Engine) buildPopularWithSettings(
	data Dataset,
	profile TasteProfile,
	ci catalogIndex,
	now time.Time,
	settings domain.RecommendationSettings,
) []candidate {
	settings = effectiveRecoSettings(settings)
	popularity := make(map[uuid.UUID]float64)
	for _, reaction := range data.Reactions {
		if reaction.UserID == data.UserID || reaction.UserID == uuid.Nil {
			continue
		}
		if reaction.Reaction != domain.ReactionLike {
			continue
		}
		if _, within := profileAgeDaysWithHorizon(now, reaction.UpdatedAt, settings.ProfileHorizonDays); !within {
			continue
		}
		popularity[reaction.TrackID] += EventWeight(domain.EventLike)
	}
	for _, event := range data.Events {
		if event.UserID == data.UserID || event.UserID == uuid.Nil {
			continue
		}
		switch event.EventType {
		case domain.EventRepeat, domain.EventPlayComplete:
		default:
			continue
		}
		if _, within := profileAgeDaysWithHorizon(now, event.OccurredAt, settings.ProfileHorizonDays); !within {
			continue
		}
		popularity[event.TrackID] += EventWeight(event.EventType)
	}

	out := make([]candidate, 0, len(popularity))
	for trackID, score := range popularity {
		if score <= 0 {
			continue
		}
		track, exists := ci.tracks[trackID]
		if !exists {
			continue
		}
		cand := candidateFromRecord(track, domain.RecoBucketColdStart, domain.RecoProviderNone, score, "")
		if ci.isExcluded(cand, profile) {
			continue
		}
		out = append(out, cand)
	}
	return out
}

func buildChartCandidates(
	chartTracks []ChartTrack,
	profile TasteProfile,
	ci catalogIndex,
) []candidate {
	out := make([]candidate, 0, len(chartTracks))
	for i, chartTrack := range chartTracks {
		artist := strings.TrimSpace(chartTrack.Artist)
		title := strings.TrimSpace(chartTrack.Title)
		if artist == "" || title == "" {
			continue
		}
		score := float64(len(chartTracks) - i)
		var cand candidate
		if canonical, ok := ci.resolveCanonicalPair(artist, title); ok {
			cand = candidateFromRecord(
				canonical,
				domain.RecoBucketColdStart,
				domain.RecoProviderChart,
				score,
				chartTrack.ExternalID,
			)
			if cand.coverURL == "" {
				cand.coverURL = strings.TrimSpace(chartTrack.CoverURL)
			}
		} else {
			cand = candidate{
				artist:      artist,
				title:       title,
				durationSec: chartTrack.DurationSec,
				coverURL:    strings.TrimSpace(chartTrack.CoverURL),
				sources:     make([]domain.TrackSource, 0),
				bucket:      domain.RecoBucketColdStart,
				provider:    domain.RecoProviderChart,
				score:       score,
				externalID:  strings.TrimSpace(chartTrack.ExternalID),
			}
			cand.key = candidateIdentityKey(nil, artist, title, cand.provider, cand.externalID)
		}
		if ci.isExcluded(cand, profile) {
			continue
		}
		out = append(out, cand)
	}
	return out
}

func selectColdStart(items []candidate, profile TasteProfile, limit int) []candidate {
	return selectColdStartWithSettings(
		items,
		profile,
		limit,
		domain.DefaultRecommendationSettings(),
	)
}

func selectColdStartWithSettings(
	items []candidate,
	profile TasteProfile,
	limit int,
	settings domain.RecommendationSettings,
) []candidate {
	settings = effectiveRecoSettings(settings)
	items = finalizeCandidatesWithSettings(items, profile, settings)
	sortCandidates(items)
	selected := make([]candidate, 0, limit)
	used := make(map[string]struct{})
	for _, cand := range items {
		if len(selected) >= limit {
			break
		}
		if _, exists := used[cand.key]; exists {
			continue
		}
		if artistBlocked(cand, selected, settings.AntiClumpWindow) {
			continue
		}
		used[cand.key] = struct{}{}
		selected = append(selected, cand)
	}
	return selected
}

func selectBucketed(
	buckets map[domain.RecoBucket][]candidate,
	profile TasteProfile,
	limit int,
) []candidate {
	return selectBucketedWithSettings(
		buckets,
		profile,
		limit,
		domain.DefaultRecommendationSettings(),
	)
}

func selectBucketedWithSettings(
	buckets map[domain.RecoBucket][]candidate,
	profile TasteProfile,
	limit int,
	settings domain.RecommendationSettings,
) []candidate {
	settings = effectiveRecoSettings(settings)
	quotas := quotasForLimitWithSettings(limit, settings)
	type bucketState struct {
		items []candidate
		used  []bool
	}
	states := make(map[domain.RecoBucket]*bucketState, len(quotas))
	remainingQuota := make(map[domain.RecoBucket]int, len(quotas))
	for _, quota := range quotas {
		items := finalizeCandidatesWithSettings(buckets[quota.Bucket], profile, settings)
		sortCandidates(items)
		states[quota.Bucket] = &bucketState{
			items: items,
			used:  make([]bool, len(items)),
		}
		remainingQuota[quota.Bucket] = quota.Limit
	}

	selected := make([]candidate, 0, limit)
	usedKeys := make(map[string]struct{})

	pickFromBucket := func(bucket domain.RecoBucket) (candidate, bool) {
		state := states[bucket]
		if state == nil {
			return candidate{}, false
		}
		for idx := range state.items {
			if state.used[idx] {
				continue
			}
			cand := state.items[idx]
			if _, exists := usedKeys[cand.key]; exists {
				state.used[idx] = true
				continue
			}
			if artistBlocked(cand, selected, settings.AntiClumpWindow) {
				continue
			}
			state.used[idx] = true
			usedKeys[cand.key] = struct{}{}
			return cand, true
		}
		return candidate{}, false
	}

	for len(selected) < limit {
		progressed := false
		for _, quota := range quotas {
			if len(selected) >= limit {
				break
			}
			if remainingQuota[quota.Bucket] <= 0 {
				continue
			}
			if cand, ok := pickFromBucket(quota.Bucket); ok {
				selected = append(selected, cand)
				remainingQuota[quota.Bucket]--
				progressed = true
			}
		}
		if !progressed {
			break
		}
	}

	// Backfill missing bucket items from every remaining acceptable candidate
	// without relaxing filters or anti-clumping.
	for len(selected) < limit {
		var (
			best      candidate
			bestBIdx  = -1
			bestIIdx  = -1
			foundBest bool
		)
		for bIdx, quota := range quotas {
			state := states[quota.Bucket]
			for idx := range state.items {
				if state.used[idx] {
					continue
				}
				cand := state.items[idx]
				if _, exists := usedKeys[cand.key]; exists {
					state.used[idx] = true
					continue
				}
				if artistBlocked(cand, selected, settings.AntiClumpWindow) {
					continue
				}
				if !foundBest || cand.score > best.score {
					best = cand
					bestBIdx = bIdx
					bestIIdx = idx
					foundBest = true
				}
			}
		}
		if !foundBest {
			break
		}
		bucket := quotas[bestBIdx].Bucket
		states[bucket].used[bestIIdx] = true
		usedKeys[best.key] = struct{}{}
		selected = append(selected, best)
	}

	return selected
}

func finalizeCandidates(items []candidate, profile TasteProfile) []candidate {
	return finalizeCandidatesWithSettings(
		items,
		profile,
		domain.DefaultRecommendationSettings(),
	)
}

func finalizeCandidatesWithSettings(
	items []candidate,
	profile TasteProfile,
	settings domain.RecommendationSettings,
) []candidate {
	settings = effectiveRecoSettings(settings)
	if len(items) == 0 {
		return []candidate{}
	}
	bestByKey := make(map[string]candidate, len(items))
	for _, cand := range items {
		cand.score = applyArtistPenaltyWithSettings(cand.score, cand.artist, profile, settings)
		cand.sources = copySources(cand.sources)
		identity := cand.key
		if identity == "" {
			identity = candidateIdentityKey(cand.trackID, cand.artist, cand.title, cand.provider, cand.externalID)
			cand.key = identity
		}
		dedupeKey := identity + "|" + string(cand.provider)
		existing, ok := bestByKey[dedupeKey]
		if !ok || candidateSortLess(cand, existing) {
			bestByKey[dedupeKey] = cand
		}
	}
	out := make([]candidate, 0, len(bestByKey))
	for _, cand := range bestByKey {
		out = append(out, cand)
	}
	return out
}

func sortCandidates(items []candidate) {
	sort.SliceStable(items, func(i, j int) bool {
		return candidateSortLess(items[i], items[j])
	})
}

func candidateSortLess(a, b candidate) bool {
	if a.score != b.score {
		return a.score > b.score
	}
	aa, ba := normalizeText(a.artist), normalizeText(b.artist)
	if aa != ba {
		return aa < ba
	}
	at, bt := normalizeText(a.title), normalizeText(b.title)
	if at != bt {
		return at < bt
	}
	if a.provider != b.provider {
		return a.provider < b.provider
	}
	return a.externalID < b.externalID
}

func artistBlocked(cand candidate, selected []candidate, window int) bool {
	if window <= 1 {
		return false
	}
	artist := normalizeText(cand.artist)
	start := len(selected) - (window - 1)
	if start < 0 {
		start = 0
	}
	for i := start; i < len(selected); i++ {
		if normalizeText(selected[i].artist) == artist {
			return true
		}
	}
	return false
}

func candidateIdentityKey(
	trackID *uuid.UUID,
	artist, title string,
	provider domain.RecoProvider,
	externalID string,
) string {
	if trackID != nil && *trackID != uuid.Nil {
		return "track:" + trackID.String()
	}
	artistKey := normalizeText(artist)
	titleKey := normalizeText(title)
	if artistKey != "" || titleKey != "" {
		return "pair:" + artistKey + "\x00" + titleKey
	}
	return "ext:" + string(provider) + ":" + externalID
}

func normPairKey(artist, title string) string {
	return normalizeText(artist) + "\x00" + normalizeText(title)
}

// NormalizeSongKey builds a stable song key from the artist and title pair.
// Bracket contents such as "(Official Audio)" are ignored, noise words are
// dropped, and each side is represented as sorted unique alphanumeric tokens.
func NormalizeSongKey(artist, title string) string {
	return domain.NormalizeSongKey(artist, title)
}

// normalizeSongKey is kept as an internal alias for older call sites.
func normalizeSongKey(artist, title string) string {
	return NormalizeSongKey(artist, title)
}

func sortedTextTokens(value string) string {
	tokens := strings.Fields(value)
	if len(tokens) == 0 {
		return ""
	}
	sort.Strings(tokens)
	return strings.Join(tokens, " ")
}

func mergeSeedIDs(existing []uuid.UUID, seeds ...uuid.UUID) []uuid.UUID {
	if len(seeds) == 0 {
		return existing
	}
	seen := make(map[uuid.UUID]struct{}, len(existing)+len(seeds))
	out := make([]uuid.UUID, 0, len(existing)+len(seeds))
	for _, id := range existing {
		if id == uuid.Nil {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	for _, id := range seeds {
		if id == uuid.Nil {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out
}

func normalizeText(value string) string {
	var builder strings.Builder
	lastSpace := true
	for _, r := range strings.ToLower(strings.TrimSpace(value)) {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			builder.WriteRune(r)
			lastSpace = false
		} else if !lastSpace {
			builder.WriteByte(' ')
			lastSpace = true
		}
	}
	return strings.TrimSpace(builder.String())
}

func copySources(sources []domain.TrackSource) []domain.TrackSource {
	out := make([]domain.TrackSource, 0, len(sources))
	return append(out, sources...)
}

func edgeIsFresh(edge domain.SimilarTrackEdge, freshAfter time.Time) bool {
	if edge.FetchedAt.IsZero() {
		return true
	}
	return !edge.FetchedAt.Before(freshAfter)
}

func positiveEdgeScore(score float64) float64 {
	if score <= 0 || math.IsNaN(score) || math.IsInf(score, 0) {
		return 1
	}
	return score
}
