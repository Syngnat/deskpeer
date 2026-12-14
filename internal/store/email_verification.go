package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

const EmailVerifyPurposeRegister = "register"

var ErrInvalidVerificationCode = errors.New("invalid or expired email verification code")

func (s *Store) ensureEmailVerificationTable(ctx context.Context) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS email_verification_codes (
			id TEXT PRIMARY KEY,
			purpose TEXT NOT NULL,
			email TEXT NOT NULL,
			code_hash TEXT NOT NULL,
			attempts INTEGER NOT NULL DEFAULT 0,
			max_attempts INTEGER NOT NULL DEFAULT 5,
			created_at INTEGER NOT NULL,
			expires_at INTEGER NOT NULL,
			used_at INTEGER
		)`,
		`CREATE INDEX IF NOT EXISTS idx_email_verify_lookup ON email_verification_codes(purpose, email, created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_email_verify_email_created ON email_verification_codes(email, created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_email_verify_expires ON email_verification_codes(expires_at)`,
	}
	for _, stmt := range statements {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("ensure email_verification_codes table: %w", err)
		}
	}
	return nil
}

// CreateEmailVerificationCode invalidates any previous unused codes for (purpose, email)
// and inserts a newly generated verification code record bound via hashFn(codeID).
func (s *Store) CreateEmailVerificationCode(ctx context.Context, purpose, email string, ttl time.Duration, maxAttempts int, hashFn func(codeID string) string) (string, error) {
	purpose = strings.TrimSpace(purpose)
	email = normalizeEmail(email)
	if purpose == "" || email == "" || hashFn == nil {
		return "", errors.New("purpose, email, and hashFn are required")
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
		`UPDATE email_verification_codes SET used_at = ? WHERE purpose = ? AND email = ? AND used_at IS NULL`,
		nowUnix, purpose, email); err != nil {
		return "", fmt.Errorf("invalidate prior email verification codes: %w", err)
	}
	codeID := newID()
	codeHash := hashFn(codeID)
	if codeHash == "" {
		return "", errors.New("empty email verification code hash")
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO email_verification_codes(id,purpose,email,code_hash,attempts,max_attempts,created_at,expires_at) VALUES(?,?,?,?,0,?,?,?)`,
		codeID, purpose, email, codeHash, maxAttempts, nowUnix, now.Add(ttl).Unix()); err != nil {
		return "", fmt.Errorf("insert email verification code: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return codeID, nil
}

// DeleteEmailVerificationCode removes a code record (used when outbound email delivery
// fails so the user can retry without hitting the resend cooldown or daily quota).
func (s *Store) DeleteEmailVerificationCode(ctx context.Context, codeID string) error {
	if codeID == "" {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM email_verification_codes WHERE id = ?`, codeID)
	return err
}

// LatestEmailVerificationCreatedAt returns the creation timestamp of the most recent
// verification code issued for (purpose, email), enforcing resend cooldowns across restarts.
func (s *Store) LatestEmailVerificationCreatedAt(ctx context.Context, purpose, email string) (time.Time, bool, error) {
	purpose = strings.TrimSpace(purpose)
	email = normalizeEmail(email)
	if purpose == "" || email == "" {
		return time.Time{}, false, nil
	}
	var createdAt int64
	err := s.db.QueryRowContext(ctx,
		`SELECT created_at FROM email_verification_codes WHERE purpose = ? AND email = ? ORDER BY created_at DESC LIMIT 1`,
		purpose, email).Scan(&createdAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return time.Time{}, false, nil
		}
		return time.Time{}, false, fmt.Errorf("lookup latest email verification code: %w", err)
	}
	return time.Unix(createdAt, 0).UTC(), true, nil
}

// CountRecentOutboundCodesForEmail counts all verification emails issued to email
// since `since` across both password_reset_codes and email_verification_codes,
// enforcing persistent 24-hour per-recipient caps across server restarts.
func (s *Store) CountRecentOutboundCodesForEmail(ctx context.Context, email string, since time.Time) (int, error) {
	email = normalizeEmail(email)
	if email == "" {
		return 0, nil
	}
	sinceUnix := since.UTC().Unix()
	var resetCount, verifyCount int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM password_reset_codes WHERE email = ? AND created_at >= ?`,
		email, sinceUnix).Scan(&resetCount); err != nil {
		return 0, fmt.Errorf("count recent password reset codes: %w", err)
	}
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM email_verification_codes WHERE email = ? AND created_at >= ?`,
		email, sinceUnix).Scan(&verifyCount); err != nil {
		return 0, fmt.Errorf("count recent email verification codes: %w", err)
	}
	return resetCount + verifyCount, nil
}

// CountRecentOutboundCodesGlobal counts all verification emails issued by this server
// since `since` across both password_reset_codes and email_verification_codes,
// enforcing a persistent 24-hour global outbound SMTP ceiling across restarts.
func (s *Store) CountRecentOutboundCodesGlobal(ctx context.Context, since time.Time) (int, error) {
	sinceUnix := since.UTC().Unix()
	var resetCount, verifyCount int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM password_reset_codes WHERE created_at >= ?`,
		sinceUnix).Scan(&resetCount); err != nil {
		return 0, fmt.Errorf("count global recent password reset codes: %w", err)
	}
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM email_verification_codes WHERE created_at >= ?`,
		sinceUnix).Scan(&verifyCount); err != nil {
		return 0, fmt.Errorf("count global recent email verification codes: %w", err)
	}
	return resetCount + verifyCount, nil
}

// ConsumeRegistrationCodeAndCreateUser atomically verifies the latest active registration
// verification code for email, increments attempts (locking after max_attempts) on failure,
// and creates the user account on success.
func (s *Store) ConsumeRegistrationCodeAndCreateUser(ctx context.Context, email, passwordHash, role string, verifyFn func(codeID, storedHash string) bool) (User, error) {
	email = normalizeEmail(email)
	if email == "" || passwordHash == "" || verifyFn == nil {
		return User{}, ErrInvalidVerificationCode
	}
	if role == "" {
		role = "user"
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var existingID string
	if err := tx.QueryRowContext(ctx, `SELECT id FROM users WHERE email = ?`, email).Scan(&existingID); err == nil {
		return User{}, ErrConflict
	} else if !errors.Is(err, sql.ErrNoRows) {
		return User{}, err
	}

	now := time.Now().UTC()
	nowUnix := now.Unix()
	var (
		codeID      string
		codeHash    string
		attempts    int
		maxAttempts int
	)
	err = tx.QueryRowContext(ctx,
		`SELECT id,code_hash,attempts,max_attempts FROM email_verification_codes
		 WHERE purpose = ? AND email = ? AND used_at IS NULL AND expires_at > ? AND attempts < max_attempts
		 ORDER BY created_at DESC LIMIT 1`,
		EmailVerifyPurposeRegister, email, nowUnix).Scan(&codeID, &codeHash, &attempts, &maxAttempts)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return User{}, ErrInvalidVerificationCode
		}
		return User{}, fmt.Errorf("lookup active registration code: %w", err)
	}

	if !verifyFn(codeID, codeHash) {
		nextAttempts := attempts + 1
		if nextAttempts >= maxAttempts {
			if _, err := tx.ExecContext(ctx, `UPDATE email_verification_codes SET attempts = ?, used_at = ? WHERE id = ?`, nextAttempts, nowUnix, codeID); err != nil {
				return User{}, fmt.Errorf("lock exhausted registration code: %w", err)
			}
		} else {
			if _, err := tx.ExecContext(ctx, `UPDATE email_verification_codes SET attempts = ? WHERE id = ?`, nextAttempts, codeID); err != nil {
				return User{}, fmt.Errorf("increment registration code attempts: %w", err)
			}
		}
		if err := tx.Commit(); err != nil {
			return User{}, err
		}
		return User{}, ErrInvalidVerificationCode
	}

	if _, err := tx.ExecContext(ctx, `UPDATE email_verification_codes SET used_at = ? WHERE purpose = ? AND email = ? AND used_at IS NULL`, nowUnix, EmailVerifyPurposeRegister, email); err != nil {
		return User{}, fmt.Errorf("mark registration code used: %w", err)
	}
	user := User{
		ID:           newID(),
		Email:        email,
		PasswordHash: passwordHash,
		Role:         role,
		CreatedAt:    now,
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO users(id,email,password_hash,role,created_at) VALUES(?,?,?,?,?)`,
		user.ID, user.Email, user.PasswordHash, user.Role, nowUnix); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return User{}, ErrConflict
		}
		return User{}, fmt.Errorf("create verified user: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return User{}, err
	}
	return user, nil
}
