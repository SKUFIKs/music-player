package domain

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
)

const (
	DefaultWaveLimit              = 20
	MaxWaveLimit                  = 50
	DefaultRecoStatsDays          = 7
	MaxRecoStatsDays              = 365
	RecoProfileHorizonDays        = 90
	RecoDecayLambda               = 0.03
	RecoRecentPlayedHours         = 48
	RecoRecentServedCooldownHours = 2
	RecoFamiliarUnplayedHours     = 24 * 7
	RecoSkipWindowMinutes         = 15
	RecoSkipPenaltyMultiplier     = 0.2
	RecoColdStartMinPositive      = 3
	RecoAntiClumpWindow           = 4
	DefaultRecoCacheTTLDays       = 14
	RecoMaxRelatedItems           = 15
	RecoMinRelatedDurationSec     = 60
	RecoMaxRelatedDurationSec     = 600
)

// RecommendationSettings are runtime-tunable knobs of the wave engine.
type RecommendationSettings struct {
	GraphDiscoveryWeight  int
	FamiliarWeight        int
	SocialWeight          int
	ExplorationWeight     int
	DecayLambda           float64
	ProfileHorizonDays    int
	RecentPlayedHours     int
	FamiliarUnplayedHours int
	SkipWindowMinutes     int
	SkipPenaltyMultiplier float64
	ColdStartMinPositive  int
	AntiClumpWindow       int
	UpdatedAt             time.Time
	UpdatedByUsername     string
}

// DefaultRecommendationSettings returns the effective defaults used when no
// persisted override exists.
func DefaultRecommendationSettings() RecommendationSettings {
	return RecommendationSettings{
		GraphDiscoveryWeight:  4,
		FamiliarWeight:        3,
		SocialWeight:          2,
		ExplorationWeight:     1,
		DecayLambda:           RecoDecayLambda,
		ProfileHorizonDays:    RecoProfileHorizonDays,
		RecentPlayedHours:     RecoRecentPlayedHours,
		FamiliarUnplayedHours: RecoFamiliarUnplayedHours,
		SkipWindowMinutes:     RecoSkipWindowMinutes,
		SkipPenaltyMultiplier: RecoSkipPenaltyMultiplier,
		ColdStartMinPositive:  RecoColdStartMinPositive,
		AntiClumpWindow:       RecoAntiClumpWindow,
	}
}

// Validate checks recommendation settings before persistence or engine use.
func (s RecommendationSettings) Validate() error {
	var problems []string
	weightChecks := []struct {
		name  string
		value int
	}{
		{name: "graph_discovery_weight", value: s.GraphDiscoveryWeight},
		{name: "familiar_weight", value: s.FamiliarWeight},
		{name: "social_weight", value: s.SocialWeight},
		{name: "exploration_weight", value: s.ExplorationWeight},
	}
	for _, check := range weightChecks {
		if check.value < 0 || check.value > 100 {
			problems = append(problems, fmt.Sprintf("%s must be between 0 and 100", check.name))
		}
	}
	if s.GraphDiscoveryWeight+s.FamiliarWeight+s.SocialWeight+s.ExplorationWeight <= 0 {
		problems = append(problems, "at least one bucket weight must be positive")
	}
	if math.IsNaN(s.DecayLambda) || math.IsInf(s.DecayLambda, 0) || s.DecayLambda < 0 || s.DecayLambda > 1 {
		problems = append(problems, "decay_lambda must be between 0 and 1")
	}
	if s.ProfileHorizonDays < 1 || s.ProfileHorizonDays > 365 {
		problems = append(problems, "profile_horizon_days must be between 1 and 365")
	}
	if s.RecentPlayedHours < 1 || s.RecentPlayedHours > 720 {
		problems = append(problems, "recent_played_hours must be between 1 and 720")
	}
	if s.FamiliarUnplayedHours < 1 || s.FamiliarUnplayedHours > 2160 {
		problems = append(problems, "familiar_unplayed_hours must be between 1 and 2160")
	}
	if s.SkipWindowMinutes < 1 || s.SkipWindowMinutes > 1440 {
		problems = append(problems, "skip_window_minutes must be between 1 and 1440")
	}
	if math.IsNaN(s.SkipPenaltyMultiplier) || math.IsInf(s.SkipPenaltyMultiplier, 0) ||
		s.SkipPenaltyMultiplier < 0 || s.SkipPenaltyMultiplier > 1 {
		problems = append(problems, "skip_penalty_multiplier must be between 0 and 1")
	}
	if s.ColdStartMinPositive < 0 || s.ColdStartMinPositive > 100 {
		problems = append(problems, "cold_start_min_positive must be between 0 and 100")
	}
	if s.AntiClumpWindow < 0 || s.AntiClumpWindow > 20 {
		problems = append(problems, "anti_clump_window must be between 0 and 20")
	}
	if len(problems) > 0 {
		return fmt.Errorf("%w: %s", ErrValidation, strings.Join(problems, "; "))
	}
	return nil
}

// IsZero reports whether settings were not populated (zero-value fake/test).
func (s RecommendationSettings) IsZero() bool {
	return s == (RecommendationSettings{})
}

