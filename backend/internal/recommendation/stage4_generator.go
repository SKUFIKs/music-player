package recommendation

import (
	"math"
	"sort"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

const (
	Stage4DefaultPoolSize         = 200
	Stage4DefaultGraphShare       = 0.50
	Stage4DefaultContentShare     = 0.30
	Stage4DefaultExplorationShare = 0.20
	Stage4DefaultGraphTTL         = 7 * 24 * time.Hour
)

// Stage4Config holds the tunable retrieval/ranking parameters. Zero values are
// filled by withDefaults.
type Stage4Config struct {
	ProfileConfig    Stage4ProfileConfig
	PoolSize         int
	GraphShare       float64
	ContentShare     float64
	ExplorationShare float64
	GraphTTL         time.Duration
	GenreWeight      float64
	ArtistWeight     float64
	SimilarityWeight float64
	JitterFraction   float64
	AntiClumpWindow  int
	SessionTTL       time.Duration
}

// DefaultStage4Config returns the plan defaults: 200 candidates in 50/30/20
// buckets, score weights 0.4/0.3/0.3, +/-8% jitter and anti-clump window 4.
func DefaultStage4Config() Stage4Config {
	return Stage4Config{
		ProfileConfig:    DefaultStage4ProfileConfig(),
		PoolSize:         Stage4DefaultPoolSize,
		GraphShare:       Stage4DefaultGraphShare,
		ContentShare:     Stage4DefaultContentShare,
		ExplorationShare: Stage4DefaultExplorationShare,
		GraphTTL:         Stage4DefaultGraphTTL,
		GenreWeight:      0.4,
		ArtistWeight:     0.3,
		SimilarityWeight: 0.3,
		JitterFraction:   0.08,
		AntiClumpWindow:  4,
		SessionTTL:       DefaultSessionTTL,
	}
}

func (cfg Stage4Config) withDefaults() Stage4Config {
	defaults := DefaultStage4Config()
	cfg.ProfileConfig = cfg.ProfileConfig.withDefaults()
	if cfg.PoolSize <= 0 {
		cfg.PoolSize = defaults.PoolSize
	}
	if cfg.GraphShare <= 0 {
		cfg.GraphShare = defaults.GraphShare
	}
	if cfg.ContentShare <= 0 {
		cfg.ContentShare = defaults.ContentShare
	}
	if cfg.ExplorationShare <= 0 {
		cfg.ExplorationShare = defaults.ExplorationShare
	}
	if cfg.GraphTTL <= 0 {
		cfg.GraphTTL = defaults.GraphTTL
	}
	if cfg.GenreWeight <= 0 {
		cfg.GenreWeight = defaults.GenreWeight
	}
	if cfg.ArtistWeight <= 0 {
		cfg.ArtistWeight = defaults.ArtistWeight
	}
	if cfg.SimilarityWeight <= 0 {
		cfg.SimilarityWeight = defaults.SimilarityWeight
	}
	if cfg.AntiClumpWindow <= 0 {
		cfg.AntiClumpWindow = defaults.AntiClumpWindow
	}
	if cfg.SessionTTL <= 0 {
		cfg.SessionTTL = defaults.SessionTTL
	}
	total := cfg.GraphShare + cfg.ContentShare + cfg.ExplorationShare
	if total > 0 {
		cfg.GraphShare /= total
		cfg.ContentShare /= total
		cfg.ExplorationShare /= total
	}
	return cfg
}

// CandidateGenerator is the Stage 4 retrieval stage. It is stateless and pure
// over its inputs so candidate pools can be tested deterministically.
type CandidateGenerator struct {
	cfg Stage4Config
}

func NewCandidateGenerator(cfg Stage4Config) *CandidateGenerator {
	return &CandidateGenerator{cfg: cfg.withDefaults()}
}

// Generate builds a deduplicated candidate pool from graph (50%), content
// (30%) and exploration (20%) sources.
func (g *CandidateGenerator) Generate(
	data Dataset,
	profile Stage4TasteProfile,
	session SessionSnapshot,
	now time.Time,
) []candidate {
	return g.generateBase(data, profile, session, now)
}

// GenerateWithLimit builds the regular pool and, when it falls below
// limit*2 after filtering, tops it up with second-level graph candidates and
// adjacent-genre catalog tracks.
func (g *CandidateGenerator) GenerateWithLimit(
	data Dataset,
	profile Stage4TasteProfile,
	session SessionSnapshot,
	now time.Time,
	limit int,
) []candidate {
	base := g.generateBase(data, profile, session, now)
	if limit <= 0 {
		return base
	}
	target := limit * 2
	if len(base) >= target {
		return base
	}
	cfg := g.cfg
	if cfg.PoolSize <= 0 {
		cfg = cfg.withDefaults()
	}
	capacity := cfg.PoolSize
	if capacity < target {
		capacity = target
	}
	now = generatorNow(data, profile, now)

	legacyProfile := legacyFilterProfile(profile)
	ci := newCatalogIndex(data, legacyProfile)
	freshAfter := now.Add(-cfg.GraphTTL)

	selected := append([]candidate(nil), base...)
	seen := make(map[string]struct{}, len(selected)+capacity)
	indexByKey := make(map[string]int, len(selected)+capacity)
	for i, cand := range selected {
		key := candidatePoolKey(cand)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		indexByKey[key] = i
	}

	secondLevel := g.buildSecondLevelGraphCandidates(
		data,
		profile,
		session,
		ci,
		now,
		freshAfter,
	)
	adjacent := g.buildAdjacentGenreCandidates(
		data,
		profile,
		session,
		ci,
		legacyProfile,
		selected,
		secondLevel,
		now,
	)
	for sourceIndex, source := range [][]candidate{secondLevel, adjacent} {
		for _, cand := range source {
			key := candidatePoolKey(cand)
			if index, exists := indexByKey[key]; exists {
				// Prefer a second-level graph candidate over a generic
				// exploration copy of the same track.
				if sourceIndex == 0 &&
					cand.bucket == domain.RecoBucketGraphDiscovery &&
					selected[index].bucket == domain.RecoBucketExploration &&
					!ci.isExcluded(cand, legacyProfile) {
					selected[index] = cand
				}
				continue
			}
			if len(selected) >= capacity {
				break
			}
			if _, served := session.ServedKeys[key]; served {
				continue
			}
			if ci.isExcluded(cand, legacyProfile) {
				continue
			}
			seen[key] = struct{}{}
			selected = append(selected, cand)
			indexByKey[key] = len(selected) - 1
		}
	}
	return selected
}

func (g *CandidateGenerator) generateBase(
	data Dataset,
	profile Stage4TasteProfile,
	session SessionSnapshot,
	now time.Time,
) []candidate {
	cfg := g.cfg
	if cfg.PoolSize <= 0 {
		cfg = cfg.withDefaults()
	}
	now = generatorNow(data, profile, now)

	legacyProfile := legacyFilterProfile(profile)
	ci := newCatalogIndex(data, legacyProfile)
	freshAfter := now.Add(-cfg.GraphTTL)

	graph := g.buildGraphCandidates(data, profile, session, ci, now, freshAfter)
	content := g.buildContentCandidates(data, profile, session, ci)
	exploration, _ := g.buildExplorationCandidates(data, profile, session, ci, graph, now)

	graphQuota := int(math.Round(float64(cfg.PoolSize) * cfg.GraphShare))
	contentQuota := int(math.Round(float64(cfg.PoolSize) * cfg.ContentShare))
	explorationQuota := cfg.PoolSize - graphQuota - contentQuota
	if explorationQuota < 0 {
		explorationQuota = 0
	}

	selected := make([]candidate, 0, cfg.PoolSize)
	seen := make(map[string]struct{}, cfg.PoolSize)
	appendQuota := func(items []candidate, quota int) {
		taken := 0
		for _, cand := range items {
			if taken >= quota || len(selected) >= cfg.PoolSize {
				break
			}
			key := candidatePoolKey(cand)
			if _, exists := seen[key]; exists {
				continue
			}
			if _, served := session.ServedKeys[key]; served {
				continue
			}
			if ci.isExcluded(cand, legacyProfile) {
				continue
			}
			seen[key] = struct{}{}
			selected = append(selected, cand)
			taken++
		}
	}
	appendQuota(graph, graphQuota)
	appendQuota(content, contentQuota)
	appendQuota(exploration, explorationQuota)

	// Backfill if one bucket has fewer candidates than its quota.
	for _, source := range [][]candidate{graph, content, exploration} {
		if len(selected) >= cfg.PoolSize {
			break
		}
		for _, cand := range source {
			if len(selected) >= cfg.PoolSize {
				break
			}
			key := candidatePoolKey(cand)
			if _, exists := seen[key]; exists {
				continue
			}
			if _, served := session.ServedKeys[key]; served {
				continue
			}
			if ci.isExcluded(cand, legacyProfile) {
				continue
			}
			seen[key] = struct{}{}
			selected = append(selected, cand)
		}
	}
	return selected
}

func generatorNow(data Dataset, profile Stage4TasteProfile, now time.Time) time.Time {
	if now.IsZero() {
		now = profile.Now
	}
	if now.IsZero() {
		now = data.Now
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	return now.UTC()
}

// ChartCandidates adapts external cold-start chart items into the same
// candidate shape used by the Stage 4 ranker.
func (g *CandidateGenerator) ChartCandidates(
	data Dataset,
	profile Stage4TasteProfile,
	chartTracks []ChartTrack,
) []candidate {
	if len(chartTracks) == 0 {
		return []candidate{}
	}
	legacyProfile := legacyFilterProfile(profile)
	ci := newCatalogIndex(data, legacyProfile)
	items := buildChartCandidates(chartTracks, legacyProfile, ci)
	out := make([]candidate, 0, len(items))
	for _, cand := range items {
		if ci.isExcluded(cand, legacyProfile) {
			continue
		}
		cand.bucket = domain.RecoBucketColdStart
		out = append(out, cand)
	}
	return out
}

func (g *CandidateGenerator) buildGraphCandidates(
	data Dataset,
	profile Stage4TasteProfile,
	session SessionSnapshot,
	ci catalogIndex,
	now, freshAfter time.Time,
) []candidate {
	byKey := make(map[string]candidate)
	seedSet := stage4SeedSet(profile, session)

	for _, edge := range data.SimilarEdges {
		if edge.Provider != domain.RecoProviderYTRelated && edge.Provider != domain.RecoProviderDeezer {
			continue
		}
		if !edgeIsFresh(edge, freshAfter) {
			continue
		}
		if _, isSeed := seedSet[edge.SourceTrackID]; !isSeed {
			continue
		}
		canonical, hasCanonical := ci.resolveEdgeTarget(edge)
		var canonicalPtr *TrackRecord
		if hasCanonical {
			copyTrack := canonical
			canonicalPtr = &copyTrack
		}
		cand, ok := candidateFromEdge(edge, canonicalPtr, domain.RecoBucketGraphDiscovery)
		if !ok {
			continue
		}
		cand.similarity = clamp01(edge.MatchScore)
		if cand.similarity <= 0 {
			cand.similarity = 0.5
		}
		cand.seedIDs = mergeSeedIDs(cand.seedIDs, edge.SourceTrackID)
		key := candidatePoolKey(cand)
		if _, served := session.ServedKeys[key]; served {
			continue
		}
		if existing, exists := byKey[key]; exists {
			if cand.similarity > existing.similarity {
				existing.similarity = cand.similarity
			}
			existing.seedIDs = mergeSeedIDs(existing.seedIDs, cand.seedIDs...)
			if existing.trackID == nil && cand.trackID != nil {
				existing.trackID = cand.trackID
				existing.sources = copySources(cand.sources)
				existing.genres = append([]string(nil), cand.genres...)
				existing.artistID = cand.artistID
			}
			byKey[key] = existing
			continue
		}
		byKey[key] = cand
	}

	out := make([]candidate, 0, len(byKey))
	for _, cand := range byKey {
		cand.bucket = domain.RecoBucketGraphDiscovery
		out = append(out, cand)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].similarity != out[j].similarity {
			return out[i].similarity > out[j].similarity
		}
		return candidateSortLess(out[i], out[j])
	})
	_ = now
	return out
}

