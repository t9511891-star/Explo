package setup

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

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

// CreateUserMusicDirectories derives a private music root from the account username.
 // It creates only the user's folder and its two managed subfolders beneath an
 // administrator-approved base. Existing files are never moved or overwritten.
func (d FilesystemDirectories) CreateUserMusicDirectories(_ context.Context, username string) (string, error) {
	slug, err := musicFolderSlug(username)
	if err != nil { return "", err }
	for _, base := range d.ListAllowedMusicRoots() {
		info, err := os.Lstat(base)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 { continue }

		root := filepath.Join(base, slug)
		if err := os.Mkdir(root, 0755); err != nil && !os.IsExist(err) {
			return "", fmt.Errorf("create personal music folder: %w", err)
		}
		rootInfo, err := os.Lstat(root)
		if err != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
			return "", errors.New("personal music folder is not a real directory")
		}
		for _, name := range []string{"curated", "non-curated"} {
			target := filepath.Join(root, name)
			if err := os.Mkdir(target, 0755); err != nil && !os.IsExist(err) {
				return "", fmt.Errorf("create %s music folder: %w", name, err)
			}
			childInfo, err := os.Lstat(target)
			if err != nil || !childInfo.IsDir() || childInfo.Mode()&os.ModeSymlink != 0 {
				return "", fmt.Errorf("personal %s music folder is not a real directory", name)
			}
		}
		return root, nil
	}
	return "", errors.New("no available administrator-approved music root")
}

func musicFolderSlug(username string) (string, error) {
	username = strings.TrimSpace(strings.ToLower(username))
	if strings.ContainsAny(username, "/\\\x00") {
		return "", errors.New("account username contains path separators")
	}
	if username == "" {
		return "", errors.New("account username is empty")
	}
	var slug strings.Builder
	separatorPending := false
	for _, r := range username {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r), r == '-', r == '_', r == '.':
			if separatorPending && slug.Len() > 0 { slug.WriteByte('-') }
			separatorPending = false
			slug.WriteRune(r)
		case unicode.IsSpace(r), unicode.IsPunct(r), unicode.IsSymbol(r):
			separatorPending = slug.Len() > 0
		default:
			return "", errors.New("account username contains unsupported characters for a music folder")
		}
	}
	name := strings.Trim(slug.String(), "-_.")
	if name == "" || name == "." || name == ".." {
		return "", errors.New("account username cannot be used as a safe music folder name")
	}
	return name, nil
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
