package settings

import (
	"strings"
	"testing"
)

func TestStripTenantReservedConfigKeys(t *testing.T) {
	input := []byte("# personal settings\nLISTENBRAINZ_USER_TOKEN=private-token\nexport\tWEB_UI=true\nWEB_ENV_PATH=/shared/.env\nCONTROL_DB_DSN=user:password@tcp(db:3306)/control\nYTDLP_PATH=/tenant/bin/yt-dlp\nFFMPEG_PATH=/tenant/bin/ffmpeg\nEXPLO_TENANT_MODE=true\nDOWNLOAD_DIR=/music/alice\n")
	got := string(stripTenantReservedConfigKeys(input))
	for _, forbidden := range []string{"WEB_UI=", "WEB_ENV_PATH=", "CONTROL_DB_DSN=", "YTDLP_PATH=", "FFMPEG_PATH=", "EXPLO_TENANT_MODE=", "LISTENBRAINZ_USER_TOKEN=", "YTMUSIC_AUTH_FILE=", "DOWNLOAD_DIR=", "PLAYLIST_DIR=", "COOKIES_PATH=", "SLSKD_DIR=", "LIDARR_DIR="} {
		if strings.Contains(got, forbidden) {
			t.Fatalf("tenant config still contains server-controlled key %q: %s", forbidden, got)
		}
	}
	for _, preserved := range []string{"# personal settings"} {
		if !strings.Contains(got, preserved) {
			t.Fatalf("tenant config lost personal value %q: %s", preserved, got)
		}
	}
	if strings.Contains(got, "private-token") {
		t.Fatalf("tenant config exposed a saved credential: %s", got)
	}
}
