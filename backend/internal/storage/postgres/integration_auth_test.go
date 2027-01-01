package postgres

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"music-player-backend/internal/auth"
	"music-player-backend/internal/domain"
)

func makeRegisterParams(
	t *testing.T,
	username, inviteCode, tokenHash, deviceName string,
	now time.Time,
) auth.RegisterParams {
	t.Helper()
	userID := mustUUIDv7(t)
	return auth.RegisterParams{
		UserID:       userID,
		Username:     username,
		PasswordHash: "hash-" + username,
		InviteCode:   inviteCode,
		RefreshToken: newRefreshToken(
			t,
			userID,
			tokenHash,
			deviceName,
			now.Add(30*24*time.Hour),
			now,
		),
		Now: now,
	}
}

func assertUserEqual(t *testing.T, got, want domain.User) {
	t.Helper()
	if got.ID != want.ID {
		t.Errorf("User.ID = %s, want %s", got.ID, want.ID)
	}
	if got.Username != want.Username {
		t.Errorf("User.Username = %q, want %q", got.Username, want.Username)
	}
	if got.PasswordHash != want.PasswordHash {
		t.Errorf("User.PasswordHash = %q, want %q", got.PasswordHash, want.PasswordHash)
	}
	if got.Role != want.Role {
		t.Errorf("User.Role = %q, want %q", got.Role, want.Role)
	}
	if !got.CreatedAt.Equal(want.CreatedAt) {
		t.Errorf("User.CreatedAt = %s, want %s", got.CreatedAt, want.CreatedAt)
	}
}

