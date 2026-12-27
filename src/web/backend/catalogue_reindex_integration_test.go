package backend

import (
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"explo/src/web/backend/catalog"
	"explo/src/web/backend/tenant"

	_ "github.com/go-sql-driver/mysql"
)

func TestCatalogueReindexRebuildsFromFiles(t *testing.T) {
	dsn := os.Getenv("TEST_MARIADB_DSN")
	if dsn == "" { t.Skip("TEST_MARIADB_DSN is not configured") }
	dsn = isolatedBackendTestDSN(t, dsn, "explo_test_catalogue_reindex")
	db, err := sql.Open("mysql", dsn)
	if err != nil { t.Fatal(err) }
	defer func() { if err := db.Close(); err != nil { t.Errorf("close test database: %v", err) } }()
	ctx := context.Background()
	if err := db.PingContext(ctx); err != nil { t.Fatal(err) }
	if err := tenant.ApplyMigrations(ctx, db); err != nil { t.Fatal(err) }
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "non-curated", "Fresh Artist"), 0755); err != nil { t.Fatal(err) }
	writeIntegrationTestWAV(t, filepath.Join(root, "non-curated", "Fresh Artist", "Fresh Track.wav"))
	env := tenant.Environment{UserID:"reindex-success-user", Username:"reindex-success", DatabaseName:"reindex_success", MusicRoot:root, DataRoot:filepath.Join(root,"data"), WriteDB:db, ReadOnlyDB:db}

	if _, err := db.ExecContext(ctx, "INSERT INTO music_artists (name,normalized_name) VALUES ('Stale Artist','stale artist')"); err != nil { t.Fatal(err) }
	if _, err := db.ExecContext(ctx, "INSERT INTO music_playlists (name,source,source_id) VALUES ('Old playlist','explo','old-playlist')"); err != nil { t.Fatal(err) }
	manager := catalog.NewManager()
	if err := manager.StartReindex(env); err != nil { t.Fatalf("start reindex: %v", err) }
	waitForReindexStatus(t, manager, env.UserID, "completed")
	var count int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM music_tracks WHERE relative_path=?", "non-curated/Fresh Artist/Fresh Track.wav").Scan(&count); err != nil { t.Fatal(err) }
	if count != 1 { t.Fatalf("freshly indexed track count=%d; want 1", count) }
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM music_artists WHERE normalized_name='stale artist'").Scan(&count); err != nil { t.Fatal(err) }
	if count != 0 { t.Fatal("reindex retained stale artist identity") }
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM music_playlists").Scan(&count); err != nil { t.Fatal(err) }
	if count != 0 { t.Fatal("reindex retained playlist data that cannot be reconstructed from audio tags") }
}

