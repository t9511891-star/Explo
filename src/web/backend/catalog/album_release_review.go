package catalog

import (
 "context"
 "crypto/rand"
 "crypto/sha256"
 "io"
 "log/slog"
 "os"
 "path/filepath"
 "encoding/hex"
 "database/sql"
 "encoding/json"
 "fmt"
 "net/http"
 "regexp"
 "strconv"
 "strings"
 "unicode"
 "explo/src/discovery"
 "explo/src/util"
 "explo/src/web/backend/tenant"
)

// Durable verification rows are scoped by their relational source IDs. Keep
// these lookups aligned with the INSERT paths; evidence_json is payload, not
// the authoritative key for locating a verification decision.
const verifiedTrackEvidenceForUpdateSQL = "SELECT verification_id,evidence_json FROM music_verified_album_releases WHERE source_album_id=0 AND source_track_id=? AND release_id=? AND decision='verified' ORDER BY verified_at DESC,verification_id DESC LIMIT 1 FOR UPDATE"
const verifiedAlbumEvidenceForUpdateSQL = "SELECT verification_id,evidence_json FROM music_verified_album_releases WHERE source_album_id=? AND source_track_id=0 AND release_id=? AND decision='verified' ORDER BY verified_at DESC,verification_id DESC LIMIT 1 FOR UPDATE"

var releaseIDPattern=regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
type mbArtist struct { ID string `json:"id"`; Name string `json:"name"` }
type mbCredit struct { Name string `json:"name"`; Join string `json:"joinphrase"`; Artist mbArtist `json:"artist"` }
type mbRecording struct { ID string `json:"id"`; Title string `json:"title"`; Credit []mbCredit `json:"artist-credit"` }
type mbTrack struct { ID string `json:"id"`; Title string `json:"title"`; Position int `json:"position"`; Number string `json:"number"`; Credit []mbCredit `json:"artist-credit"`; Recording mbRecording `json:"recording"` }
type mbMedium struct { Position int `json:"position"`; Count int `json:"track-count"`; Format string `json:"format"`; Tracks []mbTrack `json:"tracks"` }
type mbRelease struct { ID string `json:"id"`; Title string `json:"title"`; Date string `json:"date"`; Status string `json:"status"`; Credit []mbCredit `json:"artist-credit"`; ReleaseGroup struct{ID string `json:"id"`; PrimaryType string `json:"primary-type"`; SecondaryTypes []string `json:"secondary-types"`; FirstReleaseDate string `json:"first-release-date"`} `json:"release-group"`; Media []mbMedium `json:"media"` }
type MusicBrainzArtistCredit struct {
 Name string `json:"name"`
 ID string `json:"id,omitempty"`
 JoinPhrase string `json:"joinPhrase,omitempty"`
}
type AlbumReleaseReview struct {
 AlbumID int64 `json:"albumId"`; TrackID int64 `json:"trackId,omitempty"`; ReleaseID string `json:"releaseId"`; ReleaseTitle string `json:"releaseTitle"`
 ReleaseArtistCredit string `json:"releaseArtistCredit"`; ReleaseArtistCredits []MusicBrainzArtistCredit `json:"releaseArtistCredits"`; PreferredArtistNames map[string]string `json:"preferredArtistNames,omitempty"`; ReleaseDate string `json:"releaseDate,omitempty"`; OriginalDate string `json:"originalDate,omitempty"`; ReleaseStatus string `json:"releaseStatus,omitempty"`; ReleaseType string `json:"releaseType,omitempty"`; ReleaseGroupID string `json:"releaseGroupId,omitempty"`; AlbumArtistMusicBrainzID string `json:"albumArtistMusicBrainzId,omitempty"`
 ReleaseTrackCount int `json:"releaseTrackCount"`; LocalTrackCount int `json:"localTrackCount"`; MatchedTrackCount int `json:"matchedTrackCount"`; SafeFileHashCount int `json:"safeFileHashCount"`; EvidenceHash string `json:"evidenceHash,omitempty"`
 TitleMatches bool `json:"titleMatches"`; ArtistMatches bool `json:"artistMatches"`; Eligible bool `json:"eligible"`; CoverMode bool `json:"coverMode,omitempty"`
 Tracks []AlbumReleaseTrackReview `json:"tracks"`; ReleaseTracks []MusicBrainzReleaseTrack `json:"releaseTracks"`; Decision string `json:"decision,omitempty"`; ReviewToken string `json:"reviewToken,omitempty"`
}
type MusicBrainzReleaseTrack struct { DiscNumber int `json:"discNumber"`; TrackNumber string `json:"trackNumber"`; Title string `json:"title"`; ArtistCredit string `json:"artistCredit"`; RecordingID string `json:"recordingId,omitempty"` }
type AlbumReleaseTrackReview struct {
 TrackID int64 `json:"trackId"`
 RelativePath string `json:"relativePath"`
 LocalTitle string `json:"localTitle"`
 LocalArtist string `json:"localArtist"`
 Matched bool `json:"matched"`
 MatchedBy string `json:"matchedBy,omitempty"`
 ReleaseTrackTitle string `json:"releaseTrackTitle,omitempty"`
 RecordingID string `json:"recordingId,omitempty"`
 MusicBrainzReleaseTrackID string `json:"releaseTrackId,omitempty"`
 ReleaseArtistCredit string `json:"releaseArtistCredit,omitempty"`
 ReleaseArtistCredits []MusicBrainzArtistCredit `json:"releaseArtistCredits,omitempty"`
 ReleaseArtistIDs string `json:"releaseArtistIds,omitempty"`
 PrimaryArtist string `json:"primaryArtist,omitempty"`
 PrimaryArtistMusicBrainzID string `json:"primaryArtistMusicBrainzId,omitempty"`
 PrimaryArtistCatalogueID int64 `json:"primaryArtistCatalogueId,omitempty"`
 SingleCollectionID string `json:"singleCollectionId,omitempty"`
 ExistingSingleCollectionID string `json:"existingSingleCollectionId,omitempty"`
 DiscNumber int `json:"discNumber,omitempty"`
 TrackNumber string `json:"trackNumber,omitempty"`
 FileHash string `json:"fileHash,omitempty"`
 FileSnapshotStatus string `json:"fileSnapshotStatus,omitempty"`
}
type albumReleaseReviewRequest struct { AlbumID int64 `json:"albumId"`; TrackID int64 `json:"trackId,omitempty"`; ReleaseID string `json:"releaseId"`; Decision string `json:"decision"`; ReviewToken string `json:"reviewToken,omitempty"`; AlbumArtistIDs string `json:"albumArtistIds,omitempty"` }

