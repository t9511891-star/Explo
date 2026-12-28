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

// ApplyMigrations creates and upgrades the per-tenant music catalogue schema.
// It is called only with the tenant's write-scoped database connection.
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

	migrations := []struct {
		version uint
		name    string
	}{
		{version: 1, name: "migrations/000001_music_catalogue.sql"},
		{version: 2, name: "migrations/000002_complete_track_metadata.sql"},
		{version: 3, name: "migrations/000003_music_curation_history.sql"},
		{version: 4, name: "migrations/000004_album_release_verification.sql"},
		{version: 5, name: "migrations/000005_stable_album_identity_and_release_type.sql"},
		{version: 6, name: "migrations/000006_original_titles_and_artist_id_lists.sql"},
		{version: 7, name: "migrations/000007_album_release_review_sessions.sql"},
		{version: 8, name: "migrations/000008_durable_verified_album_releases.sql"},
		{version: 9, name: "migrations/000009_musicbrainz_release_track_identity.sql"},
		{version: 10, name: "migrations/000010_verified_release_ledger_decisions.sql"},
		{version: 11, name: "migrations/000011_backfill_legacy_verified_release_records.sql"},
		{version: 12, name: "migrations/000012_track_scoped_release_verification.sql"},
		{version: 13, name: "migrations/000013_artist_single_collection_ids.sql"},
		{version: 14, name: "migrations/000014_preferred_artist_names.sql"},
		{version: 15, name: "migrations/000015_preferred_album_names_and_artwork.sql"},
		{version: 16, name: "migrations/000016_cover_song_relations.sql"},
	}
	for _, migration := range migrations {
		var applied int
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM music_schema_migrations WHERE version = ?", migration.version).Scan(&applied); err != nil {
			return fmt.Errorf("check tenant catalogue migration %d: %w", migration.version, err)
		}
		if applied > 0 {
			continue
		}

		raw, err := catalogueMigrations.ReadFile(migration.name)
		if err != nil {
			return fmt.Errorf("read tenant catalogue migration %d: %w", migration.version, err)
		}
		// Remove full-line SQL comments before splitting statements. Splitting
		// first is unsafe because a comment may itself contain a semicolon,
		// causing its trailing text to be executed as SQL.
		migrationLines := strings.Split(string(raw), "\n")
		keptLines := make([]string, 0, len(migrationLines))
		for _, line := range migrationLines {
			if !strings.HasPrefix(strings.TrimSpace(line), "--") {
				keptLines = append(keptLines, line)
			}
		}
		for _, statement := range strings.Split(strings.Join(keptLines, "\n"), ";") {
			statement = strings.TrimSpace(statement)
			if statement == "" {
				continue
			}
			if _, err := db.ExecContext(ctx, statement); err != nil {
				return fmt.Errorf("apply tenant catalogue migration %d: %w", migration.version, err)
			}
		}
		if _, err := db.ExecContext(ctx, "INSERT IGNORE INTO music_schema_migrations (version) VALUES (?)", migration.version); err != nil {
			return fmt.Errorf("record tenant catalogue migration %d: %w", migration.version, err)
		}
	}
	return nil
}
