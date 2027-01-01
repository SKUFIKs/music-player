package admin

import (
	"context"
	"errors"
	"time"

	"music-player-backend/internal/domain"
)

// Service exposes admin analytics and invite management.
type Service struct {
	repo Repository
	now  func() time.Time
}

// NewService validates dependencies and creates an admin service.
func NewService(repo Repository) (*Service, error) {
	if repo == nil {
		return nil, errors.New("admin: repository is required")
	}
	return &Service{
		repo: repo,
		now:  time.Now,
	}, nil
}

// Overview validates the period and loads listening analytics.
func (s *Service) Overview(ctx context.Context, days int) (domain.AdminOverview, error) {
	if err := domain.ValidateAdminDays(days); err != nil {
		return domain.AdminOverview{}, err
	}
	return s.repo.AdminOverview(ctx, days, s.now().UTC())
}

// ListInvites validates pagination and returns invite codes with statuses.
func (s *Service) ListInvites(ctx context.Context, limit, offset int) (domain.AdminInvitePage, error) {
	if err := domain.ValidateAdminInvitePagination(limit, offset); err != nil {
		return domain.AdminInvitePage{}, err
	}
	return s.repo.ListInvites(ctx, limit, offset, s.now().UTC())
}
