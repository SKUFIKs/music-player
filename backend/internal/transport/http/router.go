package httpapi

import (
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
)

type api struct {
	deps        Dependencies
	logger      *slog.Logger
	streamSlots chan struct{}
	authLimiter *ipRateLimiter
}

// NewRouter builds the HTTP handler for the public API.
func NewRouter(deps Dependencies) http.Handler {
	if deps.Logger == nil {
		deps.Logger = slog.Default()
	}
	if deps.Metrics == nil {
		deps.Metrics = noopMetrics{}
	}

	a := &api{
		deps:        deps,
		logger:      deps.Logger,
		streamSlots: make(chan struct{}, maxConcurrentAudioStreams),
		authLimiter: newIPRateLimiter(authRequestsPerMinute, authRateBurst),
	}

	r := chi.NewRouter()
	// Metrics must be the outermost middleware so it observes every request,
	// including recovered panics, and can read the matched route pattern.
	r.Use(deps.Metrics.HTTPMiddleware, a.loggingMiddleware, a.recoverMiddleware)

	r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "Resource not found")
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Method not allowed")
	})

	r.Get("/health/live", a.handleLive)
	r.Get("/health/ready", a.handleReady)

	r.With(a.authRateLimit).Post("/api/v1/auth/register", a.handleRegister)
	r.With(a.authRateLimit).Post("/api/v1/auth/login", a.handleLogin)
	r.With(a.authRateLimit).Post("/api/v1/auth/refresh", a.handleRefresh)

	r.With(a.authenticate).Post("/api/v1/tracks/resolve-sync", a.handleResolveTrack)
	r.With(a.authenticate).Put("/api/v1/tracks/{id}/reaction", a.handleReaction)
	r.With(a.authenticate).Post("/api/v1/dislikes/artist/{artist_id}", a.handleDislikeArtist)
	r.With(a.authenticate).Get("/api/v1/tracks/{id}/stream", a.handleTrackStream)
	r.With(a.authenticate).Post("/api/v1/events", a.handleEvents)
	r.With(a.authenticate).Get("/api/v1/me", a.handleMe)
	r.With(a.authenticate).Get("/api/v1/library/likes", a.handleLibraryLikes)
	r.With(a.authenticate, a.requireAdmin).Post("/api/v1/invites", a.handleCreateInvite)
	r.With(a.authenticate, a.requireAdmin).Get("/api/v1/admin/overview", a.handleAdminOverview)
	r.With(a.authenticate, a.requireAdmin).Get("/api/v1/admin/invites", a.handleAdminInvites)
	r.With(a.authenticate, a.requireAdmin).Get("/api/v1/admin/listening/events", a.handleAdminListeningEvents)
	r.With(a.authenticate, a.requireAdmin).Get("/api/v1/admin/listening/export", a.handleAdminListeningExport)
	r.With(a.authenticate, a.requireAdmin).Get("/api/v1/admin/recommendations/export", a.handleAdminRecommendationExport)
	r.With(a.authenticate).Get("/api/v1/search", a.handleSearch)
	r.With(a.authenticate).Get("/api/v1/stream/{videoId}", a.handleStreamByVideoID)
	r.With(a.authenticate).Get("/api/v1/covers", a.handleCover)

	if deps.Playlists != nil || deps.Lyrics != nil {
		r.Group(func(protected chi.Router) {
			protected.Use(a.authenticate)
			if deps.Playlists != nil {
				NewPlaylistHandler(deps.Playlists, deps.Logger).RegisterRoutes(protected)
			}
			if deps.Lyrics != nil {
				NewLyricsHandler(deps.Lyrics, deps.Logger).RegisterRoutes(protected)
			}
		})
	}
	if deps.Recommendations != nil {
		MountRecommendationRoutes(r, a.authenticate, deps.Recommendations, deps.Logger)
	}

	return r
}

type noopMetrics struct{}

func (noopMetrics) HTTPMiddleware(next http.Handler) http.Handler {
	return next
}

func (noopMetrics) RecordAuthAttempt(string, string) {}

func (noopMetrics) AddMusicEvents(string, int) {}

func (noopMetrics) IncStreamActiveConnections() {}

func (noopMetrics) DecStreamActiveConnections() {}

func (noopMetrics) AddStreamBytesProxied(int64) {}

func (noopMetrics) IncYouTubeResolveError() {}
