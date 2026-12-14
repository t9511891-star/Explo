package metadatarepair

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"explo/src/discovery"
	"explo/src/models"
	"explo/src/util"
	"explo/src/web/backend/tenant"
)

var (
	ErrNotFound = errors.New("metadata repair proposal not found")
	ErrConflict = errors.New("track changed after the proposal was created")
	ErrState    = errors.New("metadata repair proposal is not in the required state")
)

type Service struct {
	MusicRoot string
	DataRoot  string
	FFmpeg    string
	FFprobe   string
}

type Change struct {
	Field   string `json:"field"`
	Current string `json:"current"`
	Proposed string `json:"proposed"`
}

type Proposal struct {
	ID          string            `json:"id"`
	Path        string            `json:"path"`
	Current     map[string]string `json:"current"`
	Proposed    map[string]string `json:"proposed"`
	Changes     []Change          `json:"changes"`
	Status      string            `json:"status"`
	CreatedAt   string            `json:"created_at"`
	OriginalSHA string            `json:"_original_sha256"`
	AppliedSHA  string            `json:"_applied_sha256"`
	OriginalMode uint32           `json:"_original_mode"`
	BackupPath  string            `json:"_backup_path,omitempty"`
	ArtworkPath string            `json:"_artwork_path,omitempty"`
	ArtworkSHA  string            `json:"_artwork_sha256,omitempty"`
	ArtworkMode string            `json:"_artwork_mode,omitempty"`
	ArtworkTargetPath string      `json:"_artwork_target_path,omitempty"`
	ArtworkOriginalSHA string     `json:"_artwork_original_sha256,omitempty"`
	ArtworkAppliedSHA string      `json:"_artwork_applied_sha256,omitempty"`
	ArtworkHadOriginal bool       `json:"_artwork_had_original,omitempty"`
	ArtworkOriginalMode uint32    `json:"_artwork_original_mode,omitempty"`
}

type probeResult struct {
	Format struct {
		Tags map[string]string `json:"tags"`
		Duration string `json:"duration"`
	} `json:"format"`
}

var operationLocks sync.Map

func (s Service) lockOperations() func() {
	value, _ := operationLocks.LoadOrStore(filepath.Clean(s.DataRoot), &sync.Mutex{})
	lock := value.(*sync.Mutex)
	lock.Lock()
	return lock.Unlock
}

var allowedFields = map[string]string{
	"title": "title", "original_title": "originaltitle", "title_romanized": "titleromanized", "title_translated": "titletranslated", "title_alternative": "titlealternative", "original_artist": "originalartist", "artist_romanized": "artistromanized", "artist_translated": "artisttranslated", "artist_alternative": "artistalternative", "language": "language", "artist": "artist", "album": "album",
	"album_artist": "album_artist", "artist_sort": "artist-sort",
	"date": "date", "original_date": "originaldate", "original_year": "originalyear",
	"genre": "genre", "track": "track", "track_total": "tracktotal",
	"disc": "disc", "disc_total": "disctotal", "media": "media",
	"release_type": "releasetype", "release_status": "releasestatus",
	"musicbrainz_track_id": "musicbrainz_track_id",
	"musicbrainz_album_id": "musicbrainz_album_id",
	"musicbrainz_artist_id": "musicbrainz_artist_id",
	"musicbrainz_album_artist_id": "musicbrainz_album_artist_id",
	"musicbrainz_release_group_id": "musicbrainz_release_group_id",
	"musicbrainz_release_track_id": "musicbrainz_release_track_id",
	"composer": "composer", "comment": "comment",
}

func metadataTag(field, extension string) string {
	ext := strings.ToLower(strings.TrimPrefix(extension, "."))
	overrides := map[string]string{}
	switch ext {
	case "mp3":
		overrides = map[string]string{
			"media":"TMED", "release_type":"MusicBrainz Album Type", "release_status":"MusicBrainz Album Status",
			"musicbrainz_track_id":"MusicBrainz Track Id", "musicbrainz_album_id":"MusicBrainz Album Id",
			"musicbrainz_artist_id":"MusicBrainz Artist Id", "musicbrainz_album_artist_id":"MusicBrainz Album Artist Id",
			"musicbrainz_release_group_id":"MusicBrainz Release Group Id", "musicbrainz_release_track_id":"MusicBrainz Release Track Id",
			"track_total":"Tracktotal", "disc_total":"Disctotal",
			"original_title":"ORIGINALTITLE", "title_romanized":"TITLEROMANIZED", "title_translated":"TITLETRANSLATED", "title_alternative":"TITLEALTERNATIVE", "original_artist":"ORIGINALARTIST", "artist_romanized":"ARTISTROMANIZED", "artist_translated":"ARTISTTRANSLATED", "artist_alternative":"ARTISTALTERNATIVE",
		}
	case "flac", "opus":
		overrides = map[string]string{
			"album_artist":"albumartist", "artist_sort":"artistsort", "media":"Media",
			"release_type":"ReleaseType", "release_status":"ReleaseStatus",
			"musicbrainz_track_id":"MusicBrainz_TrackId", "musicbrainz_album_id":"MusicBrainz_AlbumId",
			"musicbrainz_artist_id":"MusicBrainz_ArtistId", "musicbrainz_album_artist_id":"MusicBrainz_AlbumArtistId",
			"musicbrainz_release_group_id":"MusicBrainz_ReleaseGroupId", "musicbrainz_release_track_id":"MusicBrainz_ReleaseTrackId",
			"track_total":"Tracktotal", "disc_total":"Disctotal",
			"original_title":"ORIGINALTITLE", "title_romanized":"TITLE_ROMANIZED", "title_translated":"TITLE_TRANSLATED", "title_alternative":"TITLE_ALTERNATIVE", "original_artist":"ORIGINALARTIST", "artist_romanized":"ARTIST_ROMANIZED", "artist_translated":"ARTIST_TRANSLATED", "artist_alternative":"ARTIST_ALTERNATIVE",
		}
	case "ape", "wv", "mpc":
		overrides = map[string]string{
			"album_artist":"albumartist", "artist_sort":"artistsort", "media":"Media",
			"release_type":"MusicBrainz_AlbumType", "release_status":"MusicBrainz_AlbumStatus",
			"musicbrainz_track_id":"MusicBrainz_TrackId", "musicbrainz_album_id":"MusicBrainz_AlbumId",
			"musicbrainz_artist_id":"MusicBrainz_ArtistId", "musicbrainz_album_artist_id":"MusicBrainz_AlbumArtistId",
			"musicbrainz_release_group_id":"MusicBrainz_ReleaseGroupId", "musicbrainz_release_track_id":"MusicBrainz_ReleaseTrackId",
			"track_total":"Tracktotal", "disc_total":"Disctotal",
			"original_title":"ORIGINALTITLE", "title_romanized":"TITLE_ROMANIZED", "title_translated":"TITLE_TRANSLATED", "title_alternative":"TITLE_ALTERNATIVE", "original_artist":"ORIGINALARTIST", "artist_romanized":"ARTIST_ROMANIZED", "artist_translated":"ARTIST_TRANSLATED", "artist_alternative":"ARTIST_ALTERNATIVE",
		}
	}
	if tag, ok := overrides[field]; ok { return tag }
	return allowedFields[field]
}

func metadataTagAliases(field string) []string {
	switch field {
	case "original_title": return []string{"originaltitle", "original_title"}
	case "title_alternative": return []string{"titlealternative", "title_alternative"}
	case "original_artist": return []string{"originalartist", "original_artist"}
	case "artist_romanized": return []string{"artistromanized", "artist_romanized"}
	case "artist_translated": return []string{"artisttranslated", "artist_translated"}
	case "artist_alternative": return []string{"artistalternative", "artist_alternative"}
	case "title_romanized": return []string{"titleromanized", "title_romanized"}
	case "title_translated": return []string{"titletranslated", "title_translated"}
	case "album_artist": return []string{"album_artist", "albumartist"}
	case "artist_sort": return []string{"artist-sort", "artistsort"}
	case "original_date": return []string{"originaldate", "original_date"}
	case "original_year": return []string{"originalyear", "original_year"}
	case "track_total": return []string{"tracktotal", "track_total"}
	case "disc_total": return []string{"disctotal", "disc_total"}
	case "media": return []string{"tmed", "media"}
	case "release_type": return []string{"musicbrainz album type", "releasetype", "musicbrainz_albumtype"}
	case "release_status": return []string{"musicbrainz album status", "releasestatus", "musicbrainz_albumstatus"}
	case "musicbrainz_track_id": return []string{"musicbrainz track id", "musicbrainz_trackid"}
	case "musicbrainz_album_id": return []string{"musicbrainz album id", "musicbrainz_albumid"}
	case "musicbrainz_artist_id": return []string{"musicbrainz artist id", "musicbrainz_artistid"}
	case "musicbrainz_album_artist_id": return []string{"musicbrainz album artist id", "musicbrainz_albumartistid"}
	case "musicbrainz_release_group_id": return []string{"musicbrainz release group id", "musicbrainz_releasegroupid"}
	case "musicbrainz_release_track_id": return []string{"musicbrainz release track id", "musicbrainz_releasetrackid"}
	default: return []string{allowedFields[field]}
	}
}

func (s Service) validateRoots() error {
	if !filepath.IsAbs(s.MusicRoot) || !filepath.IsAbs(s.DataRoot) {
		return errors.New("tenant music and data roots must be absolute paths")
	}
	for _, root := range []string{s.MusicRoot, s.DataRoot} {
		resolved, err := filepath.EvalSymlinks(root)
		if err != nil {
			return fmt.Errorf("resolve tenant root: %w", err)
		}
		absolute, err := filepath.Abs(root)
		if err != nil || resolved != absolute {
			return errors.New("tenant roots must be canonical directories")
		}
		info, err := os.Stat(absolute)
		if err != nil || !info.IsDir() {
			return errors.New("tenant root is not a directory")
		}
	}
	return nil
}

func (s Service) ensurePrivateDir(relative string) (string, error) {
	if err := s.validateRoots(); err != nil { return "", err }
	dir, err := tenant.ResolveWithinRoot(s.DataRoot, relative)
	if err != nil { return "", err }
	if err := os.MkdirAll(dir, 0700); err != nil { return "", err }
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil { return "", err }
	absolute, err := filepath.Abs(dir)
	if err != nil || resolved != absolute { return "", errors.New("repair storage directory must not contain symlinks") }
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 { return "", errors.New("repair storage path is not a private directory") }
	if err := os.Chmod(dir, 0700); err != nil { return "", err }
	return dir, nil
}

func (s Service) proposalDir() string { return filepath.Join(s.DataRoot, "metadata-repairs", "proposals") }
func (s Service) backupDir() string   { return filepath.Join(s.DataRoot, "metadata-repairs", "backups") }

