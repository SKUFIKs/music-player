package postgres

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

func adminInsertUser(
	t *testing.T,
	ctx context.Context,
	db *testDB,
	username string,
	role domain.Role,
	createdAt time.Time,
) uuid.UUID {
	t.Helper()
	id := mustUUIDv7(t)
	_, err := db.pool.Exec(ctx, `
		INSERT INTO users (id, username, password_hash, role, created_at)
		VALUES ($1, $2, $3, $4, $5)
	`, id, username, "hash-"+username, string(role), createdAt)
	if err != nil {
		t.Fatalf("insert admin test user %q: %v", username, err)
	}
	return id
}

func adminInsertTrack(
	t *testing.T,
	ctx context.Context,
	db *testDB,
	artist, title string,
	durationSec int,
) uuid.UUID {
	t.Helper()
	id := mustUUIDv7(t)
	_, err := db.pool.Exec(ctx, `
		INSERT INTO tracks (id, artist, title, duration_sec)
		VALUES ($1, $2, $3, $4)
	`, id, artist, title, durationSec)
	if err != nil {
		t.Fatalf("insert admin test track %q: %v", title, err)
	}
	return id
}

func adminInsertEvent(
	t *testing.T,
	ctx context.Context,
	db *testDB,
	userID, trackID uuid.UUID,
	eventType domain.EventType,
	listenPercent int,
	createdAt time.Time,
) {
	t.Helper()
	_, err := db.pool.Exec(ctx, `
		INSERT INTO listening_events (user_id, track_id, event_type, listen_percent, created_at)
		VALUES ($1, $2, $3, $4, $5)
	`, userID, trackID, string(eventType), listenPercent, createdAt)
	if err != nil {
		t.Fatalf("insert admin test event %s: %v", eventType, err)
	}
}

func assertApprox(t *testing.T, label string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("%s = %v, want %v", label, got, want)
	}
}

