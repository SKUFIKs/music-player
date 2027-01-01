package admin

import (
	"context"
	"time"

	"music-player-backend/internal/domain"
)

// Repository is the persistence contract required by the admin service.
type Repository interface {
	AdminOverview(ctx context.Context, days int, now time.Time) (domain.AdminOverview, error)
	ListInvites(ctx context.Context, limit, offset int, now time.Time) (domain.AdminInvitePage, error)
}