func stage4SeedSet(profile Stage4TasteProfile, session SessionSnapshot) map[uuid.UUID]struct{} {
	seedSet := make(map[uuid.UUID]struct{})
	for _, id := range profile.RecentSeeds {
		if id != uuid.Nil {
			seedSet[id] = struct{}{}
		}
	}
	for _, id := range session.Seeds {
		if id != uuid.Nil {
			seedSet[id] = struct{}{}
		}
	}
	for id := range profile.FavoriteTrackIDs {
		if id != uuid.Nil {
			seedSet[id] = struct{}{}
		}
	}
	return seedSet
}

func (g *CandidateGenerator) buildSecondLevelGraphCandidates(
	data Dataset,
	profile Stage4TasteProfile,
	session SessionSnapshot,
	ci catalogIndex,
	now, freshAfter time.Time,
) []candidate {
	seedSet := stage4SeedSet(profile, session)
	type levelOneInfo struct {
		similarity float64
		seeds      []uuid.UUID
	}
	firstLevel := make(map[uuid.UUID]*levelOneInfo)

	for _, edge := range data.SimilarEdges {
		if edge.Provider != domain.RecoProviderYTRelated && edge.Provider != domain.RecoProviderDeezer {
			continue
		}
		if !edgeIsFresh(edge, freshAfter) {
			continue
		}
		if _, isSeed := seedSet[edge.SourceTrackID]; !isSeed {
			continue
		}
		canonical, ok := ci.resolveEdgeTarget(edge)
		if !ok || canonical.ID == uuid.Nil {
			continue
		}
		similarity := clamp01(edge.MatchScore)
		if similarity <= 0 {
			similarity = 0.5
		}
		info := firstLevel[canonical.ID]
		if info == nil {
			info = &levelOneInfo{}
			firstLevel[canonical.ID] = info
		}
		if similarity > info.similarity {
			info.similarity = similarity
		}
		info.seeds = mergeSeedIDs(info.seeds, edge.SourceTrackID)
	}

	byKey := make(map[string]candidate)
	for _, edge := range data.SimilarEdges {
		if edge.Provider != domain.RecoProviderYTRelated && edge.Provider != domain.RecoProviderDeezer {
			continue
		}
		if !edgeIsFresh(edge, freshAfter) {
			continue
		}
		if _, isSeed := seedSet[edge.SourceTrackID]; isSeed {
			continue
		}
		info := firstLevel[edge.SourceTrackID]
		if info == nil {
			continue
		}
		canonical, hasCanonical := ci.resolveEdgeTarget(edge)
		var canonicalPtr *TrackRecord
		if hasCanonical {
			if _, isSeed := seedSet[canonical.ID]; isSeed {
				continue
			}
			if _, isFavorite := profile.FavoriteTrackIDs[canonical.ID]; isFavorite {
				continue
			}
			copyTrack := canonical
			canonicalPtr = &copyTrack
		}
		cand, ok := candidateFromEdge(edge, canonicalPtr, domain.RecoBucketGraphDiscovery)
		if !ok {
			continue
		}
		edgeSimilarity := clamp01(edge.MatchScore)
		if edgeSimilarity <= 0 {
			edgeSimilarity = 0.5
		}
		parentSimilarity := info.similarity
		if parentSimilarity <= 0 {
			parentSimilarity = 0.5
		}
		cand.similarity = clamp01(edgeSimilarity * parentSimilarity)
		if cand.similarity <= 0 {
			cand.similarity = 0.25
		}
		cand.seedIDs = mergeSeedIDs(
			mergeSeedIDs(nil, info.seeds...),
			edge.SourceTrackID,
		)
		key := candidatePoolKey(cand)
		if _, served := session.ServedKeys[key]; served {
			continue
		}
		if existing, exists := byKey[key]; exists {
			if cand.similarity > existing.similarity {
				existing.similarity = cand.similarity
			}
			existing.seedIDs = mergeSeedIDs(existing.seedIDs, cand.seedIDs...)
			if existing.trackID == nil && cand.trackID != nil {
				existing.trackID = cand.trackID
				existing.sources = copySources(cand.sources)
				existing.genres = append([]string(nil), cand.genres...)
				existing.artistID = cand.artistID
			}
			byKey[key] = existing
			continue
		}
		byKey[key] = cand
	}

	out := make([]candidate, 0, len(byKey))
	for _, cand := range byKey {
		cand.bucket = domain.RecoBucketGraphDiscovery
		out = append(out, cand)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].similarity != out[j].similarity {
			return out[i].similarity > out[j].similarity
		}
		return candidateSortLess(out[i], out[j])
	})
	_ = now
	return out
}