func TestCatalogueReindexRestoresExplicitlyVerifiedReleaseFromDurableLedger(t *testing.T) {
	dsn := os.Getenv("TEST_MARIADB_DSN")
	if dsn == "" { t.Skip("TEST_MARIADB_DSN is not configured") }
	dsn = isolatedBackendTestDSN(t, dsn, "explo_test_reindex_verified_release")
	db, err := sql.Open("mysql", dsn)
	if err != nil { t.Fatal(err) }
	defer func() { if err := db.Close(); err != nil { t.Errorf("close test database: %v", err) } }()
	ctx := context.Background()
	if err := db.PingContext(ctx); err != nil { t.Fatal(err) }
	if err := tenant.ApplyMigrations(ctx, db); err != nil { t.Fatal(err) }

	root := t.TempDir()
	relativePath := filepath.Join("non-curated","Example Artist","Example Album","01 - Example Track.wav")
	absolutePath := filepath.Join(root,relativePath)
	if err := os.MkdirAll(filepath.Dir(absolutePath),0755); err != nil { t.Fatal(err) }
	writeTaggedIntegrationTestWAV(t,absolutePath,"Example Track","Example Artist","Example Album")
	env := tenant.Environment{UserID:"reindex-verified-user",Username:"reindex-verified",DatabaseName:"reindex_verified",MusicRoot:root,DataRoot:filepath.Join(root,"data"),WriteDB:db,ReadOnlyDB:db}
	manager := catalog.NewManager()
	if err := manager.StartReindex(env); err != nil { t.Fatalf("initial catalogue scan: %v",err) }
	waitForReindexStatus(t,manager,env.UserID,"completed")

	var albumID,trackID int64
	var fileHash []byte
	if err := db.QueryRowContext(ctx,`SELECT a.album_id,t.track_id,t.file_hash
		FROM music_albums a JOIN music_tracks t ON t.album_id=a.album_id
		WHERE t.relative_path=? AND t.is_missing=0`,filepath.ToSlash(relativePath)).Scan(&albumID,&trackID,&fileHash); err != nil {
		t.Fatalf("load initially indexed album and track: %v",err)
	}
	if len(fileHash)!=32 { t.Fatalf("initial file hash has %d bytes; want SHA-256",len(fileHash)) }

	artistID := "123e4567-e89b-12d3-a456-426614174000"
	guestID := "223e4567-e89b-12d3-a456-426614174000"
	recordingID := "323e4567-e89b-12d3-a456-426614174000"
	releaseTrackID := "423e4567-e89b-12d3-a456-426614174000"
	releaseID := "523e4567-e89b-12d3-a456-426614174000"
	groupID := "623e4567-e89b-12d3-a456-426614174000"
	review := catalog.AlbumReleaseReview{
		AlbumID:albumID,ReleaseID:releaseID,ReleaseTitle:"Example Album",
		ReleaseArtistCredit:"Example Artist & Guest Artist",
		ReleaseArtistCredits:[]catalog.MusicBrainzArtistCredit{
			{Name:"Example Artist",ID:artistID,JoinPhrase:" & "},
			{Name:"Guest Artist",ID:guestID},
		},
		ReleaseDate:"2025-01-02",ReleaseStatus:"Official",ReleaseType:"Single",
		ReleaseGroupID:groupID,AlbumArtistMusicBrainzID:artistID+";"+guestID,
		ReleaseTrackCount:1,LocalTrackCount:1,MatchedTrackCount:1,SafeFileHashCount:1,
		Eligible:true,
		Tracks:[]catalog.AlbumReleaseTrackReview{{
			TrackID:trackID,RelativePath:filepath.ToSlash(relativePath),LocalTitle:"Example Track",
			LocalArtist:"Example Artist & Guest Artist",Matched:true,MatchedBy:"recording-id",
			ReleaseTrackTitle:"Example Track",RecordingID:recordingID,
			MusicBrainzReleaseTrackID:releaseTrackID,
			ReleaseArtistCredit:"Example Artist & Guest Artist",
			ReleaseArtistCredits:[]catalog.MusicBrainzArtistCredit{
				{Name:"Example Artist",ID:artistID,JoinPhrase:" & "},
				{Name:"Guest Artist",ID:guestID},
			},
			ReleaseArtistIDs:artistID+";"+guestID,DiscNumber:1,TrackNumber:"1",
			FileHash:hex.EncodeToString(fileHash),
		}},
	}
	evidence,err:=json.Marshal(review)
	if err!=nil { t.Fatal(err) }
	if _,err:=db.ExecContext(ctx,`INSERT INTO music_album_release_verifications
		(album_id,release_id,decision,release_title,release_artist_credit,release_date,
		 release_track_count,matched_track_count,evidence_json,reviewed_at)
		VALUES (?,?,'verified',?,?,?,?,?,?,NOW())`,albumID,releaseID,review.ReleaseTitle,
		review.ReleaseArtistCredit,review.ReleaseDate,review.ReleaseTrackCount,review.MatchedTrackCount,string(evidence));err!=nil { t.Fatal(err) }
	if _,err:=db.ExecContext(ctx,`INSERT INTO music_verified_album_releases
		(source_album_id,release_id,release_group_id,release_title,release_artist_credit,
		 release_date,release_status,release_type,evidence_json,provenance,metadata_version,verified_at)
		VALUES (?,?,?,?,?,?,?,?,?,'explicit_review',1,NOW())`,albumID,releaseID,groupID,
		review.ReleaseTitle,review.ReleaseArtistCredit,review.ReleaseDate,review.ReleaseStatus,
		"Single",string(evidence));err!=nil { t.Fatal(err) }
	if _,err:=db.ExecContext(ctx,`INSERT INTO music_artist_name_preferences (musicbrainz_artist_id,preferred_name) VALUES (?,?)`,artistID,"Preferred Example Artist");err!=nil { t.Fatal(err) }
	albumPreferenceID := "723e4567-e89b-12d3-a456-426614174000"
	if _,err:=db.ExecContext(ctx,`INSERT INTO music_album_name_preferences
		(preference_id,musicbrainz_release_id,canonical_album_title,canonical_album_artist_credit,preferred_name,evidence_json)
		VALUES (?,?,?,?,?,?)`,albumPreferenceID,releaseID,"Example Album","Example Artist & Guest Artist","Preferred Example Album",`{"releaseId":"`+releaseID+`"}`);err!=nil { t.Fatal(err) }
	coverRelationID := "823e4567-e89b-12d3-a456-426614174000"
	if _,err:=db.ExecContext(ctx,`INSERT INTO music_cover_song_relations
		(cover_relation_id,source_track_id,covering_recording_id,original_recording_id,covering_artist_credit,covering_artist_ids,original_title,original_artist_credit,original_artist_ids,cover_album_title,evidence_json)
		VALUES (?,?,?,?,?,?,?,?,?,?,?)`,coverRelationID,trackID,recordingID,"923e4567-e89b-12d3-a456-426614174000","Cover Artist",artistID,"Original Song","Original Artist",guestID,"Covers - Cover Artist",`{"approved":true}`);err!=nil { t.Fatal(err) }
	if _,err:=db.ExecContext(ctx,`INSERT INTO music_cover_song_verifications
		(cover_relation_id,release_id,decision,evidence_json,provenance)
		VALUES (?,?, 'verified', ?, 'manual_review')`,coverRelationID,releaseID,`{"manualEvidence":"reviewed"}`);err!=nil { t.Fatal(err) }

	// The second reindex deletes/rebuilds the ordinary catalogue tables. The
	// independent ledger must restore the exact verified relationship and ordered
	// artist-credit IDs without needing the release IDs to have been in the file.
	if err := manager.StartReindex(env); err != nil { t.Fatalf("verified-release reindex: %v",err) }
	waitForReindexStatus(t,manager,env.UserID,"completed")

	var rebuiltAlbumID int64
	var storedReleaseID,storedGroupID,storedType string
	if err:=db.QueryRowContext(ctx,`SELECT album_id,musicbrainz_release_id,musicbrainz_release_group_id,release_type
		FROM music_albums WHERE title='Example Album'`).Scan(&rebuiltAlbumID,&storedReleaseID,&storedGroupID,&storedType);err!=nil { t.Fatalf("verified album relationship was not restored: %v",err) }
	if storedReleaseID!=releaseID || storedGroupID!=groupID || storedType!="Single" { t.Fatalf("restored album identity=(%q,%q,%q)",storedReleaseID,storedGroupID,storedType) }
	var rebuiltTrackID int64
	var storedRecordingID,storedReleaseTrackID string
	if err:=db.QueryRowContext(ctx,`SELECT track_id,musicbrainz_recording_id,musicbrainz_release_track_id
		FROM music_tracks WHERE relative_path=?`,filepath.ToSlash(relativePath)).Scan(&rebuiltTrackID,&storedRecordingID,&storedReleaseTrackID);err!=nil { t.Fatal(err) }
	if storedRecordingID!=recordingID || storedReleaseTrackID!=releaseTrackID { t.Fatalf("restored track identities=(%q,%q)",storedRecordingID,storedReleaseTrackID) }
	var verificationCount int
	if err:=db.QueryRowContext(ctx,`SELECT COUNT(*) FROM music_album_release_verifications
		WHERE album_id=? AND release_id=? AND decision='verified'`,rebuiltAlbumID,releaseID).Scan(&verificationCount);err!=nil { t.Fatal(err) }
	if verificationCount!=1 { t.Fatalf("restored verification count=%d; want 1",verificationCount) }
	var artistRelations int
	if err:=db.QueryRowContext(ctx,`SELECT COUNT(*) FROM music_track_artists ta
		JOIN music_artists a ON a.artist_id=ta.artist_id WHERE ta.track_id=? AND
		a.musicbrainz_artist_id IN (?,?)`,rebuiltTrackID,artistID,guestID).Scan(&artistRelations);err!=nil { t.Fatal(err) }
	if artistRelations!=2 { t.Fatalf("restored ordered track artist relations=%d; want both verified artist IDs",artistRelations) }
	var primaryRelations int
	if err:=db.QueryRowContext(ctx,`SELECT COUNT(*) FROM music_track_artists ta
		JOIN music_artists a ON a.artist_id=ta.artist_id
		WHERE ta.track_id=? AND ta.artist_role='primary' AND a.musicbrainz_artist_id IN (?,?)`,
		rebuiltTrackID,artistID,guestID).Scan(&primaryRelations);err!=nil { t.Fatal(err) }
	if primaryRelations!=2 { t.Fatalf("restored ordinary joined artist credit has %d primary artists; want 2",primaryRelations) }
	var durableCount int
	if err:=db.QueryRowContext(ctx,"SELECT COUNT(*) FROM music_verified_album_releases WHERE release_id=? AND decision='verified'",releaseID).Scan(&durableCount);err!=nil { t.Fatal(err) }
	if durableCount!=1 { t.Fatalf("durable verified ledger count=%d; want 1",durableCount) }
	var preferredName string
	if err:=db.QueryRowContext(ctx,"SELECT preferred_name FROM music_artist_name_preferences WHERE musicbrainz_artist_id=?",artistID).Scan(&preferredName);err!=nil { t.Fatalf("preferred artist name did not survive reindex: %v",err) }
	if preferredName!="Preferred Example Artist" { t.Fatalf("preferred artist name after reindex=%q",preferredName) }
	var preferredAlbum string
	if err:=db.QueryRowContext(ctx,"SELECT preferred_name FROM music_album_name_preferences WHERE preference_id=?",albumPreferenceID).Scan(&preferredAlbum);err!=nil { t.Fatalf("preferred album name did not survive reindex: %v",err) }
	if preferredAlbum!="Preferred Example Album" { t.Fatalf("preferred album name after reindex=%q",preferredAlbum) }
	var coverOriginalTitle,coverAlbum string
	if err:=db.QueryRowContext(ctx,"SELECT original_title,cover_album_title FROM music_cover_song_relations WHERE cover_relation_id=?",coverRelationID).Scan(&coverOriginalTitle,&coverAlbum);err!=nil { t.Fatalf("cover relationship did not survive reindex: %v",err) }
	if coverOriginalTitle!="Original Song" || coverAlbum!="Covers - Cover Artist" { t.Fatalf("cover relationship after reindex=(%q,%q)",coverOriginalTitle,coverAlbum) }
	var coverVerificationCount int
	if err:=db.QueryRowContext(ctx,"SELECT COUNT(*) FROM music_cover_song_verifications WHERE cover_relation_id=? AND decision='verified'",coverRelationID).Scan(&coverVerificationCount);err!=nil { t.Fatal(err) }
	if coverVerificationCount!=1 { t.Fatalf("cover verification records after reindex=%d; want 1",coverVerificationCount) }
}

