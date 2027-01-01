package domain

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	DefaultWaveLimit          = 20
	MaxWaveLimit              = 50
	DefaultRecoStatsDays      = 7
	MaxRecoStatsDays          = 365
	RecoProfileHorizonDays    = 90
	RecoDecayLambda           = 0.03
	RecoRecentPlayedHours     = 48
	RecoFamiliarUnplayedHours = 24 * 7
	RecoSkipWindowMinutes     = 15
	RecoSkipPenaltyMultiplier = 0.2
	RecoColdStartMinPositive  = 3
	RecoAntiClumpWindow       = 4
	DefaultRecoCacheTTLDays   = 14
	RecoMaxRelatedItems       = 15
	RecoMinRelatedDurationSec = 60
	RecoMaxRelatedDurationSec = 600
)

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
	Days   int
	Groups []RecoStatsGroup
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
