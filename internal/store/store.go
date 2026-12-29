package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/auth"

	_ "modernc.org/sqlite"
)

const (
	TokenAccess          = "access"
	TokenRefresh         = "refresh"
	DeviceRoleTarget     = "target"
	DeviceRoleController = "controller"
	DeviceRoleWoLRelay   = "wol_relay"
)

var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("conflict")
)

type Store struct {
	db *sql.DB
}

type User struct {
	ID           string
	Email        string
	PasswordHash string
	Role         string
	CreatedAt    time.Time
	DisabledAt   *time.Time
}

type MACCandidate struct {
	MAC       string `json:"mac"`
	Interface string `json:"interface,omitempty"`
	IPv4      string `json:"ipv4,omitempty"`
	Wired     bool   `json:"wired,omitempty"`
	Primary   bool   `json:"primary,omitempty"`
}

type Device struct {
	ID             string
	UserID         string
	Name           string
	Platform       string
	PublicKey      string
	Role           string
	DeviceCode     string
	GroupName      string
	Favorite       bool
	AuthPolicy     string
	MACAddress     string
	MACCandidates  []MACCandidate
	LastIP         string
	PreferredCodec string
	Tags           string
	AppVersion     string
	CreatedAt      time.Time
	LastSeenAt     *time.Time
}

const (
	MinBitrateCapMbps = 4
	MaxBitrateCapMbps = 10000
)

type AccountPreferences struct {
	UserID                string    `json:"-"`
	ThemePreset           string    `json:"theme_preset"`
	ColorMode             string    `json:"color_mode"`
	Language              string    `json:"language,omitempty"`
	DefaultCodec          string    `json:"default_codec"`
	BitrateCapMbps        int       `json:"bitrate_cap_mbps"`
	DefaultTurn           bool      `json:"default_turn"`
	AutoLockOnDisconnect  bool      `json:"auto_lock_on_disconnect"`
	DefaultAllowClipboard bool      `json:"default_allow_clipboard"`
	DefaultAllowFiles     bool      `json:"default_allow_files"`
	UpdatedAt             time.Time `json:"updated_at"`
}

func DefaultAccountPreferences(userID string) AccountPreferences {
	return AccountPreferences{
		UserID:                userID,
		ThemePreset:           "12t",
		ColorMode:             "system",
		Language:              "system",
		DefaultCodec:          "hevc",
		BitrateCapMbps:        0,
		DefaultTurn:           false,
		AutoLockOnDisconnect:  false,
		DefaultAllowClipboard: true,
		DefaultAllowFiles:     true,
		UpdatedAt:             time.Now().UTC(),
	}
}

type DevicePatch struct {
	Name           *string
	GroupName      *string
	Favorite       *bool
	AuthPolicy     *string
	MACAddress     *string
	MACCandidates  *[]MACCandidate
	LastIP         *string
	PreferredCodec *string
	Tags           *string
}

func IsValidAuthPolicy(policy string) bool {
	switch strings.ToLower(strings.TrimSpace(policy)) {
	case "trusted", "pin", "attended":
		return true
	default:
		return false
	}
}

func IsValidVideoCodec(codec string) bool {
	switch strings.ToLower(strings.TrimSpace(codec)) {
	case "auto", "av1", "hevc", "h264", "vp9", "vp8":
		return true
	default:
		return false
	}
}

func IsValidDevicePreferredCodec(codec string) bool {
	c := strings.ToLower(strings.TrimSpace(codec))
	return c == "" || IsValidVideoCodec(c)
}

func Open(path string) (*Store, error) {
	if path == "" {
		return nil, errors.New("database path is required")
	}
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, fmt.Errorf("create database directory: %w", err)
		}
	}

	db, err := sql.Open("sqlite", sqliteDSN(path))
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	store := &Store{db: db}
	if err := store.initialize(context.Background(), path); err != nil {
		_ = db.Close()
		return nil, err
	}
	if path != ":memory:" && !strings.HasPrefix(path, "file:") {
		_ = os.Chmod(path, 0o600)
	}
	return store, nil
}

