package admin

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"music-player-backend/internal/domain"
)

var adminTestNow = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

type fakeRepository struct {
	overviewCalls  int
	inviteCalls    int
	eventsCalls    int
	listenExpCalls int
	recoExpCalls   int

	overviewFn func(context.Context, int, time.Time) (domain.AdminOverview, error)
	invitesFn  func(context.Context, int, int, time.Time) (domain.AdminInvitePage, error)
	eventsFn   func(
		context.Context,
		domain.AdminListeningEventFilter,
		time.Time,
	) (domain.AdminListeningEventPage, error)
	listeningExportFn func(context.Context, int, time.Time, func(domain.AdminListeningExportRow) error) error
	recoExportFn      func(context.Context, int, time.Time, func(domain.AdminRecommendationExportRow) error) error
}

func (f *fakeRepository) AdminOverview(
	ctx context.Context,
	days int,
	now time.Time,
) (domain.AdminOverview, error) {
	f.overviewCalls++
	if f.overviewFn == nil {
		return domain.AdminOverview{}, errors.New("unexpected AdminOverview call")
	}
	return f.overviewFn(ctx, days, now)
}

func (f *fakeRepository) ListInvites(
	ctx context.Context,
	limit, offset int,
	now time.Time,
) (domain.AdminInvitePage, error) {
	f.inviteCalls++
	if f.invitesFn == nil {
		return domain.AdminInvitePage{}, errors.New("unexpected ListInvites call")
	}
	return f.invitesFn(ctx, limit, offset, now)
}

func (f *fakeRepository) AdminListeningEvents(
	ctx context.Context,
	filter domain.AdminListeningEventFilter,
	now time.Time,
) (domain.AdminListeningEventPage, error) {
	f.eventsCalls++
	if f.eventsFn == nil {
		return domain.AdminListeningEventPage{}, nil
	}
	return f.eventsFn(ctx, filter, now)
}

func (f *fakeRepository) StreamAdminListeningExport(
	ctx context.Context,
	days int,
	now time.Time,
	emit func(domain.AdminListeningExportRow) error,
) error {
	f.listenExpCalls++
	if f.listeningExportFn == nil {
		return nil
	}
	return f.listeningExportFn(ctx, days, now, emit)
}

func (f *fakeRepository) StreamAdminRecommendationExport(
	ctx context.Context,
	days int,
	now time.Time,
	emit func(domain.AdminRecommendationExportRow) error,
) error {
	f.recoExpCalls++
	if f.recoExportFn == nil {
		return nil
	}
	return f.recoExportFn(ctx, days, now, emit)
}

func TestNewService(t *testing.T) {
	if got, err := NewService(nil); err == nil || got != nil {
		t.Fatalf("NewService(nil) = (%v, %v), want (nil, error)", got, err)
	}

	service, err := NewService(&fakeRepository{})
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	if service == nil || service.repo == nil || service.now == nil {
		t.Fatalf("NewService() = %+v, want initialized service", service)
	}
}

func TestServiceOverviewValidation(t *testing.T) {
	for _, days := range []int{0, -1, 366, 1000} {
		t.Run("days", func(t *testing.T) {
			repo := &fakeRepository{}
			service, err := NewService(repo)
			if err != nil {
				t.Fatalf("NewService() error = %v", err)
			}

			overview, err := service.Overview(context.Background(), days)
			if !errors.Is(err, domain.ErrValidation) {
				t.Fatalf("Overview(%d) error = %v, want ErrValidation", days, err)
			}
			if !reflect.DeepEqual(overview, domain.AdminOverview{}) {
				t.Errorf("Overview(%d) = %+v, want zero value", days, overview)
			}
			if repo.overviewCalls != 0 {
				t.Errorf("repository calls = %d, want 0", repo.overviewCalls)
			}
		})
	}
}

func TestServiceOverviewSuccessPassesUTCNNow(t *testing.T) {
	localNow := time.Date(2026, 12, 25, 15, 0, 0, 0, time.FixedZone("UTC+3", 3*60*60))
	want := domain.AdminOverview{
		GeneratedAt: adminTestNow,
		Period:      domain.AdminPeriod{Days: 30, From: adminTestNow.AddDate(0, 0, -29), To: adminTestNow},
		Summary:     domain.AdminSummary{TotalUsers: 3},
	}
	var (
		gotDays int
		gotNow  time.Time
	)
	repo := &fakeRepository{
		overviewFn: func(_ context.Context, days int, now time.Time) (domain.AdminOverview, error) {
			gotDays = days
			gotNow = now
			return want, nil
		},
	}
	service, err := NewService(repo)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	service.now = func() time.Time { return localNow }

	got, err := service.Overview(context.Background(), 30)
	if err != nil {
		t.Fatalf("Overview() error = %v", err)
	}
	if repo.overviewCalls != 1 {
		t.Errorf("repository calls = %d, want 1", repo.overviewCalls)
	}
	if gotDays != 30 {
		t.Errorf("repository days = %d, want 30", gotDays)
	}
	if !gotNow.Equal(localNow.UTC()) || gotNow.Location() != time.UTC {
		t.Errorf("repository now = %s (%s), want UTC %s", gotNow, gotNow.Location(), localNow.UTC())
	}
	if got.GeneratedAt != want.GeneratedAt || got.Summary != want.Summary || got.Period != want.Period {
		t.Errorf("Overview() = %+v, want %+v", got, want)
	}
}