func (s Service) CreateProposal(ctx context.Context, relativePath string, proposed map[string]string) (Proposal, error) {
	if err := s.validateRoots(); err != nil { return Proposal{}, err }
	if len(proposed) == 0 { return Proposal{}, errors.New("at least one metadata field is required") }
	if len(proposed) > len(allowedFields) { return Proposal{}, errors.New("too many metadata fields") }

	cleaned := make(map[string]string, len(proposed))
	for field, value := range proposed {
		field = strings.ToLower(strings.TrimSpace(field))
		if _, ok := allowedFields[field]; !ok { return Proposal{}, fmt.Errorf("unsupported metadata field: %s", field) }
		if strings.ContainsRune(value, 0) || len(value) > 4096 { return Proposal{}, fmt.Errorf("invalid value for metadata field %s", field) }
		cleaned[field] = strings.TrimSpace(value)
	}
	target, err := tenant.ResolveWithinRoot(s.MusicRoot, relativePath)
	if err != nil { return Proposal{}, fmt.Errorf("invalid track path: %w", err) }
	info, err := os.Lstat(target)
	if err != nil { return Proposal{}, fmt.Errorf("inspect track: %w", err) }
	if !info.Mode().IsRegular() { return Proposal{}, errors.New("track must be a regular file, not a symlink or special file") }
	hash, err := fileSHA256(target)
	if err != nil { return Proposal{}, err }
	current, err := s.readTags(ctx, target)
	if err != nil { return Proposal{}, err }
	afterProbeHash, err := fileSHA256(target)
	if err != nil { return Proposal{}, err }
	if afterProbeHash != hash { return Proposal{}, ErrConflict }

	id, err := newID()
	if err != nil { return Proposal{}, err }
	changes := make([]Change, 0, len(cleaned))
	for field, value := range cleaned {
		old := current[field]
		if old != value { changes = append(changes, Change{Field: field, Current: old, Proposed: value}) }
	}
	if len(changes) == 0 { return Proposal{}, errors.New("the proposed metadata does not change the existing tags") }
	sort.Slice(changes, func(i, j int) bool { return changes[i].Field < changes[j].Field })

	proposal := Proposal{
		ID: id, Path: filepath.Clean(relativePath), Current: current, Proposed: cleaned,
		Changes: changes, Status: "pending", CreatedAt: nowUTC(),
		OriginalSHA: hash, OriginalMode: uint32(info.Mode().Perm()),
	}
	if _, err := s.ensurePrivateDir(filepath.Join("metadata-repairs", "proposals")); err != nil { return Proposal{}, err }
	if err := s.saveProposal(proposal); err != nil { return Proposal{}, err }
	return proposal, nil
}

// CreateArtworkProposal prepares a review-first artwork replacement. The image
// must already have been uploaded into this tenant's private cache/covers folder.
func (s Service) CreateArtworkProposal(ctx context.Context, relativePath, artworkPath string) (Proposal, error) {
	if err := s.validateRoots(); err != nil { return Proposal{}, err }
	target, err := s.safeTarget(relativePath)
	if err != nil { return Proposal{}, err }
	cover, err := s.safeArtwork(artworkPath)
	if err != nil { return Proposal{}, err }
	coverHash, err := fileSHA256(cover)
	if err != nil { return Proposal{}, err }
	info, err := os.Lstat(target)
	if err != nil { return Proposal{}, err }
	originalHash, err := fileSHA256(target)
	if err != nil { return Proposal{}, err }
	current, err := s.readTags(ctx, target)
	if err != nil { return Proposal{}, err }
	if afterReadHash, hashErr := fileSHA256(target); hashErr != nil || afterReadHash != originalHash { return Proposal{}, ErrConflict }
	id, err := newID()
	if err != nil { return Proposal{}, err }
	artworkMode := "embedded"
	artworkTarget := ""
	artworkOriginalHash := ""
	artworkHadOriginal := false
	artworkOriginalMode := uint32(0)
	changeDescription := "embedded cover image"
	if !supportsEmbeddedArtwork(filepath.Ext(target)) {
		artworkMode = "folder"
		changeDescription = "folder cover image shared by tracks in this directory"
		artworkTarget, err = s.folderArtworkTarget(target)
		if err != nil { return Proposal{}, err }
		if coverInfo, statErr := os.Lstat(artworkTarget); statErr == nil {
			if !coverInfo.Mode().IsRegular() || coverInfo.Mode()&os.ModeSymlink != 0 { return Proposal{}, errors.New("existing folder artwork is not a regular file") }
			artworkHadOriginal = true
			artworkOriginalMode = uint32(coverInfo.Mode().Perm())
			artworkOriginalHash, err = fileSHA256(artworkTarget)
			if err != nil { return Proposal{}, err }
		} else if !os.IsNotExist(statErr) { return Proposal{}, statErr }
	}
	proposal := Proposal{
		ID:id, Path:filepath.Clean(relativePath), Current:current, Proposed:map[string]string{},
		Changes:[]Change{{Field:"artwork", Current:"existing artwork", Proposed:changeDescription}},
		Status:"pending", CreatedAt:nowUTC(), OriginalSHA:originalHash,
		OriginalMode:uint32(info.Mode().Perm()), ArtworkPath:cover, ArtworkSHA:coverHash,
		ArtworkMode:artworkMode, ArtworkTargetPath:artworkTarget, ArtworkOriginalSHA:artworkOriginalHash,
		ArtworkHadOriginal:artworkHadOriginal, ArtworkOriginalMode:artworkOriginalMode,
	}
	if _, err := s.ensurePrivateDir(filepath.Join("metadata-repairs","proposals")); err != nil { return Proposal{}, err }
	if err := s.saveProposal(proposal); err != nil { return Proposal{}, err }
	return proposal,nil
}

// CreateArtworkURLProposal downloads artwork only from the Cover Art Archive
// and its archive.org image host, validates it, and creates the same rollback-safe
// proposal used for user-uploaded covers.
func (s Service) CreateArtworkURLProposal(ctx context.Context, relativePath, artworkURL string) (Proposal, error) {
	if _, err := s.safeTarget(relativePath); err != nil { return Proposal{}, err }
	parsed, err := url.Parse(strings.TrimSpace(artworkURL))
	if err != nil || parsed.Scheme != "https" || !allowedArtworkHost(parsed.Hostname()) || parsed.User != nil || parsed.Port() != "" {
		return Proposal{}, errors.New("artwork URL must be a secure Cover Art Archive image URL")
	}
	client := &http.Client{Timeout:20*time.Second, CheckRedirect:func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 || req.URL.Scheme != "https" || !allowedArtworkHost(req.URL.Hostname()) || req.URL.User != nil || req.URL.Port() != "" {
			return errors.New("artwork redirect is not allowed")
		}
		return nil
	}}
	req, err := http.NewRequestWithContext(ctx,http.MethodGet,parsed.String(),nil)
	if err != nil { return Proposal{}, err }
	req.Header.Set("User-Agent","Explo metadata artwork repair")
	response, err := client.Do(req)
	if err != nil { return Proposal{}, fmt.Errorf("download Cover Art Archive image: %w",err) }
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK { return Proposal{}, fmt.Errorf("Cover Art Archive returned HTTP %d",response.StatusCode) }
	contentType, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	ext := ""
	switch contentType { case "image/jpeg": ext=".jpg"; case "image/png": ext=".png"; case "image/webp": ext=".webp"; default: return Proposal{}, errors.New("Cover Art Archive returned an unsupported image type") }
	data, err := io.ReadAll(io.LimitReader(response.Body,(10<<20)+1))
	if err != nil || len(data)==0 || len(data)>10<<20 { return Proposal{}, errors.New("Cover Art Archive image is empty or exceeds 10 MiB") }
	dir, err := s.ensurePrivateDir(filepath.Join("cache","covers"))
	if err != nil { return Proposal{}, err }
	id, err := newID()
	if err != nil { return Proposal{}, err }
	path := filepath.Join(dir,"repair-"+id+ext)
	file, err := os.OpenFile(path,os.O_WRONLY|os.O_CREATE|os.O_EXCL,0600)
	if err != nil { return Proposal{}, err }
	_, writeErr := file.Write(data)
	if writeErr == nil { writeErr = file.Sync() }
	closeErr := file.Close()
	if writeErr != nil { _=os.Remove(path); return Proposal{}, writeErr }
	if closeErr != nil { _=os.Remove(path); return Proposal{}, closeErr }
	proposal, err := s.CreateArtworkProposal(ctx,relativePath,path)
	if err != nil { _=os.Remove(path); return Proposal{}, err }
	return proposal,nil
}

func allowedArtworkHost(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "coverartarchive.org" || strings.HasSuffix(host,".coverartarchive.org") || strings.HasSuffix(host,".archive.org") {
		ips, err := net.LookupIP(host)
		if err != nil || len(ips)==0 { return false }
		for _, ip := range ips { if ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() { return false } }
		return true
	}
	return false
}

// SuggestArtwork performs a read-only MusicBrainz/Cover Art Archive lookup for
// an existing library file; it never runs the enrichment/tag-writing pipeline.
func (s Service) SuggestArtwork(ctx context.Context, relativePath string) (discovery.MusicBrainzPreview, error) {
	target, err := s.safeTarget(relativePath)
	if err != nil { return discovery.MusicBrainzPreview{}, err }
	current, err := s.readTags(ctx,target)
	if err != nil { return discovery.MusicBrainzPreview{}, err }
	duration := 0
	probe := exec.CommandContext(ctx,s.ffprobePath(),"-v","error","-show_entries","format=duration","-of","default=noprint_wrappers=1:nokey=1",target)
	if output, probeErr := probe.Output(); probeErr == nil {
		if seconds, parseErr := strconv.ParseFloat(strings.TrimSpace(string(output)),64); parseErr == nil && seconds > 0 { duration = int(seconds*1000) }
	}
	return discovery.LookupMusicBrainzPreview(ctx,util.NewHttp(util.HttpClientConfig{Timeout:20}),current["title"],current["artist"],current["album"],duration)
}

func supportsEmbeddedArtwork(extension string) bool {
	switch strings.ToLower(extension) {
	case ".mp3", ".flac", ".m4a", ".m4b", ".mp4":
		return true
	default:
		return false
	}
}

func (s Service) folderArtworkTarget(trackTarget string) (string,error) {
	root, err := filepath.Abs(s.MusicRoot)
	if err != nil { return "", err }
	dir := filepath.Dir(trackTarget)
	rel, err := filepath.Rel(root,dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel,".."+string(filepath.Separator)) { return "", errors.New("folder artwork directory is outside the tenant music root") }
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil || resolved != dir { return "", errors.New("folder artwork directory must be canonical and must not be a symlink") }
	names := []string{"cover.jpg","cover.jpeg","folder.jpg","folder.jpeg","front.jpg","front.jpeg","album.jpg","album.jpeg"}
	for _, name := range names {
		candidate := filepath.Join(dir,name)
		info, statErr := os.Lstat(candidate)
		if os.IsNotExist(statErr) { continue }
		if statErr != nil { return "", statErr }
		if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 { return "", errors.New("existing folder artwork is not a regular file") }
		return candidate,nil
	}
	return filepath.Join(dir,"cover.jpg"),nil
}

func (s Service) safeFolderArtworkTarget(relativeTrackPath, candidate string) (string,error) {
	track, err := s.safeTarget(relativeTrackPath)
	if err != nil { return "", err }
	expected, err := s.folderArtworkTarget(track)
	if err != nil { return "", err }
	cleanCandidate, err := filepath.Abs(filepath.Clean(candidate))
	if err != nil || cleanCandidate != expected { return "", errors.New("folder artwork target changed after the proposal was created") }
	return expected,nil
}

