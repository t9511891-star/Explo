package folderrepair

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"explo/src/web/backend/tenant"
)

func testService(t *testing.T) Service {
	t.Helper()
	root:=t.TempDir()
	music:=filepath.Join(root,"music")
	data:=filepath.Join(root,"data")
	if err:=os.MkdirAll(filepath.Join(music,"curated","Example Artist"),0755);err!=nil{t.Fatal(err)}
	if err:=os.MkdirAll(data,0700);err!=nil{t.Fatal(err)}
	return Service{MusicRoot:music,DataRoot:data}
}

func TestScanAndApplyCreatesOnlyMissingArtistMirrorAndCopiesArtwork(t *testing.T){
	s:=testService(t)
	artwork:=filepath.Join(s.MusicRoot,"curated","Example Artist","artist.jpg")
	content:=[]byte("image fixture")
	if err:=os.WriteFile(artwork,content,0644);err!=nil{t.Fatal(err)}
	plan,err:=s.Scan(context.Background())
	if err!=nil{t.Fatal(err)}
	if len(plan.Operations)!=1{t.Fatalf("expected one operation, got %d",len(plan.Operations))}
	op:=plan.Operations[0]
	if op.Kind!="create_artist_mirror"||op.ArtworkName!="artist.jpg"||op.SourceSHA==""{t.Fatalf("unexpected operation: %#v",op)}
	result,err:=s.Apply(context.Background(),plan.ID,[]string{op.ID})
	if err!=nil{t.Fatal(err)}
	if len(result.Applied)!=1||result.Applied[0]!=op.ID{t.Fatalf("unexpected apply result: %#v",result)}
	got,err:=os.ReadFile(filepath.Join(s.MusicRoot,"non-curated","Example Artist","artist.jpg"))
	if err!=nil{t.Fatal(err)}
	if string(got)!=string(content){t.Fatal("artist artwork copy differs from source")}
	if _,err:=s.Apply(context.Background(),plan.ID,[]string{op.ID});!errors.Is(err,ErrStalePlan){t.Fatalf("expected a stale plan after its destination was created, got %v",err)}
	// Re-applying an old plan must not roll back the mirror created by the
	// successful first apply; stale preconditions are checked before journaling.
	got,err=os.ReadFile(filepath.Join(s.MusicRoot,"non-curated","Example Artist","artist.jpg"))
	if err!=nil{t.Fatalf("stale re-apply removed the existing mirror artwork: %v",err)}
	if string(got)!=string(content){t.Fatalf("stale re-apply changed mirror artwork: %q",got)}
	if _,err:=s.Scan(context.Background());err!=nil{t.Fatalf("stale re-apply left a recovery journal that blocks scanning: %v",err)}
}

func TestScanAndApplyRemovesOrphanedEmptyNonCuratedArtistFolder(t *testing.T) {
	s := testService(t)
	artistRoot := filepath.Join(s.MusicRoot, "non-curated", "Orphan Artist")
	deepEmpty := filepath.Join(artistRoot, "Empty Album", "Disc 1")
	if err := os.MkdirAll(deepEmpty, 0755); err != nil { t.Fatal(err) }
	plan, err := s.Scan(context.Background())
	if err != nil { t.Fatal(err) }
	var removals []Operation
	for _, op := range plan.Operations {
		if op.Kind == "remove_empty_folder" && strings.HasPrefix(op.Destination, "non-curated/Orphan Artist") {
			removals = append(removals, op)
		}
	}
	if len(removals) != 3 { t.Fatalf("expected deepest directory, album and artist folder removals, got %#v", removals) }
	ids := make([]string, 0, len(removals))
	for _, op := range removals { ids = append(ids, op.ID) }
	if _, err := s.Apply(context.Background(), plan.ID, ids); err != nil { t.Fatal(err) }
	if _, err := os.Lstat(artistRoot); !os.IsNotExist(err) { t.Fatalf("orphan artist folder remains: %v", err) }
}

func TestScanPreservesNonCuratedArtistFolderWhenItContainsAnyFile(t *testing.T) {
	for _, relative := range []string{"artist.jpg", ".hidden", "Nested/notes.txt"} {
		t.Run(relative, func(t *testing.T) {
			s := testService(t)
			artistRoot := filepath.Join(s.MusicRoot, "non-curated", "Keep Artist")
			file := filepath.Join(artistRoot, filepath.FromSlash(relative))
			if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil { t.Fatal(err) }
			if err := os.WriteFile(file, []byte("keep"), 0600); err != nil { t.Fatal(err) }
			plan, err := s.Scan(context.Background())
			if err != nil { t.Fatal(err) }
			for _, op := range plan.Operations {
				if op.Kind == "remove_empty_folder" && strings.HasPrefix(op.Destination, "non-curated/Keep Artist") {
					t.Fatalf("artist subtree containing %q was scheduled for removal: %#v", relative, op)
				}
			}
		})
	}
}

func TestScanPreservesEmptyNonCuratedArtistFolderWithCuratedCounterpart(t *testing.T) {
	s := testService(t)
	artistRoot := filepath.Join(s.MusicRoot, "non-curated", "Example Artist")
	if err := os.MkdirAll(filepath.Join(artistRoot, "Empty Album"), 0755); err != nil { t.Fatal(err) }
	plan, err := s.Scan(context.Background())
	if err != nil { t.Fatal(err) }
	for _, op := range plan.Operations {
		if op.Kind == "remove_empty_folder" && op.Destination == "non-curated/Example Artist" {
			t.Fatalf("matching curated artist folder should preserve the artist directory: %#v", op)
		}
	}
}

func TestScanDoesNotCreateMirrorForNonCuratedOnlyArtist(t *testing.T){
	s:=testService(t)
	if err:=os.RemoveAll(filepath.Join(s.MusicRoot,"curated"));err!=nil{t.Fatal(err)}
	artistFolder := filepath.Join(s.MusicRoot,"non-curated","Only Here")
	if err:=os.MkdirAll(artistFolder,0755);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(filepath.Join(artistFolder,"track.flac"),[]byte("audio"),0644);err!=nil{t.Fatal(err)}
	plan,err:=s.Scan(context.Background())
	if err!=nil{t.Fatal(err)}
	if len(plan.Operations)!=0{t.Fatalf("non-curated-only artist should be valid: %#v",plan.Operations)}
}

