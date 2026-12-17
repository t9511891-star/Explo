package catalog

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveTrackFile(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "Artist"), 0o755); err != nil {
		t.Fatal(err)
	}
	track := filepath.Join(root, "Artist", "song.flac")
	if err := os.WriteFile(track, []byte("audio"), 0o600); err != nil {
		t.Fatal(err)
	}

	got, exists, err := resolveTrackFile(root, "Artist/song.flac")
	if err != nil {
		t.Fatalf("resolve regular track: %v", err)
	}
	if !exists || got != track {
		t.Fatalf("resolveTrackFile() = (%q, %v), want (%q, true)", got, exists, track)
	}
}

func TestResolveTrackFileAllowsMissingTrack(t *testing.T) {
	root := t.TempDir()
	got, exists, err := resolveTrackFile(root, "Artist/missing.flac")
	if err != nil {
		t.Fatalf("missing track should be removable from catalogue: %v", err)
	}
	if exists || got != filepath.Join(root, "Artist", "missing.flac") {
		t.Fatalf("resolveTrackFile() = (%q, %v), want missing path", got, exists)
	}
}

func TestResolveTrackFileRejectsUnsafePaths(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.flac")
	if err := os.WriteFile(outside, []byte("audio"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"", ".", "../outside.flac", "/etc/passwd"} {
		if _, _, err := resolveTrackFile(root, path); err == nil {
			t.Errorf("resolveTrackFile(%q) unexpectedly succeeded", path)
		}
	}
	if err := os.Symlink(outside, filepath.Join(root, "linked.flac")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := resolveTrackFile(root, "linked.flac"); err == nil {
		t.Fatal("symlinked track unexpectedly accepted")
	}
	if err := os.Symlink(filepath.Dir(outside), filepath.Join(root, "outside")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := resolveTrackFile(root, "outside/outside.flac"); err == nil {
		t.Fatal("symlinked directory escaping tenant root unexpectedly accepted")
	}
	if err := os.Mkdir(filepath.Join(root, "folder.flac"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := resolveTrackFile(root, "folder.flac"); err == nil {
		t.Fatal("directory unexpectedly accepted as an audio track")
	}
}