func (s Service) safeArtwork(candidate string) (string,error) {
	if !filepath.IsAbs(candidate) { return "", errors.New("artwork path must be an absolute private-cache path") }
	root, err := filepath.Abs(s.DataRoot)
	if err != nil { return "", err }
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil || resolvedRoot != root { return "", errors.New("tenant data root must be canonical") }
	dir := filepath.Join(root,"cache","covers")
	resolvedDir, err := filepath.EvalSymlinks(dir)
	if err != nil || resolvedDir != dir { return "", errors.New("private artwork directory must not contain symlinks") }
	path, err := filepath.Abs(filepath.Clean(candidate))
	if err != nil { return "", err }
	rel, err := filepath.Rel(dir,path)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel,".."+string(filepath.Separator)) { return "", errors.New("artwork must be uploaded to the tenant's private cover cache") }
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() == 0 || info.Size() > 10<<20 { return "", errors.New("uploaded artwork is unavailable, oversized or unsafe") }
	probeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	probe := exec.CommandContext(probeCtx,s.ffprobePath(),"-v","error","-select_streams","v:0","-show_entries","stream=width,height","-of","json",path)
	output, err := probe.Output()
	if err != nil { return "", errors.New("uploaded artwork is not a readable image") }
	var dimensions struct { Streams []struct { Width int `json:"width"`; Height int `json:"height"` } `json:"streams"` }
	if err := json.Unmarshal(output,&dimensions); err != nil || len(dimensions.Streams)==0 || dimensions.Streams[0].Width<1 || dimensions.Streams[0].Height<1 || dimensions.Streams[0].Width>12000 || dimensions.Streams[0].Height>12000 { return "", errors.New("uploaded artwork has invalid image dimensions") }
	return path,nil
}

// SuggestProposal binds provider enrichment to the exact file version that was
// inspected. A file changed during enrichment never receives a stale proposal.
func (s Service) SuggestProposal(ctx context.Context, relativePath string) (Proposal, error) {
	target, err := s.safeTarget(relativePath)
	if err != nil { return Proposal{}, err }
	beforeHash, err := fileSHA256(target)
	if err != nil { return Proposal{}, err }
	suggested, err := s.SuggestMetadata(ctx, relativePath)
	if err != nil { return Proposal{}, err }
	afterHash, err := fileSHA256(target)
	if err != nil { return Proposal{}, err }
	if afterHash != beforeHash { return Proposal{}, ErrConflict }
	proposal, err := s.CreateProposal(ctx, relativePath, suggested)
	if err != nil { return Proposal{}, err }
	if proposal.OriginalSHA != afterHash {
		if dir, dirErr := s.ensurePrivateDir(filepath.Join("metadata-repairs", "proposals")); dirErr == nil {
			_ = os.Remove(filepath.Join(dir, proposal.ID+".json"))
		}
		return Proposal{}, ErrConflict
	}
	return proposal, nil
}

// SuggestMetadata runs the existing MusicBrainz enrichment pipeline against an
// already-owned track and returns candidate tags. It never writes to the file.
func (s Service) SuggestMetadata(ctx context.Context, relativePath string) (map[string]string, error) {
	if err := s.validateRoots(); err != nil { return nil, err }
	target, err := tenant.ResolveWithinRoot(s.MusicRoot, relativePath)
	if err != nil { return nil, fmt.Errorf("invalid track path: %w", err) }
	info, err := os.Lstat(target)
	if err != nil { return nil, err }
	if !info.Mode().IsRegular() { return nil, errors.New("track must be a regular file, not a symlink or special file") }
	current, err := s.readTags(ctx, target)
	if err != nil { return nil, err }
	track := &models.Track{
		Title: current["title"], CleanTitle: current["title"],
		Artist: current["artist"], MainArtist: current["artist"],
		Album: current["album"], AlbumArtist: current["album_artist"],
		ArtistSort: current["artist_sort"], OriginalDate: current["date"],
		Genres: current["genre"],
		TrackNumber: parseLeadingInt(current["track"]), TrackTotal: parseTrailingInt(current["track"]),
		DiscNumber: parseLeadingInt(current["disc"]), DiscTotal: parseTrailingInt(current["disc"]),
		
		
		
		
		
		ReleaseType: current["release_type"], ReleaseStatus: current["release_status"],
		Media: current["media"],
	}
	if year := strings.TrimSpace(current["original_year"]); year != "" {
		track.OriginalYear, _ = strconv.Atoi(year)
	} else if len(track.OriginalDate) >= 4 {
		track.OriginalYear, _ = strconv.Atoi(track.OriginalDate[:4])
	}
	probe := exec.CommandContext(ctx, s.ffprobePath(), "-v", "error", "-show_entries", "format=duration", "-of", "default=noprint_wrappers=1:nokey=1", target)
	if duration, probeErr := probe.Output(); probeErr == nil {
		if seconds, parseErr := strconv.ParseFloat(strings.TrimSpace(string(duration)), 64); parseErr == nil && seconds > 0 {
			track.Duration = int(seconds * 1000)
		}
	}
	if strings.TrimSpace(track.Title) == "" || strings.TrimSpace(track.Artist) == "" {
		return nil, errors.New("track needs a title and artist before metadata enrichment")
	}
	discovery.EnrichYTMusicMetadata(util.NewHttp(util.HttpClientConfig{Timeout: 10}), []*models.Track{track})
	suggested := map[string]string{
		"title": track.Title, "title_translated": track.TitleTranslated, "artist": track.Artist, "artist_translated": track.ArtistTranslated, "album": track.Album,
		"album_artist": track.AlbumArtist, "artist_sort": track.ArtistSort,
		"date": track.OriginalDate, "genre": track.Genres,
		"track": strconv.Itoa(track.TrackNumber), "track_total": strconv.Itoa(track.TrackTotal),
		"disc": strconv.Itoa(track.DiscNumber), "disc_total": strconv.Itoa(track.DiscTotal),
		"original_year": strconv.Itoa(track.OriginalYear), "media": track.Media,
		"release_type": track.ReleaseType, "release_status": track.ReleaseStatus,
		"musicbrainz_track_id": track.MusicBrainzTrackID,
		"musicbrainz_album_id": track.MusicBrainzAlbumID,
		"musicbrainz_artist_id": track.MusicBrainzArtistID,
		"musicbrainz_album_artist_id": track.MusicBrainzAlbumArtistID,
		"musicbrainz_release_group_id": track.MusicBrainzReleaseGroupID,
		"musicbrainz_release_track_id": track.MusicBrainzReleaseTrackID,
	}
	// Keep Japanese/Chinese source titles intact when MusicBrainz offers a
	// Latin-script form. Store the latter as an optional romanised title instead.
	if hasCJK(current["title"]) && !hasCJK(track.Title) && strings.TrimSpace(track.Title) != "" {
		suggested["title"] = current["title"]
		if strings.TrimSpace(current["original_title"]) == "" { suggested["original_title"] = current["title"] }
		suggested["title_romanized"] = track.Title
	}
	if hasCJK(current["artist"]) && !hasCJK(track.Artist) && strings.TrimSpace(track.Artist) != "" {
		suggested["artist"] = current["artist"]
		if strings.TrimSpace(current["original_artist"]) == "" { suggested["original_artist"] = current["artist"] }
		suggested["artist_romanized"] = track.Artist
	}
	for key, value := range suggested { if strings.TrimSpace(value) == "" || value == "0" { delete(suggested, key) } }
	if len(suggested) == 0 { return nil, errors.New("metadata provider did not return a usable match") }
	return suggested, nil
}

func (s Service) GetProposal(id string) (Proposal, error) {
	if !validID(id) { return Proposal{}, ErrNotFound }
	return s.loadProposal(id)
}

func (s Service) Apply(ctx context.Context, id string) (Proposal, error) {
	unlock := s.lockOperations()
	defer unlock()
	p, err := s.loadProposal(id)
	if err != nil { return Proposal{}, err }
	if p.Status != "pending" { return Proposal{}, ErrState }
	target, err := s.safeTarget(p.Path)
	if err != nil { return Proposal{}, err }
	currentHash, err := fileSHA256(target)
	if err != nil { return Proposal{}, err }
	if currentHash != p.OriginalSHA { return Proposal{}, ErrConflict }
	if p.ArtworkMode == "folder" { return s.applyFolderArtwork(ctx,p,target) }

	backupDir, err := s.ensurePrivateDir(filepath.Join("metadata-repairs", "backups"))
	if err != nil { return Proposal{}, err }
	ext := filepath.Ext(target)
	backup := filepath.Join(backupDir, p.ID+ext)
	if err := copyExclusive(target, backup, 0600); err != nil { return Proposal{}, fmt.Errorf("create original-file backup: %w", err) }
	backupHash, err := fileSHA256(backup)
	if err != nil || backupHash != p.OriginalSHA {
		_ = os.Remove(backup)
		if err != nil { return Proposal{}, fmt.Errorf("verify original-file backup: %w", err) }
		return Proposal{}, ErrConflict
	}
	keepBackup := false
	defer func() { if !keepBackup { _ = os.Remove(backup) } }()
	p.BackupPath = backup

	temp := filepath.Join(filepath.Dir(target), "."+strings.TrimSuffix(filepath.Base(target), ext)+".repair-"+p.ID+ext)
	if _, err := os.Lstat(temp); err == nil { return Proposal{}, errors.New("repair temporary output already exists") } else if !os.IsNotExist(err) { return Proposal{}, err }
	defer os.Remove(temp)
	args := []string{"-nostdin", "-v", "error", "-i", target}
	if p.ArtworkPath != "" {
		cover, coverErr := s.safeArtwork(p.ArtworkPath)
		if coverErr != nil { return Proposal{}, coverErr }
		coverHash, hashErr := fileSHA256(cover)
		if hashErr != nil || coverHash != p.ArtworkSHA { return Proposal{}, errors.New("uploaded artwork changed after the proposal was created") }
		args = append(args, "-i", cover, "-map", "0", "-map", "-0:v", "-map", "1:v:0", "-disposition:v:0", "attached_pic")
	} else {
		args = append(args, "-map", "0")
	}
	args = append(args, "-c", "copy", "-map_metadata", "0")
	if p.ArtworkPath != "" { args = append(args, "-c:v", "mjpeg", "-q:v", "2") }
	for field, value := range p.Proposed {
		args = append(args, "-metadata", metadataTag(field, filepath.Ext(target))+"="+value)
	}
	args = append(args, "-y", temp)
	cmd := exec.CommandContext(ctx, s.ffmpegPath(), args...)
	if output, runErr := cmd.CombinedOutput(); runErr != nil {
		return Proposal{}, fmt.Errorf("metadata remux failed (original retained): %w: %s", runErr, strings.TrimSpace(string(output)))
	}
	outInfo, err := os.Lstat(temp)
	if err != nil || !outInfo.Mode().IsRegular() || outInfo.Size() == 0 {
		return Proposal{}, errors.New("metadata remux did not produce a valid output file")
	}
	out, err := os.OpenFile(temp, os.O_RDWR, 0)
	if err != nil { return Proposal{}, err }
	syncErr := out.Sync()
	closeErr := out.Close()
	if syncErr != nil { return Proposal{}, syncErr }
	if closeErr != nil { return Proposal{}, closeErr }
	if err := os.Chmod(temp, os.FileMode(p.OriginalMode)); err != nil { return Proposal{}, err }

	// Detect external edits while FFmpeg was reading the source.
	currentHash, err = fileSHA256(target)
	if err != nil { return Proposal{}, err }
	if currentHash != p.OriginalSHA { return Proposal{}, ErrConflict }
	appliedHash, err := fileSHA256(temp)
	if err != nil { return Proposal{}, err }
	if err := os.Rename(temp, target); err != nil { return Proposal{}, fmt.Errorf("replace track atomically: %w", err) }
	p.AppliedSHA = appliedHash
	p.Status = "applied"
	if err := s.saveProposal(p); err != nil {
		// If the manifest cannot be persisted, put the original back rather than
		// leave a changed file with no durable rollback record.
		if restoreErr := copyAtomic(backup, target, os.FileMode(p.OriginalMode)); restoreErr != nil {
			keepBackup = true
			return Proposal{}, fmt.Errorf("save repair state: %v; emergency restore failed: %w", err, restoreErr)
		}
		return Proposal{}, fmt.Errorf("save repair state; original restored: %w", err)
	}
	keepBackup = true
	return p, nil
}

