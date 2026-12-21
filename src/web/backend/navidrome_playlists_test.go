package backend

import (
	"os"
	"path/filepath"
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


func TestTenantRelativeArtworkPathValidatesTenantBoundary(t *testing.T) {
	root := t.TempDir()
	track := filepath.Join(root, "Artist", "Album", "track.flac")
	if err := os.MkdirAll(filepath.Dir(track), 0o755); err != nil { t.Fatal(err) }
	if err := os.WriteFile(track, []byte("test"), 0o600); err != nil { t.Fatal(err) }

	if got := tenantRelativeArtworkPath(root, "Artist/Album/track.flac"); got != "Artist/Album/track.flac" {
		t.Fatalf("relative artwork path = %q", got)
	}
	if got := tenantRelativeArtworkPath(root, track); got != "Artist/Album/track.flac" {
		t.Fatalf("absolute artwork path = %q", got)
	}
	if got := tenantRelativeArtworkPath(root, "../outside.flac"); got != "" {
		t.Fatalf("path traversal returned %q", got)
	}
	if got := tenantRelativeArtworkPath(root, filepath.Join(root, "..", "outside.flac")); got != "" {
		t.Fatalf("outside absolute path returned %q", got)
	}
}

func TestNavidromePlaylistResponsePrefersTenantPathThenFallsBackToCoverArtID(t *testing.T) {
 root := t.TempDir()
 local := filepath.Join(root, "Artist", "Album", "local.flac")
 if err := os.MkdirAll(filepath.Dir(local), 0o755); err != nil { t.Fatal(err) }
 if err := os.WriteFile(local, []byte("audio"), 0o600); err != nil { t.Fatal(err) }
 outside := filepath.Join(t.TempDir(), "outside.flac")
 p := client.Playlist{Entry: []client.PlaylistSong{
  {ID:"local", Title:"Local", Path:local, CoverArt:"local-cover"},
  {ID:"shared", Title:"Shared", Path:outside, CoverArt:"shared-cover"},
  {ID:"no-cover", Title:"No cover", Path:outside},
 }}
 response := navidromePlaylistResponse(p, false, root)
 if len(response.Entry) != 3 { t.Fatalf("entry count = %d", len(response.Entry)) }
 if got := response.Entry[0].ArtworkURL; got != "/api/ui/metadata/repair/artwork?path=Artist%2FAlbum%2Flocal.flac" {
  t.Fatalf("tenant-local artwork URL = %q", got)
 }
 if got := response.Entry[0].FallbackArtworkURL; got != "/api/ui/navidrome/cover-art?id=local-cover" { t.Fatalf("local-track fallback artwork URL = %q", got) }
 if got := response.Entry[1].ArtworkURL; got != "/api/ui/navidrome/cover-art?id=shared-cover" {
  t.Fatalf("shared-library cover-art fallback = %q", got)
 }
 if got := response.Entry[2].ArtworkURL; got != "" {
  t.Fatalf("missing path and cover ID produced artwork URL %q", got)
 }
}
