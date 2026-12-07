package downloader

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReserveOutputFileDoesNotOverwriteExistingFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "existing.mp3")
	original := []byte("keep this existing audio file")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}

	_, err := reserveOutputFile(path)
	if !os.IsExist(err) {
		t.Fatalf("expected existing-file error, got %v", err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(original) {
		t.Fatalf("existing file was changed: got %q", got)
	}
}

func TestReserveOutputFileCleanup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "new-track.mp3")

	cleanup, err := reserveOutputFile(path)
	if err != nil {
		t.Fatalf("reserveOutputFile returned error: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expected reserved file to exist: %v", err)
	}

	cleanup(false)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected failed reservation to be removed, got %v", err)
	}
}

func TestReserveOutputFileKeepsSuccessfulFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "saved-track.mp3")

	cleanup, err := reserveOutputFile(path)
	if err != nil {
		t.Fatalf("reserveOutputFile returned error: %v", err)
	}
	if err := os.WriteFile(path, []byte("audio"), 0644); err != nil {
		t.Fatal(err)
	}

	cleanup(true)
	if data, err := os.ReadFile(path); err != nil || string(data) != "audio" {
		t.Fatalf("successful output was not preserved: data=%q err=%v", data, err)
	}
}
