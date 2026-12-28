package backend

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"explo/src/web/backend/catalog"
	"explo/src/web/backend/metadatarepair"
	"explo/src/web/backend/tenant"
)

type metadataRepairPreviewRequest struct {
	Path     string            `json:"path"`
	Metadata map[string]string `json:"metadata"`
	ExpectedSHA256 string `json:"expected_sha256,omitempty"`
}

type metadataRepairResponse struct {
	ID        string            `json:"id"`
	Path      string            `json:"path"`
	Current   map[string]string `json:"current"`
	Proposed  map[string]string `json:"proposed"`
	Changes   []metadatarepair.Change `json:"changes"`
	Status    string            `json:"status"`
	CreatedAt string            `json:"created_at"`
}

func publicMetadataRepair(p metadatarepair.Proposal) metadataRepairResponse {
	return metadataRepairResponse{
		ID: p.ID, Path: p.Path, Current: p.Current, Proposed: p.Proposed,
		Changes: p.Changes, Status: p.Status, CreatedAt: p.CreatedAt,
	}
}

func (s *Server) metadataRepairService(r *http.Request) (metadatarepair.Service, error) {
	env, err := tenant.FromContext(r.Context())
	if err != nil { return metadatarepair.Service{}, err }
	// Browser authentication is saved by the account's web settings under its
	// tenant-private data root. Never fall back to a server-global auth file in
	// tenant mode: that would both miss the saved credentials and risk sharing
	// one account's browser session with another account.
	authFile, err := tenantYTMusicAuthPath(env.DataRoot)
	if err != nil {
		return metadatarepair.Service{}, errors.New("tenant YouTube Music authentication storage is unavailable")
	}
	return metadatarepair.Service{MusicRoot: env.MusicRoot, DataRoot: env.DataRoot, YTMusicAuthFile: authFile}, nil
}

func tenantYTMusicAuthPath(dataRoot string) (string, error) {
	return tenant.ResolveWithinRoot(dataRoot, filepath.Join("config", "browser.json"))
}

func decodeMetadataRepairBody(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 32*1024)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil { return err }
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("request must contain exactly one JSON object")
	}
	return nil
}

func writeMetadataRepairError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, metadatarepair.ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, metadatarepair.ErrConflict), errors.Is(err, metadatarepair.ErrState):
		status = http.StatusConflict
	case strings.Contains(err.Error(), "download Cover Art Archive image"), strings.Contains(err.Error(), "Cover Art Archive returned HTTP"):
		status = http.StatusBadGateway
	case strings.Contains(err.Error(), "unsupported metadata field"),
		strings.Contains(err.Error(), "artwork path"),
		strings.Contains(err.Error(), "artwork directory"),
		strings.Contains(err.Error(), "artwork must"),
		strings.Contains(err.Error(), "artwork URL"),
		strings.Contains(err.Error(), "artwork redirect"),
		strings.Contains(err.Error(), "unsupported image type"),
		strings.Contains(err.Error(), "image is empty"),
		strings.Contains(err.Error(), "exceeds 10 MiB"),
		strings.Contains(err.Error(), "readable image"),
		strings.Contains(err.Error(), "invalid image dimensions"),
		strings.Contains(err.Error(), "uploaded artwork"),
		strings.Contains(err.Error(), "title and artist are required"),
		strings.Contains(err.Error(), "at least one metadata field"),
		strings.Contains(err.Error(), "does not change"),
		strings.Contains(err.Error(), "invalid value"),
		strings.Contains(err.Error(), "invalid track path"),
		strings.Contains(err.Error(), "track must be"),
		strings.Contains(err.Error(), "track needs a title and artist"),
		strings.Contains(err.Error(), "unsupported artist-credit research field"):
		status = http.StatusBadRequest
	}
	http.Error(w, err.Error(), status)
}