func creditText(items []mbCredit) string { var b strings.Builder; for _,x:=range items { if x.Name!="" {b.WriteString(x.Name)} else {b.WriteString(x.Artist.Name)}; b.WriteString(x.Join) }; return strings.TrimSpace(b.String()) }
func releaseArtistCredits(items []mbCredit) []MusicBrainzArtistCredit {
 credits := make([]MusicBrainzArtistCredit, 0, len(items))
 for _, item := range items {
  name := strings.TrimSpace(item.Name)
  if name == "" { name = strings.TrimSpace(item.Artist.Name) }
  credits = append(credits, MusicBrainzArtistCredit{Name: name, ID: strings.TrimSpace(item.Artist.ID), JoinPhrase: item.Join})
 }
 return credits
}
func releaseArtistIDs(items []mbCredit) string {
 if len(items) == 0 { return "" }
 ids := make([]string, 0, len(items))
 seen := make(map[string]bool, len(items))
 for _, item := range items {
  id := strings.TrimSpace(item.Artist.ID)
  if !releaseIDPattern.MatchString(id) { return "" }
  key := strings.ToLower(id)
  if !seen[key] { ids = append(ids, id); seen[key] = true }
 }
 return strings.Join(ids, ";")
}
func normalizedReleaseText(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

var artistCreditJoinerPattern = regexp.MustCompile(`(?i)\b(?:feat(?:uring)?|ft|and|with)\b`)

func normalizedArtistCreditParts(s string) string {
	return normalizedReleaseText(artistCreditJoinerPattern.ReplaceAllString(s, " "))
}

// artistCreditMatches accepts different join phrases (for example "&" versus
// "feat.") only when the ordered artist names themselves are identical.
// A single artist name such as "MYTH & ROID" is compared intact.
func artistCreditMatches(local string, remote []mbCredit) bool {
	if len(remote) == 0 {
		return false
	}
	localNormalized := normalizedReleaseText(local)
	if len(remote) == 1 {
		name := remote[0].Name
		if name == "" {
			name = remote[0].Artist.Name
		}
		return localNormalized != "" && localNormalized == normalizedReleaseText(name)
	}
	var remoteNames strings.Builder
	for _, item := range remote {
		name := item.Name
		if name == "" {
			name = item.Artist.Name
		}
		remoteNames.WriteString(normalizedReleaseText(name))
	}
	return localNormalized != "" && normalizedArtistCreditParts(local) == remoteNames.String()
}

func equivalentArtistCreditText(left, right string) bool {
	leftNormalized, rightNormalized := normalizedReleaseText(left), normalizedReleaseText(right)
	if leftNormalized == "" || rightNormalized == "" {
		return false
	}
	if leftNormalized == rightNormalized {
		return true
	}
	return normalizedArtistCreditParts(left) == normalizedArtistCreditParts(right)
}

// releaseTitleMatchCandidates keeps the full local title as the first choice.
// It additionally permits a narrowly defined original-script + romanisation
// form (for example "九尾 - KYUBI") when the prefix contains non-Latin letters
// and the suffix is Latin-only. This is matching evidence only: it never edits
// the stored title. The normal artist and unique track-position checks still apply.
func releaseTitleMatchCandidates(title string) []string {
 title = strings.TrimSpace(title)
 if title == "" { return nil }
 candidates := []string{title}
 seen := map[string]bool{normalizedReleaseText(title): true}
 for _, separator := range []string{" - ", " — ", " – "} {
  index := strings.LastIndex(title, separator)
  if index <= 0 || index+len(separator) >= len(title) { continue }
  original := strings.TrimSpace(title[:index])
  romanized := strings.TrimSpace(title[index+len(separator):])
  hasNonLatin := false
  for _, r := range original { if unicode.IsLetter(r) && r > unicode.MaxASCII { hasNonLatin = true; break } }
  latinOnly := true
  hasLatin := false
  for _, r := range romanized {
   if unicode.IsLetter(r) {
    if r > unicode.MaxASCII { latinOnly = false; break }
    hasLatin = true
   } else if !unicode.IsNumber(r) && !unicode.IsSpace(r) && r != '\'' && r != '-' && r != '.' {
    latinOnly = false; break
   }
  }
  key := normalizedReleaseText(original)
  if hasNonLatin && latinOnly && hasLatin && key != "" && !seen[key] {
   candidates = append(candidates, original)
   seen[key] = true
  }
 }
 return candidates
}

// originalTitleForReleaseMatch prefers the explicit ORIGINALTITLE tag. If it
// is absent, it removes a romanised suffix only when that suffix exactly equals
// the separately stored TITLE_ROMANIZED value. It never guesses at hyphens.
func originalTitleForReleaseMatch(title, explicitOriginal, romanized string) string {
 if value := strings.TrimSpace(explicitOriginal); value != "" { return value }
 title = strings.TrimSpace(title)
 romanized = strings.TrimSpace(romanized)
 if title == "" || romanized == "" { return title }
 for _, separator := range []string{" - ", " — ", " – "} {
  suffix := separator + romanized
  if len(title) > len(suffix) && strings.EqualFold(title[len(title)-len(suffix):], suffix) {
   return strings.TrimSpace(title[:len(title)-len(suffix)])
  }
 }
 return title
}

func matchAlbumTrack(localTitle, localArtist, localRecordingID, releaseTitle, releaseArtist, releaseRecordingID, albumArtist string) (bool, string) {
	if localRecordingID != "" && strings.EqualFold(localRecordingID, releaseRecordingID) {
		return true, "recording-id"
	}
	if normalizedReleaseText(localTitle) != normalizedReleaseText(releaseTitle) {
		return false, ""
	}
	if equivalentArtistCreditText(localArtist, releaseArtist) || equivalentArtistCreditText(localArtist, albumArtist) {
		return true, "title-and-artist"
	}
	return false, ""
}
func fetchMBRelease(ctx context.Context,id string)(mbRelease,error){
 body,err:=discovery.FetchMusicBrainzRelease(ctx,util.NewHttp(util.HttpClientConfig{Timeout:20}),id)
 if err!=nil{return mbRelease{},err}
 var release mbRelease
 if err:=json.Unmarshal(body,&release);err!=nil{return mbRelease{},fmt.Errorf("MusicBrainz returned invalid release data: %w",err)}
 if !strings.EqualFold(release.ID,id)||strings.TrimSpace(release.Title)==""{return mbRelease{},fmt.Errorf("MusicBrainz response did not match the requested release ID")}
 return release,nil
}
type releaseTrackCandidate struct {
 title string
 artist string
 trackArtistCredit string
 recordingID string
 releaseTrackID string
 discNumber int
 trackNumber int
 artistCredits []MusicBrainzArtistCredit
 artistIDs string
}

func uniquePositionCandidate(candidates []int, tracks []releaseTrackCandidate, discNumber, trackNumber int) int {
 if discNumber <= 0 && trackNumber <= 0 { return -1 }
 found := -1
 for _, index := range candidates {
  candidate := tracks[index]
  if discNumber > 0 && candidate.discNumber != discNumber { continue }
  if trackNumber > 0 && candidate.trackNumber != trackNumber { continue }
  if found >= 0 { return -1 }
  found = index
 }
 return found
}

// findReleaseTrack matches exact recording identity first. Only if that does
// not yield one unambiguous candidate does it fall back to the untouched local
// TITLE tag (the original title), compatible artist credit, and track position.
func findReleaseTrack(localTitle, localArtist, localRecordingID string, discNumber, trackNumber int, tracks []releaseTrackCandidate, used []bool, albumArtist string) (int, string) {
 recordingMatches := make([]int, 0, 1)
 if strings.TrimSpace(localRecordingID) != "" {
  for i, candidate := range tracks {
   if !used[i] && strings.EqualFold(strings.TrimSpace(localRecordingID), strings.TrimSpace(candidate.recordingID)) && candidate.recordingID != "" {
    recordingMatches = append(recordingMatches, i)
   }
  }
  if len(recordingMatches) == 1 { return recordingMatches[0], "recording-id" }
  if len(recordingMatches) > 1 {
   if index := uniquePositionCandidate(recordingMatches, tracks, discNumber, trackNumber); index >= 0 { return index, "recording-id-and-position" }
  }
 }
 textMatches := make([]int, 0, 1)
 titleCandidates := releaseTitleMatchCandidates(localTitle)
 matchedByOriginalScriptSuffix := false
 for i, candidate := range tracks {
  if used[i] { continue }
  matched := false
  for candidateIndex, title := range titleCandidates {
   ok, _ := matchAlbumTrack(title, localArtist, "", candidate.title, candidate.artist, "", albumArtist)
   if ok {
    matched = true
    if candidateIndex > 0 { matchedByOriginalScriptSuffix = true }
    break
   }
  }
  if matched { textMatches = append(textMatches, i) }
 }
 if len(textMatches) == 1 {
  // A unique exact title + compatible artist credit is sufficient evidence.
  // Local track/disc numbers can be stale after folder/album repairs and
  // must not veto an otherwise unique MusicBrainz match. Position is reserved
  // for disambiguating multiple same-title/same-artist candidates.
  index := textMatches[0]
  if matchedByOriginalScriptSuffix { return index, "original-script-title-and-artist" }
  return index, "original-title-and-artist"
 }
 if len(textMatches) > 1 {
  if index := uniquePositionCandidate(textMatches, tracks, discNumber, trackNumber); index >= 0 { if matchedByOriginalScriptSuffix { return index, "original-script-title-artist-and-position" }; return index, "original-title-artist-and-position" }
 }
 return -1, ""
}


// findCoverReleaseTrack matches a cover to the original-song release by immutable
// recording ID first, then by a unique exact normalized title. The performing
// cover artist is intentionally not compared with the original artist credit.
func findCoverReleaseTrack(localTitle, localRecordingID string, discNumber, trackNumber int, tracks []releaseTrackCandidate) (int, string) {
	if strings.TrimSpace(localRecordingID) != "" {
		matches := make([]int, 0, 1)
		for i, candidate := range tracks {
			if candidate.recordingID != "" && strings.EqualFold(strings.TrimSpace(localRecordingID), strings.TrimSpace(candidate.recordingID)) { matches = append(matches, i) }
		}
		if len(matches) == 1 { return matches[0], "recording-id" }
		if len(matches) > 1 { if index := uniquePositionCandidate(matches, tracks, discNumber, trackNumber); index >= 0 { return index, "recording-id-and-position" } }
	}
	key := normalizedReleaseText(localTitle)
	if key == "" { return -1, "" }
	matches := make([]int, 0, 1)
	for i, candidate := range tracks { if normalizedReleaseText(candidate.title) == key { matches = append(matches, i) } }
	if len(matches) == 1 { return matches[0], "original-title" }
	if len(matches) > 1 { if index := uniquePositionCandidate(matches, tracks, discNumber, trackNumber); index >= 0 { return index, "original-title-and-position" } }
	return -1, ""
}
 // liveReviewFileSnapshot verifies that the catalogue hash still describes the
 // actual regular file at the reviewed tenant-relative path. A catalogue hash
 // is not considered a stable review snapshot until it matches a fresh digest.
 func liveReviewFileSnapshot(ctx context.Context, musicRoot, relativePath, catalogueHash string) (string, string) {
  target, err := tenant.ResolveWithinRoot(musicRoot, relativePath)
  if err != nil { return "", "unsafe-path" }
  info, err := os.Lstat(target)
  if err != nil { return "", "missing-file" }
  if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 { return "", "not-a-regular-file" }
  digest, err := hashFile(ctx, target)
  if err != nil { return "", "hash-error" }
  liveHash := hex.EncodeToString(digest[:])
  if strings.TrimSpace(catalogueHash) == "" { return "", "catalogue-hash-missing" }
  if !strings.EqualFold(liveHash, catalogueHash) { return "", "catalogue-hash-stale" }
  return liveHash, "stable"
 }


// releaseTrackArtistCredits uses the most specific MusicBrainz credit available.
// The track-level credit takes precedence, then the recording credit, and the
// release credit is the documented fallback when neither is supplied.
func releaseTrackArtistCredits(track mbTrack, releaseCredits []mbCredit) []mbCredit {
	if len(track.Credit) > 0 { return track.Credit }
	if len(track.Recording.Credit) > 0 { return track.Recording.Credit }
	return releaseCredits
}

func releaseReviewTrackCounts(tracks []AlbumReleaseTrackReview) (matched, stableSnapshots int) {
 for _, track := range tracks {
  if !track.Matched { continue }
  matched++
  // FileHash in a review item is populated only by liveReviewFileSnapshot
  // after the current on-disk bytes have matched the catalogue SHA-256.
  if strings.TrimSpace(track.FileHash) != "" { stableSnapshots++ }
 }
 return matched, stableSnapshots
}

func (m *Manager) buildAlbumReleaseReview(ctx context.Context, db *sql.DB, musicRoot string, albumID int64, releaseID string) (AlbumReleaseReview, error) {
 if albumID <= 0 || !releaseIDPattern.MatchString(releaseID) { return AlbumReleaseReview{}, fmt.Errorf("a valid album ID and MusicBrainz release UUID are required") }
 var title, artist string
 if err := db.QueryRowContext(ctx, "SELECT title,COALESCE(album_artist_credit,'') FROM music_albums WHERE album_id=? AND is_missing=0", albumID).Scan(&title, &artist); err != nil {
  if err == sql.ErrNoRows { return AlbumReleaseReview{}, fmt.Errorf("album was not found in this tenant catalogue") }
  return AlbumReleaseReview{}, err
 }
 rows, err := db.QueryContext(ctx, "SELECT t.track_id,t.title,COALESCE(NULLIF(t.cover_original_title,''),NULLIF(t.title_original,''),''),COALESCE(t.title_romanized,''),t.artist_credit,t.relative_path,COALESCE(NULLIF(t.cover_original_recording_id,''),NULLIF(t.musicbrainz_recording_id,''),''),COALESCE(t.disc_number,0),COALESCE(t.track_number,0),COALESCE(LOWER(HEX(t.file_hash)),''),COALESCE(t.main_artist_id,0),COALESCE(ma.name,''),COALESCE(ma.musicbrainz_artist_id,''),COALESCE(t.metadata_json,'') FROM music_tracks t LEFT JOIN music_artists ma ON ma.artist_id=t.main_artist_id WHERE t.album_id=? AND t.is_missing=0 ORDER BY t.disc_number,t.track_number,t.track_id", albumID)
 if err != nil { return AlbumReleaseReview{}, err }
 defer func() { _ = rows.Close() }()
 type localTrack struct { id, primaryArtistID int64; title, explicitOriginalTitle, romanizedTitle, artist, path, recordingID, fileHash, primaryArtist, primaryArtistMBID, metadataJSON string; discNumber, trackNumber int }
 locals := []localTrack{}
 for rows.Next() {
  var item localTrack
  if err := rows.Scan(&item.id, &item.title, &item.explicitOriginalTitle, &item.romanizedTitle, &item.artist, &item.path, &item.recordingID, &item.discNumber, &item.trackNumber, &item.fileHash, &item.primaryArtistID, &item.primaryArtist, &item.primaryArtistMBID, &item.metadataJSON); err != nil { return AlbumReleaseReview{}, err }
  item.title = originalTitleForReleaseMatch(item.title, item.explicitOriginalTitle, item.romanizedTitle)
  locals = append(locals, item)
 }
 if err := rows.Err(); err != nil { return AlbumReleaseReview{}, err }
 if len(locals) == 0 { return AlbumReleaseReview{}, fmt.Errorf("album has no indexed tracks to verify") }

 release, err := fetchMBRelease(ctx, releaseID)
 if err != nil { return AlbumReleaseReview{}, err }
 releaseArtist := creditText(release.Credit)
 releaseTracks := []MusicBrainzReleaseTrack{}
 candidates := []releaseTrackCandidate{}
 trackCount := 0
 for mediumIndex, medium := range release.Media {
  trackCount += medium.Count
  disc := medium.Position
  if disc == 0 { disc = mediumIndex + 1 }
  for trackIndex, track := range medium.Tracks {
   trackArtistCredits := releaseTrackArtistCredits(track, release.Credit)
   trackArtistCredit := creditText(trackArtistCredits)
   trackArtistForMatching := trackArtistCredit
   originalTitle := strings.TrimSpace(track.Recording.Title)
   if originalTitle == "" { originalTitle = strings.TrimSpace(track.Title) }
   position := track.Position
   if position <= 0 { position = trackIndex + 1 }
   number := strings.TrimSpace(track.Number)
   if number == "" || number == "0" { number = fmt.Sprint(position) }
   candidate := releaseTrackCandidate{
    title: originalTitle, artist: trackArtistForMatching, trackArtistCredit: trackArtistCredit, recordingID: strings.TrimSpace(track.Recording.ID),
    releaseTrackID: strings.TrimSpace(track.ID), discNumber: disc, trackNumber: position,
    artistCredits: releaseArtistCredits(trackArtistCredits), artistIDs: releaseArtistIDs(trackArtistCredits),
   }
   candidates = append(candidates, candidate)
   releaseTracks = append(releaseTracks, MusicBrainzReleaseTrack{DiscNumber: disc, TrackNumber: number, Title: originalTitle, ArtistCredit: trackArtistForMatching, RecordingID: candidate.recordingID})
  }
 }
 review := AlbumReleaseReview{
  AlbumID: albumID, ReleaseID: release.ID, ReleaseTitle: release.Title, ReleaseArtistCredit: releaseArtist,
  ReleaseArtistCredits: releaseArtistCredits(release.Credit), ReleaseDate: release.Date,
  OriginalDate: release.ReleaseGroup.FirstReleaseDate, ReleaseStatus: release.Status,
  ReleaseTrackCount: trackCount, LocalTrackCount: len(locals),
  TitleMatches: normalizedReleaseText(title) == normalizedReleaseText(release.Title),
  ArtistMatches: artistCreditMatches(artist, release.Credit), ReleaseGroupID: release.ReleaseGroup.ID,
  ReleaseType: release.ReleaseGroup.PrimaryType, Tracks: []AlbumReleaseTrackReview{}, ReleaseTracks: releaseTracks,
 }
 if len(release.ReleaseGroup.SecondaryTypes) > 0 { review.ReleaseType += " (" + strings.Join(release.ReleaseGroup.SecondaryTypes, ", ") + ")" }
 review.AlbumArtistMusicBrainzID = releaseArtistIDs(release.Credit)
 used := make([]bool, len(candidates))
 for _, local := range locals {
  liveHash, snapshotStatus := liveReviewFileSnapshot(ctx, musicRoot, local.path, local.fileHash)
  item := AlbumReleaseTrackReview{TrackID: local.id, RelativePath: local.path, LocalTitle: local.title, LocalArtist: local.artist, FileHash: liveHash, FileSnapshotStatus: snapshotStatus, PrimaryArtist: local.primaryArtist, PrimaryArtistMusicBrainzID: local.primaryArtistMBID, PrimaryArtistCatalogueID: local.primaryArtistID, SingleCollectionID: singleCollectionIdentity(local.primaryArtistMBID, local.primaryArtistID), ExistingSingleCollectionID: singleCollectionIDFromMetadataJSON(local.metadataJSON), DiscNumber: local.discNumber, TrackNumber: fmt.Sprint(local.trackNumber)}
  index, matchedBy := findReleaseTrack(local.title, local.artist, local.recordingID, local.discNumber, local.trackNumber, candidates, used, releaseArtist)
  if index >= 0 {
   candidate := candidates[index]
   used[index] = true
   item.Matched = true
   item.MatchedBy = matchedBy
   item.ReleaseTrackTitle = candidate.title
   item.RecordingID = candidate.recordingID
   item.MusicBrainzReleaseTrackID = candidate.releaseTrackID
   item.ReleaseArtistCredit = candidate.trackArtistCredit
   item.ReleaseArtistCredits = candidate.artistCredits
   item.ReleaseArtistIDs = candidate.artistIDs
   item.DiscNumber = candidate.discNumber
   item.TrackNumber = fmt.Sprint(candidate.trackNumber)
   // Counts are derived from the validated review-track snapshots below.
   // local.fileHash only proves that the catalogue has a hash; FileHash is
   // populated only when the live file hash matches that catalogue snapshot.
  }
  review.Tracks = append(review.Tracks, item)
 }
 // Count only matched tracks with a validated live-file snapshot. In
 // particular, a non-empty catalogue hash is not proof that the file on disk
 // still matches it.
 review.MatchedTrackCount, review.SafeFileHashCount = releaseReviewTrackCounts(review.Tracks)
 // Album title/artist differences are repair proposals, not blockers. Every local track must still match uniquely and have a stable live snapshot.
 review.Eligible = review.LocalTrackCount > 0 && review.MatchedTrackCount == review.LocalTrackCount && review.SafeFileHashCount == review.LocalTrackCount
 return review, nil
}

 // buildTrackReleaseReview validates a standalone single directly against one
 // catalogue track. It intentionally does not create or require a music_albums row.
 func (m *Manager) buildTrackReleaseReview(ctx context.Context, db *sql.DB, musicRoot string, trackID int64, releaseID, recordingIDOverride string, coverMode bool) (AlbumReleaseReview,error) {
  if trackID<=0 || !releaseIDPattern.MatchString(releaseID) { return AlbumReleaseReview{},fmt.Errorf("a valid track ID and MusicBrainz release UUID are required") }
  var id, primaryArtistID int64
  var disc,number int
  var title,original,romanized,artist,path,recordingID,fileHash,primaryArtist,primaryArtistMBID,metadataJSON string
  var isCoverTrack bool
  err:=db.QueryRowContext(ctx,`SELECT t.track_id,t.title,COALESCE(NULLIF(t.cover_original_title,''),NULLIF(t.title_original,''),''),COALESCE(t.title_romanized,''),t.artist_credit,t.relative_path,COALESCE(NULLIF(t.cover_original_recording_id,''),NULLIF(t.musicbrainz_recording_id,''),''),COALESCE(t.disc_number,0),COALESCE(t.track_number,0),COALESCE(LOWER(HEX(t.file_hash)),''),COALESCE(t.main_artist_id,0),COALESCE(ma.name,''),COALESCE(ma.musicbrainz_artist_id,''),COALESCE(t.metadata_json,''),CASE WHEN t.is_cover=1 OR NULLIF(t.cover_relation_id,'') IS NOT NULL THEN 1 ELSE 0 END FROM music_tracks t LEFT JOIN music_artists ma ON ma.artist_id=t.main_artist_id WHERE t.track_id=? AND t.is_missing=0`,trackID).Scan(&id,&title,&original,&romanized,&artist,&path,&recordingID,&disc,&number,&fileHash,&primaryArtistID,&primaryArtist,&primaryArtistMBID,&metadataJSON,&isCoverTrack)
  if err!=nil {if err==sql.ErrNoRows{return AlbumReleaseReview{},fmt.Errorf("track was not found in this tenant catalogue")};return AlbumReleaseReview{},err}
  if recordingIDOverride = strings.ToLower(strings.TrimSpace(recordingIDOverride)); recordingIDOverride != "" {
   if !releaseIDPattern.MatchString(recordingIDOverride) { return AlbumReleaseReview{},fmt.Errorf("recordingId must be a valid MusicBrainz recording UUID") }
   recordingID = recordingIDOverride
  }
  title=originalTitleForReleaseMatch(title,original,romanized)
  release,err:=fetchMBRelease(ctx,releaseID);if err!=nil{return AlbumReleaseReview{},err}
  primaryType:=strings.TrimSpace(release.ReleaseGroup.PrimaryType)
  if primaryType=="" { return AlbumReleaseReview{},fmt.Errorf("MusicBrainz release has no primary release type; it cannot be classified safely") }
  releaseArtist:=creditText(release.Credit); candidates:=[]releaseTrackCandidate{}; releaseTracks:=[]MusicBrainzReleaseTrack{}; count:=0
  for mi,medium:=range release.Media {count+=medium.Count;discNo:=medium.Position;if discNo==0{discNo=mi+1};for ti,track:=range medium.Tracks{
   credits:=releaseTrackArtistCredits(track,release.Credit); credit:=creditText(credits); remoteTitle:=strings.TrimSpace(track.Recording.Title);if remoteTitle==""{remoteTitle=strings.TrimSpace(track.Title)}
   pos:=track.Position;if pos<=0{pos=ti+1};num:=strings.TrimSpace(track.Number);if num==""||num=="0"{num=fmt.Sprint(pos)}
   candidate:=releaseTrackCandidate{title:remoteTitle,artist:credit,trackArtistCredit:credit,recordingID:strings.TrimSpace(track.Recording.ID),releaseTrackID:strings.TrimSpace(track.ID),discNumber:discNo,trackNumber:pos,artistCredits:releaseArtistCredits(credits),artistIDs:releaseArtistIDs(credits)}
   candidates=append(candidates,candidate);releaseTracks=append(releaseTracks,MusicBrainzReleaseTrack{DiscNumber:discNo,TrackNumber:num,Title:remoteTitle,ArtistCredit:credit,RecordingID:candidate.recordingID})
  }}
  liveHash,snapshot:=liveReviewFileSnapshot(ctx,musicRoot,path,fileHash)
  review:=AlbumReleaseReview{TrackID:trackID,ReleaseID:release.ID,ReleaseTitle:release.Title,ReleaseArtistCredit:releaseArtist,ReleaseArtistCredits:releaseArtistCredits(release.Credit),ReleaseDate:release.Date,OriginalDate:release.ReleaseGroup.FirstReleaseDate,ReleaseStatus:release.Status,ReleaseType:primaryType,ReleaseGroupID:release.ReleaseGroup.ID,ReleaseTrackCount:count,LocalTrackCount:1,TitleMatches:normalizedReleaseText(title)==normalizedReleaseText(release.Title),ArtistMatches:isCoverTrack || artistCreditMatches(artist,release.Credit),CoverMode:coverMode,ReleaseTracks:releaseTracks,Tracks:[]AlbumReleaseTrackReview{}}
  if len(release.ReleaseGroup.SecondaryTypes)>0 { review.ReleaseType += " ("+strings.Join(release.ReleaseGroup.SecondaryTypes,", ")+")" }
  review.AlbumArtistMusicBrainzID=releaseArtistIDs(release.Credit)
  item:=AlbumReleaseTrackReview{TrackID:id,RelativePath:path,LocalTitle:title,LocalArtist:artist,FileHash:liveHash,FileSnapshotStatus:snapshot,PrimaryArtist:primaryArtist,PrimaryArtistMusicBrainzID:primaryArtistMBID,PrimaryArtistCatalogueID:primaryArtistID,SingleCollectionID:singleCollectionIdentity(primaryArtistMBID,primaryArtistID),ExistingSingleCollectionID:singleCollectionIDFromMetadataJSON(metadataJSON),DiscNumber:disc,TrackNumber:fmt.Sprint(number)}
  idx,matchedBy:=findReleaseTrack(title,artist,recordingID,disc,number,candidates,make([]bool,len(candidates)),releaseArtist)
   if coverMode || isCoverTrack { idx,matchedBy=findCoverReleaseTrack(title,recordingID,disc,number,candidates) }
  if idx>=0{candidate:=candidates[idx];item.Matched=true;item.MatchedBy=matchedBy;item.ReleaseTrackTitle=candidate.title;item.RecordingID=candidate.recordingID;item.MusicBrainzReleaseTrackID=candidate.releaseTrackID;item.ReleaseArtistCredit=candidate.trackArtistCredit;item.ReleaseArtistCredits=candidate.artistCredits;item.ReleaseArtistIDs=candidate.artistIDs;item.DiscNumber=candidate.discNumber;item.TrackNumber=fmt.Sprint(candidate.trackNumber);review.MatchedTrackCount=1;if liveHash!=""{review.SafeFileHashCount=1}}
  review.Tracks=append(review.Tracks,item);review.Eligible=review.MatchedTrackCount==1&&review.SafeFileHashCount==1
  return review,nil
 }

func newAlbumReleaseReviewToken() (string, error) {
 raw := make([]byte, 32)
 if _, err := rand.Read(raw); err != nil { return "", fmt.Errorf("generate release review token: %w", err) }
 return hex.EncodeToString(raw), nil
}

func albumReleaseEvidenceHash(review AlbumReleaseReview) (string, error) {
	// Hash only the immutable MusicBrainz evidence and match decisions. Local
	// paths, catalogue IDs and file hashes are deliberately excluded because
	// metadata imprinting changes the whole-file hash without changing audio.
	review.EvidenceHash = ""
	review.ReviewToken = ""
	// Track IDs are catalogue-local and may change during a safe reindex.
	// Track-scoped verification evidence is bound by MusicBrainz IDs and file evidence.
	review.TrackID = 0
	review.Decision = ""
	// A review contains a slice, so the value-copy above still shares its
	// backing array with the caller. Clone it before clearing local-only fields
	// for hashing; otherwise the authoritative review loses its track IDs and
	// paths before it is persisted in the review session.
	review.Tracks = append([]AlbumReleaseTrackReview(nil), review.Tracks...)
	for i := range review.Tracks {
		review.Tracks[i].TrackID = 0
		review.Tracks[i].RelativePath = ""
		review.Tracks[i].LocalTitle = ""
		review.Tracks[i].LocalArtist = ""
		review.Tracks[i].FileHash = ""
		review.Tracks[i].FileSnapshotStatus = ""
		review.Tracks[i].PrimaryArtistCatalogueID = 0
	}
	payload, err := json.Marshal(review)
	if err != nil { return "", err }
	digest := sha256.Sum256(payload)
	return hex.EncodeToString(digest[:]), nil
}


// verifiedSinglePathMayFollowCatalogueRename permits a changed relative path
// only when the reviewed MusicBrainz recording/release-track identity still
// matches the same locked catalogue track. Without immutable IDs, the old path
// must remain exact; a path alone is never used to bless a renamed file.
func verifiedSinglePathMayFollowCatalogueRename(track AlbumReleaseTrackReview, currentRecordingID, currentReleaseTrackID string) bool {
	hasImmutableIdentity := false
	if expected := strings.TrimSpace(track.RecordingID); expected != "" {
		hasImmutableIdentity = true
		if currentRecordingID == "" || !strings.EqualFold(expected, currentRecordingID) { return false }
	}
	if expected := strings.TrimSpace(track.MusicBrainzReleaseTrackID); expected != "" {
		hasImmutableIdentity = true
		if currentReleaseTrackID == "" || !strings.EqualFold(expected, currentReleaseTrackID) { return false }
	}
	return hasImmutableIdentity
}

// startVerifiedMetadataReconciliationScan runs only after the refreshed
// durable file snapshots have committed. A scan reconciles verified ledger
// entries, so starting it before this point can race with and overwrite the
// post-imprint SHA-256 evidence.
func (m *Manager) startVerifiedMetadataReconciliationScan(env tenant.Environment, releaseID string) {
	if _, err := m.StartScan(env); err != nil && err != ErrScanAlreadyRunning {
		slog.Warn("verified metadata was saved but the follow-up catalogue scan could not be started", "release_id", releaseID, "err", err)
	}
}

func (m *Manager) handleTrackVerifiedMetadataImprint(w http.ResponseWriter,r *http.Request,env tenant.Environment,trackID int64,releaseID string) {
 tx,err:=env.WriteDB.BeginTx(r.Context(),nil);if err!=nil{http.Error(w,"could not start verified single metadata reconciliation",500);return};defer func(){_=tx.Rollback()}()
 var verificationID int64;var evidenceJSON string
 err=tx.QueryRowContext(r.Context(),verifiedTrackEvidenceForUpdateSQL,trackID,releaseID).Scan(&verificationID,&evidenceJSON)
 if err!=nil{http.Error(w,"durable verified single evidence was not found",404);return}
 var review AlbumReleaseReview
 if json.Unmarshal([]byte(evidenceJSON),&review)!=nil||review.TrackID!=trackID||review.AlbumID!=0||!strings.EqualFold(review.ReleaseID,releaseID)||len(review.Tracks)!=1{http.Error(w,"durable verified single evidence is invalid",http.StatusConflict);return}
 if strings.EqualFold(strings.SplitN(review.ReleaseType," (",2)[0],"Single") { if err:=persistSingleCollectionIdentities(r.Context(),tx,review);err!=nil{http.Error(w,"could not persist the verified primary-artist Singles identity: "+err.Error(),http.StatusConflict);return} }
 track:=review.Tracks[0]
 var currentPath,currentRecordingID,currentReleaseTrackID string
 if err:=tx.QueryRowContext(r.Context(),"SELECT relative_path,COALESCE(musicbrainz_recording_id,''),COALESCE(musicbrainz_release_track_id,'') FROM music_tracks WHERE track_id=? AND is_missing=0 FOR UPDATE",trackID).Scan(&currentPath,&currentRecordingID,&currentReleaseTrackID);err!=nil{http.Error(w,"verified single no longer matches a current catalogue track",http.StatusConflict);return}
 if currentPath!=track.RelativePath && !verifiedSinglePathMayFollowCatalogueRename(track,currentRecordingID,currentReleaseTrackID) {
  http.Error(w,"verified single path changed without a matching immutable MusicBrainz track identity; review and reconcile the track again",http.StatusConflict);return
 }
 target,pathErr:=tenant.ResolveWithinRoot(env.MusicRoot,currentPath);if pathErr!=nil{http.Error(w,"verified single path is no longer safe",http.StatusConflict);return}
 info,statErr:=os.Lstat(target);if statErr!=nil||!info.Mode().IsRegular()||info.Mode()&os.ModeSymlink!=0{http.Error(w,"verified single is missing or is no longer a regular file",http.StatusConflict);return}
 file,err:=os.Open(target);if err!=nil{http.Error(w,"could not inspect verified single",http.StatusConflict);return};hash:=sha256.New();_,copyErr:=io.Copy(hash,file);closeErr:=file.Close();if copyErr!=nil||closeErr!=nil{http.Error(w,"could not calculate verified single snapshot",500);return}
 raw:=hash.Sum(nil)
 // Keep durable path evidence synchronized when the accepted metadata repair
 // safely renamed the file (for example, a romanised-title filename update).
 review.Tracks[0].RelativePath=currentPath
 review.Tracks[0].FileHash=hex.EncodeToString(raw);review.SafeFileHashCount=1
 if _,err:=tx.ExecContext(r.Context(),"UPDATE music_tracks SET file_hash=?,file_size=0 WHERE track_id=?",raw,trackID);err!=nil{http.Error(w,"could not refresh verified single catalogue snapshot",500);return}
 evidence,err:=json.Marshal(review);if err!=nil{http.Error(w,"could not serialize verified single evidence",500);return}
 result,err:=tx.ExecContext(r.Context(),"UPDATE music_verified_album_releases SET evidence_json=? WHERE verification_id=? AND source_album_id=0 AND source_track_id=? AND release_id=? AND decision='verified'",string(evidence),verificationID,trackID,releaseID);if err!=nil{http.Error(w,"could not save verified single snapshot",500);return}
 affected,err:=result.RowsAffected();if err!=nil||affected!=1{http.Error(w,"verified single evidence changed before its snapshot could be saved",http.StatusConflict);return}
 if err:=tx.Commit();err!=nil{http.Error(w,"could not commit verified single snapshot",500);return}
 m.startVerifiedMetadataReconciliationScan(env, releaseID)
 writeJSON(w,200,map[string]any{"updatedTracks":1,"evidenceHash":review.EvidenceHash})
}

// HandleVerifiedMetadataImprint records the post-remux file snapshots after
// the user explicitly keeps the verified metadata proposals. This keeps future
// reindex reconciliation bound to the exact, now-imprinted files.
func (m *Manager) HandleVerifiedMetadataImprint(w http.ResponseWriter, r *http.Request, env tenant.Environment) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var input struct {
		AlbumID int64 `json:"albumId"`
		TrackID int64 `json:"trackId"`
		ReleaseID string `json:"releaseId"`
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || (input.AlbumID <= 0 && input.TrackID <= 0) || !releaseIDPattern.MatchString(input.ReleaseID) {
		http.Error(w, "albumId or trackId and a valid MusicBrainz release UUID are required", http.StatusBadRequest)
		return
	}
	if input.TrackID > 0 { m.handleTrackVerifiedMetadataImprint(w,r,env,input.TrackID,input.ReleaseID); return }
	tx, err := env.WriteDB.BeginTx(r.Context(), nil)
	if err != nil { http.Error(w, "could not start verified metadata reconciliation", http.StatusInternalServerError); return }
	defer func() { _ = tx.Rollback() }()
	var verificationID int64
	var evidenceJSON string
	err = tx.QueryRowContext(r.Context(), verifiedAlbumEvidenceForUpdateSQL, input.AlbumID, input.ReleaseID).Scan(&verificationID, &evidenceJSON)
	if err != nil { http.Error(w, "durable verified release evidence was not found", http.StatusNotFound); return }
	var review AlbumReleaseReview
	if err := json.Unmarshal([]byte(evidenceJSON), &review); err != nil || review.AlbumID != input.AlbumID || !strings.EqualFold(review.ReleaseID, input.ReleaseID) || len(review.Tracks) == 0 {
		http.Error(w, "durable verified release evidence is invalid", http.StatusConflict); return
	}
 if strings.EqualFold(strings.SplitN(review.ReleaseType," (",2)[0],"Single") { if err:=persistSingleCollectionIdentities(r.Context(),tx,review);err!=nil{http.Error(w,"could not persist the verified primary-artist Singles identity: "+err.Error(),http.StatusConflict);return} }
	var verifiedDecision int
	if err := tx.QueryRowContext(r.Context(), "SELECT 1 FROM music_album_release_verifications WHERE album_id=? AND release_id=? AND decision='verified' FOR UPDATE", input.AlbumID, input.ReleaseID).Scan(&verifiedDecision); err != nil {
		http.Error(w, "current release verification could not be confirmed", http.StatusConflict); return
	}
	seen := make(map[string]struct{}, len(review.Tracks))
	for index := range review.Tracks {
		relative := strings.TrimSpace(review.Tracks[index].RelativePath)
		if relative == "" { http.Error(w, "verified evidence is missing a track path", http.StatusConflict); return }
		if _, exists := seen[relative]; exists { http.Error(w, "verified evidence contains duplicate track paths", http.StatusConflict); return }
		seen[relative] = struct{}{}
		target, resolveErr := tenant.ResolveWithinRoot(env.MusicRoot, relative)
		if resolveErr != nil { http.Error(w, "verified track path is no longer safe", http.StatusConflict); return }
		info, statErr := os.Lstat(target)
		if statErr != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			http.Error(w, "a verified track is missing or is no longer a regular file", http.StatusConflict); return
		}
		file, openErr := os.Open(target)
		if openErr != nil { http.Error(w, "could not inspect an imprinted verified track", http.StatusConflict); return }
		hash := sha256.New()
		_, copyErr := io.Copy(hash, file)
		closeErr := file.Close()
		if copyErr != nil || closeErr != nil { http.Error(w, "could not calculate an imprinted track snapshot", http.StatusInternalServerError); return }
		rawHash := hash.Sum(nil)
		review.Tracks[index].FileHash = hex.EncodeToString(rawHash)
		var trackID int64
		var currentAlbumID sql.NullInt64
		var currentReleaseID string
		if err := tx.QueryRowContext(r.Context(), "SELECT track_id,album_id,COALESCE(musicbrainz_album_id,'') FROM music_tracks WHERE relative_path=? AND is_missing=0 FOR UPDATE", relative).Scan(&trackID, &currentAlbumID, &currentReleaseID); err != nil {
			http.Error(w, "a verified track is no longer present in the current catalogue", http.StatusConflict); return
		}
		if !verifiedTrackAssociationMatches(review, input.AlbumID, currentAlbumID, currentReleaseID) {
			http.Error(w, "the verified track's catalogue identity changed after release review", http.StatusConflict); return
		}
		// Refresh the catalogue hash but force the next scan to re-probe metadata.
		// Setting file_size=0 prevents the scanner's size/mtime fast path from
		// skipping the newly imprinted or restored tags.
		if _, err := tx.ExecContext(r.Context(), "UPDATE music_tracks SET file_hash=?,file_size=0 WHERE track_id=?", rawHash, trackID); err != nil {
			http.Error(w, "could not refresh the catalogue file snapshot", http.StatusInternalServerError); return
		}
	}
	review.SafeFileHashCount = len(review.Tracks)
	evidence, err := json.Marshal(review)
	if err != nil { http.Error(w, "could not update verified release evidence", http.StatusInternalServerError); return }
	if _, err := tx.ExecContext(r.Context(), "UPDATE music_verified_album_releases SET evidence_json=? WHERE verification_id=?", string(evidence), verificationID); err != nil {
		http.Error(w, "could not save imprinted file snapshots", http.StatusInternalServerError); return
	}
	if _, err := tx.ExecContext(r.Context(), "UPDATE music_album_release_verifications SET evidence_json=? WHERE album_id=? AND release_id=? AND decision='verified'", string(evidence), input.AlbumID, input.ReleaseID); err != nil {
		http.Error(w, "could not refresh current verification evidence", http.StatusInternalServerError); return
	}
	if err := tx.Commit(); err != nil { http.Error(w, "could not commit imprinted file snapshots", http.StatusInternalServerError); return }
	m.startVerifiedMetadataReconciliationScan(env, input.ReleaseID)
	writeJSON(w, http.StatusOK, map[string]any{"updatedTracks": len(review.Tracks), "evidenceHash": review.EvidenceHash})
}

