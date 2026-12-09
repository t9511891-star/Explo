package tenant

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestFromContextFailsClosed(t *testing.T) {
	_, err := FromContext(context.Background())
	if !errors.Is(err, ErrMissingContext) {
		t.Fatalf("expected ErrMissingContext, got %v", err)
	}
}

func TestWithContextRejectsIncompleteEnvironment(t *testing.T) {
	_, err := WithContext(context.Background(), Environment{UserID: "user-a"})
	if !errors.Is(err, ErrInvalidContext) {
		t.Fatalf("expected ErrInvalidContext, got %v", err)
	}
}

func TestResolveWithinRoot(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "music"), 0700); err != nil {
		t.Fatal(err)
	}
	got, err := ResolveWithinRoot(root, filepath.Join("music", "Artist", "track.mp3"))
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Join(root, "music", "Artist", "track.mp3") {
		t.Fatalf("unexpected path: %s", got)
	}
	if _, err := ResolveWithinRoot(root, "../other-user/secret.mp3"); err == nil {
		t.Fatal("expected traversal to be rejected")
	}
}

func TestResolveWithinRootRejectsSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := ResolveWithinRoot(root, filepath.Join("escape", "secret.mp3")); err == nil {
		t.Fatal("expected symlink escape to be rejected")
	}
}