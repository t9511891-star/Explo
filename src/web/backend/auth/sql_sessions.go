package auth

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// SQLSessionRepository persists opaque sessions in the control-plane database.
// Only SHA-256 token digests are stored; raw bearer tokens remain in the
// HttpOnly cookie and are never written to MariaDB.
type SQLSessionRepository struct {
	DB *sql.DB
}

type PersistentSession struct {
	UserID string
	Username string
	Role string
	ProvisioningState string
	MustChangePassword bool
	ExpiresAt time.Time
}

func (r SQLSessionRepository) Create(ctx context.Context, token, csrfToken, userID string, expiresAt time.Time) error {
	if r.DB == nil {
		return errors.New("control-plane database is not configured")
	}
	if token == "" || csrfToken == "" || userID == "" {
		return errors.New("session token, CSRF token and user ID are required")
	}
	tokenHash := sha256.Sum256([]byte(token))
	csrfHash := sha256.Sum256([]byte(csrfToken))
	_, err := r.DB.ExecContext(ctx, `
		INSERT INTO sessions (token_hash, user_id, csrf_hash, expires_at)
		VALUES (?, ?, ?, ?)
	`, tokenHash[:], userID, csrfHash[:], expiresAt.UTC())
	if err != nil {
		return fmt.Errorf("persist session: %w", err)
	}
	return nil
}

func (r SQLSessionRepository) Load(ctx context.Context, token string) (PersistentSession, error) {
	if r.DB == nil {
		return PersistentSession{}, errors.New("control-plane database is not configured")
	}
	if token == "" {
		return PersistentSession{}, errors.New("session token is required")
	}
	tokenHash := sha256.Sum256([]byte(token))
	var session PersistentSession
	err := r.DB.QueryRowContext(ctx, `
		SELECT s.user_id, u.username, u.role, CASE WHEN u.role='admin' THEN 'admin' ELSE COALESCE(t.provisioning_state, 'uninitialized') END, u.must_change_password, s.expires_at
		FROM sessions AS s
		INNER JOIN users AS u ON u.id = s.user_id
		LEFT JOIN tenant_allocations AS t ON t.user_id = u.id
		WHERE s.token_hash = ?
		  AND s.expires_at > UTC_TIMESTAMP(3)
		  AND u.enabled = 1
		LIMIT 1
	`, tokenHash[:]).Scan(&session.UserID, &session.Username, &session.Role, &session.ProvisioningState, &session.MustChangePassword, &session.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return PersistentSession{}, errors.New("session is invalid or tenant is not ready")
	}
	if err != nil {
		return PersistentSession{}, fmt.Errorf("load session: %w", err)
	}
	// The CSRF secret itself is not recoverable from its digest. Callers should
	// use ValidateCSRF with the presented token rather than returning a token.
	return session, nil
}

func (r SQLSessionRepository) ValidateCSRF(ctx context.Context, token, csrfToken string) (string, error) {
	if r.DB == nil {
		return "", errors.New("control-plane database is not configured")
	}
	if token == "" || csrfToken == "" {
		return "", errors.New("session and CSRF tokens are required")
	}
	tokenHash := sha256.Sum256([]byte(token))
	csrfHash := sha256.Sum256([]byte(csrfToken))
	var userID string
	err := r.DB.QueryRowContext(ctx, `
		SELECT s.user_id
		FROM sessions AS s
		INNER JOIN users AS u ON u.id = s.user_id
		WHERE s.token_hash = ?
		  AND s.csrf_hash = ?
		  AND s.expires_at > UTC_TIMESTAMP(3)
		  AND u.enabled = 1
		LIMIT 1
	`, tokenHash[:], csrfHash[:]).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errors.New("invalid session or CSRF token")
	}
	if err != nil {
		return "", fmt.Errorf("validate CSRF token: %w", err)
	}
	return userID, nil
}

func (r SQLSessionRepository) Revoke(ctx context.Context, token string) error {
	if r.DB == nil {
		return errors.New("control-plane database is not configured")
	}
	tokenHash := sha256.Sum256([]byte(token))
	_, err := r.DB.ExecContext(ctx, "DELETE FROM sessions WHERE token_hash = ?", tokenHash[:])
	if err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	return nil
}

func (r SQLSessionRepository) DeleteExpired(ctx context.Context) (int64, error) {
	if r.DB == nil {
		return 0, errors.New("control-plane database is not configured")
	}
	result, err := r.DB.ExecContext(ctx, "DELETE FROM sessions WHERE expires_at <= UTC_TIMESTAMP(3)")
	if err != nil {
		return 0, fmt.Errorf("delete expired sessions: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("read expired-session count: %w", err)
	}
	return count, nil
}