func (g *CandidateGenerator) buildAdjacentGenreCandidates(
	data Dataset,
	profile Stage4TasteProfile,
	session SessionSnapshot,
	ci catalogIndex,
	legacyProfile TasteProfile,
	base []candidate,
	secondLevel []candidate,
	now time.Time,
) []candidate {
	adjacentGenres := make(map[string]struct{})
	collect := func(items []candidate) {
		for _, cand := range items {
			if len(cand.genres) == 0 {
				continue
			}
			for _, genre := range cand.genres {
				if _, top := profile.TopGenres[genre]; top {
					continue
				}
				adjacentGenres[genre] = struct{}{}
			}
		}
	}
	for _, cand := range base {
		if cand.bucket == domain.RecoBucketGraphDiscovery {
			collect([]candidate{cand})
		}
	}
	collect(secondLevel)
	if len(adjacentGenres) == 0 {
		return []candidate{}
	}

	out := make([]candidate, 0)
	for _, track := range data.Tracks {
		cand := candidateFromRecord(
			track,
			domain.RecoBucketExploration,
			domain.RecoProviderNone,
			0,
			"",
		)
		if _, served := session.ServedKeys[candidatePoolKey(cand)]; served {
			continue
		}
		matched := false
		for _, genre := range cand.genres {
			if _, adjacent := adjacentGenres[genre]; adjacent {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		if ci.isExcluded(cand, legacyProfile) {
			continue
		}
		cand.score = math.Max(track.Popularity, 0) + 1
		cand.similarity = 0.2
		out = append(out, cand)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].score != out[j].score {
			return out[i].score > out[j].score
		}
		return candidateSortLess(out[i], out[j])
	})
	_ = now
	return out
}