func TestCatalogueReindexRestoresPreviousCatalogueOnFileFailure(t *testing.T) {
	dsn := os.Getenv("TEST_MARIADB_DSN")
	if dsn == "" { t.Skip("TEST_MARIADB_DSN is not configured") }
	dsn = isolatedBackendTestDSN(t, dsn, "explo_test_catalogue_reindex_rollback")
	db, err := sql.Open("mysql", dsn)
	if err != nil { t.Fatal(err) }
	defer func() { if err := db.Close(); err != nil { t.Errorf("close test database: %v", err) } }()
	ctx := context.Background()
	if err := db.PingContext(ctx); err != nil { t.Fatal(err) }
	if err := tenant.ApplyMigrations(ctx, db); err != nil { t.Fatal(err) }
	root := t.TempDir()
	writeIntegrationTestWAV(t, filepath.Join(root, "valid.wav"))
	if err := os.WriteFile(filepath.Join(root, "invalid.mp3"), []byte("not an audio file"), 0600); err != nil { t.Fatal(err) }
	env := tenant.Environment{UserID:"reindex-rollback-user", Username:"reindex-rollback", DatabaseName:"reindex_rollback", MusicRoot:root, DataRoot:filepath.Join(root,"data"), WriteDB:db, ReadOnlyDB:db}
	if _, err := db.ExecContext(ctx, "INSERT INTO music_artists (name,normalized_name) VALUES ('Keep Artist','keep artist')"); err != nil { t.Fatal(err) }
	ledgerEvidence := `{"albumId":99,"releaseId":"123e4567-e89b-12d3-a456-426614174000","tracks":[],"localTrackCount":0}`
	if _, err := db.ExecContext(ctx,`INSERT INTO music_verified_album_releases
		(source_album_id,release_id,release_title,release_artist_credit,evidence_json,provenance)
		VALUES (99,'123e4567-e89b-12d3-a456-426614174000','Keep Verified','Keep Artist',?,'legacy_database')`,ledgerEvidence); err != nil { t.Fatal(err) }
	if _, err := db.ExecContext(ctx,`INSERT INTO music_artist_name_preferences (musicbrainz_artist_id,preferred_name) VALUES (?,?)`,"223e4567-e89b-12d3-a456-426614174000","Rollback Preferred Artist"); err != nil { t.Fatal(err) }
	if _,err:=db.ExecContext(ctx,`INSERT INTO music_album_name_preferences
		(preference_id,preferred_name,evidence_json) VALUES (?,?,?)`,"323e4567-e89b-12d3-a456-426614174000","Rollback Album",`{"identity":"rollback"}`);err!=nil { t.Fatal(err) }
	if _,err:=db.ExecContext(ctx,`INSERT INTO music_cover_song_relations
		(cover_relation_id,covering_artist_ids,original_title,original_artist_credit,original_artist_ids,evidence_json)
		VALUES (?,?,?,?,?,?)`,"423e4567-e89b-12d3-a456-426614174000","","Rollback Original","Rollback Artist","",`{"rollback":true}`);err!=nil { t.Fatal(err) }
	if _,err:=db.ExecContext(ctx,`INSERT INTO music_cover_song_verifications
		(cover_relation_id,decision,evidence_json) VALUES (?,'verified',?)`,"423e4567-e89b-12d3-a456-426614174000",`{"verified":true}`);err!=nil { t.Fatal(err) }
	manager := catalog.NewManager()
	if err := manager.StartReindex(env); err != nil { t.Fatalf("start reindex: %v", err) }
	status := waitForReindexStatus(t, manager, env.UserID, "failed")
	if status.Error == "" { t.Fatal("failed reindex did not expose its reason") }
	var count int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM music_artists WHERE normalized_name='keep artist'").Scan(&count); err != nil { t.Fatal(err) }
	if count != 1 { t.Fatal("failed reindex did not restore the previous artist catalogue") }
	var ledgerCount int
	var restoredEvidence string
	if err := db.QueryRowContext(ctx,`SELECT COUNT(*),MAX(evidence_json) FROM music_verified_album_releases
		WHERE release_id='123e4567-e89b-12d3-a456-426614174000'`).Scan(&ledgerCount,&restoredEvidence); err != nil { t.Fatal(err) }
	if ledgerCount != 1 || restoredEvidence != ledgerEvidence {
		t.Fatalf("failed reindex did not restore the durable verification ledger: count=%d evidence=%q",ledgerCount,restoredEvidence)
	}
	var preferredName string
	if err := db.QueryRowContext(ctx,"SELECT preferred_name FROM music_artist_name_preferences WHERE musicbrainz_artist_id=?","223e4567-e89b-12d3-a456-426614174000").Scan(&preferredName); err != nil { t.Fatalf("failed reindex did not restore preferred artist name: %v",err) }
	if preferredName != "Rollback Preferred Artist" { t.Fatalf("preferred artist name after failed reindex=%q",preferredName) }
	var restoredPreferredAlbum string
	if err:=db.QueryRowContext(ctx,"SELECT preferred_name FROM music_album_name_preferences WHERE preference_id=?","323e4567-e89b-12d3-a456-426614174000").Scan(&restoredPreferredAlbum);err!=nil { t.Fatalf("failed reindex did not restore preferred album name: %v",err) }
	if restoredPreferredAlbum!="Rollback Album" { t.Fatalf("preferred album name after failed reindex=%q",restoredPreferredAlbum) }
	var restoredCoverTitle string
	if err:=db.QueryRowContext(ctx,"SELECT original_title FROM music_cover_song_relations WHERE cover_relation_id=?","423e4567-e89b-12d3-a456-426614174000").Scan(&restoredCoverTitle);err!=nil { t.Fatalf("failed reindex did not restore cover relationship: %v",err) }
	if restoredCoverTitle!="Rollback Original" { t.Fatalf("cover relationship after failed reindex=%q",restoredCoverTitle) }
	var restoredCoverVerifications int
	if err:=db.QueryRowContext(ctx,"SELECT COUNT(*) FROM music_cover_song_verifications WHERE cover_relation_id=? AND decision='verified'","423e4567-e89b-12d3-a456-426614174000").Scan(&restoredCoverVerifications);err!=nil { t.Fatal(err) }
	if restoredCoverVerifications!=1 { t.Fatalf("cover verification records after failed reindex=%d; want 1",restoredCoverVerifications) }
}


