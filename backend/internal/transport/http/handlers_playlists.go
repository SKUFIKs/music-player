package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"music-player-backend/internal/auth"
	"music-player-backend/internal/domain"
)

// PlaylistStore defines playlist persistence operations used by the HTTP
// transport.
type PlaylistStore interface {
	ListPlaylists(ctx context.Context, userID uuid.UUID) ([]domain.Playlist, error)
	CreatePlaylist(ctx context.Context, ownerID uuid.UUID, input domain.PlaylistCreateInput) (domain.Playlist, error)
	GetPlaylist(ctx context.Context, userID, playlistID uuid.UUID) (domain.PlaylistDetail, error)
	UpdatePlaylist(ctx context.Context, userID, playlistID uuid.UUID, input domain.PlaylistUpdateInput) (domain.Playlist, error)
	DeletePlaylist(ctx context.Context, userID, playlistID uuid.UUID) error
	AddTrackToPlaylist(ctx context.Context, userID, playlistID uuid.UUID, input domain.PlaylistAddTrackInput) (domain.PlaylistTrackAdded, error)
	RemoveTrackFromPlaylist(ctx context.Context, userID, playlistID, trackID uuid.UUID) error
}

// PlaylistHandler serves playlist HTTP endpoints. Routes are expected to be
// registered behind authentication middleware that stores auth.Principal in
// the request context.
type PlaylistHandler struct {
	store  PlaylistStore
	logger *slog.Logger
}

// NewPlaylistHandler creates a PlaylistHandler. A nil logger falls back to
// slog.Default().
func NewPlaylistHandler(store PlaylistStore, logger *slog.Logger) *PlaylistHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &PlaylistHandler{
		store:  store,
		logger: logger,
	}
}

// RegisterRoutes mounts playlist endpoints on r. Authentication is supplied by
// the caller's middleware; missing principal yields 401.
func (h *PlaylistHandler) RegisterRoutes(r chi.Router) {
	r.Get("/api/v1/playlists", h.handleList)
	r.Post("/api/v1/playlists", h.handleCreate)
	r.Get("/api/v1/playlists/{id}", h.handleGet)
	r.Patch("/api/v1/playlists/{id}", h.handleUpdate)
	r.Delete("/api/v1/playlists/{id}", h.handleDelete)
	r.Post("/api/v1/playlists/{id}/tracks", h.handleAddTrack)
	r.Delete("/api/v1/playlists/{id}/tracks/{trackId}", h.handleRemoveTrack)
}

type playlistResponse struct {
	ID              string `json:"id"`
	OwnerID         string `json:"owner_id"`
	OwnerUsername   string `json:"owner_username"`
	Title           string `json:"title"`
	IsCollaborative bool   `json:"is_collaborative"`
	TrackCount      int    `json:"track_count"`
	CreatedAt       string `json:"created_at"`
	UpdatedAt       string `json:"updated_at"`
}

type playlistDetailResponse struct {
	playlistResponse
	Tracks []playlistTrackResponse `json:"tracks"`
}

type playlistTrackResponse struct {
	TrackID     string                        `json:"track_id"`
	Artist      string                        `json:"artist"`
	Title       string                        `json:"title"`
	Album       string                        `json:"album"`
	DurationSec int                           `json:"duration_sec"`
	CoverURL    string                        `json:"cover_url"`
	Position    int                           `json:"position"`
	AddedBy     *string                       `json:"added_by"`
	AddedAt     string                        `json:"added_at"`
	Sources     []playlistTrackSourceResponse `json:"sources"`
}

type playlistTrackSourceResponse struct {
	Provider   string `json:"provider"`
	ExternalID string `json:"external_id"`
}

type playlistListResponse struct {
	Items []playlistResponse `json:"items"`
}

type createPlaylistRequest struct {
	Title           string `json:"title"`
	IsCollaborative bool   `json:"is_collaborative"`
}

type updatePlaylistRequest struct {
	Title           *string `json:"title"`
	IsCollaborative *bool   `json:"is_collaborative"`
}

type addPlaylistTrackRequest struct {
	TrackID string `json:"track_id"`
}

