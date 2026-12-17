package audioformats

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// extensions is the single source of truth for audio files eligible for
// metadata inspection and catalogue indexing. ffprobe still validates that
// each candidate actually contains an audio stream before catalogue indexing.
var extensions = map[string]struct{}{
	".mp3": {}, ".flac": {}, ".opus": {}, ".ogg": {}, ".oga": {},
	".m4a": {}, ".aac": {}, ".wav": {}, ".ape": {}, ".wv": {},
	".mpc": {}, ".wma": {}, ".aiff": {}, ".aif": {},
	".m4b": {}, ".amr": {}, ".ac3": {}, ".eac3": {}, ".caf": {},
	".tta": {}, ".tak": {}, ".dsf": {}, ".dff": {}, ".ra": {},
	".mka": {}, ".spx": {}, ".mp1": {}, ".mp2": {}, ".mp4": {},
}

// IsAudioPath reports whether a path has an extension supported by the
// bundled audio inspection pipeline. It does not replace stream validation.
func IsAudioPath(path string) bool {
	_, ok := extensions[strings.ToLower(filepath.Ext(path))]
	return ok
}

// Extensions returns a copy of the supported extensions for tests and
// diagnostics; callers cannot mutate the internal allowlist.
func Extensions() []string {
	result := make([]string, 0, len(extensions))
	for extension := range extensions {
		result = append(result, extension)
	}
	return result
}


// WalkAudioFiles performs the shared, non-following directory traversal used
// by both the catalogue and integrity scanners. Per-path traversal/stat
// failures are returned as diagnostics so callers can choose fail-fast
// catalogue semantics or a partial integrity report. Root/context failures
// are returned as the error result.
func WalkAudioFiles(ctx context.Context, root string) (files []string, skipped int, scanErrors []string, err error) {
	files = make([]string, 0)
	scanErrors = make([]string, 0)
	absoluteRoot, err := filepath.Abs(root)
	if err != nil { return nil, 0, nil, fmt.Errorf("resolve audio root: %w", err) }
	resolvedRoot, err := filepath.EvalSymlinks(absoluteRoot)
	if err != nil { return nil, 0, nil, fmt.Errorf("resolve audio root symlinks: %w", err) }
	if filepath.Clean(resolvedRoot) != filepath.Clean(absoluteRoot) {
		return nil, 0, nil, fmt.Errorf("audio root must be canonical and must not be a symlink")
	}
	rootInfo, err := os.Stat(absoluteRoot)
	if err != nil { return nil, 0, nil, fmt.Errorf("inspect audio root: %w", err) }
	if !rootInfo.IsDir() { return nil, 0, nil, fmt.Errorf("audio root is not a directory") }
	root = absoluteRoot
	err = filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if contextErr := ctx.Err(); contextErr != nil {
			return contextErr
		}
		if walkErr != nil {
			relative, relErr := filepath.Rel(root, path)
			if relErr != nil { relative = path }
			scanErrors = append(scanErrors, filepath.ToSlash(relative)+": "+walkErr.Error())
			return nil
		}
		if path == root { return nil }
		if entry.Type()&os.ModeSymlink != 0 {
			skipped++
			return nil
		}
		if entry.IsDir() { return nil }
		if !entry.Type().IsRegular() || !IsAudioPath(entry.Name()) {
			skipped++
			return nil
		}
		info, infoErr := entry.Info()
		if infoErr != nil {
			relative, relErr := filepath.Rel(root, path)
			if relErr != nil { relative = path }
			scanErrors = append(scanErrors, filepath.ToSlash(relative)+": "+infoErr.Error())
			return nil
		}
		if !info.Mode().IsRegular() {
			skipped++
			return nil
		}
		files = append(files, path)
		return nil
	})
	if err != nil { return nil, skipped, scanErrors, fmt.Errorf("walk audio root: %w", err) }
	return files, skipped, scanErrors, nil
}