// RecoBucket is the recommendation bucket stored in recommendation_impressions.
type RecoBucket string

const (
	RecoBucketGraphDiscovery RecoBucket = "graph_discovery"
	RecoBucketFamiliar       RecoBucket = "familiar"
	RecoBucketSocial         RecoBucket = "social"
	RecoBucketExploration    RecoBucket = "exploration"
	RecoBucketColdStart      RecoBucket = "cold_start"
)

func (b RecoBucket) Valid() bool {
	switch b {
	case RecoBucketGraphDiscovery,
		RecoBucketFamiliar,
		RecoBucketSocial,
		RecoBucketExploration,
		RecoBucketColdStart:
		return true
	default:
		return false
	}
}

// RecoProvider is the graph provider stored alongside an impression.
type RecoProvider string

const (
	RecoProviderYTRelated    RecoProvider = "yt_related"
	RecoProviderDeezer       RecoProvider = "deezer"
	RecoProviderCooccurrence RecoProvider = "cooccurrence"
	RecoProviderSocial       RecoProvider = "social"
	RecoProviderChart        RecoProvider = "chart"
	RecoProviderNone         RecoProvider = "none"
)

func (p RecoProvider) Valid() bool {
	switch p {
	case RecoProviderYTRelated,
		RecoProviderDeezer,
		RecoProviderCooccurrence,
		RecoProviderSocial,
		RecoProviderChart,
		RecoProviderNone:
		return true
	default:
		return false
	}
}

// RecommendationImpression is a single served recommendation recorded for
// attribution and aggregate quality statistics.
type RecommendationImpression struct {
	ID             uuid.UUID
	BatchID        uuid.UUID
	UserID         uuid.UUID
	TrackID        *uuid.UUID
	Artist         string
	Title          string
	SourceBucket   RecoBucket
	GraphProvider  RecoProvider
	RankPosition   int
	PredictedScore float64
	ShownAt        time.Time
}

// RecommendationItem is one item returned by GET /recommendations/wave.
type RecommendationItem struct {
	RecommendationID uuid.UUID
	TrackID          *uuid.UUID
	Artist           string
	Title            string
	DurationSec      int
	CoverURL         string
	SourceBucket     RecoBucket
	GraphProvider    RecoProvider
	Sources          []TrackSource
	PredictedScore   float64
}

// RecommendationWave is a generated set of recommendations and its batch id.
type RecommendationWave struct {
	BatchID   uuid.UUID
	SessionID string
	ColdStart bool
	Items     []RecommendationItem
}

// RecoAttribution describes whether an event or reaction was successfully
// attributed to a recommendation impression.
type RecoAttribution struct {
	Valid    bool
	Bucket   RecoBucket
	Provider RecoProvider
}

// SimilarTrackEdge is the expanded form of a similar_tracks_cache row.
type SimilarTrackEdge struct {
	SourceTrackID     uuid.UUID
	TargetArtist      string
	TargetTitle       string
	MatchScore        float64
	Provider          RecoProvider
	FetchedAt         time.Time
	TargetExternalID  string
	TargetDurationSec int
	TargetCoverURL    string
}

// ArtistRelation is a row in artist_relations_cache.
type ArtistRelation struct {
	SourceArtistNorm string
	TargetArtist     string
	TargetArtistNorm string
	DeezerArtistID   int64
	MatchScore       float64
	FetchedAt        time.Time
}

// RelatedTrackInput is one crowd-sourced related item sent by a client.
type RelatedTrackInput struct {
	ExternalID  string
	Artist      string
	Title       string
	DurationSec int
	CoverURL    string
}

func (in RelatedTrackInput) Validate() error {
	var problems []string
	if strings.TrimSpace(in.ExternalID) == "" {
		problems = append(problems, "external_id is required")
	}
	if strings.TrimSpace(in.Artist) == "" {
		problems = append(problems, "artist is required")
	}
	if strings.TrimSpace(in.Title) == "" {
		problems = append(problems, "title is required")
	}
	if in.DurationSec < RecoMinRelatedDurationSec || in.DurationSec > RecoMaxRelatedDurationSec {
		problems = append(
			problems,
			fmt.Sprintf("duration_sec must be between %d and %d", RecoMinRelatedDurationSec, RecoMaxRelatedDurationSec),
		)
	}
	if len(problems) > 0 {
		return fmt.Errorf("%w: %s", ErrValidation, strings.Join(problems, "; "))
	}
	return nil
}

// IngestRelatedInput is the request body of POST /tracks/{id}/related.
type IngestRelatedInput struct {
	Provider RecoProvider
	Items    []RelatedTrackInput
}

