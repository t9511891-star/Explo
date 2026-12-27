package catalog

import (
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"

	"explo/src/web/backend/tenant"
)

// HandleVerifiedReleaseRepairCandidates reconstructs the repair queue from the
// durable ledger rather than relying on the rebuildable verification table.
// Path matches are used only to locate current tracks; changed file snapshots
// are explicitly marked for revalidation and are never silently re-approved.
func (m *Manager) HandleVerifiedReleaseRepairCandidates(w http.ResponseWriter, r *http.Request, env tenant.Environment) {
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
	search := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("search")))
	includeVerified := r.URL.Query().Get("includeVerified") == "true"
	rows, err := env.ReadOnlyDB.QueryContext(r.Context(), `SELECT verification_id,release_id,release_title,
		release_artist_credit,COALESCE(release_type,''),evidence_json FROM music_verified_album_releases WHERE decision='verified'
		ORDER BY verified_at DESC,verification_id DESC`)
	if err != nil { http.Error(w, "could not load durable verified release evidence", http.StatusInternalServerError); return }
	type ledgerRow struct {
		id int64
		releaseID, title, artist, releaseType, evidence string
	}
	var ledger []ledgerRow
	for rows.Next() {
		var item ledgerRow
		if err := rows.Scan(&item.id,&item.releaseID,&item.title,&item.artist,&item.releaseType,&item.evidence); err != nil {
			_ = rows.Close()
			http.Error(w, "could not read durable verified release evidence", http.StatusInternalServerError)
			return
		}
		ledger = append(ledger,item)
	}
	if err := rows.Err(); err != nil { _ = rows.Close(); http.Error(w,"could not read durable verified release evidence",500); return }
	if err := rows.Close(); err != nil { http.Error(w,"could not close durable verified release evidence",500); return }

	candidates := make([]AlbumRepairCandidate,0)
	seen := make(map[string]struct{})
	for _, item := range ledger {
		releaseType := strings.TrimSpace(item.releaseType)
		var review AlbumReleaseReview
		if err := json.Unmarshal([]byte(item.evidence),&review); err != nil || len(review.Tracks)==0 {
			// Legacy Explo versions did not always retain per-track evidence.
			// Offer only exact title + artist-credit catalogue candidates for
			// manual re-review. This is not a relationship restoration: the user
			// must open the candidate, fetch current MusicBrainz evidence, match
			// every current track and explicitly confirm again.
			albumRows, queryErr := env.ReadOnlyDB.QueryContext(r.Context(), `SELECT a.album_id,a.title,
				COALESCE(a.album_artist_credit,''),t.track_id,t.title,t.artist_credit,
				COALESCE(ma.name,''),t.relative_path,t.curated,COALESCE(t.musicbrainz_album_id,''),
				COALESCE(a.musicbrainz_release_id,'')
				FROM music_albums a JOIN music_tracks t ON t.album_id=a.album_id
				LEFT JOIN music_artists ma ON ma.artist_id=t.main_artist_id
				WHERE t.is_missing=0 AND LOWER(TRIM(a.title))<>'single'
				ORDER BY a.album_id,t.disc_number,t.track_number,t.track_id`)
			matchedCandidate := false
			if queryErr == nil {
				for albumRows.Next() {
					var candidate AlbumRepairCandidate
					var albumArtist string
					if scanErr := albumRows.Scan(&candidate.AlbumID,&candidate.Album,&albumArtist,
						&candidate.TrackID,&candidate.Title,&candidate.ArtistCredit,&candidate.MainArtist,
						&candidate.RelativePath,&candidate.Curated,&candidate.TrackMusicBrainzAlbumID,
						&candidate.AlbumMusicBrainzReleaseID); scanErr != nil {
						queryErr = scanErr
						break
					}
					if normalizedReleaseText(candidate.Album) != normalizedReleaseText(item.title) ||
						!equivalentArtistCreditText(albumArtist, item.artist) {
						continue
					}
					candidate.VerifiedReleaseID = item.releaseID
					candidate.ReleaseType = releaseType
					candidate.ReleaseVerification = "unresolved"
					candidate.RepairReason = "Possible legacy match based on exact album title and ordered artist-credit text only. This is not an automatic reattachment. Review the current release and verify every current track before confirming."
					key := strconv.FormatInt(candidate.AlbumID,10)+":"+strconv.FormatInt(candidate.TrackID,10)+":"+strings.ToLower(item.releaseID)
					if _,ok := seen[key]; ok { continue }
					seen[key]=struct{}{}
					candidates=append(candidates,candidate)
					matchedCandidate = true
				}
				if iterErr := albumRows.Err(); iterErr != nil { queryErr = iterErr }
				if closeErr := albumRows.Close(); queryErr == nil && closeErr != nil { queryErr = closeErr }
			}
			if queryErr != nil {
				http.Error(w,"could not find possible current albums for legacy verification repair",http.StatusInternalServerError)
				return
			}
			if !matchedCandidate {
				candidates = append(candidates,AlbumRepairCandidate{
					TrackID:-item.id, Title:item.title, ArtistCredit:item.artist, Album:item.title,
					VerifiedReleaseID:item.releaseID, ReleaseVerification:"unresolved",
					RepairReason:"The durable verification record has no usable track-path evidence and no exact title/artist candidate was found. The old decision is retained; locate the current album manually and review it against MusicBrainz.",
				})
			}
			continue
		}
		if strings.TrimSpace(review.ReleaseType) != "" { releaseType = strings.TrimSpace(review.ReleaseType) }
		if review.TrackID == 0 && review.AlbumID > 0 && len(review.Tracks) == 1 {
			// Older Explo versions stored a Single as an album-scoped review.
			// If its ALBUM tag was later intentionally cleared, recover the
			// current track by immutable IDs/path and offer a track-scoped review.
			oldTrack:=review.Tracks[0]
			current,lookupErr:=findReindexedVerifiedTrack(r.Context(),env.ReadOnlyDB,oldTrack)
			if lookupErr!=nil || current.trackID<=0 {
				candidates=append(candidates,AlbumRepairCandidate{TrackID:-item.id,Title:item.title,ArtistCredit:item.artist,ReleaseType:releaseType,VerifiedReleaseID:item.releaseID,ReleaseVerification:"unresolved",RepairReason:"This legacy single verification is retained, but its reviewed track could not be mapped safely. Locate the file and reconcile its identity before re-reviewing."})
				continue
			}
			var candidate AlbumRepairCandidate
			err:=env.ReadOnlyDB.QueryRowContext(r.Context(),`SELECT t.track_id,COALESCE(a.album_id,0),t.title,t.artist_credit,
				COALESCE(ma.name,''),COALESCE(a.title,''),COALESCE(a.album_artist_credit,''),t.relative_path,t.curated,
				COALESCE(t.musicbrainz_album_id,''),COALESCE(a.musicbrainz_release_id,'')
				FROM music_tracks t LEFT JOIN music_albums a ON a.album_id=t.album_id
				LEFT JOIN music_artists ma ON ma.artist_id=t.main_artist_id WHERE t.track_id=? AND t.is_missing=0`,current.trackID).Scan(
				&candidate.TrackID,&candidate.AlbumID,&candidate.Title,&candidate.ArtistCredit,&candidate.MainArtist,
				&candidate.Album,&candidate.AlbumArtistCredit,&candidate.RelativePath,&candidate.Curated,
				&candidate.TrackMusicBrainzAlbumID,&candidate.AlbumMusicBrainzReleaseID)
			if err!=nil {
				candidates=append(candidates,AlbumRepairCandidate{TrackID:-item.id,Title:item.title,ArtistCredit:item.artist,VerifiedReleaseID:item.releaseID,ReleaseVerification:"unresolved",RepairReason:"The legacy single's mapped catalogue track disappeared before it could be reviewed. The saved verification remains intact."})
				continue
			}
			candidate.VerifiedReleaseID=item.releaseID
			candidate.ReleaseType=releaseType
			target,pathErr:=tenant.ResolveWithinRoot(env.MusicRoot,candidate.RelativePath)
			if pathErr!=nil {
				candidate.ReleaseVerification="unresolved";candidate.RepairReason="The legacy single maps to a path that is no longer safe. The saved verification is retained; resolve the path before review."
			} else {
				info,statErr:=os.Lstat(target)
				if statErr!=nil||!info.Mode().IsRegular()||info.Mode()&os.ModeSymlink!=0 {
					candidate.ReleaseVerification="unresolved";candidate.RepairReason="The legacy single is missing or is no longer a regular file. The saved verification is retained."
				} else {
					digest,hashErr:=hashFile(r.Context(),target)
					if hashErr!=nil {candidate.ReleaseVerification="unresolved";candidate.RepairReason="The legacy single could not be hashed. The saved verification is retained."} else if oldTrack.FileHash!=""&&strings.EqualFold(hex.EncodeToString(digest[:]),oldTrack.FileHash) {
						candidate.ReleaseVerification="verified";candidate.RepairReason="This is a legacy album-scoped verification for a standalone Single. The track is safely mapped and can now be re-reviewed without a catalogue album association."
					} else {
						candidate.ReleaseVerification="needs-revalidation";candidate.RepairReason="This legacy single is safely mapped, but its live SHA-256 differs from the saved verification snapshot. Open a fresh MusicBrainz review before re-imprinting metadata."
					}
				}
			}
			key:=strconv.FormatInt(candidate.TrackID,10)+":"+strings.ToLower(item.releaseID)
			if _,ok:=seen[key];!ok {seen[key]=struct{}{};candidates=append(candidates,candidate)}
			continue
		}
		if review.TrackID > 0 && len(review.Tracks) == 1 {
			oldTrack := review.Tracks[0]
			var candidate AlbumRepairCandidate
			var storedHash string
			err := env.ReadOnlyDB.QueryRowContext(r.Context(), `SELECT t.track_id,COALESCE(a.album_id,0),t.title,
				t.artist_credit,COALESCE(ma.name,''),COALESCE(a.title,''),COALESCE(a.album_artist_credit,''),
				t.relative_path,t.curated,COALESCE(t.musicbrainz_album_id,''),COALESCE(a.musicbrainz_release_id,''),
				COALESCE(LOWER(HEX(t.file_hash)),'')
				FROM music_tracks t LEFT JOIN music_albums a ON a.album_id=t.album_id
				LEFT JOIN music_artists ma ON ma.artist_id=t.main_artist_id
				WHERE t.track_id=? AND t.is_missing=0`, review.TrackID).Scan(
				&candidate.TrackID,&candidate.AlbumID,&candidate.Title,&candidate.ArtistCredit,
				&candidate.MainArtist,&candidate.Album,&candidate.AlbumArtistCredit,
				&candidate.RelativePath,&candidate.Curated,&candidate.TrackMusicBrainzAlbumID,
				&candidate.AlbumMusicBrainzReleaseID,&storedHash)
			if err != nil {
				candidates = append(candidates,AlbumRepairCandidate{TrackID:-item.id,Title:item.title,ArtistCredit:item.artist,VerifiedReleaseID:item.releaseID,ReleaseVerification:"unresolved",RepairReason:"The durable standalone-single verification is retained, but its track identity could not be resolved after reindex. Reconcile the track before attempting another review."})
				continue
			}
			target,pathErr:=tenant.ResolveWithinRoot(env.MusicRoot,candidate.RelativePath)
			if pathErr!=nil { candidate.ReleaseVerification="unresolved";candidate.RepairReason="The standalone single path is no longer safe. The durable verification is retained; resolve the path before reviewing it." } else {
				info,statErr:=os.Lstat(target)
				if statErr!=nil||!info.Mode().IsRegular()||info.Mode()&os.ModeSymlink!=0 { candidate.ReleaseVerification="unresolved";candidate.RepairReason="The standalone single is missing or is no longer a regular file. The durable verification is retained." } else {
					digest,hashErr:=hashFile(r.Context(),target)
					if hashErr!=nil { candidate.ReleaseVerification="unresolved";candidate.RepairReason="The standalone single could not be hashed. The durable verification is retained." } else if oldTrack.FileHash!="" && strings.EqualFold(hex.EncodeToString(digest[:]),oldTrack.FileHash) {
						candidate.ReleaseVerification="verified";candidate.RepairReason="The explicit single verification and live file snapshot still match. No catalogue album association is required."
					} else {
						candidate.ReleaseVerification="needs-revalidation";candidate.RepairReason="The standalone single file snapshot changed or is missing. Re-review the single against MusicBrainz before re-imprinting metadata."
					}
				}
			}
			candidate.VerifiedReleaseID=item.releaseID
			candidate.ReleaseType=releaseType
			key:=strconv.FormatInt(candidate.TrackID,10)+":"+strings.ToLower(item.releaseID)
			if _,ok:=seen[key];!ok {seen[key]=struct{}{};candidates=append(candidates,candidate)}
			continue
		}
		type currentTrack struct { candidate AlbumRepairCandidate }
		current := make([]currentTrack,0,len(review.Tracks))
		mappedTrackIDs := make(map[int64]struct{}, len(review.Tracks))
		var currentAlbumID int64
		validPaths := true
		snapshotsMatch := true
		for _, oldTrack := range review.Tracks {
			var candidate AlbumRepairCandidate
			var hash, storedHash string
			var storedSize uint64
			var storedModified sql.NullTime
			var candidateRecordingID, candidateReleaseTrackID string
			const selectCurrentTrack = `SELECT t.track_id,COALESCE(a.album_id,0),t.title,
				t.artist_credit,COALESCE(ma.name,''),COALESCE(a.title,''),COALESCE(a.album_artist_credit,''),
				t.relative_path,t.curated,COALESCE(t.musicbrainz_album_id,''),COALESCE(a.musicbrainz_release_id,''),
				COALESCE(t.file_size,0),t.file_modified_at,COALESCE(LOWER(HEX(t.file_hash)), ''),
				COALESCE(t.musicbrainz_recording_id,''),COALESCE(t.musicbrainz_release_track_id,'')
				FROM music_tracks t LEFT JOIN music_albums a ON a.album_id=t.album_id
				LEFT JOIN music_artists ma ON ma.artist_id=t.main_artist_id WHERE `
			loadCurrentTrack := func(condition, value string) error {
				return env.ReadOnlyDB.QueryRowContext(r.Context(), selectCurrentTrack+condition+" AND t.is_missing=0 LIMIT 1", value).Scan(
					&candidate.TrackID,&candidate.AlbumID,&candidate.Title,&candidate.ArtistCredit,
					&candidate.MainArtist,&candidate.Album,&candidate.AlbumArtistCredit,
					&candidate.RelativePath,&candidate.Curated,&candidate.TrackMusicBrainzAlbumID,
					&candidate.AlbumMusicBrainzReleaseID,&storedSize,&storedModified,&storedHash,
					&candidateRecordingID,&candidateReleaseTrackID)
			}

			// Resolve by immutable MusicBrainz identity before considering a path:
			// Folder Integrity may have moved the file, and the old path may now
			// belong to a completely different track.
			err := sql.ErrNoRows
			if oldTrack.MusicBrainzReleaseTrackID != "" {
				var matches int
				if countErr := env.ReadOnlyDB.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM music_tracks WHERE musicbrainz_release_track_id=? AND is_missing=0", oldTrack.MusicBrainzReleaseTrackID).Scan(&matches); countErr != nil {
					http.Error(w, "could not validate the verified release-track identity", http.StatusInternalServerError); return
				}
				if matches > 1 { validPaths = false; break }
				if matches == 1 { err = loadCurrentTrack("t.musicbrainz_release_track_id=?", oldTrack.MusicBrainzReleaseTrackID) }
			}
			if err != nil && err != sql.ErrNoRows {
				http.Error(w, "could not load the uniquely identified verified release track", http.StatusInternalServerError); return
			}
			if err != nil && oldTrack.RecordingID != "" {
				var matches int
				if countErr := env.ReadOnlyDB.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM music_tracks WHERE musicbrainz_recording_id=? AND is_missing=0", oldTrack.RecordingID).Scan(&matches); countErr != nil {
					http.Error(w, "could not validate the verified recording identity", http.StatusInternalServerError); return
				}
				if matches == 1 { err = loadCurrentTrack("t.musicbrainz_recording_id=?", oldTrack.RecordingID) }
			}
			if err != nil && err != sql.ErrNoRows {
				http.Error(w, "could not load the uniquely identified verified recording", http.StatusInternalServerError); return
			}
			if err != nil {
				// A path is only a fallback when its current embedded identities do
				// not contradict the saved evidence. The live hash below is always
				// recomputed, so a reused path cannot silently inherit verification.
				err = loadCurrentTrack("t.relative_path=?", oldTrack.RelativePath)
				if err != nil && err != sql.ErrNoRows {
					http.Error(w, "could not load the prior verified track path", http.StatusInternalServerError); return
				}
				if err == nil &&
					((oldTrack.MusicBrainzReleaseTrackID != "" && candidateReleaseTrackID != "" && !strings.EqualFold(candidateReleaseTrackID, oldTrack.MusicBrainzReleaseTrackID)) ||
						(oldTrack.RecordingID != "" && candidateRecordingID != "" && !strings.EqualFold(candidateRecordingID, oldTrack.RecordingID))) {
					err = sql.ErrNoRows
				}
			}
			if err != nil || candidate.AlbumID == 0 {
				validPaths = false
				break
			}
			if oldTrack.RecordingID != "" && candidateRecordingID != "" && !strings.EqualFold(candidateRecordingID, oldTrack.RecordingID) {
				validPaths = false; break
			}
			if oldTrack.MusicBrainzReleaseTrackID != "" && candidateReleaseTrackID != "" && !strings.EqualFold(candidateReleaseTrackID, oldTrack.MusicBrainzReleaseTrackID) {
				validPaths = false; break
			}
			if _, duplicate := mappedTrackIDs[candidate.TrackID]; duplicate { validPaths = false; break }
			mappedTrackIDs[candidate.TrackID] = struct{}{}

			target, pathErr := tenant.ResolveWithinRoot(env.MusicRoot, candidate.RelativePath)
			if pathErr != nil { validPaths=false; break }
			info, statErr := os.Lstat(target)
			if statErr != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 { validPaths=false; break }
			// The repair queue is a verification audit: never trust size/mtime or
			// a possibly stale catalogue hash as a substitute for hashing the
			// actual file bytes.
			digest, hashErr := hashFile(r.Context(), target)
			if hashErr != nil { validPaths=false; break }
			hash = hex.EncodeToString(digest[:])
			if currentAlbumID==0 { currentAlbumID=candidate.AlbumID } else if currentAlbumID!=candidate.AlbumID {
				validPaths=false
				break
			}
			if oldTrack.FileHash=="" || !strings.EqualFold(hash,oldTrack.FileHash) { snapshotsMatch=false }
			current=append(current,currentTrack{candidate:candidate})
		}
		if !validPaths || len(current)!=len(review.Tracks) {
			candidates=append(candidates,AlbumRepairCandidate{
				TrackID:-item.id, Title:item.title, ArtistCredit:item.artist, Album:item.title,
				ReleaseType:releaseType, VerifiedReleaseID:item.releaseID, ReleaseVerification:"unresolved",
				RepairReason:"One or more previously verified track paths are missing or now belong to different albums. The saved verification is retained, but automatic repair is blocked until the tracks are reconciled.",
			})
			continue
		}
		var currentAlbumTrackCount int
		if err := env.ReadOnlyDB.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM music_tracks WHERE album_id=? AND is_missing=0", currentAlbumID).Scan(&currentAlbumTrackCount); err != nil {
			http.Error(w, "could not validate current verified album track count", http.StatusInternalServerError); return
		}
		trackSetMatches := currentAlbumTrackCount == len(review.Tracks)
		var currentDecision int
		decisionErr := env.ReadOnlyDB.QueryRowContext(r.Context(), `SELECT 1 FROM music_album_release_verifications
			WHERE album_id=? AND release_id=? AND decision='verified' LIMIT 1`, currentAlbumID, item.releaseID).Scan(&currentDecision)
		if decisionErr != nil && decisionErr != sql.ErrNoRows {
			http.Error(w, "could not validate the current release verification row", http.StatusInternalServerError); return
		}
		status := "unresolved"
		reason := "The durable verification maps to current files, but the current catalogue verification row is missing. Run the Album Repair scan to reconcile the catalogue record; do not re-verify unchanged files just to repair this database relationship."
		if !trackSetMatches {
			reason = "The current catalogue album contains a different number of tracks than the reviewed local set. This is a catalogue grouping/reconciliation issue, not proof that the audio changed. Review the grouping before restoring the verified status."
		} else if decisionErr == nil && snapshotsMatch {
			status = "verified"
			reason = "Explicit verification and every freshly hashed reviewed file still match. Open the release to check current MusicBrainz evidence and repair any missing metadata tags."
		} else if decisionErr == nil && !snapshotsMatch {
			status = "needs-revalidation"
			reason = "One or more live file SHA-256 snapshots changed since verification. Re-review the live release and confirm it again before applying metadata."
		}
		for _, track := range current {
			candidate:=track.candidate
			candidate.VerifiedReleaseID=item.releaseID
			candidate.ReleaseType=releaseType
			candidate.ReleaseVerification=status
			candidate.RepairReason=reason
			key:=strconv.FormatInt(candidate.TrackID,10)+":"+strings.ToLower(item.releaseID)
			if _,ok:=seen[key];ok { continue }
			seen[key]=struct{}{}
			candidates=append(candidates,candidate)
		}
	}
	func shouldIncludeVerifiedRepairCandidate(candidate AlbumRepairCandidate, includeVerified bool) bool {
	return includeVerified || candidate.ReleaseVerification != "verified"
}

