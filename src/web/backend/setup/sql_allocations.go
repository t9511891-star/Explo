package setup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

type SQLAllocationStore struct { DB *sql.DB }

func (s SQLAllocationStore) GetUsername(ctx context.Context, userID string) (string, error) {
	if s.DB == nil || userID == "" { return "", errors.New("invalid account lookup") }
	var username string
	err := s.DB.QueryRowContext(ctx, "SELECT username FROM users WHERE id = ? AND enabled = TRUE AND role = 'user'", userID).Scan(&username)
	if err != nil { return "", fmt.Errorf("load enabled user account: %w", err) }
	return username, nil
}

func (s SQLAllocationStore) CreatePending(ctx context.Context, a Allocation) error {
	if s.DB == nil {
		return errors.New("control-plane database is not configured")
	}
	if a.UserID == "" || a.DatabaseName == "" || a.DataRoot == "" {
		return errors.New("tenant allocation is incomplete")
	}
	if a.MusicRoot != "" && !filepath.IsAbs(a.MusicRoot) {
		return errors.New("tenant music root must be absolute")
	}
	if !filepath.IsAbs(a.DataRoot) {
		return errors.New("tenant data root must be absolute")
	}

	// Serialize allocation checks so two concurrent setup requests cannot
	// claim overlapping music directories.
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return fmt.Errorf("begin tenant allocation transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var enabled bool
	var role, username string
	if err := tx.QueryRowContext(ctx, "SELECT enabled, role, username FROM users WHERE id = ?", a.UserID).Scan(&enabled, &role, &username); err != nil {
		return fmt.Errorf("load tenant account: %w", err)
	}
	if !enabled {
		return errors.New("cannot provision a disabled account")
	}
	// Only ordinary user accounts may ever receive tenant allocations.
	// Administrators are control-plane identities regardless of request data.
	if role != "user" {
		return errors.New("only ordinary user accounts can receive tenant allocations")
	}
	requestedSlug, err := musicFolderSlug(username)
	if err != nil { return err }
	accountRows, err := tx.QueryContext(ctx, "SELECT id, username FROM users WHERE role = 'user' FOR UPDATE")
	if err != nil { return fmt.Errorf("check account music-folder names: %w", err) }
	for accountRows.Next() {
		var otherID, otherUsername string
		if err := accountRows.Scan(&otherID, &otherUsername); err != nil { _ = accountRows.Close(); return err }
		if otherID == a.UserID { continue }
		otherSlug, slugErr := musicFolderSlug(otherUsername)
		if slugErr == nil && strings.EqualFold(otherSlug, requestedSlug) {
			_ = accountRows.Close()
			return errors.New("another account already uses the same music-folder name; choose a different username")
		}
	}
	if err := accountRows.Err(); err != nil { _ = accountRows.Close(); return err }
	_ = accountRows.Close()

	rows, err := tx.QueryContext(ctx, "SELECT user_id, COALESCE(music_root, ''), data_root, database_name, provisioning_state FROM tenant_allocations FOR UPDATE")
	if err != nil {
		return fmt.Errorf("check existing music allocations: %w", err)
	}
	existingForUser := false
	migrateLegacyMusicRoot := false
	for rows.Next() {
		var existingUser, existingRoot, existingDataRoot, existingDatabaseName, existingState string
		if err := rows.Scan(&existingUser, &existingRoot, &existingDataRoot, &existingDatabaseName, &existingState); err != nil {
			_ = rows.Close()
			return err
		}
		if existingRoot != "" {
			existingRoot, err = canonicalOrAbsolute(existingRoot)
			if err != nil {
				_ = rows.Close()
				return err
			}
		}
		if existingUser == a.UserID {
			if existingState == "ready" {
				_ = rows.Close()
				return errors.New("tenant is already provisioned; use personal settings instead")
			}
			if existingRoot != a.MusicRoot {
				if existingRoot == "" && existingState == "awaiting_music_root" && a.MusicRoot != "" {
					migrateLegacyMusicRoot = true
				} else {
					_ = rows.Close()
					return errors.New("a tenant's music root cannot be changed after allocation")
				}
			}
			existingDataRoot, err = canonicalOrAbsolute(existingDataRoot)
			if err != nil {
				_ = rows.Close()
				return err
			}
			requestedDataRoot, err := canonicalOrAbsolute(a.DataRoot)
			if err != nil {
				_ = rows.Close()
				return err
			}
			if existingDataRoot != requestedDataRoot || existingDatabaseName != a.DatabaseName {
				_ = rows.Close()
				return errors.New("a tenant's database and data root cannot change after allocation")
			}
			existingForUser = true
			continue
		}
		if existingRoot != "" && a.MusicRoot != "" && (isWithin(existingRoot, a.MusicRoot) || isWithin(a.MusicRoot, existingRoot)) {
			_ = rows.Close()
			return errors.New("music directory overlaps another tenant's allocated storage")
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	_ = rows.Close()

	if existingForUser {
		if migrateLegacyMusicRoot {
			if _, err := tx.ExecContext(ctx, "UPDATE tenant_allocations SET music_root = ?, provisioning_state = 'database_ready' WHERE user_id = ? AND provisioning_state = 'awaiting_music_root' AND (music_root IS NULL OR music_root = '')", a.MusicRoot, a.UserID); err != nil { return fmt.Errorf("migrate existing tenant music folder: %w", err) }
		}
		return tx.Commit()
	}
	var musicRootValue any
	if a.MusicRoot != "" {
		musicRootValue = a.MusicRoot
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO tenant_allocations
			(user_id, database_name, music_root, data_root, provisioning_state)
		VALUES (?, ?, ?, ?, 'admin_created')
	`, a.UserID, a.DatabaseName, musicRootValue, a.DataRoot)
	if err != nil {
		return fmt.Errorf("save tenant allocation: %w", err)
	}
	return tx.Commit()
}

func canonicalOrAbsolute(path string) (string, error) {
	absolute, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(absolute); err == nil {
		return resolved, nil
	}
	return absolute, nil
}

func (s SQLAllocationStore) SetMusicRoot(ctx context.Context, userID, musicRoot string) error {
	if s.DB == nil || userID == "" || !filepath.IsAbs(musicRoot) {
		return errors.New("invalid tenant music root allocation")
	}
	canonicalRoot, err := canonicalOrAbsolute(musicRoot)
	if err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var enabled bool
	var role string
	if err := tx.QueryRowContext(ctx, "SELECT enabled, role FROM users WHERE id = ? FOR UPDATE", userID).Scan(&enabled, &role); err != nil {
		return err
	}
	if !enabled {
		return errors.New("disabled users cannot assign a music root")
	}
	if role != "user" {
		return errors.New("only ordinary user accounts can select a music root")
	}
	var state, existingRoot string
	if err := tx.QueryRowContext(ctx, "SELECT provisioning_state, COALESCE(music_root, '') FROM tenant_allocations WHERE user_id = ? FOR UPDATE", userID).Scan(&state, &existingRoot); err != nil {
		return err
	}
	if state != "awaiting_music_root" || existingRoot != "" {
		return errors.New("music root can only be selected once during personal setup")
	}

	rows, err := tx.QueryContext(ctx, "SELECT COALESCE(music_root, '') FROM tenant_allocations WHERE user_id <> ? AND music_root IS NOT NULL AND music_root <> '' FOR UPDATE", userID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var otherRoot string
		if err := rows.Scan(&otherRoot); err != nil {
			_ = rows.Close()
			return err
		}
		otherRoot, err = canonicalOrAbsolute(otherRoot)
		if err != nil {
			_ = rows.Close()
			return err
		}
		if isWithin(otherRoot, canonicalRoot) || isWithin(canonicalRoot, otherRoot) {
			_ = rows.Close()
			return errors.New("music directory overlaps another tenant's allocated storage")
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	_ = rows.Close()

	result, err := tx.ExecContext(ctx, "UPDATE tenant_allocations SET music_root = ?, provisioning_state = 'ready' WHERE user_id = ? AND provisioning_state = 'awaiting_music_root' AND (music_root IS NULL OR music_root = '')", canonicalRoot, userID)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected != 1 {
		return errors.New("tenant music root assignment changed concurrently")
	}
	return tx.Commit()
}

func (s SQLAllocationStore) SetState(ctx context.Context, userID, state string) error {
	if s.DB == nil {
		return errors.New("control-plane database is not configured")
	}
	result, err := s.DB.ExecContext(ctx, "UPDATE tenant_allocations SET provisioning_state = ? WHERE user_id = ?", state, userID)
	if err != nil {
		return fmt.Errorf("update tenant provisioning state: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		var exists int
		if err := s.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM tenant_allocations WHERE user_id = ?", userID).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			return errors.New("tenant allocation does not exist")
		}
	}
	return nil
}