func sqliteDSN(path string) string {
	pragmas := "_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"
	if path != ":memory:" {
		pragmas = "_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&" + pragmas
	}
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	return path + sep + pragmas
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) initialize(ctx context.Context, path string) error {
	statements := []string{
		`PRAGMA foreign_keys = ON`,
		`PRAGMA busy_timeout = 5000`,
	}
	if path != ":memory:" {
		statements = append(statements, `PRAGMA journal_mode = WAL`, `PRAGMA synchronous = NORMAL`)
	}
	statements = append(statements,
		`CREATE TABLE IF NOT EXISTS users (
			id TEXT PRIMARY KEY,
			email TEXT NOT NULL UNIQUE,
			password_hash TEXT NOT NULL,
			role TEXT NOT NULL DEFAULT 'user',
			created_at INTEGER NOT NULL,
			disabled_at INTEGER
		)`,
		`CREATE TABLE IF NOT EXISTS auth_tokens (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			kind TEXT NOT NULL,
			token_hash TEXT NOT NULL UNIQUE,
			created_at INTEGER NOT NULL,
			expires_at INTEGER NOT NULL,
			revoked_at INTEGER
		)`,
		`CREATE INDEX IF NOT EXISTS idx_auth_tokens_lookup ON auth_tokens(kind, token_hash, expires_at)`,
		`CREATE INDEX IF NOT EXISTS idx_auth_tokens_expires ON auth_tokens(expires_at)`,
		`CREATE TABLE IF NOT EXISTS devices (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			name TEXT NOT NULL,
			platform TEXT NOT NULL,
			public_key TEXT NOT NULL DEFAULT '',
			role TEXT NOT NULL DEFAULT 'target',
			device_code TEXT NOT NULL DEFAULT '',
			group_name TEXT NOT NULL DEFAULT '',
			favorite INTEGER NOT NULL DEFAULT 0,
			auth_policy TEXT NOT NULL DEFAULT 'trusted',
			mac_address TEXT NOT NULL DEFAULT '',
			mac_candidates TEXT NOT NULL DEFAULT '',
			last_ip TEXT NOT NULL DEFAULT '',
			preferred_codec TEXT NOT NULL DEFAULT '',
			tags TEXT NOT NULL DEFAULT '',
			app_version TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL,
			last_seen_at INTEGER
		)`,
		`CREATE INDEX IF NOT EXISTS idx_devices_user ON devices(user_id, created_at)`,
		`CREATE TABLE IF NOT EXISTS sessions (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			controller_device_id TEXT NOT NULL,
			target_device_id TEXT NOT NULL,
			mode TEXT NOT NULL,
			state TEXT NOT NULL,
			created_at INTEGER NOT NULL,
			ended_at INTEGER,
			relayed_bytes INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE INDEX IF NOT EXISTS idx_sessions_user ON sessions(user_id, created_at)`,
		`CREATE TABLE IF NOT EXISTS audit_events (
			id TEXT PRIMARY KEY,
			user_id TEXT,
			device_id TEXT,
			kind TEXT NOT NULL,
			ip TEXT NOT NULL DEFAULT '',
			metadata TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_audit_user ON audit_events(user_id, created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_audit_created ON audit_events(created_at)`,
		`CREATE TABLE IF NOT EXISTS user_preferences (
			user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
			theme_preset TEXT NOT NULL DEFAULT '12t',
			color_mode TEXT NOT NULL DEFAULT 'system',
			language TEXT NOT NULL DEFAULT 'system',
			default_codec TEXT NOT NULL DEFAULT 'hevc',
			bitrate_cap_mbps INTEGER NOT NULL DEFAULT 0,
			default_turn INTEGER NOT NULL DEFAULT 0,
			auto_lock_on_disconnect INTEGER NOT NULL DEFAULT 0,
			default_allow_clipboard INTEGER NOT NULL DEFAULT 1,
			default_allow_files INTEGER NOT NULL DEFAULT 1,
			updated_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS user_custom_ice (
			user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
			mode TEXT NOT NULL DEFAULT 'off',
			payload_enc BLOB NOT NULL,
			updated_at INTEGER NOT NULL
		)`,
	)
	for _, statement := range statements {
		if _, err := s.db.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("initialize database: %w", err)
		}
	}
	if err := s.ensureDeviceRoleColumn(ctx); err != nil {
		return err
	}
	if err := s.ensureDeviceMetadataColumns(ctx); err != nil {
		return err
	}
	if err := s.ensureExternalDeviceTables(ctx); err != nil {
		return err
	}
	if err := s.ensureDeviceCodeColumn(ctx); err != nil {
		return err
	}
	if err := s.ensureUserPreferencesColumns(ctx); err != nil {
		return err
	}
	if err := s.ensurePasswordResetTable(ctx); err != nil {
		return err
	}
	if err := s.ensureEmailVerificationTable(ctx); err != nil {
		return err
	}
	if err := s.deduplicateMobileControllers(ctx); err != nil {
		return err
	}
	return nil
}

func (s *Store) ensureDeviceRoleColumn(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `PRAGMA table_info(devices)`)
	if err != nil {
		return fmt.Errorf("inspect devices table: %w", err)
	}
	var (
		hasRole    bool
		cid        int
		name       string
		kind       string
		notNull    int
		defaultVal sql.NullString
		primaryKey int
	)
	for rows.Next() {
		if err := rows.Scan(&cid, &name, &kind, &notNull, &defaultVal, &primaryKey); err != nil {
			rows.Close()
			return fmt.Errorf("read devices columns: %w", err)
		}
		if name == "role" {
			hasRole = true
		}
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close devices columns: %w", err)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read devices columns: %w", err)
	}
	if !hasRole {
		if _, err := s.db.ExecContext(ctx, `ALTER TABLE devices ADD COLUMN role TEXT NOT NULL DEFAULT 'target'`); err != nil {
			return fmt.Errorf("add device role: %w", err)
		}
		if _, err := s.db.ExecContext(ctx, `UPDATE devices SET role = ? WHERE role = ? AND name LIKE '% (controller)'`, DeviceRoleController, DeviceRoleTarget); err != nil {
			return fmt.Errorf("migrate controller devices: %w", err)
		}
	}
	return nil
}

func (s *Store) ensureDeviceMetadataColumns(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `PRAGMA table_info(devices)`)
	if err != nil {
		return fmt.Errorf("inspect devices table: %w", err)
	}
	cols := map[string]bool{}
	for rows.Next() {
		var (
			cid        int
			name       string
			kind       string
			notNull    int
			defaultVal sql.NullString
			primaryKey int
		)
		if err := rows.Scan(&cid, &name, &kind, &notNull, &defaultVal, &primaryKey); err != nil {
			_ = rows.Close()
			return fmt.Errorf("read devices columns: %w", err)
		}
		cols[name] = true
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close devices columns: %w", err)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read devices columns: %w", err)
	}
	migrations := []struct {
		col string
		ddl string
	}{
		{"group_name", `ALTER TABLE devices ADD COLUMN group_name TEXT NOT NULL DEFAULT ''`},
		{"favorite", `ALTER TABLE devices ADD COLUMN favorite INTEGER NOT NULL DEFAULT 0`},
		{"auth_policy", `ALTER TABLE devices ADD COLUMN auth_policy TEXT NOT NULL DEFAULT 'trusted'`},
		{"mac_address", `ALTER TABLE devices ADD COLUMN mac_address TEXT NOT NULL DEFAULT ''`},
		{"mac_candidates", `ALTER TABLE devices ADD COLUMN mac_candidates TEXT NOT NULL DEFAULT ''`},
		{"last_ip", `ALTER TABLE devices ADD COLUMN last_ip TEXT NOT NULL DEFAULT ''`},
		{"preferred_codec", `ALTER TABLE devices ADD COLUMN preferred_codec TEXT NOT NULL DEFAULT ''`},
		{"tags", `ALTER TABLE devices ADD COLUMN tags TEXT NOT NULL DEFAULT ''`},
		{"app_version", `ALTER TABLE devices ADD COLUMN app_version TEXT NOT NULL DEFAULT ''`},
	}
	for _, m := range migrations {
		if !cols[m.col] {
			if _, err := s.db.ExecContext(ctx, m.ddl); err != nil {
				return fmt.Errorf("add device column %s: %w", m.col, err)
			}
		}
	}
	return nil
}

