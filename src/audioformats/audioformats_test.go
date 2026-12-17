package audioformats

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIsAudioPathRecognizesSupportedFormatsCaseInsensitively(t *testing.T) {
	for _, path := range []string{
		"song.mp3", "song.FLAC", "book.m4b", "track.aif", "track.aiff",
		"surround.ac3", "surround.eac3", "audio.caf", "audio.tta",
		"audio.tak", "audio.dsf", "audio.dff", "audio.ra", "audio.mka",
		"audio.spx", "audio.mp1", "audio.mp2", "audio.mp4",
	} {
		if !IsAudioPath(path) {
			t.Errorf("IsAudioPath(%q) = false, want true", path)
		}
	}
}

func TestIsAudioPathRejectsNonAudioExtensions(t *testing.T) {
	for _, path := range []string{"cover.jpg", "video.mkv", "notes.txt", "folder"} {
		if IsAudioPath(path) {
			t.Errorf("IsAudioPath(%q) = true, want false", path)
		}
	}
}

func TestExtensionsReturnsDefensiveCopy(t *testing.T) {
	first := Extensions()
	if len(first) == 0 {
		t.Fatal("expected supported extensions")
	}
	first[0] = ".corrupted"
	for _, extension := range Extensions() {
		if extension == ".corrupted" {
			t.Fatal("Extensions exposed the internal allowlist")
		}
	}
}


func TestWalkAudioFilesReportsPermissionErrorsAndContinues(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permission-denied traversal cannot be reproduced while running as root")
	}
	root := t.TempDir()
	blocked := filepath.Join(root, "blocked")
	if err := os.Mkdir(blocked, 0700); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(blocked, "inaccessible.mp3"), []byte("audio"), 0600); err != nil { t.Fatal(err) }
	if err := os.Chmod(blocked, 0000); err != nil { t.Fatal(err) }
	t.Cleanup(func(){ _ = os.Chmod(blocked, 0700) })
	visible := filepath.Join(root, "visible.flac")
	if err := os.WriteFile(visible, []byte("audio"), 0600); err != nil { t.Fatal(err) }

	files, _, scanErrors, err := WalkAudioFiles(context.Background(), root)
	if err != nil { t.Fatal(err) }
	if len(files) != 1 || filepath.Base(files[0]) != "visible.flac" {
		t.Fatalf("walker should continue with readable siblings: %#v", files)
	}
	if len(scanErrors) != 1 || !strings.Contains(scanErrors[0], "blocked") {
		t.Fatalf("expected a diagnostic for the inaccessible directory, got %#v", scanErrors)
	}
}


func TestWalkAudioFilesRejectsSymlinkedRoot(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "real")
	if err := os.Mkdir(real, 0700); err != nil { t.Fatal(err) }
	link := filepath.Join(root, "link")
	if err := os.Symlink(real, link); err != nil { t.Skipf("symlinks are unavailable: %v", err) }
	if _, _, _, err := WalkAudioFiles(context.Background(), link); err == nil || !strings.Contains(err.Error(), "must not be a symlink") {
		t.Fatalf("expected symlinked root to be rejected, got %v", err)
	}
}
