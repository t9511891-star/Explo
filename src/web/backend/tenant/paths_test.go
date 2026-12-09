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
