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

func (s SQLAllocationStore) ValidateMusicFolderName(ctx context.Context, userID, username string) (retErr error) {
	if s.DB == nil {
		return errors.New("invalid music-folder collision check")
	}
	requestedSlug, err := musicFolderSlug(username)
	if err != nil {
		return err
	}
	rows, err := s.DB.QueryContext(ctx, "SELECT id, username FROM users WHERE role = 'user'")
	if err != nil {
		return fmt.Errorf("check account music-folder names: %w", err)
	}
	defer func() { if closeErr := rows.Close(); closeErr != nil { retErr = errors.Join(retErr, fmt.Errorf("close account music-folder query: %w", closeErr)) } }()
	for rows.Next() {
		var otherID, otherUsername string
		if err := rows.Scan(&otherID, &otherUsername); err != nil {
			return err
		}
		if otherID == userID {
			continue
		}
		otherSlug, slugErr := musicFolderSlug(otherUsername)
		if slugErr == nil && strings.EqualFold(otherSlug, requestedSlug) {
			return errors.New("another account already uses the same music-folder name; choose a different username")
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return nil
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
	if filepath.Base(filepath.Clean(a.MusicRoot)) != requestedSlug {
		return errors.New("tenant music folder does not match the account username")
	}
	accountRows, err := tx.QueryContext(ctx, "SELECT id, username FROM users WHERE role = 'user'")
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
				_ = rows.Close()
				return errors.New("a tenant's music root cannot be changed after allocation")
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