func (s Service) applyFolderArtwork(ctx context.Context, p Proposal, trackTarget string) (Proposal,error) {
	target, err := s.safeFolderArtworkTarget(p.Path,p.ArtworkTargetPath)
	if err != nil { return Proposal{}, err }
	if p.ArtworkHadOriginal {
		currentCoverHash, hashErr := fileSHA256(target)
		if hashErr != nil || currentCoverHash != p.ArtworkOriginalSHA { return Proposal{}, ErrConflict }
	} else if _, statErr := os.Lstat(target); statErr == nil {
		return Proposal{}, ErrConflict
	} else if !os.IsNotExist(statErr) { return Proposal{}, statErr }
	cover, err := s.safeArtwork(p.ArtworkPath)
	if err != nil { return Proposal{}, err }
	coverHash, err := fileSHA256(cover)
	if err != nil || coverHash != p.ArtworkSHA { return Proposal{}, errors.New("uploaded artwork changed after the proposal was created") }
	backupPath := ""
	keepBackup := false
	if p.ArtworkHadOriginal {
		backupDir, dirErr := s.ensurePrivateDir(filepath.Join("metadata-repairs","backups"))
		if dirErr != nil { return Proposal{}, dirErr }
		backupPath = filepath.Join(backupDir,p.ID+".cover"+filepath.Ext(target))
		if err := copyExclusive(target,backupPath,0600); err != nil { return Proposal{}, fmt.Errorf("create original artwork backup: %w",err) }
		backupHash, hashErr := fileSHA256(backupPath)
		if hashErr != nil || backupHash != p.ArtworkOriginalSHA { _=os.Remove(backupPath); return Proposal{}, errors.New("original artwork backup failed integrity verification") }
		p.BackupPath = backupPath
	}
	defer func() { if !keepBackup && backupPath!="" { _=os.Remove(backupPath) } }()
	ext := filepath.Ext(target)
	temp := filepath.Join(filepath.Dir(target),"."+strings.TrimSuffix(filepath.Base(target),ext)+".repair-"+p.ID+".jpg")
	if _, err := os.Lstat(temp); err == nil { return Proposal{}, errors.New("artwork temporary output already exists") } else if !os.IsNotExist(err) { return Proposal{}, err }
	defer os.Remove(temp)
	cmd := exec.CommandContext(ctx,s.ffmpegPath(),"-nostdin","-v","error","-i",cover,"-frames:v","1","-c:v","mjpeg","-q:v","2","-y",temp)
	if output, runErr := cmd.CombinedOutput(); runErr != nil { return Proposal{}, fmt.Errorf("folder artwork conversion failed (original retained): %w: %s",runErr,strings.TrimSpace(string(output))) }
	outInfo, err := os.Lstat(temp)
	if err != nil || !outInfo.Mode().IsRegular() || outInfo.Size()==0 { return Proposal{}, errors.New("folder artwork conversion did not produce a valid image") }
	probeCtx,cancel := context.WithTimeout(ctx,5*time.Second)
	defer cancel()
	probe := exec.CommandContext(probeCtx,s.ffprobePath(),"-v","error","-select_streams","v:0","-show_entries","stream=width,height","-of","json",temp)
	output, err := probe.Output()
	var dimensions struct { Streams []struct { Width int `json:"width"`; Height int `json:"height"` } `json:"streams"` }
	if err != nil || json.Unmarshal(output,&dimensions)!=nil || len(dimensions.Streams)==0 || dimensions.Streams[0].Width<1 || dimensions.Streams[0].Height<1 { return Proposal{}, errors.New("converted folder artwork failed image validation") }
	file, err := os.OpenFile(temp,os.O_RDWR,0)
	if err != nil { return Proposal{}, err }
	syncErr:=file.Sync(); closeErr:=file.Close()
	if syncErr!=nil { return Proposal{},syncErr }; if closeErr!=nil { return Proposal{},closeErr }
	mode:=os.FileMode(0644)
	if p.ArtworkHadOriginal { mode=os.FileMode(p.ArtworkOriginalMode) }
	if err:=os.Chmod(temp,mode); err!=nil { return Proposal{},err }
	trackHash, err := fileSHA256(trackTarget)
	if err != nil || trackHash != p.OriginalSHA { return Proposal{}, ErrConflict }
	if p.ArtworkHadOriginal {
		currentCoverHash, hashErr := fileSHA256(target)
		if hashErr != nil || currentCoverHash != p.ArtworkOriginalSHA { return Proposal{}, ErrConflict }
	} else if _, statErr := os.Lstat(target); statErr == nil {
		return Proposal{}, ErrConflict
	} else if !os.IsNotExist(statErr) { return Proposal{},statErr }
	appliedHash, err := fileSHA256(temp)
	if err != nil { return Proposal{},err }
	if err := os.Rename(temp,target); err != nil { return Proposal{},fmt.Errorf("replace folder artwork atomically: %w",err) }
	p.ArtworkAppliedSHA=appliedHash
	p.AppliedSHA=p.OriginalSHA
	p.Status="applied"
	if err:=s.saveProposal(p); err!=nil {
		var restoreErr error
		if p.ArtworkHadOriginal {
			restoreErr=copyAtomic(backupPath,target,os.FileMode(p.ArtworkOriginalMode))
		} else {
			restoreErr=os.Remove(target)
			if os.IsNotExist(restoreErr) { restoreErr=nil }
		}
		if restoreErr!=nil { keepBackup=true; return Proposal{},fmt.Errorf("save artwork repair state: %v; emergency restore failed: %w",err,restoreErr) }
		return Proposal{},fmt.Errorf("save artwork repair state; original artwork restored: %w",err)
	}
	keepBackup=true
	return p,nil
}

func (s Service) Accept(id string) (Proposal, error) {
	unlock := s.lockOperations()
	defer unlock()
	p, err := s.loadProposal(id)
	if err != nil { return Proposal{}, err }
	if p.Status != "applied" { return Proposal{}, ErrState }
	package metadatarepair

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"explo/src/discovery"
	"explo/src/models"
	"explo/src/util"
	"explo/src/web/backend/tenant"
)

var (
	ErrNotFound = errors.New("metadata repair proposal not found")
	ErrConflict = errors.New("track changed after the proposal was created")
	ErrState    = errors.New("metadata repair proposal is not in the required state")
)

type Service struct {
	MusicRoot string
	DataRoot  string
	FFmpeg    string
	FFprobe   string
}

type Change struct {
	Field   string `json:"field"`
	Current string `json:"current"`
	Proposed string `json:"proposed"`
}

type Proposal struct {
	ID          string            `json:"id"`
	Path        string            `json:"path"`
	Current     map[string]string `json:"current"`
	Proposed    map[string]string `json:"proposed"`
	Changes     []Change          `json:"changes"`
	Status      string            `json:"status"`
	CreatedAt   string            `json:"created_at"`
	OriginalSHA string            `json:"_original_sha256"`
	AppliedSHA  string            `json:"_applied_sha256"`
	OriginalMode uint32           `json:"_original_mode"`
	BackupPath  string            `json:"_backup_path,omitempty"`
	ArtworkPath string            `json:"_artwork_path,omitempty"`
	ArtworkSHA  string            `json:"_artwork_sha256,omitempty"`
	ArtworkMode string            `json:"_artwork_mode,omitempty"`
	ArtworkTargetPath string      `json:"_artwork_target_path,omitempty"`
	ArtworkOriginalSHA string     `json:"_artwork_original_sha256,omitempty"`
	ArtworkAppliedSHA string      `json:"_artwork_applied_sha256,omitempty"`
	ArtworkHadOriginal bool       `json:"_artwork_had_original,omitempty"`
	ArtworkOriginalMode uint32    `json:"_artwork_original_mode,omitempty"`
}

type probeResult struct {
	Format struct {
		Tags map[string]string `json:"tags"`
		Duration string `json:"duration"`
	} `json:"format"`
}

var operationLocks sync.Map

func (s Service) lockOperations() func() {
	value, _ := operationLocks.LoadOrStore(filepath.Clean(s.DataRoot), &sync.Mutex{})
	lock := value.(*sync.Mutex)
	lock.Lock()
	return lock.Unlock
}

var allowedFields = map[string]string{
	"title": "title", "original_title": "originaltitle", "title_romanized": "titleromanized", "title_translated": "titletranslated", "title_alternative": "titlealternative", "original_artist": "originalartist", "artist_romanized": "artistromanized", "artist_translated": "artisttranslated", "artist_alternative": "artistalternative", "language": "language", "artist": "artist", "album": "album",
	"album_artist": "album_artist", "artist_sort": "artist-sort",
	"date": "date", "original_date": "originaldate", "original_year": "originalyear",
	"genre": "genre", "track": "track", "track_total": "tracktotal",
	"disc": "disc", "disc_total": "disctotal", "media": "media",
	"release_type": "releasetype", "release_status": "releasestatus",
	"musicbrainz_track_id": "musicbrainz_track_id",
	"musicbrainz_album_id": "musicbrainz_album_id",
	"musicbrainz_artist_id": "musicbrainz_artist_id",
	"musicbrainz_album_artist_id": "musicbrainz_album_artist_id",
	"musicbrainz_release_group_id": "musicbrainz_release_group_id",
	"musicbrainz_release_track_id": "musicbrainz_release_track_id",
	"composer": "composer", "comment": "comment",
}

func metadataTag(field, extension string) string {
	ext := strings.ToLower(strings.TrimPrefix(extension, "."))
	overrides := map[string]string{}
	switch ext {
	case "mp3":
		overrides = map[string]string{
			"media":"TMED", "release_type":"MusicBrainz Album Type", "release_status":"MusicBrainz Album Status",
			"musicbrainz_track_id":"MusicBrainz Track Id", "musicbrainz_album_id":"MusicBrainz Album Id",
			"musicbrainz_artist_id":"MusicBrainz Artist Id", "musicbrainz_album_artist_id":"MusicBrainz Album Artist Id",
			"musicbrainz_release_group_id":"MusicBrainz Release Group Id", "musicbrainz_release_track_id":"MusicBrainz Release Track Id",
			"track_total":"Tracktotal", "disc_total":"Disctotal",
			"original_title":"ORIGINALTITLE", "title_romanized":"TITLEROMANIZED", "title_translated":"TITLETRANSLATED", "title_alternative":"TITLEALTERNATIVE", "original_artist":"ORIGINALARTIST", "artist_romanized":"ARTISTROMANIZED", "artist_translated":"ARTISTTRANSLATED", "artist_alternative":"ARTISTALTERNATIVE",
		}
	case "flac", "opus":
		overrides = map[string]string{
			"album_artist":"albumartist", "artist_sort":"artistsort", "media":"Media",
			"release_type":"ReleaseType", "release_status":"ReleaseStatus",
			"musicbrainz_track_id":"MusicBrainz_TrackId", "musicbrainz_album_id":"MusicBrainz_AlbumId",
			"musicbrainz_artist_id":"MusicBrainz_ArtistId", "musicbrainz_album_artist_id":"MusicBrainz_AlbumArtistId",
			"musicbrainz_release_group_id":"MusicBrainz_ReleaseGroupId", "musicbrainz_release_track_id":"MusicBrainz_ReleaseTrackId",
			"track_total":"Tracktotal", "disc_total":"Disctotal",
			"original_title":"ORIGINALTITLE", "title_romanized":"TITLE_ROMANIZED", "title_translated":"TITLE_TRANSLATED", "title_alternative":"TITLE_ALTERNATIVE", "original_artist":"ORIGINALARTIST", "artist_romanized":"ARTIST_ROMANIZED", "artist_translated":"ARTIST_TRANSLATED", "artist_alternative":"ARTIST_ALTERNATIVE",
		}
	case "ape", "wv", "mpc":
		overrides = map[string]string{
			"album_artist":"albumartist", "artist_sort":"artistsort", "media":"Media",
			"release_type":"MusicBrainz_AlbumType", "release_status":"MusicBrainz_AlbumStatus",
			"musicbrainz_track_id":"MusicBrainz_TrackId", "musicbrainz_album_id":"MusicBrainz_AlbumId",
			"musicbrainz_artist_id":"MusicBrainz_ArtistId", "musicbrainz_album_artist_id":"MusicBrainz_AlbumArtistId",
			"musicbrainz_release_group_id":"MusicBrainz_ReleaseGroupId", "musicbrainz_release_track_id":"MusicBrainz_ReleaseTrackId",
			"track_total":"Tracktotal", "disc_total":"Disctotal",
			"original_title":"ORIGINALTITLE", "title_romanized":"TITLE_ROMANIZED", "title_translated":"TITLE_TRANSLATED", "title_alternative":"TITLE_ALTERNATIVE", "original_artist":"ORIGINALARTIST", "artist_romanized":"ARTIST_ROMANIZED", "artist_translated":"ARTIST_TRANSLATED", "artist_alternative":"ARTIST_ALTERNATIVE",
		}
	}
	if tag, ok := overrides[field]; ok { return tag }
	return allowedFields[field]
}