// inheritVerifiedReleaseArtistIDs fills missing track-level IDs only when
// the ordered track artist names exactly match the explicitly verified release
// artist credit. It never overwrites a conflicting non-empty artist ID.
func inheritVerifiedReleaseArtistIDs(review *AlbumReleaseReview) {
	if review == nil || len(review.ReleaseArtistCredits) == 0 { return }
	ids := make([]string, len(review.ReleaseArtistCredits))
	for index, credit := range review.ReleaseArtistCredits {
		id := strings.TrimSpace(credit.ID)
		if strings.TrimSpace(credit.Name) == "" || !releaseIDPattern.MatchString(id) { return }
		ids[index] = strings.ToLower(id)
	}
	for trackIndex := range review.Tracks {
		track := &review.Tracks[trackIndex]
		if len(track.ReleaseArtistCredits) != len(review.ReleaseArtistCredits) { continue }
		matches := true
		for index, credit := range track.ReleaseArtistCredits {
			releaseCredit := review.ReleaseArtistCredits[index]
			if normalizedReleaseText(credit.Name) == "" || normalizedReleaseText(credit.Name) != normalizedReleaseText(releaseCredit.Name) {
				matches = false; break
			}
			if existing := strings.TrimSpace(credit.ID); existing != "" && !strings.EqualFold(existing, ids[index]) {
				matches = false; break
			}
		}
		if !matches { continue }
		for index := range track.ReleaseArtistCredits { track.ReleaseArtistCredits[index].ID = ids[index] }
		track.ReleaseArtistIDs = strings.Join(ids, ";")
	}
}