func TestScanReportsArtworkConflictWithoutChoosingEitherImage(t *testing.T){
	s:=testService(t)
	curated:=filepath.Join(s.MusicRoot,"curated","Example Artist","artist.jpg")
	if err:=os.WriteFile(curated,[]byte("curated"),0644);err!=nil{t.Fatal(err)}
	other:=filepath.Join(s.MusicRoot,"non-curated","Example Artist","artist.jpg")
	if err:=os.MkdirAll(filepath.Dir(other),0755);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(other,[]byte("non-curated"),0644);err!=nil{t.Fatal(err)}
	plan,err:=s.Scan(context.Background())
	if err!=nil{t.Fatal(err)}
	if len(plan.ArtworkConflicts)!=1{t.Fatalf("expected one artwork conflict, got %d",len(plan.ArtworkConflicts))}
	if len(plan.Operations)!=2{t.Fatalf("expected two explicit, opposite-direction artwork choices: %#v",plan.Operations)}
	for _,operation:=range plan.Operations{if operation.Kind!="replace_artist_artwork"||operation.Source==operation.Destination||operation.DestinationSHA==""||operation.BackupPath==""{t.Fatalf("artwork choice is not a reviewed backup-backed operation: %#v",operation)}}
}

func TestScanAndApplyRemovesOnlyProvenEmptyAlbumDirectory(t *testing.T){
	s:=testService(t)
	empty:=filepath.Join(s.MusicRoot,"curated","Example Artist","Empty Album")
	if err:=os.MkdirAll(empty,0755);err!=nil{t.Fatal(err)}
	plan,err:=s.Scan(context.Background());if err!=nil{t.Fatal(err)}
	var operation *Operation
	for i:=range plan.Operations{if plan.Operations[i].Kind=="remove_empty_folder"{operation=&plan.Operations[i];break}}
	if operation==nil{t.Fatalf("expected empty album folder operation: %#v",plan.Operations)}
	if _,err:=s.Apply(context.Background(),plan.ID,[]string{operation.ID});err!=nil{t.Fatal(err)}
	if _,err:=os.Stat(empty);!os.IsNotExist(err){t.Fatalf("empty album directory remains: %v",err)}
}

func TestEmptyDirectoryRemovalRejectsFolderThatGainedContent(t *testing.T){
	s:=testService(t)
	empty:=filepath.Join(s.MusicRoot,"curated","Example Artist","Empty Album")
	if err:=os.MkdirAll(empty,0755);err!=nil{t.Fatal(err)}
	plan,err:=s.Scan(context.Background());if err!=nil{t.Fatal(err)}
	var operation *Operation
	for i:=range plan.Operations{if plan.Operations[i].Kind=="remove_empty_folder"{operation=&plan.Operations[i];break}}
	if operation==nil{t.Fatal("expected empty folder operation")}
	file:=filepath.Join(empty,"keep.txt")
	if err:=os.WriteFile(file,[]byte("do not remove"),0600);err!=nil{t.Fatal(err)}
	if _,err:=s.Apply(context.Background(),plan.ID,[]string{operation.ID});!errors.Is(err,ErrStalePlan){t.Fatalf("expected stale plan, got %v",err)}
	if _,err:=os.Stat(file);err!=nil{t.Fatalf("folder content was removed: %v",err)}
}

func TestArtistMirrorApplyRejectsRemovedSourceFolder(t *testing.T){
	s:=testService(t)
	plan,err:=s.Scan(context.Background());if err!=nil{t.Fatal(err)}
	var operation *Operation
	for i:=range plan.Operations{if plan.Operations[i].Kind=="create_artist_mirror"{operation=&plan.Operations[i];break}}
	if operation==nil{t.Fatal("expected missing artist mirror operation")}
	if err:=os.RemoveAll(filepath.Join(s.MusicRoot,"curated","Example Artist"));err!=nil{t.Fatal(err)}
	if _,err:=s.Apply(context.Background(),plan.ID,[]string{operation.ID});!errors.Is(err,ErrStalePlan){t.Fatalf("expected stale plan, got %v",err)}
	if _,err:=os.Stat(filepath.Join(s.MusicRoot,"non-curated","Example Artist"));!os.IsNotExist(err){t.Fatalf("mirror was created after its source disappeared: %v",err)}
}

func TestScanAndApplyCopiesMissingArtistArtworkWithoutOverwriting(t *testing.T){
	s:=testService(t)
	source:=filepath.Join(s.MusicRoot,"curated","Example Artist","artist.jpg")
	if err:=os.WriteFile(source,[]byte("artwork bytes"),0644);err!=nil{t.Fatal(err)}
	destinationDir:=filepath.Join(s.MusicRoot,"non-curated","Example Artist")
	if err:=os.MkdirAll(destinationDir,0755);err!=nil{t.Fatal(err)}
	plan,err:=s.Scan(context.Background());if err!=nil{t.Fatal(err)}
	var operation *Operation
	for i:=range plan.Operations{if plan.Operations[i].Kind=="copy_artist_artwork"{operation=&plan.Operations[i];break}}
	if operation==nil{t.Fatalf("expected artwork copy operation: %#v",plan.Operations)}
	if _,err:=s.Apply(context.Background(),plan.ID,[]string{operation.ID});err!=nil{t.Fatal(err)}
	got,err:=os.ReadFile(filepath.Join(destinationDir,"artist.jpg"));if err!=nil{t.Fatal(err)}
	if string(got)!="artwork bytes"{t.Fatalf("unexpected copied artwork %q",got)}
}

func TestArtworkCopyRejectsExistingDestination(t *testing.T){
	s:=testService(t)
	source:=filepath.Join(s.MusicRoot,"curated","Example Artist","artist.jpg")
	if err:=os.WriteFile(source,[]byte("source artwork"),0644);err!=nil{t.Fatal(err)}
	destinationDir:=filepath.Join(s.MusicRoot,"non-curated","Example Artist")
	if err:=os.MkdirAll(destinationDir,0755);err!=nil{t.Fatal(err)}
	plan,err:=s.Scan(context.Background());if err!=nil{t.Fatal(err)}
	var operation *Operation
	for i:=range plan.Operations{if plan.Operations[i].Kind=="copy_artist_artwork"{operation=&plan.Operations[i];break}}
	if operation==nil{t.Fatal("expected artwork copy operation")}
	destination:=filepath.Join(destinationDir,"artist.jpg")
	if err:=os.WriteFile(destination,[]byte("user artwork"),0644);err!=nil{t.Fatal(err)}
	if _,err:=s.Apply(context.Background(),plan.ID,[]string{operation.ID});!errors.Is(err,ErrStalePlan){t.Fatalf("expected stale plan, got %v",err)}
	got,err:=os.ReadFile(destination);if err!=nil{t.Fatal(err)}
	if string(got)!="user artwork"{t.Fatal("existing artwork was overwritten")}
}

