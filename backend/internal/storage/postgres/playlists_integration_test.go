package postgres

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

func playlistTestCreate(
	t *testing.T,
	ctx context.Context,
	db *testDB,
	ownerID uuid.UUID,
	title string,
	collaborative bool,
) domain.Playlist {
	t.Helper()
	playlist, err := db.store.CreatePlaylist(ctx, ownerID, domain.PlaylistCreateInput{
		Title:           title,
		IsCollaborative: collaborative,
	})
	if err != nil {
		t.Fatalf("CreatePlaylist(%q) error = %v", title, err)
	}
	return playlist
}

func playlistTestInsertFullTrack(
	t *testing.T,
	ctx context.Context,
	db *testDB,
	artist, title, album string,
	durationSec int,
	coverURL string,
) uuid.UUID {
	t.Helper()
	id := mustUUIDv7(t)
	_, err := db.pool.Exec(ctx, `
		INSERT INTO tracks (id, artist, title, album, duration_sec, cover_url)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, id, artist, title, album, durationSec, coverURL)
	if err != nil {
		t.Fatalf("insert track %q: %v", title, err)
	}
	return id
}

func playlistTestInsertSource(
	t *testing.T,
	ctx context.Context,
	db *testDB,
	trackID uuid.UUID,
	provider domain.Provider,
	externalID string,
) {
	t.Helper()
	_, err := db.pool.Exec(ctx, `
		INSERT INTO track_sources (id, track_id, provider, external_id)
		VALUES ($1, $2, $3, $4)
	`, mustUUIDv7(t), trackID, string(provider), externalID)
	if err != nil {
		t.Fatalf("insert track source (%s, %s): %v", provider, externalID, err)
	}
}

func playlistTestInsertPlaylistFixture(
	t *testing.T,
	ctx context.Context,
	db *testDB,
	id, ownerID uuid.UUID,
	title string,
	collaborative bool,
	createdAt, updatedAt time.Time,
) {
	t.Helper()
	_, err := db.pool.Exec(ctx, `
		INSERT INTO playlists (id, owner_id, title, is_collaborative, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, id, ownerID, title, collaborative, createdAt, updatedAt)
	if err != nil {
		t.Fatalf("insert playlist fixture %q: %v", title, err)
	}
}

func playlistTestInsertPlaylistTrackFixture(
	t *testing.T,
	ctx context.Context,
	db *testDB,
	playlistID, trackID uuid.UUID,
	addedBy *uuid.UUID,
	position int,
	addedAt time.Time,
) {
	t.Helper()
	_, err := db.pool.Exec(ctx, `
		INSERT INTO playlist_tracks (playlist_id, track_id, added_by, position, added_at)
		VALUES ($1, $2, $3, $4, $5)
	`, playlistID, trackID, uuidPtrArg(addedBy), position, addedAt)
	if err != nil {
		t.Fatalf("insert playlist track fixture: %v", err)
	}
}

func playlistTestSetUpdatedAt(
	t *testing.T,
	ctx context.Context,
	db *testDB,
	playlistID uuid.UUID,
	updatedAt time.Time,
) {
	t.Helper()
	tag, err := db.pool.Exec(ctx, `
		UPDATE playlists SET updated_at = $2 WHERE id = $1
	`, playlistID, updatedAt)
	if err != nil {
		t.Fatalf("set playlist updated_at: %v", err)
	}
	if tag.RowsAffected() != 1 {
		t.Fatalf("set playlist updated_at rows affected = %d, want 1", tag.RowsAffected())
	}
}

func playlistTestUpdatedAt(
	t *testing.T,
	ctx context.Context,
	db *testDB,
	playlistID uuid.UUID,
) time.Time {
	t.Helper()
	var updatedAt time.Time
	if err := db.pool.QueryRow(ctx, `
		SELECT updated_at FROM playlists WHERE id = $1
	`, playlistID).Scan(&updatedAt); err != nil {
		t.Fatalf("load playlist updated_at: %v", err)
	}
	return updatedAt
}

func playlistTestAddTrack(
	t *testing.T,
	ctx context.Context,
	db *testDB,
	userID, playlistID, trackID uuid.UUID,
) domain.PlaylistTrackAdded {
	t.Helper()
	added, err := db.store.AddTrackToPlaylist(ctx, userID, playlistID, domain.PlaylistAddTrackInput{
		TrackID: trackID,
	})
	if err != nil {
		t.Fatalf("AddTrackToPlaylist(%s) error = %v", trackID, err)
	}
	return added
}

func playlistTestCountTracks(
	t *testing.T,
	ctx context.Context,
	db *testDB,
	playlistID uuid.UUID,
) int {
	t.Helper()
	var count int
	if err := db.pool.QueryRow(ctx, `
		SELECT count(*) FROM playlist_tracks WHERE playlist_id = $1
	`, playlistID).Scan(&count); err != nil {
		t.Fatalf("count playlist tracks: %v", err)
	}
	return count
}

func playlistTestTrackIDs(detail domain.PlaylistDetail) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(detail.Tracks))
	for _, track := range detail.Tracks {
		ids = append(ids, track.TrackID)
	}
	return ids
}

