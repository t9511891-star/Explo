package setup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
)

type SQLAllocationStore struct { DB *sql.DB }

func (s SQLAllocationStore) CreatePending(ctx context.Context, a Allocation) error {
	if s.DB == nil {
		return errors.New("control-plane database is not configured")
	}
	if a.UserID == "" || a.DatabaseName == "" || a.MusicRoot == "" || a.DataRoot == "" {
		return errors.New("tenant allocation is incomplete")
	}
	if !filepath.IsAbs(a.MusicRoot) {
		return errors.New("tenant music root must be absolute")
	}

	// Serialize allocation checks so two concurrent setup requests cannot
	// claim overlapping music directories.
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return fmt.Errorf("begin tenant allocation transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var enabled bool
	if err := tx.QueryRowContext(ctx, "SELECT enabled FROM users WHERE id = ?", a.UserID).Scan(&enabled); err != nil {
		return fmt.Errorf("load tenant account: %w", err)
	}
	if !enabled {
		return errors.New("cannot provision a disabled account")
	}

	rows, err := tx.QueryContext(ctx, "SELECT user_id, music_root, data_root, database_name, provisioning_state FROM tenant_allocations FOR UPDATE")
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
		existingRoot, err = canonicalOrAbsolute(existingRoot)
		if err != nil {
			_ = rows.Close()
			return err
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
		if isWithin(existingRoot, a.MusicRoot) || isWithin(a.MusicRoot, existingRoot) {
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
	_, err = tx.ExecContext(ctx, `
		INSERT INTO tenant_allocations
			(user_id, database_name, music_root, data_root, provisioning_state)
		VALUES (?, ?, ?, ?, 'admin_created')
	`, a.UserID, a.DatabaseName, a.MusicRoot, a.DataRoot)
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
