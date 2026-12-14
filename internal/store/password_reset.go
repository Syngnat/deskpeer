package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"syngnat.top/deskpeer/internal/auth"
)

var ErrInvalidResetCode = errors.New("invalid or expired password reset code")

func (s *Store) ensurePasswordResetTable(ctx context.Context) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS password_reset_codes (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			email TEXT NOT NULL,
			code_hash TEXT NOT NULL,
			attempts INTEGER NOT NULL DEFAULT 0,
			max_attempts INTEGER NOT NULL DEFAULT 5,
			created_at INTEGER NOT NULL,
			expires_at INTEGER NOT NULL,
			used_at INTEGER
		)`,
		`CREATE INDEX IF NOT EXISTS idx_password_reset_email ON password_reset_codes(email, created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_password_reset_expires ON password_reset_codes(expires_at)`,
	}
	for _, stmt := range statements {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("ensure password_reset_codes table: %w", err)
		}
	}
	return nil
}

// CreatePasswordResetCode invalidates any previous unused reset codes for userID
// and inserts a newly generated reset code record. hashFn receives the generated
// record ID so callers can bind the code MAC to that specific record.
func (s *Store) CreatePasswordResetCode(ctx context.Context, userID, email string, ttl time.Duration, maxAttempts int, hashFn func(codeID string) string) (string, error) {
	email = normalizeEmail(email)
	if userID == "" || email == "" || hashFn == nil {
		return "", errors.New("user_id, email, and hashFn are required")
	}
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	if maxAttempts <= 0 {
		maxAttempts = 5
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now().UTC()
	nowUnix := now.Unix()
	if _, err := tx.ExecContext(ctx,
		`UPDATE password_reset_codes SET used_at = ? WHERE user_id = ? AND used_at IS NULL`,
		nowUnix, userID); err != nil {
		return "", fmt.Errorf("invalidate prior reset codes: %w", err)
	}
	codeID := newID()
	codeHash := hashFn(codeID)
	if codeHash == "" {
		return "", errors.New("empty reset code hash")
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO password_reset_codes(id,user_id,email,code_hash,attempts,max_attempts,created_at,expires_at) VALUES(?,?,?,?,0,?,?,?)`,
		codeID, userID, email, codeHash, maxAttempts, nowUnix, now.Add(ttl).Unix()); err != nil {
		return "", fmt.Errorf("insert password reset code: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return codeID, nil
}

// DeletePasswordResetCode removes a code record (used when outbound email delivery fails
// so the user can retry immediately without hitting the 60s resend cooldown).
func (s *Store) DeletePasswordResetCode(ctx context.Context, codeID string) error {
	if codeID == "" {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM password_reset_codes WHERE id = ?`, codeID)
	return err
}

// LatestPasswordResetCreatedAt returns the creation time of the most recent reset code
// issued for email, used to enforce per-account resend cooldowns across restarts.
func (s *Store) LatestPasswordResetCreatedAt(ctx context.Context, email string) (time.Time, bool, error) {
	email = normalizeEmail(email)
	if email == "" {
		return time.Time{}, false, nil
	}
	var createdAt int64
	err := s.db.QueryRowContext(ctx,
		`SELECT created_at FROM password_reset_codes WHERE email = ? ORDER BY created_at DESC LIMIT 1`,
		email).Scan(&createdAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return time.Time{}, false, nil
		}
		return time.Time{}, false, fmt.Errorf("lookup latest reset code: %w", err)
	}
	return time.Unix(createdAt, 0).UTC(), true, nil
}

// ConsumePasswordResetCodeAndSetPassword atomically verifies the latest active reset code
// for email, increments attempts on failure (locking the code after max_attempts), and on
// success updates the user's password hash and revokes ALL active auth tokens for that user.
func (s *Store) ConsumePasswordResetCodeAndSetPassword(ctx context.Context, email, newPasswordHash string, verifyFn func(codeID, storedHash string) bool) (User, error) {
	email = normalizeEmail(email)
	if email == "" || newPasswordHash == "" || verifyFn == nil {
		return User{}, ErrInvalidResetCode
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer func() { _ = tx.Rollback() }()

	nowUnix := time.Now().UTC().Unix()
	row := tx.QueryRowContext(ctx, `SELECT id,email,password_hash,role,created_at,disabled_at FROM users WHERE email = ? AND disabled_at IS NULL`, email)
	user, err := scanUser(row)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return User{}, ErrInvalidResetCode
		}
		return User{}, err
	}

	var (
		codeID      string
		codeHash    string
		attempts    int
		maxAttempts int
	)
	err = tx.QueryRowContext(ctx,
		`SELECT id,code_hash,attempts,max_attempts FROM password_reset_codes
		 WHERE user_id = ? AND email = ? AND used_at IS NULL AND expires_at > ? AND attempts < max_attempts
		 ORDER BY created_at DESC LIMIT 1`,
		user.ID, email, nowUnix).Scan(&codeID, &codeHash, &attempts, &maxAttempts)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return User{}, ErrInvalidResetCode
		}
		return User{}, fmt.Errorf("lookup active reset code: %w", err)
	}

	if !verifyFn(codeID, codeHash) {
		nextAttempts := attempts + 1
		if nextAttempts >= maxAttempts {
			if _, err := tx.ExecContext(ctx, `UPDATE password_reset_codes SET attempts = ?, used_at = ? WHERE id = ?`, nextAttempts, nowUnix, codeID); err != nil {
				return User{}, fmt.Errorf("lock exhausted reset code: %w", err)
			}
		} else {
			if _, err := tx.ExecContext(ctx, `UPDATE password_reset_codes SET attempts = ? WHERE id = ?`, nextAttempts, codeID); err != nil {
				return User{}, fmt.Errorf("increment reset code attempts: %w", err)
			}
		}
		if err := tx.Commit(); err != nil {
			return User{}, err
		}
		return User{}, ErrInvalidResetCode
	}

	if _, err := tx.ExecContext(ctx, `UPDATE password_reset_codes SET used_at = ? WHERE user_id = ? AND used_at IS NULL`, nowUnix, user.ID); err != nil {
		return User{}, fmt.Errorf("mark reset code used: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE users SET password_hash = ? WHERE id = ?`, newPasswordHash, user.ID); err != nil {
		return User{}, fmt.Errorf("update user password: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE auth_tokens SET revoked_at = ? WHERE user_id = ? AND revoked_at IS NULL`, nowUnix, user.ID); err != nil {
		return User{}, fmt.Errorf("revoke user tokens on password reset: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return User{}, err
	}
	user.PasswordHash = newPasswordHash
	return user, nil
}

// UpdateUserPasswordAndRotateTokens atomically updates the user's password hash,
// revokes all existing auth tokens for that user, and issues a fresh access/refresh
// token pair for the active calling session.
func (s *Store) UpdateUserPasswordAndRotateTokens(ctx context.Context, userID, newPasswordHash string, accessTTL, refreshTTL time.Duration) (string, string, User, error) {
	if userID == "" || newPasswordHash == "" {
		return "", "", User{}, errors.New("user_id and newPasswordHash are required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", "", User{}, err
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now().UTC()
	nowUnix := now.Unix()
	row := tx.QueryRowContext(ctx, `SELECT id,email,password_hash,role,created_at,disabled_at FROM users WHERE id = ? AND disabled_at IS NULL`, userID)
	user, err := scanUser(row)
	if err != nil {
		return "", "", User{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE users SET password_hash = ? WHERE id = ?`, newPasswordHash, user.ID); err != nil {
		return "", "", User{}, fmt.Errorf("update user password: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE auth_tokens SET revoked_at = ? WHERE user_id = ? AND revoked_at IS NULL`, nowUnix, user.ID); err != nil {
		return "", "", User{}, fmt.Errorf("revoke old user tokens: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE password_reset_codes SET used_at = ? WHERE user_id = ? AND used_at IS NULL`, nowUnix, user.ID); err != nil {
		return "", "", User{}, fmt.Errorf("invalidate open reset codes: %w", err)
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
		return "", "", User{}, fmt.Errorf("create rotated access token: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO auth_tokens(id,user_id,kind,token_hash,created_at,expires_at) VALUES(?,?,?,?,?,?)`,
		newID(), user.ID, TokenRefresh, auth.HashToken(refresh), nowUnix, now.Add(refreshTTL).Unix()); err != nil {
		return "", "", User{}, fmt.Errorf("create rotated refresh token: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return "", "", User{}, err
	}
	user.PasswordHash = newPasswordHash
	return access, refresh, user, nil
}
