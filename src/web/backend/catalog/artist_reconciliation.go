package catalog

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"explo/src/web/backend/tenant"
)

type DuplicateArtist struct {
	NormalizedName string `json:"normalizedName"`
	Artists []DuplicateArtistIdentity `json:"artists"`
}

type DuplicateArtistTrack struct {
	ID int64 `json:"id"`
	Title string `json:"title"`
	Album string `json:"album,omitempty"`
	Path string `json:"path"`
}

type DuplicateArtistAlbum struct {
	ID int64 `json:"id"`
	Title string `json:"title"`
	Path string `json:"path"`
}

type DuplicateArtistIdentity struct {
	ID int64 `json:"id"`
	Name string `json:"name"`
	SortName string `json:"sortName"`
	MusicBrainzID string `json:"musicBrainzId,omitempty"`
	TrackCount int `json:"trackCount"`
	AlbumCount int `json:"albumCount"`
	Tracks []DuplicateArtistTrack `json:"tracks"`
	Albums []DuplicateArtistAlbum `json:"albums"`
}

func (m *Manager) HandleArtistDuplicateList(w http.ResponseWriter, r *http.Request, env tenant.Environment) {
	rows, err := env.ReadOnlyDB.QueryContext(r.Context(), `
		SELECT a.normalized_name, a.artist_id, a.name, a.sort_name,
		       COALESCE(a.musicbrainz_artist_id, ''),
		       (SELECT COUNT(DISTINCT t.track_id) FROM music_tracks t
		          LEFT JOIN music_track_artists ta ON ta.track_id = t.track_id
		         WHERE t.main_artist_id = a.artist_id OR ta.artist_id = a.artist_id),
		       (SELECT COUNT(DISTINCT al.album_id) FROM music_albums al
		          LEFT JOIN music_album_artists aa ON aa.album_id = al.album_id
		         WHERE al.album_artist_id = a.artist_id OR aa.artist_id = a.artist_id)
		  FROM music_artists a
		  INNER JOIN (SELECT normalized_name FROM music_artists GROUP BY normalized_name HAVING COUNT(*) > 1) d
		          ON d.normalized_name = a.normalized_name
		 ORDER BY a.normalized_name, a.artist_id`)
	if err != nil { http.Error(w, "could not load duplicate artist identities", http.StatusInternalServerError); return }
	defer func() { _ = rows.Close() }()
	groups := make([]DuplicateArtist, 0)
	index := make(map[string]int)
	for rows.Next() {
		var normalized string
		var artist DuplicateArtistIdentity
		if err := rows.Scan(&normalized, &artist.ID, &artist.Name, &artist.SortName, &artist.MusicBrainzID, &artist.TrackCount, &artist.AlbumCount); err != nil {
			http.Error(w, "could not read duplicate artist identities", http.StatusInternalServerError); return
		}
		i, ok := index[normalized]
		if !ok { i = len(groups); index[normalized] = i; groups = append(groups, DuplicateArtist{NormalizedName: normalized, Artists: []DuplicateArtistIdentity{}}) }
		groups[i].Artists = append(groups[i].Artists, artist)
	}
	if err := rows.Err(); err != nil { http.Error(w, "could not read duplicate artist identities", http.StatusInternalServerError); return }
	if err := rows.Close(); err != nil { http.Error(w, "could not close duplicate artist identities", http.StatusInternalServerError); return }

	// Close the identity result set before issuing preview queries. This avoids
	// holding a pooled DB connection while loading each artist's affected records.
	for groupIndex := range groups {
		for artistIndex := range groups[groupIndex].Artists {
			artist := &groups[groupIndex].Artists[artistIndex]
			artist.Tracks = make([]DuplicateArtistTrack, 0)
			trackRows, trackErr := env.ReadOnlyDB.QueryContext(r.Context(), `
				SELECT DISTINCT t.track_id, t.title, COALESCE(al.title, ''), t.relative_path
				  FROM music_tracks t
				  LEFT JOIN music_albums al ON al.album_id = t.album_id
				  LEFT JOIN music_track_artists ta ON ta.track_id = t.track_id
				 WHERE t.main_artist_id = ? OR ta.artist_id = ?
				 ORDER BY t.title, t.track_id
				 LIMIT 100`, artist.ID, artist.ID)
			if trackErr != nil { http.Error(w, "could not load duplicate artist track preview", http.StatusInternalServerError); return }
			for trackRows.Next() {
				var track DuplicateArtistTrack
				if err := trackRows.Scan(&track.ID, &track.Title, &track.Album, &track.Path); err != nil { _ = trackRows.Close(); http.Error(w, "could not read duplicate artist track preview", http.StatusInternalServerError); return }
				artist.Tracks = append(artist.Tracks, track)
			}
			if err := trackRows.Err(); err != nil { _ = trackRows.Close(); http.Error(w, "could not read duplicate artist track preview", http.StatusInternalServerError); return }
			if err := trackRows.Close(); err != nil { http.Error(w, "could not close duplicate artist track preview", http.StatusInternalServerError); return }

			artist.Albums = make([]DuplicateArtistAlbum, 0)
			albumRows, albumErr := env.ReadOnlyDB.QueryContext(r.Context(), `
				SELECT DISTINCT al.album_id, al.title, al.relative_path
				  FROM music_albums al
				  LEFT JOIN music_album_artists aa ON aa.album_id = al.album_id
				 WHERE al.album_artist_id = ? OR aa.artist_id = ?
				 ORDER BY al.title, al.album_id
				 LIMIT 100`, artist.ID, artist.ID)
			if albumErr != nil { http.Error(w, "could not load duplicate artist album preview", http.StatusInternalServerError); return }
			for albumRows.Next() {
				var album DuplicateArtistAlbum
				if err := albumRows.Scan(&album.ID, &album.Title, &album.Path); err != nil { _ = albumRows.Close(); http.Error(w, "could not read duplicate artist album preview", http.StatusInternalServerError); return }
				artist.Albums = append(artist.Albums, album)
			}
			if err := albumRows.Err(); err != nil { _ = albumRows.Close(); http.Error(w, "could not read duplicate artist album preview", http.StatusInternalServerError); return }
			if err := albumRows.Close(); err != nil { http.Error(w, "could not close duplicate artist album preview", http.StatusInternalServerError); return }
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"groups": groups, "total": len(groups)})
}