func (s *Store) ensureDeviceCodeColumn(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `PRAGMA table_info(devices)`)
	if err != nil {
		return fmt.Errorf("inspect devices table: %w", err)
	}
	hasDeviceCode := false
	for rows.Next() {
		var (
			cid        int
			name       string
			kind       string
			notNull    int
			defaultVal sql.NullString
			primaryKey int
		)
		if err := rows.Scan(&cid, &name, &kind, &notNull, &defaultVal, &primaryKey); err != nil {
			_ = rows.Close()
			return fmt.Errorf("read devices columns: %w", err)
		}
		if name == "device_code" {
			hasDeviceCode = true
		}
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close devices columns: %w", err)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read devices columns: %w", err)
	}
	if !hasDeviceCode {
		if _, err := s.db.ExecContext(ctx, `ALTER TABLE devices ADD COLUMN device_code TEXT NOT NULL DEFAULT ''`); err != nil {
			return fmt.Errorf("add device column device_code: %w", err)
		}
	}

	missingRows, err := s.db.QueryContext(ctx, `SELECT id FROM devices WHERE role = ? AND device_code = ''`, DeviceRoleTarget)
	if err != nil {
		return fmt.Errorf("query devices missing device_code: %w", err)
	}
	var missingIDs []string
	for missingRows.Next() {
		var id string
		if err := missingRows.Scan(&id); err != nil {
			_ = missingRows.Close()
			return fmt.Errorf("scan device missing device_code: %w", err)
		}
		missingIDs = append(missingIDs, id)
	}
	if err := missingRows.Close(); err != nil {
		return fmt.Errorf("close devices missing device_code: %w", err)
	}
	if err := missingRows.Err(); err != nil {
		return fmt.Errorf("read devices missing device_code: %w", err)
	}

	for _, id := range missingIDs {
		assigned := false
		for attempt := 0; attempt < 32; attempt++ {
			code, err := generateDeviceCode()
			if err != nil {
				return fmt.Errorf("generate device code: %w", err)
			}
			exists, err := s.DeviceCodeExists(ctx, code)
			if err != nil {
				return fmt.Errorf("check device code uniqueness: %w", err)
			}
			if exists {
				continue
			}
			if _, err := s.db.ExecContext(ctx, `UPDATE devices SET device_code = ? WHERE id = ? AND device_code = ''`, code, id); err != nil {
				if isUniqueConstraintError(err) {
					continue
				}
				return fmt.Errorf("backfill device code: %w", err)
			}
			assigned = true
			break
		}
		if !assigned {
			return errors.New("could not allocate unique device code during backfill")
		}
	}

	if _, err := s.db.ExecContext(ctx, `CREATE UNIQUE INDEX IF NOT EXISTS idx_devices_device_code ON devices(device_code) WHERE device_code != ''`); err != nil {
		return fmt.Errorf("create device code index: %w", err)
	}
	return nil
}

func generateDeviceCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(900_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%09d", 100_000_000+n.Int64()), nil
}

func isUniqueConstraintError(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "unique")
}

func (s *Store) ensureUserPreferencesColumns(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `PRAGMA table_info(user_preferences)`)
	if err != nil {
		return fmt.Errorf("inspect user_preferences table: %w", err)
	}
	cols := map[string]bool{}
	for rows.Next() {
		var (
			cid        int
			name       string
			kind       string
			notNull    int
			defaultVal sql.NullString
			primaryKey int
		)
		if err := rows.Scan(&cid, &name, &kind, &notNull, &defaultVal, &primaryKey); err != nil {
			_ = rows.Close()
			return fmt.Errorf("read user_preferences columns: %w", err)
		}
		cols[name] = true
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close user_preferences columns: %w", err)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read user_preferences columns: %w", err)
	}
	if !cols["language"] {
		if _, err := s.db.ExecContext(ctx, `ALTER TABLE user_preferences ADD COLUMN language TEXT NOT NULL DEFAULT 'system'`); err != nil {
			return fmt.Errorf("add user_preferences column language: %w", err)
		}
	}
	return nil
}

