package audioformats

import (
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
