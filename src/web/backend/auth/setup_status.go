package auth

import (
	"encoding/json"
	"net/http"
)

type SetupStatus struct {
	FirstAdminRequired bool   `json:"first_admin_required"`
	Authenticated      bool   `json:"authenticated"`
	TenantState        string `json:"tenant_state"`
	InitialSetupDone   bool   `json:"initial_setup_done"`
}

// SetupStatusHandler exposes only bootstrap state to anonymous visitors. Once
// authenticated, it reports the tenant belonging to that immutable identity;
// it never reports another user's provisioning state.
func (s SQLAccountStore) SetupStatusHandler(w http.ResponseWriter, r *http.Request) {
	status := SetupStatus{FirstAdminRequired: true, TenantState: "uninitialized"}
	if s.DB == nil {
		http.Error(w, "control-plane database unavailable", http.StatusServiceUnavailable)
		return
	}
	var count int
	if err := s.DB.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM users").Scan(&count); err != nil {
		http.Error(w, "setup status unavailable", http.StatusServiceUnavailable)
		return
	}
	status.FirstAdminRequired = count == 0
	if identity, ok := IdentityFromContext(r.Context()); ok {
		status.Authenticated = true
		if identity.Role == "admin" {
			status.TenantState = "admin"
			status.InitialSetupDone = true
		} else {
			err := s.DB.QueryRowContext(r.Context(),
				"SELECT provisioning_state FROM tenant_allocations WHERE user_id=? LIMIT 1", identity.UserID,
			).Scan(&status.TenantState)
			if err != nil {
				status.TenantState = "uninitialized"
			}
			status.InitialSetupDone = status.TenantState == "ready"
		}
	} else if count > 0 {
		// Anonymous clients need only know that bootstrap has closed. Tenant
		// state is intentionally not exposed until a user authenticates.
		status.TenantState = "admin_created"
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(status)
}
