package backend

import (
	"context"
	"database/sql"
	"testing"

	mysql "github.com/go-sql-driver/mysql"
)

// installBackendTestProvisioningRoutines installs the same narrowly scoped
// DEFINER routines as the ZimaOS bootstrap. CI's MariaDB service creates the
// explo_control schema, but isolated backend tests use separate control
// databases, so the routines must be installed explicitly in that schema.
func installBackendTestProvisioningRoutines(t *testing.T, dsn string) {
	t.Helper()
	parsed, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatalf("parse MariaDB test DSN: %v", err)
	}
	parsed.DBName = ""
	db, err := sql.Open("mysql", parsed.FormatDSN())
	if err != nil {
		t.Fatalf("open MariaDB routine installer connection: %v", err)
	}
	defer func() { if err := db.Close(); err != nil { t.Errorf("close MariaDB routine installer connection: %v", err) } }()
	ctx := context.Background()
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("connect MariaDB routine installer: %v", err)
	}

	statements := []string{
		"CREATE OR REPLACE PROCEDURE explo_control.provision_tenant(IN p_database VARCHAR(64), IN p_write_user VARCHAR(32), IN p_write_password VARCHAR(128), IN p_read_user VARCHAR(32), IN p_read_password VARCHAR(128)) SQL SECURITY DEFINER BEGIN " +
			"IF p_database NOT REGEXP CONCAT('^explo_t_[0-9a-f]+', CHAR(36)) OR CHAR_LENGTH(p_database) <> 40 OR p_write_user <> CONCAT('explo_w_', SUBSTRING(p_database, 9, 22)) OR p_read_user <> CONCAT('explo_r_', SUBSTRING(p_database, 9, 22)) OR p_write_user NOT REGEXP CONCAT('^explo_w_[0-9a-f]+', CHAR(36)) OR CHAR_LENGTH(p_write_user) <> 30 OR p_read_user NOT REGEXP CONCAT('^explo_r_[0-9a-f]+', CHAR(36)) OR CHAR_LENGTH(p_read_user) <> 30 OR CHAR_LENGTH(p_write_password) < 40 OR CHAR_LENGTH(p_write_password) > 64 OR p_write_password NOT REGEXP CONCAT('^[A-Za-z0-9_-]+', CHAR(36)) OR CHAR_LENGTH(p_read_password) < 40 OR CHAR_LENGTH(p_read_password) > 64 OR p_read_password NOT REGEXP CONCAT('^[A-Za-z0-9_-]+', CHAR(36)) THEN SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'invalid tenant provisioning input'; END IF; " +
			"SET @explo_sql = CONCAT('CREATE DATABASE IF NOT EXISTS ', CHAR(96), p_database, CHAR(96), ' CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci'); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; " +
			"SET @explo_sql = CONCAT('CREATE USER IF NOT EXISTS ', QUOTE(p_write_user), '@''%'' IDENTIFIED BY ', QUOTE(p_write_password)); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; " +
			"SET @explo_sql = CONCAT('ALTER USER ', QUOTE(p_write_user), '@''%'' IDENTIFIED BY ', QUOTE(p_write_password)); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; " +
			"SET @explo_sql = CONCAT('GRANT SELECT, INSERT, UPDATE, DELETE, CREATE, ALTER, INDEX, REFERENCES ON ', CHAR(96), p_database, CHAR(96), '.* TO ', QUOTE(p_write_user), '@''%'''); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; " +
			"SET @explo_sql = CONCAT('CREATE USER IF NOT EXISTS ', QUOTE(p_read_user), '@''%'' IDENTIFIED BY ', QUOTE(p_read_password)); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; " +
			"SET @explo_sql = CONCAT('ALTER USER ', QUOTE(p_read_user), '@''%'' IDENTIFIED BY ', QUOTE(p_read_password)); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; " +
			"SET @explo_sql = CONCAT('GRANT SELECT ON ', CHAR(96), p_database, CHAR(96), '.* TO ', QUOTE(p_read_user), '@''%'''); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; END",
		"CREATE OR REPLACE PROCEDURE explo_control.create_verify_database(IN p_database VARCHAR(64)) SQL SECURITY DEFINER BEGIN IF p_database NOT REGEXP CONCAT('^explo_verify_[0-9]+', CHAR(36)) THEN SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'invalid verification database identifier'; END IF; SET @explo_sql = CONCAT('CREATE DATABASE ', CHAR(96), p_database, CHAR(96), ' CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci'); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; END",
		"CREATE OR REPLACE PROCEDURE explo_control.drop_verify_database(IN p_database VARCHAR(64)) SQL SECURITY DEFINER BEGIN IF p_database NOT REGEXP CONCAT('^explo_verify_[0-9]+', CHAR(36)) THEN SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'invalid verification database identifier'; END IF; SET @explo_sql = CONCAT('DROP DATABASE IF EXISTS ', CHAR(96), p_database, CHAR(96)); PREPARE explo_stmt FROM @explo_sql; EXECUTE explo_stmt; DEALLOCATE PREPARE explo_stmt; END",
	}
	for _, statement := range statements {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatalf("install MariaDB test provisioning routine: %v", err)
		}
	}
}
