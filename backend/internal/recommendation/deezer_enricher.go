package recommendation

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

const (
	maxDeezerTopArtists        = 3
	maxDeezerRelatedArtists    = 3
	maxDeezerTracksPerArtist   = 3
	deezerEnrichmentDefaultTTL = domain.DefaultRecoCacheTTLDays * 24 * time.Hour
)

// ArtistRelationCache stores artist_relations_cache rows.
type ArtistRelationCache interface {
	ListArtistRelations(
		ctx context.Context,
		sourceArtistNorm string,
		freshAfter time.Time,
	) ([]domain.ArtistRelation, bool, error)
	SaveArtistRelations(ctx context.Context, relations []domain.ArtistRelation) error
}

// SimilarEdgeCache stores similar_tracks_cache rows.
type SimilarEdgeCache interface {
	UpsertSimilarEdges(ctx context.Context, edges []domain.SimilarTrackEdge) (int, error)
}

// DeezerEnrichmentStore combines the caches needed by the enricher.
type DeezerEnrichmentStore interface {
	ArtistRelationCache
	SimilarEdgeCache
}

// DeezerEnricher enriches the similar-track graph for a user's top artists.
// All failures are best-effort and never fail the wave.
type DeezerEnricher struct {
	client   *DeezerClient
	store    DeezerEnrichmentStore
	metrics  Metrics
	logger   *slog.Logger
	cacheTTL time.Duration
}

