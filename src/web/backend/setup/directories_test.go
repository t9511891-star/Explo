package setup

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestMusicFolderSlug(t *testing.T) {
	tests := map[string]string{
		"Tim": "tim",
		"Jane Doe": "jane-doe",
		"  Jane   Doe  ": "jane-doe",
		"jane-doe": "jane-doe",
		"Jane+Doe": "jane-doe",
	}
	for input, want := range tests {
		got, err := musicFolderSlug(input)
		if err != nil { t.Fatalf("musicFolderSlug(%q): %v", input, err) }
		if got != want { t.Errorf("musicFolderSlug(%q) = %q, want %q", input, got, want) }
	}
	for _, input := range []string{"", "../outside", "user/name", ".", ".."} {
		if _, err := musicFolderSlug(input); err == nil {
			t.Errorf("musicFolderSlug(%q) unexpectedly succeeded", input)
		}
	}
}

func TestCreateUserMusicDirectoriesCreatesManagedFolders(t *testing.T) {
	base := t.TempDir()
	manager := FilesystemDirectories{AllowedMusicRoots: []string{base}}
	root, err := manager.CreateUserMusicDirectories(context.Background(), "Jane Doe")
	if err != nil { t.Fatal(err) }
	if want := filepath.Join(base, "jane-doe"); root != want {
		t.Fatalf("music root = %q, want %q", root, want)
	}
	for _, name := range []string{"curated", "non-curated"} {
		info, err := os.Lstat(filepath.Join(root, name))
		if err != nil { t.Fatalf("missing %s folder: %v", name, err) }
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			t.Fatalf("%s is not a real directory", name)
		}
	}
}
