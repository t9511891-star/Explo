package backend

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"path/filepath"
	"testing"

	"explo/src/web/backend/tenant"

	_ "github.com/go-sql-driver/mysql"
)

func TestAlbumMetadataTargetsFindMatchingTracksAcrossCurationPartitions(t *testing.T) {
	dsn:=os.Getenv("TEST_MARIADB_DSN")
	if dsn==""{t.Skip("TEST_MARIADB_DSN is not configured")}
	dsn=isolatedBackendTestDSN(t,dsn,"explo_test_album_targets")
	db,err:=sql.Open("mysql",dsn);if err!=nil{t.Fatal(err)}
	defer func(){if err:=db.Close();err!=nil{t.Errorf("close album target test database: %v",err)}}()
	ctx:=context.Background()
	if err:=db.PingContext(ctx);err!=nil{t.Fatal(err)}
	if err:=tenant.ApplyMigrations(ctx,db);err!=nil{t.Fatal(err)}
	root:=t.TempDir()
	env:=tenant.Environment{UserID:"album-target-test",Username:"album-target-test",DatabaseName:"album_target_test",MusicRoot:root,DataRoot:filepath.Join(root,"data"),WriteDB:db,ReadOnlyDB:db}
	if err:=os.MkdirAll(env.DataRoot,0700);err!=nil{t.Fatal(err)}
	artistResult,err:=db.ExecContext(ctx,"INSERT INTO music_artists (name,normalized_name) VALUES (?,?)","Example Artist","example artist")
	if err!=nil{t.Fatal(err)}
	artistID,err:=artistResult.LastInsertId();if err!=nil{t.Fatal(err)}
	albumIDs:=make([]int64,0,2)
	for index,partition:=range []string{"curated","non-curated"}{
		pathHash:=make([]byte,32);pathHash[0]=byte(index+1)
		result,err:=db.ExecContext(ctx,`INSERT INTO music_albums (title,normalized_title,album_artist_id,album_artist_credit,musicbrainz_release_id,relative_path,path_hash,curated)
			VALUES (?,?,?,?,?,?,?,?)`,"Shared Release","shared release",artistID,"Example Artist","11111111-1111-4111-8111-111111111111",partition+"/Example Artist/Shared Release",pathHash,index==0)
		if err!=nil{t.Fatal(err)}
		albumID,err:=result.LastInsertId();if err!=nil{t.Fatal(err)}
		albumIDs=append(albumIDs,albumID)
		trackHash:=make([]byte,32);trackHash[0]=byte(index+11)
		_,err=db.ExecContext(ctx,`INSERT INTO music_tracks (title,normalized_title,album_id,main_artist_id,relative_path,path_hash,duration_ms,curated)
			VALUES (?,?,?,?,?,?,?,?)`,"Track "+partition,"track "+partition,albumID,artistID,partition+"/Example Artist/Shared Release/01 - Track.flac",trackHash,180000,index==0)
		if err!=nil{t.Fatal(err)}
	}
	request:=httptest.NewRequest(http.MethodGet,"/api/ui/music/catalog/album-metadata-targets?album_id="+strconv.FormatInt(albumIDs[0],10),nil)
	tenantContext,err:=tenant.WithContext(request.Context(),env);if err!=nil{t.Fatal(err)}
	request=request.WithContext(tenantContext)
	response:=httptest.NewRecorder()
	(&Server{}).handleAlbumMetadataTargets(response,request)
	if response.Code!=http.StatusOK{t.Fatalf("album metadata targets returned %d: %s",response.Code,response.Body.String())}
	var result struct{Targets []albumMetadataTarget `json:"targets"`}
	if err:=json.NewDecoder(response.Body).Decode(&result);err!=nil{t.Fatal(err)}
	if len(result.Targets)!=2{t.Fatalf("found %d matching tracks; want both curation partitions: %#v",len(result.Targets),result.Targets)}
	if result.Targets[0].Curated==result.Targets[1].Curated{t.Fatalf("matching targets did not include both partitions: %#v",result.Targets)}
}
