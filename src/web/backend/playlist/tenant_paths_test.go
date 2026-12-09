package playlist

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTenantDirectoryRejectsTraversalAndSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	inside := filepath.Join(root, "downloads")
	resolved, err := tenantDirectory(root, inside)
	if err != nil || resolved != inside {
		t.Fatalf("tenant path rejected: %q, %v", resolved, err)
	}

	outside := t.TempDir()
	if _, err := tenantDirectory(root, outside); err == nil {
		t.Fatal("path outside tenant root was allowed")
	}

	link := filepath.Join(root, "escape")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if _, err := tenantDirectory(root, filepath.Join(link, "downloads")); err == nil {
		t.Fatal("symlink escape was allowed")
	}
}