func TestScanAndApplyMovesMisplacedTrackToIndexedAlbumFolder(t *testing.T) {
	s:=testService(t)
	sourceRel:="curated/Example Artist/Wrong Album/01 - Track.flac"
	source:=filepath.Join(s.MusicRoot,filepath.FromSlash(sourceRel))
	if err:=os.MkdirAll(filepath.Dir(source),0755);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(source,[]byte("audio fixture"),0644);err!=nil{t.Fatal(err)}
	s.Tracks=[]TrackLocation{{RelativePath:sourceRel,AlbumTitle:"Correct Album"}}
	plan,err:=s.Scan(context.Background());if err!=nil{t.Fatal(err)}
	var operation *Operation
	for i:=range plan.Operations{if plan.Operations[i].Kind=="move_misplaced_track"{operation=&plan.Operations[i];break}}
	if operation==nil{t.Fatalf("expected misplaced track operation: %#v",plan.Operations)}
	if operation.Source!=sourceRel||operation.Destination!="curated/Example Artist/Correct Album/01 - Track.flac"{t.Fatalf("unexpected move plan: %#v",operation)}
	result,err:=s.Apply(context.Background(),plan.ID,[]string{operation.ID});if err!=nil{t.Fatal(err)}
	if len(result.Applied)!=1{t.Fatalf("unexpected apply result: %#v",result)}
	if _,err:=os.Stat(source);!os.IsNotExist(err){t.Fatalf("source file still exists: %v",err)}
	destination:=filepath.Join(s.MusicRoot,filepath.FromSlash(operation.Destination))
	got,err:=os.ReadFile(destination);if err!=nil{t.Fatal(err)}
	if string(got)!="audio fixture"{t.Fatalf("audio content changed: %q",got)}
}

func TestMisplacedTrackRepairRejectsChangedSource(t *testing.T) {
	s:=testService(t)
	sourceRel:="curated/Example Artist/Wrong Album/01 - Track.flac"
	source:=filepath.Join(s.MusicRoot,filepath.FromSlash(sourceRel))
	if err:=os.MkdirAll(filepath.Dir(source),0755);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(source,[]byte("original"),0644);err!=nil{t.Fatal(err)}
	s.Tracks=[]TrackLocation{{RelativePath:sourceRel,AlbumTitle:"Correct Album"}}
	plan,err:=s.Scan(context.Background());if err!=nil{t.Fatal(err)}
	var operation *Operation
	for i:=range plan.Operations{if plan.Operations[i].Kind=="move_misplaced_track"{operation=&plan.Operations[i];break}}
	if operation==nil{t.Fatal("expected misplaced track operation")}
	if err:=os.WriteFile(source,[]byte("changed"),0644);err!=nil{t.Fatal(err)}
	if _,err:=s.Apply(context.Background(),plan.ID,[]string{operation.ID});!errors.Is(err,ErrStalePlan){t.Fatalf("expected stale plan, got %v",err)}
	if _,err:=os.Stat(source);err!=nil{t.Fatalf("changed source was moved: %v",err)}
}

func TestArtworkConflictChoiceReplacesOnlySelectedSideAndKeepsBackup(t *testing.T) {
	s:=testService(t)
	curated:=filepath.Join(s.MusicRoot,"curated","Example Artist","artist.jpg")
	nonCurated:=filepath.Join(s.MusicRoot,"non-curated","Example Artist","artist.jpg")
	if err:=os.MkdirAll(filepath.Dir(nonCurated),0755);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(curated,[]byte("curated artwork"),0644);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(nonCurated,[]byte("non-curated artwork"),0644);err!=nil{t.Fatal(err)}
	plan,err:=s.Scan(context.Background());if err!=nil{t.Fatal(err)}
	var selected *Operation
	for i:=range plan.Operations{
		op:=&plan.Operations[i]
		if op.Kind=="replace_artist_artwork"&&op.Source=="curated/Example Artist/artist.jpg"&&op.Destination=="non-curated/Example Artist/artist.jpg"{selected=op;break}
	}
	if selected==nil{t.Fatalf("expected explicit artwork choice operations: %#v",plan.Operations)}
	if _,err:=s.Apply(context.Background(),plan.ID,[]string{selected.ID});err!=nil{t.Fatal(err)}
	got,err:=os.ReadFile(nonCurated);if err!=nil{t.Fatal(err)}
	if string(got)!="curated artwork"{t.Fatalf("destination was not replaced with selected artwork: %q",got)}
	backup,err:=tenant.ResolveWithinRoot(s.DataRoot,selected.BackupPath);if err!=nil{t.Fatal(err)}
	backupBytes,err:=os.ReadFile(backup);if err!=nil{t.Fatal(err)}
	if string(backupBytes)!="non-curated artwork"{t.Fatalf("original destination backup was not retained: %q",backupBytes)}
	curatedBytes,err:=os.ReadFile(curated);if err!=nil{t.Fatal(err)}
	if string(curatedBytes)!="curated artwork"{t.Fatalf("source artwork was changed: %q",curatedBytes)}
}

func TestFolderRepairExclusionsProtectEntireArtistSubtree(t *testing.T) {
	s:=testService(t)
	emptyAlbum:=filepath.Join(s.MusicRoot,"curated","Example Artist","Empty Album")
	if err:=os.MkdirAll(emptyAlbum,0755);err!=nil{t.Fatal(err)}
	sourceRel:="curated/Example Artist/Wrong Album/01 - Track.flac"
	source:=filepath.Join(s.MusicRoot,filepath.FromSlash(sourceRel))
	if err:=os.MkdirAll(filepath.Dir(source),0755);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(source,[]byte("audio"),0644);err!=nil{t.Fatal(err)}
	s.Tracks=[]TrackLocation{{RelativePath:sourceRel,AlbumTitle:"Correct Album"}}
	s.ExcludedPaths=[]string{"curated/Example Artist"}
	plan,err:=s.Scan(context.Background());if err!=nil{t.Fatal(err)}
	if len(plan.Operations)!=0||len(plan.ArtworkConflicts)!=0{t.Fatalf("excluded artist subtree must not produce repair work: %#v %#v",plan.Operations,plan.ArtworkConflicts)}
}