func playlistTestEqualUUIDs(got, want []uuid.UUID) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func TestIntegrationPlaylistCreate(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)
	owner := insertTestUser(t, ctx, db, "alice", domain.RoleUser)

	empty, err := db.store.ListPlaylists(ctx, owner.ID)
	if err != nil {
		t.Fatalf("ListPlaylists(empty) error = %v", err)
	}
	if empty == nil || len(empty) != 0 {
		t.Fatalf("ListPlaylists(empty) = %#v, want non-nil empty slice", empty)
	}

	for _, title := range []string{
		"",
		"   ",
		"\t\n",
		strings.Repeat("a", 201),
		strings.Repeat("ж", 201),
		string([]byte{'a', 0xff}),
	} {
		if _, err := db.store.CreatePlaylist(ctx, owner.ID, domain.PlaylistCreateInput{
			Title: title,
		}); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("CreatePlaylist(%q) error = %v, want ErrValidation", title, err)
		}
	}
	if got := countRows(t, ctx, db, "playlists"); got != 0 {
		t.Fatalf("playlists after invalid creates = %d, want 0", got)
	}

	if _, err := db.store.CreatePlaylist(ctx, mustUUIDv7(t), domain.PlaylistCreateInput{
		Title: "Orphan",
	}); !errors.Is(err, domain.ErrUserNotFound) {
		t.Fatalf("CreatePlaylist(missing owner) error = %v, want ErrUserNotFound", err)
	}
	if got := countRows(t, ctx, db, "playlists"); got != 0 {
		t.Fatalf("playlists after missing owner = %d, want 0", got)
	}

	created, err := db.store.CreatePlaylist(ctx, owner.ID, domain.PlaylistCreateInput{
		Title:           "  Road trip  ",
		IsCollaborative: false,
	})
	if err != nil {
		t.Fatalf("CreatePlaylist(private) error = %v", err)
	}
	if created.ID == uuid.Nil || created.ID.Version() != uuid.Version(7) {
		t.Errorf("created ID = %s (version %d), want UUIDv7", created.ID, created.ID.Version())
	}
	if created.OwnerID != owner.ID || created.OwnerUsername != "alice" {
		t.Errorf("owner = (%s, %q), want (%s, %q)", created.OwnerID, created.OwnerUsername, owner.ID, "alice")
	}
	if created.Title != "Road trip" {
		t.Errorf("Title = %q, want Road trip", created.Title)
	}
	if created.IsCollaborative || created.TrackCount != 0 {
		t.Errorf("IsCollaborative/TrackCount = (%v, %d), want (false, 0)", created.IsCollaborative, created.TrackCount)
	}
	if created.CreatedAt.IsZero() || created.UpdatedAt.IsZero() {
		t.Errorf("timestamps are zero: created=%v updated=%v", created.CreatedAt, created.UpdatedAt)
	}
	if !created.CreatedAt.Equal(created.UpdatedAt) {
		t.Errorf("created_at=%s != updated_at=%s on creation", created.CreatedAt, created.UpdatedAt)
	}

	var (
		title, ownerUsername string
		isCollaborative      bool
		createdAt, updatedAt time.Time
	)
	err = db.pool.QueryRow(ctx, `
		SELECT p.title, u.username, p.is_collaborative, p.created_at, p.updated_at
		FROM playlists p
		JOIN users u ON u.id = p.owner_id
		WHERE p.id = $1
	`, created.ID).Scan(&title, &ownerUsername, &isCollaborative, &createdAt, &updatedAt)
	if err != nil {
		t.Fatalf("load created playlist: %v", err)
	}
	if title != "Road trip" || ownerUsername != "alice" || isCollaborative {
		t.Errorf("persisted playlist = (%q, %q, collab=%v)", title, ownerUsername, isCollaborative)
	}
	if !createdAt.Equal(created.CreatedAt) || !updatedAt.Equal(created.UpdatedAt) {
		t.Errorf("persisted timestamps (%s, %s) != returned (%s, %s)", createdAt, updatedAt, created.CreatedAt, created.UpdatedAt)
	}

	longTitle := strings.Repeat("я", 200)
	shared, err := db.store.CreatePlaylist(ctx, owner.ID, domain.PlaylistCreateInput{
		Title:           longTitle,
		IsCollaborative: true,
	})
	if err != nil {
		t.Fatalf("CreatePlaylist(200 runes) error = %v", err)
	}
	if shared.Title != longTitle || !shared.IsCollaborative || shared.TrackCount != 0 {
		t.Errorf("shared playlist = (%q..., collab=%v, count=%d), want 200 runes collaborative", shared.Title[:10], shared.IsCollaborative, shared.TrackCount)
	}
	if shared.ID == created.ID {
		t.Fatal("two created playlists received the same ID")
	}
	if got := countRows(t, ctx, db, "playlists"); got != 2 {
		t.Fatalf("playlists count = %d, want 2", got)
	}
}

func TestIntegrationPlaylistListVisibilityAndOrdering(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)
	alice := insertTestUser(t, ctx, db, "alice", domain.RoleUser)
	bob := insertTestUser(t, ctx, db, "bob", domain.RoleUser)
	carol := insertTestUser(t, ctx, db, "carol", domain.RoleUser)
	dave := insertTestUser(t, ctx, db, "dave", domain.RoleUser)
	track1 := insertTestTrack(t, ctx, db, "Artist 1", "Track 1")
	track2 := insertTestTrack(t, ctx, db, "Artist 2", "Track 2")

	base := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	pa1 := uuid.MustParse("10000000-0000-7000-8000-000000000001")
	pa2 := uuid.MustParse("10000000-0000-7000-8000-000000000002")
	pa3 := uuid.MustParse("10000000-0000-7000-8000-000000000003")
	pb1 := uuid.MustParse("10000000-0000-7000-8000-000000000004")
	pb2 := uuid.MustParse("10000000-0000-7000-8000-000000000005")
	pc1 := uuid.MustParse("10000000-0000-7000-8000-000000000006")

	playlistTestInsertPlaylistFixture(t, ctx, db, pa1, alice.ID, "Alice private old", false, base.Add(-time.Hour), base)
	playlistTestInsertPlaylistFixture(t, ctx, db, pa2, alice.ID, "Alice private newer", false, base.Add(-time.Hour), base.Add(2*time.Hour))
	playlistTestInsertPlaylistFixture(t, ctx, db, pa3, alice.ID, "Alice shared", true, base.Add(-time.Hour), base.Add(2*time.Hour))
	playlistTestInsertPlaylistFixture(t, ctx, db, pb1, bob.ID, "Bob private", false, base.Add(-time.Hour), base.Add(3*time.Hour))
	playlistTestInsertPlaylistFixture(t, ctx, db, pb2, bob.ID, "Bob shared", true, base.Add(-time.Hour), base.Add(2*time.Hour))
	playlistTestInsertPlaylistFixture(t, ctx, db, pc1, carol.ID, "Carol shared", true, base.Add(-time.Hour), base.Add(time.Hour))

	playlistTestInsertPlaylistTrackFixture(t, ctx, db, pa2, track1, &alice.ID, 1, base)
	playlistTestInsertPlaylistTrackFixture(t, ctx, db, pa2, track2, &alice.ID, 2, base)
	playlistTestInsertPlaylistTrackFixture(t, ctx, db, pb2, track1, &bob.ID, 1, base)
	playlistTestInsertPlaylistTrackFixture(t, ctx, db, pc1, track2, &carol.ID, 1, base)

	listAndCompare := func(t *testing.T, userID uuid.UUID, wantIDs []uuid.UUID) []domain.Playlist {
		t.Helper()
		got, err := db.store.ListPlaylists(ctx, userID)
		if err != nil {
			t.Fatalf("ListPlaylists(%s) error = %v", userID, err)
		}
		if got == nil {
			t.Fatal("ListPlaylists returned nil slice, want non-nil")
		}
		gotIDs := make([]uuid.UUID, 0, len(got))
		for _, item := range got {
			gotIDs = append(gotIDs, item.ID)
		}
		if !playlistTestEqualUUIDs(gotIDs, wantIDs) {
			t.Fatalf("ListPlaylists(%s) IDs = %v, want %v", userID, gotIDs, wantIDs)
		}
		return got
	}

	aliceList := listAndCompare(t, alice.ID, []uuid.UUID{pb2, pa3, pa2, pc1, pa1})
	wantTitles := map[uuid.UUID]string{
		pa1: "Alice private old",
		pa2: "Alice private newer",
		pa3: "Alice shared",
		pb2: "Bob shared",
		pc1: "Carol shared",
	}
	wantOwners := map[uuid.UUID]string{
		pa1: "alice",
		pa2: "alice",
		pa3: "alice",
		pb2: "bob",
		pc1: "carol",
	}
	wantCounts := map[uuid.UUID]int{pa1: 0, pa2: 2, pa3: 0, pb2: 1, pc1: 1}
	for _, item := range aliceList {
		if item.Title != wantTitles[item.ID] {
			t.Errorf("playlist %s title = %q, want %q", item.ID, item.Title, wantTitles[item.ID])
		}
		if item.OwnerUsername != wantOwners[item.ID] {
			t.Errorf("playlist %s owner_username = %q, want %q", item.ID, item.OwnerUsername, wantOwners[item.ID])
		}
		if item.TrackCount != wantCounts[item.ID] {
			t.Errorf("playlist %s track_count = %d, want %d", item.ID, item.TrackCount, wantCounts[item.ID])
		}
		if item.CreatedAt.IsZero() || item.UpdatedAt.IsZero() {
			t.Errorf("playlist %s has zero timestamps", item.ID)
		}
	}

	listAndCompare(t, bob.ID, []uuid.UUID{pb1, pb2, pa3, pc1})
	listAndCompare(t, carol.ID, []uuid.UUID{pb2, pa3, pc1})
	listAndCompare(t, dave.ID, []uuid.UUID{pb2, pa3, pc1})
}