func mergeStoredAlbumArtistIDs(ctx context.Context, db *sql.DB, review *AlbumReleaseReview) error {
	var evidenceJSON string
	err:=db.QueryRowContext(ctx,`SELECT evidence_json FROM music_verified_album_releases
		WHERE release_id=? AND decision='verified' ORDER BY verified_at DESC,verification_id DESC LIMIT 1`,review.ReleaseID).Scan(&evidenceJSON)
	if err==sql.ErrNoRows{return nil}
	if err!=nil{return fmt.Errorf("load previously verified album artist IDs: %w",err)}
	var previous AlbumReleaseReview
	if err:=json.Unmarshal([]byte(evidenceJSON),&previous);err!=nil{return nil}
	if len(previous.ReleaseArtistCredits)==0 || len(previous.ReleaseArtistCredits)!=len(review.ReleaseArtistCredits){return nil}
	ids:=make([]string,0,len(review.ReleaseArtistCredits))
	for index, oldCredit:=range previous.ReleaseArtistCredits{
		current:=review.ReleaseArtistCredits[index]
		if !strings.EqualFold(strings.TrimSpace(oldCredit.Name),strings.TrimSpace(current.Name)) || oldCredit.JoinPhrase!=current.JoinPhrase || !releaseIDPattern.MatchString(strings.TrimSpace(oldCredit.ID)){return nil}
		oldID:=strings.ToLower(strings.TrimSpace(oldCredit.ID))
		currentID:=strings.ToLower(strings.TrimSpace(current.ID))
		if currentID!="" && currentID!=oldID{return nil}
		ids=append(ids,oldID)
	}
	for index,id:=range ids{review.ReleaseArtistCredits[index].ID=id}
	review.AlbumArtistMusicBrainzID=strings.Join(ids,";")
	inheritVerifiedReleaseArtistIDs(review)
	return nil
}