func TestIntegrationAdminOverviewAnalytics(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)

	now := time.Date(2026, 12, 25, 15, 30, 0, 0, time.UTC)
	nowWithOffset := now.In(time.FixedZone("UTC+3", 3*60*60))
	from := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	to := now

	u1 := adminInsertUser(t, ctx, db, "admin-old", domain.RoleAdmin, now.Add(-10*24*time.Hour))
	u2 := adminInsertUser(t, ctx, db, "new-boundary-from", domain.RoleUser, from)
	u3 := adminInsertUser(t, ctx, db, "old-before-from", domain.RoleUser, from.Add(-time.Second))
	u4 := adminInsertUser(t, ctx, db, "new-boundary-to", domain.RoleUser, to)
	_ = adminInsertUser(t, ctx, db, "future-user", domain.RoleUser, to.Add(time.Hour))

	t1 := adminInsertTrack(t, ctx, db, "Alpha", "Song A", 200)
	t2 := adminInsertTrack(t, ctx, db, "Beta", "Song B", 300)
	t3 := adminInsertTrack(t, ctx, db, "Gamma", "Song C", 400)
	_ = adminInsertTrack(t, ctx, db, "Delta", "Song D", 100)

	for i := 0; i < 2; i++ {
		if _, err := db.pool.Exec(ctx, `
			INSERT INTO playlists (id, owner_id, title)
			VALUES ($1, $2, $3)
		`, mustUUIDv7(t), u1, "Playlist "+uuid.NewString()); err != nil {
			t.Fatalf("insert admin test playlist: %v", err)
		}
	}

	// Day 12-23: minutes = (200 + 100 + 40) / 60 = 340 / 60.
	adminInsertEvent(t, ctx, db, u2, t1, domain.EventPlayComplete, 100, from)
	adminInsertEvent(t, ctx, db, u2, t1, domain.EventPlayComplete, 50, time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC))
	adminInsertEvent(t, ctx, db, u1, t1, domain.EventSkip, 20, time.Date(2026, 12, 23, 11, 0, 0, 0, time.UTC))
	// Day 12-24 intentionally has no events.
	// Day 12-25: minutes = (300 + 300 + 40) / 60 = 640 / 60.
	adminInsertEvent(t, ctx, db, u3, t2, domain.EventRepeat, 100, time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC))
	adminInsertEvent(t, ctx, db, u2, t2, domain.EventPlayComplete, 100, to)
	adminInsertEvent(t, ctx, db, u3, t2, domain.EventLike, 100, time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC))
	adminInsertEvent(t, ctx, db, u1, t3, domain.EventDislike, 0, time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC))
	adminInsertEvent(t, ctx, db, u1, t3, domain.EventSkip, 10, time.Date(2026, 12, 25, 13, 0, 0, 0, time.UTC))
	// Outside the period: before from and after to.
	adminInsertEvent(t, ctx, db, u1, t1, domain.EventPlayComplete, 100, from.Add(-time.Second))
	adminInsertEvent(t, ctx, db, u2, t1, domain.EventPlayComplete, 100, to.Add(time.Second))

	overview, err := db.store.AdminOverview(ctx, 3, nowWithOffset)
	if err != nil {
		t.Fatalf("AdminOverview() error = %v", err)
	}

	if !overview.GeneratedAt.Equal(now) || overview.GeneratedAt.Location() != time.UTC {
		t.Errorf("GeneratedAt = %s (%s), want UTC %s", overview.GeneratedAt, overview.GeneratedAt.Location(), now)
	}
	if overview.Period.Days != 3 {
		t.Errorf("Period.Days = %d, want 3", overview.Period.Days)
	}
	if !overview.Period.From.Equal(from) || overview.Period.From.Location() != time.UTC {
		t.Errorf("Period.From = %s (%s), want UTC %s", overview.Period.From, overview.Period.From.Location(), from)
	}
	if !overview.Period.To.Equal(to) || overview.Period.To.Location() != time.UTC {
		t.Errorf("Period.To = %s (%s), want UTC %s", overview.Period.To, overview.Period.To.Location(), to)
	}

	s := overview.Summary
	if s.TotalUsers != 5 || s.NewUsers != 2 || s.ActiveListeners != 3 {
		t.Errorf("user metrics = total %d new %d active %d, want 5/2/3", s.TotalUsers, s.NewUsers, s.ActiveListeners)
	}
	if s.TotalEvents != 8 || s.PlayComplete != 3 || s.Skips != 2 || s.Repeats != 1 || s.Likes != 1 || s.Dislikes != 1 {
		t.Errorf("event summary = %+v", s)
	}
	assertApprox(t, "CompletionRate", s.CompletionRate, 0.6)
	assertApprox(t, "SkipRate", s.SkipRate, 0.4)
	assertApprox(t, "ListeningMinutes", s.ListeningMinutes, 980.0/60.0)
	if s.TotalTracks != 4 || s.TotalPlaylists != 2 {
		t.Errorf("catalog counts = tracks %d playlists %d, want 4/2", s.TotalTracks, s.TotalPlaylists)
	}

	if len(overview.Daily) != 3 {
		t.Fatalf("Daily length = %d, want 3", len(overview.Daily))
	}
	wantDaily := []domain.AdminDailyStat{
		{
			Date:             "2026-12-23",
			Events:           3,
			ActiveListeners:  2,
			PlayComplete:     2,
			Skips:            1,
			Repeats:          0,
			Likes:            0,
			Dislikes:         0,
			ListeningMinutes: 340.0 / 60.0,
		},
		{Date: "2026-12-24"},
		{
			Date:             "2026-12-25",
			Events:           5,
			ActiveListeners:  3,
			PlayComplete:     1,
			Skips:            1,
			Repeats:          1,
			Likes:            1,
			Dislikes:         1,
			ListeningMinutes: 640.0 / 60.0,
		},
	}
	for i := range wantDaily {
		got := overview.Daily[i]
		want := wantDaily[i]
		if got.Date != want.Date || got.Events != want.Events || got.ActiveListeners != want.ActiveListeners ||
			got.PlayComplete != want.PlayComplete || got.Skips != want.Skips || got.Repeats != want.Repeats ||
			got.Likes != want.Likes || got.Dislikes != want.Dislikes {
			t.Errorf("Daily[%d] = %+v, want %+v", i, got, want)
		}
		assertApprox(t, "daily listening minutes", got.ListeningMinutes, want.ListeningMinutes)
	}

	wantEventTypes := []struct {
		eventType domain.EventType
		count     int
		share     float64
	}{
		{domain.EventPlayComplete, 3, 3.0 / 8.0},
		{domain.EventSkip, 2, 2.0 / 8.0},
		{domain.EventRepeat, 1, 1.0 / 8.0},
		{domain.EventLike, 1, 1.0 / 8.0},
		{domain.EventDislike, 1, 1.0 / 8.0},
		{domain.EventAddToPlaylist, 0, 0},
	}
	if len(overview.EventTypes) != len(wantEventTypes) {
		t.Fatalf("EventTypes length = %d, want %d", len(overview.EventTypes), len(wantEventTypes))
	}
	for i, want := range wantEventTypes {
		got := overview.EventTypes[i]
		if got.EventType != want.eventType || got.Count != want.count {
			t.Errorf("EventTypes[%d] = %+v, want type %s count %d", i, got, want.eventType, want.count)
		}
		assertApprox(t, "event share", got.Share, want.share)
	}

	wantTop := []domain.AdminTopTrack{
		{
			TrackID:          t1,
			Artist:           "Alpha",
			Title:            "Song A",
			Events:           3,
			PlayComplete:     2,
			Skips:            1,
			Repeats:          0,
			Likes:            0,
			Dislikes:         0,
			UniqueListeners:  2,
			ListeningMinutes: 340.0 / 60.0,
		},
		{
			TrackID:          t2,
			Artist:           "Beta",
			Title:            "Song B",
			Events:           3,
			PlayComplete:     1,
			Skips:            0,
			Repeats:          1,
			Likes:            1,
			Dislikes:         0,
			UniqueListeners:  2,
			ListeningMinutes: 10.0,
		},
		{
			TrackID:          t3,
			Artist:           "Gamma",
			Title:            "Song C",
			Events:           2,
			PlayComplete:     0,
			Skips:            1,
			Repeats:          0,
			Likes:            0,
			Dislikes:         1,
			UniqueListeners:  1,
			ListeningMinutes: 40.0 / 60.0,
		},
	}
	if len(overview.TopTracks) != len(wantTop) {
		t.Fatalf("TopTracks length = %d, want %d; got %+v", len(overview.TopTracks), len(wantTop), overview.TopTracks)
	}
	for i, want := range wantTop {
		got := overview.TopTracks[i]
		if got.TrackID != want.TrackID || got.Artist != want.Artist || got.Title != want.Title ||
			got.Events != want.Events || got.PlayComplete != want.PlayComplete || got.Skips != want.Skips ||
			got.Repeats != want.Repeats || got.Likes != want.Likes || got.Dislikes != want.Dislikes ||
			got.UniqueListeners != want.UniqueListeners {
			t.Errorf("TopTracks[%d] = %+v, want %+v", i, got, want)
		}
		assertApprox(t, "top track listening minutes", got.ListeningMinutes, want.ListeningMinutes)
	}
	if u4 == uuid.Nil {
		t.Fatal("boundary user ID must not be nil")
	}

	empty, err := db.store.AdminOverview(ctx, 1, time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("AdminOverview(empty period) error = %v", err)
	}
	if empty.Summary.TotalUsers != 5 || empty.Summary.NewUsers != 0 || empty.Summary.TotalEvents != 0 ||
		empty.Summary.ActiveListeners != 0 || empty.Summary.CompletionRate != 0 || empty.Summary.SkipRate != 0 ||
		empty.Summary.ListeningMinutes != 0 || empty.Summary.TotalTracks != 4 || empty.Summary.TotalPlaylists != 2 {
		t.Errorf("empty period summary = %+v", empty.Summary)
	}
	if len(empty.Daily) != 1 || empty.Daily[0] != (domain.AdminDailyStat{Date: "2026-01-01"}) {
		t.Errorf("empty period daily = %+v", empty.Daily)
	}
	if len(empty.EventTypes) != 6 {
		t.Fatalf("empty period event types length = %d, want 6", len(empty.EventTypes))
	}
	for _, item := range empty.EventTypes {
		if item.Count != 0 || item.Share != 0 {
			t.Errorf("empty period event type = %+v, want zero count/share", item)
		}
	}
	if empty.TopTracks == nil || len(empty.TopTracks) != 0 {
		t.Errorf("empty period top tracks = %#v, want empty non-nil slice", empty.TopTracks)
	}
	if empty.Daily == nil {
		t.Error("empty period daily slice is nil")
	}
}

