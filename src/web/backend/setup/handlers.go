package setup

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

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

