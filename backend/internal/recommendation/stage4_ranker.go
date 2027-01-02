package recommendation

import (
	"math"
	"math/rand"
	"sort"
	"strings"
	"sync"
	"time"

	"music-player-backend/internal/domain"
)

// Stage4ScoreComponents are the normalized inputs of the Stage 4 score.
type Stage4ScoreComponents struct {
	GenreMatch   float64
	ArtistWeight float64
	Similarity   float64
	BaseScore    float64
	FinalScore   float64
}

// TrackRanker performs hard filtering, scoring, jitter and anti-clump
// re-ranking for the Stage 4 candidate pool.
type TrackRanker struct {
	cfg      Stage4Config
	mu       sync.Mutex
	rng      *rand.Rand
	jitterFn func() float64
}

func NewTrackRanker(cfg Stage4Config) *TrackRanker {
	return &TrackRanker{
		cfg: cfg.withDefaults(),
		rng: rand.New(rand.NewSource(time.Now().UnixNano())),
	}
}

// SetJitter overrides randomness for deterministic tests.
func (r *TrackRanker) SetJitter(fn func() float64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.jitterFn = fn
}

// Rank applies hard filters, computes the 0.4/0.3/0.3 score with jitter and
// returns at most limit items after diversity re-ranking.
func (r *TrackRanker) Rank(
	pool []candidate,
	profile Stage4TasteProfile,
	session SessionSnapshot,
	limit int,
	now time.Time,
) []candidate {
	if limit <= 0 || len(pool) == 0 {
		return []candidate{}
	}
	cfg := r.cfg
	if cfg.PoolSize <= 0 {
		cfg = cfg.withDefaults()
	}
	if now.IsZero() {
		now = profile.Now
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	now = now.UTC()

	scored := make([]candidate, 0, len(pool))
	seen := make(map[string]struct{}, len(pool))
	for _, cand := range pool {
		if stage4Excluded(cand, profile, session) {
			continue
		}
		key := candidatePoolKey(cand)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		components := r.ComputeScore(cand, profile, session, cfg)
		cand.score = components.FinalScore
		scored = append(scored, cand)
	}
	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		return candidateSortLess(scored[i], scored[j])
	})

	window := cfg.AntiClumpWindow
	if window < 1 {
		window = 4
	}
	selected := make([]candidate, 0, limit)
	used := make([]bool, len(scored))
	for len(selected) < limit && len(selected) < len(scored) {
		picked := -1
		for i, cand := range scored {
			if used[i] {
				continue
			}
			if stage4ArtistBlocked(cand, selected, window) {
				continue
			}
			picked = i
			break
		}
		if picked == -1 {
			for i := range scored {
				if !used[i] {
					picked = i
					break
				}
			}
		}
		if picked == -1 {
			break
		}
		used[picked] = true
		selected = append(selected, scored[picked])
	}
	return selected
}

// ComputeScore computes normalized components, session multipliers and jitter.
func (r *TrackRanker) ComputeScore(
	cand candidate,
	profile Stage4TasteProfile,
	session SessionSnapshot,
	cfg Stage4Config,
) Stage4ScoreComponents {
	genreMatch := stage4GenreMatch(cand, profile, session)
	artistWeight := stage4ArtistWeight(cand, profile)
	similarity := clamp01(cand.similarity)
	similarity *= stage4SeedPenalty(cand, session)
	base := cfg.GenreWeight*genreMatch +
		cfg.ArtistWeight*artistWeight +
		cfg.SimilarityWeight*similarity
	base *= sessionArtistPenaltyOrDefault(cand, session)
	final := base
	if cfg.JitterFraction > 0 {
		random := r.randomUnit()
		final = base * (1 + cfg.JitterFraction*(2*random-1))
	}
	if final < 0 {
		final = 0
	}
	return Stage4ScoreComponents{
		GenreMatch:   genreMatch,
		ArtistWeight: artistWeight,
		Similarity:   similarity,
		BaseScore:    base,
		FinalScore:   final,
	}
}