func TestIntegrationAdminTopTracksOrderingAndLimit(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)

	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	userID := adminInsertUser(t, ctx, db, "listener", domain.RoleUser, now.Add(-24*time.Hour))

	trackE := adminInsertTrack(t, ctx, db, "Artist E", "Track E", 120)
	trackD := adminInsertTrack(t, ctx, db, "Amy", "A", 60)
	trackC := adminInsertTrack(t, ctx, db, "Amy", "Z", 60)
	trackA := adminInsertTrack(t, ctx, db, "Zed", "A", 60)
	trackB := adminInsertTrack(t, ctx, db, "Zed", "B", 60)

	adminInsertEvent(t, ctx, db, userID, trackE, domain.EventPlayComplete, 100, now.Add(-time.Hour))
	adminInsertEvent(t, ctx, db, userID, trackE, domain.EventPlayComplete, 100, now.Add(-2*time.Hour))
	adminInsertEvent(t, ctx, db, userID, trackD, domain.EventPlayComplete, 100, now.Add(-3*time.Hour))
	adminInsertEvent(t, ctx, db, userID, trackC, domain.EventPlayComplete, 100, now.Add(-4*time.Hour))
	adminInsertEvent(t, ctx, db, userID, trackA, domain.EventPlayComplete, 100, now.Add(-5*time.Hour))
	adminInsertEvent(t, ctx, db, userID, trackA, domain.EventSkip, 10, now.Add(-5*time.Hour))
	adminInsertEvent(t, ctx, db, userID, trackA, domain.EventLike, 100, now.Add(-5*time.Hour))
	adminInsertEvent(t, ctx, db, userID, trackA, domain.EventLike, 100, now.Add(-5*time.Hour))
	adminInsertEvent(t, ctx, db, userID, trackB, domain.EventPlayComplete, 100, now.Add(-6*time.Hour))
	adminInsertEvent(t, ctx, db, userID, trackB, domain.EventSkip, 10, now.Add(-6*time.Hour))

	for i := 0; i < 6; i++ {
		filler := adminInsertTrack(t, ctx, db, "Filler", "F"+string(rune('0'+i)), 60)
		adminInsertEvent(t, ctx, db, userID, filler, domain.EventDislike, 0, now.Add(-7*time.Hour))
	}

	overview, err := db.store.AdminOverview(ctx, 7, now)
	if err != nil {
		t.Fatalf("AdminOverview() error = %v", err)
	}
	if len(overview.TopTracks) != 10 {
		t.Fatalf("TopTracks length = %d, want 10 (LIMIT 10)", len(overview.TopTracks))
	}
	wantOrder := []uuid.UUID{trackE, trackD, trackC, trackA, trackB}
	for i, want := range wantOrder {
		if overview.TopTracks[i].TrackID != want {
			t.Errorf("TopTracks[%d].TrackID = %s, want %s (full order: %+v)", i, overview.TopTracks[i].TrackID, want, overview.TopTracks)
		}
	}
}