type reconcileArtistRequest struct {
	SourceArtistID int64 `json:"sourceArtistId"`
	CanonicalArtistID int64 `json:"canonicalArtistId"`
	Confirm bool `json:"confirm"`
}

func (m *Manager) HandleArtistDuplicateReconcile(w http.ResponseWriter, r *http.Request, env tenant.Environment) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var input reconcileArtistRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || input.SourceArtistID <= 0 || input.CanonicalArtistID <= 0 || input.SourceArtistID == input.CanonicalArtistID {
		http.Error(w, "sourceArtistId and canonicalArtistId must be different positive IDs", http.StatusBadRequest); return
	}
	if !input.Confirm { http.Error(w, "explicit confirmation is required to reconcile artist identities", http.StatusBadRequest); return }

	tx, err := env.WriteDB.BeginTx(r.Context(), nil)
	if err != nil { http.Error(w, "could not begin artist reconciliation", http.StatusInternalServerError); return }
	defer func() { _ = tx.Rollback() }()

	type identity struct { id int64; normalized string; mbid string }
	load := func(id int64) (identity, error) {
		var a identity
		err := tx.QueryRowContext(r.Context(), "SELECT artist_id, normalized_name, COALESCE(musicbrainz_artist_id, '') FROM music_artists WHERE artist_id = ? FOR UPDATE", id).Scan(&a.id, &a.normalized, &a.mbid)
		return a, err
	}
	source, err := load(input.SourceArtistID)
	if err != nil { http.Error(w, "source artist identity was not found", http.StatusNotFound); return }
	target, err := load(input.CanonicalArtistID)
	if err != nil { http.Error(w, "canonical artist identity was not found", http.StatusNotFound); return }
	if source.normalized != target.normalized || strings.TrimSpace(source.normalized) == "" {
		http.Error(w, "only identities with the same normalized artist name can be reconciled", http.StatusBadRequest); return
	}
	if source.mbid != "" && target.mbid != "" && !strings.EqualFold(source.mbid, target.mbid) {
		http.Error(w, "these artist identities have conflicting MusicBrainz IDs; resolve the identity conflict before merging", http.StatusConflict); return
	}

	// A source and canonical credit on the same recording at different positions
	// cannot be collapsed without changing the order of the artist credit.
	var trackPositionConflicts, albumPositionConflicts int
	if err := tx.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM music_track_artists s JOIN music_track_artists t ON t.track_id=s.track_id WHERE s.artist_id=? AND t.artist_id=? AND s.position<>t.position`, source.id, target.id).Scan(&trackPositionConflicts); err != nil {
		http.Error(w, "could not inspect track artist credits", http.StatusInternalServerError); return
	}
	if err := tx.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM music_album_artists s JOIN music_album_artists t ON t.album_id=s.album_id WHERE s.artist_id=? AND t.artist_id=? AND s.position<>t.position`, source.id, target.id).Scan(&albumPositionConflicts); err != nil {
		http.Error(w, "could not inspect album artist credits", http.StatusInternalServerError); return
	}
	if trackPositionConflicts > 0 || albumPositionConflicts > 0 {
		http.Error(w, fmt.Sprintf("reconciliation would change ordered artist credits (%d track and %d album conflicts); no changes were made", trackPositionConflicts, albumPositionConflicts), http.StatusConflict); return
	}

	// Where both identities occupy the same credit position, retain one join row
	// and promote its role if the source row carries a more important credit.
	if _, err := tx.ExecContext(r.Context(), `UPDATE music_track_artists t JOIN music_track_artists s ON s.track_id=t.track_id AND s.position=t.position SET t.artist_role=CASE WHEN s.artist_role='primary' OR t.artist_role='primary' THEN 'primary' WHEN s.artist_role='featured' OR t.artist_role='featured' THEN 'featured' ELSE 'contributor' END WHERE t.artist_id=? AND s.artist_id=?`, target.id, source.id); err != nil {
		http.Error(w, "could not consolidate duplicate track credit positions", http.StatusInternalServerError); return
	}
	if _, err := tx.ExecContext(r.Context(), `DELETE s FROM music_track_artists s JOIN music_track_artists t ON t.track_id=s.track_id AND t.position=s.position WHERE s.artist_id=? AND t.artist_id=?`, source.id, target.id); err != nil {
		http.Error(w, "could not remove duplicate track credit rows", http.StatusInternalServerError); return
	}
	if _, err := tx.ExecContext(r.Context(), `UPDATE music_track_artists SET artist_id=? WHERE artist_id=?`, target.id, source.id); err != nil {
		http.Error(w, "could not transfer track artist credits", http.StatusInternalServerError); return
	}
	if _, err := tx.ExecContext(r.Context(), `UPDATE music_album_artists t JOIN music_album_artists s ON s.album_id=t.album_id AND s.position=t.position SET t.artist_role=CASE WHEN s.artist_role='primary' OR t.artist_role='primary' THEN 'primary' WHEN s.artist_role='featured' OR t.artist_role='featured' THEN 'featured' ELSE 'contributor' END WHERE t.artist_id=? AND s.artist_id=?`, target.id, source.id); err != nil {
		http.Error(w, "could not consolidate duplicate album credit positions", http.StatusInternalServerError); return
	}
	if _, err := tx.ExecContext(r.Context(), `DELETE s FROM music_album_artists s JOIN music_album_artists t ON t.album_id=s.album_id AND t.position=s.position WHERE s.artist_id=? AND t.artist_id=?`, source.id, target.id); err != nil {
		http.Error(w, "could not remove duplicate album credit rows", http.StatusInternalServerError); return
	}
	if _, err := tx.ExecContext(r.Context(), `UPDATE music_album_artists SET artist_id=? WHERE artist_id=?`, target.id, source.id); err != nil {
		http.Error(w, "could not transfer album artist credits", http.StatusInternalServerError); return
	}
	if _, err := tx.ExecContext(r.Context(), "UPDATE music_tracks SET main_artist_id=? WHERE main_artist_id=?", target.id, source.id); err != nil {
		http.Error(w, "could not transfer primary track artist references", http.StatusInternalServerError); return
	}
	if _, err := tx.ExecContext(r.Context(), "UPDATE music_albums SET album_artist_id=? WHERE album_artist_id=?", target.id, source.id); err != nil {
		http.Error(w, "could not transfer album artist references", http.StatusInternalServerError); return
	}
	if target.mbid == "" && source.mbid != "" {
		// The MusicBrainz ID has a unique constraint. Release it from the
		// source row before assigning it to the canonical row, within this
		// transaction so a failure restores the original identity unchanged.
		if _, err := tx.ExecContext(r.Context(), "UPDATE music_artists SET musicbrainz_artist_id=NULL WHERE artist_id=?", source.id); err != nil {
			http.Error(w, "could not release source MusicBrainz identity", http.StatusInternalServerError); return
		}
		if _, err := tx.ExecContext(r.Context(), "UPDATE music_artists SET musicbrainz_artist_id=? WHERE artist_id=?", source.mbid, target.id); err != nil {
			http.Error(w, "could not transfer MusicBrainz identity", http.StatusInternalServerError); return
		}
	}
	if _, err := tx.ExecContext(r.Context(), "DELETE FROM music_artists WHERE artist_id=?", source.id); err != nil {
		http.Error(w, "could not remove reconciled artist identity", http.StatusInternalServerError); return
	}
	if err := tx.Commit(); err != nil {
		http.Error(w, "could not commit artist reconciliation", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"reconciled": true, "sourceArtistId": source.id, "canonicalArtistId": target.id, "message": "Artist references were transferred. Run a catalogue scan to retry previously failed files."})
}