func TestIntegrationBootstrapAdminInvite(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)
	now := fixedNow()

	if err := BootstrapAdminInvite(ctx, db.pool, "", now); err != nil {
		t.Fatalf("BootstrapAdminInvite(empty) error = %v", err)
	}
	if got := countRows(t, ctx, db, "invite_codes"); got != 0 {
		t.Fatalf("invite count after empty bootstrap = %d, want 0", got)
	}

	if err := BootstrapAdminInvite(ctx, db.pool, "BOOT-1", now); err != nil {
		t.Fatalf("BootstrapAdminInvite(BOOT-1) error = %v", err)
	}
	invite := fetchInvite(t, ctx, db, "BOOT-1")
	if invite.CreatedBy != nil {
		t.Errorf("bootstrap invite CreatedBy = %v, want nil", invite.CreatedBy)
	}
	if invite.UsedBy != nil || invite.UsedAt != nil {
		t.Errorf("bootstrap invite unexpectedly used: used_by=%v used_at=%v", invite.UsedBy, invite.UsedAt)
	}
	wantExpiry := now.Add(30 * 24 * time.Hour)
	if !invite.ExpiresAt.Equal(wantExpiry) {
		t.Errorf("bootstrap invite ExpiresAt = %s, want %s", invite.ExpiresAt, wantExpiry)
	}
	if invite.CreatedAt.IsZero() {
		t.Error("bootstrap invite CreatedAt is zero")
	}
	firstCreatedAt := invite.CreatedAt

	// Repeated bootstrap with the same code must not duplicate or rewrite it.
	if err := BootstrapAdminInvite(ctx, db.pool, "BOOT-1", now.Add(5*time.Hour)); err != nil {
		t.Fatalf("repeated BootstrapAdminInvite(BOOT-1) error = %v", err)
	}
	if got := countRows(t, ctx, db, "invite_codes"); got != 1 {
		t.Fatalf("invite count after repeated bootstrap = %d, want 1", got)
	}
	inviteAgain := fetchInvite(t, ctx, db, "BOOT-1")
	if !inviteAgain.ExpiresAt.Equal(wantExpiry) {
		t.Errorf("repeated bootstrap changed ExpiresAt: got %s, want %s", inviteAgain.ExpiresAt, wantExpiry)
	}
	if !inviteAgain.CreatedAt.Equal(firstCreatedAt) {
		t.Errorf("repeated bootstrap changed CreatedAt: got %s, want %s", inviteAgain.CreatedAt, firstCreatedAt)
	}

	// Once any user exists, bootstrap must not create another invite.
	insertTestUser(t, ctx, db, "existing", domain.RoleAdmin)
	if err := BootstrapAdminInvite(ctx, db.pool, "BOOT-2", now); err != nil {
		t.Fatalf("BootstrapAdminInvite(BOOT-2) after user creation error = %v", err)
	}
	if got := countRows(t, ctx, db, "invite_codes"); got != 1 {
		t.Fatalf("invite count after bootstrap with non-empty users = %d, want 1", got)
	}
	var boot2Exists bool
	if err := db.pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM invite_codes WHERE code = $1)
	`, "BOOT-2").Scan(&boot2Exists); err != nil {
		t.Fatalf("check BOOT-2 existence: %v", err)
	}
	if boot2Exists {
		t.Error("BOOT-2 was created even though the users table was not empty")
	}
}

func TestIntegrationRegisterUserFirstTwoAndLookup(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)
	now := fixedNow()

	createTestInvite(t, ctx, db, "INV-1", now.Add(72*time.Hour))
	firstParams := makeRegisterParams(t, "alex", "INV-1", "refresh-alex", "Pixel 8", now)

	firstUser, err := db.store.RegisterUser(ctx, firstParams)
	if err != nil {
		t.Fatalf("RegisterUser(first) error = %v", err)
	}
	wantFirst := domain.User{
		ID:           firstParams.UserID,
		Username:     "alex",
		PasswordHash: "hash-alex",
		Role:         domain.RoleAdmin,
		CreatedAt:    now,
	}
	assertUserEqual(t, firstUser, wantFirst)

	firstInvite := fetchInvite(t, ctx, db, "INV-1")
	if firstInvite.CreatedBy != nil {
		t.Errorf("INV-1 CreatedBy = %v, want nil", firstInvite.CreatedBy)
	}
	if firstInvite.UsedBy == nil || *firstInvite.UsedBy != firstParams.UserID {
		t.Errorf("INV-1 UsedBy = %v, want %s", firstInvite.UsedBy, firstParams.UserID)
	}
	if firstInvite.UsedAt == nil || !firstInvite.UsedAt.Equal(now) {
		t.Errorf("INV-1 UsedAt = %v, want %s", firstInvite.UsedAt, now)
	}

	var (
		tokenID    uuid.UUID
		tokenUser  uuid.UUID
		deviceName string
		expiresAt  time.Time
		revokedAt  *time.Time
		createdAt  time.Time
	)
	err = db.pool.QueryRow(ctx, `
		SELECT id, user_id, device_name, expires_at, revoked_at, created_at
		FROM refresh_tokens
		WHERE token_hash = $1
	`, "refresh-alex").Scan(&tokenID, &tokenUser, &deviceName, &expiresAt, &revokedAt, &createdAt)
	if err != nil {
		t.Fatalf("query registered refresh token: %v", err)
	}
	if tokenID != firstParams.RefreshToken.ID {
		t.Errorf("refresh token ID = %s, want %s", tokenID, firstParams.RefreshToken.ID)
	}
	if tokenUser != firstParams.UserID {
		t.Errorf("refresh token user_id = %s, want %s", tokenUser, firstParams.UserID)
	}
	if deviceName != "Pixel 8" {
		t.Errorf("refresh token device_name = %q, want %q", deviceName, "Pixel 8")
	}
	if !expiresAt.Equal(firstParams.RefreshToken.ExpiresAt) {
		t.Errorf("refresh token expires_at = %s, want %s", expiresAt, firstParams.RefreshToken.ExpiresAt)
	}
	if revokedAt != nil {
		t.Errorf("refresh token revoked_at = %v, want nil", revokedAt)
	}
	if !createdAt.Equal(now) {
		t.Errorf("refresh token created_at = %s, want %s", createdAt, now)
	}

	createTestInvite(t, ctx, db, "INV-2", now.Add(72*time.Hour))
	secondNow := now.Add(time.Minute)
	secondParams := makeRegisterParams(t, "bob", "INV-2", "refresh-bob", "Desktop", secondNow)
	secondUser, err := db.store.RegisterUser(ctx, secondParams)
	if err != nil {
		t.Fatalf("RegisterUser(second) error = %v", err)
	}
	wantSecond := domain.User{
		ID:           secondParams.UserID,
		Username:     "bob",
		PasswordHash: "hash-bob",
		Role:         domain.RoleUser,
		CreatedAt:    secondNow,
	}
	assertUserEqual(t, secondUser, wantSecond)

	secondInvite := fetchInvite(t, ctx, db, "INV-2")
	if secondInvite.UsedBy == nil || *secondInvite.UsedBy != secondParams.UserID {
		t.Errorf("INV-2 UsedBy = %v, want %s", secondInvite.UsedBy, secondParams.UserID)
	}
	if secondInvite.UsedAt == nil || !secondInvite.UsedAt.Equal(secondNow) {
		t.Errorf("INV-2 UsedAt = %v, want %s", secondInvite.UsedAt, secondNow)
	}

	found, err := db.store.FindUserByUsername(ctx, "alex")
	if err != nil {
		t.Fatalf("FindUserByUsername(alex) error = %v", err)
	}
	assertUserEqual(t, found, wantFirst)

	_, err = db.store.FindUserByUsername(ctx, "missing")
	if !errors.Is(err, domain.ErrUserNotFound) {
		t.Fatalf("FindUserByUsername(missing) error = %v, want ErrUserNotFound", err)
	}
}

func TestIntegrationRegisterUserErrorsAndAtomicity(t *testing.T) {
	t.Run("unknown invite", func(t *testing.T) {
		db := newTestDB(t)
		ctx := testContext(t)
		now := fixedNow()

		params := makeRegisterParams(t, "alex", "UNKNOWN", "token-unknown", "Pixel", now)
		_, err := db.store.RegisterUser(ctx, params)
		if !errors.Is(err, domain.ErrInviteNotFound) {
			t.Fatalf("RegisterUser() error = %v, want ErrInviteNotFound", err)
		}
		if got := countRows(t, ctx, db, "users"); got != 0 {
			t.Errorf("users count = %d, want 0", got)
		}
		if got := countRows(t, ctx, db, "refresh_tokens"); got != 0 {
			t.Errorf("refresh_tokens count = %d, want 0", got)
		}
	})

	t.Run("expired invite", func(t *testing.T) {
		db := newTestDB(t)
		ctx := testContext(t)
		now := fixedNow()
		createTestInvite(t, ctx, db, "EXPIRED", now) // expires_at == now is expired

		params := makeRegisterParams(t, "alex", "EXPIRED", "token-expired", "Pixel", now)
		_, err := db.store.RegisterUser(ctx, params)
		if !errors.Is(err, domain.ErrInviteExpired) {
			t.Fatalf("RegisterUser() error = %v, want ErrInviteExpired", err)
		}
		invite := fetchInvite(t, ctx, db, "EXPIRED")
		if invite.UsedAt != nil || invite.UsedBy != nil {
			t.Errorf("expired invite was modified: used_by=%v used_at=%v", invite.UsedBy, invite.UsedAt)
		}
		if got := countRows(t, ctx, db, "users"); got != 0 {
			t.Errorf("users count = %d, want 0", got)
		}
		if got := countRows(t, ctx, db, "refresh_tokens"); got != 0 {
			t.Errorf("refresh_tokens count = %d, want 0", got)
		}
	})

	t.Run("reused invite", func(t *testing.T) {
		db := newTestDB(t)
		ctx := testContext(t)
		now := fixedNow()
		createTestInvite(t, ctx, db, "ONCE", now.Add(time.Hour))

		first := makeRegisterParams(t, "alex", "ONCE", "token-alex", "Pixel", now)
		if _, err := db.store.RegisterUser(ctx, first); err != nil {
			t.Fatalf("first RegisterUser() error = %v", err)
		}

		secondNow := now.Add(time.Minute)
		second := makeRegisterParams(t, "bob", "ONCE", "token-bob", "Desktop", secondNow)
		_, err := db.store.RegisterUser(ctx, second)
		if !errors.Is(err, domain.ErrInviteAlreadyUsed) {
			t.Fatalf("second RegisterUser() error = %v, want ErrInviteAlreadyUsed", err)
		}
		if got := countRows(t, ctx, db, "users"); got != 1 {
			t.Errorf("users count = %d, want 1", got)
		}
		if got := countRows(t, ctx, db, "refresh_tokens"); got != 1 {
			t.Errorf("refresh_tokens count = %d, want 1", got)
		}

		invite := fetchInvite(t, ctx, db, "ONCE")
		if invite.UsedBy == nil || *invite.UsedBy != first.UserID {
			t.Errorf("invite UsedBy = %v, want original user %s", invite.UsedBy, first.UserID)
		}
		if invite.UsedAt == nil || !invite.UsedAt.Equal(now) {
			t.Errorf("invite UsedAt = %v, want original time %s", invite.UsedAt, now)
		}
	})

	t.Run("duplicate username rolls back invite", func(t *testing.T) {
		db := newTestDB(t)
		ctx := testContext(t)
		now := fixedNow()
		createTestInvite(t, ctx, db, "INV-A", now.Add(time.Hour))
		createTestInvite(t, ctx, db, "INV-B", now.Add(time.Hour))

		first := makeRegisterParams(t, "alex", "INV-A", "token-a", "Pixel", now)
		if _, err := db.store.RegisterUser(ctx, first); err != nil {
			t.Fatalf("first RegisterUser() error = %v", err)
		}

		duplicate := makeRegisterParams(t, "alex", "INV-B", "token-b", "Desktop", now.Add(time.Minute))
		_, err := db.store.RegisterUser(ctx, duplicate)
		if !errors.Is(err, domain.ErrUsernameTaken) {
			t.Fatalf("duplicate RegisterUser() error = %v, want ErrUsernameTaken", err)
		}
		if got := countRows(t, ctx, db, "users"); got != 1 {
			t.Errorf("users count = %d, want 1", got)
		}
		if got := countRows(t, ctx, db, "refresh_tokens"); got != 1 {
			t.Errorf("refresh_tokens count = %d, want 1", got)
		}
		inviteB := fetchInvite(t, ctx, db, "INV-B")
		if inviteB.UsedBy != nil || inviteB.UsedAt != nil {
			t.Errorf("INV-B was consumed despite failed registration: used_by=%v used_at=%v", inviteB.UsedBy, inviteB.UsedAt)
		}
	})

	t.Run("refresh token failure rolls back user and invite", func(t *testing.T) {
		db := newTestDB(t)
		ctx := testContext(t)
		now := fixedNow()

		existing := insertTestUser(t, ctx, db, "existing", domain.RoleAdmin)
		existingToken := newRefreshToken(
			t,
			existing.ID,
			"collision-hash",
			"Existing",
			now.Add(time.Hour),
			now,
		)
		if err := db.store.SaveRefreshToken(ctx, existingToken); err != nil {
			t.Fatalf("SaveRefreshToken() setup error = %v", err)
		}
		createTestInvite(t, ctx, db, "INV-TOKEN", now.Add(time.Hour))

		params := makeRegisterParams(t, "charlie", "INV-TOKEN", "collision-hash", "Pixel", now)
		_, err := db.store.RegisterUser(ctx, params)
		if err == nil {
			t.Fatal("RegisterUser() error = nil, want token uniqueness failure")
		}

		if got := countRows(t, ctx, db, "users"); got != 1 {
			t.Errorf("users count = %d, want 1 (new user must roll back)", got)
		}
		if got := countRows(t, ctx, db, "refresh_tokens"); got != 1 {
			t.Errorf("refresh_tokens count = %d, want 1", got)
		}
		invite := fetchInvite(t, ctx, db, "INV-TOKEN")
		if invite.UsedBy != nil || invite.UsedAt != nil {
			t.Errorf("INV-TOKEN was consumed despite token failure: used_by=%v used_at=%v", invite.UsedBy, invite.UsedAt)
		}
		_, findErr := db.store.FindUserByUsername(ctx, "charlie")
		if !errors.Is(findErr, domain.ErrUserNotFound) {
			t.Errorf("FindUserByUsername(charlie) error = %v, want ErrUserNotFound", findErr)
		}
	})
}

func TestIntegrationRegisterUserSerializesConcurrentRegistrations(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)
	now := fixedNow()
	createTestInvite(t, ctx, db, "CONCURRENT-1", now.Add(time.Hour))
	createTestInvite(t, ctx, db, "CONCURRENT-2", now.Add(time.Hour))

	paramsList := []auth.RegisterParams{
		makeRegisterParams(t, "alice", "CONCURRENT-1", "token-alice", "Pixel", now),
		makeRegisterParams(t, "bob", "CONCURRENT-2", "token-bob", "Desktop", now),
	}

	type result struct {
		user domain.User
		err  error
	}
	results := make(chan result, len(paramsList))
	start := make(chan struct{})
	var wg sync.WaitGroup

	for _, params := range paramsList {
		wg.Add(1)
		go func(p auth.RegisterParams) {
			defer wg.Done()
			<-start
			user, err := db.store.RegisterUser(ctx, p)
			results <- result{user: user, err: err}
		}(params)
	}

	close(start)
	wg.Wait()
	close(results)

	roles := make(map[domain.Role]string)
	for res := range results {
		if res.err != nil {
			t.Fatalf("concurrent RegisterUser(%q) error = %v", res.user.Username, res.err)
		}
		if _, exists := roles[res.user.Role]; exists {
			t.Errorf("two users received role %q: %v", res.user.Role, roles)
		}
		roles[res.user.Role] = res.user.Username
	}
	if len(roles) != 2 || roles[domain.RoleAdmin] == "" || roles[domain.RoleUser] == "" {
		t.Fatalf("roles after concurrent registration = %v, want one admin and one user", roles)
	}
	if got := countRows(t, ctx, db, "users"); got != 2 {
		t.Errorf("users count = %d, want 2", got)
	}
	if got := countRows(t, ctx, db, "refresh_tokens"); got != 2 {
		t.Errorf("refresh_tokens count = %d, want 2", got)
	}
	for _, code := range []string{"CONCURRENT-1", "CONCURRENT-2"} {
		invite := fetchInvite(t, ctx, db, code)
		if invite.UsedBy == nil || invite.UsedAt == nil {
			t.Errorf("invite %s was not consumed: used_by=%v used_at=%v", code, invite.UsedBy, invite.UsedAt)
		}
	}
}

func TestIntegrationSaveRefreshToken(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)
	now := fixedNow()
	user := insertTestUser(t, ctx, db, "alex", domain.RoleUser)

	token := newRefreshToken(t, user.ID, "save-hash", "Pixel 8", now.Add(24*time.Hour), now)
	if err := db.store.SaveRefreshToken(ctx, token); err != nil {
		t.Fatalf("SaveRefreshToken() error = %v", err)
	}

	var (
		gotID      uuid.UUID
		gotUserID  uuid.UUID
		deviceName string
		expiresAt  time.Time
		revokedAt  *time.Time
		createdAt  time.Time
	)
	err := db.pool.QueryRow(ctx, `
		SELECT id, user_id, device_name, expires_at, revoked_at, created_at
		FROM refresh_tokens
		WHERE token_hash = $1
	`, token.TokenHash).Scan(&gotID, &gotUserID, &deviceName, &expiresAt, &revokedAt, &createdAt)
	if err != nil {
		t.Fatalf("query saved refresh token: %v", err)
	}
	if gotID != token.ID || gotUserID != user.ID || deviceName != token.DeviceName {
		t.Errorf("saved token fields mismatch: id=%s user=%s device=%q", gotID, gotUserID, deviceName)
	}
	if !expiresAt.Equal(token.ExpiresAt) || !createdAt.Equal(token.CreatedAt) || revokedAt != nil {
		t.Errorf("saved token timestamps mismatch: expires=%s created=%s revoked=%v", expiresAt, createdAt, revokedAt)
	}

	// Empty ID/device/time use sensible generated/default values.
	defaulted := domain.RefreshToken{
		UserID:    user.ID,
		TokenHash: "save-defaults",
		ExpiresAt: now.Add(48 * time.Hour),
	}
	if err := db.store.SaveRefreshToken(ctx, defaulted); err != nil {
		t.Fatalf("SaveRefreshToken(defaults) error = %v", err)
	}
	err = db.pool.QueryRow(ctx, `
		SELECT id, device_name, created_at
		FROM refresh_tokens
		WHERE token_hash = $1
	`, defaulted.TokenHash).Scan(&gotID, &deviceName, &createdAt)
	if err != nil {
		t.Fatalf("query defaulted refresh token: %v", err)
	}
	if gotID == uuid.Nil || gotID.Version() != uuid.Version(7) {
		t.Errorf("generated refresh token ID = %s (version %d), want UUIDv7", gotID, gotID.Version())
	}
	if deviceName != "unknown" {
		t.Errorf("defaulted device_name = %q, want %q", deviceName, "unknown")
	}
	if createdAt.IsZero() {
		t.Error("defaulted created_at is zero")
	}

	if err := db.store.SaveRefreshToken(ctx, token); err == nil {
		t.Fatal("SaveRefreshToken(duplicate hash) error = nil, want uniqueness error")
	}
	if got := countRows(t, ctx, db, "refresh_tokens"); got != 2 {
		t.Errorf("refresh_tokens count after duplicate save = %d, want 2", got)
	}
}

func TestIntegrationRotateRefreshToken(t *testing.T) {
	t.Run("success and replay rejection", func(t *testing.T) {
		db := newTestDB(t)
		ctx := testContext(t)
		now := fixedNow()
		user := insertTestUser(t, ctx, db, "alex", domain.RoleAdmin)

		oldToken := newRefreshToken(
			t,
			user.ID,
			"old-hash",
			"Pixel 8",
			now.Add(24*time.Hour),
			now.Add(-time.Hour),
		)
		if err := db.store.SaveRefreshToken(ctx, oldToken); err != nil {
			t.Fatalf("SaveRefreshToken(old) error = %v", err)
		}

		newToken := newRefreshToken(
			t,
			uuid.New(), // must be replaced with the old token owner
			"new-hash",
			"Other Device", // must be replaced with the old token device
			now.Add(48*time.Hour),
			now.Add(time.Minute),
		)
		gotUser, err := db.store.RotateRefreshToken(ctx, oldToken.TokenHash, newToken, now)
		if err != nil {
			t.Fatalf("RotateRefreshToken() error = %v", err)
		}
		assertUserEqual(t, gotUser, user)

		var oldRevokedAt *time.Time
		if err := db.pool.QueryRow(ctx, `
			SELECT revoked_at
			FROM refresh_tokens
			WHERE token_hash = $1
		`, oldToken.TokenHash).Scan(&oldRevokedAt); err != nil {
			t.Fatalf("query old token revocation: %v", err)
		}
		if oldRevokedAt == nil || !oldRevokedAt.Equal(now) {
			t.Fatalf("old token revoked_at = %v, want %s", oldRevokedAt, now)
		}

		var (
			newID      uuid.UUID
			newUserID  uuid.UUID
			newDevice  string
			newExpires time.Time
			newRevoked *time.Time
			newCreated time.Time
		)
		err = db.pool.QueryRow(ctx, `
			SELECT id, user_id, device_name, expires_at, revoked_at, created_at
			FROM refresh_tokens
			WHERE token_hash = $1
		`, newToken.TokenHash).Scan(
			&newID,
			&newUserID,
			&newDevice,
			&newExpires,
			&newRevoked,
			&newCreated,
		)
		if err != nil {
			t.Fatalf("query rotated token: %v", err)
		}
		if newID != newToken.ID {
			t.Errorf("rotated token ID = %s, want %s", newID, newToken.ID)
		}
		if newUserID != user.ID {
			t.Errorf("rotated token user_id = %s, want old token owner %s", newUserID, user.ID)
		}
		if newDevice != oldToken.DeviceName {
			t.Errorf("rotated token device_name = %q, want old token device %q", newDevice, oldToken.DeviceName)
		}
		if !newExpires.Equal(newToken.ExpiresAt) {
			t.Errorf("rotated token expires_at = %s, want %s", newExpires, newToken.ExpiresAt)
		}
		if !newCreated.Equal(newToken.CreatedAt) {
			t.Errorf("rotated token created_at = %s, want %s", newCreated, newToken.CreatedAt)
		}
		if newRevoked != nil {
			t.Errorf("rotated token revoked_at = %v, want nil", newRevoked)
		}

		// Reusing the revoked token must fail and must not create a token.
		replayToken := newRefreshToken(
			t,
			user.ID,
			"replay-hash",
			"Pixel 8",
			now.Add(72*time.Hour),
			now,
		)
		_, err = db.store.RotateRefreshToken(ctx, oldToken.TokenHash, replayToken, now)
		if !errors.Is(err, domain.ErrRefreshTokenInvalid) {
			t.Fatalf("replayed RotateRefreshToken() error = %v, want ErrRefreshTokenInvalid", err)
		}
		if got := countRows(t, ctx, db, "refresh_tokens"); got != 2 {
			t.Errorf("refresh_tokens count after replay = %d, want 2", got)
		}
		var newRevokedAt *time.Time
		if err := db.pool.QueryRow(ctx, `
			SELECT revoked_at FROM refresh_tokens WHERE token_hash = $1
		`, newToken.TokenHash).Scan(&newRevokedAt); err != nil {
			t.Fatalf("query rotated token after reuse: %v", err)
		}
		if newRevokedAt == nil {
			t.Error("rotated descendant token was not revoked after replay of its predecessor")
		}
		var oldFamily, newFamily uuid.UUID
		if err := db.pool.QueryRow(ctx, `
			SELECT
				(SELECT family_id FROM refresh_tokens WHERE token_hash = $1),
				(SELECT family_id FROM refresh_tokens WHERE token_hash = $2)
		`, oldToken.TokenHash, newToken.TokenHash).Scan(&oldFamily, &newFamily); err != nil {
			t.Fatalf("query refresh token families: %v", err)
		}
		if oldFamily == uuid.Nil || oldFamily != newFamily {
			t.Errorf("token family ids = %s / %s, want same non-nil family", oldFamily, newFamily)
		}
	})

	t.Run("expired and unknown tokens", func(t *testing.T) {
		db := newTestDB(t)
		ctx := testContext(t)
		now := fixedNow()
		user := insertTestUser(t, ctx, db, "alex", domain.RoleUser)

		expired := newRefreshToken(
			t,
			user.ID,
			"expired-hash",
			"Pixel 8",
			now, // expires_at == now is expired
			now.Add(-time.Hour),
		)
		if err := db.store.SaveRefreshToken(ctx, expired); err != nil {
			t.Fatalf("SaveRefreshToken(expired) error = %v", err)
		}

		replacement := newRefreshToken(
			t,
			user.ID,
			"replacement-hash",
			"Pixel 8",
			now.Add(24*time.Hour),
			now,
		)
		_, err := db.store.RotateRefreshToken(ctx, expired.TokenHash, replacement, now)
		if !errors.Is(err, domain.ErrRefreshTokenInvalid) {
			t.Fatalf("expired RotateRefreshToken() error = %v, want ErrRefreshTokenInvalid", err)
		}

		_, err = db.store.RotateRefreshToken(ctx, "missing-hash", replacement, now)
		if !errors.Is(err, domain.ErrRefreshTokenInvalid) {
			t.Fatalf("unknown RotateRefreshToken() error = %v, want ErrRefreshTokenInvalid", err)
		}

		if got := countRows(t, ctx, db, "refresh_tokens"); got != 1 {
			t.Errorf("refresh_tokens count = %d, want 1", got)
		}
		var revokedAt *time.Time
		if err := db.pool.QueryRow(ctx, `
			SELECT revoked_at FROM refresh_tokens WHERE token_hash = $1
		`, expired.TokenHash).Scan(&revokedAt); err != nil {
			t.Fatalf("query expired token: %v", err)
		}
		if revokedAt != nil {
			t.Errorf("expired token revoked_at = %v, want nil (no mutation)", revokedAt)
		}
	})

	t.Run("new token failure rolls back revocation", func(t *testing.T) {
		db := newTestDB(t)
		ctx := testContext(t)
		now := fixedNow()
		user := insertTestUser(t, ctx, db, "alex", domain.RoleUser)

		oldToken := newRefreshToken(t, user.ID, "old-hash", "Pixel 8", now.Add(24*time.Hour), now)
		takenToken := newRefreshToken(t, user.ID, "taken-hash", "Desktop", now.Add(24*time.Hour), now)
		if err := db.store.SaveRefreshToken(ctx, oldToken); err != nil {
			t.Fatalf("SaveRefreshToken(old) error = %v", err)
		}
		if err := db.store.SaveRefreshToken(ctx, takenToken); err != nil {
			t.Fatalf("SaveRefreshToken(taken) error = %v", err)
		}

		conflicting := newRefreshToken(
			t,
			user.ID,
			"taken-hash",
			"Pixel 8",
			now.Add(48*time.Hour),
			now,
		)
		_, err := db.store.RotateRefreshToken(ctx, oldToken.TokenHash, conflicting, now)
		if err == nil {
			t.Fatal("RotateRefreshToken() error = nil, want uniqueness failure")
		}

		var oldRevokedAt *time.Time
		if err := db.pool.QueryRow(ctx, `
			SELECT revoked_at FROM refresh_tokens WHERE token_hash = $1
		`, oldToken.TokenHash).Scan(&oldRevokedAt); err != nil {
			t.Fatalf("query old token after failed rotation: %v", err)
		}
		if oldRevokedAt != nil {
			t.Errorf("old token revoked_at = %v, want nil after rollback", oldRevokedAt)
		}
		if got := countRows(t, ctx, db, "refresh_tokens"); got != 2 {
			t.Errorf("refresh_tokens count = %d, want 2", got)
		}
	})
}

func TestIntegrationCreateInvite(t *testing.T) {
	db := newTestDB(t)
	ctx := testContext(t)
	now := fixedNow()
	creator := insertTestUser(t, ctx, db, "creator", domain.RoleAdmin)
	invited := insertTestUser(t, ctx, db, "invited", domain.RoleUser)

	usedAt := now.Add(-time.Minute)
	expiresAt := now.Add(72 * time.Hour)
	invite := domain.InviteCode{
		Code:      "INV-FULL",
		CreatedBy: &creator.ID,
		UsedBy:    &invited.ID,
		ExpiresAt: expiresAt,
		UsedAt:    &usedAt,
		CreatedAt: now,
	}
	if err := db.store.CreateInvite(ctx, invite); err != nil {
		t.Fatalf("CreateInvite() error = %v", err)
	}

	got := fetchInvite(t, ctx, db, invite.Code)
	if got.CreatedBy == nil || *got.CreatedBy != creator.ID {
		t.Errorf("CreatedBy = %v, want %s", got.CreatedBy, creator.ID)
	}
	if got.UsedBy == nil || *got.UsedBy != invited.ID {
		t.Errorf("UsedBy = %v, want %s", got.UsedBy, invited.ID)
	}
	if !got.ExpiresAt.Equal(expiresAt) {
		t.Errorf("ExpiresAt = %s, want %s", got.ExpiresAt, expiresAt)
	}
	if got.UsedAt == nil || !got.UsedAt.Equal(usedAt) {
		t.Errorf("UsedAt = %v, want %s", got.UsedAt, usedAt)
	}
	if !got.CreatedAt.Equal(now) {
		t.Errorf("CreatedAt = %s, want %s", got.CreatedAt, now)
	}

	if err := db.store.CreateInvite(ctx, domain.InviteCode{
		Code:      invite.Code,
		ExpiresAt: expiresAt,
	}); err == nil {
		t.Fatal("CreateInvite(duplicate code) error = nil, want uniqueness error")
	}
}
