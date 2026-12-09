package setup

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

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
	SetMusicRoot(context.Context, string, string) error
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
	mu          sync.Mutex
	inProgress  map[string]struct{}
	Allocations AllocationStore
	Directories DirectoryManager
	Provisioner Provisioner
	Backups     BackupVerifier
	StorageRoot string
}

func (s *Service) InitializeTenant(ctx context.Context, userID string, input Input) error {
	return s.initializeTenant(ctx, userID, input, true)
}

// InitializeTenantForUser provisions a managed user's private data and
// database first. The user selects their own approved music directory later.
func (s *Service) InitializeTenantForUser(ctx context.Context, userID string) error {
	return s.initializeTenant(ctx, userID, Input{}, false)
}

func (s *Service) initializeTenant(ctx context.Context, userID string, input Input, requireMusicRoot bool) error {
	if s == nil {
		return ErrProvisioningUnavailable
	}
	release, err := s.beginProvisioning(userID)
	if err != nil {
		return err
	}
	defer release()
	if userID == "" || s.Allocations == nil || s.Directories == nil || s.Provisioner == nil || s.Backups == nil {
		return ErrProvisioningUnavailable
	}
	if !filepath.IsAbs(s.StorageRoot) {
		return ErrInvalidSetupInput
	}
	if requireMusicRoot && (strings.TrimSpace(input.MusicRoot) == "" || !filepath.IsAbs(input.MusicRoot)) {
		return ErrInvalidSetupInput
	}
	if !requireMusicRoot && strings.TrimSpace(input.MusicRoot) != "" {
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
	if requireMusicRoot {
		resolvedMusicRoot, err := s.validateAndProbeMusicRoot(ctx, storageRoot, input.MusicRoot)
		if err != nil {
			return err
		}
		input.MusicRoot = resolvedMusicRoot
	}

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
	finalState := "awaiting_music_root"
	if requireMusicRoot {
		finalState = "ready"
	}
	if err := s.Allocations.SetState(ctx, userID, finalState); err != nil {
		_ = s.Allocations.SetState(ctx, userID, "failed_recoverable")
		return fmt.Errorf("mark tenant %s: %w", finalState, err)
	}
	return nil
}

func (s *Service) AllowedMusicRoots() []string {
	if s == nil || s.Directories == nil {
		return nil
	}
	if provider, ok := s.Directories.(interface{ ListAllowedMusicRoots() []string }); ok {
		return provider.ListAllowedMusicRoots()
	}
	return nil
}

func (s *Service) SetMusicRoot(ctx context.Context, userID, musicRoot string) error {
	if s == nil || userID == "" || s.Allocations == nil || s.Directories == nil || !filepath.IsAbs(s.StorageRoot) || !filepath.IsAbs(musicRoot) {
		return ErrInvalidSetupInput
	}
	release, err := s.beginProvisioning(userID)
	if err != nil {
		return err
	}
	defer release()

	storageRoot, err := filepath.Abs(s.StorageRoot)
	if err != nil {
		return err
	}
	resolvedStorageRoot, err := filepath.EvalSymlinks(storageRoot)
	if err != nil || resolvedStorageRoot != storageRoot {
		return errors.New("deployment storage root must be a canonical directory")
	}
	resolvedMusicRoot, err := s.validateAndProbeMusicRoot(ctx, storageRoot, musicRoot)
	if err != nil {
		return err
	}
	if err := s.Allocations.SetMusicRoot(ctx, userID, resolvedMusicRoot); err != nil {
		return fmt.Errorf("assign personal music root: %w", err)
	}
	return nil
}

func (s *Service) beginProvisioning(userID string) (func(), error) {
	if userID == "" {
		return nil, ErrInvalidSetupInput
	}
	s.mu.Lock()
	if s.inProgress == nil {
		s.inProgress = make(map[string]struct{})
	}
	if _, exists := s.inProgress[userID]; exists {
		s.mu.Unlock()
		return nil, errors.New("tenant provisioning is already in progress")
	}
	s.inProgress[userID] = struct{}{}
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		delete(s.inProgress, userID)
		s.mu.Unlock()
	}, nil
}

func (s *Service) validateAndProbeMusicRoot(ctx context.Context, storageRoot, musicRoot string) (string, error) {
	if err := s.Directories.ValidateMusicRoot(ctx, musicRoot); err != nil {
		return "", fmt.Errorf("validate music root: %w", err)
	}
	resolvedMusicRoot, err := filepath.EvalSymlinks(musicRoot)
	if err != nil {
		return "", fmt.Errorf("resolve canonical music root: %w", err)
	}
	if isWithin(storageRoot, resolvedMusicRoot) || isWithin(resolvedMusicRoot, storageRoot) {
		return "", errors.New("music library and Explo storage roots must not overlap")
	}

	probe, err := os.CreateTemp(resolvedMusicRoot, ".explo-setup-check-*")
	if err != nil {
		return "", fmt.Errorf("music root is not writable: %w", err)
	}
	probePath := probe.Name()
	defer func() { _ = os.Remove(probePath) }()
	probeData := []byte("explo music-root permission check")
	if _, err := probe.Write(probeData); err != nil {
		_ = probe.Close()
		return "", fmt.Errorf("write test file in music root: %w", err)
	}
	if err := probe.Sync(); err != nil {
		_ = probe.Close()
		return "", fmt.Errorf("sync test file in music root: %w", err)
	}
	if err := probe.Close(); err != nil {
		return "", fmt.Errorf("close test file in music root: %w", err)
	}
	readBack, err := os.ReadFile(probePath)
	if err != nil {
		return "", fmt.Errorf("read test file in music root: %w", err)
	}
	if !bytes.Equal(readBack, probeData) {
		return "", errors.New("music root write verification returned unexpected data")
	}
	if err := os.Remove(probePath); err != nil {
		return "", fmt.Errorf("remove test file from music root: %w", err)
	}
	return resolvedMusicRoot, nil
}
