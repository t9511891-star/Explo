package backend

import (
	"testing"
	"explo/src/client"
)

func TestCanEditNavidromePlaylistRequiresExactOwnerAndWritablePlaylist(t *testing.T) {
	tests := []struct { name, username string; playlist client.Playlist; want bool }{
		{name:"owner can edit",username:"alice",playlist:client.Playlist{Owner:"alice"},want:true},
		{name:"another account cannot edit",username:"alice",playlist:client.Playlist{Owner:"bob"},want:false},
		{name:"read only owner cannot edit",username:"alice",playlist:client.Playlist{Owner:"alice",ReadOnly:true},want:false},
		{name:"missing username cannot edit",username:"",playlist:client.Playlist{Owner:"alice"},want:false},
	}
	for _, tt := range tests { t.Run(tt.name,func(t *testing.T){ if got:=canEditNavidromePlaylist(tt.playlist,tt.username); got!=tt.want { t.Fatalf("canEditNavidromePlaylist()=%v, want %v",got,tt.want) } }) }
}


func TestExactNavidromePlaylistSongIDUsesTitleAndArtistOnly(t *testing.T) {
	results := []client.SearchResult{
		{ID: "different-artist", Title: "BLUE MOON", Artist: "Another Artist"},
		{ID: "same-track", Title: "BLUE MOON", Artist: "9Lana", Album: "Compilation", Duration: 199},
	}
	if got := exactNavidromePlaylistSongID("Blue Moon", "9Lana", results); got != "same-track" {
		t.Fatalf("matched song ID = %q, want same-track", got)
	}
}

func TestExactNavidromePlaylistSongIDRejectsSimilarButDifferentTitleOrArtist(t *testing.T) {
	results := []client.SearchResult{
		{ID: "wrong-title", Title: "BLUE MOON (Live)", Artist: "9Lana"},
		{ID: "wrong-artist", Title: "BLUE MOON", Artist: "Another Artist"},
	}
	if got := exactNavidromePlaylistSongID("BLUE MOON", "9Lana", results); got != "" {
		t.Fatalf("matched song ID = %q, want no match", got)
	}
}
