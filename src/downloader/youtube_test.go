package downloader

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	cfg "explo/src/config"
	"explo/src/models"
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

func TestBuildManagedTrackPathUsesMainArtistAndAlbum(t *testing.T) {
	track := &models.Track{MainArtist: "Main Artist", Artist: "Main Artist feat. Guest", Album: "First Album", File: "01 - Song.flac"}
	got, err := buildManagedTrackPath(track)
	if err != nil { t.Fatal(err) }
	want := filepath.Join("non-curated", "Main Artist", "First Album", "01 - Song.flac")
	if got != want { t.Fatalf("got %q, want %q", got, want) }
}

func TestBuildManagedTrackPathOmitsMissingAlbum(t *testing.T) {
	track := &models.Track{Artist: "Solo Artist", File: "Song.mp3"}
	got, err := buildManagedTrackPath(track)
	if err != nil { t.Fatal(err) }
	want := filepath.Join("non-curated", "Solo Artist", "Song.mp3")
	if got != want { t.Fatalf("got %q, want %q", got, want) }
}

func TestBuildManagedTrackPathUsesArtistFallbackAndSanitizesFilename(t *testing.T) {
	track := &models.Track{Artist: "Fallback Artist", Album: "Album", File: "../../unsafe:name.flac"}
	got, err := buildManagedTrackPath(track)
	if err != nil { t.Fatal(err) }
	want := filepath.Join("non-curated", "Fallback Artist", "Album", "unsafe-name.flac")
	if got != want { t.Fatalf("got %q, want %q", got, want) }
}

func TestMoveTrackUsesManagedPathAndPreservesExistingDestination(t *testing.T) {
	root := t.TempDir()
	sourceDir := filepath.Join(root, "incoming")
	destinationDir := filepath.Join(root, "library")
	if err := os.MkdirAll(sourceDir, 0755); err != nil { t.Fatal(err) }
	if err := os.MkdirAll(destinationDir, 0755); err != nil { t.Fatal(err) }
	source := filepath.Join(sourceDir, "song.flac")
	if err := os.WriteFile(source, []byte("incoming audio"), 0644); err != nil { t.Fatal(err) }
	track := &models.Track{MainArtist: "Artist", Album: "Album", File: "song.flac"}
	if err := moveTrack(source, destinationDir, track, "", true); err != nil { t.Fatal(err) }
	destination := filepath.Join(destinationDir, "non-curated", "Artist", "Album", "song.flac")
	if got, err := os.ReadFile(destination); err != nil || string(got) != "incoming audio" { t.Fatalf("managed file mismatch: %q, %v", got, err) }
	if _, err := os.Stat(source); !os.IsNotExist(err) { t.Fatalf("source should be moved, stat error: %v", err) }

	if err := os.MkdirAll(sourceDir, 0755); err != nil { t.Fatal(err) }
	if err := os.WriteFile(source, []byte("second incoming audio"), 0644); err != nil { t.Fatal(err) }
	if err := moveTrack(source, destinationDir, track, "", true); err == nil { t.Fatal("expected refusal to overwrite existing managed track") }
	if got, err := os.ReadFile(destination); err != nil || string(got) != "incoming audio" { t.Fatalf("existing managed file was changed: %q, %v", got, err) }
	if got, err := os.ReadFile(source); err != nil || string(got) != "second incoming audio" { t.Fatalf("source should remain after refused move: %q, %v", got, err) }
}

func TestExternalDownloadersAlwaysMigrateIntoManagedStorage(t *testing.T) {
	slskd, err := NewSlskd(cfg.Slskd{}, t.TempDir()).GetConf()
	if err != nil { t.Fatal(err) }
	if !slskd.MigrateDownload { t.Fatal("Slskd downloads must be moved into managed storage") }

	lidarr, err := NewLidarr(cfg.Lidarr{}, t.TempDir()).GetConf()
	if err != nil { t.Fatal(err) }
	if !lidarr.MigrateDownload { t.Fatal("Lidarr downloads must be moved into managed storage") }
}

func TestYoutubeGetTrackReportsExistingManagedFileAsAlreadyPresent(t *testing.T) {
	root := t.TempDir()
	track := &models.Track{Title: "Example Song", Artist: "Example Artist", MainArtist: "Example Artist", Album: "Example Album"}
	track.File = getFilename(track.Title, track.Artist) + ".mp3"
	relativePath, err := buildManagedTrackPath(track)
	if err != nil { t.Fatal(err) }
	destination := filepath.Join(root, relativePath)
	if err := os.MkdirAll(filepath.Dir(destination), 0755); err != nil { t.Fatal(err) }
	if err := os.WriteFile(destination, []byte("existing audio"), 0644); err != nil { t.Fatal(err) }

	youtube := &Youtube{DownloadDir: root, Cfg: cfg.Youtube{FileExtension: "mp3"}}
	err = youtube.GetTrack(track)
	if !errors.Is(err, ErrTrackAlreadyExists) {
		t.Fatalf("got %v, want ErrTrackAlreadyExists", err)
	}
}

func TestResolveManagedPathRejectsSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	link := filepath.Join(root, "non-curated")
	if err := os.Symlink(outside, link); err != nil { t.Fatal(err) }
	if _, err := resolveManagedPath(root, filepath.Join("non-curated", "artist", "song.mp3")); err == nil {
		t.Fatal("managed path through a symlink outside the tenant root was accepted")
	}
}

func TestResolveManagedPathAllowsNewManagedDestination(t *testing.T) {
	root := t.TempDir()
	got, err := resolveManagedPath(root, filepath.Join("non-curated", "artist", "album", "song.mp3"))
	if err != nil { t.Fatal(err) }
	want := filepath.Join(root, "non-curated", "artist", "album", "song.mp3")
	if got != want { t.Fatalf("got %q, want %q", got, want) }
}

func TestBuildDownloadFilenameUsesManualBasenameAndKeepsExtension(t *testing.T) {
	track := &models.Track{Title: "Original title", Artist: "Artist", FilenameManualOverride: "Saitei Kaiwai"}
	got, err := buildDownloadFilename(track, "flac")
	if err != nil { t.Fatal(err) }
	if got != "Saitei_Kaiwai.flac" { t.Fatalf("got %q; want Saitei Kaiwai.flac", got) }
	track.FilenameManualOverride = "../outside"
	if _, err := buildDownloadFilename(track, "flac"); err == nil { t.Fatal("path traversal filename was accepted") }
	track.FilenameManualOverride = ""
	got, err = buildDownloadFilename(track, "opus")
	if err != nil { t.Fatal(err) }
	if got != "Original_title-Artist.opus" { t.Fatalf("default filename = %q", got) }
}


func TestIsHTTP403DownloadError(t *testing.T) {
	for _, tc := range []struct { name string; err error; want bool }{
		{name: "yt-dlp HTTP 403", err: errors.New("HTTP Error 403: Forbidden"), want: true},
		{name: "wrapped HTTP 403", err: fmt.Errorf("download failed: %w", errors.New("status code 403")), want: true},
		{name: "other HTTP status", err: errors.New("HTTP Error 500: Internal Server Error"), want: false},
		{name: "unrelated error", err: errors.New("no video found"), want: false},
		{name: "nil", err: nil, want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := isHTTP403DownloadError(tc.err); got != tc.want { t.Fatalf("isHTTP403DownloadError(%v) = %v, want %v", tc.err, got, tc.want) }
		})
	}
}
