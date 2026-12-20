package backend

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"explo/src/web/backend/catalog"
	"explo/src/web/backend/tenant"

	_ "github.com/go-sql-driver/mysql"
)

func TestCatalogueArtistIdentityReusesNameOnlyRowsInEitherScanOrder(t *testing.T) {
	dsn := os.Getenv("TEST_MARIADB_DSN")
	if dsn == "" {
		t.Skip("TEST_MARIADB_DSN is not configured")
	}
	dsn = isolatedBackendTestDSN(t, dsn, "explo_test_artist_identity")
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Errorf("close artist identity test database: %v", err)
		}
	}()
	ctx := context.Background()
	if err := db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	if err := tenant.ApplyMigrations(ctx, db); err != nil {
		t.Fatalf("apply catalogue migrations: %v", err)
	}

	musicRoot := t.TempDir()
	fixtures := map[string]string{
		"a-legacy-first.mp3": `{"format":{"duration":"10","tags":{"title":"Legacy first","artist":"9Lana"}},"streams":[{"codec_type":"audio"}]}`,
		"b-id-second.mp3": `{"format":{"duration":"10","tags":{"title":"ID second","artist":"9Lana","musicbrainz_artistid":"11111111-1111-4111-8111-111111111111"}},"streams":[{"codec_type":"audio"}]}`,
		"c-id-first.mp3": `{"format":{"duration":"10","tags":{"title":"ID first","artist":"Other Artist","musicbrainz_artistid":"22222222-2222-4222-8222-222222222222"}},"streams":[{"codec_type":"audio"}]}`,
		"d-legacy-second.mp3": `{"format":{"duration":"10","tags":{"title":"Legacy second","artist":"Other Artist"}},"streams":[{"codec_type":"audio"}]}`,
	}
	for name := range fixtures {
		if err := os.WriteFile(filepath.Join(musicRoot, name), []byte("audio fixture "+name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ffprobe := filepath.Join(t.TempDir(), "ffprobe")
	var script strings.Builder
	script.WriteString("#!/bin/sh\nfor last do :; done\ncase \"$last\" in\n")
	for name, output := range fixtures {
		fmt.Fprintf(&script, "  *%s) printf '%%s' '%s' ;;\n", name, output)
	}
	script.WriteString("  *) exit 2 ;;\nesac\n")
	if err := os.WriteFile(ffprobe, []byte(script.String()), 0700); err != nil {
		t.Fatal(err)
	}
	oldPath := os.Getenv("PATH")
	if err := os.Setenv("PATH", filepath.Dir(ffprobe)+string(os.PathListSeparator)+oldPath); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Setenv("PATH", oldPath) })

	env := tenant.Environment{
		UserID: "artist-identity-test",
		Username: "artist-identity-test",
		DatabaseName: "artist_identity_test",
		MusicRoot: musicRoot,
		DataRoot: filepath.Join(musicRoot, "data"),
		WriteDB: db,
		ReadOnlyDB: db,
	}
	manager := catalog.NewManager()
	scanID, err := manager.StartScan(env)
	if err != nil {
		t.Fatalf("start artist identity scan: %v", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		status, statusErr := catalog.LatestScan(ctx, db)
		if statusErr != nil {
			t.Fatal(statusErr)
		}
		if status != nil && status.ID == scanID {
			if status.Status == "completed" {
				break
			}
			if status.Status == "failed" {
				t.Fatalf("artist identity scan failed: %s", status.Error)
			}
		}
		if time.Now().After(deadline) {
			manager.StopAll()
			t.Fatalf("artist identity scan %d did not finish", scanID)
		}
		time.Sleep(25 * time.Millisecond)
	}
	manager.StopAll()

	for _, expected := range []struct {
		name string
		mbid string
	}{
		{name: "9Lana", mbid: "11111111-1111-4111-8111-111111111111"},
		{name: "Other Artist", mbid: "22222222-2222-4222-8222-222222222222"},
	} {
		var count int
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM music_artists WHERE normalized_name = ?", strings.ToLower(expected.name)).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Errorf("%s produced %d artist identities; want exactly one", expected.name, count)
		}
		var storedMBID sql.NullString
		if err := db.QueryRowContext(ctx, "SELECT musicbrainz_artist_id FROM music_artists WHERE normalized_name = ?", strings.ToLower(expected.name)).Scan(&storedMBID); err != nil {
			t.Fatal(err)
		}
		if !storedMBID.Valid || storedMBID.String != expected.mbid {
			t.Errorf("%s MusicBrainz ID = %v; want %s", expected.name, storedMBID, expected.mbid)
		}
	}
	var relationshipGroups int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(DISTINCT ta.artist_id) FROM music_track_artists ta INNER JOIN music_artists a ON a.artist_id = ta.artist_id").Scan(&relationshipGroups); err != nil {
		t.Fatal(err)
	}
	if relationshipGroups != 2 {
		t.Errorf("track artist relationships reference %d distinct artists; want 2", relationshipGroups)
	}
}