// handleMetadataRepairRomanisationSuggest exposes only the verified romanised title
// candidate. It deliberately does not create a multi-field metadata proposal.
// handleMetadataRepairAutoRomanise converts Japanese titles to Hepburn romaji.
// This is a suggestion only; the user edits and previews it before writing tags.
func (s *Server) handleMetadataRepairAutoRomanise(w http.ResponseWriter, r *http.Request) {
	if _, err := tenant.FromContext(r.Context()); err != nil { http.Error(w, "tenant environment unavailable", http.StatusServiceUnavailable); return }
	var input struct { Title string }
	if err := decodeMetadataRepairBody(w, r, &input); err != nil { http.Error(w, "invalid auto-romanisation request", http.StatusBadRequest); return }
	title := strings.TrimSpace(input.Title)
	if title == "" || len(title) > 500 { http.Error(w, "enter a title of 1–500 characters", http.StatusBadRequest); return }
	script := "import sys, pykakasi; k=pykakasi.kakasi(); print(''.join(x['hepburn'] for x in k.convert(sys.argv[1])).strip())"
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second); defer cancel()
	output, err := exec.CommandContext(ctx, "python3", "-c", script, title).Output()
	if err != nil { http.Error(w, "automatic romanisation is unavailable", http.StatusBadGateway); return }
	romanised := strings.TrimSpace(string(output))
	if romanised == "" { http.Error(w, "could not produce a romanised title", http.StatusNotFound); return }
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"title_romanized": romanised})
}
func (s *Server) handleMetadataRepairRomanisationSuggest(w http.ResponseWriter, r *http.Request) {
	service, err := s.metadataRepairService(r)
	if err != nil { http.Error(w, "tenant environment unavailable", http.StatusServiceUnavailable); return }
	var input struct { Path string `json:"path"` }
	if err := decodeMetadataRepairBody(w, r, &input); err != nil { http.Error(w, "invalid romanisation request", http.StatusBadRequest); return }
	suggested, err := service.SuggestMetadata(r.Context(), input.Path)
	if err != nil { writeMetadataRepairError(w, err); return }
	title := strings.TrimSpace(suggested["title_romanized"])
	if title == "" { http.Error(w, "no verified romanised title was found for this track", http.StatusNotFound); return }
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"title_romanized": title})
}

func (s *Server) handleMetadataRepairArtistCreditsResearch(w http.ResponseWriter, r *http.Request) {
	service, err := s.metadataRepairService(r)
	if err != nil { http.Error(w, "tenant environment unavailable", http.StatusServiceUnavailable); return }
	var input struct {
		Path string `json:"path"`
		Field string `json:"field"`
	}
	if err := decodeMetadataRepairBody(w, r, &input); err != nil { http.Error(w, "invalid artist credit research request", http.StatusBadRequest); return }
	var result map[string]any
	if strings.TrimSpace(input.Field) != "" {
		result, err = service.ResearchArtistCreditAlternative(r.Context(), input.Path, input.Field)
	} else {
		result, err = service.ResearchArtistCreditAlternatives(r.Context(), input.Path)
	}
	if err != nil { writeMetadataRepairError(w, err); return }
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(result)
}

func (s *Server) handleMetadataRepairArtistCreditsInspect(w http.ResponseWriter, r *http.Request) {
	service, err := s.metadataRepairService(r)
	if err != nil { http.Error(w, "tenant environment unavailable", http.StatusServiceUnavailable); return }
	var input struct { Path string `json:"path"` }
	if err := decodeMetadataRepairBody(w, r, &input); err != nil { http.Error(w, "invalid artist credit inspection request", http.StatusBadRequest); return }
	fields, err := service.InspectArtistCredits(r.Context(), input.Path)
	if err != nil { writeMetadataRepairError(w, err); return }
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"path": input.Path, "fields": fields})
}

func (s *Server) handleMetadataRepairSuggest(w http.ResponseWriter, r *http.Request) {
	service, err := s.metadataRepairService(r)
	if err != nil { http.Error(w, "tenant environment unavailable", http.StatusServiceUnavailable); return }
	var input struct { Path string `json:"path"` }
	if err := decodeMetadataRepairBody(w, r, &input); err != nil { http.Error(w, "invalid repair request", http.StatusBadRequest); return }
	proposal, err := service.SuggestProposal(r.Context(), input.Path)
	if err != nil { writeMetadataRepairError(w, err); return }
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(publicMetadataRepair(proposal))
}