type playlistTrackAddedResponse struct {
	TrackID  string `json:"track_id"`
	Position int    `json:"position"`
}

func (h *PlaylistHandler) handleList(w http.ResponseWriter, r *http.Request) {
	principal, ok := playlistPrincipal(w, r)
	if !ok {
		return
	}

	playlists, err := h.store.ListPlaylists(r.Context(), principal.UserID)
	if err != nil {
		h.handleError(w, err)
		return
	}

	items := make([]playlistResponse, 0, len(playlists))
	for _, playlist := range playlists {
		items = append(items, playlistToResponse(playlist))
	}
	writeJSON(w, http.StatusOK, playlistListResponse{Items: items})
}

func (h *PlaylistHandler) handleCreate(w http.ResponseWriter, r *http.Request) {
	principal, ok := playlistPrincipal(w, r)
	if !ok {
		return
	}

	var req createPlaylistRequest
	if err := decodeJSON(w, r, &req); err != nil {
		h.handleError(w, err)
		return
	}

	input, err := domain.PlaylistCreateInput{
		Title:           req.Title,
		IsCollaborative: req.IsCollaborative,
	}.Normalize()
	if err != nil {
		h.handleError(w, err)
		return
	}

	playlist, err := h.store.CreatePlaylist(r.Context(), principal.UserID, input)
	if err != nil {
		h.handleError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, playlistToResponse(playlist))
}

func (h *PlaylistHandler) handleGet(w http.ResponseWriter, r *http.Request) {
	principal, ok := playlistPrincipal(w, r)
	if !ok {
		return
	}

	playlistID, err := parsePlaylistUUIDParam(r, "id", "playlist id")
	if err != nil {
		h.handleError(w, err)
		return
	}

	detail, err := h.store.GetPlaylist(r.Context(), principal.UserID, playlistID)
	if err != nil {
		h.handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, playlistDetailToResponse(r, detail))
}

func (h *PlaylistHandler) handleUpdate(w http.ResponseWriter, r *http.Request) {
	principal, ok := playlistPrincipal(w, r)
	if !ok {
		return
	}

	playlistID, err := parsePlaylistUUIDParam(r, "id", "playlist id")
	if err != nil {
		h.handleError(w, err)
		return
	}

	var req updatePlaylistRequest
	if err := decodeJSON(w, r, &req); err != nil {
		h.handleError(w, err)
		return
	}

	input, err := domain.PlaylistUpdateInput{
		Title:           req.Title,
		IsCollaborative: req.IsCollaborative,
	}.Normalize()
	if err != nil {
		h.handleError(w, err)
		return
	}

	playlist, err := h.store.UpdatePlaylist(r.Context(), principal.UserID, playlistID, input)
	if err != nil {
		h.handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, playlistToResponse(playlist))
}

