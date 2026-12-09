package config

import (
	"path/filepath"
	"testing"
)

func TestGenPlaylistDetailsDoesNotAppendPlaylistFolder(t *testing.T) {
	cfg := &Config{
		DownloadCfg: DownloadConfig{DownloadDir: "/data/"},
		ClientCfg: ClientConfig{PlaylistNFormat: "date"},
		Flags: Flags{Playlist: "daily-jams"},
	}
	cfg.GenPlaylistDetails()
	if cfg.DownloadCfg.DownloadDir != "/data/" {
		t.Fatalf("playlist name changed the download root: got %q", cfg.DownloadCfg.DownloadDir)
	}
}

func TestCommonFixesUsesTenantScopedCoverDirectory(t *testing.T) {
	dataRoot := filepath.Join(t.TempDir(), "users", "tenant-a")
	cfg := &Config{ServerCfg: ServerConfig{WebDataDir: dataRoot, TenantMode: true}}
	cfg.CommonFixes()
	want := filepath.Join(dataRoot, "cache", "covers")
	if cfg.DownloadCfg.Youtube.CoversDir != want {
		t.Fatalf("tenant cover directory = %q, want %q", cfg.DownloadCfg.Youtube.CoversDir, want)
	}
}

func TestCommonFixesPreservesLegacyCoverDirectory(t *testing.T) {
	dataRoot := filepath.Join(t.TempDir(), "config")
	cfg := &Config{ServerCfg: ServerConfig{WebDataDir: dataRoot}}
	cfg.CommonFixes()
	want := filepath.Join(filepath.Dir(dataRoot), "cache", "covers")
	if cfg.DownloadCfg.Youtube.CoversDir != want {
		t.Fatalf("legacy cover directory = %q, want %q", cfg.DownloadCfg.Youtube.CoversDir, want)
	}
}
