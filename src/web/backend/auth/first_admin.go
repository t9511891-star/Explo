package auth

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// FirstAdminHandler is the only public account-creation endpoint. SQLAccountStore
// enforces the empty-users-table condition transactionally; later calls fail.
func (a *PersistentAuth) FirstAdminHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if a.Sessions == nil {
		http.Error(w, "session storage is unavailable", http.StatusServiceUnavailable)
		return
	}
	if a.LoginRateLimiter != nil && !a.LoginRateLimiter.Allow("first-admin:"+clientIP(r)) {
		http.Error(w, "too many setup attempts", http.StatusTooManyRequests)
		return
	}
	store, ok := a.Accounts.(SQLAccountStore)
	if !ok {
		http.Error(w, "initial account creation is unavailable", http.StatusServiceUnavailable)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4*1024)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	username, password := r.FormValue("username"), r.FormValue("password")
	if err := ValidateNewAccount(username, password); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	identity, err := store.CreateFirstAdmin(r.Context(), username, password)
	if err != nil {
		http.Error(w, "initial administrator could not be created; an administrator may already exist", http.StatusConflict)
		return
	}
	token, err := randomToken()
	if err != nil {
		http.Error(w, "administrator created; sign in to continue", http.StatusInternalServerError)
		return
	}
	csrf, err := randomToken()
	if err != nil {
		http.Error(w, "administrator created; sign in to continue", http.StatusInternalServerError)
		return
	}
	expires := time.Now().Add(a.ttl()).UTC()
	if err := a.Sessions.Create(r.Context(), token, csrf, identity.UserID, expires); err != nil {
		http.Error(w, "administrator created; sign in to continue", http.StatusInternalServerError)
		return
	}
	secure := a.SecureCookie || r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{Name: a.cookieName(), Value: token, Path: "/", HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode, Expires: expires, MaxAge: int(a.ttl().Seconds())})
	http.SetCookie(w, &http.Cookie{Name: "explo_csrf", Value: csrf, Path: "/", Secure: secure, SameSite: http.SameSiteLaxMode, Expires: expires, MaxAge: int(a.ttl().Seconds())})
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"authenticated": true, "csrf_token": csrf, "username": identity.Username, "role": identity.Role, "must_change_password": false})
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