func TestIntegrationAdminListInvites(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)

	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	nowWithOffset := now.In(time.FixedZone("UTC+3", 3*60*60))

	adminID := adminInsertUser(t, ctx, db, "admin", domain.RoleAdmin, now.Add(-30*24*time.Hour))
	listenerID := adminInsertUser(t, ctx, db, "listener", domain.RoleUser, now.Add(-10*24*time.Hour))

	usedAtA := time.Date(2026, 12, 20, 11, 0, 0, 0, time.UTC)
	invites := []domain.InviteCode{
		{
			Code:      "INV-A",
			CreatedBy: &adminID,
			UsedBy:    &listenerID,
			ExpiresAt: time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC),
			UsedAt:    &usedAtA,
			CreatedAt: time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC),
		},
		{
			Code:      "INV-B",
			ExpiresAt: now,
			CreatedAt: time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC),
		},
		{
			Code:      "INV-C",
			CreatedBy: &adminID,
			ExpiresAt: now.Add(24 * time.Hour),
			CreatedAt: time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC),
		},
		{
			Code:      "INV-D",
			CreatedBy: &adminID,
			ExpiresAt: now.Add(24 * time.Hour),
			CreatedAt: time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC),
		},
		{
			Code:      "INV-E",
			CreatedBy: &adminID,
			ExpiresAt: now.Add(2 * time.Hour),
			CreatedAt: time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC),
		},
	}
	for _, invite := range invites {
		if err := db.store.CreateInvite(ctx, invite); err != nil {
			t.Fatalf("create invite %s: %v", invite.Code, err)
		}
	}

	all, err := db.store.ListInvites(ctx, 20, 0, nowWithOffset)
	if err != nil {
		t.Fatalf("ListInvites() error = %v", err)
	}
	if all.Total != 5 || all.Limit != 20 || all.Offset != 0 {
		t.Errorf("page metadata = %+v, want total 5 limit 20 offset 0", all)
	}
	assertInviteCodes(t, all.Items, []string{"INV-E", "INV-D", "INV-C", "INV-B", "INV-A"})

	byCode := make(map[string]domain.AdminInviteItem, len(all.Items))
	for _, item := range all.Items {
		byCode[item.Code] = item
	}

	itemA := byCode["INV-A"]
	if itemA.Status != "used" || itemA.CreatedByUsername != "admin" ||
		itemA.UsedByUsername == nil || *itemA.UsedByUsername != "listener" ||
		itemA.UsedAt == nil || !itemA.UsedAt.Equal(usedAtA) ||
		!itemA.ExpiresAt.Equal(invites[0].ExpiresAt) || !itemA.CreatedAt.Equal(invites[0].CreatedAt) {
		t.Errorf("INV-A = %+v, want used with listener/used_at", itemA)
	}
	if itemA.ExpiresAt.Location() != time.UTC || itemA.CreatedAt.Location() != time.UTC ||
		itemA.UsedAt == nil || itemA.UsedAt.Location() != time.UTC {
		t.Errorf("INV-A timestamps are not UTC: %+v", itemA)
	}

	itemB := byCode["INV-B"]
	if itemB.Status != "expired" || itemB.CreatedByUsername != "" ||
		itemB.UsedByUsername != nil || itemB.UsedAt != nil ||
		!itemB.ExpiresAt.Equal(now) || itemB.CreatedAt.Location() != time.UTC {
		t.Errorf("INV-B = %+v, want expired with empty creator and null used fields", itemB)
	}

	itemC := byCode["INV-C"]
	if itemC.Status != "active" || itemC.CreatedByUsername != "admin" ||
		itemC.UsedByUsername != nil || itemC.UsedAt != nil {
		t.Errorf("INV-C = %+v, want active", itemC)
	}
	itemD := byCode["INV-D"]
	if itemD.Status != "active" {
		t.Errorf("INV-D = %+v, want active", itemD)
	}
	itemE := byCode["INV-E"]
	if itemE.Status != "active" {
		t.Errorf("INV-E = %+v, want active", itemE)
	}

	page1, err := db.store.ListInvites(ctx, 2, 0, now)
	if err != nil {
		t.Fatalf("ListInvites(2, 0) error = %v", err)
	}
	if page1.Total != 5 || page1.Limit != 2 || page1.Offset != 0 {
		t.Errorf("page1 metadata = %+v", page1)
	}
	assertInviteCodes(t, page1.Items, []string{"INV-E", "INV-D"})

	page2, err := db.store.ListInvites(ctx, 2, 2, now)
	if err != nil {
		t.Fatalf("ListInvites(2, 2) error = %v", err)
	}
	assertInviteCodes(t, page2.Items, []string{"INV-C", "INV-B"})

	page3, err := db.store.ListInvites(ctx, 2, 4, now)
	if err != nil {
		t.Fatalf("ListInvites(2, 4) error = %v", err)
	}
	assertInviteCodes(t, page3.Items, []string{"INV-A"})

	empty, err := db.store.ListInvites(ctx, 2, 10, now)
	if err != nil {
		t.Fatalf("ListInvites(2, 10) error = %v", err)
	}
	if empty.Total != 5 || empty.Items == nil || len(empty.Items) != 0 {
		t.Errorf("offset past end = %+v, want total 5 and empty non-nil items", empty)
	}

	if _, err := db.store.ListInvites(ctx, 0, 0, now); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("ListInvites(0, 0) error = %v, want ErrValidation", err)
	}
	if _, err := db.store.AdminOverview(ctx, 0, now); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("AdminOverview(0) error = %v, want ErrValidation", err)
	}
}

