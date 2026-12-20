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
