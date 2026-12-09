package run

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTenantPathWithinRejectsOutsideAndSymlinkEscapes(t *testing.T) {
	root := t.TempDir()
	inside := filepath.Join(root, "config", "browser.json")
	if !tenantPathWithin(root, inside) {
		t.Fatal("path beneath tenant root should be allowed")
	}

	outside := t.TempDir()
	if tenantPathWithin(root, filepath.Join(outside, "browser.json")) {
		t.Fatal("path outside tenant root was allowed")
	}

	link := filepath.Join(root, "escape")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if tenantPathWithin(root, filepath.Join(link, "browser.json")) {
		t.Fatal("symlink escape was allowed")
	}
}

func TestReadEnvValueIgnoresCommentsAndReadsQuotedValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	content := "# YTMUSIC_AUTH_FILE=/shared/browser.json\nYTMUSIC_AUTH_FILE='/tenant/config/browser.json'\n"
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	value, ok := readEnvValue(path, "YTMUSIC_AUTH_FILE")
	if !ok || value != "/tenant/config/browser.json" {
		t.Fatalf("readEnvValue() = %q, %v", value, ok)
	}
}