func TestScanRecoversInterruptedMisplacedTrackMoveFromJournal(t *testing.T) {
	s:=testService(t)
	sourceRel:="curated/Example Artist/Wrong Album/01 - Track.flac"
	destinationRel:="curated/Example Artist/Correct Album/01 - Track.flac"
	source:=filepath.Join(s.MusicRoot,filepath.FromSlash(sourceRel))
	destination:=filepath.Join(s.MusicRoot,filepath.FromSlash(destinationRel))
	if err:=os.MkdirAll(filepath.Dir(source),0755);err!=nil{t.Fatal(err)}
	if err:=os.MkdirAll(filepath.Dir(destination),0755);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(source,[]byte("recover me"),0644);err!=nil{t.Fatal(err)}
	hash,err:=hashFile(source);if err!=nil{t.Fatal(err)}
	op:=Operation{Kind:"move_misplaced_track",Source:sourceRel,Destination:destinationRel,SourceSHA:hash}
	op.ID=operationID(op)
	journalDir,err:=s.journalDir();if err!=nil{t.Fatal(err)}
	journalPath:=filepath.Join(journalDir,"interrupted.json")
	if err:=s.writeJournal(journalPath,applyJournal{PlanID:"interrupted",Started:[]Operation{op},CreatedAt:time.Now().UTC().Format(time.RFC3339)});err!=nil{t.Fatal(err)}
	if err:=os.Rename(source,destination);err!=nil{t.Fatal(err)}
	if _,err:=s.Scan(context.Background());err!=nil{t.Fatalf("scan recovery failed: %v",err)}
	got,err:=os.ReadFile(source);if err!=nil{t.Fatalf("original track was not restored: %v",err)}
	if string(got)!="recover me"{t.Fatalf("recovered track content changed: %q",got)}
	if _,err:=os.Stat(destination);!os.IsNotExist(err){t.Fatalf("interrupted destination remains: %v",err)}
	if _,err:=os.Stat(journalPath);!os.IsNotExist(err){t.Fatalf("recovery journal was not cleared: %v",err)}
}

func TestScanRecoversInterruptedArtworkReplacementFromBackup(t *testing.T) {
	s:=testService(t)
	source:=filepath.Join(s.MusicRoot,"curated","Example Artist","artist.jpg")
	destination:=filepath.Join(s.MusicRoot,"non-curated","Example Artist","artist.jpg")
	if err:=os.MkdirAll(filepath.Dir(destination),0755);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(source,[]byte("selected artwork"),0644);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(destination,[]byte("original artwork"),0644);err!=nil{t.Fatal(err)}
	sourceSHA,err:=hashFile(source);if err!=nil{t.Fatal(err)}
	destinationSHA,err:=hashFile(destination);if err!=nil{t.Fatal(err)}
	op:=Operation{Kind:"replace_artist_artwork",Source:"curated/Example Artist/artist.jpg",Destination:"non-curated/Example Artist/artist.jpg",SourceSHA:sourceSHA,DestinationSHA:destinationSHA}
	op.ID=operationID(op)
	op.BackupPath=filepath.ToSlash(filepath.Join("folder-repair-backups",op.ID+".bak"))
	backup,err:=tenant.ResolveWithinRoot(s.DataRoot,op.BackupPath);if err!=nil{t.Fatal(err)}
	if err:=os.MkdirAll(filepath.Dir(backup),0700);err!=nil{t.Fatal(err)}
	if err:=copyNoFollow(destination,backup,destinationSHA);err!=nil{t.Fatal(err)}
	if err:=replaceNoFollow(source,destination,sourceSHA,destinationSHA);err!=nil{t.Fatal(err)}
	journalDir,err:=s.journalDir();if err!=nil{t.Fatal(err)}
	journalPath:=filepath.Join(journalDir,"interrupted-artwork.json")
	if err:=s.writeJournal(journalPath,applyJournal{PlanID:"interrupted-artwork",Started:[]Operation{op},CreatedAt:time.Now().UTC().Format(time.RFC3339)});err!=nil{t.Fatal(err)}
	if _,err:=s.Scan(context.Background());err!=nil{t.Fatalf("scan recovery failed: %v",err)}
	got,err:=os.ReadFile(destination);if err!=nil{t.Fatal(err)}
	if string(got)!="original artwork"{t.Fatalf("original artwork was not restored: %q",got)}
}

func TestFolderRepairSkipsTrackPathsThatTraverseSymlinks(t *testing.T) {
	s:=testService(t)
	realAlbum:=filepath.Join(s.MusicRoot,"non-curated","Example Artist","Real Album")
	if err:=os.MkdirAll(realAlbum,0755);err!=nil{t.Fatal(err)}
	link:=filepath.Join(s.MusicRoot,"curated","Example Artist","Linked Album")
	if err:=os.Symlink(realAlbum,link);err!=nil{t.Fatal(err)}
	s.Tracks=[]TrackLocation{{RelativePath:"curated/Example Artist/Linked Album/01 - Track.flac",AlbumTitle:"Expected Album"}}
	plan,err:=s.Scan(context.Background());if err!=nil{t.Fatal(err)}
	for _,operation:=range plan.Operations{if operation.Kind=="move_misplaced_track"{t.Fatalf("repair followed a symlinked track path: %#v",operation)}}
}

func TestFolderRepairRejectsSymlinkedPartitionRoot(t *testing.T) {
	s:=testService(t)
	curated:=filepath.Join(s.MusicRoot,"curated")
	if err:=os.RemoveAll(curated);err!=nil{t.Fatal(err)}
	if err:=os.Symlink(filepath.Join(s.MusicRoot,"non-curated"),curated);err!=nil{t.Fatal(err)}
	if _,err:=s.Scan(context.Background());err==nil{t.Fatal("scan accepted a symlinked curated partition root")}
}