func (g *CandidateGenerator) buildContentCandidates(
	data Dataset,
	profile Stage4TasteProfile,
	session SessionSnapshot,
	ci catalogIndex,
) []candidate {
	maxGenre := maxPositiveWeight(profile.GenreScores)
	maxArtist := maxPositiveWeight(profile.ArtistScores)
	if maxGenre <= 0 && maxArtist <= 0 {
		return []candidate{}
	}
	out := make([]candidate, 0, len(data.Tracks))
	for _, track := range data.Tracks {
		cand := candidateFromRecord(
			track,
			domain.RecoBucketFamiliar,
			domain.RecoProviderNone,
			0,
			"",
		)
		if _, served := session.ServedKeys[candidatePoolKey(cand)]; served {
			continue
		}
		var genreScore float64
		for _, genre := range cand.genres {
			if weight := profile.GenreScores[genre]; weight > 0 && maxGenre > 0 {
				genreScore += weight / maxGenre
			}
		}
		if len(cand.genres) > 0 {
			genreScore /= float64(len(cand.genres))
		}
		var artistScore float64
		if artistKey := trackArtistKey(track); artistKey != "" {
			if weight := profile.ArtistScores[artistKey]; weight > 0 && maxArtist > 0 {
				artistScore = weight / maxArtist
			}
		}
		if genreScore <= 0 && artistScore <= 0 {
			continue
		}
		cand.score = 0.65*genreScore + 0.35*artistScore
		out = append(out, cand)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].score != out[j].score {
			return out[i].score > out[j].score
		}
		return candidateSortLess(out[i], out[j])
	})
	_ = ci
	return out
}

