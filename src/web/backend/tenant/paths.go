package tenant

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type PathResolutionError struct {
	Code string
	Message string
	Cause error
}

func (e *PathResolutionError) Error() string { return e.Message }
func (e *PathResolutionError) Unwrap() error { return e.Cause }

// PathResolutionCategory returns a safe diagnostic category without exposing
// absolute filesystem paths or other details from the underlying OS error.
func PathResolutionCategory(err error) string {
	var pathErr *PathResolutionError
	if errors.As(err, &pathErr) && pathErr.Code != "" { return pathErr.Code }
	return "unknown"
}

func pathResolutionError(code, message string, cause error) error {
	return &PathResolutionError{Code: code, Message: message, Cause: cause}
}

// ResolveWithinRoot resolves a relative path beneath root and rejects traversal or
// symlink escapes. It supports destinations that do not exist yet by validating
// their nearest existing parent directory.
func ResolveWithinRoot(root, relative string) (string, error) {
	if root == "" || relative == "" || filepath.IsAbs(relative) {
		return "", pathResolutionError("invalid_relative_path", "path must be relative to the tenant root", nil)
	}
	clean := filepath.Clean(relative)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", pathResolutionError("path_traversal", "path escapes tenant root", nil)
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", pathResolutionError("tenant_root_resolution", "could not resolve tenant root", err)
	}
	resolvedRoot, err = filepath.Abs(resolvedRoot)
	if err != nil {
		return "", pathResolutionError("tenant_root_resolution", "could not canonicalize tenant root", err)
	}
	target := filepath.Join(resolvedRoot, clean)
	probe := target
	for {
		resolved, resolveErr := filepath.EvalSymlinks(probe)
		if resolveErr == nil {
			resolved, err = filepath.Abs(resolved)
			if err != nil {
				return "", pathResolutionError("tenant_path_resolution", "could not canonicalize resolved track path", err)
			}
			if !within(resolvedRoot, resolved) {
				return "", pathResolutionError("symlink_escape", "path escapes tenant root through symlink", nil)
			}
			break
		}
		if !os.IsNotExist(resolveErr) {
			return "", pathResolutionError("tenant_path_resolution", "could not resolve track path", resolveErr)
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			return "", pathResolutionError("missing_tenant_parent", "no existing parent beneath tenant root", nil)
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