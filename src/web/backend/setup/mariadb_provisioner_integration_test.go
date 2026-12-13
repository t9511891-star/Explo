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
	parsedDSN, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if err := installMariaDBProvisioningRoutines(ctx, adminDB); err != nil {
		t.Fatalf("install provisioning routines: %v", err)
	}
	provisionerPassword, err := randomSecret(32)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adminDB.ExecContext(ctx, "CREATE USER IF NOT EXISTS 'explo_provisioner_test'@'%' IDENTIFIED BY '"+provisionerPassword+"'"); err != nil {
		t.Fatal(err)
	}
	if _, err := adminDB.ExecContext(ctx, "ALTER USER 'explo_provisioner_test'@'%' IDENTIFIED BY '"+provisionerPassword+"'"); err != nil {
		t.Fatal(err)
	}
	for _, routine := range []string{"provision_tenant", "create_verify_database", "drop_verify_database"} {
		if _, err := adminDB.ExecContext(ctx, "GRANT EXECUTE ON PROCEDURE explo_control."+routine+" TO 'explo_provisioner_test'@'%' "); err != nil {
			t.Fatalf("grant execute on %s: %v", routine, err)
		}
	}
	if _, err := adminDB.ExecContext(ctx, "GRANT ALL PRIVILEGES ON `explo\\_verify\\_%`.* TO 'explo_provisioner_test'@'%' "); err != nil {
		t.Fatalf("grant restore-verification scope: %v", err)
	}
	provisionerConfig := *parsedDSN
	provisionerConfig.User = "explo_provisioner_test"
	provisionerConfig.Passwd = provisionerPassword
	provisionerConfig.DBName = ""
	provisionerDB, err := sql.Open("mysql", provisionerConfig.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	if err := provisionerDB.PingContext(ctx); err != nil {
		t.Fatalf("connect with restricted provisioner: %v", err)
	}
	if _, err := provisionerDB.ExecContext(ctx, "CREATE USER 'unauthorized_test'@'%'"); err == nil {
		t.Fatal("restricted provisioner unexpectedly created a database account")
	}
	if _, err := provisionerDB.ExecContext(ctx, "CREATE DATABASE explo_t_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"); err == nil {
		t.Fatal("restricted provisioner unexpectedly created a tenant database directly")
	}
	if _, err := provisionerDB.ExecContext(ctx, "GRANT SELECT ON explo_t_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.* TO 'unauthorized_test'@'%'"); err == nil {
		t.Fatal("restricted provisioner unexpectedly granted tenant database privileges directly")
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
		_ = provisionerDB.Close()
		_, _ = adminDB.Exec("DROP USER IF EXISTS 'explo_provisioner_test'@'%'")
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
		AdminDB: provisionerDB,
		ControlDB: controlDB,
		MasterKey: masterKey[:],
		Host: "127.0.0.1",
		Port: "3306",
	}
	adminHost, adminPort, err := net.SplitHostPort(parsedDSN.Addr)
	if err != nil {
		t.Fatal(err)
	}
	backupVerifier := &MariaDBBackupVerifier{
		ControlDB: controlDB,
		AdminDB: provisionerDB,
		Provisioner: provisioner,
		AdminUsername: provisionerConfig.User,
		AdminPassword: provisionerConfig.Passwd,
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



func installMariaDBProvisioningRoutines(ctx context.Context, db *sql.DB) error {
	statements := []string{
		"CREATE OR REPLACE PROCEDURE explo_control.provision_tenant(IN p_user_id CHAR(36), IN p_database VARCHAR(64), IN p_write_user VARCHAR(32), IN p_write_password VARCHAR(128), IN p_read_user VARCHAR(32), IN p_read_password VARCHAR(128)) SQL SECURITY DEFINER BEGIN "+
		"IF NOT EXISTS (SELECT 1 FROM explo_control.tenant_allocations WHERE user_id = p_user_id AND database_name = p_database) OR p_database NOT REGEXP CONCAT('^explo_t_[0-9a-f]+', CHAR(36)) OR CHAR_LENGTH(p_database) <> 40 OR p_write_user <> CONCAT('explo_w_', SUBSTRING(p_database, 9, 22)) OR p_read_user <> CONCAT('explo_r_', SUBSTRING(p_database, 9, 22)) OR p_write_user NOT REGEXP CONCAT('^explo_w_[0-9a-f]+', CHAR(36)) OR CHAR_LENGTH(p_write_user) <> 30 OR p_read_user NOT REGEXP CONCAT('^explo_r_[0-9a-f]+', CHAR(36)) OR CHAR_LENGTH(p_read_user) <> 30 OR CHAR_LENGTH(p_write_password) < 40 OR CHAR_LENGTH(p_write_password) > 64 OR p_write_password NOT REGEXP CONCAT('^[A-Za-z0-9_-]+', CHAR(36)) OR CHAR_LENGTH(p_read_password) < 40 OR CHAR_LENGTH(p_read_password) > 64 OR p_read_password NOT REGEXP CONCAT('^[A-Za-z0-9_-]+', CHAR(36)) THEN SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'invalid tenant provisioning input'; END IF; "+
		"SET @explo_sql = CONCAT('CREATE DATABASE IF NOT EXISTS ', CHAR(96), p_database, CHAR(96), ' CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci'); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; "+
		"SET @explo_sql = CONCAT('CREATE USER IF NOT EXISTS ', QUOTE(p_write_user), '@''%'' IDENTIFIED BY ', QUOTE(p_write_password)); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; "+
		"SET @explo_sql = CONCAT('ALTER USER ', QUOTE(p_write_user), '@''%'' IDENTIFIED BY ', QUOTE(p_write_password)); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; "+
		"SET @explo_sql = CONCAT('GRANT SELECT, INSERT, UPDATE, DELETE, CREATE, ALTER, INDEX, REFERENCES ON ', CHAR(96), p_database, CHAR(96), '.* TO ', QUOTE(p_write_user), '@''%'''); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; "+
		"SET @explo_sql = CONCAT('CREATE USER IF NOT EXISTS ', QUOTE(p_read_user), '@''%'' IDENTIFIED BY ', QUOTE(p_read_password)); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; "+
		"SET @explo_sql = CONCAT('ALTER USER ', QUOTE(p_read_user), '@''%'' IDENTIFIED BY ', QUOTE(p_read_password)); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; "+
		"SET @explo_sql = CONCAT('GRANT SELECT ON ', CHAR(96), p_database, CHAR(96), '.* TO ', QUOTE(p_read_user), '@''%'''); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; END",
		"CREATE OR REPLACE PROCEDURE explo_control.create_verify_database(IN p_database VARCHAR(64)) SQL SECURITY DEFINER BEGIN IF p_database NOT REGEXP CONCAT('^explo_verify_[0-9]+', CHAR(36)) THEN SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'invalid verification database identifier'; END IF; SET @explo_sql = CONCAT('CREATE DATABASE ', CHAR(96), p_database, CHAR(96), ' CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci'); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; END",
		"CREATE OR REPLACE PROCEDURE explo_control.drop_verify_database(IN p_database VARCHAR(64)) SQL SECURITY DEFINER BEGIN IF p_database NOT REGEXP CONCAT('^explo_verify_[0-9]+', CHAR(36)) THEN SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'invalid verification database identifier'; END IF; SET @explo_sql = CONCAT('DROP DATABASE IF EXISTS ', CHAR(96), p_database, CHAR(96)); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; END",
	}
	for _, statement := range statements {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	return nil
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
 OR CHAR_LENGTH(p_database) <> 40 OR p_write_user <> CONCAT('explo_w_', SUBSTRING(p_database, 9, 22)) OR p_read_user <> CONCAT('explo_r_', SUBSTRING(p_database, 9, 22)) OR p_write_user NOT REGEXP '^explo_w_[0-9a-f]+ OR CHAR_LENGTH(p_write_password) > 64 OR p_write_password NOT REGEXP '^[A-Za-z0-9_-]+$' OR CHAR_LENGTH(p_read_password) < 40 OR CHAR_LENGTH(p_read_password) > 64 OR p_read_password NOT REGEXP '^[A-Za-z0-9_-]+$' THEN SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'invalid tenant provisioning input'; END IF; "+
		"SET @explo_sql = CONCAT('CREATE DATABASE IF NOT EXISTS ', CHAR(96), p_database, CHAR(96), ' CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci'); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; "+
		"SET @explo_sql = CONCAT('CREATE USER IF NOT EXISTS ', QUOTE(p_write_user), '@''%'' IDENTIFIED BY ', QUOTE(p_write_password)); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; "+
		"SET @explo_sql = CONCAT('ALTER USER ', QUOTE(p_write_user), '@''%'' IDENTIFIED BY ', QUOTE(p_write_password)); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; "+
		"SET @explo_sql = CONCAT('GRANT SELECT, INSERT, UPDATE, DELETE, CREATE, ALTER, INDEX, REFERENCES ON ', CHAR(96), p_database, CHAR(96), '.* TO ', QUOTE(p_write_user), '@''%'''); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; "+
		"SET @explo_sql = CONCAT('CREATE USER IF NOT EXISTS ', QUOTE(p_read_user), '@''%'' IDENTIFIED BY ', QUOTE(p_read_password)); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; "+
		"SET @explo_sql = CONCAT('ALTER USER ', QUOTE(p_read_user), '@''%'' IDENTIFIED BY ', QUOTE(p_read_password)); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; "+
		"SET @explo_sql = CONCAT('GRANT SELECT ON ', CHAR(96), p_database, CHAR(96), '.* TO ', QUOTE(p_read_user), '@''%'''); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; END",
		"CREATE OR REPLACE PROCEDURE explo_control.create_verify_database(IN p_database VARCHAR(64)) SQL SECURITY DEFINER BEGIN IF p_database NOT REGEXP '^explo_verify_[0-9]+$' THEN SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'invalid verification database identifier'; END IF; SET @explo_sql = CONCAT('CREATE DATABASE ', CHAR(96), p_database, CHAR(96), ' CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci'); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; END",
		"CREATE OR REPLACE PROCEDURE explo_control.drop_verify_database(IN p_database VARCHAR(64)) SQL SECURITY DEFINER BEGIN IF p_database NOT REGEXP '^explo_verify_[0-9]+$' THEN SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'invalid verification database identifier'; END IF; SET @explo_sql = CONCAT('DROP DATABASE IF EXISTS ', CHAR(96), p_database, CHAR(96)); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; END",
	}
	for _, statement := range statements {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	return nil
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
 OR CHAR_LENGTH(p_write_user) <> 30 OR p_read_user NOT REGEXP '^explo_r_[0-9a-f]+ OR CHAR_LENGTH(p_write_password) > 64 OR p_write_password NOT REGEXP '^[A-Za-z0-9_-]+$' OR CHAR_LENGTH(p_read_password) < 40 OR CHAR_LENGTH(p_read_password) > 64 OR p_read_password NOT REGEXP '^[A-Za-z0-9_-]+$' THEN SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'invalid tenant provisioning input'; END IF; "+
		"SET @explo_sql = CONCAT('CREATE DATABASE IF NOT EXISTS ', CHAR(96), p_database, CHAR(96), ' CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci'); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; "+
		"SET @explo_sql = CONCAT('CREATE USER IF NOT EXISTS ', QUOTE(p_write_user), '@''%'' IDENTIFIED BY ', QUOTE(p_write_password)); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; "+
		"SET @explo_sql = CONCAT('ALTER USER ', QUOTE(p_write_user), '@''%'' IDENTIFIED BY ', QUOTE(p_write_password)); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; "+
		"SET @explo_sql = CONCAT('GRANT SELECT, INSERT, UPDATE, DELETE, CREATE, ALTER, INDEX, REFERENCES ON ', CHAR(96), p_database, CHAR(96), '.* TO ', QUOTE(p_write_user), '@''%'''); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; "+
		"SET @explo_sql = CONCAT('CREATE USER IF NOT EXISTS ', QUOTE(p_read_user), '@''%'' IDENTIFIED BY ', QUOTE(p_read_password)); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; "+
		"SET @explo_sql = CONCAT('ALTER USER ', QUOTE(p_read_user), '@''%'' IDENTIFIED BY ', QUOTE(p_read_password)); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; "+
		"SET @explo_sql = CONCAT('GRANT SELECT ON ', CHAR(96), p_database, CHAR(96), '.* TO ', QUOTE(p_read_user), '@''%'''); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; END",
		"CREATE OR REPLACE PROCEDURE explo_control.create_verify_database(IN p_database VARCHAR(64)) SQL SECURITY DEFINER BEGIN IF p_database NOT REGEXP '^explo_verify_[0-9]+$' THEN SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'invalid verification database identifier'; END IF; SET @explo_sql = CONCAT('CREATE DATABASE ', CHAR(96), p_database, CHAR(96), ' CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci'); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; END",
		"CREATE OR REPLACE PROCEDURE explo_control.drop_verify_database(IN p_database VARCHAR(64)) SQL SECURITY DEFINER BEGIN IF p_database NOT REGEXP '^explo_verify_[0-9]+$' THEN SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'invalid verification database identifier'; END IF; SET @explo_sql = CONCAT('DROP DATABASE IF EXISTS ', CHAR(96), p_database, CHAR(96)); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; END",
	}
	for _, statement := range statements {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	return nil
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
 OR CHAR_LENGTH(p_read_user) <> 30 OR CHAR_LENGTH(p_write_password) < 40 OR CHAR_LENGTH(p_write_password) > 64 OR p_write_password NOT REGEXP '^[A-Za-z0-9_-]+$' OR CHAR_LENGTH(p_read_password) < 40 OR CHAR_LENGTH(p_read_password) > 64 OR p_read_password NOT REGEXP '^[A-Za-z0-9_-]+$' THEN SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'invalid tenant provisioning input'; END IF; "+
		"SET @explo_sql = CONCAT('CREATE DATABASE IF NOT EXISTS ', CHAR(96), p_database, CHAR(96), ' CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci'); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; "+
		"SET @explo_sql = CONCAT('CREATE USER IF NOT EXISTS ', QUOTE(p_write_user), '@''%'' IDENTIFIED BY ', QUOTE(p_write_password)); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; "+
		"SET @explo_sql = CONCAT('ALTER USER ', QUOTE(p_write_user), '@''%'' IDENTIFIED BY ', QUOTE(p_write_password)); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; "+
		"SET @explo_sql = CONCAT('GRANT SELECT, INSERT, UPDATE, DELETE, CREATE, ALTER, INDEX, REFERENCES ON ', CHAR(96), p_database, CHAR(96), '.* TO ', QUOTE(p_write_user), '@''%'''); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; "+
		"SET @explo_sql = CONCAT('CREATE USER IF NOT EXISTS ', QUOTE(p_read_user), '@''%'' IDENTIFIED BY ', QUOTE(p_read_password)); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; "+
		"SET @explo_sql = CONCAT('ALTER USER ', QUOTE(p_read_user), '@''%'' IDENTIFIED BY ', QUOTE(p_read_password)); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; "+
		"SET @explo_sql = CONCAT('GRANT SELECT ON ', CHAR(96), p_database, CHAR(96), '.* TO ', QUOTE(p_read_user), '@''%'''); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; END",
		"CREATE OR REPLACE PROCEDURE explo_control.create_verify_database(IN p_database VARCHAR(64)) SQL SECURITY DEFINER BEGIN IF p_database NOT REGEXP '^explo_verify_[0-9]+$' THEN SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'invalid verification database identifier'; END IF; SET @explo_sql = CONCAT('CREATE DATABASE ', CHAR(96), p_database, CHAR(96), ' CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci'); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; END",
		"CREATE OR REPLACE PROCEDURE explo_control.drop_verify_database(IN p_database VARCHAR(64)) SQL SECURITY DEFINER BEGIN IF p_database NOT REGEXP '^explo_verify_[0-9]+$' THEN SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'invalid verification database identifier'; END IF; SET @explo_sql = CONCAT('DROP DATABASE IF EXISTS ', CHAR(96), p_database, CHAR(96)); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; END",
	}
	for _, statement := range statements {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	return nil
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
