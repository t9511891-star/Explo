package backend

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"

	"explo/src/web/backend/catalog"
	"explo/src/web/backend/tenant"

	_ "github.com/go-sql-driver/mysql"
)

func TestExactPlaylistDuplicateLookupChecksBothLibraryPartitions(t *testing.T) {
	dsn := os.Getenv("TEST_MARIADB_DSN")
	if dsn == "" {
		t.Skip("TEST_MARIADB_DSN is not configured")
	}
	dsn = isolatedBackendTestDSN(t, dsn, "explo_test_exact_playlist_duplicates")
	db, err := sql.Open("mysql", dsn)
	if err != nil { t.Fatal(err) }
	defer func() { if err := db.Close(); err != nil { t.Errorf("close test database: %v", err) } }()
	ctx := context.Background()
	if err := db.PingContext(ctx); err != nil { t.Fatal(err) }
	if err := tenant.ApplyMigrations(ctx, db); err != nil { t.Fatal(err) }

	artistResult, err := db.ExecContext(ctx, "INSERT INTO music_artists (name, normalized_name) VALUES (?, ?)", "Hakos Baelz", "hakos baelz")
	if err != nil { t.Fatal(err) }
	artistID, err := artistResult.LastInsertId()
	if err != nil { t.Fatal(err) }
	otherArtistResult, err := db.ExecContext(ctx, "INSERT INTO music_artists (name, normalized_name) VALUES (?, ?)", "Another Artist", "another artist")
	if err != nil { t.Fatal(err) }
	otherArtistID, err := otherArtistResult.LastInsertId()
	if err != nil { t.Fatal(err) }

	insertTrack := func(id byte, title, normalizedTitle string, mainArtistID int64, artistCredit string, path string, curated, missing bool) {
		t.Helper()
		hash := make([]byte, 32)
		hash[0] = id
		_, err := db.ExecContext(ctx, `INSERT INTO music_tracks
			(title, normalized_title, main_artist_id, artist_credit, relative_path, path_hash, curated, is_missing)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, title, normalizedTitle, mainArtistID, artistCredit, path, hash, curated, missing)
		if err != nil { t.Fatal(err) }
	}
	insertTrack(1, "PSYCHO", "psycho", artistID, "Hakos Baelz", "curated/Hakos Baelz/Pandæmonium/PSYCHO.mp3", true, false)
	insertTrack(2, "Already Here", "already here", artistID, "Hakos Baelz", "non-curated/Hakos Baelz/Other/Already Here.mp3", false, false)
	insertTrack(3, "PSYCHO", "psycho", otherArtistID, "Another Artist", "non-curated/Another Artist/Album/PSYCHO.mp3", false, false)
	insertTrack(4, "Missing Track", "missing track", artistID, "Hakos Baelz", "curated/Hakos Baelz/Old/Missing Track.mp3", true, true)

	selected := []catalog.SimilarTrackQuery{
		{Title: " psycho ", Artist: "Hakos Baelz", MainArtist: "Hakos Baelz"},
		{Title: "Already Here", Artist: "Hakos Baelz", MainArtist: "Hakos Baelz"},
		{Title: "PSYCHO", Artist: "Another Artist", MainArtist: "Another Artist"},
		{Title: "Missing Track", Artist: "Hakos Baelz", MainArtist: "Hakos Baelz"},
		{Title: "PSYCHO (Live)", Artist: "Hakos Baelz", MainArtist: "Hakos Baelz"},
	}
	matches, err := catalog.FindExactTrackMatches(ctx, db, selected)
	if err != nil { t.Fatal(err) }
	key := func(title, artist string) string { return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(title)), " ")) + "\x00" + strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(artist)), " ")) }
	for _, expected := range []struct{ title, artist string }{{"PSYCHO","Hakos Baelz"},{"Already Here","Hakos Baelz"},{"PSYCHO","Another Artist"}} {
		if !matches[key(expected.title, expected.artist)] { t.Fatalf("expected exact match for %s — %s", expected.title, expected.artist) }
	}
	for _, absent := range []struct{ title, artist string }{{"Missing Track","Hakos Baelz"},{"PSYCHO (Live)","Hakos Baelz"}} {
		if matches[key(absent.title, absent.artist)] { t.Fatalf("unexpected match for %s — %s", absent.title, absent.artist) }
	}
}
