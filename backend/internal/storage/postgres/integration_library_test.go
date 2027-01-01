package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

func TestIntegrationFindUserByID(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)

	alex := insertTestUser(t, ctx, db, "alex", domain.RoleAdmin)

	found, err := db.store.FindUserByID(ctx, alex.ID)
	if err != nil {
		t.Fatalf("FindUserByID(alex) error = %v", err)
	}
	assertUserEqual(t, found, alex)

	for _, id := range []uuid.UUID{uuid.Nil, mustUUIDv7(t)} {
		if _, err := db.store.FindUserByID(ctx, id); !errors.Is(err, domain.ErrUserNotFound) {
			t.Fatalf("FindUserByID(%s) error = %v, want ErrUserNotFound", id, err)
		}
	}
}

type likedFixture struct {
	owner       domain.User
	other       domain.User
	dislikeOnly domain.User
	tracks      map[string]uuid.UUID
	times       map[string]time.Time
}

func setupLikedFixture(t *testing.T, ctx context.Context, db *testDB) likedFixture {
	t.Helper()

	f := likedFixture{
		owner:       insertTestUser(t, ctx, db, "owner", domain.RoleUser),
		other:       insertTestUser(t, ctx, db, "other", domain.RoleUser),
		dislikeOnly: insertTestUser(t, ctx, db, "dislike-only", domain.RoleUser),
		tracks:      make(map[string]uuid.UUID),
		times:       make(map[string]time.Time),
	}

	trackIDs := map[string]string{
		"t1": "33333333-3333-7333-8333-333333333331",
		"t2": "33333333-3333-7333-8333-333333333332",
		"t3": "33333333-3333-7333-8333-333333333333",
		"t4": "33333333-3333-7333-8333-333333333334",
		"t5": "33333333-3333-7333-8333-333333333335",
		"t6": "33333333-3333-7333-8333-333333333336",
	}
	for key, raw := range trackIDs {
		id := uuid.MustParse(raw)
		f.tracks[key] = id
		artist := "Artist " + key
		title := "Title " + key
		album := "Album " + key
		cover := "https://example.com/" + key + ".jpg"
		duration := 100
		if key == "t4" {
			artist = "Rick Astley"
			title = "Never Gonna Give You Up"
			album = "Whenever You Need Somebody"
			cover = "https://example.com/rick.jpg"
			duration = 213
		}
		if _, err := db.pool.Exec(ctx, `
			INSERT INTO tracks (id, artist, title, album, duration_sec, cover_url)
			VALUES ($1, $2, $3, $4, $5, $6)
		`, id, artist, title, album, duration, cover); err != nil {
			t.Fatalf("insert track %s: %v", key, err)
		}
	}

	base := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	f.times["t1"] = base
	f.times["t2"] = base.Add(2 * time.Hour)
	f.times["t3"] = base.Add(2 * time.Hour)
	f.times["t4"] = base.Add(time.Hour)
	f.times["t5"] = base.Add(3 * time.Hour)
	f.times["t6"] = base.Add(4 * time.Hour)

	reactions := []struct {
		user     uuid.UUID
		trackKey string
		reaction int
		at       time.Time
	}{
		{user: f.owner.ID, trackKey: "t1", reaction: 1, at: f.times["t1"]},
		{user: f.owner.ID, trackKey: "t2", reaction: 1, at: f.times["t2"]},
		{user: f.owner.ID, trackKey: "t3", reaction: 1, at: f.times["t3"]},
		{user: f.owner.ID, trackKey: "t4", reaction: 1, at: f.times["t4"]},
		{user: f.owner.ID, trackKey: "t5", reaction: -1, at: f.times["t5"]},
		{user: f.other.ID, trackKey: "t2", reaction: 1, at: f.times["t6"]},
		{user: f.other.ID, trackKey: "t6", reaction: 1, at: f.times["t6"]},
		{user: f.dislikeOnly.ID, trackKey: "t1", reaction: -1, at: f.times["t6"]},
	}
	for _, r := range reactions {
		if _, err := db.pool.Exec(ctx, `
			INSERT INTO user_track_reactions (user_id, track_id, reaction, updated_at)
			VALUES ($1, $2, $3, $4)
		`, r.user, f.tracks[r.trackKey], r.reaction, r.at); err != nil {
			t.Fatalf("insert reaction %s/%s: %v", r.user, r.trackKey, err)
		}
	}

	// t4 has three sources across two providers to verify stable ordering.
	sources := []struct {
		provider   domain.Provider
		externalID string
	}{
		{provider: domain.ProviderYTMusic, externalID: "zeta"},
		{provider: domain.ProviderYTMusic, externalID: "alpha"},
		{provider: domain.ProviderSoundCloud, externalID: "sc-1"},
	}
	for _, s := range sources {
		if _, err := db.pool.Exec(ctx, `
			INSERT INTO track_sources (id, track_id, provider, external_id)
			VALUES ($1, $2, $3, $4)
		`, mustUUIDv7(t), f.tracks["t4"], string(s.provider), s.externalID); err != nil {
			t.Fatalf("insert source %s/%s: %v", s.provider, s.externalID, err)
		}
	}

	return f
}