func metadataTagAliases(field string) []string {
	switch field {
	case "original_title": return []string{"originaltitle", "original_title"}
	case "title_alternative": return []string{"titlealternative", "title_alternative"}
	case "original_artist": return []string{"originalartist", "original_artist"}
	case "artist_romanized": return []string{"artistromanized", "artist_romanized"}
	case "artist_translated": return []string{"artisttranslated", "artist_translated"}
	case "artist_alternative": return []string{"artistalternative", "artist_alternative"}
	case "title_romanized": return []string{"titleromanized", "title_romanized"}
	case "title_translated": return []string{"titletranslated", "title_translated"}
	case "album_artist": return []string{"album_artist", "albumartist"}
	case "artist_sort": return []string{"artist-sort", "artistsort"}
	case "original_date": return []string{"originaldate", "original_date"}
	case "original_year": return []string{"originalyear", "original_year"}
	case "track_total": return []string{"tracktotal", "track_total"}
	case "disc_total": return []string{"disctotal", "disc_total"}
	case "media": return []string{"tmed", "media"}
	case "release_type": return []string{"musicbrainz album type", "releasetype", "musicbrainz_albumtype"}
	case "release_status": return []string{"musicbrainz album status", "releasestatus", "musicbrainz_albumstatus"}
	case "musicbrainz_track_id": return []string{"musicbrainz track id", "musicbrainz_trackid"}
	case "musicbrainz_album_id": return []string{"musicbrainz album id", "musicbrainz_albumid"}
	case "musicbrainz_artist_id": return []string{"musicbrainz artist id", "musicbrainz_artistid"}
	case "musicbrainz_album_artist_id": return []string{"musicbrainz album artist id", "musicbrainz_albumartistid"}
	case "musicbrainz_release_group_id": return []string{"musicbrainz release group id", "musicbrainz_releasegroupid"}
	case "musicbrainz_release_track_id": return []string{"musicbrainz release track id", "musicbrainz_releasetrackid"}
	default: return []string{allowedFields[field]}
	}
}

func (s Service) validateRoots() error {
	if !filepath.IsAbs(s.MusicRoot) || !filepath.IsAbs(s.DataRoot) {
		return errors.New("tenant music and data roots must be absolute paths")
	}
	for _, root := range []string{s.MusicRoot, s.DataRoot} {
		resolved, err := filepath.EvalSymlinks(root)
		if err != nil {
			return fmt.Errorf("resolve tenant root: %w", err)
		}
		absolute, err := filepath.Abs(root)
		if err != nil || resolved != absolute {
			return errors.New("tenant roots must be canonical directories")
		}
		info, err := os.Stat(absolute)
		if err != nil || !info.IsDir() {
			return errors.New("tenant root is not a directory")
		}
	}
	return nil
}

func (s Service) ensurePrivateDir(relative string) (string, error) {
	if err := s.validateRoots(); err != nil { return "", err }
	dir, err := tenant.ResolveWithinRoot(s.DataRoot, relative)
	if err != nil { return "", err }
	if err := os.MkdirAll(dir, 0700); err != nil { return "", err }
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil { return "", err }
	absolute, err := filepath.Abs(dir)
	if err != nil || resolved != absolute { return "", errors.New("repair storage directory must not contain symlinks") }
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 { return "", errors.New("repair storage path is not a private directory") }
	if err := os.Chmod(dir, 0700); err != nil { return "", err }
	return dir, nil
}

func (s Service) proposalDir() string { return filepath.Join(s.DataRoot, "metadata-repairs", "proposals") }
func (s Service) backupDir() string   { return filepath.Join(s.DataRoot, "metadata-repairs", "backups") }

func (s Service) CreateProposal(ctx context.Context, relativePath string, proposed map[string]string) (Proposal, error) {
	if err := s.validateRoots(); err != nil { return Proposal{}, err }
	if len(proposed) == 0 { return Proposal{}, errors.New("at least one metadata field is required") }
	if len(proposed) > len(allowedFields) { return Proposal{}, errors.New("too many metadata fields") }

	cleaned := make(map[string]string, len(proposed))
	for field, value := range proposed {
		field = strings.ToLower(strings.TrimSpace(field))
		if _, ok := allowedFields[field]; !ok { return Proposal{}, fmt.Errorf("unsupported metadata field: %s", field) }
		if strings.ContainsRune(value, 0) || len(value) > 4096 { return Proposal{}, fmt.Errorf("invalid value for metadata field %s", field) }
		cleaned[field] = strings.TrimSpace(value)
	}
	target, err := tenant.ResolveWithinRoot(s.MusicRoot, relativePath)
	if err != nil { return Proposal{}, fmt.Errorf("invalid track path: %w", err) }
	info, err := os.Lstat(target)
	if err != nil { return Proposal{}, fmt.Errorf("inspect track: %w", err) }
	if !info.Mode().IsRegular() { return Proposal{}, errors.New("track must be a regular file, not a symlink or special file") }
	hash, err := fileSHA256(target)
	if err != nil { return Proposal{}, err }
	current, err := s.readTags(ctx, target)
	if err != nil { return Proposal{}, err }
	afterProbeHash, err := fileSHA256(target)
	if err != nil { return Proposal{}, err }
	if afterProbeHash != hash { return Proposal{}, ErrConflict }

	id, err := newID()
	if err != nil { return Proposal{}, err }
	changes := make([]Change, 0, len(cleaned))
	for field, value := range cleaned {
		old := current[field]
		if old != value { changes = append(changes, Change{Field: field, Current: old, Proposed: value}) }
	}
	if len(changes) == 0 { return Proposal{}, errors.New("the proposed metadata does not change the existing tags") }
	sort.Slice(changes, func(i, j int) bool { return changes[i].Field < changes[j].Field })

	proposal := Proposal{
		ID: id, Path: filepath.Clean(relativePath), Current: current, Proposed: cleaned,
		Changes: changes, Status: "pending", CreatedAt: nowUTC(),
		OriginalSHA: hash, OriginalMode: uint32(info.Mode().Perm()),
	}
	if _, err := s.ensurePrivateDir(filepath.Join("metadata-repairs", "proposals")); err != nil { return Proposal{}, err }
	if err := s.saveProposal(proposal); err != nil { return Proposal{}, err }
	return proposal, nil
}

// CreateArtworkProposal prepares a review-first artwork replacement. The image
// must already have been uploaded into this tenant's private cache/covers folder.
func (s Service) CreateArtworkProposal(ctx context.Context, relativePath, artworkPath string) (Proposal, error) {
	if err := s.validateRoots(); err != nil { return Proposal{}, err }
	target, err := s.safeTarget(relativePath)
	if err != nil { return Proposal{}, err }
	cover, err := s.safeArtwork(artworkPath)
	if err != nil { return Proposal{}, err }
	coverHash, err := fileSHA256(cover)
	if err != nil { return Proposal{}, err }
	info, err := os.Lstat(target)
	if err != nil { return Proposal{}, err }
	originalHash, err := fileSHA256(target)
	if err != nil { return Proposal{}, err }
	current, err := s.readTags(ctx, target)
	if err != nil { return Proposal{}, err }
	if afterReadHash, hashErr := fileSHA256(target); hashErr != nil || afterReadHash != originalHash { return Proposal{}, ErrConflict }
	id, err := newID()
	if err != nil { return Proposal{}, err }
	artworkMode := "embedded"
	artworkTarget := ""
	artworkOriginalHash := ""
	artworkHadOriginal := false
	artworkOriginalMode := uint32(0)
	changeDescription := "embedded cover image"
	if !supportsEmbeddedArtwork(filepath.Ext(target)) {
		artworkMode = "folder"
		changeDescription = "folder cover image shared by tracks in this directory"
		artworkTarget, err = s.folderArtworkTarget(target)
		if err != nil { return Proposal{}, err }
		if coverInfo, statErr := os.Lstat(artworkTarget); statErr == nil {
			if !coverInfo.Mode().IsRegular() || coverInfo.Mode()&os.ModeSymlink != 0 { return Proposal{}, errors.New("existing folder artwork is not a regular file") }
			artworkHadOriginal = true
			artworkOriginalMode = uint32(coverInfo.Mode().Perm())
			artworkOriginalHash, err = fileSHA256(artworkTarget)
			if err != nil { return Proposal{}, err }
		} else if !os.IsNotExist(statErr) { return Proposal{}, statErr }
	}
	proposal := Proposal{
		ID:id, Path:filepath.Clean(relativePath), Current:current, Proposed:map[string]string{},
		Changes:[]Change{{Field:"artwork", Current:"existing artwork", Proposed:changeDescription}},
		Status:"pending", CreatedAt:nowUTC(), OriginalSHA:originalHash,
		OriginalMode:uint32(info.Mode().Perm()), ArtworkPath:cover, ArtworkSHA:coverHash,
		ArtworkMode:artworkMode, ArtworkTargetPath:artworkTarget, ArtworkOriginalSHA:artworkOriginalHash,
		ArtworkHadOriginal:artworkHadOriginal, ArtworkOriginalMode:artworkOriginalMode,
	}
	if _, err := s.ensurePrivateDir(filepath.Join("metadata-repairs","proposals")); err != nil { return Proposal{}, err }
	if err := s.saveProposal(proposal); err != nil { return Proposal{}, err }
	return proposal,nil
}