func (g *CandidateGenerator) buildExplorationCandidates(
	data Dataset,
	profile Stage4TasteProfile,
	session SessionSnapshot,
	ci catalogIndex,
	graph []candidate,
	now time.Time,
) ([]candidate, map[string]struct{}) {
	adjacentGenres := make(map[string]struct{})
	for _, cand := range graph {
		for _, genre := range cand.genres {
			if _, top := profile.TopGenres[genre]; !top {
				adjacentGenres[genre] = struct{}{}
			}
		}
	}

	otherPopularity := make(map[uuid.UUID]float64)
	for _, reaction := range data.Reactions {
		if reaction.UserID == data.UserID || reaction.UserID == uuid.Nil {
			continue
		}
		if reaction.Reaction == domain.ReactionLike {
			otherPopularity[reaction.TrackID] += 1
		}
	}
	for _, event := range data.Events {
		if event.UserID == data.UserID || event.UserID == uuid.Nil {
			continue
		}
		switch domain.NormalizeEventType(event.EventType) {
		case domain.EventPlayComplete:
			otherPopularity[event.TrackID] += 0.5
		case domain.EventRepeat:
			otherPopularity[event.TrackID] += 0.75
		case domain.EventLike, domain.EventAddToPlaylist:
			otherPopularity[event.TrackID] += 1
		}
	}

	out := make([]candidate, 0, len(data.Tracks))
	for _, track := range data.Tracks {
		if _, listened := profile.ListenedTrackIDs[track.ID]; listened {
			continue
		}
		cand := candidateFromRecord(
			track,
			domain.RecoBucketExploration,
			domain.RecoProviderNone,
			0,
			"",
		)
		if _, served := session.ServedKeys[candidatePoolKey(cand)]; served {
			continue
		}
		score := math.Max(track.Popularity, 0) + otherPopularity[track.ID]
		for _, genre := range cand.genres {
			if _, adjacent := adjacentGenres[genre]; adjacent {
				score += 2
				break
			}
		}
		if track.ReleaseYear > 0 && now.Year()-track.ReleaseYear <= 2 {
			score += 0.5
		}
		if !track.UpdatedAt.IsZero() && now.Sub(track.UpdatedAt) <= 30*24*time.Hour {
			score += 0.25
		}
		cand.score = score
		cand.similarity = 0
		out = append(out, cand)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].score != out[j].score {
			return out[i].score > out[j].score
		}
		return candidateSortLess(out[i], out[j])
	})
	_ = ci
	return out, adjacentGenres
}

