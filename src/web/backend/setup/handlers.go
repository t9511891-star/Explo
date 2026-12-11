package setup

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"

	"explo/src/web/backend/auth"
)

type HTTPHandler struct { Service *Service; OnReady func(context.Context, string) error }

// ProvisionUser allocates an isolated tenant for an account selected by an
// authenticated administrator. The target ID is accepted only on this
// administrator-only control-plane endpoint, never on personal setup routes.
func (h HTTPHandler) ProvisionUser(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	identity, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if identity.Role != "admin" {
		http.Error(w, "administrator access required", http.StatusForbidden)
		return
	}
	if h.Service == nil {
		http.Error(w, "database provisioning is not configured", http.StatusServiceUnavailable)
		return
	}
	var input struct {
		UserID string `json:"user_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024)).Decode(&input); err != nil || input.UserID == "" {
		http.Error(w, "invalid provisioning request", http.StatusBadRequest)
		return
	}
	if input.UserID == identity.UserID {
		http.Error(w, "administrator accounts do not receive personal tenants", http.StatusConflict)
		return
	}
	if err := h.Service.InitializeTenantForUser(r.Context(), input.UserID); err != nil {
		slog.Error("managed user provisioning failed", "user_id", input.UserID, "err", err)
		http.Error(w, "user provisioning failed; check server logs", http.StatusUnprocessableEntity)
		return
	}
	if h.OnReady != nil {
		if err := h.OnReady(r.Context(), input.UserID); err != nil {
			slog.Warn("tenant is ready but scheduled jobs could not be registered", "user_id", input.UserID, "err", err)
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ready": true, "state": "ready", "user_id": input.UserID})
}

// AllowedMusicRoots returns only the server-approved locations from which the
// authenticated user may choose their own music library directory.
func (h HTTPHandler) AllowedMusicRoots(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if _, ok := auth.IdentityFromContext(r.Context()); !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if h.Service == nil {
		http.Error(w, "personal setup is not configured", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"allowed_roots": h.Service.AllowedMusicRoots()})
}

// SetMusicRoot lets a user select their own library folder exactly once, after
// the administrator has provisioned their private data and database.
func (h HTTPHandler) SetMusicRoot(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	identity, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if identity.Role != "user" {
		http.Error(w, "personal music-folder setup is only available to ordinary user accounts", http.StatusForbidden)
		return
	}
	if h.Service == nil {
		http.Error(w, "personal setup is not configured", http.StatusServiceUnavailable)
		return
	}
	var input struct {
		MusicRoot string `json:"music_root"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024)).Decode(&input); err != nil || strings.TrimSpace(input.MusicRoot) == "" {
		http.Error(w, "invalid music root request", http.StatusBadRequest)
		return
	}
	if err := h.Service.SetMusicRoot(r.Context(), identity.UserID, input.MusicRoot); err != nil {
		slog.Error("personal music root setup failed", "user_id", identity.UserID, "err", err)
		http.Error(w, "music folder is not available; choose a writable folder inside an approved music root", http.StatusUnprocessableEntity)
		return
	}
	if h.OnReady != nil {
		if err := h.OnReady(r.Context(), identity.UserID); err != nil {
			slog.Warn("tenant is ready but scheduled jobs could not be registered", "user_id", identity.UserID, "err", err)
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ready": true, "next": "advanced_setup"})
}