func TestIntegrationListLikedTracks(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)
	f := setupLikedFixture(t, ctx, db)

	items, total, err := db.store.ListLikedTracks(ctx, f.owner.ID, 50, 0)
	if err != nil {
		t.Fatalf("ListLikedTracks() error = %v", err)
	}
	if total != 4 {
		t.Fatalf("total = %d, want 4", total)
	}
	if len(items) != 4 {
		t.Fatalf("items length = %d, want 4", len(items))
	}

	wantOrder := []string{"t3", "t2", "t4", "t1"}
	for i, key := range wantOrder {
		if items[i].TrackID != f.tracks[key] {
			t.Errorf("items[%d].TrackID = %s, want %s (%s)", i, items[i].TrackID, f.tracks[key], key)
		}
		if !items[i].LikedAt.Equal(f.times[key]) {
			t.Errorf("items[%d].LikedAt = %s, want %s", i, items[i].LikedAt, f.times[key])
		}
	}

	t4 := items[2]
	if t4.Artist != "Rick Astley" ||
		t4.Title != "Never Gonna Give You Up" ||
		t4.Album != "Whenever You Need Somebody" ||
		t4.DurationSec != 213 ||
		t4.CoverURL != "https://example.com/rick.jpg" {
		t.Errorf("t4 metadata = %+v", t4)
	}
	wantSources := []domain.TrackSource{
		{Provider: domain.ProviderSoundCloud, ExternalID: "sc-1"},
		{Provider: domain.ProviderYTMusic, ExternalID: "alpha"},
		{Provider: domain.ProviderYTMusic, ExternalID: "zeta"},
	}
	if len(t4.Sources) != len(wantSources) {
		t.Fatalf("t4 sources = %+v, want %+v", t4.Sources, wantSources)
	}
	for i, want := range wantSources {
		if t4.Sources[i] != want {
			t.Errorf("t4.Sources[%d] = %+v, want %+v", i, t4.Sources[i], want)
		}
	}
	for _, check := range []struct {
		index int
		key   string
	}{{0, "t3"}, {1, "t2"}, {3, "t1"}} {
		item := items[check.index]
		key := check.key
		if item.Sources == nil {
			t.Errorf("%s sources is nil, want empty non-nil slice", key)
		}
		if len(item.Sources) != 0 {
			t.Errorf("%s sources = %+v, want empty", key, item.Sources)
		}
	}
}

