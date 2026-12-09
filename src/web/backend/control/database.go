package control

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "github.com/go-sql-driver/mysql"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// Open connects using the restricted control-plane application DSN and applies
// idempotent control-plane migrations. It never uses the tenant provisioner DSN.
func Open(ctx context.Context, dsn string) (*sql.DB, error) {
	if strings.TrimSpace(dsn) == "" {
		return nil, errors.New("CONTROL_DB_DSN is required")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, fmt.Errorf("open control-plane database: %w", err)
	}
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(5 * time.Minute)
	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("connect to control-plane database: %w", err)
	}
	if err := ApplyMigrations(ctx, db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

// ApplyMigrations applies the embedded control schema only. Catalogue migrations
// are deliberately tenant-specific and are not run by this package.
func ApplyMigrations(ctx context.Context, db *sql.DB) error {
	if db == nil {
		return errors.New("control-plane database is not configured")
	}
	if err := applyMigration(ctx, db, 1, "migrations/000001_control_plane.sql", false); err != nil {
		return err
	}
	if err := applyMigration(ctx, db, 2, "migrations/000002_temporary_passwords.sql", true); err != nil {
		return err
	}
	if err := applyMigration(ctx, db, 3, "migrations/000003_nullable_music_root.sql", true); err != nil {
		return err
	}
	if err := applyMigration(ctx, db, 4, "migrations/000004_awaiting_music_root_state.sql", true); err != nil {
		return err
	}
	return nil
}

func applyMigration(ctx context.Context, db *sql.DB, version uint64, name string, checkApplied bool) error {
	if checkApplied {
		var applied int
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM control_schema_migrations WHERE version = ?", version).Scan(&applied); err != nil {
			return fmt.Errorf("check control-plane migration %d: %w", version, err)
		}
		if applied > 0 {
			return nil
		}
	}
	raw, err := migrationFiles.ReadFile(name)
	if err != nil {
		return fmt.Errorf("read control-plane migration %d: %w", version, err)
	}
	statements := strings.Split(string(raw), ";")
	for _, statement := range statements {
		statement = strings.TrimSpace(statement)
		if statement == "" {
			continue
		}
		lines := strings.Split(statement, "\n")
		var kept []string
		for _, line := range lines {
			if !strings.HasPrefix(strings.TrimSpace(line), "--") {
				kept = append(kept, line)
			}
		}
		statement = strings.TrimSpace(strings.Join(kept, "\n"))
		if statement == "" {
			continue
		}
		if _, err := db.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("apply control-plane migration %d: %w", version, err)
		}
	}
	if _, err := db.ExecContext(ctx, "INSERT IGNORE INTO control_schema_migrations (version) VALUES (?)", version); err != nil {
		return fmt.Errorf("record control-plane migration %d: %w", version, err)
	}
	return nil
}
 
// OpenProvisioner opens the deployment-only MariaDB account used to create
// tenant databases and accounts. Callers must never expose this DB to requests.
func OpenProvisioner(ctx context.Context, dsn string) (*sql.DB, error) {
	if strings.TrimSpace(dsn) == "" {
		return nil, errors.New("DB_PROVISIONER_DSN is required")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, fmt.Errorf("open database provisioner connection: %w", err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("connect database provisioner: %w", err)
	}
	return db, nil
}