func TestApplyRollsBackEarlierSelectedOperationWhenLaterOperationIsStale(t *testing.T) {
	s:=testService(t)
	sourceOne:=filepath.Join(s.MusicRoot,"curated","Example Artist","artist.jpg")
	sourceTwo:=filepath.Join(s.MusicRoot,"curated","Second Artist","artist.jpg")
	destinationOne:=filepath.Join(s.MusicRoot,"non-curated","Example Artist","artist.jpg")
	destinationTwo:=filepath.Join(s.MusicRoot,"non-curated","Second Artist","artist.jpg")
	for _,path:=range []string{filepath.Dir(sourceOne),filepath.Dir(sourceTwo),filepath.Dir(destinationOne),filepath.Dir(destinationTwo)}{
		if err:=os.MkdirAll(path,0755);err!=nil{t.Fatal(err)}
	}
	if err:=os.WriteFile(sourceOne,[]byte("first artwork"),0644);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(sourceTwo,[]byte("second source"),0644);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(destinationTwo,[]byte("pre-existing destination"),0644);err!=nil{t.Fatal(err)}
	hashOne,err:=hashFile(sourceOne);if err!=nil{t.Fatal(err)}
	hashTwo,err:=hashFile(sourceTwo);if err!=nil{t.Fatal(err)}
	first:=Operation{Kind:"copy_artist_artwork",Source:"curated/Example Artist/artist.jpg",Destination:"non-curated/Example Artist/artist.jpg",SourceSHA:hashOne}
	first.ID=operationID(first)
	second:=Operation{Kind:"copy_artist_artwork",Source:"curated/Second Artist/artist.jpg",Destination:"non-curated/Second Artist/artist.jpg",SourceSHA:hashTwo}
	second.ID=operationID(second)
	plan:=Plan{ID:"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",Operations:[]Operation{first,second},ArtworkConflicts:[]ArtworkConflict{}}
	planDir,err:=s.planDir();if err!=nil{t.Fatal(err)}
	encoded,err:=json.Marshal(plan);if err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(filepath.Join(planDir,plan.ID+".json"),encoded,0600);err!=nil{t.Fatal(err)}
	if _,err:=s.Apply(context.Background(),plan.ID,[]string{first.ID,second.ID});!errors.Is(err,ErrStalePlan){t.Fatalf("expected stale second operation, got %v",err)}
	if _,err:=os.Stat(destinationOne);!os.IsNotExist(err){t.Fatalf("earlier selected operation was not rolled back: %v",err)}
	got,err:=os.ReadFile(destinationTwo);if err!=nil{t.Fatal(err)}
	if string(got)!="pre-existing destination"{t.Fatalf("pre-existing destination changed: %q",got)}
}


func TestScanRepairsArtistAndAlbumFolderMismatchAndPreservesDiscFolder(t *testing.T) {
	s:=testService(t)
	sourceRel:="non-curated/Old Artist/Wrong Album/Disc 2/02 - Track.flac"
	source:=filepath.Join(s.MusicRoot,filepath.FromSlash(sourceRel))
	if err:=os.MkdirAll(filepath.Dir(source),0755);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(source,[]byte("audio"),0644);err!=nil{t.Fatal(err)}
	s.Tracks=[]TrackLocation{{RelativePath:sourceRel,ArtistTitle:"Correct Artist",AlbumTitle:"Correct Album"}}
	plan,err:=s.Scan(context.Background());if err!=nil{t.Fatal(err)}
	var move *Operation
	for i:=range plan.Operations{if plan.Operations[i].Kind=="move_misplaced_track"{move=&plan.Operations[i];break}}
	if move==nil{t.Fatalf("expected artist and album folder repair: %#v",plan)}
	want:="non-curated/Correct Artist/Correct Album/Disc 2/02 - Track.flac"
	if move.Destination!=want{t.Fatalf("destination %q, want %q",move.Destination,want)}
	applied,err:=s.Apply(context.Background(),plan.ID,[]string{move.ID});if err!=nil{t.Fatal(err)}
	if len(applied.Operations)!=1 || applied.Operations[0].Source!=sourceRel || applied.Operations[0].Destination!=want {
		t.Fatalf("apply result did not expose the exact completed move for catalogue synchronization: %#v",applied.Operations)
	}
	got,err:=os.ReadFile(filepath.Join(s.MusicRoot,filepath.FromSlash(want)));if err!=nil{t.Fatal(err)}
	if string(got)!="audio"{t.Fatalf("moved audio changed: %q",got)}
}

func TestScanReportsAlbumFolderCollisionWithoutOverwriting(t *testing.T) {
	s:=testService(t)
	sourceRel:="curated/Example Artist/Wrong Album/01 - Track.flac"
	source:=filepath.Join(s.MusicRoot,filepath.FromSlash(sourceRel))
	destination:=filepath.Join(s.MusicRoot,"curated","Example Artist","Correct Album","01 - Track.flac")
	if err:=os.MkdirAll(filepath.Dir(source),0755);err!=nil{t.Fatal(err)}
	if err:=os.MkdirAll(filepath.Dir(destination),0755);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(source,[]byte("source"),0644);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(destination,[]byte("keep destination"),0644);err!=nil{t.Fatal(err)}
	s.Tracks=[]TrackLocation{{RelativePath:sourceRel,ArtistTitle:"Example Artist",AlbumTitle:"Correct Album"}}
	plan,err:=s.Scan(context.Background());if err!=nil{t.Fatal(err)}
	if len(plan.PathConflicts)!=1{t.Fatalf("expected explicit collision, got %#v",plan.PathConflicts)}
	if len(plan.Operations)!=0{t.Fatalf("collision must not create a move operation: %#v",plan.Operations)}
	if _,err:=s.Apply(context.Background(),plan.ID,[]string{"00000000000000000000000000000000"});err==nil{t.Fatal("collision plan must not authorize an unlisted operation")}
	got,err:=os.ReadFile(destination);if err!=nil{t.Fatal(err)}
	if string(got)!="keep destination"{t.Fatalf("destination was overwritten: %q",got)}
}