func TestIntegrationPlaylistGetDetail(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)
	alice := insertTestUser(t, ctx, db, "alice", domain.RoleUser)
	bob := insertTestUser(t, ctx, db, "bob", domain.RoleUser)

	track1 := playlistTestInsertFullTrack(t, ctx, db, "Artist One", "Song One", "Album One", 201, "https://cover.example/1.jpg")
	track2 := playlistTestInsertFullTrack(t, ctx, db, "Artist Two", "Song Two", "Album Two", 202, "https://cover.example/2.jpg")
	track3 := playlistTestInsertFullTrack(t, ctx, db, "Artist Three", "Song Three", "", 203, "")

	// Insert sources out of order to verify stable (provider, external_id) sorting.
	playlistTestInsertSource(t, ctx, db, track1, domain.ProviderYTMusic, "yt-z")
	playlistTestInsertSource(t, ctx, db, track1, domain.ProviderSoundCloud, "sc-b")
	playlistTestInsertSource(t, ctx, db, track1, domain.ProviderYTMusic, "yt-a")
	playlistTestInsertSource(t, ctx, db, track2, domain.ProviderYTMusic, "yt-x")
	playlistTestInsertSource(t, ctx, db, track2, domain.ProviderSoundCloud, "sc-a")

	private := playlistTestCreate(t, ctx, db, alice.ID, "Private", false)
	playlistTestAddTrack(t, ctx, db, alice.ID, private.ID, track1)
	playlistTestAddTrack(t, ctx, db, alice.ID, private.ID, track2)
	playlistTestAddTrack(t, ctx, db, alice.ID, private.ID, track3)

	detail, err := db.store.GetPlaylist(ctx, alice.ID, private.ID)
	if err != nil {
		t.Fatalf("GetPlaylist(owner) error = %v", err)
	}
	if detail.ID != private.ID || detail.OwnerID != alice.ID || detail.OwnerUsername != "alice" {
		t.Errorf("detail metadata = (id=%s owner=%s username=%q)", detail.ID, detail.OwnerID, detail.OwnerUsername)
	}
	if detail.Title != "Private" || detail.IsCollaborative {
		t.Errorf("detail title/collab = (%q, %v)", detail.Title, detail.IsCollaborative)
	}
	if detail.TrackCount != 3 || len(detail.Tracks) != 3 {
		t.Fatalf("detail track count = %d, len(tracks) = %d, want 3", detail.TrackCount, len(detail.Tracks))
	}
	wantTracks := []struct {
		id       uuid.UUID
		artist   string
		title    string
		album    string
		duration int
		cover    string
	}{
		{track1, "Artist One", "Song One", "Album One", 201, "https://cover.example/1.jpg"},
		{track2, "Artist Two", "Song Two", "Album Two", 202, "https://cover.example/2.jpg"},
		{track3, "Artist Three", "Song Three", "", 203, ""},
	}
	for i, want := range wantTracks {
		got := detail.Tracks[i]
		if got.TrackID != want.id || got.Artist != want.artist || got.Title != want.title ||
			got.Album != want.album || got.DurationSec != want.duration || got.CoverURL != want.cover {
			t.Errorf("track[%d] = %+v, want %+v", i, got, want)
		}
		if got.Position != i+1 {
			t.Errorf("track[%d].position = %d, want %d", i, got.Position, i+1)
		}
		if got.AddedBy == nil || *got.AddedBy != alice.ID {
			t.Errorf("track[%d].added_by = %v, want %s", i, got.AddedBy, alice.ID)
		}
		if got.AddedAt.IsZero() {
			t.Errorf("track[%d].added_at is zero", i)
		}
		if got.Sources == nil {
			t.Errorf("track[%d].sources is nil, want non-nil slice", i)
		}
	}

	wantSources := [][]domain.TrackSource{
		{
			{Provider: domain.ProviderSoundCloud, ExternalID: "sc-b"},
			{Provider: domain.ProviderYTMusic, ExternalID: "yt-a"},
			{Provider: domain.ProviderYTMusic, ExternalID: "yt-z"},
		},
		{
			{Provider: domain.ProviderSoundCloud, ExternalID: "sc-a"},
			{Provider: domain.ProviderYTMusic, ExternalID: "yt-x"},
		},
		{},
	}
	for i, want := range wantSources {
		got := detail.Tracks[i].Sources
		if len(got) != len(want) {
			t.Fatalf("track[%d].sources = %+v, want %+v", i, got, want)
		}
		for j := range want {
			if got[j] != want[j] {
				t.Errorf("track[%d].sources[%d] = %+v, want %+v", i, j, got[j], want[j])
			}
		}
	}

	if _, err := db.store.GetPlaylist(ctx, bob.ID, private.ID); !errors.Is(err, domain.ErrPlaylistForbidden) {
		t.Fatalf("GetPlaylist(foreign private) error = %v, want ErrPlaylistForbidden", err)
	}
	if _, err := db.store.GetPlaylist(ctx, alice.ID, mustUUIDv7(t)); !errors.Is(err, domain.ErrPlaylistNotFound) {
		t.Fatalf("GetPlaylist(missing) error = %v, want ErrPlaylistNotFound", err)
	}

	empty := playlistTestCreate(t, ctx, db, alice.ID, "Empty", false)
	emptyDetail, err := db.store.GetPlaylist(ctx, alice.ID, empty.ID)
	if err != nil {
		t.Fatalf("GetPlaylist(empty) error = %v", err)
	}
	if emptyDetail.Tracks == nil || len(emptyDetail.Tracks) != 0 || emptyDetail.TrackCount != 0 {
		t.Fatalf("empty detail tracks = %#v, count = %d, want non-nil empty slice and 0", emptyDetail.Tracks, emptyDetail.TrackCount)
	}

	shared := playlistTestCreate(t, ctx, db, alice.ID, "Shared", true)
	playlistTestAddTrack(t, ctx, db, alice.ID, shared.ID, track1)
	playlistTestAddTrack(t, ctx, db, bob.ID, shared.ID, track2)

	sharedDetail, err := db.store.GetPlaylist(ctx, bob.ID, shared.ID)
	if err != nil {
		t.Fatalf("GetPlaylist(shared by collaborator) error = %v", err)
	}
	if sharedDetail.TrackCount != 2 || !playlistTestEqualUUIDs(playlistTestTrackIDs(sharedDetail), []uuid.UUID{track1, track2}) {
		t.Fatalf("shared detail = count %d ids %v, want 2 [%s %s]", sharedDetail.TrackCount, playlistTestTrackIDs(sharedDetail), track1, track2)
	}
	if sharedDetail.Tracks[0].AddedBy == nil || *sharedDetail.Tracks[0].AddedBy != alice.ID {
		t.Errorf("shared track[0].added_by = %v, want %s", sharedDetail.Tracks[0].AddedBy, alice.ID)
	}
	if sharedDetail.Tracks[1].AddedBy == nil || *sharedDetail.Tracks[1].AddedBy != bob.ID {
		t.Errorf("shared track[1].added_by = %v, want %s", sharedDetail.Tracks[1].AddedBy, bob.ID)
	}

	// Deleting a collaborator keeps the playlist entry but clears added_by.
	if _, err := db.pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, bob.ID); err != nil {
		t.Fatalf("delete collaborator user: %v", err)
	}
	afterDelete, err := db.store.GetPlaylist(ctx, alice.ID, shared.ID)
	if err != nil {
		t.Fatalf("GetPlaylist(shared after collaborator delete) error = %v", err)
	}
	if len(afterDelete.Tracks) != 2 {
		t.Fatalf("shared tracks after collaborator delete = %d, want 2", len(afterDelete.Tracks))
	}
	if afterDelete.Tracks[1].AddedBy != nil {
		t.Errorf("track added by deleted collaborator has added_by = %s, want nil", afterDelete.Tracks[1].AddedBy)
	}
	if afterDelete.Tracks[0].AddedBy == nil || *afterDelete.Tracks[0].AddedBy != alice.ID {
		t.Errorf("owner track added_by changed to %v after collaborator delete", afterDelete.Tracks[0].AddedBy)
	}
}

