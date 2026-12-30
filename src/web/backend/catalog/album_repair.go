package catalog

import (
	"net/http"
	"log/slog"
	"strconv"
	"strings"

	"explo/src/web/backend/tenant"
)

// AlbumRepairCandidate is a catalogue-backed review row. MusicBrainz IDs are
// reported as supplied metadata only; their presence is not proof of release
// verification.
type AlbumRepairCandidate struct {
	TrackID int64 `json:"trackId"`
	AlbumID int64 `json:"albumId,omitempty"`
	Title string `json:"title"`
	ArtistCredit string `json:"artistCredit"`
	MainArtist string `json:"mainArtist"`
	Album string `json:"album"`
	AlbumArtistCredit string `json:"albumArtistCredit"`
	RelativePath string `json:"relativePath"`
	Curated bool `json:"curated"`
	TrackMusicBrainzAlbumID string `json:"trackMusicBrainzAlbumId,omitempty"`
	AlbumMusicBrainzReleaseID string `json:"albumMusicBrainzReleaseId,omitempty"`
	ReleaseType string `json:"releaseType,omitempty"`
	ReleaseVerification string `json:"releaseVerification"`
	VerifiedReleaseID string `json:"verifiedReleaseId,omitempty"`
	RepairReason string `json:"repairReason,omitempty"`
	LastVerifiedAt string `json:"lastVerifiedAt,omitempty"`
	VerificationTagStatus string `json:"verificationTagStatus"`
	IsCover bool `json:"isCover,omitempty"`
}

