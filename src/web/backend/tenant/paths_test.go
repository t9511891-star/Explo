package tenant

import (
	"os"
	"path/filepath"
	"testing"
)

func TestValidateTenantRootsRequiresCanonicalDisjointDirectories(t *testing.T) {
	musicRoot := t.TempDir()
	dataRoot := t.TempDir()
	if err := validateTenantRoots(musicRoot, dataRoot); err != nil {
		t.Fatalf("separate canonical roots should be accepted: %v", err)
	}

	symlinkRoot := filepath.Join(t.TempDir(), "music-link")
	if err := os.Symlink(musicRoot, symlinkRoot); err != nil {
		t.Fatal(err)
	}
	if err := validateTenantRoots(symlinkRoot, dataRoot); err == nil {
		t.Fatal("symlinked music root was accepted")
	}

	nestedData := filepath.Join(musicRoot, "tenant-data")
	if err := os.Mkdir(nestedData, 0700); err != nil {
		t.Fatal(err)
	}
	if err := validateTenantRoots(musicRoot, nestedData); err == nil {
		t.Fatal("overlapping music and data roots were accepted")
	}

	nestedMusic := filepath.Join(dataRoot, "tenant-music")
	if err := os.Mkdir(nestedMusic, 0700); err != nil {
		t.Fatal(err)
	}
	if err := validateTenantRoots(nestedMusic, dataRoot); err == nil {
		t.Fatal("data root containing the music root was accepted")
	}
}


func TestResolveWithinRootAcceptsScannerStyleRelativePath(t *testing.T) {
	root := t.TempDir()
	trackDir := filepath.Join(root, "curated", "Example Artist", "Example Album")
	if err := os.MkdirAll(trackDir, 0700); err != nil {
		t.Fatal(err)
	}
	track := filepath.Join(trackDir, "01 - Example.flac")
	if err := os.WriteFile(track, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}

	got, err := ResolveWithinRoot(root, filepath.ToSlash(filepath.Join("curated", "Example Artist", "Example Album", "01 - Example.flac")))
	if err != nil {
		t.Fatalf("scanner-style relative path should resolve: %v", err)
	}
	if got != track {
		t.Fatalf("resolved path = %q, want %q", got, track)
	}
}

func TestResolveWithinRootRejectsAbsoluteAndTraversalPaths(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.flac")
	if err := os.WriteFile(outside, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}

	for _, test := range []struct{ path, wantCategory string }{
		{outside, "invalid_relative_path"},
		{"../outside.flac", "path_traversal"},
		{filepath.Join("..", "outside.flac"), "path_traversal"},
	} {
		if _, err := ResolveWithinRoot(root, test.path); err == nil {
			t.Errorf("unsafe path %q was accepted", test.path)
		} else if got := PathResolutionCategory(err); got != test.wantCategory {
			t.Errorf("path %q category = %q, want %q", test.path, got, test.wantCategory)
		}
	}
}

func TestResolveWithinRootRejectsSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "outside.flac"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "linked")); err != nil {
		t.Skipf("symlinks are unavailable in this test environment: %v", err)
	}

	if _, err := ResolveWithinRoot(root, filepath.Join("linked", "outside.flac")); err == nil {
		t.Fatal("path escaping through a symlink was accepted")
	} else if got := PathResolutionCategory(err); got != "symlink_escape" {
		t.Fatalf("symlink escape category = %q, want symlink_escape", got)
	}
}

func TestResolveWithinRootClassifiesMissingRootWithoutLeakingPath(t *testing.T) {
	missingRoot := filepath.Join(t.TempDir(), "missing-root")
	_, err := ResolveWithinRoot(missingRoot, "Artist/Album/Track.flac")
	if err == nil {
		t.Fatal("missing tenant root was accepted")
	}
	if got := PathResolutionCategory(err); got != "tenant_root_resolution" {
		t.Fatalf("missing root category = %q, want tenant_root_resolution", got)
	}
	if got := err.Error(); got != "could not resolve tenant root" {
		t.Fatalf("path error exposed unexpected detail: %q", got)
	}
}