func legacyFilterProfile(profile Stage4TasteProfile) TasteProfile {
	return TasteProfile{
		TrackScores:          profile.TrackScores,
		ArtistScores:         profile.ArtistScores,
		LikedTrackIDs:        profile.LikedTrackIDs,
		DislikedTrackIDs:     profile.DislikedTrackIDs,
		DislikedArtistKeys:   profile.DislikedArtistKeys,
		DislikedSongKeys:     profile.DislikedSongKeys,
		DislikedExternalIDs:  profile.DislikedExternalIDs,
		FavoriteTrackIDs:     profile.FavoriteTrackIDs,
		ListenedTrackIDs:     profile.ListenedTrackIDs,
		RecentPlayedTrackIDs: profile.RecentPlayedTrackIDs,
		PenalizedArtists:     make(map[string]struct{}),
		PositiveEventCount:   profile.PositiveEventCount,
		Now:                  profile.Now,
	}
}

func candidatePoolKey(c candidate) string {
	if c.key != "" {
		return c.key
	}
	return candidateIdentityKey(c.trackID, c.artist, c.title, c.provider, c.externalID)
}

func maxPositiveWeight(values map[string]float64) float64 {
	maxValue := 0.0
	for _, value := range values {
		if value > maxValue {
			maxValue = value
		}
	}
	return maxValue
}

func clamp01(value float64) float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
		return 0
	}
	if value > 1 {
		return 1
	}
	return value
}
