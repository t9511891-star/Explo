package setup

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"

	"explo/src/web/backend/auth"
	"explo/src/web/backend/control"
	"explo/src/web/backend/tenant"

	mysql "github.com/go-sql-driver/mysql"
)

func TestMariaDBTenantDatabaseIsolation(t *testing.T) {
	dsn := os.Getenv("TEST_MARIADB_DSN")
	if dsn == "" {
		t.Skip("TEST_MARIADB_DSN is not configured")
	}
	dsn = isolatedSetupTestDSN(t, dsn, "explo_test_setup_mariadb")
	ctx := context.Background()
	controlDB, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	if err := controlDB.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	if err := control.ApplyMigrations(ctx, controlDB); err != nil {
		t.Fatal(err)
	}

	adminDB, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	if err := adminDB.PingContext(ctx); err != nil {
		t.Fatal(err)
	}

	var createdUsers []string
	t.Cleanup(func() {
		for _, userID := range createdUsers {
			database, writeUser, readUser, idErr := tenantIdentifiers(userID)
			if idErr != nil {
				continue
			}
			_, _ = adminDB.Exec("DROP DATABASE IF EXISTS " + quoteIdentifier(database))
			_, _ = adminDB.Exec("DROP USER IF EXISTS '" + writeUser + "'@'%'")
			_, _ = adminDB.Exec("DROP USER IF EXISTS '" + readUser + "'@'%'")
			_, _ = controlDB.Exec("DELETE FROM tenant_allocations WHERE user_id = ?", userID)
			_, _ = controlDB.Exec("DELETE FROM users WHERE id = ?", userID)
		}
		_ = adminDB.Close()
		_ = controlDB.Close()
	})

	accountStore := auth.SQLAccountStore{DB: controlDB}
	first, err := accountStore.CreateUser(ctx, "isolation_first", "temporary-password-first")
	if err != nil {
		t.Fatal(err)
	}
	createdUsers = append(createdUsers, first.ID)
	second, err := accountStore.CreateUser(ctx, "isolation_second", "temporary-password-second")
	if err != nil {
		t.Fatal(err)
	}
	createdUsers = append(createdUsers, second.ID)

	musicBase := t.TempDir()
	musicDirectories := FilesystemDirectories{AllowedMusicRoots: []string{musicBase}}
	firstMusic, err := musicDirectories.CreateUserMusicDirectories(ctx, first.Username)
	if err != nil { t.Fatal(err) }
	secondMusic, err := musicDirectories.CreateUserMusicDirectories(ctx, second.Username)
	if err != nil { t.Fatal(err) }
	firstData := filepath.Join(t.TempDir(), "first")
	secondData := filepath.Join(t.TempDir(), "second")
	if err := os.MkdirAll(firstData, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(secondData, 0700); err != nil {
		t.Fatal(err)
	}
	allocations := SQLAllocationStore{DB: controlDB}
	firstDB, _, _, err := tenantIdentifiers(first.ID)
	if err != nil {
		t.Fatal(err)
	}
	secondDB, _, _, err := tenantIdentifiers(second.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := allocations.CreatePending(ctx, Allocation{UserID:first.ID, DatabaseName:firstDB, MusicRoot:firstMusic, DataRoot:firstData}); err != nil {
		t.Fatal(err)
	}
	overlapSlug, err := musicFolderSlug(second.Username)
	if err != nil { t.Fatal(err) }
	overlap := filepath.Join(firstMusic, overlapSlug)
	if err := os.MkdirAll(overlap, 0700); err != nil {
		t.Fatal(err)
	}
	if err := allocations.CreatePending(ctx, Allocation{UserID:second.ID, DatabaseName:secondDB, MusicRoot:overlap, DataRoot:secondData}); err == nil {
		t.Fatal("overlapping music roots were accepted")
	}
	if err := allocations.CreatePending(ctx, Allocation{UserID:second.ID, DatabaseName:secondDB, MusicRoot:secondMusic, DataRoot:secondData}); err != nil {
		t.Fatal(err)
	}

	var masterKey [32]byte
	for i := range masterKey {
		masterKey[i] = byte(i + 1)
	}
	provisioner := &MariaDBProvisioner{
		AdminDB: adminDB,
		ControlDB: controlDB,
		MasterKey: masterKey[:],
		Host: "127.0.0.1",
		Port: "3306",
	}
	parsedDSN, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	adminHost, adminPort, err := net.SplitHostPort(parsedDSN.Addr)
	if err != nil {
		t.Fatal(err)
	}
	backupVerifier := &MariaDBBackupVerifier{
		ControlDB: controlDB,
		AdminDB: adminDB,
		Provisioner: provisioner,
		AdminUsername: parsedDSN.User,
		AdminPassword: parsedDSN.Passwd,
		AdminHost: adminHost,
		AdminPort: adminPort,
		RetentionDays: 30,
	}
	for _, userID := range []string{first.ID, second.ID} {
		if err := provisioner.ProvisionTenant(ctx, userID); err != nil {
			t.Fatal(err)
		}
		if err := provisioner.VerifyTenantConnections(ctx, userID); err != nil {
			t.Fatal(err)
		}
		if err := allocations.SetState(ctx, userID, "ready"); err != nil {
			t.Fatal(err)
		}
		if err := backupVerifier.CreateAndVerifyInitialBackup(ctx, userID); err != nil {
			t.Fatalf("create and restore-verify backup for %s: %v", userID, err)
		}
		var dataRoot string
		if err := controlDB.QueryRowContext(ctx, "SELECT data_root FROM tenant_allocations WHERE user_id = ?", userID).Scan(&dataRoot); err != nil {
			t.Fatal(err)
		}
		if info, err := os.Stat(filepath.Join(dataRoot, "backups", "current.sql")); err != nil || info.Size() == 0 {
			t.Fatalf("verified backup snapshot is missing or empty: info=%v err=%v", info, err)
		}
	}

	resolver := &tenant.Resolver{ControlDB: controlDB, MasterKey: masterKey[:]}
	defer resolver.Close()
	firstEnv, state, err := resolver.Resolve(ctx, first.ID, first.Username)
	if err != nil || state != "ready" {
		t.Fatalf("resolve first tenant: state=%q err=%v", state, err)
	}
	secondEnv, state, err := resolver.Resolve(ctx, second.ID, second.Username)
	if err != nil || state != "ready" {
		t.Fatalf("resolve second tenant: state=%q err=%v", state, err)
	}
	if firstEnv.DatabaseName == secondEnv.DatabaseName {
		t.Fatal("two users were assigned the same database")
	}

	if _, err := firstEnv.WriteDB.ExecContext(ctx, "CREATE TABLE isolation_probe (value VARCHAR(32) NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	if _, err := firstEnv.WriteDB.ExecContext(ctx, "INSERT INTO isolation_probe (value) VALUES ('first-user')"); err != nil {
		t.Fatal(err)
	}
	if _, err := secondEnv.ReadOnlyDB.QueryContext(ctx, "SELECT value FROM isolation_probe"); err == nil {
		t.Fatal("second tenant could read a table from the first tenant database")
	}
	if _, err := firstEnv.ReadOnlyDB.ExecContext(ctx, "CREATE TABLE forbidden_write (id INT)"); err == nil {
		t.Fatal("read-only tenant credential was allowed to create a table")
	}

	qualified := fmt.Sprintf("CREATE TABLE %s.cross_tenant (id INT)", quoteIdentifier(secondEnv.DatabaseName))
	if _, err := firstEnv.WriteDB.ExecContext(ctx, qualified); err == nil {
		t.Fatal("first tenant write credential could create a table in the second tenant database")
	}

	if _, err := secondEnv.WriteDB.ExecContext(ctx, "CREATE TABLE isolation_probe (value VARCHAR(32) NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	if _, err := secondEnv.WriteDB.ExecContext(ctx, "INSERT INTO isolation_probe (value) VALUES ('second-user')"); err != nil {
		t.Fatal(err)
	}
	var firstValue string
	if err := firstEnv.ReadOnlyDB.QueryRowContext(ctx, "SELECT value FROM isolation_probe LIMIT 1").Scan(&firstValue); err != nil {
		t.Fatal(err)
	}
	if firstValue != "first-user" {
		t.Fatalf("first tenant observed unexpected value %q", firstValue)
	}

}


func isolatedSetupTestDSN(t *testing.T, baseDSN, databaseName string) string {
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
	quotedDatabase := quoteIdentifier(databaseName)
	if _, err := adminDB.Exec("DROP DATABASE IF EXISTS " + quotedDatabase); err != nil {
		_ = adminDB.Close()
		t.Fatalf("remove stale isolated setup database: %v", err)
	}
	if _, err := adminDB.Exec("CREATE DATABASE " + quotedDatabase + " CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci"); err != nil {
		_ = adminDB.Close()
		t.Fatalf("create isolated setup database: %v", err)
	}
	t.Cleanup(func() {
		if _, err := adminDB.Exec("DROP DATABASE IF EXISTS " + quotedDatabase); err != nil {
			t.Errorf("drop isolated setup database: %v", err)
		}
		_ = adminDB.Close()
	})
	testConfig := *parsed
	testConfig.DBName = databaseName
	return testConfig.FormatDSN()
}