func TestIntegrationPlaylistUpdate(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)
	alice := insertTestUser(t, ctx, db, "alice", domain.RoleUser)
	bob := insertTestUser(t, ctx, db, "bob", domain.RoleUser)
	trackID := insertTestTrack(t, ctx, db, "Artist", "Track")

	playlist := playlistTestCreate(t, ctx, db, alice.ID, "Old title", false)
	playlistTestAddTrack(t, ctx, db, alice.ID, playlist.ID, trackID)
	old := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	playlistTestSetUpdatedAt(t, ctx, db, playlist.ID, old)

	if _, err := db.store.UpdatePlaylist(ctx, alice.ID, mustUUIDv7(t), domain.PlaylistUpdateInput{
		IsCollaborative: boolPointer(true),
	}); !errors.Is(err, domain.ErrPlaylistNotFound) {
		t.Fatalf("UpdatePlaylist(missing) error = %v, want ErrPlaylistNotFound", err)
	}

	emptyTitle := "   "
	tooLong := strings.Repeat("n", 201)
	for name, input := range map[string]domain.PlaylistUpdateInput{
		"empty":       {},
		"empty title": {Title: stringPointer("")},
		"space title": {Title: &emptyTitle},
		"long title":  {Title: &tooLong},
	} {
		if _, err := db.store.UpdatePlaylist(ctx, alice.ID, playlist.ID, input); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("UpdatePlaylist(%s) error = %v, want ErrValidation", name, err)
		}
	}
	if got := playlistTestUpdatedAt(t, ctx, db, playlist.ID); !got.Equal(old) {
		t.Errorf("invalid update changed updated_at to %s, want %s", got, old)
	}

	shared := playlistTestCreate(t, ctx, db, alice.ID, "Shared", true)
	for _, id := range []uuid.UUID{playlist.ID, shared.ID} {
		if _, err := db.store.UpdatePlaylist(ctx, bob.ID, id, domain.PlaylistUpdateInput{
			IsCollaborative: boolPointer(false),
		}); !errors.Is(err, domain.ErrPlaylistForbidden) {
			t.Errorf("UpdatePlaylist(foreign %s) error = %v, want ErrPlaylistForbidden", id, err)
		}
	}

	// Title-only update trims the title and preserves the collaboration flag.
	newTitle := "  New title  "
	updated, err := db.store.UpdatePlaylist(ctx, alice.ID, playlist.ID, domain.PlaylistUpdateInput{
		Title: &newTitle,
	})
	if err != nil {
		t.Fatalf("UpdatePlaylist(title) error = %v", err)
	}
	if newTitle != "  New title  " {
		t.Errorf("caller title pointer was mutated to %q", newTitle)
	}
	if updated.ID != playlist.ID || updated.Title != "New title" || updated.IsCollaborative {
		t.Errorf("updated playlist = %+v, want trimmed title and private flag", updated)
	}
	if updated.OwnerUsername != "alice" || updated.TrackCount != 1 {
		t.Errorf("updated owner/count = (%q, %d), want (alice, 1)", updated.OwnerUsername, updated.TrackCount)
	}
	if !updated.UpdatedAt.After(old) {
		t.Errorf("updated_at = %s, want after %s", updated.UpdatedAt, old)
	}
	if !updated.CreatedAt.Equal(playlist.CreatedAt) {
		t.Errorf("created_at changed to %s, want %s", updated.CreatedAt, playlist.CreatedAt)
	}

	// Make sure the response came from persisted data.
	var persistedTitle string
	if err := db.pool.QueryRow(ctx, `SELECT title FROM playlists WHERE id = $1`, playlist.ID).Scan(&persistedTitle); err != nil {
		t.Fatalf("load updated title: %v", err)
	}
	if persistedTitle != "New title" {
		t.Errorf("persisted title = %q, want New title", persistedTitle)
	}

	// Collaboration-only update flips visibility.
	old = time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)
	playlistTestSetUpdatedAt(t, ctx, db, playlist.ID, old)
	updated, err = db.store.UpdatePlaylist(ctx, alice.ID, playlist.ID, domain.PlaylistUpdateInput{
		IsCollaborative: boolPointer(true),
	})
	if err != nil {
		t.Fatalf("UpdatePlaylist(collaborative) error = %v", err)
	}
	if !updated.IsCollaborative || updated.Title != "New title" || updated.TrackCount != 1 {
		t.Errorf("collaborative update result = %+v", updated)
	}
	if !updated.UpdatedAt.After(old) {
		t.Errorf("updated_at after collaborative update = %s, want after %s", updated.UpdatedAt, old)
	}
	if _, err := db.store.GetPlaylist(ctx, bob.ID, playlist.ID); err != nil {
		t.Errorf("GetPlaylist after enabling collaboration error = %v", err)
	}

	// Both fields in one request.
	finalTitle := "  Final  "
	updated, err = db.store.UpdatePlaylist(ctx, alice.ID, playlist.ID, domain.PlaylistUpdateInput{
		Title:           &finalTitle,
		IsCollaborative: boolPointer(false),
	})
	if err != nil {
		t.Fatalf("UpdatePlaylist(both) error = %v", err)
	}
	if updated.Title != "Final" || updated.IsCollaborative {
		t.Errorf("both-fields update result = %+v", updated)
	}
	if _, err := db.store.GetPlaylist(ctx, bob.ID, playlist.ID); !errors.Is(err, domain.ErrPlaylistForbidden) {
		t.Errorf("GetPlaylist after disabling collaboration error = %v, want ErrPlaylistForbidden", err)
	}
}