func (s *Store) GetUserPreferences(ctx context.Context, userID string) (AccountPreferences, error) {
	if strings.TrimSpace(userID) == "" {
		return AccountPreferences{}, errors.New("user id is required")
	}
	prefs := DefaultAccountPreferences(userID)
	var (
		defTurn, autoLock, allowClip, allowFiles int
		updatedAt                                int64
	)
	row := s.db.QueryRowContext(ctx, `SELECT theme_preset,color_mode,language,default_codec,bitrate_cap_mbps,default_turn,auto_lock_on_disconnect,default_allow_clipboard,default_allow_files,updated_at
		FROM user_preferences WHERE user_id = ?`, userID)
	err := row.Scan(&prefs.ThemePreset, &prefs.ColorMode, &prefs.Language, &prefs.DefaultCodec, &prefs.BitrateCapMbps,
		&defTurn, &autoLock, &allowClip, &allowFiles, &updatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return prefs, nil
		}
		return AccountPreferences{}, fmt.Errorf("get user preferences: %w", err)
	}
	prefs.DefaultTurn = defTurn != 0
	prefs.AutoLockOnDisconnect = autoLock != 0
	prefs.DefaultAllowClipboard = allowClip != 0
	prefs.DefaultAllowFiles = allowFiles != 0
	prefs.UpdatedAt = time.Unix(updatedAt, 0).UTC()
	return normalizePreferences(prefs), nil
}

func normalizePreferenceLanguage(val string) string {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "zh-hans", "zh", "zh-cn":
		return "zh-Hans"
	case "en", "en-us":
		return "en"
	default:
		return "system"
	}
}

func normalizePreferences(prefs AccountPreferences) AccountPreferences {
	preset := strings.ToLower(strings.TrimSpace(prefs.ThemePreset))
	if preset == "" || preset == "classic" {
		prefs.ThemePreset = "12t"
	} else {
		prefs.ThemePreset = preset
	}
	if strings.TrimSpace(prefs.ColorMode) == "" {
		prefs.ColorMode = "system"
	}
	prefs.Language = normalizePreferenceLanguage(prefs.Language)
	codec := strings.ToLower(strings.TrimSpace(prefs.DefaultCodec))
	if codec == "" || codec == "auto" {
		prefs.DefaultCodec = "hevc"
	} else {
		prefs.DefaultCodec = codec
	}
	if prefs.BitrateCapMbps <= 0 {
		prefs.BitrateCapMbps = 0
	} else if prefs.BitrateCapMbps < MinBitrateCapMbps {
		prefs.BitrateCapMbps = MinBitrateCapMbps
	} else if prefs.BitrateCapMbps > MaxBitrateCapMbps {
		prefs.BitrateCapMbps = MaxBitrateCapMbps
	}
	return prefs
}

func (s *Store) UpsertUserPreferences(ctx context.Context, prefs AccountPreferences) (AccountPreferences, error) {
	if strings.TrimSpace(prefs.UserID) == "" {
		return AccountPreferences{}, errors.New("user id is required")
	}
	prefs = normalizePreferences(prefs)
	now := time.Now().UTC()
	prefs.UpdatedAt = now
	_, err := s.db.ExecContext(ctx, `INSERT INTO user_preferences(
		user_id,theme_preset,color_mode,language,default_codec,bitrate_cap_mbps,default_turn,auto_lock_on_disconnect,default_allow_clipboard,default_allow_files,updated_at
	) VALUES(?,?,?,?,?,?,?,?,?,?,?)
	ON CONFLICT(user_id) DO UPDATE SET
		theme_preset = excluded.theme_preset,
		color_mode = excluded.color_mode,
		language = excluded.language,
		default_codec = excluded.default_codec,
		bitrate_cap_mbps = excluded.bitrate_cap_mbps,
		default_turn = excluded.default_turn,
		auto_lock_on_disconnect = excluded.auto_lock_on_disconnect,
		default_allow_clipboard = excluded.default_allow_clipboard,
		default_allow_files = excluded.default_allow_files,
		updated_at = excluded.updated_at`,
		prefs.UserID, prefs.ThemePreset, prefs.ColorMode, prefs.Language, prefs.DefaultCodec, prefs.BitrateCapMbps,
		boolToInt(prefs.DefaultTurn), boolToInt(prefs.AutoLockOnDisconnect),
		boolToInt(prefs.DefaultAllowClipboard), boolToInt(prefs.DefaultAllowFiles), now.Unix())
	if err != nil {
		return AccountPreferences{}, fmt.Errorf("upsert user preferences: %w", err)
	}
	return prefs, nil
}

