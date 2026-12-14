package backend

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"explo/src/web/backend/libraryintegrity"
	"explo/src/web/backend/tenant"
)

func (s *Server) handleLibraryIntegrityScan(w http.ResponseWriter, r *http.Request) {
	env, err := tenant.FromContext(r.Context())
	if err != nil {
		http.Error(w, "tenant environment unavailable", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	report, err := (libraryintegrity.Scanner{MusicRoot:env.MusicRoot}).Scan(ctx)
	if err != nil {
		if ctx.Err() != nil {
			http.Error(w, "library scan was cancelled or exceeded its time limit", http.StatusRequestTimeout)
		} else {
			http.Error(w, err.Error(), http.StatusBadRequest)
		}
		return
	}
	w.Header().Set("Content-Type","application/json")
	_ = json.NewEncoder(w).Encode(report)
}