func boolPointer(value bool) *bool {
	return &value
}

func stringPointer(value string) *string {
	return &value
}

func TestIntegrationPlaylistDelete(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)
	alice := insertTestUser(t, ctx, db, "alice", domain.RoleUser)
	bob := insertTestUser(t, ctx, db, "bob", domain.RoleUser)
	carol := insertTestUser(t, ctx, db, "carol", domain.RoleUser)
	track1 := insertTestTrack(t, ctx, db, "Artist 1", "Track 1")
	track2 := insertTestTrack(t, ctx, db, "Artist 2", "Track 2")

	private := playlistTestCreate(t, ctx, db, alice.ID, "Private", false)
	playlistTestAddTrack(t, ctx, db, alice.ID, private.ID, track1)
	playlistTestAddTrack(t, ctx, db, alice.ID, private.ID, track2)
	shared := playlistTestCreate(t, ctx, db, alice.ID, "Shared", true)
	playlistTestAddTrack(t, ctx, db, alice.ID, shared.ID, track1)
	carolPlaylist := playlistTestCreate(t, ctx, db, carol.ID, "Carol", false)

	for _, id := range []uuid.UUID{private.ID, shared.ID} {
		if err := db.store.DeletePlaylist(ctx, bob.ID, id); !errors.Is(err, domain.ErrPlaylistForbidden) {
			t.Errorf("DeletePlaylist(foreign %s) error = %v, want ErrPlaylistForbidden", id, err)
		}
		var exists bool
		if err := db.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM playlists WHERE id = $1)`, id).Scan(&exists); err != nil {
			t.Fatalf("check playlist persists after forbidden delete: %v", err)
		}
		if !exists {
			t.Fatalf("playlist %s was deleted by non-owner", id)
		}
	}
	if err := db.store.DeletePlaylist(ctx, alice.ID, mustUUIDv7(t)); !errors.Is(err, domain.ErrPlaylistNotFound) {
		t.Fatalf("DeletePlaylist(missing) error = %v, want ErrPlaylistNotFound", err)
	}

	if err := db.store.DeletePlaylist(ctx, alice.ID, private.ID); err != nil {
		t.Fatalf("DeletePlaylist(private) error = %v", err)
	}
	if got := playlistTestCountTracks(t, ctx, db, private.ID); got != 0 {
		t.Errorf("playlist_tracks after playlist delete = %d, want 0 (cascade)", got)
	}
	if got := countRows(t, ctx, db, "tracks"); got != 2 {
		t.Errorf("canonical tracks count after playlist delete = %d, want 2", got)
	}
	if _, err := db.store.GetPlaylist(ctx, alice.ID, private.ID); !errors.Is(err, domain.ErrPlaylistNotFound) {
		t.Errorf("GetPlaylist(deleted) error = %v, want ErrPlaylistNotFound", err)
	}
	if err := db.store.DeletePlaylist(ctx, alice.ID, private.ID); !errors.Is(err, domain.ErrPlaylistNotFound) {
		t.Errorf("second DeletePlaylist error = %v, want ErrPlaylistNotFound", err)
	}

	if err := db.store.DeletePlaylist(ctx, alice.ID, shared.ID); err != nil {
		t.Fatalf("DeletePlaylist(shared) error = %v", err)
	}
	if _, err := db.store.AddTrackToPlaylist(ctx, bob.ID, shared.ID, domain.PlaylistAddTrackInput{
		TrackID: track2,
	}); !errors.Is(err, domain.ErrPlaylistNotFound) {
		t.Errorf("AddTrackToPlaylist(deleted shared) error = %v, want ErrPlaylistNotFound", err)
	}

	var carolExists bool
	if err := db.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM playlists WHERE id = $1)`, carolPlaylist.ID).Scan(&carolExists); err != nil {
		t.Fatalf("check carol playlist: %v", err)
	}
	if !carolExists {
		t.Error("unrelated playlist was deleted")
	}
}

