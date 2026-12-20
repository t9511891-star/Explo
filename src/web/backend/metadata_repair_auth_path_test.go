package backend

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTenantYTMusicAuthPathUsesAccountPrivateConfig(t *testing.T) {
	root := t.TempDir()
	first := filepath.Join(root, "account-a")
	second := filepath.Join(root, "account-b")
	for _, dataRoot := range []string{first, second} {
		if err := os.MkdirAll(filepath.Join(dataRoot, "config"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	firstPath, err := tenantYTMusicAuthPath(first)
	if err != nil {
		t.Fatalf("resolve first account auth path: %v", err)
	}
	secondPath, err := tenantYTMusicAuthPath(second)
	if err != nil {
		t.Fatalf("resolve second account auth path: %v", err)
	}
	if firstPath != filepath.Join(first, "config", "browser.json") {
		t.Fatalf("unexpected first account auth path: %q", firstPath)
	}
	if secondPath != filepath.Join(second, "config", "browser.json") {
		t.Fatalf("unexpected second account auth path: %q", secondPath)
	}
	if firstPath == secondPath {
		t.Fatal("different accounts resolved to the same authentication file")
	}
}

func TestTenantYTMusicAuthPathRejectsSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	dataRoot := filepath.Join(root, "account")
	outside := filepath.Join(root, "outside")
	if err := os.MkdirAll(dataRoot, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dataRoot, "config")); err != nil {
		t.Fatal(err)
	}
	if _, err := tenantYTMusicAuthPath(dataRoot); err == nil {
		t.Fatal("tenant authentication path accepted a symlink escape")
	}
}
