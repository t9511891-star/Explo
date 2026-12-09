package auth

import (
	"encoding/json"
	"net/http"
	"time"
)

// FirstAdminHandler is the only public account-creation endpoint. SQLAccountStore
// enforces the empty-users-table condition transactionally; later calls fail.
func (a *PersistentAuth) FirstAdminHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if a.Sessions == nil {\n\t\thttp.Error(w, "session storage is unavailable", http.StatusServiceUnavailable)\n\t\treturn\n\t}\n\tstore, ok := a.Accounts.(SQLAccountStore)
	if !ok {
		http.Error(w, "initial account creation is unavailable", http.StatusServiceUnavailable)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	username, password := r.FormValue("username"), r.FormValue("password")
	identity, err := store.CreateFirstAdmin(r.Context(), username, password)
	if err != nil {
		http.Error(w, "initial administrator could not be created", http.StatusConflict)
		return
	}
	token, err := randomToken()
	if err != nil {
		http.Error(w, "session creation failed", http.StatusInternalServerError)
		return
	}
	csrf, err := randomToken()
	if err != nil {
		http.Error(w, "session creation failed", http.StatusInternalServerError)
		return
	}
	expires := time.Now().Add(a.ttl()).UTC()
	if err := a.Sessions.Create(r.Context(), token, csrf, identity.UserID, expires); err != nil {
		http.Error(w, "session creation failed", http.StatusInternalServerError)
		return
	}
	secure := a.SecureCookie || r.TLS != nil
	http.SetCookie(w, &http.Cookie{Name: a.cookieName(), Value: token, Path: "/", HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode, Expires: expires, MaxAge: int(a.ttl().Seconds())})
	http.SetCookie(w, &http.Cookie{Name: "explo_csrf", Value: csrf, Path: "/", Secure: secure, SameSite: http.SameSiteLaxMode, Expires: expires, MaxAge: int(a.ttl().Seconds())})
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"authenticated": true, "csrf_token": csrf, "username": identity.Username, "role": identity.Role})
}

// CSRFHandler exposes only the per-session CSRF token stored in its
// non-HttpOnly cookie. The authentication cookie remains HttpOnly.
func (a *PersistentAuth) CSRFHandler(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie("explo_csrf")
	token := ""
	if err == nil {
		token = cookie.Value
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"csrf_token": token})
}