func TestIntegrationPlaylistAddAndRemoveTracks(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)
	alice := insertTestUser(t, ctx, db, "alice", domain.RoleUser)
	bob := insertTestUser(t, ctx, db, "bob", domain.RoleUser)
	carol := insertTestUser(t, ctx, db, "carol", domain.RoleUser)
	tracks := make([]uuid.UUID, 5)
	for i := range tracks {
		tracks[i] = insertTestTrack(t, ctx, db, "Artist", "Track "+string(rune('A'+i)))
	}

	private := playlistTestCreate(t, ctx, db, alice.ID, "Private", false)
	shared := playlistTestCreate(t, ctx, db, alice.ID, "Shared", true)
	old := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

	if _, err := db.store.AddTrackToPlaylist(ctx, alice.ID, private.ID, domain.PlaylistAddTrackInput{}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("AddTrackToPlaylist(nil track) error = %v, want ErrValidation", err)
	}
	if _, err := db.store.AddTrackToPlaylist(ctx, alice.ID, mustUUIDv7(t), domain.PlaylistAddTrackInput{TrackID: tracks[0]}); !errors.Is(err, domain.ErrPlaylistNotFound) {
		t.Fatalf("AddTrackToPlaylist(missing playlist) error = %v, want ErrPlaylistNotFound", err)
	}
	if _, err := db.store.AddTrackToPlaylist(ctx, bob.ID, private.ID, domain.PlaylistAddTrackInput{TrackID: tracks[0]}); !errors.Is(err, domain.ErrPlaylistForbidden) {
		t.Fatalf("AddTrackToPlaylist(foreign private) error = %v, want ErrPlaylistForbidden", err)
	}
	if _, err := db.store.AddTrackToPlaylist(ctx, alice.ID, private.ID, domain.PlaylistAddTrackInput{TrackID: mustUUIDv7(t)}); !errors.Is(err, domain.ErrTrackNotFound) {
		t.Fatalf("AddTrackToPlaylist(missing track) error = %v, want ErrTrackNotFound", err)
	}
	if got := playlistTestCountTracks(t, ctx, db, private.ID); got != 0 {
		t.Fatalf("private tracks after failed adds = %d, want 0", got)
	}

	playlistTestSetUpdatedAt(t, ctx, db, private.ID, old)
	added := playlistTestAddTrack(t, ctx, db, alice.ID, private.ID, tracks[0])
	if added.TrackID != tracks[0] || added.Position != 1 {
		t.Fatalf("first add = %+v, want track %s position 1", added, tracks[0])
	}
	if got := playlistTestUpdatedAt(t, ctx, db, private.ID); !got.After(old) {
		t.Errorf("updated_at after first add = %s, want after %s", got, old)
	}
	if added := playlistTestAddTrack(t, ctx, db, alice.ID, private.ID, tracks[1]); added.Position != 2 {
		t.Fatalf("second add position = %d, want 2", added.Position)
	}
	if added := playlistTestAddTrack(t, ctx, db, alice.ID, private.ID, tracks[2]); added.Position != 3 {
		t.Fatalf("third add position = %d, want 3", added.Position)
	}

	var addedBy *uuid.UUID
	var addedAt time.Time
	if err := db.pool.QueryRow(ctx, `
		SELECT added_by, added_at
		FROM playlist_tracks
		WHERE playlist_id = $1 AND track_id = $2
	`, private.ID, tracks[0]).Scan(&addedBy, &addedAt); err != nil {
		t.Fatalf("load added track metadata: %v", err)
	}
	if addedBy == nil || *addedBy != alice.ID || addedAt.IsZero() {
		t.Errorf("added metadata = (added_by=%v, added_at=%s)", addedBy, addedAt)
	}

	// Duplicate add fails with 409 semantics and leaves playlist untouched.
	playlistTestSetUpdatedAt(t, ctx, db, private.ID, old)
	if _, err := db.store.AddTrackToPlaylist(ctx, alice.ID, private.ID, domain.PlaylistAddTrackInput{TrackID: tracks[1]}); !errors.Is(err, domain.ErrPlaylistTrackExists) {
		t.Fatalf("AddTrackToPlaylist(duplicate) error = %v, want ErrPlaylistTrackExists", err)
	}
	if got := playlistTestUpdatedAt(t, ctx, db, private.ID); !got.Equal(old) {
		t.Errorf("duplicate add changed updated_at to %s, want %s", got, old)
	}
	if got := playlistTestCountTracks(t, ctx, db, private.ID); got != 3 {
		t.Fatalf("private tracks after duplicate add = %d, want 3", got)
	}

	// Remove permissions and errors.
	if err := db.store.RemoveTrackFromPlaylist(ctx, bob.ID, private.ID, tracks[1]); !errors.Is(err, domain.ErrPlaylistForbidden) {
		t.Fatalf("RemoveTrackFromPlaylist(foreign private) error = %v, want ErrPlaylistForbidden", err)
	}
	if err := db.store.RemoveTrackFromPlaylist(ctx, alice.ID, mustUUIDv7(t), tracks[1]); !errors.Is(err, domain.ErrPlaylistNotFound) {
		t.Fatalf("RemoveTrackFromPlaylist(missing playlist) error = %v, want ErrPlaylistNotFound", err)
	}
	if err := db.store.RemoveTrackFromPlaylist(ctx, alice.ID, private.ID, tracks[3]); !errors.Is(err, domain.ErrPlaylistTrackNotFound) {
		t.Fatalf("RemoveTrackFromPlaylist(missing track) error = %v, want ErrPlaylistTrackNotFound", err)
	}
	if err := db.store.RemoveTrackFromPlaylist(ctx, alice.ID, private.ID, uuid.Nil); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("RemoveTrackFromPlaylist(nil track) error = %v, want ErrValidation", err)
	}

	// Capture added_at before removal to confirm surviving rows are not rewritten.
	before, err := db.store.GetPlaylist(ctx, alice.ID, private.ID)
	if err != nil {
		t.Fatalf("GetPlaylist(before remove) error = %v", err)
	}
	survivingAddedAt := map[uuid.UUID]time.Time{}
	for _, track := range before.Tracks {
		survivingAddedAt[track.TrackID] = track.AddedAt
	}

	playlistTestSetUpdatedAt(t, ctx, db, private.ID, old)
	if err := db.store.RemoveTrackFromPlaylist(ctx, alice.ID, private.ID, tracks[1]); err != nil {
		t.Fatalf("RemoveTrackFromPlaylist(middle) error = %v", err)
	}
	if got := playlistTestUpdatedAt(t, ctx, db, private.ID); !got.After(old) {
		t.Errorf("updated_at after remove = %s, want after %s", got, old)
	}
	afterRemove, err := db.store.GetPlaylist(ctx, alice.ID, private.ID)
	if err != nil {
		t.Fatalf("GetPlaylist(after remove) error = %v", err)
	}
	if afterRemove.TrackCount != 2 || !playlistTestEqualUUIDs(playlistTestTrackIDs(afterRemove), []uuid.UUID{tracks[0], tracks[2]}) {
		t.Fatalf("after middle remove = count %d ids %v, want [%s %s]", afterRemove.TrackCount, playlistTestTrackIDs(afterRemove), tracks[0], tracks[2])
	}
	for i, track := range afterRemove.Tracks {
		if track.Position != i+1 {
			t.Errorf("track[%d].position = %d, want %d", i, track.Position, i+1)
		}
		if !track.AddedAt.Equal(survivingAddedAt[track.TrackID]) {
			t.Errorf("track %s added_at rewritten from %s to %s", track.TrackID, survivingAddedAt[track.TrackID], track.AddedAt)
		}
		if track.AddedBy == nil || *track.AddedBy != alice.ID {
			t.Errorf("track %s added_by changed to %v", track.TrackID, track.AddedBy)
		}
	}

	if err := db.store.RemoveTrackFromPlaylist(ctx, alice.ID, private.ID, tracks[0]); err != nil {
		t.Fatalf("RemoveTrackFromPlaylist(first) error = %v", err)
	}
	if err := db.store.RemoveTrackFromPlaylist(ctx, alice.ID, private.ID, tracks[2]); err != nil {
		t.Fatalf("RemoveTrackFromPlaylist(last) error = %v", err)
	}
	empty, err := db.store.GetPlaylist(ctx, alice.ID, private.ID)
	if err != nil {
		t.Fatalf("GetPlaylist(empty after removes) error = %v", err)
	}
	if empty.TrackCount != 0 || empty.Tracks == nil || len(empty.Tracks) != 0 {
		t.Fatalf("empty playlist = count %d tracks %#v, want 0 and non-nil empty slice", empty.TrackCount, empty.Tracks)
	}
	if err := db.store.RemoveTrackFromPlaylist(ctx, alice.ID, private.ID, tracks[2]); !errors.Is(err, domain.ErrPlaylistTrackNotFound) {
		t.Fatalf("RemoveTrackFromPlaylist(already removed) error = %v, want ErrPlaylistTrackNotFound", err)
	}

	// Re-adding after the playlist is empty starts again from position 1.
	if added := playlistTestAddTrack(t, ctx, db, alice.ID, private.ID, tracks[3]); added.Position != 1 {
		t.Fatalf("re-add after empty position = %d, want 1", added.Position)
	}

	// Collaborative playlist: any user may add and remove tracks.
	if added := playlistTestAddTrack(t, ctx, db, bob.ID, shared.ID, tracks[3]); added.Position != 1 {
		t.Fatalf("bob add to shared position = %d, want 1", added.Position)
	}
	if added := playlistTestAddTrack(t, ctx, db, carol.ID, shared.ID, tracks[4]); added.Position != 2 {
		t.Fatalf("carol add to shared position = %d, want 2", added.Position)
	}
	if added := playlistTestAddTrack(t, ctx, db, alice.ID, shared.ID, tracks[0]); added.Position != 3 {
		t.Fatalf("alice add to shared position = %d, want 3", added.Position)
	}
	sharedDetail, err := db.store.GetPlaylist(ctx, carol.ID, shared.ID)
	if err != nil {
		t.Fatalf("GetPlaylist(shared) error = %v", err)
	}
	if sharedDetail.TrackCount != 3 || !playlistTestEqualUUIDs(playlistTestTrackIDs(sharedDetail), []uuid.UUID{tracks[3], tracks[4], tracks[0]}) {
		t.Fatalf("shared order = %v, want [%s %s %s]", playlistTestTrackIDs(sharedDetail), tracks[3], tracks[4], tracks[0])
	}
	if sharedDetail.Tracks[0].AddedBy == nil || *sharedDetail.Tracks[0].AddedBy != bob.ID {
		t.Errorf("shared track[0].added_by = %v, want bob", sharedDetail.Tracks[0].AddedBy)
	}
	if sharedDetail.Tracks[1].AddedBy == nil || *sharedDetail.Tracks[1].AddedBy != carol.ID {
		t.Errorf("shared track[1].added_by = %v, want carol", sharedDetail.Tracks[1].AddedBy)
	}

	playlistTestSetUpdatedAt(t, ctx, db, shared.ID, old)
	if err := db.store.RemoveTrackFromPlaylist(ctx, carol.ID, shared.ID, tracks[3]); err != nil {
		t.Fatalf("collaborator RemoveTrackFromPlaylist error = %v", err)
	}
	if got := playlistTestUpdatedAt(t, ctx, db, shared.ID); !got.After(old) {
		t.Errorf("shared updated_at after collaborator remove = %s, want after %s", got, old)
	}
	sharedAfter, err := db.store.GetPlaylist(ctx, alice.ID, shared.ID)
	if err != nil {
		t.Fatalf("GetPlaylist(shared after remove) error = %v", err)
	}
	if sharedAfter.TrackCount != 2 || !playlistTestEqualUUIDs(playlistTestTrackIDs(sharedAfter), []uuid.UUID{tracks[4], tracks[0]}) {
		t.Fatalf("shared after remove = count %d ids %v, want [%s %s]", sharedAfter.TrackCount, playlistTestTrackIDs(sharedAfter), tracks[4], tracks[0])
	}
	for i, track := range sharedAfter.Tracks {
		if track.Position != i+1 {
			t.Errorf("shared track[%d].position = %d, want %d", i, track.Position, i+1)
		}
	}
	if sharedAfter.Tracks[0].AddedBy == nil || *sharedAfter.Tracks[0].AddedBy != carol.ID {
		t.Errorf("shared remaining track[0].added_by = %v, want carol", sharedAfter.Tracks[0].AddedBy)
	}
	if err := db.store.RemoveTrackFromPlaylist(ctx, bob.ID, shared.ID, tracks[1]); !errors.Is(err, domain.ErrPlaylistTrackNotFound) {
		t.Fatalf("RemoveTrackFromPlaylist(not in shared) error = %v, want ErrPlaylistTrackNotFound", err)
	}
	if err := db.store.RemoveTrackFromPlaylist(ctx, bob.ID, mustUUIDv7(t), tracks[1]); !errors.Is(err, domain.ErrPlaylistNotFound) {
		t.Fatalf("RemoveTrackFromPlaylist(missing playlist) error = %v, want ErrPlaylistNotFound", err)
	}

	// Summary list reflects the current track count.
	list, err := db.store.ListPlaylists(ctx, alice.ID)
	if err != nil {
		t.Fatalf("ListPlaylists(alice) error = %v", err)
	}
	counts := map[uuid.UUID]int{}
	for _, item := range list {
		counts[item.ID] = item.TrackCount
	}
	if counts[private.ID] != 1 || counts[shared.ID] != 2 {
		t.Errorf("list track counts = private:%d shared:%d, want 1/2", counts[private.ID], counts[shared.ID])
	}
}