func (s *Server) handleMetadataRepairArtworkSuggest(w http.ResponseWriter, r *http.Request) {
	service, err := s.metadataRepairService(r)
	if err != nil { http.Error(w, "tenant environment unavailable", http.StatusServiceUnavailable); return }
	var input struct { Path string `json:"path"` }
	if err := decodeMetadataRepairBody(w,r,&input); err != nil { http.Error(w,"invalid artwork suggestion request",http.StatusBadRequest); return }
	preview, err := service.SuggestArtwork(r.Context(),input.Path)
	if err != nil { writeMetadataRepairError(w,err); return }
	w.Header().Set("Content-Type","application/json")
	_ = json.NewEncoder(w).Encode(preview)
}

func (s *Server) handleMetadataRepairYTMusicArtworkSuggest(w http.ResponseWriter, r *http.Request) {
	service, err := s.metadataRepairService(r)
	if err != nil { http.Error(w, "tenant environment unavailable", http.StatusServiceUnavailable); return }
	var input struct { Path string `json:"path"` }
	if err := decodeMetadataRepairBody(w, r, &input); err != nil { http.Error(w, "invalid YouTube Music artwork suggestion request", http.StatusBadRequest); return }
	suggestion, err := service.SuggestYTMusicArtwork(r.Context(), input.Path)
	if err != nil { writeMetadataRepairError(w, err); return }
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(suggestion)
}

func (s *Server) handleMetadataRepairAlbumArtworkPreview(w http.ResponseWriter, r *http.Request) {
	service, err := s.metadataRepairService(r)
	if err != nil { http.Error(w, "tenant environment unavailable", http.StatusServiceUnavailable); return }
	var input struct {
		Path string `json:"path"`
		AlbumPath string `json:"album_path"`
		ArtworkPath string `json:"artwork_path"`
		ArtworkURL string `json:"artwork_url"`
	}
	if err := decodeMetadataRepairBody(w, r, &input); err != nil { http.Error(w, "invalid album artwork repair request", http.StatusBadRequest); return }
	var proposal metadatarepair.Proposal
	if strings.TrimSpace(input.ArtworkURL) != "" {
		proposal, err = service.CreateAlbumArtworkURLProposal(r.Context(), input.Path, input.AlbumPath, input.ArtworkURL)
	} else {
		proposal, err = service.CreateAlbumArtworkProposal(r.Context(), input.Path, input.AlbumPath, input.ArtworkPath)
	}
	if err != nil { writeMetadataRepairError(w, err); return }
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(publicMetadataRepair(proposal))
}

