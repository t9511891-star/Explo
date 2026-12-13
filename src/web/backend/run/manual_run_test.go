package run

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"explo/src/web/backend/app"
)

func TestTenantPathWithinRejectsOutsideAndSymlinkEscapes(t *testing.T) {
	root := t.TempDir()
	inside := filepath.Join(root, "config", "browser.json")
	if !tenantPathWithin(root, inside) {
		t.Fatal("path beneath tenant root should be allowed")
	}

	outside := t.TempDir()
	if tenantPathWithin(root, filepath.Join(outside, "browser.json")) {
		t.Fatal("path outside tenant root was allowed")
	}

	link := filepath.Join(root, "escape")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if tenantPathWithin(root, filepath.Join(link, "browser.json")) {
		t.Fatal("symlink escape was allowed")
	}
}

func TestReadEnvValueIgnoresCommentsAndReadsQuotedValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	content := "# YTMUSIC_AUTH_FILE=/shared/browser.json\nYTMUSIC_AUTH_FILE='/tenant/config/browser.json'\n"
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	value, ok := readEnvValue(path, "YTMUSIC_AUTH_FILE")
	if !ok || value != "/tenant/config/browser.json" {
		t.Fatalf("readEnvValue() = %q, %v", value, ok)
	}
}


func TestStartRunRejectsTenantRootReplacedBySymlink(t *testing.T) {
	musicRoot := t.TempDir()
	dataRoot := t.TempDir()
	configDir := filepath.Join(dataRoot, "config")
	if err := os.Mkdir(configDir, 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "music-link")
	if err := os.Symlink(musicRoot, link); err != nil {
		t.Fatal(err)
	}

	controller := NewManualRun(app.Config{
		WebDataDir: dataRoot,
		WebEnvPath: filepath.Join(configDir, ".env"),
		MusicRoot:  link,
		ExploPath:  filepath.Join(t.TempDir(), "unused-explo"),
	})
	if err := controller.startRun(nil); err == nil || err.Error() != "tenant music root is no longer a safe canonical directory" {
		t.Fatalf("startRun() error = %v, want symlink-root rejection", err)
	}
}


func TestBuildRunEnvDoesNotInheritServerSecretsForTenant(t *testing.T) {
	t.Setenv("LISTENBRAINZ_USER_TOKEN", "server-user-token")
	t.Setenv("CONTROL_DB_DSN", "control-secret")
	t.Setenv("DB_PROVISIONER_DSN", "provisioner-secret")
	t.Setenv("EXPLO_TENANT_MASTER_KEY", "master-secret")
	t.Setenv("WEB_UI", "true")
	t.Setenv("EXPLO_TENANT_MODE", "false")

	musicRoot := t.TempDir()
	dataRoot := t.TempDir()
	configDir := filepath.Join(dataRoot, "config")
	if err := os.Mkdir(configDir, 0700); err != nil {
		t.Fatal(err)
	}
	envPath := filepath.Join(configDir, ".env")
	if err := os.WriteFile(envPath, []byte("LISTENBRAINZ_USER_TOKEN=tenant-user-token\nDOWNLOAD_DIR="+musicRoot+"\n"), 0600); err != nil {
		t.Fatal(err)
	}

	env := buildRunEnv(app.Config{
		MusicRoot: musicRoot,
		WebDataDir: dataRoot,
		WebEnvPath: envPath,
	})
	for _, forbidden := range []string{
		"LISTENBRAINZ_USER_TOKEN", "CONTROL_DB_DSN", "DB_PROVISIONER_DSN",
		"EXPLO_TENANT_MASTER_KEY", "WEB_UI",
	} {
		for _, entry := range env {
			if strings.HasPrefix(entry, forbidden+"=") {
				t.Fatalf("tenant child inherited server environment variable %q", forbidden)
			}
		}
	}
	if !containsEnvEntry(env, "WEB_DATA_PATH", dataRoot) || !containsEnvEntry(env, "WEB_ENV_PATH", envPath) || !containsEnvEntry(env, "EXPLO_TENANT_MODE", "true") ||
		!containsEnvEntry(env, "EXPLO_MUSIC_ROOT", musicRoot) || !containsEnvEntry(env, "DOWNLOAD_DIR", musicRoot) {
		t.Fatalf("tenant child environment does not point at its private paths: %#v", env)
	}
}

func containsEnvEntry(env []string, key, value string) bool {
	for _, entry := range env {
		if entry == key+"="+value {
			return true
		}
	}
	return false
}

func TestBuildRunEnvPassesOnlyServerManagedMediaAdminCredentials(t *testing.T) {
	serverEnv := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(serverEnv, []byte("ADMIN_SYSTEM_USERNAME=navidrome-admin\nADMIN_SYSTEM_PASSWORD='server-secret'\nCONTROL_DB_DSN=do-not-pass\n"), 0600); err != nil {
		t.Fatal(err)
	}
	musicRoot := t.TempDir()
	dataRoot := t.TempDir()
	configDir := filepath.Join(dataRoot, "config")
	if err := os.Mkdir(configDir, 0700); err != nil { t.Fatal(err) }
	tenantEnv := filepath.Join(configDir, ".env")
	if err := os.WriteFile(tenantEnv, []byte("EXPLO_SYSTEM=subsonic\nSYSTEM_USERNAME=tenant-user\nSYSTEM_PASSWORD=tenant-secret\n"), 0600); err != nil { t.Fatal(err) }

	env := buildRunEnv(app.Config{MusicRoot: musicRoot, WebDataDir: dataRoot, WebEnvPath: tenantEnv, ServerEnvPath: serverEnv})
	if !containsEnvEntry(env, "ADMIN_SYSTEM_USERNAME", "navidrome-admin") || !containsEnvEntry(env, "ADMIN_SYSTEM_PASSWORD", "server-secret") {
		t.Fatalf("server-managed media admin credentials were not passed to tenant run: %#v", env)
	}
	for _, forbidden := range []string{"CONTROL_DB_DSN", "SYSTEM_USERNAME", "SYSTEM_PASSWORD"} {
		for _, entry := range env {
			if strings.HasPrefix(entry, forbidden+"=") { t.Fatalf("tenant run inherited forbidden value %q: %#v", forbidden, env) }
		}
	}

	if err := os.WriteFile(tenantEnv, []byte("EXPLO_SYSTEM=emby\nSYSTEM_USERNAME=tenant-user\nSYSTEM_PASSWORD=tenant-secret\n"), 0600); err != nil { t.Fatal(err) }
	embyEnv := buildRunEnv(app.Config{MusicRoot: musicRoot, WebDataDir: dataRoot, WebEnvPath: tenantEnv, ServerEnvPath: serverEnv})
	for _, entry := range embyEnv {
		if strings.HasPrefix(entry, "ADMIN_SYSTEM_") { t.Fatalf("Navidrome admin credentials leaked into a non-Navidrome tenant run: %#v", embyEnv) }
	}
}