func TestIntegrationPlaylistConcurrentTrackOperations(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)
	alice := insertTestUser(t, ctx, db, "alice", domain.RoleUser)

	const workers = 10
	tracks := make([]uuid.UUID, workers)
	for i := range tracks {
		tracks[i] = insertTestTrack(t, ctx, db, "Artist", "Track "+string(rune('A'+i)))
	}
	shared := playlistTestCreate(t, ctx, db, alice.ID, "Concurrent", true)

	type addResult struct {
		position int
		err      error
	}
	results := make(chan addResult, workers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(trackID uuid.UUID) {
			defer wg.Done()
			<-start
			added, err := db.store.AddTrackToPlaylist(ctx, alice.ID, shared.ID, domain.PlaylistAddTrackInput{
				TrackID: trackID,
			})
			results <- addResult{position: added.Position, err: err}
		}(tracks[i])
	}
	close(start)
	wg.Wait()
	close(results)

	seen := make(map[int]bool, workers)
	for res := range results {
		if res.err != nil {
			t.Fatalf("concurrent AddTrackToPlaylist error = %v", res.err)
		}
		if res.position < 1 || res.position > workers {
			t.Fatalf("concurrent position = %d, want 1..%d", res.position, workers)
		}
		if seen[res.position] {
			t.Fatalf("duplicate concurrent position %d", res.position)
		}
		seen[res.position] = true
	}
	for position := 1; position <= workers; position++ {
		if !seen[position] {
			t.Fatalf("missing position %d in concurrent add results", position)
		}
	}

	detail, err := db.store.GetPlaylist(ctx, alice.ID, shared.ID)
	if err != nil {
		t.Fatalf("GetPlaylist(concurrent) error = %v", err)
	}
	if detail.TrackCount != workers || len(detail.Tracks) != workers {
		t.Fatalf("concurrent detail count = %d/%d, want %d", detail.TrackCount, len(detail.Tracks), workers)
	}
	for i, track := range detail.Tracks {
		if track.Position != i+1 {
			t.Errorf("concurrent track[%d].position = %d, want %d", i, track.Position, i+1)
		}
	}

	// Concurrent duplicate adds: exactly one wins.
	duplicatePlaylist := playlistTestCreate(t, ctx, db, alice.ID, "Duplicate race", false)
	const dupWorkers = 8
	dupResults := make(chan error, dupWorkers)
	dupStart := make(chan struct{})
	var dupWG sync.WaitGroup
	for i := 0; i < dupWorkers; i++ {
		dupWG.Add(1)
		go func() {
			defer dupWG.Done()
			<-dupStart
			_, err := db.store.AddTrackToPlaylist(ctx, alice.ID, duplicatePlaylist.ID, domain.PlaylistAddTrackInput{
				TrackID: tracks[0],
			})
			dupResults <- err
		}()
	}
	close(dupStart)
	dupWG.Wait()
	close(dupResults)

	var success, conflicts int
	for err := range dupResults {
		switch {
		case err == nil:
			success++
		case errors.Is(err, domain.ErrPlaylistTrackExists):
			conflicts++
		default:
			t.Fatalf("concurrent duplicate add unexpected error = %v", err)
		}
	}
	if success != 1 || conflicts != dupWorkers-1 {
		t.Fatalf("concurrent duplicate add success=%d conflicts=%d, want 1/%d", success, conflicts, dupWorkers-1)
	}
	if got := playlistTestCountTracks(t, ctx, db, duplicatePlaylist.ID); got != 1 {
		t.Fatalf("duplicate playlist track rows = %d, want 1", got)
	}
}

