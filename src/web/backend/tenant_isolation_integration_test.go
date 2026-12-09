package backend

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"explo/src/config"
	"explo/src/web/backend/auth"
)

type integrationBackupVerifier struct{}

func (integrationBackupVerifier) CreateAndVerifyInitialBackup(context.Context, string) error {
	return nil
}

func TestPersistentHTTPIsolationAcrossUsers(t *testing.T) {
	dsn := os.Getenv("TEST_MARIADB_DSN")
	if dsn == "" {
		t.Skip("TEST_MARIADB_DSN is not configured")
	}

	root := t.TempDir()
	storageRoot := filepath.Join(root, "storage")
	musicBase := filepath.Join(root, "music")
	if err := os.MkdirAll(storageRoot, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(musicBase, 0700); err != nil {
		t.Fatal(err)
	}
	fakeExplo := filepath.Join(root, "fake-explo")
	if err := os.WriteFile(fakeExplo, []byte("#!/bin/sh\necho tenant-run-marker\nsleep 30\n"), 0700); err != nil {
		t.Fatal(err)
	}

	var masterKey [32]byte
	for i := range masterKey {
		masterKey[i] = byte(255 - i)
	}
	cfg := config.ServerConfig{
		Enabled: true,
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
		ExploPath: fakeExplo,
	}
	s := NewServer(cfg)
	if s.startupErr != nil {
		t.Fatalf("server initialization failed: %v", s.startupErr)
	}
	if s.persistentAuth == nil || s.setupHandler == nil || s.adminDB == nil {
		t.Fatal("persistent authentication and tenant provisioning were not initialized")
	}
	s.setupHandler.Service.Backups = integrationBackupVerifier{}

	ctx := context.Background()
	accounts := auth.SQLAccountStore{DB: s.controlDB}
	admin, err := accounts.CreateFirstAdmin(ctx, "isolation_admin", "administrator-password")
	if err != nil {
		t.Fatal(err)
	}
	var adminAllocations int
	if err := s.controlDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM tenant_allocations WHERE user_id = ?", admin.UserID).Scan(&adminAllocations); err != nil {
		t.Fatal(err)
	}
	if adminAllocations != 0 {
		t.Fatalf("administrator received %d tenant allocations; administrator must remain control-plane-only", adminAllocations)
	}
	if _, state, err := s.persistentAuth.TenantResolver.Resolve(ctx, admin.UserID, admin.Username); err != nil || state != "uninitialized" {
		t.Fatalf("administrator unexpectedly resolved a tenant: state=%q err=%v", state, err)
	}
	first, err := accounts.CreateUser(ctx, "isolation_user_a", "temporary-password-user-a")
	if err != nil {
		t.Fatal(err)
	}
	second, err := accounts.CreateUser(ctx, "isolation_user_b", "temporary-password-user-b")
	if err != nil {
		t.Fatal(err)
	}
	if err := accounts.ChangePassword(ctx, first.ID, "permanent-password-user-a"); err != nil {
		t.Fatal(err)
	}
	if err := accounts.ChangePassword(ctx, second.ID, "permanent-password-user-b"); err != nil {
		t.Fatal(err)
	}

	createdUsers := []string{admin.UserID, first.ID, second.ID}
	t.Cleanup(func() {
		for _, userID := range createdUsers {
			database, writeUser, readUser, idErr := setupTenantIdentifiers(userID)
			if idErr != nil {
				continue
			}
			_, _ = s.adminDB.Exec("DROP DATABASE IF EXISTS " + database)
			_, _ = s.adminDB.Exec("DROP USER IF EXISTS '" + writeUser + "'@'%'")
			_, _ = s.adminDB.Exec("DROP USER IF EXISTS '" + readUser + "'@'%'")
			_, _ = s.controlDB.Exec("DELETE FROM tenant_allocations WHERE user_id = ?", userID)
			_, _ = s.controlDB.Exec("DELETE FROM users WHERE id = ?", userID)
		}
		_ = s.Shutdown(context.Background())
	})

	adminToken, adminCSRF := "admin-session-token", "admin-csrf-token"
	firstToken, firstCSRF := "user-a-session-token", "user-a-csrf-token"
	secondToken, secondCSRF := "user-b-session-token", "user-b-csrf-token"
	for _, session := range []struct{ token, csrf, userID string }{
		{adminToken, adminCSRF, admin.UserID},
		{firstToken, firstCSRF, first.ID},
		{secondToken, secondCSRF, second.ID},
	} {
		if err := s.persistentAuth.Sessions.Create(ctx, session.token, session.csrf, session.userID, time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	firstMusic := filepath.Join(musicBase, "user-1")

	for index, user := range []auth.ManagedAccount{first, second} {
		musicRoot := filepath.Join(musicBase, fmt.Sprintf("user-%d", index+1))
		sessionToken, sessionCSRF := firstToken, firstCSRF
		if user.ID == second.ID {
			sessionToken, sessionCSRF = secondToken, secondCSRF
		}
		if err := os.MkdirAll(musicRoot, 0700); err != nil {
			t.Fatal(err)
		}
		provisionBody := fmt.Sprintf("{\"user_id\":%q}", user.ID)
		provisionResponse := serveTenantRequest(s, adminToken, adminCSRF, http.MethodPost, "/api/ui/admin/users/provision", provisionBody)
		if provisionResponse.Code != http.StatusOK || !strings.Contains(provisionResponse.Body.String(), "awaiting_music_root") {
			t.Fatalf("administrator could not provision private environment for %s: %d %s", user.Username, provisionResponse.Code, provisionResponse.Body.String())
		}
		if _, state, err := s.persistentAuth.TenantResolver.Resolve(ctx, user.ID, user.Username); err != nil || state != "awaiting_music_root" {
			t.Fatalf("tenant should wait for its own folder selection: state=%q err=%v", state, err)
		}
		rootsResponse := serveTenantRequest(s, sessionToken, sessionCSRF, http.MethodGet, "/api/ui/setup/music-roots", "")
		if rootsResponse.Code != http.StatusOK || !strings.Contains(rootsResponse.Body.String(), musicBase) {
			t.Fatalf("user could not retrieve approved music roots: %d %s", rootsResponse.Code, rootsResponse.Body.String())
		}
		if user.ID == first.ID {
			sharedRootBody := fmt.Sprintf("{\"music_root\":%q}", musicBase)
			sharedRootResponse := serveTenantRequest(s, sessionToken, sessionCSRF, http.MethodPost, "/api/ui/setup/music-root", sharedRootBody)
			if sharedRootResponse.Code != http.StatusUnprocessableEntity {
				t.Fatalf("user selected the shared approved root instead of a dedicated subfolder: %d %s", sharedRootResponse.Code, sharedRootResponse.Body.String())
			}
			outsideRoot := t.TempDir()
			outsideBody := fmt.Sprintf("{\"music_root\":%q}", outsideRoot)
			outsideResponse := serveTenantRequest(s, sessionToken, sessionCSRF, http.MethodPost, "/api/ui/setup/music-root", outsideBody)
			if outsideResponse.Code != http.StatusUnprocessableEntity {
				t.Fatalf("user selected a music folder outside the approved roots: %d %s", outsideResponse.Code, outsideResponse.Body.String())
			}
		}
		if user.ID == second.ID {
			overlapBody := fmt.Sprintf("{\"music_root\":%q}", firstMusic)
			overlapResponse := serveTenantRequest(s, sessionToken, sessionCSRF, http.MethodPost, "/api/ui/setup/music-root", overlapBody)
			if overlapResponse.Code != http.StatusUnprocessableEntity {
				t.Fatalf("second tenant was allowed to claim the first tenant's music directory: %d %s", overlapResponse.Code, overlapResponse.Body.String())
			}
		}
		musicRootBody := fmt.Sprintf("{\"music_root\":%q}", musicRoot)
		musicRootResponse := serveTenantRequest(s, sessionToken, sessionCSRF, http.MethodPost, "/api/ui/setup/music-root", musicRootBody)
		if musicRootResponse.Code != http.StatusOK {
			t.Fatalf("assign personal music root for %s: %d %s", user.Username, musicRootResponse.Code, musicRootResponse.Body.String())
		}
		reassignmentResponse := serveTenantRequest(s, sessionToken, sessionCSRF, http.MethodPost, "/api/ui/setup/music-root", musicRootBody)
		if reassignmentResponse.Code != http.StatusUnprocessableEntity {
			t.Fatalf("user %s was allowed to replace an already assigned music root: %d %s", user.Username, reassignmentResponse.Code, reassignmentResponse.Body.String())
		}
		// Provisioning and personal folder selection happen before the user
		// completes the advanced integration wizard. The endpoint registers
		// this tenant's maintenance jobs at this point.
		envPath := filepath.Join(storageRoot, "users", user.ID, "config", ".env")
		listenBrainzToken := "private-token-" + user.Username
		env := "LISTENBRAINZ_USER_TOKEN=" + listenBrainzToken + "\nDOWNLOAD_DIR=" + musicRoot + "\nDAILY_JAMS_SCHEDULE=* * * * *\nDAILY_JAMS_FLAGS=--playlist daily-jams\n"
		if err := os.WriteFile(envPath, []byte(env), 0600); err != nil {
			t.Fatal(err)
		}
		coverName := "private-" + user.Username + ".jpg"
		coverPath := filepath.Join(storageRoot, "users", user.ID, "cache", "covers", coverName)
		if err := os.WriteFile(coverPath, []byte("private-cover-"+user.Username), 0600); err != nil {
			t.Fatal(err)
		}
		if err := s.refreshTenantJobsForUser(ctx, user.ID); err != nil {
			t.Fatalf("refresh scheduled jobs for %s after personal setup: %v", user.Username, err)
		}
	}
	if got := len(s.cronJobs.Scheduler.Jobs()); got != 6 {
		t.Fatalf("registered %d tenant jobs after personal setup, want 6 (3 per tenant)", got)
	}
	s.tenantRunMu.Lock()
	firstScheduledRun := s.tenantRuns[first.ID]
	secondScheduledRun := s.tenantRuns[second.ID]
	s.tenantRunMu.Unlock()
	if firstScheduledRun == nil || secondScheduledRun == nil || firstScheduledRun == secondScheduledRun {
		t.Fatal("scheduled playlist runs were not isolated by tenant")
	}


	// Temporary passwords cannot be used to reach tenant APIs until rotated.
	tempUser, err := accounts.CreateUser(ctx, "isolation_temp", "temporary-password-temp")
	if err != nil {
		t.Fatal(err)
	}
	createdUsers = append(createdUsers, tempUser.ID)
	tempToken, tempCSRF := "temporary-session-token", "temporary-csrf-token"
	if err := s.persistentAuth.Sessions.Create(ctx, tempToken, tempCSRF, tempUser.ID, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := serveTenantRequest(s, tempToken, tempCSRF, http.MethodGet, "/api/ui/config/raw", "").Code; got != http.StatusForbidden {
		t.Fatalf("temporary-password user reached tenant API: status %d", got)
	}
	change := serveTenantRequest(s, tempToken, tempCSRF, http.MethodPost, "/api/ui/account/password", `{"password":"permanent-password-temp"}`)
	if change.Code != http.StatusNoContent {
		t.Fatalf("forced password change failed: %d %s", change.Code, change.Body.String())
	}
	if got := serveTenantRequest(s, tempToken, tempCSRF, http.MethodGet, "/api/ui/config/raw", "").Code; got != http.StatusUnauthorized {
		t.Fatalf("old session survived password change: status %d", got)
	}
	tempMusic := filepath.Join(musicBase, "temp-user")
	if err := os.MkdirAll(tempMusic, 0700); err != nil {
		t.Fatal(err)
	}
	if response := serveTenantRequest(s, adminToken, adminCSRF, http.MethodPost, "/api/ui/admin/users/provision", fmt.Sprintf("{\"user_id\":%q}", tempUser.ID)); response.Code != http.StatusOK {
		t.Fatalf("administrator could not provision temporary-password user's tenant: %d %s", response.Code, response.Body.String())
	}
	tempToken, tempCSRF = "temporary-session-token-2", "temporary-csrf-token-2"
	if err := s.persistentAuth.Sessions.Create(ctx, tempToken, tempCSRF, tempUser.ID, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if response := serveTenantRequest(s, tempToken, tempCSRF, http.MethodPost, "/api/ui/setup/music-root", fmt.Sprintf("{\"music_root\":%q}", tempMusic)); response.Code != http.StatusOK {
		t.Fatalf("temporary-password user could not select their music folder after password change: %d %s", response.Code, response.Body.String())
	}

	firstConfig := serveTenantRequest(s, firstToken, firstCSRF, http.MethodGet, "/api/ui/config/raw", "")
	secondConfig := serveTenantRequest(s, secondToken, secondCSRF, http.MethodGet, "/api/ui/config/raw", "")
	if firstConfig.Code != http.StatusOK || !strings.Contains(firstConfig.Body.String(), "private-token-"+first.Username) || strings.Contains(firstConfig.Body.String(), "private-token-"+second.Username) {
		t.Fatalf("first tenant received incorrect configuration: %s", firstConfig.Body.String())
	}
	if secondConfig.Code != http.StatusOK || !strings.Contains(secondConfig.Body.String(), "private-token-"+second.Username) || strings.Contains(secondConfig.Body.String(), "private-token-"+first.Username) {
		t.Fatalf("second tenant received incorrect configuration: %s", secondConfig.Body.String())
	}

	for _, item := range []struct {
		user auth.ManagedAccount
		id string
	}{
		{first, "custom-usera"},
		{second, "custom-userb"},
	} {
		dataRoot := filepath.Join(storageRoot, "users", item.user.ID)
		custom := fmt.Sprintf("[{\"id\":%q,\"name\":%q,\"source\":\"listenbrainz\",\"lb_mbid\":\"12345678-1234-1234-1234-123456789abc\",\"refresh_days\":0}]", item.id, "Private "+item.user.Username)
		if err := os.WriteFile(filepath.Join(dataRoot, "custom-playlists.json"), []byte(custom), 0600); err != nil {
			t.Fatal(err)
		}
	}
	firstPlaylists := serveTenantRequest(s, firstToken, firstCSRF, http.MethodGet, "/api/ui/custom-playlists", "")
	secondPlaylists := serveTenantRequest(s, secondToken, secondCSRF, http.MethodGet, "/api/ui/custom-playlists", "")
	if firstPlaylists.Code != http.StatusOK || !strings.Contains(firstPlaylists.Body.String(), "Private "+first.Username) || strings.Contains(firstPlaylists.Body.String(), "Private "+second.Username) {
		t.Fatalf("first tenant received another user's custom playlists: %s", firstPlaylists.Body.String())
	}
	if secondPlaylists.Code != http.StatusOK || !strings.Contains(secondPlaylists.Body.String(), "Private "+second.Username) || strings.Contains(secondPlaylists.Body.String(), "Private "+first.Username) {
		t.Fatalf("second tenant received another user's custom playlists: %s", secondPlaylists.Body.String())
	}

	adminUsers := serveTenantRequest(s, adminToken, adminCSRF, http.MethodGet, "/api/ui/admin/users", "")
	if adminUsers.Code != http.StatusOK || strings.Contains(adminUsers.Body.String(), "private-token-") {
		t.Fatalf("administrator account listing exposed personal credentials: %s", adminUsers.Body.String())
	}
	if got := serveTenantRequest(s, adminToken, adminCSRF, http.MethodPatch, "/api/ui/admin/users/"+admin.UserID+"/enabled", `{"enabled":false}`).Code; got != http.StatusUnprocessableEntity {
		t.Fatalf("administrator account was disabled through managed-user controls: %d", got)
	}
	if got := serveTenantRequest(s, adminToken, adminCSRF, http.MethodPost, "/api/ui/setup/music-root", `{"music_root":"`+firstMusic+`"}`).Code; got != http.StatusForbidden {
		t.Fatalf("administrator accessed the personal music-folder setup endpoint: %d", got)
	}
	if got := serveTenantRequest(s, adminToken, adminCSRF, http.MethodGet, "/api/ui/config", "").Code; got != http.StatusForbidden {
		t.Fatalf("administrator accessed a personal tenant API: %d", got)
	}
	if got := serveTenantRequest(s, adminToken, adminCSRF, http.MethodPost, "/api/ui/setup/initialize", `{}`).Code; got != http.StatusNotFound {
		t.Fatalf("administrator personal-tenant initialization endpoint remains exposed: %d", got)
	}
	adminSetupStatus := serveTenantRequest(s, adminToken, adminCSRF, http.MethodGet, "/api/ui/setup-status", "")
	if adminSetupStatus.Code != http.StatusOK || !strings.Contains(adminSetupStatus.Body.String(), `"tenant_state":"admin"`) || !strings.Contains(adminSetupStatus.Body.String(), `"initial_setup_done":true`) {
		t.Fatalf("administrator did not receive management-only setup state: %d %s", adminSetupStatus.Code, adminSetupStatus.Body.String())
	}
	if got := serveTenantRequest(s, firstToken, firstCSRF, http.MethodGet, "/api/ui/admin/users", "").Code; got != http.StatusForbidden {
		t.Fatalf("ordinary user accessed administrator account management: %d", got)
	}
	if got := serveTenantRequest(s, firstToken, firstCSRF, http.MethodPost, "/api/ui/setup/initialize", `{"music_root":"`+musicBase+`"}`).Code; got != http.StatusForbidden {
		t.Fatalf("ordinary user accessed server provisioning: %d", got)
	}

	secondMusic := filepath.Join(musicBase, "user-2")
	if got := serveTenantRequest(s, firstToken, firstCSRF, http.MethodGet, "/api/ui/browse?path="+url.QueryEscape(secondMusic), "").Code; got != http.StatusForbidden {
		t.Fatalf("first user browsed second user's music directory: %d", got)
	}
	ownBrowse := serveTenantRequest(s, firstToken, firstCSRF, http.MethodGet, "/api/ui/browse?path="+url.QueryEscape("/"), "")
	if ownBrowse.Code != http.StatusOK || strings.Contains(ownBrowse.Body.String(), secondMusic) {
		t.Fatalf("tenant directory picker did not resolve its initial path to the user's own library: %d %s", ownBrowse.Code, ownBrowse.Body.String())
	}
	if got := serveTenantRequest(s, secondToken, secondCSRF, http.MethodGet, "/api/covers/private-"+first.Username+".jpg", "").Code; got != http.StatusNotFound {
		t.Fatalf("second user accessed first user's artwork: %d", got)
	}
	ownCover := serveTenantRequest(s, secondToken, secondCSRF, http.MethodGet, "/api/covers/private-"+second.Username+".jpg", "")
	if ownCover.Code != http.StatusOK || !strings.Contains(ownCover.Body.String(), "private-cover-"+second.Username) {
		t.Fatalf("second user's own artwork was unavailable: %d", ownCover.Code)
	}

	started := serveTenantRequest(s, firstToken, firstCSRF, http.MethodPost, "/api/ui/run", "")
	if started.Code != http.StatusAccepted {
		t.Fatalf("first tenant run did not start: %d %s", started.Code, started.Body.String())
	}
	var secondStatus struct { Running bool `json:"running"` }
	statusResponse := serveTenantRequest(s, secondToken, secondCSRF, http.MethodGet, "/api/ui/run/status", "")
	if err := json.Unmarshal(statusResponse.Body.Bytes(), &secondStatus); err != nil {
		t.Fatal(err)
	}
	if secondStatus.Running {
		t.Fatal("second tenant observed first tenant's running process")
	}
	if got := serveTenantRequest(s, secondToken, secondCSRF, http.MethodPost, "/api/ui/run/stop", "").Code; got != http.StatusConflict {
		t.Fatalf("second tenant was able to stop first tenant's process: %d", got)
	}
	if got := serveTenantRequest(s, firstToken, firstCSRF, http.MethodPost, "/api/ui/run/stop", "").Code; got != http.StatusAccepted {
		t.Fatalf("first tenant could not stop its own process: %d", got)
	}
	time.Sleep(150 * time.Millisecond)
	firstLog := serveTenantRequest(s, firstToken, firstCSRF, http.MethodGet, "/api/ui/logs", "")
	secondLog := serveTenantRequest(s, secondToken, secondCSRF, http.MethodGet, "/api/ui/logs", "")
	if !strings.Contains(firstLog.Body.String(), "tenant-run-marker") || strings.Contains(secondLog.Body.String(), "tenant-run-marker") {
		t.Fatal("run logs were not isolated by tenant")
	}

	disabled := serveTenantRequest(s, adminToken, adminCSRF, http.MethodPatch, "/api/ui/admin/users/"+first.ID+"/enabled", `{"enabled":false}`)
	if disabled.Code != http.StatusOK {
		t.Fatalf("administrator could not deactivate tenant: %d %s", disabled.Code, disabled.Body.String())
	}
	if got := len(s.cronJobs.Scheduler.Jobs()); got != 3 {
		t.Fatalf("deactivating one tenant left %d scheduled jobs, want 3 for the other tenant", got)
	}
	if err := s.startScheduledTenantRun(first.ID, firstScheduledRun, "daily-jams", true); err == nil {
		t.Fatal("a scheduled run started after the tenant account was deactivated")
	}
	if got := serveTenantRequest(s, firstToken, firstCSRF, http.MethodPost, "/api/ui/run", "").Code; got != http.StatusUnauthorized {
		t.Fatalf("deactivated tenant started a manual run: %d", got)
	}
	if got := serveTenantRequest(s, firstToken, firstCSRF, http.MethodGet, "/api/ui/config/raw", "").Code; got != http.StatusUnauthorized {
		t.Fatalf("deactivated tenant retained API access: %d", got)
	}
	if got := serveTenantRequest(s, secondToken, secondCSRF, http.MethodGet, "/api/ui/config/raw", "").Code; got != http.StatusOK {
		t.Fatalf("deactivating one tenant affected another tenant: %d", got)
	}

	reactivated := serveTenantRequest(s, adminToken, adminCSRF, http.MethodPatch, "/api/ui/admin/users/"+first.ID+"/enabled", `{"enabled":true}`)
	if reactivated.Code != http.StatusOK {
		t.Fatalf("administrator could not reactivate tenant: %d %s", reactivated.Code, reactivated.Body.String())
	}
	if got := len(s.cronJobs.Scheduler.Jobs()); got != 6 {
		t.Fatalf("reactivating tenant restored %d scheduled jobs, want 6", got)
	}
	firstTokenAfterReactivate, firstCSRFAfterReactivate := "user-a-session-token-reactivated", "user-a-csrf-token-reactivated"
	if err := s.persistentAuth.Sessions.Create(ctx, firstTokenAfterReactivate, firstCSRFAfterReactivate, first.ID, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := serveTenantRequest(s, firstTokenAfterReactivate, firstCSRFAfterReactivate, http.MethodGet, "/api/ui/config/raw", "").Code; got != http.StatusOK {
		t.Fatalf("reactivated tenant could not access its own environment: %d", got)
	}
}

func serveTenantRequest(s *Server, token, csrf, method, path, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.AddCookie(&http.Cookie{Name: auth.DefaultSessionCookie, Value: token})
	if csrf != "" {
		request.Header.Set("X-CSRF-Token", csrf)
	}
	response := httptest.NewRecorder()
	s.server.Handler.ServeHTTP(response, request)
	return response
}

func setupTenantIdentifiers(userID string) (databaseName, writeUser, readUser string, err error) {
	compact := strings.ReplaceAll(strings.ToLower(userID), "-", "")
	if len(compact) != 32 {
		return "", "", "", fmt.Errorf("invalid tenant ID")
	}
	return "explo_t_" + compact, "explo_w_" + compact[:22], "explo_r_" + compact[:22], nil
}
