package setup

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"explo/src/web/backend/tenant"
)

var (
	ErrProvisioningUnavailable = errors.New("database provisioning is not configured")
	ErrInvalidSetupInput       = errors.New("invalid initial setup input")
)

// Input contains only user-selected library location and a server-approved
// storage base. Database names, account names and credentials are generated
// server-side and are never accepted from the browser.
type Input struct {
	MusicRoot string `json:"music_root"`
}

// Allocation is created by the control plane after the first administrator
// identity has been authenticated.
type Allocation struct {
	UserID string
	DatabaseName string
	MusicRoot string
	DataRoot string
}

type AllocationStore interface {
	CreatePending(context.Context, Allocation) error
	SetState(context.Context, string, string) error
}

type Provisioner interface {
	ProvisionTenant(context.Context, string) error
	VerifyTenantConnections(context.Context, string) error
}

type DirectoryManager interface {
	CreateTenantDirectories(context.Context, string, string) error
	ValidateMusicRoot(context.Context, string) error
}

type BackupVerifier interface {
	CreateAndVerifyInitialBackup(context.Context, string) error
}

// Service coordinates the initial setup as a recoverable, fail-closed flow.
// Each operation must be idempotent. The caller must pass a user ID obtained
// from the authenticated server-side identity, never from request JSON.
type Service struct {
	Allocations AllocationStore
	Directories DirectoryManager
	Provisioner Provisioner
	Backups     BackupVerifier
	StorageRoot string
}

func (s Service) InitializeTenant(ctx context.Context, userID string, input Input) error {
	if userID == "" || s.Allocations == nil || s.Directories == nil || s.Provisioner == nil || s.Backups == nil {
		return ErrProvisioningUnavailable
	}
	if !filepath.IsAbs(s.StorageRoot) || strings.TrimSpace(input.MusicRoot) == "" || !filepath.IsAbs(input.MusicRoot) {
		return ErrInvalidSetupInput
	}

	if err := os.MkdirAll(s.StorageRoot, 0700); err != nil {
		return fmt.Errorf("create deployment storage root: %w", err)
	}
	storageRoot, err := filepath.Abs(s.StorageRoot)
	if err != nil {
		return err
	}
	rootInfo, err := os.Lstat(storageRoot)
	if err != nil { return err }
	if rootInfo.Mode()&os.ModeSymlink != 0 || !rootInfo.IsDir() {
		return errors.New("deployment storage root must be a real directory, not a symlink")
	}
	resolvedStorageRoot, err := filepath.EvalSymlinks(storageRoot)
	if err != nil || resolvedStorageRoot != storageRoot {
		return errors.New("deployment storage root must not contain symlink components")
	}
	dataRoot, err := tenant.ResolveWithinRoot(storageRoot, filepath.Join("users", userID))
	if err != nil {
		return fmt.Errorf("resolve tenant data root: %w", err)
	}
	if err := s.Directories.ValidateMusicRoot(ctx, input.MusicRoot); err != nil {
		return fmt.Errorf("validate music root: %w", err)
	}
	resolvedMusicRoot, err := filepath.EvalSymlinks(input.MusicRoot)
	if err != nil {
		return fmt.Errorf("resolve canonical music root: %w", err)
	}
	input.MusicRoot = resolvedMusicRoot
	databaseName, _, _, err := tenantIdentifiers(userID)
	if err != nil { return err }
	allocation := Allocation{UserID: userID, DatabaseName: databaseName, MusicRoot: input.MusicRoot, DataRoot: dataRoot}
	if err := s.Allocations.CreatePending(ctx, allocation); err != nil {
		return fmt.Errorf("save pending tenant allocation: %w", err)
	}

	steps := []struct {
		state string
		run   func() error
	}{
		{"folders_ready", func() error { return s.Directories.CreateTenantDirectories(ctx, userID, dataRoot) }},
		{"database_provisioning", func() error { return s.Provisioner.ProvisionTenant(ctx, userID) }},
		{"database_ready", func() error { return s.Provisioner.VerifyTenantConnections(ctx, userID) }},
		{"backup_verified", func() error { return s.Backups.CreateAndVerifyInitialBackup(ctx, userID) }},
	}
	for _, step := range steps {
		if err := step.run(); err != nil {
			_ = s.Allocations.SetState(ctx, userID, "failed_recoverable")
			return fmt.Errorf("initial setup step %s failed: %w", step.state, err)
		}
		if err := s.Allocations.SetState(ctx, userID, step.state); err != nil {
			_ = s.Allocations.SetState(ctx, userID, "failed_recoverable")
			return fmt.Errorf("record setup step %s: %w", step.state, err)
		}
	}
	if err := s.Allocations.SetState(ctx, userID, "ready"); err != nil {
		_ = s.Allocations.SetState(ctx, userID, "failed_recoverable")
		return fmt.Errorf("mark tenant ready: %w", err)
	}
	return nil
}
