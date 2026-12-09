package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"explo/src/web/backend/tenant"
)

const (
	DefaultSessionCookie = "explo_session"
	DefaultSessionTTL    = 7 * 24 * time.Hour
)

type SessionRepository interface {
	Create(ctx context.Context, token, csrfToken, userID string, expiresAt time.Time) error
	Load(ctx context.Context, token string) (PersistentSession, error)
	ValidateCSRF(ctx context.Context, token, csrfToken string) (string, error)
	Revoke(ctx context.Context, token string) error
}

type PersistentAuth struct {
	Accounts AccountStore
	Sessions SessionRepository
	CookieName string
	SessionTTL time.Duration
	SecureCookie bool
	LoginRateLimiter interface{ Allow(string) bool }
	TenantResolver interface { Resolve(context.Context, string, string) (tenant.Environment, string, error) }
}

func (a *PersistentAuth) cookieName() string {
	if a.CookieName == "" { return DefaultSessionCookie }
	return a.CookieName
}
func (a *PersistentAuth) ttl() time.Duration {
	if a.SessionTTL <= 0 { return DefaultSessionTTL }
	return a.SessionTTL
}
func randomToken() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil { return "", err }
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

// LoginHandler verifies an account against the control plane and creates a
// new opaque persistent session. The session identifier is never reused from
// an anonymous pre-login session.
func (a *PersistentAuth) LoginHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost { http.Error(w, "method not allowed", http.StatusMethodNotAllowed); return }
	if a.Sessions == nil || a.Accounts == nil { http.Error(w, "authentication is not configured", http.StatusServiceUnavailable); return }
	if err := r.ParseForm(); err != nil { http.Error(w, "invalid request", http.StatusBadRequest); return }
	username, password := r.FormValue("username"), r.FormValue("password")
	if a.LoginRateLimiter != nil && !a.LoginRateLimiter.Allow(net.JoinHostPort(clientIP(r), strings.ToLower(strings.TrimSpace(username)))) {
		http.Error(w, "too many login attempts", http.StatusTooManyRequests); return
	}
	identity, err := Authenticate(r.Context(), a.Accounts, username, password)
	if err != nil {
		if errors.Is(err, ErrInvalidCredentials) || errors.Is(err, ErrAccountDisabled) {
			http.Error(w, "invalid credentials", http.StatusUnauthorized); return
		}
		http.Error(w, "authentication unavailable", http.StatusServiceUnavailable); return
	}
	token, err := randomToken()
	if err != nil { http.Error(w, "session creation failed", http.StatusInternalServerError); return }
	csrf, err := randomToken()
	if err != nil { http.Error(w, "session creation failed", http.StatusInternalServerError); return }
	expires := time.Now().Add(a.ttl()).UTC()
	if err := a.Sessions.Create(r.Context(), token, csrf, identity.UserID, expires); err != nil {
		http.Error(w, "session creation failed", http.StatusInternalServerError); return
	}
	secure := a.SecureCookie || r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"),"https")
	http.SetCookie(w, &http.Cookie{Name:a.cookieName(), Value:token, Path:"/", HttpOnly:true, Secure:secure, SameSite:http.SameSiteLaxMode, Expires:expires, MaxAge:int(a.ttl().Seconds())})
	http.SetCookie(w, &http.Cookie{Name:"explo_csrf", Value:csrf, Path:"/", HttpOnly:false, Secure:secure, SameSite:http.SameSiteLaxMode, Expires:expires, MaxAge:int(a.ttl().Seconds())})
	w.Header().Set("Content-Type","application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"authenticated":true,"csrf_token":csrf,"username":identity.Username,"role":identity.Role,"provisioning_state":identity.ProvisioningState,"must_change_password":identity.MustChangePassword})
}

func (a *PersistentAuth) LogoutHandler(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(a.cookieName()); err == nil && a.Sessions != nil { _ = a.Sessions.Revoke(r.Context(), c.Value) }
	secure:=a.SecureCookie || r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"),"https")
	http.SetCookie(w, &http.Cookie{Name:a.cookieName(),Value:"",Path:"/",HttpOnly:true,Secure:secure,SameSite:http.SameSiteLaxMode,MaxAge:-1,Expires:time.Unix(1,0)})
	http.SetCookie(w, &http.Cookie{Name:"explo_csrf",Value:"",Path:"/",Secure:secure,SameSite:http.SameSiteLaxMode,MaxAge:-1,Expires:time.Unix(1,0)})
	w.WriteHeader(http.StatusNoContent)
}