func TestServiceOverviewRepositoryError(t *testing.T) {
	repoErr := errors.New("database unavailable")
	repo := &fakeRepository{
		overviewFn: func(context.Context, int, time.Time) (domain.AdminOverview, error) {
			return domain.AdminOverview{}, repoErr
		},
	}
	service, err := NewService(repo)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}

	got, err := service.Overview(context.Background(), 7)
	if !errors.Is(err, repoErr) {
		t.Fatalf("Overview() error = %v, want %v", err, repoErr)
	}
	if !reflect.DeepEqual(got, domain.AdminOverview{}) {
		t.Errorf("Overview() = %+v, want zero value", got)
	}
	if repo.overviewCalls != 1 {
		t.Errorf("repository calls = %d, want 1", repo.overviewCalls)
	}
}

func TestServiceListInvitesValidation(t *testing.T) {
	tests := []struct {
		name   string
		limit  int
		offset int
	}{
		{name: "zero limit", limit: 0, offset: 0},
		{name: "negative limit", limit: -1, offset: 0},
		{name: "limit above max", limit: 101, offset: 0},
		{name: "negative offset", limit: 20, offset: -1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &fakeRepository{}
			service, err := NewService(repo)
			if err != nil {
				t.Fatalf("NewService() error = %v", err)
			}

			page, err := service.ListInvites(context.Background(), tt.limit, tt.offset)
			if !errors.Is(err, domain.ErrValidation) {
				t.Fatalf("ListInvites(%d, %d) error = %v, want ErrValidation", tt.limit, tt.offset, err)
			}
			if !reflect.DeepEqual(page, domain.AdminInvitePage{}) {
				t.Errorf("ListInvites(%d, %d) = %+v, want zero value", tt.limit, tt.offset, page)
			}
			if repo.inviteCalls != 0 {
				t.Errorf("repository calls = %d, want 0", repo.inviteCalls)
			}
		})
	}
}

func TestServiceListInvitesSuccessPassesUTCNNow(t *testing.T) {
	localNow := time.Date(2026, 12, 25, 15, 0, 0, 0, time.FixedZone("UTC+3", 3*60*60))
	want := domain.AdminInvitePage{
		Items:  []domain.AdminInviteItem{{Code: "INV-1"}},
		Total:  1,
		Limit:  20,
		Offset: 5,
	}
	var (
		gotLimit  int
		gotOffset int
		gotNow    time.Time
	)
	repo := &fakeRepository{
		invitesFn: func(_ context.Context, limit, offset int, now time.Time) (domain.AdminInvitePage, error) {
			gotLimit = limit
			gotOffset = offset
			gotNow = now
			return want, nil
		},
	}
	service, err := NewService(repo)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	service.now = func() time.Time { return localNow }

	got, err := service.ListInvites(context.Background(), 20, 5)
	if err != nil {
		t.Fatalf("ListInvites() error = %v", err)
	}
	if repo.inviteCalls != 1 {
		t.Errorf("repository calls = %d, want 1", repo.inviteCalls)
	}
	if gotLimit != 20 || gotOffset != 5 {
		t.Errorf("repository limit/offset = %d/%d, want 20/5", gotLimit, gotOffset)
	}
	if !gotNow.Equal(localNow.UTC()) || gotNow.Location() != time.UTC {
		t.Errorf("repository now = %s (%s), want UTC %s", gotNow, gotNow.Location(), localNow.UTC())
	}
	if got.Total != want.Total || got.Limit != want.Limit || got.Offset != want.Offset || len(got.Items) != 1 {
		t.Errorf("ListInvites() = %+v, want %+v", got, want)
	}
}

func TestServiceListInvitesRepositoryError(t *testing.T) {
	repoErr := errors.New("database unavailable")
	repo := &fakeRepository{
		invitesFn: func(context.Context, int, int, time.Time) (domain.AdminInvitePage, error) {
			return domain.AdminInvitePage{}, repoErr
		},
	}
	service, err := NewService(repo)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}

	got, err := service.ListInvites(context.Background(), 20, 0)
	if !errors.Is(err, repoErr) {
		t.Fatalf("ListInvites() error = %v, want %v", err, repoErr)
	}
	if !reflect.DeepEqual(got, domain.AdminInvitePage{}) {
		t.Errorf("ListInvites() = %+v, want zero value", got)
	}
	if repo.inviteCalls != 1 {
		t.Errorf("repository calls = %d, want 1", repo.inviteCalls)
	}
}