func mergeStoredTrackArtistIDs(ctx context.Context, db *sql.DB, review *AlbumReleaseReview, trackID int64) error {
	var evidenceJSON string
	err := db.QueryRowContext(ctx, `SELECT evidence_json FROM music_verified_album_releases
		WHERE source_album_id=0 AND source_track_id=? AND release_id=? AND decision='verified'
		ORDER BY verified_at DESC,verification_id DESC LIMIT 1`, trackID, review.ReleaseID).Scan(&evidenceJSON)
	var previous AlbumReleaseReview
	if err == nil {
		if unmarshalErr := json.Unmarshal([]byte(evidenceJSON), &previous); unmarshalErr != nil {
			return nil
		}
		review.Decision = "verified"
	} else if err == sql.ErrNoRows {
		// Older Explo versions stored a Single's verification at album scope.
		// Reuse that evidence only when this exact file path and SHA-256 snapshot
		// can be matched to one track in the saved review.
		rows, queryErr := db.QueryContext(ctx, `SELECT evidence_json FROM music_verified_album_releases
			WHERE source_track_id=0 AND release_id=? AND decision='verified'
			ORDER BY verified_at DESC,verification_id DESC`, review.ReleaseID)
		if queryErr != nil {
			return fmt.Errorf("load legacy album-scoped Single artist IDs: %w", queryErr)
		}
		currentTrack := AlbumReleaseTrackReview{}
		if len(review.Tracks) > 0 {
			currentTrack = review.Tracks[0]
		}
		for rows.Next() {
			var raw string
			if scanErr := rows.Scan(&raw); scanErr != nil {
				_ = rows.Close()
				return fmt.Errorf("read legacy album-scoped Single evidence: %w", scanErr)
			}
			var candidate AlbumReleaseReview
			if json.Unmarshal([]byte(raw), &candidate) != nil {
				continue
			}
			for _, oldTrack := range candidate.Tracks {
				pathMatches := strings.TrimSpace(oldTrack.RelativePath) != "" && oldTrack.RelativePath == currentTrack.RelativePath
				hashMatches := strings.TrimSpace(oldTrack.FileHash) != "" && strings.EqualFold(oldTrack.FileHash, currentTrack.FileHash)
				recordingMatches := strings.TrimSpace(oldTrack.RecordingID) != "" && strings.EqualFold(oldTrack.RecordingID, currentTrack.RecordingID)
				releaseTrackMatches := strings.TrimSpace(oldTrack.MusicBrainzReleaseTrackID) != "" && strings.EqualFold(oldTrack.MusicBrainzReleaseTrackID, currentTrack.MusicBrainzReleaseTrackID)
				if pathMatches && (hashMatches || recordingMatches || releaseTrackMatches) {
					previous = candidate
					review.Decision = "verified"
					break
				}
			}
			if review.Decision == "verified" {
				break
			}
		}
		if closeErr := rows.Close(); closeErr != nil {
			return fmt.Errorf("close legacy Single evidence query: %w", closeErr)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("iterate legacy Single evidence: %w", err)
		}
	} else {
		return fmt.Errorf("load previously verified single artist IDs: %w", err)
	}

	if len(previous.ReleaseArtistCredits) == 0 || len(previous.ReleaseArtistCredits) != len(review.ReleaseArtistCredits) {
		return nil
	}
	ids := make([]string, len(review.ReleaseArtistCredits))
	for i, old := range previous.ReleaseArtistCredits {
		current := review.ReleaseArtistCredits[i]
		if !strings.EqualFold(strings.TrimSpace(old.Name), strings.TrimSpace(current.Name)) || old.JoinPhrase != current.JoinPhrase || !releaseIDPattern.MatchString(strings.TrimSpace(old.ID)) {
			return nil
		}
		oldID, currentID := strings.ToLower(strings.TrimSpace(old.ID)), strings.ToLower(strings.TrimSpace(current.ID))
		if currentID != "" && currentID != oldID {
			return nil
		}
		ids[i] = oldID
	}
	for i, id := range ids {
		review.ReleaseArtistCredits[i].ID = id
	}
	review.AlbumArtistMusicBrainzID = strings.Join(ids, ";")
	inheritVerifiedReleaseArtistIDs(review)
	return nil
}