func (m *Manager) HandleAlbumRepairCandidates(w http.ResponseWriter, r *http.Request, env tenant.Environment) {
	limit := 100
	if raw := r.URL.Query().Get("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 { http.Error(w, "invalid candidate limit", http.StatusBadRequest); return }
		limit = value
	}
	if limit > 100 { limit = 100 }
	offset := 0
	if raw := r.URL.Query().Get("offset"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 0 { http.Error(w, "invalid candidate offset", http.StatusBadRequest); return }
		offset = value
	}
	search := strings.TrimSpace(r.URL.Query().Get("search"))
	pattern := "%" + search + "%"
	where := "t.is_missing=0 AND LOWER(TRIM(COALESCE(a.title,''))) <> 'single' AND (?='' OR t.title LIKE ? OR t.artist_credit LIKE ? OR COALESCE(ma.name,'') LIKE ? OR COALESCE(a.title,'') LIKE ? OR t.relative_path LIKE ?)"
	if r.URL.Query().Get("verifiedOnly") == "true" {
		where += " AND (EXISTS (SELECT 1 FROM music_album_release_verifications verified WHERE verified.album_id=a.album_id AND verified.decision='verified') OR EXISTS (SELECT 1 FROM music_verified_album_releases single_verified WHERE single_verified.source_album_id=0 AND single_verified.source_track_id=t.track_id AND single_verified.decision='verified'))"
	} else if r.URL.Query().Get("includeVerified") != "true" {
		where += " AND NOT EXISTS (SELECT 1 FROM music_album_release_verifications verified WHERE verified.album_id=a.album_id AND verified.decision='verified') AND NOT EXISTS (SELECT 1 FROM music_verified_album_releases single_verified WHERE single_verified.source_album_id=0 AND single_verified.source_track_id=t.track_id AND single_verified.decision='verified')"
	}
	args := []any{search, pattern, pattern, pattern, pattern, pattern}
	var total int
	if err := env.ReadOnlyDB.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM music_tracks t LEFT JOIN music_albums a ON a.album_id=t.album_id LEFT JOIN music_artists ma ON ma.artist_id=t.main_artist_id WHERE "+where, args...).Scan(&total); err != nil {
		slog.Error("Album Repair candidate count failed", "user_id", env.UserID, "database", env.DatabaseName, "err", err)
		http.Error(w, "could not count Album Repair candidates", http.StatusInternalServerError); return
	}
	query := "SELECT t.track_id,COALESCE(a.album_id,0),t.title,t.artist_credit,COALESCE(ma.name,''),COALESCE(NULLIF((SELECT vv.release_title FROM music_album_release_verifications vv WHERE vv.album_id=a.album_id AND vv.decision='verified' ORDER BY vv.reviewed_at DESC LIMIT 1),''),NULLIF((SELECT durable.release_title FROM music_verified_album_releases durable WHERE durable.source_album_id=a.album_id AND durable.decision='verified' ORDER BY durable.verified_at DESC LIMIT 1),''),COALESCE(a.title,'')),COALESCE(a.album_artist_credit,''),t.relative_path,t.curated,COALESCE(t.musicbrainz_album_id,''),COALESCE(a.musicbrainz_release_id,''),COALESCE(NULLIF((SELECT JSON_UNQUOTE(JSON_EXTRACT(vv.evidence_json,'$.releaseType')) FROM music_album_release_verifications vv WHERE vv.album_id=a.album_id AND vv.decision='verified' ORDER BY vv.reviewed_at DESC LIMIT 1),''),NULLIF((SELECT JSON_UNQUOTE(JSON_EXTRACT(durable.evidence_json,'$.releaseType')) FROM music_verified_album_releases durable WHERE durable.source_album_id=a.album_id AND durable.decision='verified' ORDER BY durable.verified_at DESC LIMIT 1),''),NULLIF((SELECT JSON_UNQUOTE(JSON_EXTRACT(single_durable.evidence_json,'$.releaseType')) FROM music_verified_album_releases single_durable WHERE single_durable.source_album_id=0 AND single_durable.source_track_id=t.track_id AND single_durable.decision='verified' ORDER BY single_durable.verified_at DESC LIMIT 1),''),COALESCE(NULLIF(a.release_type,''),'')),CASE WHEN EXISTS (SELECT 1 FROM music_album_release_verifications vv WHERE vv.album_id=a.album_id AND vv.decision='verified') OR EXISTS (SELECT 1 FROM music_verified_album_releases single_vv WHERE single_vv.source_album_id=0 AND single_vv.source_track_id=t.track_id AND single_vv.decision='verified') THEN 'verified' WHEN COALESCE(NULLIF(a.musicbrainz_release_id,''),NULLIF(t.musicbrainz_album_id,''))='' THEN 'no-release-id' ELSE COALESCE(v.decision,'unverified') END,COALESCE((SELECT vv.release_id FROM music_album_release_verifications vv WHERE vv.album_id=a.album_id AND vv.decision='verified' ORDER BY vv.reviewed_at DESC LIMIT 1),(SELECT single_vv.release_id FROM music_verified_album_releases single_vv WHERE single_vv.source_album_id=0 AND single_vv.source_track_id=t.track_id AND single_vv.decision='verified' ORDER BY single_vv.verified_at DESC LIMIT 1),''),CASE WHEN t.is_cover=1 OR NULLIF(t.cover_relation_id,'') IS NOT NULL THEN 1 ELSE 0 END FROM music_tracks t LEFT JOIN music_albums a ON a.album_id=t.album_id LEFT JOIN music_artists ma ON ma.artist_id=t.main_artist_id LEFT JOIN music_album_release_verifications v ON v.album_id=a.album_id AND v.release_id=COALESCE(NULLIF(a.musicbrainz_release_id,''),NULLIF(t.musicbrainz_album_id,'')) WHERE "+where+" ORDER BY COALESCE(ma.name,''),t.title,t.track_id LIMIT ? OFFSET ?"
	queryArgs := append(append([]any{}, args...), limit, offset)
	rows, err := env.ReadOnlyDB.QueryContext(r.Context(), query, queryArgs...)
	if err != nil { slog.Error("Album Repair candidate query failed", "user_id", env.UserID, "database", env.DatabaseName, "err", err); http.Error(w, "could not load Album Repair candidates", http.StatusInternalServerError); return }
	defer func() { _ = rows.Close() }()
	candidates := make([]AlbumRepairCandidate, 0)
	for rows.Next() {
		var candidate AlbumRepairCandidate
		if err := rows.Scan(&candidate.TrackID,&candidate.AlbumID,&candidate.Title,&candidate.ArtistCredit,&candidate.MainArtist,&candidate.Album,&candidate.AlbumArtistCredit,&candidate.RelativePath,&candidate.Curated,&candidate.TrackMusicBrainzAlbumID,&candidate.AlbumMusicBrainzReleaseID,&candidate.ReleaseType,&candidate.ReleaseVerification,&candidate.VerifiedReleaseID,&candidate.IsCover); err != nil {
			slog.Error("Album Repair candidate row scan failed", "user_id", env.UserID, "database", env.DatabaseName, "track_id", candidate.TrackID, "err", err)
			http.Error(w, "could not read Album Repair candidates", http.StatusInternalServerError); return
		}
		candidates = append(candidates, candidate)
	}
	if err := rows.Err(); err != nil { slog.Error("Album Repair candidate row iteration failed", "user_id", env.UserID, "database", env.DatabaseName, "err", err); http.Error(w, "could not read Album Repair candidates", http.StatusInternalServerError); return }
	populateLastVerifiedMetadata(r.Context(), env, candidates)
	writeJSON(w, http.StatusOK, map[string]any{"candidates": candidates, "total": total, "limit": limit, "offset": offset})
}
