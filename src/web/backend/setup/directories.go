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

// FilesystemDirectories creates only server-generated directories beneath the
// deployment storage root. Music roots must be within an explicit allowlist.
type FilesystemDirectories struct {
	AllowedMusicRoots []string
}

var tenantDirectories = []string{
	"config",
	"cache",
	"cache/covers",
	"cache/playlists",
	"logs",
	"backups",
	"tmp",
	"tmp/slskd",
	"tmp/lidarr",
	"quarantine",
}

func (d FilesystemDirectories) ListAllowedMusicRoots() []string {
	roots := make([]string, 0, len(d.AllowedMusicRoots))
	for _, configured := range d.AllowedMusicRoots {
		absolute, err := filepath.Abs(configured)
		if err != nil {
			continue
		}
		resolved, err := filepath.EvalSymlinks(absolute)
		if err != nil {
			continue
		}
		info, err := os.Stat(resolved)
		if err == nil && info.IsDir() {
			roots = append(roots, resolved)
		}
	}
	return roots
}

func (d FilesystemDirectories) ValidateMusicRoot(_ context.Context, musicRoot string) error {
	if !filepath.IsAbs(musicRoot) {
		return errors.New("music root must be an absolute path")
	}
	resolved, err := filepath.EvalSymlinks(musicRoot)
	if err != nil {
		return fmt.Errorf("resolve music root: %w", err)
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return fmt.Errorf("inspect music root: %w", err)
	}
	if !info.IsDir() {
		return errors.New("music root is not a directory")
	}
	for _, allowed := range d.AllowedMusicRoots {
		allowedResolved, err := filepath.EvalSymlinks(allowed)
		if err != nil {
			continue
		}
		if isWithin(allowedResolved, resolved) {
			relative, err := filepath.Rel(allowedResolved, resolved)
			if err != nil {
				continue
			}
			if relative == "." {
				return errors.New("music directory must be a dedicated subdirectory of an approved root")
			}
			return nil
		}
	}
	return errors.New("music root is outside the server-approved directories")
}

func (d FilesystemDirectories) CreateTenantDirectories(_ context.Context, userID, dataRoot string) error {
	if userID == "" || !filepath.IsAbs(dataRoot) {
		return errors.New("invalid tenant directory allocation")
	}
	if err := os.MkdirAll(dataRoot, 0700); err != nil {
		return fmt.Errorf("create tenant data root: %w", err)
	}
	absoluteRoot, err := filepath.Abs(dataRoot)
	if err != nil {
		return fmt.Errorf("resolve tenant data root: %w", err)
	}
	root, err := filepath.EvalSymlinks(absoluteRoot)
	if err != nil || root != absoluteRoot {
		return errors.New("tenant data root must not contain symlink components")
	}
	rootInfo, err := os.Lstat(root)
	if err != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		return errors.New("tenant data root is not a real directory")
	}
	if err := os.Chmod(root, 0700); err != nil {
		return fmt.Errorf("secure tenant data root permissions: %w", err)
	}
	for _, relative := range tenantDirectories {
		target, err := tenant.ResolveWithinRoot(root, relative)
		if err != nil {
			return fmt.Errorf("resolve tenant directory %q: %w", relative, err)
		}
		if err := os.MkdirAll(target, 0700); err != nil {
			return fmt.Errorf("create tenant directory %q: %w", relative, err)
		}
		info, err := os.Lstat(target)
		if err != nil {
			return fmt.Errorf("verify tenant directory %q: %w", relative, err)
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("tenant directory %q is not a real directory", relative)
		}
		if err := os.Chmod(target, 0700); err != nil {
			return fmt.Errorf("secure tenant directory %q permissions: %w", relative, err)
		}
	}
	return nil
}

func isWithin(root, candidate string) bool {
	root, err := filepath.Abs(root)
	if err != nil { return false }
	candidate, err = filepath.Abs(candidate)
	if err != nil { return false }
	rel, err := filepath.Rel(root, candidate)
	if err != nil { return false }
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}
