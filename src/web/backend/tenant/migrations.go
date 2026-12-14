package tenant

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"strings"
)

//go:embed migrations/*.sql
var catalogueMigrations embed.FS

// ApplyMigrations creates the per-tenant music catalogue schema. It is called
// only with the tenant's write-scoped database connection.
func ApplyMigrations(ctx context.Context, db *sql.DB) error {
	if db == nil {
		return fmt.Errorf("tenant database is not configured")
	}
	if _, err := db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS music_schema_migrations (
			version INT UNSIGNED NOT NULL PRIMARY KEY,
			applied_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
	`); err != nil {
		return fmt.Errorf("create tenant catalogue migration table: %w", err)
	}

	const version = 1
	var applied int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM music_schema_migrations WHERE version = ?", version).Scan(&applied); err != nil {
		return fmt.Errorf("check tenant catalogue migration %d: %w", version, err)
	}
	if applied > 0 {
		return nil
	}

	raw, err := catalogueMigrations.ReadFile("migrations/000001_music_catalogue.sql")
	if err != nil {
		return fmt.Errorf("read tenant catalogue migration %d: %w", version, err)
	}
	for _, statement := range strings.Split(string(raw), ";") {
		statement = strings.TrimSpace(statement)
		if statement == "" {
			continue
		}
		lines := strings.Split(statement, "\n")
		kept := make([]string, 0, len(lines))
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
			return fmt.Errorf("apply tenant catalogue migration %d: %w", version, err)
		}
	}
	if _, err := db.ExecContext(ctx, "INSERT IGNORE INTO music_schema_migrations (version) VALUES (?)", version); err != nil {
		return fmt.Errorf("record tenant catalogue migration %d: %w", version, err)
	}
	return nil
}
