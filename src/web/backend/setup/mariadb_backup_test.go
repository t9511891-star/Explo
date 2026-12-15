package setup

import (
	"os"
	"path/filepath"
	"strings"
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


func TestRewriteDumpDatabaseTargetsOnlyDatabaseSelection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tenant.sql")
	dump := "-- Current Database: `source_db`\nUSE `source_db`;\nINSERT INTO settings VALUES ('USE `source_db`;');\n"
	if err := os.WriteFile(path, []byte(dump), 0600); err != nil {
		t.Fatal(err)
	}
	if err := rewriteDumpDatabase(path, "source_db", "verify_db"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	expected := "USE \x60verify_db\x60;\n-- Current Database: \x60source_db\x60\nUSE \x60verify_db\x60;\nINSERT INTO settings VALUES ('USE \x60source_db\x60;');\n"
	if string(got) != expected {
		t.Fatalf("rewritten dump mismatch:\n%s", got)
	}
}

func TestRewriteDumpDatabaseAddsTargetWhenSourceSelectionMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tenant.sql")
	if err := os.WriteFile(path, []byte("CREATE TABLE example (id INT);\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := rewriteDumpDatabase(path, "source_db", "verify_db"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(got), "USE \x60verify_db\x60;\n") {
		t.Fatalf("target database selection was not prepended: %s", got)
	}
}

func TestWriteClientDefaultsEscapesOptionInjection(t *testing.T) {
	path, err := writeClientDefaults("tenant", "secret\nmalicious=1", "127.0.0.1", "3306")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) { t.Errorf("remove temporary MariaDB defaults file: %v", err) } }()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("option file permissions = %o, want 600", info.Mode().Perm())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "\nmalicious=1") {
		t.Fatalf("credential injected a new option line: %s", data)
	}
	if !strings.Contains(string(data), "password=\"secret\\nmalicious=1\"") {
		t.Fatalf("password was not safely quoted: %s", data)
	}
}