func applyPrimaryArtistCollectionIdentity(ctx context.Context, db *sql.DB, review *AlbumReleaseReview) error {
	if review == nil {
		return nil
	}
	for i := range review.Tracks {
		track := &review.Tracks[i]
		if strings.TrimSpace(track.PrimaryArtistMusicBrainzID) == "" && len(review.ReleaseArtistCredits) > 0 {
			primary := review.ReleaseArtistCredits[0]
			if normalizedReleaseText(primary.Name) == normalizedReleaseText(track.PrimaryArtist) && releaseIDPattern.MatchString(strings.TrimSpace(primary.ID)) {
				track.PrimaryArtistMusicBrainzID = strings.ToLower(strings.TrimSpace(primary.ID))
			}
		}

		// Once an artist collection identity has been persisted, it takes
		// precedence over the current display name or a newly discovered MBID.
		var persisted string
		err := db.QueryRowContext(ctx, "SELECT collection_id FROM music_artist_single_collection_ids WHERE artist_id=?", track.PrimaryArtistCatalogueID).Scan(&persisted)
		if err == nil {
			if strings.HasPrefix(persisted, "mbid:") {
				persistedMBID := strings.TrimPrefix(persisted, "mbid:")
				if !releaseIDPattern.MatchString(persistedMBID) {
					return fmt.Errorf("the persisted Singles collection identity for %q is invalid", track.PrimaryArtist)
				}
				if track.PrimaryArtistMusicBrainzID != "" && !strings.EqualFold(track.PrimaryArtistMusicBrainzID, persistedMBID) {
					return fmt.Errorf("the primary artist MusicBrainz identity conflicts with its persisted Singles collection")
				}
				track.PrimaryArtistMusicBrainzID = persistedMBID
			} else if !strings.HasPrefix(persisted, "explo-artist:") {
				return fmt.Errorf("the persisted Singles collection identity for %q is invalid", track.PrimaryArtist)
			}
			track.SingleCollectionID = persisted
			continue
		}
		if err != sql.ErrNoRows {
			return fmt.Errorf("load persisted Singles collection identity: %w", err)
		}

		if review.Decision == "verified" && strings.TrimSpace(track.ExistingSingleCollectionID) != "" {
			existing := strings.TrimSpace(track.ExistingSingleCollectionID)
			if strings.HasPrefix(existing, "mbid:") && releaseIDPattern.MatchString(strings.TrimPrefix(existing, "mbid:")) && strings.EqualFold(strings.TrimPrefix(existing, "mbid:"), track.PrimaryArtistMusicBrainzID) {
				track.SingleCollectionID = existing
				continue
			}
			if strings.HasPrefix(existing, "explo-artist:") && len(review.ReleaseArtistCredits) > 0 && normalizedReleaseText(review.ReleaseArtistCredits[0].Name) == normalizedReleaseText(track.PrimaryArtist) {
				track.SingleCollectionID = existing
				continue
			}
		}
		track.SingleCollectionID = singleCollectionIdentity(track.PrimaryArtistMusicBrainzID, track.PrimaryArtistCatalogueID)
	}
	return nil
}

func (m *Manager) HandleAlbumReleaseReview(w http.ResponseWriter,r *http.Request,env tenant.Environment){
 trackID,_:=strconv.ParseInt(r.URL.Query().Get("trackId"),10,64)
 albumID,_:=strconv.ParseInt(r.URL.Query().Get("albumId"),10,64)
 id:=strings.TrimSpace(r.URL.Query().Get("releaseId"))
 coverMode := r.URL.Query().Get("cover") == "true"
 var review AlbumReleaseReview; var err error
 if trackID>0 { review,err=m.buildTrackReleaseReview(r.Context(),env.ReadOnlyDB,env.MusicRoot,trackID,id,r.URL.Query().Get("recordingId"),coverMode) } else if albumID>0 { review,err=m.buildAlbumReleaseReview(r.Context(),env.ReadOnlyDB,env.MusicRoot,albumID,id) } else { http.Error(w,"valid albumId or trackId is required",400);return }
 if err!=nil {http.Error(w,err.Error(),http.StatusBadGateway);return}
 if trackID>0 && !coverMode {
  _=env.ReadOnlyDB.QueryRowContext(r.Context(),`SELECT decision FROM music_verified_album_releases WHERE source_album_id=0 AND source_track_id=? AND release_id=? ORDER BY verified_at DESC LIMIT 1`,trackID,id).Scan(&review.Decision)
  if review.Decision!="rejected" { if err:=mergeStoredTrackArtistIDs(r.Context(),env.ReadOnlyDB,&review,trackID);err!=nil{http.Error(w,"could not restore previously verified single artist IDs",500);return} }
 } else if trackID==0 {
  _=env.ReadOnlyDB.QueryRowContext(r.Context(),"SELECT decision FROM music_album_release_verifications WHERE album_id=? AND release_id=?",albumID,id).Scan(&review.Decision)
  if review.Decision!="rejected" {if err:=mergeStoredAlbumArtistIDs(r.Context(),env.ReadOnlyDB,&review);err!=nil{http.Error(w,"could not restore previously verified album artist IDs",500);return}}
 }
 if !coverMode { if err:=applyPrimaryArtistCollectionIdentity(r.Context(),env.ReadOnlyDB,&review);err!=nil{http.Error(w,"could not resolve the primary-artist Singles collection identity",http.StatusConflict);return} }
 token,err:=newAlbumReleaseReviewToken();if err!=nil{http.Error(w,"could not create a release review session",500);return}
 digest,err:=albumReleaseEvidenceHash(review);if err!=nil{http.Error(w,"could not calculate release evidence integrity hash",500);return}
 review.EvidenceHash=digest;evidence,err:=json.Marshal(review);if err!=nil{http.Error(w,"could not store release review evidence",500);return}
 if _,err=env.WriteDB.ExecContext(r.Context(),"DELETE FROM music_album_release_review_sessions WHERE expires_at<=NOW()");err!=nil{http.Error(w,"could not prepare release review session",500);return}
 if trackID>0 {
  _,err=env.WriteDB.ExecContext(r.Context(),"INSERT INTO music_album_release_review_sessions (review_token,album_id,track_id,release_id,evidence_json,expires_at) VALUES (?,NULL,?,?,?,DATE_ADD(NOW(), INTERVAL 20 MINUTE))",token,trackID,id,string(evidence))
 } else {
  _,err=env.WriteDB.ExecContext(r.Context(),"INSERT INTO music_album_release_review_sessions (review_token,album_id,track_id,release_id,evidence_json,expires_at) VALUES (?,?,NULL,?,?,DATE_ADD(NOW(), INTERVAL 20 MINUTE))",token,albumID,id,string(evidence))
 }
 if err!=nil{http.Error(w,"could not store release review evidence",500);return}
 review.ReviewToken=token
 artistIDs := make([]string, 0)
 for _, credit := range review.ReleaseArtistCredits { artistIDs = append(artistIDs, credit.ID) }
 for _, track := range review.Tracks { for _, credit := range track.ReleaseArtistCredits { artistIDs = append(artistIDs, credit.ID) }; artistIDs = append(artistIDs, track.PrimaryArtistMusicBrainzID) }
 review.PreferredArtistNames, err = loadPreferredArtistNames(r.Context(), env.ReadOnlyDB, artistIDs)
 if err != nil { http.Error(w,"could not load preferred artist names for release review",500); return }
 writeJSON(w,http.StatusOK,review)
}

func validateAlbumReleaseReviewSnapshot(ctx context.Context, tx *sql.Tx, review AlbumReleaseReview) error {
 rows,err:=tx.QueryContext(ctx,"SELECT track_id,COALESCE(LOWER(HEX(file_hash)),'') FROM music_tracks WHERE album_id=? AND is_missing=0 ORDER BY track_id FOR UPDATE",review.AlbumID)
 if err!=nil{return fmt.Errorf("could not recheck the catalogue snapshot: %w",err)}
 defer func() { _ = rows.Close() }()
 expected:=make(map[int64]string,len(review.Tracks))
 for _,track:=range review.Tracks { if track.TrackID<=0 || track.FileHash=="" { return fmt.Errorf("release review is missing a stable file hash; review the release again") }; expected[track.TrackID]=strings.ToLower(track.FileHash) }
 seen:=0
 for rows.Next(){var id int64;var hash string;if err:=rows.Scan(&id,&hash);err!=nil{return fmt.Errorf("could not read the current catalogue snapshot: %w",err)};want,ok:=expected[id];if !ok||want!=strings.ToLower(hash){return fmt.Errorf("the album catalogue or a file changed after release review; review the release again")};seen++}
 if err:=rows.Err();err!=nil{return fmt.Errorf("could not finish checking the catalogue snapshot: %w",err)}
 if seen!=len(expected)||seen!=review.LocalTrackCount{return fmt.Errorf("the album track list changed after release review; review the release again")}
 return nil
}


func sameVerifiedTrackPathSet(left, right AlbumReleaseReview) bool {
	if len(left.Tracks)==0 || len(left.Tracks)!=len(right.Tracks) { return false }
	paths:=make(map[string]struct{},len(left.Tracks))
	for _, track:=range left.Tracks {
		path:=strings.TrimSpace(track.RelativePath)
		if path=="" { return false }
		paths[path]=struct{}{}
	}
	if len(paths)!=len(left.Tracks) { return false }
	for _, track:=range right.Tracks {
		if _,ok:=paths[strings.TrimSpace(track.RelativePath)];!ok { return false }
	}
	return true
}

func supersedePriorVerifiedLedgerEntries(ctx context.Context, tx *sql.Tx, current AlbumReleaseReview, releaseID string, sourceAlbumID int64) error {
	rows,err:=tx.QueryContext(ctx,`SELECT verification_id,release_id,evidence_json FROM music_verified_album_releases
		WHERE decision='verified' AND (release_id<>? OR source_album_id<>?) FOR UPDATE`,releaseID,sourceAlbumID)
	if err!=nil{return fmt.Errorf("load previous verified ledger entries: %w",err)}
	type priorEntry struct{id int64; releaseID,evidence string}
	var prior []priorEntry
	for rows.Next(){var item priorEntry;if err:=rows.Scan(&item.id,&item.releaseID,&item.evidence);err!=nil{_ = rows.Close();return err};prior=append(prior,item)}
	if err:=rows.Err();err!=nil{_ = rows.Close();return err}
	if err:=rows.Close();err!=nil{return err}
	for _,item:=range prior{
		var previous AlbumReleaseReview
		if err:=json.Unmarshal([]byte(item.evidence),&previous);err!=nil{continue}
		if !sameVerifiedTrackPathSet(previous,current){continue}
		if _,err:=tx.ExecContext(ctx,"UPDATE music_verified_album_releases SET decision='rejected' WHERE verification_id=?",item.id);err!=nil{return fmt.Errorf("supersede previous verified release %s: %w",item.releaseID,err)}
	}
	return nil
}

