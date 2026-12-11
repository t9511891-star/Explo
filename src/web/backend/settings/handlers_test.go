package settings

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"explo/src/web/backend/app"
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


func TestWizardStep2PersistsAuthenticationMethodsAndRuntimeAdminAPIKey(t *testing.T) {
	envPath := filepath.Join(t.TempDir(), ".env")
	settings := NewSettings(app.Config{WebEnvPath: envPath})
	body := `{"system":"emby","url":"http://media.local:8096","auth_method":"apikey","api_key":"media-secret","admin_credentials":true,"admin_auth_method":"apikey","admin_system_username":"media-admin","admin_api_key":"admin-secret"}`
	req := httptest.NewRequest(http.MethodPost, "/api/ui/wizard/step2", strings.NewReader(body))
	response := httptest.NewRecorder()

	settings.HandleWizardStep2(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("wizard step 2 returned %d: %s", response.Code, response.Body.String())
	}

	data, err := os.ReadFile(envPath)
	if err != nil {
		t.Fatal(err)
	}
	contents := string(data)
	for _, expected := range []string{
		"SYSTEM_AUTH_METHOD=apikey",
		"ADMIN_SYSTEM_AUTH_METHOD=apikey",
		"API_KEY=media-secret",
		"ADMIN_API_KEY=admin-secret",
	} {
		if !strings.Contains(contents, expected) {
			t.Errorf("saved wizard configuration is missing %q: %s", expected, contents)
		}
	}
	if strings.Contains(contents, "ADMIN_SYSTEM_APIKEY=") {
		t.Fatalf("wizard wrote an admin API key under a name the runtime does not read: %s", contents)
	}

	disableBody := `{"system":"","admin_credentials":false,"admin_auth_method":"password"}`
	disableRequest := httptest.NewRequest(http.MethodPost, "/api/ui/wizard/step2", strings.NewReader(disableBody))
	disableResponse := httptest.NewRecorder()
	settings.HandleWizardStep2(disableResponse, disableRequest)
	if disableResponse.Code != http.StatusOK {
		t.Fatalf("disabling optional administrator credentials returned %d: %s", disableResponse.Code, disableResponse.Body.String())
	}
	cleared, err := os.ReadFile(envPath)
	if err != nil {
		t.Fatal(err)
	}
	clearedValues := settings.ParseEnvText(string(cleared))
	for _, key := range []string{"ADMIN_SYSTEM_USERNAME", "ADMIN_API_KEY", "ADMIN_SYSTEM_PASSWORD"} {
		if clearedValues[key] != "" {
			t.Fatalf("disabled administrator credential %q was retained: %s", key, cleared)
		}
	}
}

func TestWizardStep2RejectsUnsupportedAuthenticationMethod(t *testing.T) {
	envPath := filepath.Join(t.TempDir(), ".env")
	settings := NewSettings(app.Config{WebEnvPath: envPath})
	body := `{"system":"plex","url":"http://media.local:32400","auth_method":"token"}`
	req := httptest.NewRequest(http.MethodPost, "/api/ui/wizard/step2", strings.NewReader(body))
	response := httptest.NewRecorder()

	settings.HandleWizardStep2(response, req)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("unsupported auth method returned %d, want %d", response.Code, http.StatusBadRequest)
	}
}