// NewDeezerEnricher creates a best-effort Deezer graph enricher.
func NewDeezerEnricher(
	client *DeezerClient,
	store DeezerEnrichmentStore,
	metrics Metrics,
	logger *slog.Logger,
) *DeezerEnricher {
	if metrics == nil {
		metrics = noopMetrics{}
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &DeezerEnricher{
		client:   client,
		store:    store,
		metrics:  metrics,
		logger:   logger,
		cacheTTL: deezerEnrichmentDefaultTTL,
	}
}

// SetCacheTTL configures the artist/similar cache TTL.
func (e *DeezerEnricher) SetCacheTTL(ttl time.Duration) {
	if e != nil && ttl > 0 {
		e.cacheTTL = ttl
	}
}

// Enrich fetches related artists and their top tracks for up to three top
// artists. Any external/cache error is swallowed after logging a safe stage
// marker.
func (e *DeezerEnricher) Enrich(ctx context.Context, data Dataset) error {
	if e == nil || e.client == nil || e.store == nil {
		return nil
	}

	now := data.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	ttl := e.cacheTTL
	if ttl <= 0 {
		ttl = deezerEnrichmentDefaultTTL
	}
	freshAfter := now.Add(-ttl)

	profile := BuildTasteProfile(data)
	topArtists := TopArtists(profile, maxDeezerTopArtists)
	if len(topArtists) == 0 {
		return nil
	}
	anchors := selectAnchorTracks(data, profile)
	if len(anchors) == 0 {
		return nil
	}

	for _, artistKey := range topArtists {
		if ctx.Err() != nil {
			return nil
		}
		anchorID, ok := anchors[artistKey]
		if !ok {
			continue
		}

		if hasFreshDeezerEdge(data.SimilarEdges, anchorID, freshAfter) {
			e.metrics.RecordCacheEvent("similar", "hit")
			continue
		}
		e.metrics.RecordCacheEvent("similar", "miss")

		rows, hit, err := e.store.ListArtistRelations(ctx, artistKey, freshAfter)
		if err != nil {
			e.logStageFailure("artist_cache")
			continue
		}
		if hit {
			e.metrics.RecordCacheEvent("artist", "hit")
		} else {
			e.metrics.RecordCacheEvent("artist", "miss")
		}

		var (
			selfID  int64
			cached  = make([]domain.ArtistRelation, 0)
			seenRel = make(map[string]struct{})
		)
		for _, row := range rows {
			if row.DeezerArtistID <= 0 {
				continue
			}
			if row.TargetArtistNorm == artistKey {
				selfID = row.DeezerArtistID
				continue
			}
			if row.TargetArtistNorm == "" {
				continue
			}
			if _, exists := seenRel[row.TargetArtistNorm]; exists {
				continue
			}
			seenRel[row.TargetArtistNorm] = struct{}{}
			cached = append(cached, row)
		}

		toSave := make([]domain.ArtistRelation, 0)
		if selfID == 0 {
			displayName := anchorArtistName(data, anchorID, artistKey)
			found, searchErr := e.client.SearchArtist(ctx, displayName)
			if searchErr != nil {
				e.logStageFailure("artist_search")
				continue
			}
			selfID = found.ID
			toSave = append(toSave, domain.ArtistRelation{
				SourceArtistNorm: artistKey,
				TargetArtist:     found.Name,
				TargetArtistNorm: artistKey,
				DeezerArtistID:   found.ID,
				MatchScore:       1,
				FetchedAt:        now,
			})
		}

		related := cached
		if len(related) == 0 {
			fetched, relErr := e.client.RelatedArtists(ctx, selfID)
			if relErr != nil {
				e.saveArtistRelations(ctx, toSave)
				e.logStageFailure("artist_related")
				continue
			}
			fetchedRelations := make([]domain.ArtistRelation, 0, maxDeezerRelatedArtists)
			seenFetched := make(map[string]struct{})
			for i, artist := range fetched {
				if artist.ID <= 0 {
					continue
				}
				norm := domain.NormalizeArtist(artist.Name)
				if norm == "" || norm == artistKey {
					continue
				}
				if _, exists := seenFetched[norm]; exists {
					continue
				}
				seenFetched[norm] = struct{}{}
				matchScore := 1 - float64(i)*0.1
				if matchScore < 0.1 {
					matchScore = 0.1
				}
				fetchedRelations = append(fetchedRelations, domain.ArtistRelation{
					SourceArtistNorm: artistKey,
					TargetArtist:     artist.Name,
					TargetArtistNorm: norm,
					DeezerArtistID:   artist.ID,
					MatchScore:       matchScore,
					FetchedAt:        now,
				})
				if len(fetchedRelations) >= maxDeezerRelatedArtists {
					break
				}
			}
			related = fetchedRelations
			toSave = append(toSave, fetchedRelations...)
		}
		e.saveArtistRelations(ctx, toSave)

		edges := make([]domain.SimilarTrackEdge, 0, len(related)*maxDeezerTracksPerArtist)
		for _, relation := range related {
			tracks, topErr := e.client.ArtistTopTracks(
				ctx,
				relation.DeezerArtistID,
				maxDeezerTracksPerArtist,
			)
			if topErr != nil {
				e.logStageFailure("artist_top")
				continue
			}
			for _, track := range tracks {
				artistName := strings.TrimSpace(track.ArtistName)
				if artistName == "" {
					artistName = strings.TrimSpace(relation.TargetArtist)
				}
				title := strings.TrimSpace(track.Title)
				if artistName == "" || title == "" || track.ID <= 0 {
					continue
				}
				matchScore := relation.MatchScore
				if matchScore <= 0 {
					matchScore = 0.5
				}
				edges = append(edges, domain.SimilarTrackEdge{
					SourceTrackID:     anchorID,
					TargetArtist:      artistName,
					TargetTitle:       title,
					MatchScore:        matchScore,
					Provider:          domain.RecoProviderDeezer,
					FetchedAt:         now,
					TargetExternalID:  strconv.FormatInt(track.ID, 10),
					TargetDurationSec: track.DurationSec,
					TargetCoverURL:    track.CoverURL,
				})
			}
		}
		if len(edges) == 0 {
			continue
		}
		inserted, upsertErr := e.store.UpsertSimilarEdges(ctx, edges)
		if upsertErr != nil {
			e.logStageFailure("similar_upsert")
			continue
		}
		e.metrics.AddRecoRelatedIngested(string(domain.RecoProviderDeezer), inserted)
	}
	return nil
}

func (e *DeezerEnricher) saveArtistRelations(ctx context.Context, relations []domain.ArtistRelation) {
	if len(relations) == 0 {
		return
	}
	if err := e.store.SaveArtistRelations(ctx, relations); err != nil {
		e.logStageFailure("artist_cache_save")
	}
}

func (e *DeezerEnricher) logStageFailure(stage string) {
	if e.logger != nil {
		// Log only a fixed stage marker: transport/cache errors can contain
		// proxy credentials or request URLs.
		e.logger.Warn("deezer enrichment step skipped", "stage", stage)
	}
}

func selectAnchorTracks(data Dataset, profile TasteProfile) map[string]uuid.UUID {
	anchors := make(map[string]uuid.UUID)
	bestScore := make(map[string]float64)
	tracksByID := make(map[uuid.UUID]TrackRecord, len(data.Tracks))
	for _, track := range data.Tracks {
		tracksByID[track.ID] = track
	}
	for trackID := range profile.FavoriteTrackIDs {
		track, ok := tracksByID[trackID]
		if !ok {
			continue
		}
		artistKey := domain.NormalizeArtist(track.Artist)
		if artistKey == "" {
			continue
		}
		score := profile.TrackScores[trackID]
		if score <= 0 {
			score = 0.1
		}
		existingID, exists := anchors[artistKey]
		if !exists || score > bestScore[artistKey] ||
			(score == bestScore[artistKey] && trackID.String() < existingID.String()) {
			anchors[artistKey] = trackID
			bestScore[artistKey] = score
		}
	}
	return anchors
}

func anchorArtistName(data Dataset, anchorID uuid.UUID, fallback string) string {
	for _, track := range data.Tracks {
		if track.ID == anchorID {
			if artist := strings.TrimSpace(track.Artist); artist != "" {
				return artist
			}
		}
	}
	return fallback
}

func hasFreshDeezerEdge(
	edges []domain.SimilarTrackEdge,
	sourceTrackID uuid.UUID,
	freshAfter time.Time,
) bool {
	for _, edge := range edges {
		if edge.SourceTrackID != sourceTrackID || edge.Provider != domain.RecoProviderDeezer {
			continue
		}
		if !edgeIsFresh(edge, freshAfter) {
			continue
		}
		if strings.TrimSpace(edge.TargetArtist) == "" || strings.TrimSpace(edge.TargetTitle) == "" {
			continue
		}
		return true
	}
	return false
}
