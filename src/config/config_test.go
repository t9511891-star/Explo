package config

import "testing"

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