// CreateArtworkURLProposal downloads artwork only from the Cover Art Archive
// and its archive.org image host, validates it, and creates the same rollback-safe
// proposal used for user-uploaded covers.
func (s Service) CreateArtworkURLProposal(ctx context.Context, relativePath, artworkURL string) (Proposal, error) {
	if _, err := s.safeTarget(relativePath); err != nil { return Proposal{}, err }
	parsed, err := url.Parse(strings.TrimSpace(artworkURL))
	if err != nil || parsed.Scheme != "https" || !allowedArtworkHost(parsed.Hostname()) || parsed.User != nil || parsed.Port() != "" {
		return Proposal{}, errors.New("artwork URL must be a secure Cover Art Archive image URL")
	}
	client := &http.Client{Timeout:20*time.Second, CheckRedirect:func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 || req.URL.Scheme != "https" || !allowedArtworkHost(req.URL.Hostname()) || req.URL.User != nil || req.URL.Port() != "" {
			return errors.New("artwork redirect is not allowed")
		}
		return nil
	}}
	req, err := http.NewRequestWithContext(ctx,http.MethodGet,parsed.String(),nil)
	if err != nil { return Proposal{}, err }
	req.Header.Set("User-Agent","Explo metadata artwork repair")
	response, err := client.Do(req)
	if err != nil { return Proposal{}, fmt.Errorf("download Cover Art Archive image: %w",err) }
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK { return Proposal{}, fmt.Errorf("Cover Art Archive returned HTTP %d",response.StatusCode) }
	contentType, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	ext := ""
	switch contentType { case "image/jpeg": ext=".jpg"; case "image/png": ext=".png"; case "image/webp": ext=".webp"; default: return Proposal{}, errors.New("Cover Art Archive returned an unsupported image type") }
	data, err := io.ReadAll(io.LimitReader(response.Body,(10<<20)+1))
	if err != nil || len(data)==0 || len(data)>10<<20 { return Proposal{}, errors.New("Cover Art Archive image is empty or exceeds 10 MiB") }
	dir, err := s.ensurePrivateDir(filepath.Join("cache","covers"))
	if err != nil { return Proposal{}, err }
	id, err := newID()
	if err != nil { return Proposal{}, err }
	path := filepath.Join(dir,"repair-"+id+ext)
	file, err := os.OpenFile(path,os.O_WRONLY|os.O_CREATE|os.O_EXCL,0600)
	if err != nil { return Proposal{}, err }
	_, writeErr := file.Write(data)
	if writeErr == nil { writeErr = file.Sync() }
	closeErr := file.Close()
	if writeErr != nil { _=os.Remove(path); return Proposal{}, writeErr }
	if closeErr != nil { _=os.Remove(path); return Proposal{}, closeErr }
	proposal, err := s.CreateArtworkProposal(ctx,relativePath,path)
	if err != nil { _=os.Remove(path); return Proposal{}, err }
	return proposal,nil
}

func allowedArtworkHost(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "coverartarchive.org" || strings.HasSuffix(host,".coverartarchive.org") || strings.HasSuffix(host,".archive.org") {
		ips, err := net.LookupIP(host)
		if err != nil || len(ips)==0 { return false }
		for _, ip := range ips { if ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() { return false } }
		return true
	}
	return false
}

// SuggestArtwork performs a read-only MusicBrainz/Cover Art Archive lookup for
// an existing library file; it never runs the enrichment/tag-writing pipeline.
func (s Service) SuggestArtwork(ctx context.Context, relativePath string) (discovery.MusicBrainzPreview, error) {
	target, err := s.safeTarget(relativePath)
	if err != nil { return discovery.MusicBrainzPreview{}, err }
	current, err := s.readTags(ctx,target)
	if err != nil { return discovery.MusicBrainzPreview{}, err }
	duration := 0
	probe := exec.CommandContext(ctx,s.ffprobePath(),"-v","error","-show_entries","format=duration","-of","default=noprint_wrappers=1:nokey=1",target)
	if output, probeErr := probe.Output(); probeErr == nil {
		if seconds, parseErr := strconv.ParseFloat(strings.TrimSpace(string(output)),64); parseErr == nil && seconds > 0 { duration = int(seconds*1000) }
	}
	return discovery.LookupMusicBrainzPreview(ctx,util.NewHttp(util.HttpClientConfig{Timeout:20}),current["title"],current["artist"],current["album"],duration)
}

func supportsEmbeddedArtwork(extension string) bool {
	switch strings.ToLower(extension) {
	case ".mp3", ".flac", ".m4a", ".m4b", ".mp4":
		return true
	default:
		return false
	}
}

func (s Service) folderArtworkTarget(trackTarget string) (string,error) {
	root, err := filepath.Abs(s.MusicRoot)
	if err != nil { return "", err }
	dir := filepath.Dir(trackTarget)
	rel, err := filepath.Rel(root,dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel,".."+string(filepath.Separator)) { return "", errors.New("folder artwork directory is outside the tenant music root") }
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil || resolved != dir { return "", errors.New("folder artwork directory must be canonical and must not be a symlink") }
	names := []string{"cover.jpg","cover.jpeg","folder.jpg","folder.jpeg","front.jpg","front.jpeg","album.jpg","album.jpeg"}
	for _, name := range names {
		candidate := filepath.Join(dir,name)
		info, statErr := os.Lstat(candidate)
		if os.IsNotExist(statErr) { continue }
		if statErr != nil { return "", statErr }
		if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 { return "", errors.New("existing folder artwork is not a regular file") }
		return candidate,nil
	}
	return filepath.Join(dir,"cover.jpg"),nil
}

func (s Service) safeFolderArtworkTarget(relativeTrackPath, candidate string) (string,error) {
	track, err := s.safeTarget(relativeTrackPath)
	if err != nil { return "", err }
	expected, err := s.folderArtworkTarget(track)
	if err != nil { return "", err }
	cleanCandidate, err := filepath.Abs(filepath.Clean(candidate))
	if err != nil || cleanCandidate != expected { return "", errors.New("folder artwork target changed after the proposal was created") }
	return expected,nil
}

func (s Service) safeArtwork(candidate string) (string,error) {
	if !filepath.IsAbs(candidate) { return "", errors.New("artwork path must be an absolute private-cache path") }
	root, err := filepath.Abs(s.DataRoot)
	if err != nil { return "", err }
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil || resolvedRoot != root { return "", errors.New("tenant data root must be canonical") }
	dir := filepath.Join(root,"cache","covers")
	resolvedDir, err := filepath.EvalSymlinks(dir)
	if err != nil || resolvedDir != dir { return "", errors.New("private artwork directory must not contain symlinks") }
	path, err := filepath.Abs(filepath.Clean(candidate))
	if err != nil { return "", err }
	rel, err := filepath.Rel(dir,path)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel,".."+string(filepath.Separator)) { return "", errors.New("artwork must be uploaded to the tenant's private cover cache") }
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() == 0 || info.Size() > 10<<20 { return "", errors.New("uploaded artwork is unavailable, oversized or unsafe") }
	probeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	probe := exec.CommandContext(probeCtx,s.ffprobePath(),"-v","error","-select_streams","v:0","-show_entries","stream=width,height","-of","json",path)
	output, err := probe.Output()
	if err != nil { return "", errors.New("uploaded artwork is not a readable image") }
	var dimensions struct { Streams []struct { Width int `json:"width"`; Height int `json:"height"` } `json:"streams"` }
	if err := json.Unmarshal(output,&dimensions); err != nil || len(dimensions.Streams)==0 || dimensions.Streams[0].Width<1 || dimensions.Streams[0].Height<1 || dimensions.Streams[0].Width>12000 || dimensions.Streams[0].Height>12000 { return "", errors.New("uploaded artwork has invalid image dimensions") }
	return path,nil
}

// SuggestProposal binds provider enrichment to the exact file version that was
// inspected. A file changed during enrichment never receives a stale proposal.
func (s Service) SuggestProposal(ctx context.Context, relativePath string) (Proposal, error) {
	target, err := s.safeTarget(relativePath)
	if err != nil { return Proposal{}, err }
	beforeHash, err := fileSHA256(target)
	if err != nil { return Proposal{}, err }
	suggested, err := s.SuggestMetadata(ctx, relativePath)
	if err != nil { return Proposal{}, err }
	afterHash, err := fileSHA256(target)
	if err != nil { return Proposal{}, err }
	if afterHash != beforeHash { return Proposal{}, ErrConflict }
	proposal, err := s.CreateProposal(ctx, relativePath, suggested)
	if err != nil { return Proposal{}, err }
	if proposal.OriginalSHA != afterHash {
		if dir, dirErr := s.ensurePrivateDir(filepath.Join("metadata-repairs", "proposals")); dirErr == nil {
			_ = os.Remove(filepath.Join(dir, proposal.ID+".json"))
		}
		return Proposal{}, ErrConflict
	}
	return proposal, nil
}

// SuggestMetadata runs the existing MusicBrainz enrichment pipeline against an
// already-owned track and returns candidate tags. It never writes to the file.
func (s Service) SuggestMetadata(ctx context.Context, relativePath string) (map[string]string, error) {
	if err := s.validateRoots(); err != nil { return nil, err }
	target, err := tenant.ResolveWithinRoot(s.MusicRoot, relativePath)
	if err != nil { return nil, fmt.Errorf("invalid track path: %w", err) }
	info, err := os.Lstat(target)
	if err != nil { return nil, err }
	if !info.Mode().IsRegular() { return nil, errors.New("track must be a regular file, not a symlink or special file") }
	current, err := s.readTags(ctx, target)
	if err != nil { return nil, err }
	track := &models.Track{
		Title: current["title"], CleanTitle: current["title"],
		Artist: current["artist"], MainArtist: current["artist"],
		Album: current["album"], AlbumArtist: current["album_artist"],
		ArtistSort: current["artist_sort"], OriginalDate: current["date"],
		Genres: current["genre"],
		TrackNumber: parseLeadingInt(current["track"]), TrackTotal: parseTrailingInt(current["track"]),
		DiscNumber: parseLeadingInt(current["disc"]), DiscTotal: parseTrailingInt(current["disc"]),
		
		
		
		
		
		ReleaseType: current["release_type"], ReleaseStatus: current["release_status"],
		Media: current["media"],
	}
	if year := strings.TrimSpace(current["original_year"]); year != "" {
		track.OriginalYear, _ = strconv.Atoi(year)
	} else if len(track.OriginalDate) >= 4 {
		track.OriginalYear, _ = strconv.Atoi(track.OriginalDate[:4])
	}
	probe := exec.CommandContext(ctx, s.ffprobePath(), "-v", "error", "-show_entries", "format=duration", "-of", "default=noprint_wrappers=1:nokey=1", target)
	if duration, probeErr := probe.Output(); probeErr == nil {
		if seconds, parseErr := strconv.ParseFloat(strings.TrimSpace(string(duration)), 64); parseErr == nil && seconds > 0 {
			track.Duration = int(seconds * 1000)
		}
	}
	if strings.TrimSpace(track.Title) == "" || strings.TrimSpace(track.Artist) == "" {
		return nil, errors.New("track needs a title and artist before metadata enrichment")
	}
	discovery.EnrichYTMusicMetadata(util.NewHttp(util.HttpClientConfig{Timeout: 10}), []*models.Track{track})
	suggested := map[string]string{
		"title": track.Title, "title_translated": track.TitleTranslated, "artist": track.Artist, "artist_translated": track.ArtistTranslated, "album": track.Album,
		"album_artist": track.AlbumArtist, "artist_sort": track.ArtistSort,
		"date": track.OriginalDate, "genre": track.Genres,
		"track": strconv.Itoa(track.TrackNumber), "track_total": strconv.Itoa(track.TrackTotal),
		"disc": strconv.Itoa(track.DiscNumber), "disc_total": strconv.Itoa(track.DiscTotal),
		"original_year": strconv.Itoa(track.OriginalYear), "media": track.Media,
		"release_type": track.ReleaseType, "release_status": track.ReleaseStatus,
		"musicbrainz_track_id": track.MusicBrainzTrackID,
		"musicbrainz_album_id": track.MusicBrainzAlbumID,
		"musicbrainz_artist_id": track.MusicBrainzArtistID,
		"musicbrainz_album_artist_id": track.MusicBrainzAlbumArtistID,
		"musicbrainz_release_group_id": track.MusicBrainzReleaseGroupID,
		"musicbrainz_release_track_id": track.MusicBrainzReleaseTrackID,
	}
	// Keep Japanese/Chinese source titles intact when MusicBrainz offers a
	// Latin-script form. Store the latter as an optional romanised title instead.
	if hasCJK(current["title"]) && !hasCJK(track.Title) && strings.TrimSpace(track.Title) != "" {
		suggested["title"] = current["title"]
		if strings.TrimSpace(current["original_title"]) == "" { suggested["original_title"] = current["title"] }
		suggested["title_romanized"] = track.Title
	}
	if hasCJK(current["artist"]) && !hasCJK(track.Artist) && strings.TrimSpace(track.Artist) != "" {
		suggested["artist"] = current["artist"]
		if strings.TrimSpace(current["original_artist"]) == "" { suggested["original_artist"] = current["artist"] }
		suggested["artist_romanized"] = track.Artist
	}
	for key, value := range suggested { if strings.TrimSpace(value) == "" || value == "0" { delete(suggested, key) } }
	if len(suggested) == 0 { return nil, errors.New("metadata provider did not return a usable match") }
	return suggested, nil
}

