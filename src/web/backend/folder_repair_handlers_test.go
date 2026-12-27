package backend

import (
	"crypto/sha256"
	"os"
	"testing"
)

func TestStaleTrackPathOwnerIsRetiredOnlyWithCompleteProof(t *testing.T) {
	hash := sha256.Sum256([]byte("same audio bytes"))
	otherHash := sha256.Sum256([]byte("different audio bytes"))
	tests := []struct {
		name string
		stalePath string
		destinationPath string
		staleHash []byte
		sourceHash []byte
		snapshot []byte
		destinationErr error
		want bool
	}{
		{name:"exact path and matching file snapshot",stalePath:"curated/Artist/Album/Track.mp3",destinationPath:"curated/Artist/Album/Track.mp3",staleHash:hash[:],sourceHash:hash[:],snapshot:hash[:],destinationErr:os.ErrNotExist,want:true},
		{name:"different claimed path",stalePath:"curated/Artist/Other/Track.mp3",destinationPath:"curated/Artist/Album/Track.mp3",staleHash:hash[:],sourceHash:hash[:],snapshot:hash[:],destinationErr:os.ErrNotExist},
		{name:"different file content",stalePath:"curated/Artist/Album/Track.mp3",destinationPath:"curated/Artist/Album/Track.mp3",staleHash:otherHash[:],sourceHash:hash[:],snapshot:hash[:],destinationErr:os.ErrNotExist},
		{name:"source changed after catalogue scan",stalePath:"curated/Artist/Album/Track.mp3",destinationPath:"curated/Artist/Album/Track.mp3",staleHash:hash[:],sourceHash:hash[:],snapshot:otherHash[:],destinationErr:os.ErrNotExist},
		{name:"destination file exists",stalePath:"curated/Artist/Album/Track.mp3",destinationPath:"curated/Artist/Album/Track.mp3",staleHash:hash[:],sourceHash:hash[:],snapshot:hash[:],destinationErr:nil},
		{name:"destination inspection failed",stalePath:"curated/Artist/Album/Track.mp3",destinationPath:"curated/Artist/Album/Track.mp3",staleHash:hash[:],sourceHash:hash[:],snapshot:hash[:],destinationErr:os.ErrPermission},
		{name:"missing stored hash",stalePath:"curated/Artist/Album/Track.mp3",destinationPath:"curated/Artist/Album/Track.mp3",sourceHash:hash[:],snapshot:hash[:],destinationErr:os.ErrNotExist},
	}
	for _, test := range tests {
		t.Run(test.name,func(t *testing.T){
			got:=staleTrackPathOwnerIsProvenMissing(test.stalePath,test.destinationPath,test.staleHash,test.sourceHash,test.snapshot,test.destinationErr)
			if got!=test.want { t.Fatalf("got %v, want %v",got,test.want) }
		})
	}
}
