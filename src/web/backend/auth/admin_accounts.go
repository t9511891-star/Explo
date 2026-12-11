package auth

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
)

type AdminAccountsHandler struct { Accounts SQLAccountStore; ValidateUsername func(context.Context, string) error; OnDisabled func(string); OnEnabled func(context.Context, string) error }

func (h AdminAccountsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	identity, ok := IdentityFromContext(r.Context())
	if !ok { http.Error(w, "unauthorized", http.StatusUnauthorized); return }
	if identity.Role != "admin" { http.Error(w, "administrator access required", http.StatusForbidden); return }
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/ui/admin/users":
		users, err := h.Accounts.ListManagedUsers(r.Context()); if err != nil { http.Error(w,"account list unavailable",http.StatusInternalServerError); return }
		_ = json.NewEncoder(w).Encode(map[string]any{"users":users})
	case r.Method == http.MethodPost && r.URL.Path == "/api/ui/admin/users":
		var input struct { Username string `json:"username"`; TemporaryPassword string `json:"temporary_password"` }
		if err:=json.NewDecoder(http.MaxBytesReader(w,r.Body,8*1024)).Decode(&input); err!=nil { http.Error(w,"invalid account request",http.StatusBadRequest); return }
		if h.ValidateUsername != nil {
			if err := h.ValidateUsername(r.Context(), input.Username); err != nil {
				http.Error(w, err.Error(), http.StatusUnprocessableEntity)
				return
			}
		}
		user,err:=h.Accounts.CreateUser(r.Context(),input.Username,input.TemporaryPassword); if err!=nil { http.Error(w,err.Error(),http.StatusUnprocessableEntity); return }
		w.WriteHeader(http.StatusCreated); _ = json.NewEncoder(w).Encode(user)
	case r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path,"/api/ui/admin/users/") && strings.HasSuffix(r.URL.Path,"/enabled"):
		id:=strings.TrimSuffix(strings.TrimPrefix(r.URL.Path,"/api/ui/admin/users/"),"/enabled")
		var input struct { Enabled bool `json:"enabled"` }
		if id=="" || strings.Contains(id,"/") { http.Error(w,"invalid user ID",http.StatusBadRequest); return }
		if err:=json.NewDecoder(http.MaxBytesReader(w,r.Body,1024)).Decode(&input); err!=nil { http.Error(w,"invalid account request",http.StatusBadRequest); return }
		if err:=h.Accounts.SetUserEnabled(r.Context(),id,input.Enabled); err!=nil { http.Error(w,"account update failed",http.StatusUnprocessableEntity); return }
		if !input.Enabled && h.OnDisabled != nil {
			h.OnDisabled(id)
		}
		if input.Enabled && h.OnEnabled != nil {
			if err := h.OnEnabled(r.Context(), id); err != nil {
				slog.Warn("account was reactivated but tenant jobs could not be restored", "user_id", id, "err", err)
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]bool{"updated":true})
	default:
		http.Error(w,"method not allowed",http.StatusMethodNotAllowed)
	}
}