func (s Service) GetProposal(id string) (Proposal, error) {
	if !validID(id) { return Proposal{}, ErrNotFound }
	return s.loadProposal(id)
}

func (s Service) Apply(ctx context.Context, id string) (Proposal, error) {
	unlock := s.lockOperations()
	defer unlock()
	p, err := s.loadProposal(id)
	if err != nil { return Proposal{}, err }
	if p.Status != "pending" { return Proposal{}, ErrState }
	target, err := s.safeTarget(p.Path)
	if err != nil { return Proposal{}, err }
	if p.ArtworkMode == "folder" { return s.acceptFolderArtwork(p,target) }
	currentHash, err := fileSHA256(target)
	if err != nil { return Proposal{}, err }
	if currentHash != p.OriginalSHA { return Proposal{}, ErrConflict }
	if p.ArtworkMode == "folder" { return s.applyFolderArtwork(ctx,p,target) }

	backupDir, err := s.ensurePrivateDir(filepath.Join("metadata-repairs", "backups"))
	if err != nil { return Proposal{}, err }
	ext := filepath.Ext(target)
	backup := filepath.Join(backupDir, p.ID+ext)
	if err := copyExclusive(target, backup, 0600); err != nil { return Proposal{}, fmt.Errorf("create original-file backup: %w", err) }
	backupHash, err := fileSHA256(backup)
	if err != nil || backupHash != p.OriginalSHA {
		_ = os.Remove(backup)
		if err != nil { return Proposal{}, fmt.Errorf("verify original-file backup: %w", err) }
		return Proposal{}, ErrConflict
	}
	keepBackup := false
	defer func() { if !keepBackup { _ = os.Remove(backup) } }()
	p.BackupPath = backup

	temp := filepath.Join(filepath.Dir(target), "."+strings.TrimSuffix(filepath.Base(target), ext)+".repair-"+p.ID+ext)
	if _, err := os.Lstat(temp); err == nil { return Proposal{}, errors.New("repair temporary output already exists") } else if !os.IsNotExist(err) { return Proposal{}, err }
	defer os.Remove(temp)
	args := []string{"-nostdin", "-v", "error", "-i", target}
	if p.ArtworkPath != "" {
		cover, coverErr := s.safeArtwork(p.ArtworkPath)
		if coverErr != nil { return Proposal{}, coverErr }
		coverHash, hashErr := fileSHA256(cover)
		if hashErr != nil || coverHash != p.ArtworkSHA { return Proposal{}, errors.New("uploaded artwork changed after the proposal was created") }
		args = append(args, "-i", cover, "-map", "0", "-map", "-0:v", "-map", "1:v:0", "-disposition:v:0", "attached_pic")
	} else {
		args = append(args, "-map", "0")
	}
	args = append(args, "-c", "copy", "-map_metadata", "0")
	if p.ArtworkPath != "" { args = append(args, "-c:v", "mjpeg", "-q:v", "2") }
	for field, value := range p.Proposed {
		args = append(args, "-metadata", metadataTag(field, filepath.Ext(target))+"="+value)
	}
	args = append(args, "-y", temp)
	cmd := exec.CommandContext(ctx, s.ffmpegPath(), args...)
	if output, runErr := cmd.CombinedOutput(); runErr != nil {
		return Proposal{}, fmt.Errorf("metadata remux failed (original retained): %w: %s", runErr, strings.TrimSpace(string(output)))
	}
	outInfo, err := os.Lstat(temp)
	if err != nil || !outInfo.Mode().IsRegular() || outInfo.Size() == 0 {
		return Proposal{}, errors.New("metadata remux did not produce a valid output file")
	}
	out, err := os.OpenFile(temp, os.O_RDWR, 0)
	if err != nil { return Proposal{}, err }
	syncErr := out.Sync()
	closeErr := out.Close()
	if syncErr != nil { return Proposal{}, syncErr }
	if closeErr != nil { return Proposal{}, closeErr }
	if err := os.Chmod(temp, os.FileMode(p.OriginalMode)); err != nil { return Proposal{}, err }

	// Detect external edits while FFmpeg was reading the source.
	currentHash, err = fileSHA256(target)
	if err != nil { return Proposal{}, err }
	if currentHash != p.OriginalSHA { return Proposal{}, ErrConflict }
	appliedHash, err := fileSHA256(temp)
	if err != nil { return Proposal{}, err }
	if err := os.Rename(temp, target); err != nil { return Proposal{}, fmt.Errorf("replace track atomically: %w", err) }
	p.AppliedSHA = appliedHash
	p.Status = "applied"
	if err := s.saveProposal(p); err != nil {
		// If the manifest cannot be persisted, put the original back rather than
		// leave a changed file with no durable rollback record.
		if restoreErr := copyAtomic(backup, target, os.FileMode(p.OriginalMode)); restoreErr != nil {
			keepBackup = true
			return Proposal{}, fmt.Errorf("save repair state: %v; emergency restore failed: %w", err, restoreErr)
		}
		return Proposal{}, fmt.Errorf("save repair state; original restored: %w", err)
	}
	keepBackup = true
	return p, nil
}

func (s Service) applyFolderArtwork(ctx context.Context, p Proposal, trackTarget string) (Proposal,error) {
	target, err := s.safeFolderArtworkTarget(p.Path,p.ArtworkTargetPath)
	if err != nil { return Proposal{}, err }
	if p.ArtworkHadOriginal {
		currentCoverHash, hashErr := fileSHA256(target)
		if hashErr != nil || currentCoverHash != p.ArtworkOriginalSHA { return Proposal{}, ErrConflict }
	} else if _, statErr := os.Lstat(target); statErr == nil {
		return Proposal{}, ErrConflict
	} else if !os.IsNotExist(statErr) { return Proposal{}, statErr }
	cover, err := s.safeArtwork(p.ArtworkPath)
	if err != nil { return Proposal{}, err }
	coverHash, err := fileSHA256(cover)
	if err != nil || coverHash != p.ArtworkSHA { return Proposal{}, errors.New("uploaded artwork changed after the proposal was created") }
	backupPath := ""
	keepBackup := false
	if p.ArtworkHadOriginal {
		backupDir, dirErr := s.ensurePrivateDir(filepath.Join("metadata-repairs","backups"))
		if dirErr != nil { return Proposal{}, dirErr }
		backupPath = filepath.Join(backupDir,p.ID+".cover"+filepath.Ext(target))
		if err := copyExclusive(target,backupPath,0600); err != nil { return Proposal{}, fmt.Errorf("create original artwork backup: %w",err) }
		backupHash, hashErr := fileSHA256(backupPath)
		if hashErr != nil || backupHash != p.ArtworkOriginalSHA { _=os.Remove(backupPath); return Proposal{}, errors.New("original artwork backup failed integrity verification") }
		p.BackupPath = backupPath
	}
	defer func() { if !keepBackup && backupPath!="" { _=os.Remove(backupPath) } }()
	ext := filepath.Ext(target)
	temp := filepath.Join(filepath.Dir(target),"."+strings.TrimSuffix(filepath.Base(target),ext)+".repair-"+p.ID+".jpg")
	if _, err := os.Lstat(temp); err == nil { return Proposal{}, errors.New("artwork temporary output already exists") } else if !os.IsNotExist(err) { return Proposal{}, err }
	defer os.Remove(temp)
	cmd := exec.CommandContext(ctx,s.ffmpegPath(),"-nostdin","-v","error","-i",cover,"-frames:v","1","-c:v","mjpeg","-q:v","2","-y",temp)
	if output, runErr := cmd.CombinedOutput(); runErr != nil { return Proposal{}, fmt.Errorf("folder artwork conversion failed (original retained): %w: %s",runErr,strings.TrimSpace(string(output))) }
	outInfo, err := os.Lstat(temp)
	if err != nil || !outInfo.Mode().IsRegular() || outInfo.Size()==0 { return Proposal{}, errors.New("folder artwork conversion did not produce a valid image") }
	probeCtx,cancel := context.WithTimeout(ctx,5*time.Second)
	defer cancel()
	probe := exec.CommandContext(probeCtx,s.ffprobePath(),"-v","error","-select_streams","v:0","-show_entries","stream=width,height","-of","json",temp)
	output, err := probe.Output()
	var dimensions struct { Streams []struct { Width int `json:"width"`; Height int `json:"height"` } `json:"streams"` }
	if err != nil || json.Unmarshal(output,&dimensions)!=nil || len(dimensions.Streams)==0 || dimensions.Streams[0].Width<1 || dimensions.Streams[0].Height<1 { return Proposal{}, errors.New("converted folder artwork failed image validation") }
	file, err := os.OpenFile(temp,os.O_RDWR,0)
	if err != nil { return Proposal{}, err }
	syncErr:=file.Sync(); closeErr:=file.Close()
	if syncErr!=nil { return Proposal{},syncErr }; if closeErr!=nil { return Proposal{},closeErr }
	mode:=os.FileMode(0644)
	if p.ArtworkHadOriginal { mode=os.FileMode(p.ArtworkOriginalMode) }
	if err:=os.Chmod(temp,mode); err!=nil { return Proposal{},err }
	trackHash, err := fileSHA256(trackTarget)
	if err != nil || trackHash != p.OriginalSHA { return Proposal{}, ErrConflict }
	if p.ArtworkHadOriginal {
		currentCoverHash, hashErr := fileSHA256(target)
		if hashErr != nil || currentCoverHash != p.ArtworkOriginalSHA { return Proposal{}, ErrConflict }
	} else if _, statErr := os.Lstat(target); statErr == nil {
		return Proposal{}, ErrConflict
	} else if !os.IsNotExist(statErr) { return Proposal{},statErr }
	appliedHash, err := fileSHA256(temp)
	if err != nil { return Proposal{},err }
	if err := os.Rename(temp,target); err != nil { return Proposal{},fmt.Errorf("replace folder artwork atomically: %w",err) }
	p.ArtworkAppliedSHA=appliedHash
	p.AppliedSHA=p.OriginalSHA
	p.Status="applied"
	if err:=s.saveProposal(p); err!=nil {
		var restoreErr error
		if p.ArtworkHadOriginal {
			restoreErr=copyAtomic(backupPath,target,os.FileMode(p.ArtworkOriginalMode))
		} else {
			restoreErr=os.Remove(target)
			if os.IsNotExist(restoreErr) { restoreErr=nil }
		}
		if restoreErr!=nil { keepBackup=true; return Proposal{},fmt.Errorf("save artwork repair state: %v; emergency restore failed: %w",err,restoreErr) }
		return Proposal{},fmt.Errorf("save artwork repair state; original artwork restored: %w",err)
	}
	keepBackup=true
	return p,nil
}