func rejectMatchingVerifiedLedgerEntries(ctx context.Context, tx *sql.Tx, current AlbumReleaseReview) error {
	rows,err:=tx.QueryContext(ctx,`SELECT verification_id,release_id,evidence_json FROM music_verified_album_releases
		WHERE decision='verified' FOR UPDATE`)
	if err!=nil{return fmt.Errorf("load verified ledger entries for rejection: %w",err)}
	type entry struct{id int64; releaseID,evidence string}
	var entries []entry
	for rows.Next(){var item entry;if err:=rows.Scan(&item.id,&item.releaseID,&item.evidence);err!=nil{_ = rows.Close();return err};entries=append(entries,item)}
	if err:=rows.Err();err!=nil{_ = rows.Close();return err}
	if err:=rows.Close();err!=nil{return err}
	for _,item:=range entries{
		if !strings.EqualFold(item.releaseID,current.ReleaseID){continue}
		var previous AlbumReleaseReview
		if err:=json.Unmarshal([]byte(item.evidence),&previous);err!=nil{continue}
		if !sameVerifiedTrackPathSet(previous,current){continue}
		if _,err:=tx.ExecContext(ctx,"UPDATE music_verified_album_releases SET decision='rejected' WHERE verification_id=?",item.id);err!=nil{return fmt.Errorf("reject matching durable verified release: %w",err)}
	}
	return nil
}


func (m *Manager) handleTrackReleaseVerification(w http.ResponseWriter,r *http.Request,env tenant.Environment,input albumReleaseReviewRequest) {
 if input.TrackID<=0 || input.AlbumID!=0 || !releaseIDPattern.MatchString(input.ReleaseID) || (input.Decision!="verified"&&input.Decision!="rejected") {http.Error(w,"trackId, a valid MusicBrainz release UUID, and decision 'verified' or 'rejected' are required",400);return}
 tx,err:=env.WriteDB.BeginTx(r.Context(),nil);if err!=nil{http.Error(w,"could not start single release verification transaction",500);return};defer func(){_=tx.Rollback()}()
 var review AlbumReleaseReview;var evidenceJSON string
 if len(input.ReviewToken)!=64 {http.Error(w,"a current server-issued release review token is required; review the single again",http.StatusConflict);return}
 err=tx.QueryRowContext(r.Context(),"SELECT evidence_json FROM music_album_release_review_sessions WHERE review_token=? AND track_id=? AND album_id IS NULL AND release_id=? AND expires_at>NOW() FOR UPDATE",input.ReviewToken,input.TrackID,input.ReleaseID).Scan(&evidenceJSON)
 if err!=nil{http.Error(w,"the single release review has expired or is no longer available; review it again",http.StatusConflict);return}
 if json.Unmarshal([]byte(evidenceJSON),&review)!=nil || review.CoverMode || review.TrackID!=input.TrackID || review.AlbumID!=0 || !strings.EqualFold(review.ReleaseID,input.ReleaseID) || !strings.EqualFold(strings.TrimSpace(strings.SplitN(review.ReleaseType," (",2)[0]),"Single") || (input.Decision=="verified" && !review.Eligible) || len(review.Tracks)!=1 {http.Error(w,"stored track review evidence is not a MusicBrainz Single or does not authorize this verification; review the release through its correct classification path",http.StatusConflict);return}
 if input.Decision=="verified" {
 for _,track:=range review.Tracks {
  if track.TrackID!=input.TrackID || track.FileHash=="" {http.Error(w,"single review is missing its stable file identity or SHA-256 snapshot",http.StatusConflict);return}
  target,pathErr:=tenant.ResolveWithinRoot(env.MusicRoot,track.RelativePath);if pathErr!=nil{http.Error(w,"the reviewed single path is no longer safe; review the track again",http.StatusConflict);return}
  info,statErr:=os.Lstat(target);if statErr!=nil||!info.Mode().IsRegular()||info.Mode()&os.ModeSymlink!=0{http.Error(w,"the reviewed single is missing or is no longer a regular file",http.StatusConflict);return}
  digest,hashErr:=hashFile(r.Context(),target);if hashErr!=nil||!strings.EqualFold(hex.EncodeToString(digest[:]),track.FileHash){http.Error(w,"the single file changed after review; review the release again",http.StatusConflict);return}
  var currentPath,currentHash string
  if err:=tx.QueryRowContext(r.Context(),"SELECT relative_path,COALESCE(LOWER(HEX(file_hash)),'') FROM music_tracks WHERE track_id=? AND is_missing=0 FOR UPDATE",input.TrackID).Scan(&currentPath,&currentHash);err!=nil||currentPath!=track.RelativePath||!strings.EqualFold(currentHash,track.FileHash){http.Error(w,"the catalogue track identity or file snapshot changed after review; review the single again",http.StatusConflict);return}
 }
 }
 if input.Decision=="verified" {
  if strings.TrimSpace(input.AlbumArtistIDs)!="" {
   ids:=strings.FieldsFunc(input.AlbumArtistIDs,func(r rune)bool{return r==';'||r==','})
   if len(ids)==0||len(ids)!=len(review.ReleaseArtistCredits)||len(ids)>100{http.Error(w,"manual artist IDs must provide exactly one UUID for each ordered MusicBrainz artist credit",400);return}
   seen:=map[string]struct{}{};for i,id:=range ids{id=strings.ToLower(strings.TrimSpace(id));if !releaseIDPattern.MatchString(id){http.Error(w,"every manual artist ID must be a valid MusicBrainz UUID",400);return};if _,ok:=seen[id];ok{http.Error(w,"manual artist IDs must be unique and retain MusicBrainz credit order",400);return};seen[id]=struct{}{};review.ReleaseArtistCredits[i].ID=id}
   review.AlbumArtistMusicBrainzID=strings.Join(ids,";");inheritVerifiedReleaseArtistIDs(&review)
  }
  digest,hashErr:=albumReleaseEvidenceHash(review);if hashErr!=nil{http.Error(w,"could not calculate verified single evidence hash",500);return};review.EvidenceHash=digest
 }
 if input.Decision=="verified" { if err:=supersedePriorVerifiedLedgerEntries(r.Context(),tx,review,input.ReleaseID,0);err!=nil{http.Error(w,"could not reconcile the earlier album-scoped single verification",500);return} }
 if input.Decision=="verified" { if err:=persistSingleCollectionIdentities(r.Context(),tx,review);err!=nil{http.Error(w,"could not persist the verified primary-artist Singles identity: "+err.Error(),http.StatusConflict);return} }
 evidence,err:=json.Marshal(review);if err!=nil{http.Error(w,"could not serialize single verification evidence",500);return}
 if input.Decision=="verified" { if _,err=tx.ExecContext(r.Context(),"UPDATE music_verified_album_releases SET decision='rejected' WHERE source_album_id=0 AND source_track_id=? AND decision='verified' AND release_id<>?",input.TrackID,input.ReleaseID);err!=nil{http.Error(w,"could not supersede previous single verification",500);return} } else { if err:=rejectMatchingVerifiedLedgerEntries(r.Context(),tx,review);err!=nil{http.Error(w,"could not reject the matching prior single verification",500);return} }
 primaryType:=strings.TrimSpace(strings.SplitN(review.ReleaseType," (",2)[0])
 _,err=tx.ExecContext(r.Context(),"INSERT INTO music_verified_album_releases (source_album_id,source_track_id,release_id,release_group_id,release_title,release_artist_credit,release_date,release_status,release_type,evidence_json,decision,provenance,metadata_version,verified_at) VALUES (0,?,?,?,?,?,?,?,?,?,?,'explicit_track_review',1,NOW()) ON DUPLICATE KEY UPDATE release_group_id=VALUES(release_group_id),release_title=VALUES(release_title),release_artist_credit=VALUES(release_artist_credit),release_date=VALUES(release_date),release_status=VALUES(release_status),release_type=VALUES(release_type),evidence_json=VALUES(evidence_json),decision=VALUES(decision),provenance=VALUES(provenance),verified_at=NOW()",input.TrackID,input.ReleaseID,review.ReleaseGroupID,review.ReleaseTitle,review.ReleaseArtistCredit,review.ReleaseDate,review.ReleaseStatus,primaryType,string(evidence),input.Decision)
 if err!=nil{http.Error(w,"could not persist durable single release decision",500);return}
 if _,err=tx.ExecContext(r.Context(),"DELETE FROM music_album_release_review_sessions WHERE review_token=?",input.ReviewToken);err!=nil{http.Error(w,"could not consume single review session",500);return}
 if err=tx.Commit();err!=nil{http.Error(w,"could not commit single release verification",500);return}
 response:=map[string]any{"ok":true};if input.Decision=="verified"{response["evidenceHash"]=review.EvidenceHash};writeJSON(w,200,response)
}

