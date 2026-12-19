package settings

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"explo/src/web/backend/app"
	"explo/src/web/backend/tenant"
)

func TestStripTenantReservedConfigKeys(t *testing.T) {
	input := []byte("# personal settings\nLISTENBRAINZ_USER_TOKEN=private-token\nexport\tWEB_UI=true\nWEB_ENV_PATH=/shared/.env\nCONTROL_DB_DSN=user:password@tcp(db:3306)/control\nYTDLP_PATH=/tenant/bin/yt-dlp\nFFMPEG_PATH=/tenant/bin/ffmpeg\nEXPLO_TENANT_MODE=true\nADMIN_SYSTEM_USERNAME=server-admin\nADMIN_SYSTEM_PASSWORD=server-secret\nADMIN_API_KEY=server-api-key\nDOWNLOAD_DIR=/music/alice\n")
	got := string(stripTenantReservedConfigKeys(input))
	for _, forbidden := range []string{"WEB_UI=", "WEB_ENV_PATH=", "CONTROL_DB_DSN=", "YTDLP_PATH=", "FFMPEG_PATH=", "EXPLO_TENANT_MODE=", "ADMIN_SYSTEM_USERNAME=", "ADMIN_SYSTEM_PASSWORD=", "ADMIN_API_KEY=", "LISTENBRAINZ_USER_TOKEN=", "YTMUSIC_AUTH_FILE=", "DOWNLOAD_DIR=", "PLAYLIST_DIR=", "COOKIES_PATH=", "SLSKD_DIR=", "LIDARR_DIR="} {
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


func TestPersonalWizardCannotSaveServerAdminCredentials(t *testing.T) {
	envPath := filepath.Join(t.TempDir(), ".env")
	settings := NewSettings(app.Config{WebEnvPath: envPath})
	body := `{"system":"emby","url":"http://media.local:8096","auth_method":"apikey","api_key":"media-secret","admin_credentials":true,"admin_auth_method":"apikey","admin_system_username":"media-admin","admin_api_key":"admin-secret"}`
	response := httptest.NewRecorder()
	settings.HandleWizardStep2(response, httptest.NewRequest(http.MethodPost, "/api/ui/wizard/step2", strings.NewReader(body)))
	if response.Code != http.StatusOK { t.Fatalf("personal wizard returned %d: %s", response.Code, response.Body.String()) }
	data, err := os.ReadFile(envPath)
	if err != nil { t.Fatal(err) }
	values := settings.ParseEnvText(string(data))
	if values["SYSTEM_AUTH_METHOD"] != "apikey" || values["API_KEY"] != "media-secret" { t.Fatalf("personal media credentials were not saved: %#v", values) }
	for _, key := range []string{"ADMIN_SYSTEM_USERNAME", "ADMIN_SYSTEM_PASSWORD", "ADMIN_API_KEY"} {
		if values[key] != "" { t.Fatalf("personal wizard saved server credential %q", key) }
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

func TestHandleGetConfigNeverReturnsCredentialValues(t *testing.T) {
	envPath := filepath.Join(t.TempDir(), ".env")
	content := "LISTENBRAINZ_USER=listener\nLISTENBRAINZ_USER_TOKEN=private-listenbrainz-token\nSYSTEM_PASSWORD=private-media-password\nAPI_KEY=private-api-key\n"
	if err := os.WriteFile(envPath, []byte(content), 0600); err != nil { t.Fatal(err) }
	settings := NewSettings(app.Config{WebEnvPath: envPath})
	response := httptest.NewRecorder()
	settings.HandleGetConfig(response, httptest.NewRequest(http.MethodGet, "/api/ui/config", nil))
	if response.Code != http.StatusOK { t.Fatalf("config returned %d", response.Code) }
	body := response.Body.String()
	for _, secret := range []string{"private-listenbrainz-token", "private-media-password", "private-api-key"} {
		if strings.Contains(body, secret) { t.Fatalf("settings API exposed secret %q: %s", secret, body) }
	}
	for _, flag := range []string{"LISTENBRAINZ_USER_TOKEN_CONFIGURED", "LISTENBRAINZ_TOKEN_CONFIGURED", "SYSTEM_PASSWORD_CONFIGURED", "API_KEY_CONFIGURED"} {
		if !strings.Contains(body, flag) { t.Fatalf("settings API did not report configured state %q: %s", flag, body) }
	}
}

func TestHandleSaveConfigValuesPreservesWriteOnlySecretsAndAllowsExplicitClear(t *testing.T) {
	envPath := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(envPath, []byte("SYSTEM_PASSWORD=keep-this-secret\nFRESH_RELEASES_DAYS=30\n"), 0600); err != nil { t.Fatal(err) }
	settings := NewSettings(app.Config{WebEnvPath: envPath})

	save := httptest.NewRecorder()
	settings.HandleSaveConfigValues(save, httptest.NewRequest(http.MethodPost, "/api/ui/config/values", strings.NewReader(`{"values":{"FRESH_RELEASES_DAYS":"45","SYSTEM_PASSWORD":"","ENRICH_TRACK_METADATA":"true","SUFFIX_REMOVAL":"- Single, - EP"}}`)))
	if save.Code != http.StatusOK { t.Fatalf("save returned %d: %s", save.Code, save.Body.String()) }
	data, err := os.ReadFile(envPath)
	if err != nil { t.Fatal(err) }
	values := settings.ParseEnvText(string(data))
	if values["SYSTEM_PASSWORD"] != "keep-this-secret" || values["FRESH_RELEASES_DAYS"] != "45" || values["ENRICH_TRACK_METADATA"] != "true" || values["SUFFIX_REMOVAL"] != "- Single, - EP" {
		t.Fatalf("write-only secret was lost or setting was not updated: %#v", values)
	}

	clear := httptest.NewRecorder()
	settings.HandleSaveConfigValues(clear, httptest.NewRequest(http.MethodPost, "/api/ui/config/values", strings.NewReader(`{"clear":["SYSTEM_PASSWORD"]}`)))
	if clear.Code != http.StatusOK { t.Fatalf("clear returned %d: %s", clear.Code, clear.Body.String()) }
	data, err = os.ReadFile(envPath)
	if err != nil { t.Fatal(err) }
	if settings.ParseEnvText(string(data))["SYSTEM_PASSWORD"] != "" {
		t.Fatal("explicit credential clear did not remove the secret")
	}
}

func TestHandleSaveConfigValuesRejectsReservedPathsAndInvalidValues(t *testing.T) {
	envPath := filepath.Join(t.TempDir(), ".env")
	settings := NewSettings(app.Config{WebEnvPath: envPath})
	for _, body := range []string{
		`{"values":{"DOWNLOAD_DIR":"/music/other-user"}}`,
		`{"values":{"FRESH_RELEASES_DAYS":"0"}}`,
		`{"values":{"ENRICH_TRACK_METADATA":"not-a-bool"}}`,
	} {
		response := httptest.NewRecorder()
		settings.HandleSaveConfigValues(response, httptest.NewRequest(http.MethodPost, "/api/ui/config/values", strings.NewReader(body)))
		if response.Code != http.StatusForbidden && response.Code != http.StatusBadRequest {
			t.Fatalf("invalid settings request returned %d: %s", response.Code, response.Body.String())
		}
	}
}

func TestTenantWizardRequiresMediaServerIntegration(t *testing.T) {
	settings := NewSettings(app.Config{WebEnvPath: filepath.Join(t.TempDir(), ".env")})
	request := httptest.NewRequest(http.MethodPost, "/api/ui/wizard/step2", strings.NewReader(`{"system":""}`))
	request = request.WithContext(tenant.WithRequestScope(request.Context()))
	response := httptest.NewRecorder()

	settings.HandleWizardStep2(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("tenant wizard allowed media-server setup to be skipped: %d %s", response.Code, response.Body.String())
	}
}

func TestServerMediaAdminSettingsAreWriteOnlyAndCanBeCleared(t *testing.T) {
	envPath := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(envPath, []byte("ADMIN_SYSTEM_USERNAME=navidrome-admin\nADMIN_SYSTEM_PASSWORD=server-secret\n"), 0600); err != nil { t.Fatal(err) }
	settings := NewSettings(app.Config{WebEnvPath: envPath})

	get := httptest.NewRecorder()
	settings.HandleGetServerMediaAdmin(get, httptest.NewRequest(http.MethodGet, "/api/ui/admin/server-media", nil))
	if get.Code != http.StatusOK { t.Fatalf("get returned %d", get.Code) }
	if strings.Contains(get.Body.String(), "server-secret") || !strings.Contains(get.Body.String(), "navidrome-admin") || !strings.Contains(get.Body.String(), `"password_configured":true`) {
		t.Fatalf("server settings response exposed a secret or omitted configured state: %s", get.Body.String())
	}

	save := httptest.NewRecorder()
	settings.HandleSaveServerMediaAdmin(save, httptest.NewRequest(http.MethodPost, "/api/ui/admin/server-media", strings.NewReader(`{"username":"navidrome-admin","password":""}`)))
	if save.Code != http.StatusNoContent { t.Fatalf("save returned %d: %s", save.Code, save.Body.String()) }
	data, err := os.ReadFile(envPath)
	if err != nil { t.Fatal(err) }
	values := settings.ParseEnvText(string(data))
	if values["ADMIN_SYSTEM_USERNAME"] != "navidrome-admin" || values["ADMIN_SYSTEM_PASSWORD"] != "server-secret" {
		t.Fatalf("blank password did not preserve the server secret: %#v", values)
	}

	clear := httptest.NewRecorder()
	settings.HandleSaveServerMediaAdmin(clear, httptest.NewRequest(http.MethodPost, "/api/ui/admin/server-media", strings.NewReader(`{"clear":true}`)))
	if clear.Code != http.StatusNoContent { t.Fatalf("clear returned %d: %s", clear.Code, clear.Body.String()) }
	data, err = os.ReadFile(envPath)
	if err != nil { t.Fatal(err) }
	values = settings.ParseEnvText(string(data))
	if values["ADMIN_SYSTEM_USERNAME"] != "" || values["ADMIN_SYSTEM_PASSWORD"] != "" { t.Fatalf("server credentials were not cleared: %#v", values) }
}

func TestServerMediaAdminRequiresUsernameAndPasswordPair(t *testing.T) {
	envPath := filepath.Join(t.TempDir(), ".env")
	settings := NewSettings(app.Config{WebEnvPath: envPath})
	for _, body := range []string{`{"username":"navidrome-admin"}`, `{"password":"secret"}`} {
		response := httptest.NewRecorder()
		settings.HandleSaveServerMediaAdmin(response, httptest.NewRequest(http.MethodPost, "/api/ui/admin/server-media", strings.NewReader(body)))
		if response.Code != http.StatusBadRequest { t.Fatalf("invalid credentials payload %s returned %d", body, response.Code) }
	}
}


func TestHandleSaveConfigValuesRejectsNavidromeAPIKeyAuthentication(t *testing.T) {
	envPath := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(envPath, []byte("EXPLO_SYSTEM=subsonic\n"), 0600); err != nil { t.Fatal(err) }
	settings := NewSettings(app.Config{WebEnvPath: envPath})
	response := httptest.NewRecorder()
	body := `{"values":{"ADMIN_SYSTEM_AUTH_METHOD":"apikey"}}`
	settings.HandleSaveConfigValues(response, httptest.NewRequest(http.MethodPost, "/api/ui/config/values", strings.NewReader(body)))
	if response.Code != http.StatusForbidden {
		t.Fatalf("personal settings accepted a server administrator credential, returned %d", response.Code)
	}
}

func TestFolderRepairExclusionsCanBeSavedAndRejectTraversal(t *testing.T) {
	envPath:=filepath.Join(t.TempDir(),".env")
	settings:=NewSettings(app.Config{WebEnvPath:envPath})
	valid:=httptest.NewRecorder()
	settings.HandleSaveConfigValues(valid,httptest.NewRequest(http.MethodPost,"/api/ui/config/values",strings.NewReader(`{"values":{"FOLDER_REPAIR_EXCLUSIONS":"curated/Artist/Live, non-curated/Artist/Compilations"}}`)))
	if valid.Code!=http.StatusOK{t.Fatalf("valid exclusions returned %d: %s",valid.Code,valid.Body.String())}
	data,err:=os.ReadFile(envPath);if err!=nil{t.Fatal(err)}
	if !strings.Contains(string(data),"FOLDER_REPAIR_EXCLUSIONS="){t.Fatal("folder exclusions were not persisted")}
	for _,value:=range []string{"../outside","curated/../outside","/absolute/path","Artist/Album"}{
		response:=httptest.NewRecorder()
		body:=`{"values":{"FOLDER_REPAIR_EXCLUSIONS":"`+value+`"}}`
		settings.HandleSaveConfigValues(response,httptest.NewRequest(http.MethodPost,"/api/ui/config/values",strings.NewReader(body)))
		if response.Code!=http.StatusBadRequest{t.Fatalf("unsafe exclusion %q returned %d",value,response.Code)}
	}
}
