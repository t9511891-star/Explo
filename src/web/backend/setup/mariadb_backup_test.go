package setup

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPruneBackupSnapshotsKeepsCurrentAndRecentFiles(t *testing.T) {
	dir := t.TempDir()
	oldSnapshot := filepath.Join(dir, "backup-old.sql")
	recentSnapshot := filepath.Join(dir, "backup-recent.sql")
	current := filepath.Join(dir, "current.sql")
	unrelated := filepath.Join(dir, "notes.txt")
	for path, data := range map[string]string{
		oldSnapshot: "old",
		recentSnapshot: "recent",
		current: "current",
		unrelated: "notes",
	} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(oldSnapshot, old, old); err != nil {
		t.Fatal(err)
	}
	if err := pruneBackupSnapshots(dir, time.Now().Add(-24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(oldSnapshot); !os.IsNotExist(err) {
		t.Fatal("old backup snapshot was not pruned")
	}
	for _, path := range []string{recentSnapshot, current, unrelated} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("expected file to be retained: %s: %v", path, err)
		}
	}
}

func TestCopyBackupAtomicReplacesCurrentFile(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "snapshot.sql")
	destination := filepath.Join(dir, "current.sql")
	if err := os.WriteFile(source, []byte("verified dump"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(destination, []byte("old dump"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := copyBackupAtomic(source, destination); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(destination)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "verified dump" {
		t.Fatalf("current backup = %q", got)
	}
}
