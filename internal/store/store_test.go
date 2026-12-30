package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"syngnat.top/deskpeer/internal/auth"
)

func TestStoreLifecycle(t *testing.T) {
	dbPath := t.TempDir() + "/deskpeer.db"
	s, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	ctx := context.Background()
	hash, err := auth.HashPassword("correct-horse-battery-staple")
	if err != nil {
		t.Fatal(err)
	}
	user, err := s.CreateUser(ctx, "Ada@Example.com", hash, "user")
	if err != nil {
		t.Fatal(err)
	}
	if user.Email != "ada@example.com" {
		t.Fatalf("email = %q", user.Email)
	}

	got, err := s.GetUserByEmail(ctx, "ADA@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != user.ID {
		t.Fatalf("user id = %q", got.ID)
	}

	access, _, err := s.CreateAuthToken(ctx, user.ID, TokenAccess, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	tokenUser, err := s.LookupAuthToken(ctx, access, TokenAccess)
	if err != nil {
		t.Fatal(err)
	}
	if tokenUser.ID != user.ID {
		t.Fatalf("token user = %q", tokenUser.ID)
	}

	if err := s.RevokeAuthToken(ctx, access); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LookupAuthToken(ctx, access, TokenAccess); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected revoked token not found, got %v", err)
	}

	device, err := s.CreateDevice(ctx, user.ID, "Office PC", "windows", "public-key", DeviceRoleTarget)
	if err != nil {
		t.Fatal(err)
	}
	if device.Role != DeviceRoleTarget {
		t.Fatalf("device role = %q", device.Role)
	}
	devices, err := s.ListDevices(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(devices) != 1 || devices[0].ID != device.ID {
		t.Fatalf("devices = %#v", devices)
	}
	if err := s.TouchDevice(ctx, device.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.AddAudit(ctx, user.ID, device.ID, "device.created", "127.0.0.1", "{}"); err != nil {
		t.Fatal(err)
	}
}

func TestGetUserByEmailTreatsInputAsData(t *testing.T) {
	dbPath := t.TempDir() + "/deskpeer.db"
	s, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	ctx := context.Background()
	hash, err := auth.HashPassword("correct-horse-battery-staple")
	if err != nil {
		t.Fatal(err)
	}
	user, err := s.CreateUser(ctx, "ada@example.com", hash, "user")
	if err != nil {
		t.Fatal(err)
	}

	for _, email := range []string{
		"ada@example.com' OR '1'='1",
		"' OR 1=1 --",
		"x'); DROP TABLE users; --",
	} {
		if _, err := s.GetUserByEmail(ctx, email); !errors.Is(err, ErrNotFound) {
			t.Fatalf("email %q was not treated as data: %v", email, err)
		}
	}

	got, err := s.GetUserByEmail(ctx, "ada@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != user.ID {
		t.Fatalf("original user changed: got %q want %q", got.ID, user.ID)
	}
}

func TestOpenMigratesDeviceRole(t *testing.T) {
	path := t.TempDir() + "/deskpeer.db"
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE devices (
		id TEXT PRIMARY KEY,
		user_id TEXT NOT NULL,
		name TEXT NOT NULL,
		platform TEXT NOT NULL,
		public_key TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL,
		last_seen_at INTEGER
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO devices(id,user_id,name,platform,public_key,created_at) VALUES
		('controller','user','PC (controller)','windows','',1),
		('target','user','PC','windows','',1)`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	controller, err := s.GetDevice(ctx, "controller")
	if err != nil {
		t.Fatal(err)
	}
	if controller.Role != DeviceRoleController {
		t.Fatalf("controller role = %q, want %q", controller.Role, DeviceRoleController)
	}
	target, err := s.GetDevice(ctx, "target")
	if err != nil {
		t.Fatal(err)
	}
	if target.Role != DeviceRoleTarget {
		t.Fatalf("target role = %q, want %q", target.Role, DeviceRoleTarget)
	}
}

func TestOpenEnablesWALAndDoesNotReclassifyTargetNames(t *testing.T) {
	path := t.TempDir() + "/deskpeer.db"
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	var mode string
	if err := s.db.QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if mode != "wal" {
		t.Fatalf("journal_mode = %q, want wal", mode)
	}
	hash, _ := auth.HashPassword("correct-horse-battery-staple")
	u, err := s.CreateUser(ctx, "wal@example.com", hash, "user")
	if err != nil {
		t.Fatal(err)
	}
	dev, err := s.CreateDevice(ctx, u.ID, "My PC (controller)", "windows", "", DeviceRoleTarget)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()

	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	got, err := reopened.GetDevice(ctx, dev.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Role != DeviceRoleTarget {
		t.Fatalf("reopened device role = %q, want %q", got.Role, DeviceRoleTarget)
	}
}

func TestRotateRefreshTokenIsAtomic(t *testing.T) {
	path := t.TempDir() + "/deskpeer.db"
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	hash, _ := auth.HashPassword("correct-horse-battery-staple")
	u, err := s.CreateUser(ctx, "rotate@example.com", hash, "user")
	if err != nil {
		t.Fatal(err)
	}
	refresh, _, err := s.CreateAuthToken(ctx, u.ID, TokenRefresh, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	acc, nextRef, _, err := s.RotateRefreshToken(ctx, refresh, time.Minute, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if acc == "" || nextRef == "" || nextRef == refresh {
		t.Fatal("invalid rotated tokens")
	}
	if _, _, _, err := s.RotateRefreshToken(ctx, refresh, time.Minute, time.Hour); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second rotate error = %v, want ErrNotFound", err)
	}
}

func TestDeleteDeviceEvictOldestControllerAndPruneExpired(t *testing.T) {
	path := t.TempDir() + "/deskpeer.db"
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	hash, _ := auth.HashPassword("correct-horse-battery-staple")
	u, err := s.CreateUser(ctx, "prune@example.com", hash, "user")
	if err != nil {
		t.Fatal(err)
	}
	c1, err := s.CreateDevice(ctx, u.ID, "ctrl-1", "android", "", DeviceRoleController)
	if err != nil {
		t.Fatal(err)
	}
	c2, err := s.CreateDevice(ctx, u.ID, "ctrl-2", "darwin", "", DeviceRoleController)
	if err != nil {
		t.Fatal(err)
	}
	target, err := s.CreateDevice(ctx, u.ID, "target-1", "windows", "", DeviceRoleTarget)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE devices SET created_at = 100 WHERE id = ?`, c1.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE devices SET created_at = 200 WHERE id = ?`, c2.ID); err != nil {
		t.Fatal(err)
	}

	evicted, err := s.DeleteOldestControllerDevice(ctx, u.ID, func(id string) bool { return id == c1.ID })
	if err != nil || evicted != c2.ID {
		t.Fatalf("DeleteOldestControllerDevice = (%q, %v), want %q", evicted, err, c2.ID)
	}
	if err := s.DeleteDevice(ctx, u.ID, target.ID); err != nil {
		t.Fatalf("DeleteDevice(target) = %v", err)
	}
	if err := s.DeleteDevice(ctx, u.ID, target.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second DeleteDevice = %v, want ErrNotFound", err)
	}

	activeTok, _, err := s.CreateAuthToken(ctx, u.ID, TokenAccess, time.Hour)
	if err != nil || activeTok == "" {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if _, err := s.db.ExecContext(ctx, `INSERT INTO auth_tokens(id,user_id,kind,token_hash,created_at,expires_at) VALUES('exp1',?,?,?,?,?)`,
		u.ID, TokenAccess, "expired-hash-1", now.Add(-2*time.Hour).Unix(), now.Add(-time.Minute).Unix()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO audit_events(id,user_id,device_id,kind,ip,metadata,created_at) VALUES('aud-old',?,?, 'login', '', '', ?)`,
		u.ID, c1.ID, now.Add(-91*24*time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO audit_events(id,user_id,device_id,kind,ip,metadata,created_at) VALUES('aud-new',?,?, 'login', '', '', ?)`,
		u.ID, c1.ID, now.Unix()); err != nil {
		t.Fatal(err)
	}

	pruned, err := s.PruneExpired(ctx, now)
	if err != nil || pruned != 2 {
		t.Fatalf("PruneExpired = (%d, %v), want 2", pruned, err)
	}
	if _, err := s.LookupAuthToken(ctx, activeTok, TokenAccess); err != nil {
		t.Fatalf("active token should remain: %v", err)
	}
}

func TestUserPreferencesAndDeviceMetadata(t *testing.T) {
	path := t.TempDir() + "/deskpeer.db"
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	hash, _ := auth.HashPassword("correct-horse-battery-staple")
	u, err := s.CreateUser(ctx, "prefs@example.com", hash, "user")
	if err != nil {
		t.Fatal(err)
	}

	defPrefs, err := s.GetUserPreferences(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if defPrefs.ThemePreset != "12t" || defPrefs.ColorMode != "system" || defPrefs.Language != "system" || defPrefs.DefaultCodec != "hevc" || defPrefs.BitrateCapMbps != 0 || defPrefs.DefaultTurn {
		t.Fatalf("unexpected default prefs: %+v", defPrefs)
	}

	updated, err := s.UpsertUserPreferences(ctx, AccountPreferences{
		UserID:                u.ID,
		ThemePreset:           "12t",
		ColorMode:             "light",
		Language:              "en",
		DefaultCodec:          "vp9",
		BitrateCapMbps:        500,
		DefaultTurn:           true,
		AutoLockOnDisconnect:  true,
		DefaultAllowClipboard: false,
		DefaultAllowFiles:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := s.GetUserPreferences(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.ColorMode != updated.ColorMode || loaded.Language != "en" || loaded.DefaultCodec != "vp9" || loaded.BitrateCapMbps != 500 || !loaded.AutoLockOnDisconnect || loaded.DefaultAllowClipboard {
		t.Fatalf("loaded prefs mismatch: %+v", loaded)
	}

	clamped, err := s.UpsertUserPreferences(ctx, AccountPreferences{
		UserID:         u.ID,
		DefaultCodec:   "auto",
		BitrateCapMbps: 15000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if clamped.DefaultCodec != "hevc" {
		t.Fatalf("legacy auto DefaultCodec = %q, want hevc", clamped.DefaultCodec)
	}
	if clamped.BitrateCapMbps != MaxBitrateCapMbps {
		t.Fatalf("clamped BitrateCapMbps = %d, want %d", clamped.BitrateCapMbps, MaxBitrateCapMbps)
	}

	dev, err := s.CreateDevice(ctx, u.ID, "Office-WS", "windows", "pub-1", DeviceRoleTarget)
	if err != nil {
		t.Fatal(err)
	}
	grp := "深圳机房"
	fav := true
	pol := "pin"
	mac := "aa:bb:cc:dd:ee:ff"
	cands := []MACCandidate{
		{MAC: "70:85:C2:AA:BB:CC", Interface: "en0", IPv4: "192.168.1.10", Wired: true, Primary: true},
		{MAC: "AC:DE:48:11:22:33", Interface: "en1", IPv4: "192.168.1.20"},
	}
	ip := "192.168.1.108"
	codec := "vp9"
	tags := "gpu,studio"
	patched, err := s.UpdateDeviceMetadata(ctx, u.ID, dev.ID, DevicePatch{
		GroupName:      &grp,
		Favorite:       &fav,
		AuthPolicy:     &pol,
		MACAddress:     &mac,
		MACCandidates:  &cands,
		LastIP:         &ip,
		PreferredCodec: &codec,
		Tags:           &tags,
	})
	if err != nil {
		t.Fatal(err)
	}
	if patched.GroupName != grp || !patched.Favorite || patched.AuthPolicy != "pin" || patched.MACAddress != mac || len(patched.MACCandidates) != 2 || patched.MACCandidates[0].Interface != "en0" || patched.LastIP != ip || patched.PreferredCodec != "vp9" || patched.Tags != tags {
		t.Fatalf("patched device = %+v", patched)
	}
	reloaded, err := s.GetDevice(ctx, dev.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded.MACCandidates) != 2 || reloaded.MACCandidates[1].MAC != "AC:DE:48:11:22:33" {
		t.Fatalf("reloaded MACCandidates = %+v", reloaded.MACCandidates)
	}

	light := "light"
	if _, err := s.PatchUserPreferences(ctx, u.ID, func(p *AccountPreferences) error {
		p.ColorMode = light
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	patchedPrefs, err := s.PatchUserPreferences(ctx, u.ID, func(p *AccountPreferences) error {
		p.BitrateCapMbps = 32
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if patchedPrefs.ColorMode != "light" || patchedPrefs.BitrateCapMbps != 32 {
		t.Fatalf("PatchUserPreferences lost prior color_mode: %+v", patchedPrefs)
	}
}

func TestUpdateDeviceMetadataPersistsAllSupportedPreferredCodecs(t *testing.T) {
	s, err := Open(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	ctx := context.Background()
	u, err := s.CreateUser(ctx, "codec@example.com", "hash", "user")
	if err != nil {
		t.Fatal(err)
	}
	dev, err := s.CreateDevice(ctx, u.ID, "Codec-Host", "windows", "pub-codec", DeviceRoleTarget)
	if err != nil {
		t.Fatal(err)
	}

	for _, codec := range []string{"h264", "hevc", "av1", "vp9", "vp8", "auto", ""} {
		c := codec
		updated, err := s.UpdateDeviceMetadata(ctx, u.ID, dev.ID, DevicePatch{PreferredCodec: &c})
		if err != nil {
			t.Fatalf("UpdateDeviceMetadata(%q) err = %v", codec, err)
		}
		if updated.PreferredCodec != codec {
			t.Fatalf("UpdateDeviceMetadata(%q) returned preferred_codec = %q, want %q", codec, updated.PreferredCodec, codec)
		}
		reloaded, err := s.GetDevice(ctx, dev.ID)
		if err != nil {
			t.Fatalf("GetDevice after %q err = %v", codec, err)
		}
		if reloaded.PreferredCodec != codec {
			t.Fatalf("GetDevice after %q preferred_codec = %q, want %q", codec, reloaded.PreferredCodec, codec)
		}
	}
	for _, blank := range []string{"", "   "} {
		b := blank
		if _, err := s.UpdateDeviceMetadata(ctx, u.ID, dev.ID, DevicePatch{Name: &b}); !errors.Is(err, ErrInvalidDeviceName) {
			t.Fatalf("UpdateDeviceMetadata(blank name %q) err = %v, want ErrInvalidDeviceName", blank, err)
		}
	}
	reloaded, err := s.GetDevice(ctx, dev.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Name != "Codec-Host" {
		t.Fatalf("blank-name rejection mutated device name to %q, want Codec-Host", reloaded.Name)
	}
}

func TestUserPreferencesLanguageColumnMigration(t *testing.T) {
	dbPath := t.TempDir() + "/legacy.db"
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rawDB.Exec(`
		CREATE TABLE users (id TEXT PRIMARY KEY, email TEXT NOT NULL UNIQUE, password_hash TEXT NOT NULL, role TEXT NOT NULL, created_at INTEGER NOT NULL);
		CREATE TABLE user_preferences (
			user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
			theme_preset TEXT NOT NULL DEFAULT '12t',
			color_mode TEXT NOT NULL DEFAULT 'dark',
			default_codec TEXT NOT NULL DEFAULT 'auto',
			bitrate_cap_mbps INTEGER NOT NULL DEFAULT 24,
			default_turn INTEGER NOT NULL DEFAULT 0,
			auto_lock_on_disconnect INTEGER NOT NULL DEFAULT 0,
			default_allow_clipboard INTEGER NOT NULL DEFAULT 1,
			default_allow_files INTEGER NOT NULL DEFAULT 1,
			updated_at INTEGER NOT NULL
		);
		INSERT INTO users(id, email, password_hash, role, created_at) VALUES ('u-legacy', 'legacy@example.com', 'h', 'user', 1);
		INSERT INTO user_preferences(user_id, theme_preset, color_mode, default_codec, bitrate_cap_mbps, default_turn, auto_lock_on_disconnect, default_allow_clipboard, default_allow_files, updated_at)
		VALUES ('u-legacy', '12t', 'light', 'vp9', 48, 0, 1, 1, 0, 1);
	`); err != nil {
		t.Fatal(err)
	}
	_ = rawDB.Close()

	s, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open legacy DB: %v", err)
	}
	defer s.Close()

	prefs, err := s.GetUserPreferences(context.Background(), "u-legacy")
	if err != nil {
		t.Fatalf("GetUserPreferences after migration: %v", err)
	}
	if prefs.Language != "system" || prefs.ColorMode != "light" || prefs.BitrateCapMbps != 48 {
		t.Fatalf("migrated prefs = %+v", prefs)
	}
}

func TestDeviceCodeGenerationLookupAndMigration(t *testing.T) {
	path := t.TempDir() + "/device_code.db"
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	hash, _ := auth.HashPassword("correct-horse-battery-staple")
	u, err := s.CreateUser(ctx, "codes@example.com", hash, "user")
	if err != nil {
		t.Fatal(err)
	}

	c1, err := s.CreateDevice(ctx, u.ID, "ctrl-1", "windows", "", DeviceRoleController)
	if err != nil {
		t.Fatal(err)
	}
	c2, err := s.CreateDevice(ctx, u.ID, "ctrl-2", "android", "", DeviceRoleController)
	if err != nil {
		t.Fatal(err)
	}
	if c1.DeviceCode != "" || c2.DeviceCode != "" {
		t.Fatalf("controller devices should have empty DeviceCode, got %q and %q", c1.DeviceCode, c2.DeviceCode)
	}

	t1, err := s.CreateDevice(ctx, u.ID, "target-1", "windows", "pub-1", DeviceRoleTarget)
	if err != nil {
		t.Fatal(err)
	}
	t2, err := s.CreateDevice(ctx, u.ID, "target-2", "darwin", "pub-2", DeviceRoleTarget)
	if err != nil {
		t.Fatal(err)
	}
	for _, dev := range []Device{t1, t2} {
		if len(dev.DeviceCode) != 9 {
			t.Fatalf("target %s DeviceCode = %q, want 9 digits", dev.ID, dev.DeviceCode)
		}
		for i := 0; i < len(dev.DeviceCode); i++ {
			if dev.DeviceCode[i] < '0' || dev.DeviceCode[i] > '9' {
				t.Fatalf("target %s DeviceCode = %q, want digits only", dev.ID, dev.DeviceCode)
			}
		}
		exists, err := s.DeviceCodeExists(ctx, dev.DeviceCode)
		if err != nil || !exists {
			t.Fatalf("DeviceCodeExists(%q) = (%v, %v), want true", dev.DeviceCode, exists, err)
		}
		got, err := s.GetDeviceByCode(ctx, " "+dev.DeviceCode+" ")
		if err != nil {
			t.Fatalf("GetDeviceByCode(%q): %v", dev.DeviceCode, err)
		}
		if got.ID != dev.ID {
			t.Fatalf("GetDeviceByCode(%q).ID = %q, want %q", dev.DeviceCode, got.ID, dev.ID)
		}
	}
	if t1.DeviceCode == t2.DeviceCode {
		t.Fatalf("targets got duplicate code %q", t1.DeviceCode)
	}
	if exists, err := s.DeviceCodeExists(ctx, ""); err != nil || exists {
		t.Fatalf("DeviceCodeExists(\"\") = (%v, %v), want false", exists, err)
	}
	if _, err := s.GetDeviceByCode(ctx, "000000000"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetDeviceByCode(unknown) = %v, want ErrNotFound", err)
	}
	_ = s.Close()

	// Test migration backfill on a legacy DB lacking device_code.
	legacyPath := t.TempDir() + "/legacy_device_code.db"
	rawDB, err := sql.Open("sqlite", legacyPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rawDB.Exec(`
		CREATE TABLE users (id TEXT PRIMARY KEY, email TEXT NOT NULL UNIQUE, password_hash TEXT NOT NULL, role TEXT NOT NULL, created_at INTEGER NOT NULL);
		CREATE TABLE devices (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			name TEXT NOT NULL,
			platform TEXT NOT NULL,
			public_key TEXT NOT NULL DEFAULT '',
			role TEXT NOT NULL DEFAULT 'target',
			group_name TEXT NOT NULL DEFAULT '',
			favorite INTEGER NOT NULL DEFAULT 0,
			auth_policy TEXT NOT NULL DEFAULT 'trusted',
			mac_address TEXT NOT NULL DEFAULT '',
			last_ip TEXT NOT NULL DEFAULT '',
			preferred_codec TEXT NOT NULL DEFAULT '',
			tags TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL,
			last_seen_at INTEGER
		);
		INSERT INTO users(id, email, password_hash, role, created_at) VALUES ('u1', 'mig@example.com', 'h', 'user', 1);
		INSERT INTO devices(id, user_id, name, platform, public_key, role, created_at) VALUES
			('t-old-1', 'u1', 'Old Target 1', 'windows', 'pk1', 'target', 1),
			('t-old-2', 'u1', 'Old Target 2', 'linux', 'pk2', 'target', 2),
			('c-old-1', 'u1', 'Old Ctrl 1', 'android', '', 'controller', 3),
			('c-old-2', 'u1', 'Old Ctrl 2', 'ios', '', 'controller', 4);
	`); err != nil {
		t.Fatal(err)
	}
	_ = rawDB.Close()

	migrated, err := Open(legacyPath)
	if err != nil {
		t.Fatalf("Open legacy DB: %v", err)
	}
	defer migrated.Close()

	oldT1, err := migrated.GetDevice(ctx, "t-old-1")
	if err != nil {
		t.Fatal(err)
	}
	oldT2, err := migrated.GetDevice(ctx, "t-old-2")
	if err != nil {
		t.Fatal(err)
	}
	oldC1, err := migrated.GetDevice(ctx, "c-old-1")
	if err != nil {
		t.Fatal(err)
	}
	oldC2, err := migrated.GetDevice(ctx, "c-old-2")
	if err != nil {
		t.Fatal(err)
	}
	if len(oldT1.DeviceCode) != 9 || len(oldT2.DeviceCode) != 9 || oldT1.DeviceCode == oldT2.DeviceCode {
		t.Fatalf("migrated target codes = %q and %q", oldT1.DeviceCode, oldT2.DeviceCode)
	}
	if oldC1.DeviceCode != "" || oldC2.DeviceCode != "" {
		t.Fatalf("migrated controller codes = %q and %q, want empty", oldC1.DeviceCode, oldC2.DeviceCode)
	}
	if got, err := migrated.GetDeviceByCode(ctx, oldT1.DeviceCode); err != nil || got.ID != oldT1.ID {
		t.Fatalf("GetDeviceByCode after migration = (%+v, %v)", got, err)
	}
}

func TestDeduplicateMobileControllersOnOpenAndUpsert(t *testing.T) {
	ctx := context.Background()
	dbPath := t.TempDir() + "/dedupe.db"
	st, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	u, err := st.CreateUser(ctx, "owner@example.com", "hash", "user")
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.db.ExecContext(ctx, `INSERT INTO devices(id,user_id,name,platform,public_key,role,created_at,last_seen_at) VALUES
		('m-old','`+u.ID+`','OPPO PME110 (controller)','android','pk-old','controller',100,200),
		('m-mid','`+u.ID+`','OPPO PME110 (controller)','android','pk-new','controller',150,300),
		('m-new','`+u.ID+`','OPPO PME110','android','pk-new','controller',180,500),
		('m-other','`+u.ID+`','iPhone 16','ios','pk-ios','controller',190,400),
		('pc-1','`+u.ID+`','Workstation','windows','pk-pc','target',100,600)`)
	if err != nil {
		t.Fatal(err)
	}
	_ = st.Close()

	reopened, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()

	list, err := reopened.ListDevices(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 {
		t.Fatalf("expected 3 devices after dedupe migration, got %d (%+v)", len(list), list)
	}
	if _, err := reopened.GetDevice(ctx, "m-new"); err != nil {
		t.Fatalf("expected freshest mobile controller m-new to survive: %v", err)
	}
	if _, err := reopened.GetDevice(ctx, "m-old"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected stale duplicate m-old to be removed, err=%v", err)
	}

	reused, ok, err := reopened.FindAndRefreshControllerDevice(ctx, u.ID, "OPPO PME110", "android", "pk-reinstalled")
	if err != nil || !ok {
		t.Fatalf("FindAndRefreshControllerDevice = (%+v, %v, %v), want ok=true", reused, ok, err)
	}
	if reused.ID != "m-new" || reused.PublicKey != "pk-reinstalled" {
		t.Fatalf("reused controller = %+v, want ID=m-new PublicKey=pk-reinstalled", reused)
	}
}