// Middleware resolves identity only from the opaque session cookie and the
// control-plane database. It never accepts a user/tenant ID from request data.
func (a *PersistentAuth) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request) {
		cookie, err := r.Cookie(a.cookieName())
		if err != nil || a.Sessions == nil {
			next.ServeHTTP(w,r); return
		}
		session, err := a.Sessions.Load(r.Context(),cookie.Value)
		if err != nil { next.ServeHTTP(w,r); return }
		identity := Identity{UserID:session.UserID, Username:session.Username, Role:session.Role, ProvisioningState:session.ProvisioningState, MustChangePassword:session.MustChangePassword}
		// Administrators are control-plane identities, never tenant identities.
		// Do not resolve a catalogue database or attach personal filesystem paths.
		ctx := tenant.WithRequestScope(r.Context())
		if identity.Role == "admin" {
			identity.ProvisioningState = "admin"
		} else if a.TenantResolver != nil {
			ctx = WithIdentity(ctx, identity)
			env, state, resolveErr := a.TenantResolver.Resolve(ctx, session.UserID, session.Username)
			if resolveErr != nil {
				http.Error(w, "tenant environment unavailable", http.StatusServiceUnavailable)
				return
			}
			identity.ProvisioningState = state
			if state == "ready" {
				var contextErr error
				ctx, contextErr = tenant.WithContext(ctx, env)
				if contextErr != nil {
					http.Error(w, "tenant environment invalid", http.StatusServiceUnavailable)
					return
				}
			}
		}
		ctx = WithIdentity(ctx, identity)
		r = r.WithContext(ctx)
		if r.Method==http.MethodPost || r.Method==http.MethodPut || r.Method==http.MethodPatch || r.Method==http.MethodDelete {
			if r.URL.Path!="/api/ui/login" && r.URL.Path!="/api/ui/setup/first-admin" {
				csrf:=r.Header.Get("X-CSRF-Token")
				if csrf=="" { _=r.ParseForm(); csrf=r.FormValue("csrf_token") }
				userID, verifyErr:=a.Sessions.ValidateCSRF(r.Context(),cookie.Value,csrf)
				if verifyErr!=nil || userID!=session.UserID { http.Error(w,"CSRF token mismatch",http.StatusForbidden); return }
			}
		}
		next.ServeHTTP(w,r)
	})
}

func (a *PersistentAuth) RequireIdentity(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request) {
		identity, ok := IdentityFromContext(r.Context())
		if !ok { http.Error(w,"unauthorized",http.StatusUnauthorized); return }
		if identity.MustChangePassword && r.URL.Path != "/api/ui/account/password" {
			http.Error(w, "password change required", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w,r)
	})
}

func (a *PersistentAuth) StatusHandler(w http.ResponseWriter,r *http.Request) {
	identity,ok:=IdentityFromContext(r.Context())
	w.Header().Set("Content-Type","application/json")
	if !ok { w.WriteHeader(http.StatusUnauthorized); _=json.NewEncoder(w).Encode(map[string]bool{"authenticated":false,"auth_disabled":false}); return }
	_ = json.NewEncoder(w).Encode(map[string]any{"authenticated":true,"auth_disabled":false,"username":identity.Username,"role":identity.Role,"provisioning_state":identity.ProvisioningState,"must_change_password":identity.MustChangePassword})
}

 
// RequireReadyTenant protects catalogue/application routes from incomplete or
// disabled tenants. Setup routes should use RequireIdentity instead.
func (a *PersistentAuth) RequireReadyTenant(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		identity, ok := IdentityFromContext(r.Context())
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if identity.MustChangePassword {
			http.Error(w, "password change required", http.StatusForbidden)
			return
		}
		if identity.Role == "admin" {
			http.Error(w, "administrator accounts do not have a personal tenant", http.StatusForbidden)
			return
		}
		if identity.ProvisioningState != "ready" {
			http.Error(w, "tenant setup is not complete", http.StatusForbidden)
			return
		}
		if _, err := tenant.FromContext(r.Context()); err != nil {
			http.Error(w, "tenant context unavailable", http.StatusServiceUnavailable)
			return
		}
		next.ServeHTTP(w, r)
	})
}


// clientIP uses the immediate peer address. Forwarded headers are deliberately
// ignored because they are untrusted unless a separately configured proxy trust
// policy is introduced.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil { return host }
	return r.RemoteAddr
}


// ChangePasswordHandler is the only authenticated endpoint available to an
// account that must rotate its temporary password. The update invalidates all
// sessions, so the user must sign in again with the new password.
func (a *PersistentAuth) ChangePasswordHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	identity, ok := IdentityFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	store, ok := a.Accounts.(SQLAccountStore)
	if !ok {
		http.Error(w, "password changes are unavailable", http.StatusServiceUnavailable)
		return
	}
	var input struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*1024)).Decode(&input); err != nil {
		http.Error(w, "invalid password request", http.StatusBadRequest)
		return
	}
	if err := store.ChangePassword(r.Context(), identity.UserID, input.Password); err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	secure := a.SecureCookie || r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{Name: a.cookieName(), Value: "", Path: "/", HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode, MaxAge: -1, Expires: time.Unix(1, 0)})
	http.SetCookie(w, &http.Cookie{Name: "explo_csrf", Value: "", Path: "/", Secure: secure, SameSite: http.SameSiteLaxMode, MaxAge: -1, Expires: time.Unix(1, 0)})
	w.WriteHeader(http.StatusNoContent)
}