func (in IngestRelatedInput) Validate() error {
	var problems []string
	if in.Provider != RecoProviderYTRelated {
		problems = append(problems, "provider must be yt_related")
	}
	if len(in.Items) < 1 || len(in.Items) > RecoMaxRelatedItems {
		problems = append(problems, fmt.Sprintf("items must contain between 1 and %d entries", RecoMaxRelatedItems))
	}
	for i, item := range in.Items {
		if err := item.Validate(); err != nil {
			problems = append(problems, fmt.Sprintf("items[%d]: %s", i, err))
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("%w: %s", ErrValidation, strings.Join(problems, "; "))
	}
	return nil
}

// RecoStatsGroup is one source_bucket/graph_provider aggregate.
type RecoStatsGroup struct {
	SourceBucket   RecoBucket
	GraphProvider  RecoProvider
	Impressions    int
	PlayComplete   int
	Skips          int
	Likes          int
	Dislikes       int
	CompletionRate float64
	SkipRate       float64
	LikeRate       float64
}

// RecoStats is the admin recommendation quality report.
type RecoStats struct {
	GeneratedAt time.Time
	Period      AdminPeriod
	Days        int
	Summary     RecoStatsSummary
	Daily       []RecoDailyStat
	Groups      []RecoStatsGroup
	TopTracks   []RecoTopTrackStat
}

// RecoStatsSummary is the overall quality aggregate for served impressions.
type RecoStatsSummary struct {
	Impressions    int
	UniqueUsers    int
	UniqueTracks   int
	PlayComplete   int
	Skips          int
	Likes          int
	Dislikes       int
	CompletionRate float64
	SkipRate       float64
	LikeRate       float64
}

// RecoDailyStat is recommendation quality for one UTC calendar day.
type RecoDailyStat struct {
	Date         string
	Impressions  int
	PlayComplete int
	Skips        int
	Likes        int
	Dislikes     int
}

// RecoTopTrackStat aggregates recommendation outcomes for one track.
type RecoTopTrackStat struct {
	TrackID        *uuid.UUID
	Artist         string
	Title          string
	Impressions    int
	PlayComplete   int
	Skips          int
	Likes          int
	Dislikes       int
	CompletionRate float64
	SkipRate       float64
	LikeRate       float64
	AverageRank    float64
}

// ValidateWaveLimit validates the wave limit query parameter.
func ValidateWaveLimit(limit int) error {
	if limit < 1 || limit > MaxWaveLimit {
		return fmt.Errorf("%w: limit must be between 1 and %d", ErrValidation, MaxWaveLimit)
	}
	return nil
}

// ValidateRecoStatsDays validates the admin stats days query parameter.
func ValidateRecoStatsDays(days int) error {
	if days < 1 || days > MaxRecoStatsDays {
		return fmt.Errorf("%w: days must be between 1 and %d", ErrValidation, MaxRecoStatsDays)
	}
	return nil
}

// NormalizeArtist returns a stable case- and whitespace-insensitive key.
func NormalizeArtist(artist string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(artist))), " ")
}

var songKeyNoiseWords = map[string]struct{}{
	"official":   {},
	"video":      {},
	"audio":      {},
	"lyrics":     {},
	"lyric":      {},
	"hd":         {},
	"4k":         {},
	"remastered": {},
	"remaster":   {},
	"radio":      {},
	"edit":       {},
	"version":    {},
	"feat":       {},
	"ft":         {},
	"prod":       {},
}

// NormalizeSongKey builds a stable, metadata-tolerant song identity from the
// artist and title pair. Bracket contents are removed, noise words are dropped
// and each side is emitted as sorted unique alphanumeric tokens separated by a
// pipe.
func NormalizeSongKey(artist, title string) string {
	artistKey := sortedSongKeyTokens(artist)
	titleKey := sortedSongKeyTokens(title)
	if artistKey == "" && titleKey == "" {
		return ""
	}
	return artistKey + "|" + titleKey
}

func sortedSongKeyTokens(value string) string {
	cleaned := stripSongKeyBrackets(value)
	var builder strings.Builder
	lastSpace := true
	for _, r := range strings.ToLower(cleaned) {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			builder.WriteRune(r)
			lastSpace = false
			continue
		}
		if !lastSpace {
			builder.WriteByte(' ')
			lastSpace = true
		}
	}
	fields := strings.Fields(builder.String())
	if len(fields) == 0 {
		return ""
	}
	seen := make(map[string]struct{}, len(fields))
	tokens := make([]string, 0, len(fields))
	for _, field := range fields {
		if _, noise := songKeyNoiseWords[field]; noise {
			continue
		}
		if _, exists := seen[field]; exists {
			continue
		}
		seen[field] = struct{}{}
		tokens = append(tokens, field)
	}
	sort.Strings(tokens)
	return strings.Join(tokens, " ")
}

func stripSongKeyBrackets(value string) string {
	var builder strings.Builder
	stack := make([]rune, 0, 2)
	for _, r := range value {
		switch r {
		case '(', '[', '{':
			stack = append(stack, matchingCloseBracket(r))
			continue
		case ')', ']', '}':
			if len(stack) > 0 && stack[len(stack)-1] == r {
				stack = stack[:len(stack)-1]
			}
			continue
		}
		if len(stack) == 0 {
			builder.WriteRune(r)
		}
	}
	return builder.String()
}

func matchingCloseBracket(open rune) rune {
	switch open {
	case '(':
		return ')'
	case '[':
		return ']'
	default:
		return '}'
	}
}