func (s Service) Accept(id string) (Proposal, error) {
	unlock := s.lockOperations()
	defer unlock()
	p, err := s.loadProposal(id)
	if err != nil { return Proposal{}, err }
	if p.Status != "applied" { return Proposal{}, ErrState }
	target, err := s.safeTarget(p.Path)
	if err != nil { return Proposal{}, err }
	currentHash, err := fileSHA256(target)
	if err != nil { return Proposal{}, err }
	if currentHash != p.AppliedSHA { return Proposal{}, ErrConflict }
	backupDir, err := s.ensurePrivateDir(filepath.Join("metadata-repairs", "backups"))
	if err != nil { return Proposal{}, err }
	backup := filepath.Join(backupDir, p.ID+filepath.Ext(target))
	p.Status = "accepted"
	if err := s.saveProposal(p); err != nil { return Proposal{}, err }
	// Once accepted, the rollback copy is no longer needed. A failed cleanup
	// only leaves a harmless private backup behind.
	if err := os.Remove(backup); err != nil && !os.IsNotExist(err) { return p, fmt.Errorf("repair accepted but backup cleanup failed: %w", err) }
	return p, nil
}

func (s Service) acceptFolderArtwork(p Proposal, trackTarget string) (Proposal,error) {
	trackHash, err := fileSHA256(trackTarget)
	if err != nil { return Proposal{},err }
	if trackHash != p.OriginalSHA { return Proposal{},ErrConflict }
	target, err := s.safeFolderArtworkTarget(p.Path,p.ArtworkTargetPath)
	if err != nil { return Proposal{},err }
	coverHash, err := fileSHA256(target)
	if err != nil || coverHash != p.ArtworkAppliedSHA { return Proposal{},ErrConflict }
	p.Status="accepted"
	if err:=s.saveProposal(p); err!=nil { return Proposal{},err }
	if p.BackupPath!="" {
		if err:=os.Remove(p.BackupPath); err!=nil && !os.IsNotExist(err) { return p,fmt.Errorf("artwork accepted but backup cleanup failed: %w",err) }
	}
	return p,nil
}

func (s Service) Restore(id string) (Proposal, error) {
	unlock := s.lockOperations()
	defer unlock()
	p, err := s.loadProposal(id)
	if err != nil { return Proposal{}, err }
	if p.Status == "restored" { return p, nil }
	if p.Status != "applied" { return Proposal{}, ErrState }
	target, err := s.safeTarget(p.Path)
	if err != nil { return Proposal{}, err }
	if p.ArtworkMode == "folder" { return s.restoreFolderArtwork(p,target) }
	backupDir, err := s.ensurePrivateDir(filepath.Join("metadata-repairs", "backups"))
	if err != nil { return Proposal{}, err }
	backup := filepath.Join(backupDir, p.ID+filepath.Ext(target))
	currentHash, err := fileSHA256(target)
	if err != nil { return Proposal{}, err }
	if currentHash != p.AppliedSHA {
		if currentHash == p.OriginalSHA {
			p.Status = "restored"
			if err := s.saveProposal(p); err != nil { return Proposal{}, err }
			return p, nil
		}
		return Proposal{}, ErrConflict
	}
	backupInfo, err := os.Lstat(backup)
	if err != nil { return Proposal{}, fmt.Errorf("original backup unavailable: %w", err) }
	if !backupInfo.Mode().IsRegular() || backupInfo.Mode()&os.ModeSymlink != 0 { return Proposal{}, errors.New("original backup is not a regular file") }
	backupHash, err := fileSHA256(backup)
	if err != nil { return Proposal{}, fmt.Errorf("original backup unavailable: %w", err) }
	if backupHash != p.OriginalSHA { return Proposal{}, errors.New("original backup failed integrity verification") }
	if err := copyAtomic(backup, target, os.FileMode(p.OriginalMode)); err != nil { return Proposal{}, err }
	p.Status = "restored"
	if err := s.saveProposal(p); err != nil { return Proposal{}, fmt.Errorf("original restored but proposal state could not be saved: %w", err) }
	if err := os.Remove(backup); err != nil && !os.IsNotExist(err) { return p, fmt.Errorf("original restored but backup cleanup failed: %w", err) }
	return p, nil
}

func (s Service) restoreFolderArtwork(p Proposal, trackTarget string) (Proposal,error) {
	trackHash, err := fileSHA256(trackTarget)
	if err != nil { return Proposal{},err }
	if trackHash != p.OriginalSHA { return Proposal{},ErrConflict }
	target, err := s.safeFolderArtworkTarget(p.Path,p.ArtworkTargetPath)
	if err != nil { return Proposal{},err }
	currentHash, hashErr := fileSHA256(target)
	if os.IsNotExist(hashErr) && !p.ArtworkHadOriginal {
		p.Status="restored"
		if err:=s.saveProposal(p); err!=nil { return Proposal{},err }
		return p,nil
	}
	if hashErr != nil { return Proposal{},hashErr }
	if p.ArtworkHadOriginal && currentHash == p.ArtworkOriginalSHA {
		p.Status="restored"
		if err:=s.saveProposal(p); err!=nil { return Proposal{},err }
		if p.BackupPath!="" { _=os.Remove(p.BackupPath) }
		return p,nil
	}
	if currentHash != p.ArtworkAppliedSHA { return Proposal{},ErrConflict }
	if p.ArtworkHadOriginal {
		backupInfo, err := os.Lstat(p.BackupPath)
		if err != nil { return Proposal{},fmt.Errorf("original folder artwork backup unavailable: %w",err) }
		if !backupInfo.Mode().IsRegular() || backupInfo.Mode()&os.ModeSymlink != 0 { return Proposal{},errors.New("original folder artwork backup is not a regular file") }
		backupHash, err := fileSHA256(p.BackupPath)
		if err != nil || backupHash != p.ArtworkOriginalSHA { return Proposal{},errors.New("original folder artwork backup failed integrity verification") }
		if err:=copyAtomic(p.BackupPath,target,os.FileMode(p.ArtworkOriginalMode)); err!=nil { return Proposal{},err }
	} else {
		if err:=os.Remove(target); err!=nil && !os.IsNotExist(err) { return Proposal{},err }
	}
	p.Status="restored"
	if err:=s.saveProposal(p); err!=nil { return Proposal{},fmt.Errorf("folder artwork restored but proposal state could not be saved: %w",err) }
	if p.BackupPath!="" { if err:=os.Remove(p.BackupPath); err!=nil && !os.IsNotExist(err) { return p,fmt.Errorf("folder artwork restored but backup cleanup failed: %w",err) } }
	return p,nil
}

func (s Service) safeTarget(relative string) (string, error) {
	if err := s.validateRoots(); err != nil { return "", err }
	target, err := tenant.ResolveWithinRoot(s.MusicRoot, relative)
	if err != nil { return "", err }
	info, err := os.Lstat(target)
	if err != nil { return "", err }
	if !info.Mode().IsRegular() { return "", errors.New("track is no longer a regular file") }
	return target, nil
}

func (s Service) readTags(ctx context.Context, target string) (map[string]string, error) {
	cmd := exec.CommandContext(ctx, s.ffprobePath(), "-v", "error", "-show_entries", "format_tags", "-of", "json", target)
	output, err := cmd.Output()
	if err != nil { return nil, fmt.Errorf("read existing audio tags: %w", err) }
	var result probeResult
	if err := json.Unmarshal(output, &result); err != nil { return nil, fmt.Errorf("parse audio tags: %w", err) }
	tags := make(map[string]string, len(result.Format.Tags))
	for key, value := range result.Format.Tags { tags[strings.ToLower(key)] = value }
	current := make(map[string]string, len(allowedFields))
	for field := range allowedFields {
		for _, alias := range metadataTagAliases(field) {
			if value, ok := tags[strings.ToLower(alias)]; ok { current[field] = value; break }
		}
	}
	return current, nil
}

func hasCJK(value string) bool {
	for _, r := range value {
		if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) { return true }
	}
	return false
}

func parseLeadingInt(value string) int {
	part, _, _ := strings.Cut(strings.TrimSpace(value), "/")
	number, _ := strconv.Atoi(part)
	return number
}

func parseTrailingInt(value string) int {
	_, total, ok := strings.Cut(strings.TrimSpace(value), "/")
	if !ok { return 0 }
	number, _ := strconv.Atoi(total)
	return number
}

func (s Service) ffmpegPath() string { if s.FFmpeg != "" { return s.FFmpeg }; return "ffmpeg" }
func (s Service) ffprobePath() string { if s.FFprobe != "" { return s.FFprobe }; return "ffprobe" }

func (s Service) loadProposal(id string) (Proposal, error) {
	if !validID(id) { return Proposal{}, ErrNotFound }
	dir, err := s.ensurePrivateDir(filepath.Join("metadata-repairs", "proposals"))
	if err != nil { return Proposal{}, err }
	proposalPath := filepath.Join(dir, id+".json")
	info, err := os.Lstat(proposalPath)
	if err != nil { if os.IsNotExist(err) { return Proposal{}, ErrNotFound }; return Proposal{}, err }
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 { return Proposal{}, ErrNotFound }
	data, err := os.ReadFile(proposalPath)
	if err != nil { if os.IsNotExist(err) { return Proposal{}, ErrNotFound }; return Proposal{}, err }
	var p Proposal
	if err := json.Unmarshal(data, &p); err != nil { return Proposal{}, fmt.Errorf("proposal record is invalid: %w", err) }
	if p.ID != id { return Proposal{}, ErrNotFound }
	return p, nil
}

func (s Service) saveProposal(p Proposal) error {
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil { return err }
	dir, err := s.ensurePrivateDir(filepath.Join("metadata-repairs", "proposals"))
	if err != nil { return err }
	file, err := os.CreateTemp(dir, ".proposal-*.tmp")
	if err != nil { return err }
	name := file.Name()
	defer os.Remove(name)
	if err := file.Chmod(0600); err != nil { _ = file.Close(); return err }
	if _, err := file.Write(data); err != nil { _ = file.Close(); return err }
	if err := file.Sync(); err != nil { _ = file.Close(); return err }
	if err := file.Close(); err != nil { return err }
	return os.Rename(name, filepath.Join(dir, p.ID+".json"))
}

func newID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil { return "", err }
	return hex.EncodeToString(raw[:]), nil
}
func validID(id string) bool {
	if len(id) != 32 { return false }
	_, err := hex.DecodeString(id)
	return err == nil
}
func nowUTC() string { return timeNow().UTC().Format("2006-01-02T15:04:05.000000000Z") }

// timeNow is kept behind a variable so tests can make proposal timestamps deterministic.
var timeNow = func() time.Time { return time.Now() }

func fileSHA256(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil { return "", err }
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil { return "", err }
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func copyExclusive(source, destination string, mode os.FileMode) error {
	in, err := os.Open(source)
	if err != nil { return err }
	defer in.Close()
	out, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil { return err }
	_, copyErr := io.Copy(out, in)
	if copyErr == nil { copyErr = out.Sync() }
	closeErr := out.Close()
	if copyErr != nil { _ = os.Remove(destination); return copyErr }
	if closeErr != nil { _ = os.Remove(destination); return closeErr }
	return os.Chmod(destination, mode)
}

func copyAtomic(source, destination string, mode os.FileMode) error {
	temp, err := os.CreateTemp(filepath.Dir(destination), ".restore-*.tmp")
	if err != nil { return err }
	tempName := temp.Name()
	defer os.Remove(tempName)
	in, err := os.Open(source)
	if err != nil { _ = temp.Close(); return err }
	_, copyErr := io.Copy(temp, in)
	_ = in.Close()
	if copyErr == nil { copyErr = temp.Sync() }
	closeErr := temp.Close()
	if copyErr != nil { return copyErr }
	if closeErr != nil { return closeErr }
	if err := os.Chmod(tempName, mode); err != nil { return err }
	return os.Rename(tempName, destination)
}