func (s *Server) handleMetadataRepairArtworkPreview(w http.ResponseWriter, r *http.Request) {
	service, err := s.metadataRepairService(r)
	if err != nil { http.Error(w, "tenant environment unavailable", http.StatusServiceUnavailable); return }
	var input struct {
		Path string `json:"path"`
		AlbumPath string `json:"album_path"`
		ArtworkPath string `json:"artwork_path"`
		ArtworkURL string `json:"artwork_url"`
	}
	if err := decodeMetadataRepairBody(w,r,&input); err != nil { http.Error(w,"invalid artwork repair request",http.StatusBadRequest); return }
	var proposal metadatarepair.Proposal
	if strings.TrimSpace(input.ArtworkURL) != "" {
		proposal, err = service.CreateArtworkURLProposal(r.Context(),input.Path,input.ArtworkURL)
	} else {
		proposal, err = service.CreateArtworkProposal(r.Context(),input.Path,input.ArtworkPath)
	}
	if err != nil { writeMetadataRepairError(w,err); return }
	w.Header().Set("Content-Type","application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(publicMetadataRepair(proposal))
}

func (s *Server) handleMetadataRepairArtistArtworkPreview(w http.ResponseWriter, r *http.Request) {
	service, err := s.metadataRepairService(r)
	if err != nil { http.Error(w, "tenant environment unavailable", http.StatusServiceUnavailable); return }
	var input struct {
		Path string `json:"path"`
		ArtistPath string `json:"artist_path"`
		ArtworkPath string `json:"artwork_path"`
	}
	if err := decodeMetadataRepairBody(w, r, &input); err != nil { http.Error(w, "invalid artist artwork repair request", http.StatusBadRequest); return }
	proposal, err := service.CreateArtistArtworkProposal(r.Context(), input.Path, input.ArtistPath, input.ArtworkPath)
	if err != nil { writeMetadataRepairError(w, err); return }
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(publicMetadataRepair(proposal))
}

func (s *Server) handleMetadataRepairPreview(w http.ResponseWriter, r *http.Request) {
	service, err := s.metadataRepairService(r)
	if err != nil { http.Error(w, "tenant environment unavailable", http.StatusServiceUnavailable); return }
	var input metadataRepairPreviewRequest
	if err := decodeMetadataRepairBody(w, r, &input); err != nil { http.Error(w, "invalid repair request", http.StatusBadRequest); return }
	proposal, err := service.CreateProposalWithExpectedHash(r.Context(), input.Path, input.Metadata, input.ExpectedSHA256)
	if err != nil { writeMetadataRepairError(w, err); return }
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(publicMetadataRepair(proposal))
}

func (s *Server) handleMetadataRepairGet(w http.ResponseWriter, r *http.Request) {
	service, err := s.metadataRepairService(r)
	if err != nil { http.Error(w, "tenant environment unavailable", http.StatusServiceUnavailable); return }
	proposal, err := service.GetProposal(r.PathValue("id"))
	if err != nil { writeMetadataRepairError(w, err); return }
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(publicMetadataRepair(proposal))
}

func (s *Server) handleMetadataRepairApplyBatch(w http.ResponseWriter, r *http.Request) {
	service, err := s.metadataRepairService(r)
	if err != nil { http.Error(w, "tenant environment unavailable", http.StatusServiceUnavailable); return }
	var input struct { ProposalIDs []string `json:"proposal_ids"` }
	if err := decodeMetadataRepairBody(w, r, &input); err != nil { http.Error(w, "invalid metadata batch request", http.StatusBadRequest); return }
	if len(input.ProposalIDs) == 0 || len(input.ProposalIDs) > 500 { http.Error(w, "select between 1 and 500 metadata proposals", http.StatusBadRequest); return }
	applied, err := service.ApplyBatch(r.Context(), input.ProposalIDs)
	if err != nil { writeMetadataRepairError(w, err); return }
	// Embedded tags are the durable source of truth. Refresh the tenant
	// catalogue after the complete metadata-only batch; folder movement remains
	// a separate, explicit Folder Integrity operation.
	if s.catalogManager != nil {
		env, envErr := tenant.FromContext(r.Context())
		if envErr == nil {
			if _, scanErr := s.catalogManager.StartScan(env); scanErr != nil && !errors.Is(scanErr, catalog.ErrScanAlreadyRunning) {
				slog.Warn("metadata batch applied but catalogue refresh could not start", "err", scanErr)
			}
		}
	}
	response := make([]metadataRepairResponse, 0, len(applied))
	for _, proposal := range applied { response = append(response, publicMetadataRepair(proposal)) }
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"applied": response, "count": len(response), "folder_moves_required": true})
}

func (s *Server) handleMetadataRepairApply(w http.ResponseWriter, r *http.Request) {
	service, err := s.metadataRepairService(r)
	if err != nil { http.Error(w, "tenant environment unavailable", http.StatusServiceUnavailable); return }
	proposal, err := service.Apply(r.Context(), r.PathValue("id"))
	if err != nil { writeMetadataRepairError(w, err); return }
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(publicMetadataRepair(proposal))
}

// shouldStartMetadataRepairCatalogueScan uses the actual changed fields,
// not the full proposed metadata map. Verified-release imprints defer scans
// until their durable post-Keep/Restore snapshot has committed.
func shouldStartMetadataRepairCatalogueScan(proposal metadatarepair.Proposal) bool {
	verifiedReleaseImprint := strings.EqualFold(strings.TrimSpace(proposal.Proposed["explo_verification_method"]), "musicbrainz-release-review") &&
		strings.EqualFold(strings.TrimSpace(proposal.Proposed["explo_verified"]), "1")
	// The independent Covers workflow commits its file rename and catalogue
	// path/hash together in the cover relationship transaction. A generic
	// post-Accept scan here would race that transaction and invalidate the
	// original reviewed snapshot.
	coverIdentityImprint := strings.EqualFold(strings.TrimSpace(proposal.Proposed["explo_is_cover"]), "1")
	if verifiedReleaseImprint || coverIdentityImprint {
		return false
	}
	for _, change := range proposal.Changes {
		field := strings.ToLower(strings.TrimSpace(change.Field))
		if field == "artist" || field == "album_artist" {
			return true
		}
	}
	return false
}