func (h *PlaylistHandler) handleDelete(w http.ResponseWriter, r *http.Request) {
	principal, ok := playlistPrincipal(w, r)
	if !ok {
		return
	}

	playlistID, err := parsePlaylistUUIDParam(r, "id", "playlist id")
	if err != nil {
		h.handleError(w, err)
		return
	}

	if err := h.store.DeletePlaylist(r.Context(), principal.UserID, playlistID); err != nil {
		h.handleError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *PlaylistHandler) handleAddTrack(w http.ResponseWriter, r *http.Request) {
	principal, ok := playlistPrincipal(w, r)
	if !ok {
		return
	}

	playlistID, err := parsePlaylistUUIDParam(r, "id", "playlist id")
	if err != nil {
		h.handleError(w, err)
		return
	}

	var req addPlaylistTrackRequest
	if err := decodeJSON(w, r, &req); err != nil {
		h.handleError(w, err)
		return
	}
	trackID, err := uuid.Parse(req.TrackID)
	if err != nil || trackID == uuid.Nil {
		h.handleError(w, validationError("track_id must be a valid UUID"))
		return
	}
	input := domain.PlaylistAddTrackInput{TrackID: trackID}
	if err := input.Validate(); err != nil {
		h.handleError(w, err)
		return
	}

	added, err := h.store.AddTrackToPlaylist(r.Context(), principal.UserID, playlistID, input)
	if err != nil {
		h.handleError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, playlistTrackAddedResponse{
		TrackID:  added.TrackID.String(),
		Position: added.Position,
	})
}

func (h *PlaylistHandler) handleRemoveTrack(w http.ResponseWriter, r *http.Request) {
	principal, ok := playlistPrincipal(w, r)
	if !ok {
		return
	}

	playlistID, err := parsePlaylistUUIDParam(r, "id", "playlist id")
	if err != nil {
		h.handleError(w, err)
		return
	}
	trackID, err := parsePlaylistUUIDParam(r, "trackId", "track id")
	if err != nil {
		h.handleError(w, err)
		return
	}

	if err := h.store.RemoveTrackFromPlaylist(r.Context(), principal.UserID, playlistID, trackID); err != nil {
		h.handleError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func playlistPrincipal(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	principal, ok := principalFromContext(r.Context())
	if !ok || principal.UserID == uuid.Nil {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Unauthorized")
		return auth.Principal{}, false
	}
	return principal, true
}

func parsePlaylistUUIDParam(r *http.Request, param, label string) (uuid.UUID, error) {
	value := chi.URLParam(r, param)
	id, err := uuid.Parse(value)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, validationError("%s must be a valid UUID", label)
	}
	return id, nil
}

func playlistToResponse(playlist domain.Playlist) playlistResponse {
	return playlistResponse{
		ID:              playlist.ID.String(),
		OwnerID:         playlist.OwnerID.String(),
		OwnerUsername:   playlist.OwnerUsername,
		Title:           playlist.Title,
		IsCollaborative: playlist.IsCollaborative,
		TrackCount:      playlist.TrackCount,
		CreatedAt:       formatPlaylistTime(playlist.CreatedAt),
		UpdatedAt:       formatPlaylistTime(playlist.UpdatedAt),
	}
}

func playlistDetailToResponse(r *http.Request, detail domain.PlaylistDetail) playlistDetailResponse {
	tracks := make([]playlistTrackResponse, 0, len(detail.Tracks))
	for _, track := range detail.Tracks {
		sources := make([]playlistTrackSourceResponse, 0, len(track.Sources))
		for _, source := range track.Sources {
			sources = append(sources, playlistTrackSourceResponse{
				Provider:   string(source.Provider),
				ExternalID: source.ExternalID,
			})
		}
		var addedBy *string
		if track.AddedBy != nil {
			value := track.AddedBy.String()
			addedBy = &value
		}
		tracks = append(tracks, playlistTrackResponse{
			TrackID:     track.TrackID.String(),
			Artist:      track.Artist,
			Title:       track.Title,
			Album:       track.Album,
			DurationSec: track.DurationSec,
			CoverURL:    coverProxyURL(r, track.CoverURL),
			Position:    track.Position,
			AddedBy:     addedBy,
			AddedAt:     formatPlaylistTime(track.AddedAt),
			Sources:     sources,
		})
	}
	return playlistDetailResponse{
		playlistResponse: playlistToResponse(detail.Playlist),
		Tracks:           tracks,
	}
}

func formatPlaylistTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

func (h *PlaylistHandler) handleError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrValidation):
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
	case errors.Is(err, domain.ErrUserNotFound):
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Unauthorized")
	case errors.Is(err, domain.ErrPlaylistNotFound):
		writeError(w, http.StatusNotFound, "PLAYLIST_NOT_FOUND", "Playlist not found")
	case errors.Is(err, domain.ErrPlaylistForbidden):
		writeError(w, http.StatusForbidden, "FORBIDDEN", "Forbidden")
	case errors.Is(err, domain.ErrTrackNotFound):
		writeError(w, http.StatusNotFound, "TRACK_NOT_FOUND", "Track not found")
	case errors.Is(err, domain.ErrPlaylistTrackExists):
		writeError(w, http.StatusConflict, "PLAYLIST_TRACK_EXISTS", "Track already exists in playlist")
	case errors.Is(err, domain.ErrPlaylistTrackNotFound):
		writeError(w, http.StatusNotFound, "PLAYLIST_TRACK_NOT_FOUND", "Track not found in playlist")
	default:
		h.logger.Error("playlist request failed", "error", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
	}
}