// PatchUserPreferences atomically reads, mutates, and persists preferences inside a single transaction
// so concurrent partial updates cannot clobber each other.
func (s *Store) PatchUserPreferences(ctx context.Context, userID string, mutate func(*AccountPreferences) error) (AccountPreferences, error) {
	if strings.TrimSpace(userID) == "" {
		return AccountPreferences{}, errors.New("user id is required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return AccountPreferences{}, err
	}
	defer func() { _ = tx.Rollback() }()

	prefs := DefaultAccountPreferences(userID)
	var (
		defTurn, autoLock, allowClip, allowFiles int
		updatedAt                                int64
	)
	row := tx.QueryRowContext(ctx, `SELECT theme_preset,color_mode,language,default_codec,bitrate_cap_mbps,default_turn,auto_lock_on_disconnect,default_allow_clipboard,default_allow_files,updated_at
		FROM user_preferences WHERE user_id = ?`, userID)
	err = row.Scan(&prefs.ThemePreset, &prefs.ColorMode, &prefs.Language, &prefs.DefaultCodec, &prefs.BitrateCapMbps,
		&defTurn, &autoLock, &allowClip, &allowFiles, &updatedAt)
	if err == nil {
		prefs.DefaultTurn = defTurn != 0
		prefs.AutoLockOnDisconnect = autoLock != 0
		prefs.DefaultAllowClipboard = allowClip != 0
		prefs.DefaultAllowFiles = allowFiles != 0
		prefs.UpdatedAt = time.Unix(updatedAt, 0).UTC()
	} else if !errors.Is(err, sql.ErrNoRows) {
		return AccountPreferences{}, fmt.Errorf("get user preferences: %w", err)
	}

	if mutate != nil {
		if err := mutate(&prefs); err != nil {
			return AccountPreferences{}, err
		}
	}
	prefs = normalizePreferences(prefs)
	now := time.Now().UTC()
	prefs.UpdatedAt = now
	if _, err := tx.ExecContext(ctx, `INSERT INTO user_preferences(
		user_id,theme_preset,color_mode,language,default_codec,bitrate_cap_mbps,default_turn,auto_lock_on_disconnect,default_allow_clipboard,default_allow_files,updated_at
	) VALUES(?,?,?,?,?,?,?,?,?,?,?)
	ON CONFLICT(user_id) DO UPDATE SET
		theme_preset = excluded.theme_preset,
		color_mode = excluded.color_mode,
		language = excluded.language,
		default_codec = excluded.default_codec,
		bitrate_cap_mbps = excluded.bitrate_cap_mbps,
		default_turn = excluded.default_turn,
		auto_lock_on_disconnect = excluded.auto_lock_on_disconnect,
		default_allow_clipboard = excluded.default_allow_clipboard,
		default_allow_files = excluded.default_allow_files,
		updated_at = excluded.updated_at`,
		prefs.UserID, prefs.ThemePreset, prefs.ColorMode, prefs.Language, prefs.DefaultCodec, prefs.BitrateCapMbps,
		boolToInt(prefs.DefaultTurn), boolToInt(prefs.AutoLockOnDisconnect),
		boolToInt(prefs.DefaultAllowClipboard), boolToInt(prefs.DefaultAllowFiles), now.Unix()); err != nil {
		return AccountPreferences{}, fmt.Errorf("upsert user preferences: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return AccountPreferences{}, err
	}
	return prefs, nil
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func (s *Store) CreateUser(ctx context.Context, email, passwordHash, role string) (User, error) {
	email = normalizeEmail(email)
	if email == "" || passwordHash == "" {
		return User{}, errors.New("email and password hash are required")
	}
	if role == "" {
		role = "user"
	}
	now := time.Now().UTC()
	user := User{ID: newID(), Email: email, PasswordHash: passwordHash, Role: role, CreatedAt: now}
	_, err := s.db.ExecContext(ctx, `INSERT INTO users(id,email,password_hash,role,created_at) VALUES(?,?,?,?,?)`,
		user.ID, user.Email, user.PasswordHash, user.Role, now.Unix())
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return User{}, ErrConflict
		}
		return User{}, fmt.Errorf("create user: %w", err)
	}
	return user, nil
}

func (s *Store) GetUserByEmail(ctx context.Context, email string) (User, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id,email,password_hash,role,created_at,disabled_at FROM users WHERE email = ?`, normalizeEmail(email))
	return scanUser(row)
}

func (s *Store) GetUserByID(ctx context.Context, id string) (User, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id,email,password_hash,role,created_at,disabled_at FROM users WHERE id = ?`, id)
	return scanUser(row)
}

func (s *Store) CreateAuthToken(ctx context.Context, userID, kind string, ttl time.Duration) (string, User, error) {
	token, err := auth.NewOpaqueToken()
	if err != nil {
		return "", User{}, err
	}
	user, err := s.GetUserByID(ctx, userID)
	if err != nil {
		return "", User{}, err
	}
	now := time.Now().UTC()
	_, err = s.db.ExecContext(ctx, `INSERT INTO auth_tokens(id,user_id,kind,token_hash,created_at,expires_at) VALUES(?,?,?,?,?,?)`,
		newID(), userID, kind, auth.HashToken(token), now.Unix(), now.Add(ttl).Unix())
	if err != nil {
		return "", User{}, fmt.Errorf("create auth token: %w", err)
	}
	return token, user, nil
}

func (s *Store) LookupAuthToken(ctx context.Context, token, kind string) (User, error) {
	if token == "" {
		return User{}, ErrNotFound
	}
	row := s.db.QueryRowContext(ctx, `SELECT u.id,u.email,u.password_hash,u.role,u.created_at,u.disabled_at
		FROM auth_tokens t JOIN users u ON u.id = t.user_id
		WHERE t.kind = ? AND t.token_hash = ? AND t.revoked_at IS NULL AND t.expires_at > ? AND u.disabled_at IS NULL`,
		kind, auth.HashToken(token), time.Now().UTC().Unix())
	return scanUser(row)
}

func (s *Store) RevokeAuthToken(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `UPDATE auth_tokens SET revoked_at = ? WHERE token_hash = ? AND revoked_at IS NULL`,
		time.Now().UTC().Unix(), auth.HashToken(token))
	return err
}

