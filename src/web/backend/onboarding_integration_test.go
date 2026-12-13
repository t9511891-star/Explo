package backend

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"explo/src/config"
	"explo/src/web/backend/auth"

	mysql "github.com/go-sql-driver/mysql"
)

func TestFirstRunOnboardingHTTPFlow(t *testing.T) {
	dsn := os.Getenv("TEST_MARIADB_DSN")
	if dsn == "" {
		t.Skip("TEST_MARIADB_DSN is not configured")
	}
	dsn = isolatedBackendTestDSN(t, dsn, "explo_test_onboarding")
	installBackendTestProvisioningRoutines(t, dsn)

	root := t.TempDir()
	storageRoot := filepath.Join(root, "storage")
	musicBase := filepath.Join(root, "music")
	if err := os.MkdirAll(storageRoot, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(musicBase, 0700); err != nil {
		t.Fatal(err)
	}

	var masterKey [32]byte
	for i := range masterKey {
		masterKey[i] = byte(i + 1)
	}
	s := NewServer(config.ServerConfig{
		Enabled: true,
		TenantMode: true,
		Port: ":0",
		WebDataDir: filepath.Join(root, "global-config"),
		WebEnvPath: filepath.Join(root, "global.env"),
		ControlDBDSN: dsn,
		ProvisionerDSN: dsn,
		StorageRoot: storageRoot,
		AllowedMusicRoots: musicBase,
		TenantMasterKey: base64.StdEncoding.EncodeToString(masterKey[:]),
		BackupRetentionDays: 30,
		CacheSizeMB: 50,
	})
	if s.startupErr != nil {
		t.Fatalf("server initialization failed: %v", s.startupErr)
	}
	if s.persistentAuth == nil || s.setupHandler == nil || s.adminDB == nil {
		t.Fatal("persistent authentication and tenant provisioning were not initialized")
	}
	s.setupHandler.Service.Backups = integrationBackupVerifier{}

	var createdUserIDs []string
	t.Cleanup(func() {
		for _, userID := range createdUserIDs {
			database, writeUser, readUser, err := setupTenantIdentifiers(userID)
			if err == nil {
				if _, dropErr := s.adminDB.Exec("DROP DATABASE IF EXISTS " + database); dropErr != nil {
					t.Errorf("drop test tenant database: %v", dropErr)
				}
				if _, dropErr := s.adminDB.Exec("DROP USER IF EXISTS '" + writeUser + "'@'%'"); dropErr != nil {
					t.Errorf("drop test tenant write account: %v", dropErr)
				}
				if _, dropErr := s.adminDB.Exec("DROP USER IF EXISTS '" + readUser + "'@'%'"); dropErr != nil {
					t.Errorf("drop test tenant read account: %v", dropErr)
				}
			}
			if _, deleteErr := s.controlDB.Exec("DELETE FROM sessions WHERE user_id = ?", userID); deleteErr != nil {
				t.Errorf("delete test user sessions: %v", deleteErr)
			}
			if _, deleteErr := s.controlDB.Exec("DELETE FROM tenant_allocations WHERE user_id = ?", userID); deleteErr != nil {
				t.Errorf("delete test tenant allocation: %v", deleteErr)
			}
			if _, deleteErr := s.controlDB.Exec("DELETE FROM users WHERE id = ?", userID); deleteErr != nil {
				t.Errorf("delete test user account: %v", deleteErr)
			}
		}
		_ = s.Shutdown(context.Background())
	})

	// First launch: create the administrator through the same public endpoint
	// used by the browser, then continue with the session it establishes.
	firstAdminForm := url.Values{
		"username": {"onboarding_admin"},
		"password": {"administrator-password"},
	}.Encode()
	firstAdminResponse := serveOnboardingRequest(s, http.MethodPost, "/api/ui/setup/first-admin", firstAdminForm, "application/x-www-form-urlencoded")
	if firstAdminResponse.Code != http.StatusOK {
		t.Fatalf("first administrator creation failed: %d %s", firstAdminResponse.Code, firstAdminResponse.Body.String())
	}
	adminToken, adminCSRF := onboardingCookies(t, firstAdminResponse)
	var adminUserID string
	if err := s.controlDB.QueryRowContext(context.Background(), "SELECT id FROM users WHERE username = ?", "onboarding_admin").Scan(&adminUserID); err != nil {
		t.Fatal(err)
	}
	createdUserIDs = append(createdUserIDs, adminUserID)
	var adminStatus struct {
		Role string `json:"role"`
	}
	adminAuthResponse := serveTenantRequest(s, adminToken, adminCSRF, http.MethodGet, "/api/ui/auth/status", "")
	if adminAuthResponse.Code != http.StatusOK {
		t.Fatalf("new administrator session is not authenticated: %d %s", adminAuthResponse.Code, adminAuthResponse.Body.String())
	}
	if err := json.Unmarshal(adminAuthResponse.Body.Bytes(), &adminStatus); err != nil {
		t.Fatal(err)
	}
	if adminStatus.Role != "admin" {
		t.Fatalf("first account role = %q, want admin", adminStatus.Role)
	}

	// The administrator creates an ordinary account in the management UI.
	createUserBody := `{"username":"Jane Doe","temporary_password":"temporary-password"}`
	createUserResponse := serveTenantRequest(s, adminToken, adminCSRF, http.MethodPost, "/api/ui/admin/users", createUserBody)
	if createUserResponse.Code != http.StatusCreated {
		t.Fatalf("administrator could not create a user: %d %s", createUserResponse.Code, createUserResponse.Body.String())
	}
	var user auth.ManagedAccount
	if err := json.Unmarshal(createUserResponse.Body.Bytes(), &user); err != nil {
		t.Fatal(err)
	}
	if user.ID == "" || user.Username != "jane doe" || user.Role != "user" {
		t.Fatalf("unexpected managed account response: %#v", user)
	}
	createdUserIDs = append(createdUserIDs, user.ID)

	// Names that normalize to the same music-folder slug must be rejected
	// before the duplicate account can be created.
	collisionResponse := serveTenantRequest(s, adminToken, adminCSRF, http.MethodPost, "/api/ui/admin/users", `{"username":"jane-doe","temporary_password":"temporary-password-two"}`)
	if collisionResponse.Code != http.StatusUnprocessableEntity || !strings.Contains(collisionResponse.Body.String(), "another account already uses the same music-folder name") {
		t.Fatalf("administrator was not warned about a colliding music-folder name: %d %s", collisionResponse.Code, collisionResponse.Body.String())
	}

	// Provision the tenant through the administrator-only endpoint.
	provisionResponse := serveTenantRequest(s, adminToken, adminCSRF, http.MethodPost, "/api/ui/admin/users/provision", `{"user_id":"`+user.ID+`"}`)
	if provisionResponse.Code != http.StatusOK || !strings.Contains(provisionResponse.Body.String(), `"state":"ready"`) {
		t.Fatalf("administrator could not provision the user's private environment: %d %s", provisionResponse.Code, provisionResponse.Body.String())
	}
	musicRoot := filepath.Join(musicBase, "jane-doe")
	for _, folder := range []string{"curated", "non-curated"} {
		info, err := os.Stat(filepath.Join(musicRoot, folder))
		if err != nil || !info.IsDir() {
			t.Fatalf("provisioned %s folder is missing: info=%v err=%v", folder, info, err)
		}
	}

	// First login must force the temporary password to be changed before any
	// personal configuration endpoint can be used.
	loginForm := url.Values{
		"username": {"Jane Doe"},
		"password": {"temporary-password"},
	}.Encode()
	loginResponse := serveOnboardingRequest(s, http.MethodPost, "/api/ui/login", loginForm, "application/x-www-form-urlencoded")
	if loginResponse.Code != http.StatusOK {
		t.Fatalf("user could not sign in with temporary password: %d %s", loginResponse.Code, loginResponse.Body.String())
	}
	userToken, userCSRF := onboardingCookies(t, loginResponse)
	statusResponse := serveTenantRequest(s, userToken, userCSRF, http.MethodGet, "/api/ui/auth/status", "")
	if statusResponse.Code != http.StatusOK || !strings.Contains(statusResponse.Body.String(), `"must_change_password":true`) {
		t.Fatalf("temporary-password state was not enforced: %d %s", statusResponse.Code, statusResponse.Body.String())
	}
	if got := serveTenantRequest(s, userToken, userCSRF, http.MethodGet, "/api/ui/config", "").Code; got != http.StatusForbidden {
		t.Fatalf("user accessed personal setup before changing temporary password: %d", got)
	}
	passwordChange := serveTenantRequest(s, userToken, userCSRF, http.MethodPost, "/api/ui/account/password", `{"password":"permanent-password"}`)
	if passwordChange.Code != http.StatusNoContent {
		t.Fatalf("temporary password could not be changed: %d %s", passwordChange.Code, passwordChange.Body.String())
	}

	// The user signs in again and completes all four wizard stages while
	// deliberately skipping every optional integration.
	loginForm = url.Values{
		"username": {"Jane Doe"},
		"password": {"permanent-password"},
	}.Encode()
	loginResponse = serveOnboardingRequest(s, http.MethodPost, "/api/ui/login", loginForm, "application/x-www-form-urlencoded")
	if loginResponse.Code != http.StatusOK {
		t.Fatalf("user could not sign in after changing password: %d %s", loginResponse.Code, loginResponse.Body.String())
	}
	userToken, userCSRF = onboardingCookies(t, loginResponse)

	step1 := serveTenantRequest(s, userToken, userCSRF, http.MethodPost, "/api/ui/wizard/step1", `{"user":"","userToken":"","playlists":[],"discovery_mode":"playlist"}`)
	if step1.Code != http.StatusOK {
		t.Fatalf("user could not skip optional discovery: %d %s", step1.Code, step1.Body.String())
	}
	step2 := serveTenantRequest(s, userToken, userCSRF, http.MethodPost, "/api/ui/wizard/step2", `{"system":"subsonic","url":"http://navidrome.test","username":"jane","password":"navidrome-user-password","auth_method":"password","admin_credentials":false,"admin_auth_method":"password"}`)
	if step2.Code != http.StatusOK {
		t.Fatalf("user could not configure required media-system integration: %d %s", step2.Code, step2.Body.String())
	}
	step3 := serveTenantRequest(s, userToken, userCSRF, http.MethodPost, "/api/ui/wizard/step3", `{"download_services":[]}`)
	if step3.Code != http.StatusOK {
		t.Fatalf("user could not skip optional download providers and finish setup: %d %s", step3.Code, step3.Body.String())
	}

	configResponse := serveTenantRequest(s, userToken, userCSRF, http.MethodGet, "/api/ui/config", "")
	if configResponse.Code != http.StatusOK {
		t.Fatalf("completed user could not load personal settings: %d %s", configResponse.Code, configResponse.Body.String())
	}
	var configPayload struct {
		Values map[string]string `json:"values"`
	}
	if err := json.Unmarshal(configResponse.Body.Bytes(), &configPayload); err != nil {
		t.Fatal(err)
	}
	if configPayload.Values["WIZARD_COMPLETE"] != "true" {
		t.Fatalf("wizard completion was not persisted: %#v", configPayload.Values)
	}
	for _, privateValue := range []string{musicRoot, "browser.json", "DATABASE", "temporary-password"} {
		if strings.Contains(configResponse.Body.String(), privateValue) {
			t.Fatalf("personal config response exposed private setup detail %q", privateValue)
		}
	}
	setupStatus := serveTenantRequest(s, userToken, userCSRF, http.MethodGet, "/api/ui/setup-status", "")
	if setupStatus.Code != http.StatusOK || !strings.Contains(setupStatus.Body.String(), `"initial_setup_done":true`) {
		t.Fatalf("completed user setup status is incorrect: %d %s", setupStatus.Code, setupStatus.Body.String())
	}
	if got := serveTenantRequest(s, userToken, userCSRF, http.MethodGet, "/api/ui/run/status", "").Code; got != http.StatusOK {
		t.Fatalf("completed user could not enter the normal Explo application: %d", got)
	}

	envPath := filepath.Join(storageRoot, "users", user.ID, "config", ".env")
	envData, err := os.ReadFile(envPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(envData), "DOWNLOAD_DIR="+musicRoot) {
		t.Fatalf("tenant download folder was not assigned automatically: %s", envData)
	}
}

func serveOnboardingRequest(s *Server, method, path, body, contentType string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	response := httptest.NewRecorder()
	s.server.Handler.ServeHTTP(response, request)
	return response
}

func onboardingCookies(t *testing.T, response *httptest.ResponseRecorder) (string, string) {
	t.Helper()
	var session, csrf string
	for _, cookie := range response.Result().Cookies() {
		switch cookie.Name {
		case auth.DefaultSessionCookie:
			session = cookie.Value
		case "explo_csrf":
			csrf = cookie.Value
		}
	}
	if session == "" || csrf == "" {
		t.Fatalf("authentication response did not set session and CSRF cookies: %#v", response.Result().Cookies())
	}
	return session, csrf
}


 
func isolatedBackendTestDSN(t *testing.T, baseDSN, databaseName string) string {
	t.Helper()
	parsed, err := mysql.ParseDSN(baseDSN)
	if err != nil {
		t.Fatalf("parse test MariaDB DSN: %v", err)
	}
	adminConfig := *parsed
	adminConfig.DBName = ""
	adminDB, err := sql.Open("mysql", adminConfig.FormatDSN())
	if err != nil {
		t.Fatalf("open test MariaDB administrator connection: %v", err)
	}
	if err := adminDB.Ping(); err != nil {
		_ = adminDB.Close()
		t.Fatalf("connect to test MariaDB: %v", err)
	}
	if _, err := adminDB.Exec("DROP DATABASE IF EXISTS `" + databaseName + "`"); err != nil {
		_ = adminDB.Close()
		t.Fatalf("remove stale isolated test database: %v", err)
	}
	if _, err := adminDB.Exec("CREATE DATABASE `" + databaseName + "` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci"); err != nil {
		_ = adminDB.Close()
		t.Fatalf("create isolated test database: %v", err)
	}
	t.Cleanup(func() {
		if _, err := adminDB.Exec("DROP DATABASE IF EXISTS `" + databaseName + "`"); err != nil {
			t.Errorf("drop isolated test database: %v", err)
		}
		_ = adminDB.Close()
	})
	testConfig := *parsed
	testConfig.DBName = databaseName
	return testConfig.FormatDSN()
}
