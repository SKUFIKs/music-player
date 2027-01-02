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

const (
	maxListeningEventsPerRequest = 200
	maxArtistIDLength            = 256
)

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
	SessionID        string `json:"session_id"`
}

type eventsRequest struct {
	SessionID string         `json:"session_id"`
	Events    []eventRequest `json:"events"`
}

type eventRequest struct {
	TrackID          string `json:"track_id"`
	EventType        string `json:"event_type"`
	ListenPercent    int    `json:"listen_percent"`
	OccurredAt       string `json:"occurred_at"`
	Timestamp        string `json:"timestamp"`
	ListenedMs       int    `json:"listened_ms"`
	DurationMs       int    `json:"duration_ms"`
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
	if tracker, ok := a.deps.Recommendations.(sessionReactionTracker); ok {
		if err := tracker.HandleSessionReaction(
			r.Context(),
			principal.UserID,
			trackID,
			recommendationID,
			reaction,
		); err != nil {
			a.logger.Warn("live session reaction update skipped")
		}
	}

	w.WriteHeader(http.StatusNoContent)
}

func (a *api) handleDislikeArtist(w http.ResponseWriter, r *http.Request) {
	principal, ok := principalFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Unauthorized")
		return
	}

	artistID := strings.TrimSpace(chi.URLParam(r, "artist_id"))
	if artistID == "" {
		a.handleError(w, validationError("artist_id is required"))
		return
	}
	if len(artistID) > maxArtistIDLength {
		a.handleError(w, validationError("artist_id must not exceed %d characters", maxArtistIDLength))
		return
	}

	store, ok := a.deps.Store.(artistDislikeStore)
	if !ok {
		a.logger.Error("artist dislike store is not available")
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
		return
	}
	if err := store.BanArtist(r.Context(), principal.UserID, artistID); err != nil {
		a.handleError(w, err)
		return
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
	sessionID := strings.TrimSpace(req.SessionID)
	if len(sessionID) > 128 {
		a.handleError(w, validationError("session_id must not exceed 128 characters"))
		return
	}
	var sessionUUID *uuid.UUID
	if sessionID != "" {
		if parsed, parseErr := uuid.Parse(sessionID); parseErr == nil && parsed != uuid.Nil {
			value := parsed
			sessionUUID = &value
			sessionID = value.String()
		}
	}

	events := make([]domain.ListeningEventInput, 0, len(req.Events))
	for i, raw := range req.Events {
		trackID, ok := a.resolveTelemetryTrackID(r.Context(), raw.TrackID)
		if !ok {
			a.handleError(w, validationError("events[%d].track_id must be a valid UUID", i))
			return
		}

		occurredRaw := strings.TrimSpace(raw.OccurredAt)
		if occurredRaw == "" {
			occurredRaw = strings.TrimSpace(raw.Timestamp)
		}
		occurredAt, err := time.Parse(time.RFC3339, occurredRaw)
		if err != nil {
			a.handleError(w, validationError("events[%d].occurred_at or timestamp must be RFC3339", i))
			return
		}

		eventType := domain.NormalizeEventType(domain.EventType(strings.TrimSpace(raw.EventType)))
		listenPercent := raw.ListenPercent
		if raw.DurationMs > 0 && raw.ListenedMs >= 0 && raw.ListenPercent == 0 {
			derived := (raw.ListenedMs*100 + raw.DurationMs/2) / raw.DurationMs
			if derived < 0 {
				derived = 0
			}
			if derived > 100 {
				derived = 100
			}
			listenPercent = derived
		}
		event := domain.ListeningEventInput{
			TrackID:          trackID,
			EventType:        eventType,
			ListenPercent:    listenPercent,
			ListenedMs:       raw.ListenedMs,
			DurationMs:       raw.DurationMs,
			OccurredAt:       occurredAt,
			SessionID:        sessionUUID,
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
	if tracker, ok := a.deps.Recommendations.(sessionEventsTracker); ok {
		if err := tracker.HandleSessionEvents(
			r.Context(),
			principal.UserID,
			sessionID,
			events,
		); err != nil {
			a.logger.Warn("live session telemetry update skipped")
		}
	}
	writeJSON(w, http.StatusAccepted, eventsResponse{Ingested: len(events)})
}

func (a *api) resolveTelemetryTrackID(ctx context.Context, raw string) (uuid.UUID, bool) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return uuid.Nil, false
	}
	if id, err := uuid.Parse(value); err == nil && id != uuid.Nil {
		return id, true
	}
	if resolver, ok := a.deps.Store.(externalTrackResolver); ok {
		id, found, err := resolver.LookupTrackIDByExternalID(ctx, value)
		if err == nil && found && id != uuid.Nil {
			return id, true
		}
	}
	return uuid.Nil, false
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

type externalTrackResolver interface {
	LookupTrackIDByExternalID(ctx context.Context, externalID string) (uuid.UUID, bool, error)
}

type artistDislikeStore interface {
	BanArtist(ctx context.Context, userID uuid.UUID, artistID string) error
}

type sessionEventsTracker interface {
	HandleSessionEvents(
		ctx context.Context,
		userID uuid.UUID,
		sessionID string,
		events []domain.ListeningEventInput,
	) error
}

type sessionReactionTracker interface {
	HandleSessionReaction(
		ctx context.Context,
		userID, trackID uuid.UUID,
		recommendationID *uuid.UUID,
		reaction domain.Reaction,
	) error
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
