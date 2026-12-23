package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"time"

	"explo/src/web/backend/tenant"
)

type albumRepairScanPage struct {
	Candidates []AlbumRepairCandidate `json:"candidates"`
	Total int `json:"total"`
}

type AlbumRepairScanIssue struct {
	TrackID int64 `json:"trackId"`
	Title string `json:"title"`
	ArtistCredit string `json:"artistCredit"`
	MainArtist string `json:"mainArtist"`
	Album string `json:"album"`
	AlbumArtistCredit string `json:"albumArtistCredit"`
	RelativePath string `json:"relativePath"`
	ReleaseID string `json:"releaseId,omitempty"`
	Status string `json:"status"`
	Reason string `json:"reason"`
}

type AlbumRepairScanResult struct {
	ScannedAt time.Time `json:"scannedAt"`
	VerifiedRecords int `json:"verifiedRecords"`
	VerifiedAndConsistent int `json:"verifiedAndConsistent"`
	NeedsRevalidation int `json:"needsRevalidation"`
	NeedsReconciliation int `json:"needsReconciliation"`
	OrdinaryAlbumCandidates int `json:"ordinaryAlbumCandidates"`
	MissingPrimaryArtist int `json:"missingPrimaryArtist"`
	MissingAlbumArtist int `json:"missingAlbumArtist"`
	Issues []AlbumRepairScanIssue `json:"issues"`
}

// collectAlbumRepairQueuePages invokes the existing read-only queue handler so
// the scan and the visible queue use the same matching and safety decisions.
func (m *Manager) collectAlbumRepairQueuePages(ctx context.Context, env tenant.Environment, endpoint string) ([]AlbumRepairCandidate, error) {
	const pageSize = 100
	all := make([]AlbumRepairCandidate, 0)
	for offset := 0; ; offset += pageSize {
		request := httptest.NewRequest(http.MethodGet, endpoint+"?limit="+strconv.Itoa(pageSize)+"&offset="+strconv.Itoa(offset)+"&includeVerified=true", nil).WithContext(ctx)
		response := httptest.NewRecorder()
		if strings.Contains(endpoint, "verified-ledger") {
			m.HandleVerifiedReleaseRepairCandidates(response, request, env)
		} else {
			m.HandleAlbumRepairCandidates(response, request, env)
		}
		if response.Code != http.StatusOK {
			return nil, fmt.Errorf("Album Repair queue audit failed: %s", strings.TrimSpace(response.Body.String()))
		}
		var page albumRepairScanPage
		if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
			return nil, fmt.Errorf("decode Album Repair queue audit: %w", err)
		}
		all = append(all, page.Candidates...)
		if offset+pageSize >= page.Total || len(page.Candidates) == 0 { break }
	}
	return all, nil
}

// HandleAlbumRepairScan performs a non-destructive audit of both ordinary
// Album Repair candidates and the durable Verified Metadata Repair ledger.
// It deliberately reuses the same queue resolvers and never changes files,
// catalogue rows, ledger decisions, or saved snapshots.
func (m *Manager) HandleAlbumRepairScan(w http.ResponseWriter, r *http.Request, env tenant.Environment) {
	verified, err := m.collectAlbumRepairQueuePages(r.Context(), env, "/api/ui/music/catalog/album-repair/verified-ledger")
	if err != nil { http.Error(w, err.Error(), http.StatusInternalServerError); return }
	ordinary, err := m.collectAlbumRepairQueuePages(r.Context(), env, "/api/ui/music/catalog/album-repair/candidates")
	if err != nil { http.Error(w, err.Error(), http.StatusInternalServerError); return }

	result := AlbumRepairScanResult{
		ScannedAt: time.Now().UTC(),
		VerifiedRecords: len(verified),
		OrdinaryAlbumCandidates: len(ordinary),
		Issues: make([]AlbumRepairScanIssue, 0),
	}
	seen := make(map[string]struct{})
	appendIssue := func(candidate AlbumRepairCandidate, status, reason string) {
		key := strconv.FormatInt(candidate.TrackID, 10)+":"+strings.ToLower(candidate.VerifiedReleaseID)+":"+status
		if _, exists := seen[key]; exists { return }
		seen[key] = struct{}{}
		result.Issues = append(result.Issues, AlbumRepairScanIssue{
			TrackID:candidate.TrackID, Title:candidate.Title, ArtistCredit:candidate.ArtistCredit,
			MainArtist:candidate.MainArtist, Album:candidate.Album, AlbumArtistCredit:candidate.AlbumArtistCredit,
			RelativePath:candidate.RelativePath, ReleaseID:candidate.VerifiedReleaseID,
			Status:status, Reason:reason,
		})
	}
	for _, candidate := range verified {
		switch candidate.ReleaseVerification {
		case "verified":
			result.VerifiedAndConsistent++
		case "needs-revalidation":
			result.NeedsRevalidation++
			appendIssue(candidate, "needs-revalidation", candidate.RepairReason)
		default:
			result.NeedsReconciliation++
			appendIssue(candidate, "needs-reconciliation", candidate.RepairReason)
		}
		if strings.TrimSpace(candidate.MainArtist) == "" {
			result.MissingPrimaryArtist++
			appendIssue(candidate, "missing-primary-artist", "The current track has no resolvable primary artist relationship.")
		}
		if strings.TrimSpace(candidate.AlbumArtistCredit) == "" {
			result.MissingAlbumArtist++
			appendIssue(candidate, "missing-album-artist", "The current album has no album-artist credit.")
		}
	}
	for _, candidate := range ordinary {
		if strings.TrimSpace(candidate.MainArtist) == "" {
			result.MissingPrimaryArtist++
			appendIssue(candidate, "missing-primary-artist", "The current track has no resolvable primary artist relationship.")
		}
		if strings.TrimSpace(candidate.AlbumArtistCredit) == "" {
			result.MissingAlbumArtist++
			appendIssue(candidate, "missing-album-artist", "The current album has no album-artist credit.")
		}
	}
	writeJSON(w, http.StatusOK, result)
}