func (m *Manager) HandleAlbumReleaseVerification(w http.ResponseWriter,r *http.Request,env tenant.Environment){
 r.Body=http.MaxBytesReader(w,r.Body,4096);var input albumReleaseReviewRequest;decoder:=json.NewDecoder(r.Body);decoder.DisallowUnknownFields()
 if err:=decoder.Decode(&input);err!=nil||(input.AlbumID<=0&&input.TrackID<=0)||!releaseIDPattern.MatchString(input.ReleaseID)||(input.Decision!="verified"&&input.Decision!="rejected"){http.Error(w,"albumId or trackId, a valid MusicBrainz release UUID, and decision 'verified' or 'rejected' are required",400);return}; if input.TrackID>0 {m.handleTrackReleaseVerification(w,r,env,input);return}
 tx, txErr := env.WriteDB.BeginTx(r.Context(), nil)
 if txErr != nil { http.Error(w, "could not start release verification transaction", 500); return }
 defer func() { _ = tx.Rollback() }()
 var review AlbumReleaseReview
 if input.Decision=="verified" {
  if len(input.ReviewToken)!=64 { http.Error(w,"a current server-issued release review token is required; review the release again",http.StatusConflict); return }
  var evidenceJSON string
  err:=tx.QueryRowContext(r.Context(),"SELECT evidence_json FROM music_album_release_review_sessions WHERE review_token=? AND album_id=? AND release_id=? AND expires_at>NOW() FOR UPDATE",input.ReviewToken,input.AlbumID,input.ReleaseID).Scan(&evidenceJSON)
  if err!=nil { http.Error(w,"the release review has expired or is no longer available; review the release again",http.StatusConflict); return }
  if err=json.Unmarshal([]byte(evidenceJSON),&review);err!=nil { http.Error(w,"stored release review evidence is invalid; review the release again",http.StatusConflict); return }
  if review.AlbumID!=input.AlbumID || !strings.EqualFold(review.ReleaseID,input.ReleaseID) || !review.Eligible { http.Error(w,"stored release review evidence does not authorize this verification",http.StatusConflict); return }
  if strings.EqualFold(strings.TrimSpace(strings.SplitN(review.ReleaseType," (",2)[0]),"Single") {
   http.Error(w,"MusicBrainz Singles must be verified through the track-scoped Single review flow",http.StatusConflict)
   return
  }
  if strings.TrimSpace(input.AlbumArtistIDs) != "" {
   ids := strings.FieldsFunc(input.AlbumArtistIDs, func(r rune) bool { return r == ';' || r == ',' })
   if len(ids) == 0 || len(ids) != len(review.ReleaseArtistCredits) || len(ids) > 100 {
    http.Error(w,"manual album artist IDs must provide exactly one UUID for each MusicBrainz album artist credit",http.StatusBadRequest); return
   }
   seenArtistIDs := make(map[string]struct{},len(ids))
   for index, id := range ids {
    id = strings.ToLower(strings.TrimSpace(id))
    if !releaseIDPattern.MatchString(id) { http.Error(w,"every manual album artist ID must be a valid MusicBrainz UUID",http.StatusBadRequest); return }
    if _, exists := seenArtistIDs[id]; exists { http.Error(w,"manual album artist IDs must be unique and retain MusicBrainz credit order",http.StatusBadRequest); return }
    seenArtistIDs[id] = struct{}{}
    review.ReleaseArtistCredits[index].ID = id
   }
   review.AlbumArtistMusicBrainzID = strings.Join(ids,";")
   inheritVerifiedReleaseArtistIDs(&review)
  }
  // The catalogue snapshot alone is insufficient if a file changed after the
  // last scan. Re-hash every reviewed path on disk before accepting approval.
  for _, track := range review.Tracks {
   target, pathErr := tenant.ResolveWithinRoot(env.MusicRoot, track.RelativePath)
   if pathErr != nil {
    // Keep the user-facing response generic, but retain enough structured
    // context in server logs to identify whether the stored path or tenant
    // root violates the resolver contract. Never log the absolute host path.
    slog.Warn("MusicBrainz release verification rejected reviewed track path",
     "album_id", input.AlbumID,
     "track_id", track.TrackID,
     "relative_path_empty", strings.TrimSpace(track.RelativePath) == "",
     "relative_path_absolute", filepath.IsAbs(track.RelativePath),
     "music_root_absolute", filepath.IsAbs(env.MusicRoot),
     "resolver_error_category", tenant.PathResolutionCategory(pathErr),
    )
    http.Error(w,"a reviewed track path is no longer safe; scan and review the album again",http.StatusConflict)
    return
   }
   info, statErr := os.Lstat(target)
   if statErr != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 { http.Error(w,"a reviewed track is missing or is no longer a regular file; scan and review again",http.StatusConflict); return }
   digest, hashErr := hashFile(r.Context(), target)
   if hashErr != nil || !strings.EqualFold(hex.EncodeToString(digest[:]), track.FileHash) { http.Error(w,"a reviewed audio file changed after review; run a catalogue scan and review the release again",http.StatusConflict); return }
  }
  if err=validateAlbumReleaseReviewSnapshot(r.Context(),tx,review);err!=nil { http.Error(w,err.Error(),http.StatusConflict); return }
 } else { review=AlbumReleaseReview{AlbumID:input.AlbumID,ReleaseID:input.ReleaseID} }
 if input.Decision=="verified" {
  digest, hashErr := albumReleaseEvidenceHash(review)
  if hashErr != nil { http.Error(w,"could not calculate verified release evidence hash",500); return }
  review.EvidenceHash = digest
 }
 evidence, marshalErr := json.Marshal(review)
 if marshalErr != nil { http.Error(w,"could not serialize verified release evidence",500); return }
 _,execErr:=tx.ExecContext(r.Context(),"INSERT INTO music_album_release_verifications (album_id,release_id,decision,release_title,release_artist_credit,release_date,release_track_count,matched_track_count,evidence_json,reviewed_at) VALUES (?,?,?,?,?,?,?,?,?,NOW()) ON DUPLICATE KEY UPDATE decision=VALUES(decision),release_title=VALUES(release_title),release_artist_credit=VALUES(release_artist_credit),release_date=VALUES(release_date),release_track_count=VALUES(release_track_count),matched_track_count=VALUES(matched_track_count),evidence_json=VALUES(evidence_json),reviewed_at=NOW()",input.AlbumID,input.ReleaseID,input.Decision,review.ReleaseTitle,review.ReleaseArtistCredit,review.ReleaseDate,review.ReleaseTrackCount,review.MatchedTrackCount,string(evidence))
 if execErr!=nil{http.Error(w,"could not save tenant release verification decision",500);return}
 if input.Decision == "verified" {
  if _, err := tx.ExecContext(r.Context(), "UPDATE music_album_release_verifications SET decision='rejected' WHERE album_id=? AND decision='verified' AND release_id<>?", input.AlbumID, input.ReleaseID); err != nil {
   http.Error(w, "could not supersede the previous verified release decision", 500); return
  }
  if _, err := tx.ExecContext(r.Context(), "UPDATE music_verified_album_releases SET decision='rejected' WHERE CAST(JSON_UNQUOTE(JSON_EXTRACT(evidence_json,'$.albumId')) AS UNSIGNED)=? AND release_id<>?", input.AlbumID, input.ReleaseID); err != nil {
   http.Error(w, "could not supersede the previous durable release decision", 500); return
  }
  if err := supersedePriorVerifiedLedgerEntries(r.Context(), tx, review, input.ReleaseID, input.AlbumID); err != nil {
   http.Error(w, "could not reconcile prior verified release evidence", 500); return
  }
  primaryType := strings.TrimSpace(strings.SplitN(review.ReleaseType, " (", 2)[0])
  // Persist the complete, explicitly approved evidence independently of the
  // rebuildable catalogue album row. This ledger intentionally survives a
  // full reindex and is the source for later catalogue reconciliation.
  if _, err := tx.ExecContext(r.Context(), `INSERT INTO music_verified_album_releases
   (source_album_id,release_id,release_group_id,release_title,release_artist_credit,release_date,release_status,release_type,evidence_json,provenance,metadata_version,verified_at)
   VALUES (?,?,?,?,?,?,?,?,?,'explicit_review',1,NOW())
   ON DUPLICATE KEY UPDATE release_group_id=VALUES(release_group_id),release_title=VALUES(release_title),
    release_artist_credit=VALUES(release_artist_credit),release_date=VALUES(release_date),
    release_status=VALUES(release_status),release_type=VALUES(release_type),
    evidence_json=VALUES(evidence_json),decision='verified',provenance='explicit_review',metadata_version=1,verified_at=NOW()`,
   input.AlbumID,input.ReleaseID,review.ReleaseGroupID,review.ReleaseTitle,review.ReleaseArtistCredit,
   review.ReleaseDate,review.ReleaseStatus,primaryType,string(evidence)); err != nil {
   http.Error(w, "could not persist durable verified release evidence", 500); return
  }
  if _, err := tx.ExecContext(r.Context(), "UPDATE music_albums SET musicbrainz_release_id=?, musicbrainz_release_group_id=?, release_type=?, catalogue_identity_hash=UNHEX(SHA2(CONCAT('catalogue-album:', album_id), 256)) WHERE album_id=?", input.ReleaseID, nullableString(review.ReleaseGroupID), primaryType, input.AlbumID); err != nil {
   http.Error(w, "could not persist the verified release identity in the catalogue", 500); return
  }
 } else {
  rejectedEvidence := AlbumReleaseReview{AlbumID:input.AlbumID,ReleaseID:input.ReleaseID}
  if len(input.ReviewToken)==64 {
   var evidenceJSON string
   if err := tx.QueryRowContext(r.Context(),"SELECT evidence_json FROM music_album_release_review_sessions WHERE review_token=? AND album_id=? AND release_id=? AND expires_at>NOW() FOR UPDATE",input.ReviewToken,input.AlbumID,input.ReleaseID).Scan(&evidenceJSON); err == nil {
    if json.Unmarshal([]byte(evidenceJSON),&rejectedEvidence)==nil && rejectedEvidence.AlbumID==input.AlbumID && strings.EqualFold(rejectedEvidence.ReleaseID,input.ReleaseID) {
     if err := rejectMatchingVerifiedLedgerEntries(r.Context(),tx,rejectedEvidence); err != nil { http.Error(w,"could not update the durable verification decision",500); return }
    }
   }
  }
  if len(rejectedEvidence.Tracks)==0 {
   if _, err := tx.ExecContext(r.Context(), "UPDATE music_verified_album_releases SET decision='rejected' WHERE release_id=? AND CAST(JSON_UNQUOTE(JSON_EXTRACT(evidence_json,'$.albumId')) AS UNSIGNED)=?", input.ReleaseID, input.AlbumID); err != nil {
    http.Error(w, "could not update the durable verification decision", 500); return
   }
  }
  // Recompute from any remaining verified decision; rejecting one candidate
  // must not erase a different verified release decision for the same album.
  if _, err := tx.ExecContext(r.Context(), `UPDATE music_albums SET release_type=COALESCE((
   SELECT CASE
    WHEN LOWER(JSON_UNQUOTE(JSON_EXTRACT(evidence_json, '$.releaseType'))) LIKE 'single%' THEN 'Single'
    WHEN LOWER(JSON_UNQUOTE(JSON_EXTRACT(evidence_json, '$.releaseType'))) LIKE 'ep%' THEN 'EP'
    WHEN LOWER(JSON_UNQUOTE(JSON_EXTRACT(evidence_json, '$.releaseType'))) LIKE 'album%' THEN 'Album'
    ELSE ''
   END
   FROM music_album_release_verifications v
   WHERE v.album_id=music_albums.album_id AND v.decision='verified'
     AND v.evidence_json IS NOT NULL AND JSON_VALID(v.evidence_json)
     AND (SELECT COUNT(DISTINCT v2.release_id) FROM music_album_release_verifications v2
          WHERE v2.album_id=v.album_id AND v2.decision='verified')=1
     AND (SELECT COUNT(DISTINCT JSON_UNQUOTE(JSON_EXTRACT(v2.evidence_json, '$.releaseType')))
          FROM music_album_release_verifications v2
          WHERE v2.album_id=v.album_id AND v2.decision='verified'
            AND v2.evidence_json IS NOT NULL AND JSON_VALID(v2.evidence_json))=1
   ORDER BY v.reviewed_at DESC LIMIT 1
  ), '') WHERE album_id=?`, input.AlbumID); err != nil {
   http.Error(w, "could not refresh the catalogue release classification", 500); return
  }
 }
 if len(input.ReviewToken)==64 {
  if _,err:=tx.ExecContext(r.Context(),"DELETE FROM music_album_release_review_sessions WHERE review_token=?",input.ReviewToken);err!=nil { http.Error(w,"could not consume release review session",500); return }
 }
 if err := tx.Commit(); err != nil {
  http.Error(w, "could not commit tenant release verification decision", 500); return
 }
 response := map[string]any{"ok":true}
 if input.Decision=="verified" { response["evidenceHash"] = review.EvidenceHash }
 writeJSON(w,http.StatusOK,response)
}
