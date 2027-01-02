// Package httpapi provides the HTTP transport for the music player backend.
package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/auth"
	"music-player-backend/internal/domain"
	"music-player-backend/internal/youtube"
)

// Dependencies contains all collaborators required by the HTTP transport.
type Dependencies struct {
	Logger  *slog.Logger
	Metrics MetricsRecorder
	Auth    AuthService
	Tokens  auth.TokenVerifier
	Store   MusicStore
	DB      DBPinger

	Recommendations RecommendationService
	Playlists       PlaylistStore
	Lyrics          LyricsService
	Admin           AdminService
	YouTube         YouTubeClient
	// CoverHTTPClient is optional and mainly useful for tests. When nil a
	// shared HTTP client with redirect allowlist validation is used.
	CoverHTTPClient *http.Client
}

// YouTubeClient is the InnerTube-backed search and audio relay dependency.
type YouTubeClient interface {
	Search(ctx context.Context, query string) ([]youtube.Track, error)
	OpenAudioStream(ctx context.Context, videoID, rangeHeader string) (*youtube.StreamResponse, error)
}

// MetricsRecorder records HTTP and domain metrics for the transport.
type MetricsRecorder interface {
	HTTPMiddleware(http.Handler) http.Handler
	RecordAuthAttempt(action, result string)
	AddMusicEvents(eventType string, count int)
	IncStreamActiveConnections()
	DecStreamActiveConnections()
	AddStreamBytesProxied(count int64)
	IncYouTubeResolveError()
}

// AuthService defines the authentication and invite operations used by handlers.
type AuthService interface {
	Register(ctx context.Context, input auth.RegisterInput) (auth.Session, error)
	Login(ctx context.Context, input auth.LoginInput) (auth.Session, error)
	Refresh(ctx context.Context, refreshToken string) (auth.TokenPair, error)
	CreateInvite(ctx context.Context, createdBy uuid.UUID, expiresIn time.Duration) (domain.InviteCode, error)
	CurrentUser(ctx context.Context, userID uuid.UUID) (domain.User, error)
}

// AdminService defines the admin analytics and invite management operations
// used by handlers.
type AdminService interface {
	Overview(ctx context.Context, days int) (domain.AdminOverview, error)
	ListInvites(ctx context.Context, limit, offset int) (domain.AdminInvitePage, error)
	ListeningEvents(
		ctx context.Context,
		filter domain.AdminListeningEventFilter,
	) (domain.AdminListeningEventPage, error)
	StreamListeningExport(
		ctx context.Context,
		days int,
		emit func(domain.AdminListeningExportRow) error,
	) error
	StreamRecommendationExport(
		ctx context.Context,
		days int,
		emit func(domain.AdminRecommendationExportRow) error,
	) error
}

// MusicStore defines the music catalog and listening event operations.
type MusicStore interface {
	ResolveTrack(ctx context.Context, input domain.TrackResolveInput) (trackID uuid.UUID, created bool, err error)
	SetReaction(ctx context.Context, userID, trackID uuid.UUID, reaction domain.Reaction) error
	IngestEvents(ctx context.Context, userID uuid.UUID, events []domain.ListeningEventInput) error
	ListLikedTracks(ctx context.Context, userID uuid.UUID, limit, offset int) ([]domain.LikedTrack, int, error)
}

// DBPinger checks whether the backing database is reachable.
type DBPinger interface {
	Ping(ctx context.Context) error
}
