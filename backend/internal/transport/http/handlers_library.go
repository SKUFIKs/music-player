package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"music-player-backend/internal/domain"
)

type userProfileResponse struct {
	ID        string `json:"id"`
	Username  string `json:"username"`
	Role      string `json:"role"`
	CreatedAt string `json:"created_at"`
}

type trackSourceResponse struct {
	Provider   string `json:"provider"`
	ExternalID string `json:"external_id"`
}

type likedTrackResponse struct {
	TrackID     string                `json:"track_id"`
	Artist      string                `json:"artist"`
	Title       string                `json:"title"`
	Album       string                `json:"album"`
	DurationSec int                   `json:"duration_sec"`
	CoverURL    string                `json:"cover_url"`
	LikedAt     string                `json:"liked_at"`
	Sources     []trackSourceResponse `json:"sources"`
}

type libraryLikesResponse struct {
	Items  []likedTrackResponse `json:"items"`
	Total  int                  `json:"total"`
	Limit  int                  `json:"limit"`
	Offset int                  `json:"offset"`
}

func (a *api) handleMe(w http.ResponseWriter, r *http.Request) {
	principal, ok := principalFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Unauthorized")
		return
	}

	user, err := a.deps.Auth.CurrentUser(r.Context(), principal.UserID)
	if err != nil {
		a.handleError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, userProfileResponse{
		ID:        user.ID.String(),
		Username:  user.Username,
		Role:      string(user.Role),
		CreatedAt: user.CreatedAt.UTC().Format(time.RFC3339),
	})
}

func (a *api) handleLibraryLikes(w http.ResponseWriter, r *http.Request) {
	principal, ok := principalFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Unauthorized")
		return
	}

	limit, offset, err := parseLikesPagination(r)
	if err != nil {
		a.handleError(w, err)
		return
	}

	tracks, total, err := a.deps.Store.ListLikedTracks(r.Context(), principal.UserID, limit, offset)
	if err != nil {
		a.handleError(w, err)
		return
	}

	items := make([]likedTrackResponse, 0, len(tracks))
	for _, track := range tracks {
		sources := make([]trackSourceResponse, 0, len(track.Sources))
		for _, source := range track.Sources {
			sources = append(sources, trackSourceResponse{
				Provider:   string(source.Provider),
				ExternalID: source.ExternalID,
			})
		}
		items = append(items, likedTrackResponse{
			TrackID:     track.TrackID.String(),
			Artist:      track.Artist,
			Title:       track.Title,
			Album:       track.Album,
			DurationSec: track.DurationSec,
			CoverURL:    coverProxyURL(r, track.CoverURL),
			LikedAt:     track.LikedAt.UTC().Format(time.RFC3339),
			Sources:     sources,
		})
	}

	writeJSON(w, http.StatusOK, libraryLikesResponse{
		Items:  items,
		Total:  total,
		Limit:  limit,
		Offset: offset,
	})
}

func parseLikesPagination(r *http.Request) (limit, offset int, err error) {
	query := r.URL.Query()

	limit = domain.DefaultLikesLimit
	if query.Has("limit") {
		parsed, parseErr := strconv.Atoi(query.Get("limit"))
		if parseErr != nil {
			return 0, 0, validationError("limit must be an integer")
		}
		limit = parsed
	}

	offset = 0
	if query.Has("offset") {
		parsed, parseErr := strconv.Atoi(query.Get("offset"))
		if parseErr != nil {
			return 0, 0, validationError("offset must be an integer")
		}
		offset = parsed
	}

	if err := domain.ValidateLikesPagination(limit, offset); err != nil {
		return 0, 0, err
	}
	return limit, offset, nil
}
