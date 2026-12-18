package catalog

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCopyRegularFile(t *testing.T) {
	root:=t.TempDir()
	source:=filepath.Join(root,"source.flac")
	destination:=filepath.Join(root,"destination.flac")
	if err:=os.WriteFile(source,[]byte("audio-data"),0600);err!=nil{t.Fatal(err)}
	if err:=copyRegularFile(source,destination);err!=nil{t.Fatalf("copyRegularFile: %v",err)}
	got,err:=os.ReadFile(destination);if err!=nil{t.Fatal(err)}
	if string(got)!="audio-data"{t.Fatalf("copied contents = %q",got)}
	if err:=copyRegularFile(source,destination);err==nil{t.Fatal("copyRegularFile overwrote an existing destination")}
}

func TestCopyArtworkSidecarsCopiesImagesAndPreservesExistingFiles(t *testing.T) {
	root:=t.TempDir()
	source:=filepath.Join(root,"non-curated","Artist","Album")
	destination:=filepath.Join(root,"curated","Artist","Album")
	if err:=os.MkdirAll(source,0755);err!=nil{t.Fatal(err)}
	if err:=os.MkdirAll(destination,0755);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(filepath.Join(source,"cover.jpg"),[]byte("new-cover"),0600);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(filepath.Join(source,"notes.txt"),[]byte("not artwork"),0600);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(filepath.Join(destination,"artist.png"),[]byte("existing"),0600);err!=nil{t.Fatal(err)}
	if err:=copyArtworkSidecars(source,destination);err!=nil{t.Fatalf("copyArtworkSidecars: %v",err)}
	cover,err:=os.ReadFile(filepath.Join(destination,"cover.jpg"));if err!=nil{t.Fatal(err)}
	if string(cover)!="new-cover"{t.Fatalf("cover = %q",cover)}
	if _,err:=os.Stat(filepath.Join(destination,"notes.txt"));!os.IsNotExist(err){t.Fatal("non-artwork sidecar was copied")}
	existing,err:=os.ReadFile(filepath.Join(destination,"artist.png"));if err!=nil{t.Fatal(err)}
	if string(existing)!="existing"{t.Fatal("existing destination artwork was overwritten")}
}