func TestServiceListeningEventsValidationAndPassThrough(t *testing.T) {
	repo := &fakeRepository{}
	service, err := NewService(repo)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	localNow := time.Date(2026, 12, 25, 15, 0, 0, 0, time.FixedZone("UTC+3", 3*60*60))
	service.now = func() time.Time { return localNow }

	for _, filter := range []domain.AdminListeningEventFilter{
		{Days: 0, Limit: 25},
		{Days: 30, Limit: 0},
		{Days: 30, Limit: 101},
		{Days: 30, Limit: 25, Offset: -1},
		{Days: 30, Limit: 25, EventType: "pause"},
	} {
		got, err := service.ListeningEvents(context.Background(), filter)
		if !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("ListeningEvents(%+v) error = %v, want ErrValidation", filter, err)
		}
		if !reflect.DeepEqual(got, domain.AdminListeningEventPage{}) {
			t.Errorf("ListeningEvents(%+v) = %+v, want zero value", filter, got)
		}
	}
	if repo.eventsCalls != 0 {
		t.Fatalf("repository calls = %d, want 0", repo.eventsCalls)
	}

	want := domain.AdminListeningEventPage{
		Items:  []domain.AdminListeningEvent{{ID: 7}},
		Total:  1,
		Limit:  25,
		Offset: 0,
	}
	var (
		gotFilter domain.AdminListeningEventFilter
		gotNow    time.Time
	)
	repo.eventsFn = func(
		_ context.Context,
		filter domain.AdminListeningEventFilter,
		now time.Time,
	) (domain.AdminListeningEventPage, error) {
		gotFilter = filter
		gotNow = now
		return want, nil
	}

	got, err := service.ListeningEvents(context.Background(), domain.AdminListeningEventFilter{
		Days:      7,
		Limit:     domain.DefaultAdminListeningLimit,
		EventType: " skip ",
		Search:    " rock ",
	})
	if err != nil {
		t.Fatalf("ListeningEvents() error = %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ListeningEvents() = %+v, want %+v", got, want)
	}
	if gotFilter.Days != 7 || gotFilter.Limit != domain.DefaultAdminListeningLimit ||
		gotFilter.EventType != "skip" || gotFilter.Search != "rock" {
		t.Errorf("repository filter = %+v", gotFilter)
	}
	if !gotNow.Equal(localNow.UTC()) || gotNow.Location() != time.UTC {
		t.Errorf("repository now = %s (%s), want UTC %s", gotNow, gotNow.Location(), localNow.UTC())
	}
}

func TestServiceExportValidationAndPassThrough(t *testing.T) {
	repo := &fakeRepository{}
	service, err := NewService(repo)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	localNow := time.Date(2026, 12, 25, 15, 0, 0, 0, time.FixedZone("UTC+3", 3*60*60))
	service.now = func() time.Time { return localNow }

	for _, days := range []int{0, -1, domain.MaxAdminDays + 1} {
		if err := service.StreamListeningExport(context.Background(), days, func(domain.AdminListeningExportRow) error {
			t.Fatal("emit called on invalid days")
			return nil
		}); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("StreamListeningExport(%d) error = %v, want ErrValidation", days, err)
		}
		if err := service.StreamRecommendationExport(context.Background(), days, func(domain.AdminRecommendationExportRow) error {
			t.Fatal("emit called on invalid days")
			return nil
		}); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("StreamRecommendationExport(%d) error = %v, want ErrValidation", days, err)
		}
	}
	if repo.listenExpCalls != 0 || repo.recoExpCalls != 0 {
		t.Fatalf("repository export calls = %d/%d, want 0/0", repo.listenExpCalls, repo.recoExpCalls)
	}

	var (
		listenDays int
		listenNow  time.Time
		recoDays   int
		recoNow    time.Time
	)
	repo.listeningExportFn = func(
		_ context.Context,
		days int,
		now time.Time,
		emit func(domain.AdminListeningExportRow) error,
	) error {
		listenDays = days
		listenNow = now
		return emit(domain.AdminListeningExportRow{EventID: 1})
	}
	repo.recoExportFn = func(
		_ context.Context,
		days int,
		now time.Time,
		emit func(domain.AdminRecommendationExportRow) error,
	) error {
		recoDays = days
		recoNow = now
		return emit(domain.AdminRecommendationExportRow{RankPosition: 2})
	}

	if err := service.StreamListeningExport(context.Background(), 7, func(row domain.AdminListeningExportRow) error {
		if row.EventID != 1 {
			t.Errorf("listening row = %+v", row)
		}
		return nil
	}); err != nil {
		t.Fatalf("StreamListeningExport() error = %v", err)
	}
	if err := service.StreamRecommendationExport(context.Background(), 30, func(row domain.AdminRecommendationExportRow) error {
		if row.RankPosition != 2 {
			t.Errorf("recommendation row = %+v", row)
		}
		return nil
	}); err != nil {
		t.Fatalf("StreamRecommendationExport() error = %v", err)
	}
	if listenDays != 7 || !listenNow.Equal(localNow.UTC()) || recoDays != 30 || !recoNow.Equal(localNow.UTC()) {
		t.Errorf(
			"export calls = listen(%d,%s) reco(%d,%s)",
			listenDays,
			listenNow,
			recoDays,
			recoNow,
		)
	}
}