func TestCorruptRecoveryJournalBlocksScanWithoutMutatingLibrary(t *testing.T) {
	s:=testService(t)
	journalDir,err:=s.journalDir();if err!=nil{t.Fatal(err)}
	journal:=filepath.Join(journalDir,"corrupt.json")
	if err:=os.WriteFile(journal,[]byte("{not valid json"),0600);err!=nil{t.Fatal(err)}
	artist:=filepath.Join(s.MusicRoot,"curated","Example Artist")
	if _,err:=s.Scan(context.Background());err==nil{t.Fatal("corrupt recovery journal should block scan")}
	if _,err:=os.Stat(artist);err!=nil{t.Fatalf("library was modified after corrupt journal: %v",err)}
	if _,err:=os.Stat(journal);err!=nil{t.Fatalf("corrupt journal should be retained for manual recovery: %v",err)}
}

func TestRecoveryIsIdempotentAfterJournalRemoval(t *testing.T) {
	s:=testService(t)
	sourceRel:="curated/Example Artist/Wrong Album/01 - Track.flac"
	destinationRel:="curated/Example Artist/Correct Album/01 - Track.flac"
	source:=filepath.Join(s.MusicRoot,filepath.FromSlash(sourceRel))
	destination:=filepath.Join(s.MusicRoot,filepath.FromSlash(destinationRel))
	if err:=os.MkdirAll(filepath.Dir(source),0755);err!=nil{t.Fatal(err)}
	if err:=os.MkdirAll(filepath.Dir(destination),0755);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(source,[]byte("recover once"),0644);err!=nil{t.Fatal(err)}
	hash,err:=hashFile(source);if err!=nil{t.Fatal(err)}
	op:=Operation{Kind:"move_misplaced_track",Source:sourceRel,Destination:destinationRel,SourceSHA:hash};op.ID=operationID(op)
	journalDir,err:=s.journalDir();if err!=nil{t.Fatal(err)}
	journal:=filepath.Join(journalDir,"idempotent.json")
	if err:=s.writeJournal(journal,applyJournal{PlanID:"idempotent",Started:[]Operation{op}});err!=nil{t.Fatal(err)}
	if err:=os.Rename(source,destination);err!=nil{t.Fatal(err)}
	if err:=s.recoverJournals(context.Background());err!=nil{t.Fatal(err)}
	if err:=s.recoverJournals(context.Background());err!=nil{t.Fatalf("second recovery should be a no-op: %v",err)}
	got,err:=os.ReadFile(source);if err!=nil{t.Fatal(err)}
	if string(got)!="recover once"{t.Fatalf("recovered source changed: %q",got)}
}


func TestScanReportsTracksThatShareOneRepairDestination(t *testing.T) {
	s:=testService(t)
	firstRel:="curated/Example Artist/Old Album A/01 - Track.flac"
	secondRel:="curated/Example Artist/Old Album B/01 - Track.flac"
	for rel,content:=range map[string]string{firstRel:"first audio",secondRel:"second audio"} {
		path:=filepath.Join(s.MusicRoot,filepath.FromSlash(rel))
		if err:=os.MkdirAll(filepath.Dir(path),0755);err!=nil{t.Fatal(err)}
		if err:=os.WriteFile(path,[]byte(content),0644);err!=nil{t.Fatal(err)}
	}
	s.Tracks=[]TrackLocation{
		{RelativePath:firstRel,ArtistTitle:"Example Artist",AlbumTitle:"Correct Album"},
		{RelativePath:secondRel,ArtistTitle:"Example Artist",AlbumTitle:"Correct Album"},
	}
	plan,err:=s.Scan(context.Background())
	if err!=nil{t.Fatal(err)}
	if len(plan.PathConflicts)!=2{t.Fatalf("expected both source tracks to be identified as conflicting, got %#v",plan.PathConflicts)}
	if len(plan.Operations)!=0{t.Fatalf("conflicting destination must not authorize either move or unrelated mirror operation: %#v",plan.Operations)}
	for rel,want:=range map[string]string{firstRel:"first audio",secondRel:"second audio"} {
		got,readErr:=os.ReadFile(filepath.Join(s.MusicRoot,filepath.FromSlash(rel)))
		if readErr!=nil{t.Fatal(readErr)}
		if string(got)!=want{t.Fatalf("source %q changed: %q",rel,got)}
	}
}


func TestVerifiedSingleMovesDirectlyIntoArtistSinglesFolder(t *testing.T) {
	s := testService(t)
	sourceRel := "curated/Example Artist/Old Release/01 - BALALAIKA.flac"
	source := filepath.Join(s.MusicRoot, filepath.FromSlash(sourceRel))
	if err := os.MkdirAll(filepath.Dir(source), 0755); err != nil { t.Fatal(err) }
	if err := os.WriteFile(source, []byte("single audio bytes"), 0644); err != nil { t.Fatal(err) }
	s.Tracks = []TrackLocation{{RelativePath: sourceRel, ArtistTitle: "Example Artist", AlbumTitle: "", VerifiedSingle: true}}

	plan, err := s.Scan(context.Background())
	if err != nil { t.Fatal(err) }
	var move *Operation
	for i := range plan.Operations {
		if plan.Operations[i].Kind == "move_misplaced_track" && strings.Contains(plan.Operations[i].Reason, "verified as a Single") {
			move = &plan.Operations[i]
			break
		}
	}
	if move == nil { t.Fatalf("verified single move was not planned: %#v", plan.Operations) }
	if move.Destination != "curated/Example Artist/Singles/01 - BALALAIKA.flac" {
		t.Fatalf("single was not routed directly into Singles: %#v", move)
	}
	if _, err := s.Apply(context.Background(), plan.ID, []string{move.ID}); err != nil { t.Fatal(err) }
	got, err := os.ReadFile(filepath.Join(s.MusicRoot, filepath.FromSlash(move.Destination)))
	if err != nil { t.Fatal(err) }
	if string(got) != "single audio bytes" { t.Fatalf("audio bytes changed during move: %q", got) }
	if _, err := os.Stat(source); !os.IsNotExist(err) { t.Fatalf("original source still exists after move: %v", err) }
}