func writeTaggedIntegrationTestWAV(t *testing.T, path, title, artist, album string) {
	t.Helper()
	writeIntegrationTestWAV(t,path)
	wav,err:=os.ReadFile(path)
	if err!=nil { t.Fatal(err) }
	var info []byte
	info=append(info,[]byte("INFO")...)
	appendInfo:=func(id,value string) {
		payload:=append([]byte(value),0)
		info=append(info,[]byte(id)...)
		size:=make([]byte,4)
		binary.LittleEndian.PutUint32(size,uint32(len(payload)))
		info=append(info,size...)
		info=append(info,payload...)
		if len(payload)%2!=0 { info=append(info,0) }
	}
	appendInfo("INAM",title)
	appendInfo("IART",artist)
	appendInfo("IPRD",album)
	list:=[]byte("LIST")
	size:=make([]byte,4)
	binary.LittleEndian.PutUint32(size,uint32(len(info)))
	list=append(list,size...)
	list=append(list,info...)
	wav=append(wav,list...)
	binary.LittleEndian.PutUint32(wav[4:8],uint32(len(wav)-8))
	if err:=os.WriteFile(path,wav,0600);err!=nil { t.Fatal(err) }
}

func waitForReindexStatus(t *testing.T, manager *catalog.Manager, userID, expected string) *catalog.ReindexStatus {
	t.Helper()
	deadline := time.Now().Add(20*time.Second)
	for time.Now().Before(deadline) {
		status := manager.ReindexStatus(userID)
		if status != nil && status.Status == expected { return status }
		time.Sleep(25*time.Millisecond)
	}
	t.Fatalf("reindex did not reach %q; latest status: %#v", expected, manager.ReindexStatus(userID))
	return nil
}