func TestIntegrationPlaylistCascades(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)
	alice := insertTestUser(t, ctx, db, "alice", domain.RoleUser)
	bob := insertTestUser(t, ctx, db, "bob", domain.RoleUser)
	track1 := insertTestTrack(t, ctx, db, "Artist 1", "Track 1")
	track2 := insertTestTrack(t, ctx, db, "Artist 2", "Track 2")

	shared := playlistTestCreate(t, ctx, db, alice.ID, "Shared", true)
	playlistTestAddTrack(t, ctx, db, alice.ID, shared.ID, track1)
	playlistTestAddTrack(t, ctx, db, bob.ID, shared.ID, track2)
	bobOwn := playlistTestCreate(t, ctx, db, bob.ID, "Bob own", false)
	playlistTestAddTrack(t, ctx, db, bob.ID, bobOwn.ID, track1)

	// Deleting a collaborator cascades their own playlists and nulls added_by in
	// playlists owned by others.
	if _, err := db.pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, bob.ID); err != nil {
		t.Fatalf("delete bob: %v", err)
	}
	if _, err := db.store.GetPlaylist(ctx, alice.ID, bobOwn.ID); !errors.Is(err, domain.ErrPlaylistNotFound) {
		t.Fatalf("deleted owner's playlist error = %v, want ErrPlaylistNotFound", err)
	}
	if got := playlistTestCountTracks(t, ctx, db, bobOwn.ID); got != 0 {
		t.Errorf("deleted owner's playlist_tracks = %d, want 0", got)
	}
	detail, err := db.store.GetPlaylist(ctx, alice.ID, shared.ID)
	if err != nil {
		t.Fatalf("GetPlaylist(shared after bob delete) error = %v", err)
	}
	if detail.TrackCount != 2 {
		t.Fatalf("shared track count after bob delete = %d, want 2", detail.TrackCount)
	}
	if detail.Tracks[0].AddedBy == nil || *detail.Tracks[0].AddedBy != alice.ID {
		t.Errorf("track added by alice changed added_by to %v", detail.Tracks[0].AddedBy)
	}
	if detail.Tracks[1].AddedBy != nil {
		t.Errorf("track added by deleted bob has added_by = %s, want nil", detail.Tracks[1].AddedBy)
	}

	// Deleting a canonical track cascades its playlist_tracks rows only.
	if _, err := db.pool.Exec(ctx, `DELETE FROM tracks WHERE id = $1`, track1); err != nil {
		t.Fatalf("delete track1: %v", err)
	}
	detail, err = db.store.GetPlaylist(ctx, alice.ID, shared.ID)
	if err != nil {
		t.Fatalf("GetPlaylist(shared after track delete) error = %v", err)
	}
	if detail.TrackCount != 1 || detail.Tracks[0].TrackID != track2 {
		t.Fatalf("shared after track delete = count %d tracks %v, want only %s", detail.TrackCount, playlistTestTrackIDs(detail), track2)
	}
	if got := countRows(t, ctx, db, "tracks"); got != 1 {
		t.Errorf("tracks count after track delete = %d, want 1", got)
	}

	// Deleting the owner cascades the playlist and its track entries; canonical
	// tracks stay intact.
	if _, err := db.pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, alice.ID); err != nil {
		t.Fatalf("delete alice: %v", err)
	}
	if got := countRows(t, ctx, db, "playlists"); got != 0 {
		t.Errorf("playlists after owner delete = %d, want 0", got)
	}
	if got := countRows(t, ctx, db, "playlist_tracks"); got != 0 {
		t.Errorf("playlist_tracks after owner delete = %d, want 0", got)
	}
	if got := countRows(t, ctx, db, "tracks"); got != 1 {
		t.Errorf("tracks after owner delete = %d, want 1", got)
	}
}