func stage4Excluded(
	cand candidate,
	profile Stage4TasteProfile,
	session SessionSnapshot,
) bool {
	if _, served := session.ServedKeys[candidatePoolKey(cand)]; served {
		return true
	}
	if cand.trackID != nil {
		if _, disliked := profile.DislikedTrackIDs[*cand.trackID]; disliked {
			return true
		}
		if _, recent := profile.RecentPlayedTrackIDs[*cand.trackID]; recent {
			return true
		}
	}
	for _, artistKey := range []string{
		normalizeArtistKey(cand.artistID),
		domain.NormalizeArtist(cand.artist),
	} {
		if artistKey == "" {
			continue
		}
		if _, disliked := profile.DislikedArtistKeys[artistKey]; disliked {
			return true
		}
	}
	if songKey := NormalizeSongKey(cand.artist, cand.title); songKey != "" {
		if _, disliked := profile.DislikedSongKeys[songKey]; disliked {
			return true
		}
	}
	if externalID := strings.TrimSpace(cand.externalID); externalID != "" {
		if _, disliked := profile.DislikedExternalIDs[externalID]; disliked {
			return true
		}
	}
	for _, source := range cand.sources {
		if sourceID := strings.TrimSpace(source.ExternalID); sourceID != "" {
			if _, disliked := profile.DislikedExternalIDs[sourceID]; disliked {
				return true
			}
		}
	}
	return false
}

func stage4GenreMatch(
	cand candidate,
	profile Stage4TasteProfile,
	session SessionSnapshot,
) float64 {
	if len(cand.genres) == 0 || len(profile.TopGenres) == 0 {
		return 0
	}
	total := 0.0
	for _, weight := range profile.TopGenres {
		if weight > 0 {
			total += weight
		}
	}
	if total <= 0 {
		return 0
	}
	matched := 0.0
	for _, genre := range cand.genres {
		weight := profile.TopGenres[genre]
		if weight <= 0 {
			continue
		}
		multiplier := 1.0
		if boost := session.GenreBoosts[genre]; boost > 0 {
			multiplier *= boost
		}
		if penalty := session.GenrePenalties[genre]; penalty > 0 {
			multiplier *= penalty
		}
		matched += weight * multiplier
	}
	return clamp01(matched / total)
}

func stage4ArtistWeight(cand candidate, profile Stage4TasteProfile) float64 {
	maxWeight := maxPositiveWeight(profile.TopArtists)
	if maxWeight <= 0 {
		return 0
	}
	artistKey := normalizeArtistKey(cand.artistID)
	if artistKey == "" {
		artistKey = domain.NormalizeArtist(cand.artist)
	}
	weight := profile.TopArtists[artistKey]
	if weight <= 0 {
		return 0
	}
	return clamp01(weight / maxWeight)
}

func sessionArtistPenalty(cand candidate, session SessionSnapshot) float64 {
	if len(session.ArtistPenalties) == 0 {
		return 0
	}
	keys := []string{
		normalizeArtistKey(cand.artistID),
		domain.NormalizeArtist(cand.artist),
	}
	best := 0.0
	for _, key := range keys {
		if key == "" {
			continue
		}
		if penalty := session.ArtistPenalties[key]; penalty > 0 && (best == 0 || penalty < best) {
			best = penalty
		}
	}
	return best
}

func sessionArtistPenaltyOrDefault(cand candidate, session SessionSnapshot) float64 {
	if penalty := sessionArtistPenalty(cand, session); penalty > 0 {
		return penalty
	}
	return 1
}

func stage4SeedPenalty(cand candidate, session SessionSnapshot) float64 {
	if len(cand.seedIDs) == 0 || len(session.SeedPenalties) == 0 {
		return 1
	}
	multiplier := 1.0
	for _, seedID := range cand.seedIDs {
		penalty := session.SeedPenalties[seedID]
		if penalty <= 0 || penalty > 1 {
			continue
		}
		multiplier *= penalty
	}
	if multiplier < 0 {
		return 0
	}
	return multiplier
}

func stage4ArtistBlocked(cand candidate, selected []candidate, window int) bool {
	artistKey := stage4ArtistKey(cand)
	if artistKey == "" {
		return false
	}
	start := len(selected) - (window - 1)
	if start < 0 {
		start = 0
	}
	for i := start; i < len(selected); i++ {
		if stage4ArtistKey(selected[i]) == artistKey {
			return true
		}
	}
	return false
}

func stage4ArtistKey(cand candidate) string {
	if key := normalizeArtistKey(cand.artistID); key != "" {
		return key
	}
	return domain.NormalizeArtist(cand.artist)
}

func (r *TrackRanker) randomUnit() float64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.jitterFn != nil {
		value := r.jitterFn()
		if math.IsNaN(value) || value < 0 {
			return 0
		}
		if value > 1 {
			return 1
		}
		return value
	}
	if r.rng == nil {
		r.rng = rand.New(rand.NewSource(time.Now().UnixNano()))
	}
	return r.rng.Float64()
}
