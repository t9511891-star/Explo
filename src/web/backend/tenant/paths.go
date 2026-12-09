package tenant

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ResolveWithinRoot resolves a relative path beneath root and rejects traversal or
// symlink escapes. It supports destinations that do not exist yet by validating
// their nearest existing parent directory.
func ResolveWithinRoot(root, relative string) (string, error) {
	if root == "" || relative == "" || filepath.IsAbs(relative) {
		return "", fmt.Errorf("path must be relative to the tenant root")
	}
	clean := filepath.Clean(relative)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path escapes tenant root")
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", fmt.Errorf("resolve tenant root: %w", err)
	}
	resolvedRoot, err = filepath.Abs(resolvedRoot)
	if err != nil {
		return "", err
	}
	target := filepath.Join(resolvedRoot, clean)
	probe := target
	for {
		resolved, resolveErr := filepath.EvalSymlinks(probe)
		if resolveErr == nil {
			resolved, err = filepath.Abs(resolved)
			if err != nil {
				return "", err
			}
			if !within(resolvedRoot, resolved) {
				return "", fmt.Errorf("path escapes tenant root through symlink")
			}
			break
		}
		if !os.IsNotExist(resolveErr) {
			return "", fmt.Errorf("resolve tenant path: %w", resolveErr)
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			return "", fmt.Errorf("no existing parent beneath tenant root")
		}
		probe = parent
	}
	return target, nil
}

func within(root, candidate string) bool {
	rel, err := filepath.Rel(root, candidate)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}