func TestVerifiedSinglesWithSameFilenameGetUniqueNames(t *testing.T) {
	s := testService(t)
	firstRel := "curated/Example Artist/Release A/01 - Intro.flac"
	secondRel := "curated/Example Artist/Release B/01 - Intro.flac"
	for rel, data := range map[string]string{firstRel: "first release audio", secondRel: "second release audio"} {
		path := filepath.Join(s.MusicRoot, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil { t.Fatal(err) }
		if err := os.WriteFile(path, []byte(data), 0644); err != nil { t.Fatal(err) }
	}
	s.Tracks = []TrackLocation{
		{RelativePath: firstRel, ArtistTitle: "Example Artist", AlbumTitle: "Release A", VerifiedSingle: true},
		{RelativePath: secondRel, ArtistTitle: "Example Artist", AlbumTitle: "Release B", VerifiedSingle: true},
	}
	plan, err := s.Scan(context.Background())
	if err != nil { t.Fatal(err) }
	moves := make([]Operation, 0, 2)
	for _, op := range plan.Operations {
		if op.Kind == "move_misplaced_track" && strings.Contains(op.Reason, "verified as a Single") { moves = append(moves, op) }
	}
	if len(moves) != 2 { t.Fatalf("expected two verified single moves, got %#v", plan.Operations) }
	if moves[0].Destination == moves[1].Destination { t.Fatalf("two singles were assigned the same destination: %#v", moves) }
	if moves[0].Destination != "curated/Example Artist/Singles/01 - Intro.flac" || moves[1].Destination != "curated/Example Artist/Singles/01 - Intro (2).flac" {
		t.Fatalf("unexpected deterministic collision-safe destinations: %#v", moves)
	}
	ids := []string{moves[0].ID, moves[1].ID}
	if _, err := s.Apply(context.Background(), plan.ID, ids); err != nil { t.Fatal(err) }
	for _, expected := range []struct{ path, data string }{
		{"curated/Example Artist/Singles/01 - Intro.flac", "first release audio"},
		{"curated/Example Artist/Singles/01 - Intro (2).flac", "second release audio"},
	} {
		got, err := os.ReadFile(filepath.Join(s.MusicRoot, filepath.FromSlash(expected.path)))
		if err != nil { t.Fatal(err) }
		if string(got) != expected.data { t.Fatalf("%s content changed: %q", expected.path, got) }
	}
}

func TestVerifiedSingleDoesNotOverwriteExistingSinglesFile(t *testing.T) {
	s := testService(t)
	sourceRel := "curated/Example Artist/Release/01 - Intro.flac"
	source := filepath.Join(s.MusicRoot, filepath.FromSlash(sourceRel))
	existing := filepath.Join(s.MusicRoot, "curated", "Example Artist", "Singles", "01 - Intro.flac")
	if err := os.MkdirAll(filepath.Dir(source), 0755); err != nil { t.Fatal(err) }
	if err := os.MkdirAll(filepath.Dir(existing), 0755); err != nil { t.Fatal(err) }
	if err := os.WriteFile(source, []byte("source audio"), 0644); err != nil { t.Fatal(err) }
	if err := os.WriteFile(existing, []byte("existing audio"), 0644); err != nil { t.Fatal(err) }
	s.Tracks = []TrackLocation{{RelativePath: sourceRel, ArtistTitle: "Example Artist", AlbumTitle: "Release", VerifiedSingle: true}}
	plan, err := s.Scan(context.Background())
	if err != nil { t.Fatal(err) }
	var move *Operation
	for i := range plan.Operations {
		if plan.Operations[i].Kind == "move_misplaced_track" && strings.Contains(plan.Operations[i].Reason, "verified as a Single") { move = &plan.Operations[i]; break }
	}
	if move == nil || move.Destination != "curated/Example Artist/Singles/01 - Intro (2).flac" {
		t.Fatalf("existing file was not preserved with a unique destination: %#v", move)
	}
	if _, err := s.Apply(context.Background(), plan.ID, []string{move.ID}); err != nil { t.Fatal(err) }
	got, err := os.ReadFile(existing)
	if err != nil { t.Fatal(err) }
	if string(got) != "existing audio" { t.Fatalf("pre-existing destination was overwritten: %q", got) }
}


func TestVerifiedSingleAlreadyInSinglesFolderIsIdempotent(t *testing.T) {
	s := testService(t)
	relative := "curated/Example Artist/Singles/01 - BALALAIKA.flac"
	path := filepath.Join(s.MusicRoot, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil { t.Fatal(err) }
	if err := os.WriteFile(path, []byte("single audio"), 0644); err != nil { t.Fatal(err) }
	s.Tracks = []TrackLocation{{RelativePath: relative, ArtistTitle: "Example Artist", AlbumTitle: "BALALAIKA", VerifiedSingle: true}}
	plan, err := s.Scan(context.Background())
	if err != nil { t.Fatal(err) }
	for _, op := range plan.Operations {
		if op.Kind == "move_misplaced_track" && strings.Contains(op.Reason, "verified as a Single") {
			t.Fatalf("already organised verified single was scheduled to move again: %#v", op)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	if string(got) != "single audio" { t.Fatalf("single file changed during read-only scan: %q", got) }
}

func TestUnverifiedTrackIsNotGroupedAsSingle(t *testing.T) {
	s := testService(t)
	relative := "curated/Example Artist/Old Release/01 - Track.flac"
	path := filepath.Join(s.MusicRoot, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil { t.Fatal(err) }
	if err := os.WriteFile(path, []byte("unverified audio"), 0644); err != nil { t.Fatal(err) }
	s.Tracks = []TrackLocation{{RelativePath: relative, ArtistTitle: "Example Artist", AlbumTitle: "BALALAIKA", VerifiedSingle: false}}
	plan, err := s.Scan(context.Background())
	if err != nil { t.Fatal(err) }
	for _, op := range plan.Operations {
		if op.Kind == "move_misplaced_track" && strings.Contains(op.Reason, "verified as a Single") {
			t.Fatalf("unverified track was incorrectly classified as a Single: %#v", op)
		}
	}
}


func TestVerifiedSingleDirectlyUnderArtistRootMovesIntoSinglesFolder(t *testing.T) {
	s := testService(t)
	sourceRel := "curated/Example Artist/01 - BALALAIKA.flac"
	source := filepath.Join(s.MusicRoot, filepath.FromSlash(sourceRel))
	if err := os.MkdirAll(filepath.Dir(source), 0755); err != nil { t.Fatal(err) }
	if err := os.WriteFile(source, []byte("single audio bytes"), 0644); err != nil { t.Fatal(err) }
	s.Tracks = []TrackLocation{{RelativePath: sourceRel, ArtistTitle: "Example Artist", VerifiedSingle: true}}
	plan, err := s.Scan(context.Background())
	if err != nil { t.Fatal(err) }
	if len(plan.Operations) != 1 || plan.Operations[0].Destination != "curated/Example Artist/Singles/01 - BALALAIKA.flac" {
		t.Fatalf("standalone artist-root single was not planned for Singles: %#v", plan.Operations)
	}
}

func TestFolderComponentMatchesCanonicalUnicodeAndPandæmonium(t *testing.T) {
	if !folderComponentMatches("Cafe\u0301", "Café") {
		t.Fatal("canonically equivalent Unicode folder names should match")
	}
	if !folderComponentMatches("Pandæmonium", "Pandæmonium") {
		t.Fatal("the literal Pandæmonium album folder should match its indexed title")
	}
	if folderComponentMatches("Pandaemonium", "Pandæmonium") {
		t.Fatal("folder comparison must not transliterate æ into ae")
	}
}

func TestScanDoesNotMovePandæmoniumTrackWhenAlbumFolderAlreadyMatches(t *testing.T) {
	s := testService(t)
	relative := "curated/Example Artist/Pandæmonium/PSYCHO-Hakos_Baelz.mp3"
	target := filepath.Join(s.MusicRoot, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil { t.Fatal(err) }
	if err := os.WriteFile(target, []byte("audio fixture"), 0644); err != nil { t.Fatal(err) }
	s.Tracks = []TrackLocation{{RelativePath: relative, ArtistTitle: "Example Artist", AlbumTitle: "Pandæmonium"}}
	plan, err := s.Scan(context.Background())
	if err != nil { t.Fatal(err) }
	for _, op := range plan.Operations {
		if op.Kind == "move_misplaced_track" && op.Source == relative {
			t.Fatalf("matching Pandæmonium folder should not produce a move: %#v", op)
		}
	}
}

func TestSelectedOperationsReturnsOnlyValidatedPlanSelection(t *testing.T) {
	s := testService(t)
	sourceRel := "curated/Example Artist/Wrong Album/01 - Track.flac"
	source := filepath.Join(s.MusicRoot, filepath.FromSlash(sourceRel))
	if err := os.MkdirAll(filepath.Dir(source), 0755); err != nil { t.Fatal(err) }
	if err := os.WriteFile(source, []byte("audio fixture"), 0644); err != nil { t.Fatal(err) }
	s.Tracks = []TrackLocation{{RelativePath: sourceRel, AlbumTitle: "Correct Album"}}
	plan, err := s.Scan(context.Background())
	if err != nil { t.Fatal(err) }
	if len(plan.Operations) != 1 { t.Fatalf("expected one operation, got %#v", plan.Operations) }
	selected, err := s.SelectedOperations(plan.ID, []string{plan.Operations[0].ID})
	if err != nil { t.Fatal(err) }
	if len(selected) != 1 || selected[0].ID != plan.Operations[0].ID { t.Fatalf("unexpected selected operations: %#v", selected) }
	if _, err := s.SelectedOperations(plan.ID, []string{"00000000000000000000000000000000"}); err == nil {
		t.Fatal("operation outside the plan should be rejected")
	}
}


func TestScanAndApplySurfacesEmptyStaleAlbumOwnerWithoutDeletingMediaOrFolder(t *testing.T) {
	s := testService(t)
	empty := filepath.Join(s.MusicRoot, "curated", "Example Artist", "Pandæmonium")
	if err := os.MkdirAll(empty, 0755); err != nil { t.Fatal(err) }
	s.StaleAlbumOwners = []StaleAlbumOwner{{AlbumID: 19, RelativePath: "curated/Example Artist/Pandæmonium", PathHash: strings.Repeat("a", 64), LiveTrackCount: 0}}
	plan, err := s.Scan(context.Background())
	if err != nil { t.Fatal(err) }
	var operation *Operation
	for i := range plan.Operations {
		if plan.Operations[i].Kind == "clear_stale_album_entry" { operation = &plan.Operations[i]; break }
	}
	if operation == nil { t.Fatalf("expected a stale catalogue album operation: %#v", plan.Operations) }
	if operation.CatalogueAlbumID != 19 || operation.CataloguePathHash != strings.Repeat("a", 64) { t.Fatalf("stale owner identity was not preserved: %#v", operation) }
	if _, err := s.Apply(context.Background(), plan.ID, []string{operation.ID}); err != nil { t.Fatal(err) }
	if info, err := os.Lstat(empty); err != nil || !info.IsDir() { t.Fatalf("catalogue-only cleanup unexpectedly removed the folder: %v", err) }
}

func TestStaleAlbumOwnerScanRejectsFolderWithAnyFileOrLiveTrack(t *testing.T) {
	for _, liveTracks := range []int64{0, 1} {
		t.Run(fmt.Sprintf("live_tracks_%d", liveTracks), func(t *testing.T) {
			s := testService(t)
			dir := filepath.Join(s.MusicRoot, "curated", "Example Artist", "Pandæmonium")
			if err := os.MkdirAll(dir, 0755); err != nil { t.Fatal(err) }
			if liveTracks == 0 {
				if err := os.WriteFile(filepath.Join(dir, "keep.txt"), []byte("keep"), 0600); err != nil { t.Fatal(err) }
			}
			s.StaleAlbumOwners = []StaleAlbumOwner{{AlbumID: 19, RelativePath: "curated/Example Artist/Pandæmonium", PathHash: strings.Repeat("b", 64), LiveTrackCount: liveTracks}}
			plan, err := s.Scan(context.Background())
			if err != nil { t.Fatal(err) }
			for _, op := range plan.Operations {
				if op.Kind == "clear_stale_album_entry" { t.Fatalf("unsafe stale album owner was scheduled: %#v", op) }
			}
			if liveTracks > 0 {
				found := false
				for _, conflict := range plan.PathConflicts {
					if conflict.Source == "catalogue album 19" && strings.Contains(conflict.Reason, "1 live track row") { found = true }
				}
				if !found { t.Fatalf("empty folder with live track rows was not surfaced as an integrity conflict: %#v", plan.PathConflicts) }
			}
		})
	}
}