func (s *Server) handleMetadataRepairAccept(w http.ResponseWriter, r *http.Request) {
	service, err := s.metadataRepairService(r)
	if err != nil { http.Error(w, "tenant environment unavailable", http.StatusServiceUnavailable); return }
	proposal, err := service.Accept(r.PathValue("id"))
	if err != nil { writeMetadataRepairError(w, err); return }

	// If accepting a romanised title renamed the file, update the catalogue
	// path and path hash in the same request. Navidrome will discover the new
	// path on its next library scan.
	if proposal.OriginalPath != "" && proposal.Path != proposal.OriginalPath {
		env, envErr := tenant.FromContext(r.Context())
		if envErr != nil { http.Error(w, "repair accepted but catalogue context is unavailable", http.StatusInternalServerError); return }
		pathHash := sha256.Sum256([]byte(proposal.Path))
		if _, dbErr := env.WriteDB.ExecContext(r.Context(), "UPDATE music_tracks SET relative_path=?, path_hash=? WHERE relative_path=? AND is_missing=0", proposal.Path, pathHash[:], proposal.OriginalPath); dbErr != nil {
			http.Error(w, "repair accepted and file renamed, but catalogue path could not be updated; run a catalogue scan to reconcile it", http.StatusInternalServerError); return
		}
	}

	// The audio file tags are the durable source of truth. Keep the tenant
	// catalogue's searchable MBID columns in sync immediately on acceptance,
	// without requiring a full-library rescan.
	env, err := tenant.FromContext(r.Context())
	if err != nil { http.Error(w, "repair accepted but catalogue context is unavailable", http.StatusInternalServerError); return }
	if env.WriteDB != nil {
		if recordingID, ok := proposal.Proposed["musicbrainz_track_id"]; ok {
			_, err = env.WriteDB.ExecContext(r.Context(), `
				UPDATE music_tracks
				SET musicbrainz_track_id = NULLIF(?, ''),
				    musicbrainz_recording_id = NULLIF(?, '')
				WHERE relative_path = ? AND is_missing = 0`, recordingID, recordingID, proposal.Path)
			if err != nil { http.Error(w, "repair accepted but catalogue track identifier could not be refreshed", http.StatusInternalServerError); return }
		}
		if artistID, ok := proposal.Proposed["musicbrainz_artist_id"]; ok {
			_, err = env.WriteDB.ExecContext(r.Context(), `
				UPDATE music_tracks SET musicbrainz_artist_id = NULLIF(?, '')
				WHERE relative_path = ? AND is_missing = 0`, artistID, proposal.Path)
			if err != nil { http.Error(w, "repair accepted but catalogue artist identifier could not be refreshed", http.StatusInternalServerError); return }
		}
		if albumTitle, ok := proposal.Proposed["album"]; ok {
			normalized := strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(albumTitle)), " "))
			_, err = env.WriteDB.ExecContext(r.Context(), `
				UPDATE music_albums a
				JOIN music_tracks t ON t.album_id = a.album_id
				SET a.title = ?, a.normalized_title = ?
				WHERE t.relative_path = ? AND t.is_missing = 0`, albumTitle, normalized, proposal.Path)
			if err != nil { http.Error(w, "repair accepted but catalogue album name could not be refreshed", http.StatusInternalServerError); return }
		}
		if title, ok := proposal.Proposed["title"]; ok {
			normalized := strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(title)), " "))
			_, err = env.WriteDB.ExecContext(r.Context(), "UPDATE music_tracks SET title=?, normalized_title=? WHERE relative_path=? AND is_missing=0", title, normalized, proposal.Path)
			if err != nil { http.Error(w, "repair accepted but catalogue track title could not be refreshed", http.StatusInternalServerError); return }
		}
		if romanized, ok := proposal.Proposed["title_romanized"]; ok {
			_, err = env.WriteDB.ExecContext(r.Context(), "UPDATE music_tracks SET title_romanized=? WHERE relative_path=? AND is_missing=0", romanized, proposal.Path)
			if err != nil { http.Error(w, "repair accepted but catalogue romanised title could not be refreshed", http.StatusInternalServerError); return }
		}
		if translated, ok := proposal.Proposed["title_translated"]; ok {
			_, err = env.WriteDB.ExecContext(r.Context(), "UPDATE music_tracks SET title_translated=? WHERE relative_path=? AND is_missing=0", translated, proposal.Path)
			if err != nil { http.Error(w, "repair accepted but catalogue translated title could not be refreshed", http.StatusInternalServerError); return }
		}
	}
	// Verified-release proposals are finalized as a group. Their post-Keep/
	// Restore endpoint refreshes the durable SHA-256 evidence first and starts
	// the catalogue scan only after that commit.
	if shouldStartMetadataRepairCatalogueScan(proposal) && s.catalogManager != nil {
		if _, scanErr := s.catalogManager.StartScan(env); scanErr != nil && !errors.Is(scanErr, catalog.ErrScanAlreadyRunning) {
			slog.Warn("artist credit accepted but catalogue rescan could not be started", "err", scanErr)
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(publicMetadataRepair(proposal))
}

func (s *Server) handleMetadataRepairRestore(w http.ResponseWriter, r *http.Request) {
	service, err := s.metadataRepairService(r)
	if err != nil { http.Error(w, "tenant environment unavailable", http.StatusServiceUnavailable); return }
	proposal, err := service.Restore(r.PathValue("id"))
	if err != nil { writeMetadataRepairError(w, err); return }
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(publicMetadataRepair(proposal))
}

func (s *Server) registerMetadataRepairRoutes() {
	s.mux.Handle("POST /api/ui/metadata/repair/suggest", s.auth(s.handleMetadataRepairSuggest))
	s.mux.Handle("POST /api/ui/metadata/repair/romanisation-suggest", s.auth(s.handleMetadataRepairRomanisationSuggest))
	s.mux.Handle("POST /api/ui/metadata/repair/auto-romanise", s.auth(s.handleMetadataRepairAutoRomanise))
	s.mux.Handle("POST /api/ui/metadata/repair/artist-credits/inspect", s.auth(s.handleMetadataRepairArtistCreditsInspect))
	s.mux.Handle("POST /api/ui/metadata/repair/artist-credits/research", s.auth(s.handleMetadataRepairArtistCreditsResearch))
	s.mux.Handle("POST /api/ui/metadata/repair/preview", s.auth(s.handleMetadataRepairPreview))
	s.mux.Handle("POST /api/ui/metadata/repair/artwork/suggest", s.auth(s.handleMetadataRepairArtworkSuggest))
	s.mux.Handle("POST /api/ui/metadata/repair/artwork/ytmusic-suggest", s.auth(s.handleMetadataRepairYTMusicArtworkSuggest))
	s.mux.Handle("POST /api/ui/metadata/repair/artwork/preview", s.auth(s.handleMetadataRepairArtworkPreview))
	s.mux.Handle("POST /api/ui/metadata/repair/artwork/album-preview", s.auth(s.handleMetadataRepairAlbumArtworkPreview))
	s.mux.Handle("POST /api/ui/metadata/repair/artwork/artist-preview", s.auth(s.handleMetadataRepairArtistArtworkPreview))
	s.mux.Handle("GET /api/ui/metadata/repair/{id}", s.auth(s.handleMetadataRepairGet))
	s.mux.Handle("POST /api/ui/metadata/repair/apply-batch", s.auth(s.handleMetadataRepairApplyBatch))
	s.mux.Handle("POST /api/ui/metadata/repair/{id}/apply", s.auth(s.handleMetadataRepairApply))
	s.mux.Handle("POST /api/ui/metadata/repair/{id}/accept", s.auth(s.handleMetadataRepairAccept))
	s.mux.Handle("POST /api/ui/metadata/repair/{id}/restore", s.auth(s.handleMetadataRepairRestore))
}
