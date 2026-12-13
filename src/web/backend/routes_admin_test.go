package backend

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"explo/src/web/backend/auth"
)

func TestServerAdminSettingsRejectsPersonalAccounts(t *testing.T) {
	server := &Server{}
	handler := server.serverAdminSettings(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	for _, role := range []string{"user", "admin"} {
		request := httptest.NewRequest(http.MethodGet, "/api/ui/admin/server-media", nil)
		request = request.WithContext(auth.WithIdentity(request.Context(), auth.Identity{
			UserID: "account-id",
			Role:   role,
		}))
		response := httptest.NewRecorder()
		handler(response, request)
		if role == "admin" && response.Code != http.StatusNoContent {
			t.Fatalf("admin request returned %d: %s", response.Code, response.Body.String())
		}
		if role != "admin" && response.Code != http.StatusForbidden {
			t.Fatalf("non-admin request returned %d, want forbidden", response.Code)
		}
	}
}

func TestServerAdminSettingsRejectsMissingIdentity(t *testing.T) {
	server := &Server{}
	handler := server.serverAdminSettings(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	response := httptest.NewRecorder()
	handler(response, httptest.NewRequest(http.MethodGet, "/api/ui/admin/server-media", nil))
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("request without identity returned %d, want unauthorized", response.Code)
	}
}