func assertInviteCodes(t *testing.T, items []domain.AdminInviteItem, want []string) {
	t.Helper()
	if len(items) != len(want) {
		t.Fatalf("invite items = %d, want %d: %+v", len(items), len(want), items)
	}
	for i, wantCode := range want {
		if items[i].Code != wantCode {
			t.Errorf("items[%d].Code = %s, want %s", i, items[i].Code, wantCode)
		}
	}
}

func TestIntegrationAdminListeningEventsAndExports(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)

	now := time.Date(2026, 12, 25, 15, 30, 0, 0, time.UTC)
	alice := adminInsertUser(t, ctx, db, "alice", domain.RoleUser, now.Add(-48*time.Hour))
	bob := adminInsertUser(t, ctx, db, "bob", domain.RoleUser, now.Add(-48*time.Hour))
	track1 := adminInsertTrack(t, ctx, db, "100% Artist", "Hit", 200)
	track2 := adminInsertTrack(t, ctx, db, "Other_Artist", "Song", 100)

	recommendationID := mustUUIDv7(t)
	batchID := mustUUIDv7(t)
	_, err := db.pool.Exec(ctx, `
		INSERT INTO recommendation_impressions (
			id, batch_id, user_id, track_id, artist, title,
			source_bucket, graph_provider, rank_position, predicted_score, shown_at
		)
		VALUES ($1, $2, $3, $4, '100% Artist', 'Hit', 'familiar', 'none', 1, 0.75, $5)
	`, recommendationID, batchID, alice, track1, now.Add(-time.Hour))
	if err != nil {
		t.Fatalf("insert recommendation impression: %v", err)
	}

	adminInsertEvent(t, ctx, db, alice, track1, domain.EventPlayComplete, 100, now.Add(-50*time.Minute))
	adminInsertEvent(t, ctx, db, bob, track2, domain.EventSkip, 15, now.Add(-40*time.Minute))
	if _, err := db.pool.Exec(ctx, `
		INSERT INTO listening_events (
			user_id, track_id, event_type, listen_percent, created_at, recommendation_id
		)
		VALUES ($1, $2, 'play_complete', 100, $3, $4)
	`, alice, track1, now.Add(-30*time.Minute), recommendationID); err != nil {
		t.Fatalf("insert attributed event: %v", err)
	}

	page, err := db.store.AdminListeningEvents(ctx, domain.AdminListeningEventFilter{
		Days:   3,
		Limit:  2,
		Offset: 0,
	}, now)
	if err != nil {
		t.Fatalf("AdminListeningEvents() error = %v", err)
	}
	if page.Total != 3 || len(page.Items) != 2 || page.Limit != 2 || page.Offset != 0 {
		t.Fatalf("page = %+v, want total 3 and 2 newest items", page)
	}
	if page.Items[0].Username != "alice" || page.Items[0].RecommendationID == nil ||
		*page.Items[0].RecommendationID != recommendationID {
		t.Errorf("newest event = %+v", page.Items[0])
	}
	if page.Items[1].Username != "bob" || page.Items[1].EventType != domain.EventSkip {
		t.Errorf("second event = %+v", page.Items[1])
	}

	filtered, err := db.store.AdminListeningEvents(ctx, domain.AdminListeningEventFilter{
		Days:      3,
		Limit:     10,
		EventType: string(domain.EventSkip),
	}, now)
	if err != nil {
		t.Fatalf("filtered AdminListeningEvents() error = %v", err)
	}
	if filtered.Total != 1 || len(filtered.Items) != 1 || filtered.Items[0].Username != "bob" {
		t.Errorf("event_type filter = %+v", filtered)
	}

	searched, err := db.store.AdminListeningEvents(ctx, domain.AdminListeningEventFilter{
		Days:   3,
		Limit:  10,
		Search: "100%",
	}, now)
	if err != nil {
		t.Fatalf("searched AdminListeningEvents() error = %v", err)
	}
	if searched.Total != 2 {
		t.Errorf("literal %% search total = %d, want 2", searched.Total)
	}

	var listeningRows []domain.AdminListeningExportRow
	if err := db.store.StreamAdminListeningExport(
		ctx,
		3,
		now,
		func(row domain.AdminListeningExportRow) error {
			listeningRows = append(listeningRows, row)
			return nil
		},
	); err != nil {
		t.Fatalf("StreamAdminListeningExport() error = %v", err)
	}
	if len(listeningRows) != 3 {
		t.Fatalf("listening export rows = %d, want 3", len(listeningRows))
	}
	if listeningRows[0].EventID == 0 || listeningRows[0].RecommendationID == nil {
		t.Errorf("listening export first row = %+v", listeningRows[0])
	}

	var recoRows []domain.AdminRecommendationExportRow
	if err := db.store.StreamAdminRecommendationExport(
		ctx,
		3,
		now,
		func(row domain.AdminRecommendationExportRow) error {
			recoRows = append(recoRows, row)
			return nil
		},
	); err != nil {
		t.Fatalf("StreamAdminRecommendationExport() error = %v", err)
	}
	if len(recoRows) != 1 {
		t.Fatalf("recommendation export rows = %d, want 1", len(recoRows))
	}
	row := recoRows[0]
	if row.RecommendationID != recommendationID || row.Username != "alice" ||
		row.TrackID == nil || *row.TrackID != track1 ||
		row.SourceBucket != domain.RecoBucketFamiliar ||
		row.GraphProvider != domain.RecoProviderNone ||
		row.PlayComplete != 1 || row.Skips != 0 || row.Likes != 0 || row.Dislikes != 0 {
		t.Errorf("recommendation export row = %+v", row)
	}
}
