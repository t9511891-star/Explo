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
	if count > 0 {
		// The initial wizard supports one first tenant. Further user provisioning
		// is an administrator workflow added after the first tenant lifecycle.
		err := s.DB.QueryRowContext(r.Context(), "SELECT provisioning_state FROM tenant_allocations ORDER BY created_at LIMIT 1").Scan(&status.TenantState)
		if err != nil {
			status.TenantState = "admin_created"
		}
		status.InitialSetupDone = status.TenantState == "ready"
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(status)
}
