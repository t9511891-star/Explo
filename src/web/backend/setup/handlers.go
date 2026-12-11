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
		http.Error(w, provisioningFailureMessage(err), http.StatusUnprocessableEntity)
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



// provisioningFailureMessage returns safe, actionable administrator guidance
// without exposing database credentials, private paths or raw driver errors.
func provisioningFailureMessage(err error) string {
	message := err.Error()
	switch {
	case strings.Contains(message, "another account already uses the same music-folder name"):
		return "another account already uses this music-folder name; choose a different username"
	case strings.Contains(message, "prepare personal music folders"):
		return "could not prepare the user's music folders; check the approved music root and its permissions"
	case strings.Contains(message, "validate prepared personal music folder"):
		return "the prepared music folder failed safety or write checks; check the approved music root and permissions"
	case strings.Contains(message, "save pending tenant allocation"):
		return "could not save the tenant allocation; check the control-plane database and account state"
	case strings.Contains(message, "initial setup step folders_ready"):
		return "could not create the user's private data folders; check the Explo storage root and permissions"
	case strings.Contains(message, "initial setup step database_provisioning"):
		return "could not create the user's private database; check the database provisioner configuration and privileges"
	case strings.Contains(message, "initial setup step database_ready"):
		return "the user's database connection check failed; check the database host, credentials and grants"
	case strings.Contains(message, "initial setup step backup_verified"):
		return "the initial database backup could not be verified; check the backup storage and database permissions"
	default:
		return "user provisioning failed; check the server configuration and retry"
	}
}