func TestIntegrationListLikedTracksPaginationAndIsolation(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)
	f := setupLikedFixture(t, ctx, db)

	pages := []struct {
		name      string
		limit     int
		offset    int
		wantKeys  []string
		wantTotal int
	}{
		{name: "first page", limit: 2, offset: 0, wantKeys: []string{"t3", "t2"}, wantTotal: 4},
		{name: "second page", limit: 2, offset: 2, wantKeys: []string{"t4", "t1"}, wantTotal: 4},
		{name: "middle page", limit: 1, offset: 1, wantKeys: []string{"t2"}, wantTotal: 4},
		{name: "page beyond end", limit: 2, offset: 10, wantKeys: nil, wantTotal: 4},
		{name: "exact limit", limit: 4, offset: 0, wantKeys: []string{"t3", "t2", "t4", "t1"}, wantTotal: 4},
	}
	for _, page := range pages {
		t.Run(page.name, func(t *testing.T) {
			items, total, err := db.store.ListLikedTracks(ctx, f.owner.ID, page.limit, page.offset)
			if err != nil {
				t.Fatalf("ListLikedTracks() error = %v", err)
			}
			if total != page.wantTotal {
				t.Fatalf("total = %d, want %d", total, page.wantTotal)
			}
			if items == nil {
				t.Fatal("items is nil, want non-nil slice")
			}
			if len(items) != len(page.wantKeys) {
				t.Fatalf("items length = %d, want %d", len(items), len(page.wantKeys))
			}
			for i, key := range page.wantKeys {
				if items[i].TrackID != f.tracks[key] {
					t.Errorf("items[%d].TrackID = %s, want %s (%s)", i, items[i].TrackID, f.tracks[key], key)
				}
			}
			for i := range items {
				if items[i].Sources == nil {
					t.Errorf("items[%d].Sources is nil, want non-nil slice", i)
				}
			}
		})
	}

	t.Run("dislike is excluded", func(t *testing.T) {
		items, total, err := db.store.ListLikedTracks(ctx, f.owner.ID, 100, 0)
		if err != nil {
			t.Fatalf("ListLikedTracks() error = %v", err)
		}
		for _, item := range items {
			if item.TrackID == f.tracks["t5"] {
				t.Fatal("disliked track t5 was returned")
			}
		}
		if total != 4 {
			t.Fatalf("total = %d, want 4", total)
		}
	})

	t.Run("other user likes are isolated", func(t *testing.T) {
		items, total, err := db.store.ListLikedTracks(ctx, f.other.ID, 50, 0)
		if err != nil {
			t.Fatalf("ListLikedTracks(other) error = %v", err)
		}
		if total != 2 || len(items) != 2 {
			t.Fatalf("other likes total=%d len=%d, want 2/2", total, len(items))
		}
		want := []uuid.UUID{f.tracks["t6"], f.tracks["t2"]}
		for i, wantID := range want {
			if items[i].TrackID != wantID {
				t.Errorf("other items[%d] = %s, want %s", i, items[i].TrackID, wantID)
			}
		}
	})

	t.Run("user with only dislikes gets empty list", func(t *testing.T) {
		items, total, err := db.store.ListLikedTracks(ctx, f.dislikeOnly.ID, 50, 0)
		if err != nil {
			t.Fatalf("ListLikedTracks(dislikeOnly) error = %v", err)
		}
		if total != 0 || len(items) != 0 || items == nil {
			t.Fatalf("dislikeOnly likes = (%v, total=%d), want non-nil empty list and total 0", items, total)
		}
	})

	t.Run("unknown user gets empty list", func(t *testing.T) {
		items, total, err := db.store.ListLikedTracks(ctx, mustUUIDv7(t), 50, 0)
		if err != nil {
			t.Fatalf("ListLikedTracks(unknown user) error = %v", err)
		}
		if total != 0 || len(items) != 0 || items == nil {
			t.Fatalf("unknown user likes = (%v, total=%d), want non-nil empty list and total 0", items, total)
		}
	})

	t.Run("nil user id gets empty list", func(t *testing.T) {
		items, total, err := db.store.ListLikedTracks(ctx, uuid.Nil, 50, 0)
		if err != nil {
			t.Fatalf("ListLikedTracks(nil user) error = %v", err)
		}
		if total != 0 || len(items) != 0 || items == nil {
			t.Fatalf("nil user likes = (%v, total=%d), want non-nil empty list and total 0", items, total)
		}
	})
}

func TestIntegrationListLikedTracksRejectsInvalidPagination(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)
	f := setupLikedFixture(t, ctx, db)

	cases := []struct {
		name   string
		limit  int
		offset int
	}{
		{name: "zero limit", limit: 0, offset: 0},
		{name: "negative limit", limit: -1, offset: 0},
		{name: "limit too large", limit: domain.MaxLikesLimit + 1, offset: 0},
		{name: "negative offset", limit: 10, offset: -1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			items, total, err := db.store.ListLikedTracks(ctx, f.owner.ID, tc.limit, tc.offset)
			if !errors.Is(err, domain.ErrValidation) {
				t.Fatalf("ListLikedTracks(%d, %d) error = %v, want ErrValidation", tc.limit, tc.offset, err)
			}
			if items != nil || total != 0 {
				t.Fatalf("ListLikedTracks(invalid) = (%v, %d), want (nil, 0)", items, total)
			}
		})
	}
}
