package httpapi

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

const maxListeningEventsPerRequest = 200

type resolveTrackRequest struct {
	Provider    string `json:"provider"`
	ExternalID  string `json:"external_id"`
	Artist      string `json:"artist"`
	Title       string `json:"title"`
	Album       string `json:"album"`
	DurationSec int    `json:"duration_sec"`
	CoverURL    string `json:"cover_url"`
}

type resolveTrackResponse struct {
	TrackID uuid.UUID `json:"track_id"`
	Created bool      `json:"created"`
}

type reactionRequest struct {
	Reaction         *int   `json:"reaction"`
	RecommendationID string `json:"recommendation_id"`
}

type eventsRequest struct {
	Events []eventRequest `json:"events"`
}

type eventRequest struct {
	TrackID          string `json:"track_id"`
	EventType        string `json:"event_type"`
	ListenPercent    int    `json:"listen_percent"`
	OccurredAt       string `json:"occurred_at"`
	RecommendationID string `json:"recommendation_id"`
}

type eventsResponse struct {
	Ingested int `json:"ingested"`
}

func (a *api) handleResolveTrack(w http.ResponseWriter, r *http.Request) {
	_, ok := principalFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Unauthorized")
		return
	}

	var req resolveTrackRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.handleError(w, err)
		return
	}

	input := domain.TrackResolveInput{
		Provider:    domain.Provider(req.Provider),
		ExternalID:  req.ExternalID,
		Artist:      req.Artist,
		Title:       req.Title,
		Album:       req.Album,
		DurationSec: req.DurationSec,
		CoverURL:    unwrapCoverProxyURL(req.CoverURL),
	}
	if err := input.Validate(); err != nil {
		a.handleError(w, err)
		return
	}

	trackID, created, err := a.deps.Store.ResolveTrack(r.Context(), input)
	if err != nil {
		a.handleError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, resolveTrackResponse{
		TrackID: trackID,
		Created: created,
	})
}

func (a *api) handleReaction(w http.ResponseWriter, r *http.Request) {
	principal, ok := principalFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Unauthorized")
		return
	}

	trackID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil || trackID == uuid.Nil {
		a.handleError(w, validationError("track id must be a valid UUID"))
		return
	}

	var req reactionRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.handleError(w, err)
		return
	}
	if req.Reaction == nil {
		a.handleError(w, validationError("reaction is required"))
		return
	}

	rawReaction := *req.Reaction
	if rawReaction != -1 && rawReaction != 0 && rawReaction != 1 {
		a.handleError(w, validationError("reaction must be -1, 0 or 1"))
		return
	}
	reaction := domain.Reaction(rawReaction)
	if !reaction.Valid() {
		a.handleError(w, validationError("reaction must be -1, 0 or 1"))
		return
	}

	recommendationID := parseOptionalRecommendationID(req.RecommendationID)
	attribution := domain.RecoAttribution{}
	if store, ok := a.deps.Store.(recommendationReactionStore); ok {
		attribution, err = store.SetReactionWithRecommendation(
			r.Context(),
			principal.UserID,
			trackID,
			reaction,
			recommendationID,
		)
	} else {
		err = a.deps.Store.SetReaction(r.Context(), principal.UserID, trackID, reaction)
	}
	if err != nil {
		a.handleError(w, err)
		return
	}
	if reaction != domain.ReactionNone && attribution.Valid {
		outcome := string(domain.EventLike)
		if reaction == domain.ReactionDislike {
			outcome = string(domain.EventDislike)
		}
		a.recordRecoOutcome(
			string(attribution.Bucket),
			string(attribution.Provider),
			outcome,
		)
	}

	w.WriteHeader(http.StatusNoContent)
}

func (a *api) handleEvents(w http.ResponseWriter, r *http.Request) {
	principal, ok := principalFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Unauthorized")
		return
	}

	var req eventsRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.handleError(w, err)
		return
	}
	if len(req.Events) == 0 {
		a.handleError(w, validationError("events must not be empty"))
		return
	}
	if len(req.Events) > maxListeningEventsPerRequest {
		a.handleError(
			w,
			validationError("events must contain at most %d items", maxListeningEventsPerRequest),
		)
		return
	}

	events := make([]domain.ListeningEventInput, 0, len(req.Events))
	for i, raw := range req.Events {
		trackID, err := uuid.Parse(raw.TrackID)
		if err != nil || trackID == uuid.Nil {
			a.handleError(w, validationError("events[%d].track_id must be a valid UUID", i))
			return
		}

		occurredAt, err := time.Parse(time.RFC3339, raw.OccurredAt)
		if err != nil {
			a.handleError(w, validationError("events[%d].occurred_at must be RFC3339", i))
			return
		}

		event := domain.ListeningEventInput{
			TrackID:          trackID,
			EventType:        domain.EventType(raw.EventType),
			ListenPercent:    raw.ListenPercent,
			OccurredAt:       occurredAt,
			RecommendationID: parseOptionalRecommendationID(raw.RecommendationID),
		}
		if err := event.Validate(); err != nil {
			a.handleError(w, err)
			return
		}
		events = append(events, event)
	}

	var attributions []domain.RecoAttribution
	var err error
	if store, ok := a.deps.Store.(recommendationEventsStore); ok {
		attributions, err = store.IngestEventsWithRecommendation(
			r.Context(),
			principal.UserID,
			events,
		)
	} else {
		err = a.deps.Store.IngestEvents(r.Context(), principal.UserID, events)
	}
	if err != nil {
		a.handleError(w, err)
		return
	}

	for _, event := range events {
		a.recordMusicEvent(string(event.EventType), 1)
	}
	for i, attribution := range attributions {
		if i >= len(events) {
			break
		}
		if attribution.Valid {
			a.recordRecoOutcome(
				string(attribution.Bucket),
				string(attribution.Provider),
				string(events[i].EventType),
			)
		}
	}
	writeJSON(w, http.StatusAccepted, eventsResponse{Ingested: len(events)})
}

func (a *api) recordMusicEvent(eventType string, count int) {
	if a.deps.Metrics != nil {
		a.deps.Metrics.AddMusicEvents(eventType, count)
	}
}

type recommendationReactionStore interface {
	SetReactionWithRecommendation(
		ctx context.Context,
		userID, trackID uuid.UUID,
		reaction domain.Reaction,
		recommendationID *uuid.UUID,
	) (domain.RecoAttribution, error)
}

type recommendationEventsStore interface {
	IngestEventsWithRecommendation(
		ctx context.Context,
		userID uuid.UUID,
		events []domain.ListeningEventInput,
	) ([]domain.RecoAttribution, error)
}

type recommendationMetrics interface {
	RecordRecoOutcome(bucket, provider, outcome string)
}

func (a *api) recordRecoOutcome(bucket, provider, outcome string) {
	if metrics, ok := a.deps.Metrics.(recommendationMetrics); ok {
		metrics.RecordRecoOutcome(bucket, provider, outcome)
	}
}

// parseOptionalRecommendationID treats malformed/nil ids as absent: privacy
// attribution is best-effort and must never reject an event or reaction.
func parseOptionalRecommendationID(raw string) *uuid.UUID {
	value := strings.TrimSpace(raw)
	if value == "" {
		return nil
	}
	id, err := uuid.Parse(value)
	if err != nil || id == uuid.Nil {
		return nil
	}
	return &id
}
