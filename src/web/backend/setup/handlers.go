package setup

import (
	"encoding/json"
	"net/http"

	"explo/src/web/backend/auth"
)

type HTTPHandler struct { Service *Service }

func (h HTTPHandler) Initialize(w http.ResponseWriter,r *http.Request){
	if r.Method!=http.MethodPost{http.Error(w,"method not allowed",http.StatusMethodNotAllowed);return}
	identity,ok:=auth.IdentityFromContext(r.Context())
	if !ok{http.Error(w,"unauthorized",http.StatusUnauthorized);return}
	if identity.Role!="admin"{http.Error(w,"administrator access required",http.StatusForbidden);return}
	if h.Service==nil{http.Error(w,"initial setup is not configured",http.StatusServiceUnavailable);return}
	var input Input
	if err:=json.NewDecoder(http.MaxBytesReader(w,r.Body,16*1024)).Decode(&input);err!=nil{
		http.Error(w,"invalid setup request",http.StatusBadRequest);return
	}
	if err:=h.Service.InitializeTenant(r.Context(),identity.UserID,input);err!=nil{
		http.Error(w,"initial setup failed; check the server logs and retry after correcting the setup issue",http.StatusUnprocessableEntity);return
	}
	w.Header().Set("Content-Type","application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ready":true,"next":"advanced_setup"})
}
