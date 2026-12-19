package backend

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"explo/src/web/backend/tenant"
)

func (s *Server) handleFolderRepairArtwork(w http.ResponseWriter,r *http.Request){
	env,err:=tenant.FromContext(r.Context())
	if err!=nil{http.Error(w,"tenant music library unavailable",http.StatusServiceUnavailable);return}
	relative:=filepath.ToSlash(strings.TrimSpace(r.URL.Query().Get("path")))
	parts:=strings.Split(relative,"/")
	if len(parts)!=3||(parts[0]!="curated"&&parts[0]!="non-curated")||
		(parts[2]!="artist.jpg"&&parts[2]!="artist.jpeg"&&parts[2]!="artist.png"){
		http.Error(w,"invalid artist artwork path",http.StatusBadRequest);return
	}
	target,err:=tenant.ResolveWithinRoot(env.MusicRoot,relative)
	if err!=nil{http.NotFound(w,r);return}
	info,err:=os.Lstat(target)
	if err!=nil||!info.Mode().IsRegular()||info.Mode()&os.ModeSymlink!=0||info.Size()>10<<20{
		http.NotFound(w,r);return
	}
	w.Header().Set("Cache-Control","private, no-store")
	w.Header().Set("X-Content-Type-Options","nosniff")
	http.ServeFile(w,r,target)
}