filtered:=make([]AlbumRepairCandidate,0,len(candidates))
	for _, candidate:=range candidates {
		// Consistent verified records are hidden from the repair queue by default.
		// Revalidation and reconciliation findings remain visible; the explicit
		// Display Verified Releases toggle opts consistent records back in.
		if !shouldIncludeVerifiedRepairCandidate(candidate, includeVerified) { continue }
		haystack:=strings.ToLower(strings.Join([]string{candidate.Title,candidate.ArtistCredit,candidate.MainArtist,candidate.Album,candidate.RelativePath,candidate.VerifiedReleaseID}, " "))
		if search!="" && !strings.Contains(haystack,search) { continue }
		filtered=append(filtered,candidate)
	}
	sort.SliceStable(filtered,func(i,j int)bool{
		if filtered[i].MainArtist!=filtered[j].MainArtist { return filtered[i].MainArtist<filtered[j].MainArtist }
		if filtered[i].Album!=filtered[j].Album { return filtered[i].Album<filtered[j].Album }
		return filtered[i].Title<filtered[j].Title
	})
	total:=len(filtered)
	if offset>=total { filtered=[]AlbumRepairCandidate{} } else {
		end:=offset+limit
		if end>total { end=total }
		filtered=filtered[offset:end]
	}
	populateLastVerifiedMetadata(r.Context(), env, filtered)
	writeJSON(w,http.StatusOK,map[string]any{"candidates":filtered,"total":total,"limit":limit,"offset":offset})
}