func (s *Store) RotateRefreshToken(ctx context.Context, refreshToken string, accessTTL, refreshTTL time.Duration) (string, string, User, error) {
	if refreshToken == "" {
		return "", "", User{}, ErrNotFound
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", "", User{}, err
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now().UTC()
	nowUnix := now.Unix()
	hash := auth.HashToken(refreshToken)
	row := tx.QueryRowContext(ctx, `SELECT u.id,u.email,u.password_hash,u.role,u.created_at,u.disabled_at
		FROM auth_tokens t JOIN users u ON u.id = t.user_id
		WHERE t.kind = ? AND t.token_hash = ? AND t.revoked_at IS NULL AND t.expires_at > ? AND u.disabled_at IS NULL`,
		TokenRefresh, hash, nowUnix)
	user, err := scanUser(row)
	if err != nil {
		return "", "", User{}, err
	}
	res, err := tx.ExecContext(ctx, `UPDATE auth_tokens SET revoked_at = ? WHERE kind = ? AND token_hash = ? AND revoked_at IS NULL AND expires_at > ?`,
		nowUnix, TokenRefresh, hash, nowUnix)
	if err != nil {
		return "", "", User{}, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return "", "", User{}, err
	}
	if affected != 1 {
		return "", "", User{}, ErrNotFound
	}
	access, err := auth.NewOpaqueToken()
	if err != nil {
		return "", "", User{}, err
	}
	refresh, err := auth.NewOpaqueToken()
	if err != nil {
		return "", "", User{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO auth_tokens(id,user_id,kind,token_hash,created_at,expires_at) VALUES(?,?,?,?,?,?)`,
		newID(), user.ID, TokenAccess, auth.HashToken(access), nowUnix, now.Add(accessTTL).Unix()); err != nil {
		return "", "", User{}, fmt.Errorf("create access token: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO auth_tokens(id,user_id,kind,token_hash,created_at,expires_at) VALUES(?,?,?,?,?,?)`,
		newID(), user.ID, TokenRefresh, auth.HashToken(refresh), nowUnix, now.Add(refreshTTL).Unix()); err != nil {
		return "", "", User{}, fmt.Errorf("create refresh token: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return "", "", User{}, err
	}
	return access, refresh, user, nil
}

func (s *Store) CreateDevice(ctx context.Context, userID, name, platform, publicKey, role string) (Device, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Device{}, errors.New("device name is required")
	}
	role = strings.TrimSpace(role)
	if role == "" {
		role = DeviceRoleTarget
	}
	now := time.Now().UTC()
	device := Device{ID: newID(), UserID: userID, Name: name, Platform: platform, PublicKey: publicKey, Role: role, AuthPolicy: "trusted", CreatedAt: now}
	if role != DeviceRoleTarget {
		_, err := s.db.ExecContext(ctx, `INSERT INTO devices(id,user_id,name,platform,public_key,role,device_code,auth_policy,created_at) VALUES(?,?,?,?,?,?,?,?,?)`,
			device.ID, device.UserID, device.Name, device.Platform, device.PublicKey, device.Role, "", device.AuthPolicy, now.Unix())
		if err != nil {
			return Device{}, fmt.Errorf("create device: %w", err)
		}
		return device, nil
	}
	for attempt := 0; attempt < 32; attempt++ {
		code, err := generateDeviceCode()
		if err != nil {
			return Device{}, fmt.Errorf("generate device code: %w", err)
		}
		device.DeviceCode = code
		_, err = s.db.ExecContext(ctx, `INSERT INTO devices(id,user_id,name,platform,public_key,role,device_code,auth_policy,created_at) VALUES(?,?,?,?,?,?,?,?,?)`,
			device.ID, device.UserID, device.Name, device.Platform, device.PublicKey, device.Role, device.DeviceCode, device.AuthPolicy, now.Unix())
		if err == nil {
			return device, nil
		}
		if isUniqueConstraintError(err) {
			continue
		}
		return Device{}, fmt.Errorf("create device: %w", err)
	}
	return Device{}, errors.New("create device: could not allocate unique device code")
}

const deviceSelectColumns = `id,user_id,name,platform,public_key,role,device_code,group_name,favorite,auth_policy,mac_address,mac_candidates,last_ip,preferred_codec,tags,app_version,created_at,last_seen_at`

func (s *Store) ListDevices(ctx context.Context, userID string) ([]Device, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+deviceSelectColumns+`
		FROM devices WHERE user_id = ? ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var devices []Device
	for rows.Next() {
		device, err := scanDevice(rows)
		if err != nil {
			return nil, err
		}
		devices = append(devices, device)
	}
	return devices, rows.Err()
}

func (s *Store) GetDevice(ctx context.Context, id string) (Device, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+deviceSelectColumns+` FROM devices WHERE id = ?`, id)
	device, err := scanDevice(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Device{}, ErrNotFound
		}
		return Device{}, err
	}
	return device, nil
}

func (s *Store) GetDeviceByCode(ctx context.Context, code string) (Device, error) {
	code = strings.TrimSpace(code)
	if len(code) != 9 {
		return Device{}, ErrNotFound
	}
	row := s.db.QueryRowContext(ctx, `SELECT `+deviceSelectColumns+` FROM devices WHERE role = ? AND device_code = ?`, DeviceRoleTarget, code)
	device, err := scanDevice(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Device{}, ErrNotFound
		}
		return Device{}, err
	}
	return device, nil
}

func (s *Store) DeviceCodeExists(ctx context.Context, code string) (bool, error) {
	code = strings.TrimSpace(code)
	if len(code) != 9 {
		return false, nil
	}
	var marker int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM devices WHERE device_code = ? LIMIT 1`, code).Scan(&marker)
	if errors.Is(err, sql.ErrNoRows) {
		return s.shareDeviceCodeExists(ctx, code)
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (s *Store) UpdateDeviceMetadata(ctx context.Context, userID, deviceID string, patch DevicePatch) (Device, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Device{}, err
	}
	defer func() { _ = tx.Rollback() }()

	row := tx.QueryRowContext(ctx, `SELECT `+deviceSelectColumns+` FROM devices WHERE id = ?`, deviceID)
	device, err := scanDevice(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Device{}, ErrNotFound
		}
		return Device{}, err
	}
	if device.UserID != userID {
		return Device{}, ErrNotFound
	}
	if patch.Name != nil {
		if trimmed := strings.TrimSpace(*patch.Name); trimmed != "" {
			device.Name = trimmed
		}
	}
	if patch.GroupName != nil {
		device.GroupName = strings.TrimSpace(*patch.GroupName)
	}
	if patch.Favorite != nil {
		device.Favorite = *patch.Favorite
	}
	if patch.AuthPolicy != nil {
		p := strings.ToLower(strings.TrimSpace(*patch.AuthPolicy))
		if IsValidAuthPolicy(p) {
			device.AuthPolicy = p
		}
	}
	if patch.MACAddress != nil {
		device.MACAddress = strings.TrimSpace(*patch.MACAddress)
	}
	if patch.MACCandidates != nil {
		device.MACCandidates = cloneMACCandidates(*patch.MACCandidates)
	}
	if patch.LastIP != nil {
		device.LastIP = strings.TrimSpace(*patch.LastIP)
	}
	if patch.PreferredCodec != nil {
		c := strings.ToLower(strings.TrimSpace(*patch.PreferredCodec))
		if IsValidDevicePreferredCodec(c) {
			device.PreferredCodec = c
		}
	}
	if patch.Tags != nil {
		device.Tags = strings.TrimSpace(*patch.Tags)
	}
	macCandidatesRaw := encodeMACCandidates(device.MACCandidates)
	_, err = tx.ExecContext(ctx, `UPDATE devices SET name=?, group_name=?, favorite=?, auth_policy=?, mac_address=?, mac_candidates=?, last_ip=?, preferred_codec=?, tags=? WHERE id=? AND user_id=?`,
		device.Name, device.GroupName, boolToInt(device.Favorite), device.AuthPolicy, device.MACAddress, macCandidatesRaw, device.LastIP, device.PreferredCodec, device.Tags, deviceID, userID)
	if err != nil {
		return Device{}, fmt.Errorf("update device metadata: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Device{}, err
	}
	return device, nil
}

func (s *Store) TouchDevice(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE devices SET last_seen_at = ? WHERE id = ?`, time.Now().UTC().Unix(), id)
	return err
}

func (s *Store) UpdateDeviceAppVersion(ctx context.Context, id, appVersion string) error {
	appVersion = strings.TrimSpace(appVersion)
	if id == "" || appVersion == "" {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `UPDATE devices SET app_version = ? WHERE id = ?`, appVersion, id)
	return err
}

func (s *Store) DeleteDevice(ctx context.Context, userID, deviceID string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM devices WHERE id = ? AND user_id = ?`, deviceID, userID)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

func isMobileDevicePlatform(platform string) bool {
	switch strings.ToLower(strings.TrimSpace(platform)) {
	case "android", "ios":
		return true
	default:
		return false
	}
}

func stripControllerSuffix(name string) string {
	trimmed := strings.TrimSpace(name)
	const suffix = " (controller)"
	if len(trimmed) > len(suffix) && strings.EqualFold(trimmed[len(trimmed)-len(suffix):], suffix) {
		return strings.TrimSpace(trimmed[:len(trimmed)-len(suffix)])
	}
	return trimmed
}

func (s *Store) deduplicateMobileControllers(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `SELECT id, user_id, name, platform
		FROM devices
		WHERE role = ? AND LOWER(TRIM(platform)) IN ('android', 'ios')
		ORDER BY COALESCE(last_seen_at, 0) DESC, created_at DESC`, DeviceRoleController)
	if err != nil {
		return fmt.Errorf("list mobile controllers for dedupe: %w", err)
	}
	seen := make(map[string]struct{})
	var staleIDs []string
	for rows.Next() {
		var id, userID, name, platform string
		if err := rows.Scan(&id, &userID, &name, &platform); err != nil {
			_ = rows.Close()
			return fmt.Errorf("scan mobile controller: %w", err)
		}
		key := userID + "\x00" + strings.ToLower(strings.TrimSpace(platform)) + "\x00" + strings.ToLower(stripControllerSuffix(name))
		if _, exists := seen[key]; exists {
			staleIDs = append(staleIDs, id)
		} else {
			seen[key] = struct{}{}
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("iterate mobile controllers: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close mobile controller rows: %w", err)
	}
	for _, id := range staleIDs {
		if _, err := s.db.ExecContext(ctx, `DELETE FROM devices WHERE id = ?`, id); err != nil {
			return fmt.Errorf("delete duplicate mobile controller %s: %w", id, err)
		}
	}
	return nil
}

// FindAndRefreshControllerDevice reuses an existing controller device for the same user
// when either (platform, publicKey) matches or—for mobile controllers—(platform, normalized name) matches,
// preventing duplicate rows across re-logins and app reinstalls.
func (s *Store) FindAndRefreshControllerDevice(ctx context.Context, userID, name, platform, publicKey string) (Device, bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+deviceSelectColumns+`
		FROM devices WHERE user_id = ? AND role = ?
		ORDER BY COALESCE(last_seen_at, 0) DESC, created_at DESC`, userID, DeviceRoleController)
	if err != nil {
		return Device{}, false, fmt.Errorf("query controller devices: %w", err)
	}
	var controllers []Device
	for rows.Next() {
		d, scanErr := scanDevice(rows)
		if scanErr != nil {
			_ = rows.Close()
			return Device{}, false, fmt.Errorf("scan controller device: %w", scanErr)
		}
		controllers = append(controllers, d)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return Device{}, false, fmt.Errorf("iterate controller devices: %w", err)
	}
	if err := rows.Close(); err != nil {
		return Device{}, false, fmt.Errorf("close controller devices: %w", err)
	}

	normPlatform := strings.ToLower(strings.TrimSpace(platform))
	normName := strings.ToLower(stripControllerSuffix(name))
	trimmedKey := strings.TrimSpace(publicKey)
	trimmedName := strings.TrimSpace(name)

	var matched *Device
	if trimmedKey != "" {
		for i := range controllers {
			if strings.EqualFold(strings.TrimSpace(controllers[i].Platform), normPlatform) &&
				strings.TrimSpace(controllers[i].PublicKey) == trimmedKey {
				matched = &controllers[i]
				break
			}
		}
	}
	if matched == nil && isMobileDevicePlatform(normPlatform) && normName != "" {
		for i := range controllers {
			if strings.EqualFold(strings.TrimSpace(controllers[i].Platform), normPlatform) &&
				strings.EqualFold(stripControllerSuffix(controllers[i].Name), normName) {
				matched = &controllers[i]
				break
			}
		}
	}
	if matched == nil {
		return Device{}, false, nil
	}

	now := time.Now().UTC()
	nextName := matched.Name
	if trimmedName != "" {
		nextName = trimmedName
	}
	nextKey := matched.PublicKey
	if trimmedKey != "" {
		nextKey = trimmedKey
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE devices SET name = ?, public_key = ?, last_seen_at = ? WHERE id = ? AND user_id = ?`,
		nextName, nextKey, now.Unix(), matched.ID, userID); err != nil {
		return Device{}, false, fmt.Errorf("refresh controller device: %w", err)
	}
	matched.Name = nextName
	matched.PublicKey = nextKey
	matched.LastSeenAt = &now
	return *matched, true, nil
}

func (s *Store) DeleteOldestControllerDevice(ctx context.Context, userID string, excludeOnline func(string) bool) (string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM devices WHERE user_id = ? AND role = ? ORDER BY COALESCE(last_seen_at, created_at) ASC, created_at ASC`, userID, DeviceRoleController)
	if err != nil {
		return "", err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return "", err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return "", err
	}
	_ = rows.Close()

	for _, id := range ids {
		if excludeOnline != nil && excludeOnline(id) {
			continue
		}
		if err := s.DeleteDevice(ctx, userID, id); err == nil {
			return id, nil
		}
	}
	return "", ErrNotFound
}

const auditRetention = 90 * 24 * time.Hour

func (s *Store) PruneExpired(ctx context.Context, now time.Time) (int64, error) {
	now = now.UTC()
	var total int64
	res, err := s.db.ExecContext(ctx, `DELETE FROM auth_tokens WHERE expires_at <= ?`, now.Unix())
	if err != nil {
		return 0, err
	}
	if n, err := res.RowsAffected(); err == nil {
		total += n
	}
	// Retain OTP rows for 24h so persistent per-email daily outbound quotas survive restarts.
	otpCutoff := now.Add(-24 * time.Hour).Unix()
	res, err = s.db.ExecContext(ctx, `DELETE FROM password_reset_codes WHERE created_at <= ?`, otpCutoff)
	if err != nil {
		return total, err
	}
	if n, err := res.RowsAffected(); err == nil {
		total += n
	}
	res, err = s.db.ExecContext(ctx, `DELETE FROM email_verification_codes WHERE created_at <= ?`, otpCutoff)
	if err != nil {
		return total, err
	}
	if n, err := res.RowsAffected(); err == nil {
		total += n
	}
	auditCutoff := now.Add(-auditRetention).Unix()
	res, err = s.db.ExecContext(ctx, `DELETE FROM audit_events WHERE created_at <= ?`, auditCutoff)
	if err != nil {
		return total, err
	}
	if n, err := res.RowsAffected(); err == nil {
		total += n
	}
	return total, nil
}

func (s *Store) AddAudit(ctx context.Context, userID, deviceID, kind, ip, metadata string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO audit_events(id,user_id,device_id,kind,ip,metadata,created_at) VALUES(?,?,?,?,?,?,?)`,
		newID(), userID, deviceID, kind, ip, metadata, time.Now().UTC().Unix())
	return err
}

type scanner interface {
	Scan(dest ...any) error
}

func scanUser(row scanner) (User, error) {
	var user User
	var createdAt int64
	var disabledAt sql.NullInt64
	if err := row.Scan(&user.ID, &user.Email, &user.PasswordHash, &user.Role, &createdAt, &disabledAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return User{}, ErrNotFound
		}
		return User{}, err
	}
	user.CreatedAt = time.Unix(createdAt, 0).UTC()
	if disabledAt.Valid {
		t := time.Unix(disabledAt.Int64, 0).UTC()
		user.DisabledAt = &t
	}
	return user, nil
}

func scanDevice(row scanner) (Device, error) {
	var device Device
	var fav int
	var macCandidatesRaw string
	var createdAt int64
	var lastSeenAt sql.NullInt64
	if err := row.Scan(
		&device.ID, &device.UserID, &device.Name, &device.Platform, &device.PublicKey, &device.Role, &device.DeviceCode,
		&device.GroupName, &fav, &device.AuthPolicy, &device.MACAddress, &macCandidatesRaw, &device.LastIP, &device.PreferredCodec, &device.Tags,
		&device.AppVersion, &createdAt, &lastSeenAt,
	); err != nil {
		return Device{}, err
	}
	device.Favorite = fav != 0
	device.MACCandidates = decodeMACCandidates(macCandidatesRaw)
	if device.AuthPolicy == "" {
		device.AuthPolicy = "trusted"
	}
	device.CreatedAt = time.Unix(createdAt, 0).UTC()
	if lastSeenAt.Valid {
		t := time.Unix(lastSeenAt.Int64, 0).UTC()
		device.LastSeenAt = &t
	}
	return device, nil
}

func cloneMACCandidates(in []MACCandidate) []MACCandidate {
	if len(in) == 0 {
		return nil
	}
	out := make([]MACCandidate, len(in))
	copy(out, in)
	return out
}

func encodeMACCandidates(in []MACCandidate) string {
	if len(in) == 0 {
		return ""
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return ""
	}
	return string(raw)
}

func decodeMACCandidates(raw string) []MACCandidate {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	var out []MACCandidate
	if err := json.Unmarshal([]byte(trimmed), &out); err != nil || len(out) == 0 {
		return nil
	}
	return out
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func newID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}
