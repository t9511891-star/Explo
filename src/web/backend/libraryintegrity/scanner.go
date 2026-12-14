package libraryintegrity

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/bits"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
)

type Scanner struct {
	MusicRoot string
	FFprobe   string
	FPCalc    string
}

type Track struct {
	Path          string   `json:"path"`
	Title         string   `json:"title,omitempty"`
	Artist        string   `json:"artist,omitempty"`
	Album         string   `json:"album,omitempty"`
	Date          string   `json:"date,omitempty"`
	Genre         string   `json:"genre,omitempty"`
	TrackNumber   string   `json:"track_number,omitempty"`
	DiscNumber    string   `json:"disc_number,omitempty"`
	Duration      float64  `json:"duration,omitempty"`
	Size          int64    `json:"size"`
	SHA256        string   `json:"sha256"`
	ArtworkWidth int `json:"artwork_width,omitempty"`
	ArtworkHeight int `json:"artwork_height,omitempty"`
	ArtworkIssue string `json:"artwork_issue,omitempty"`
	MusicBrainzTrackID string `json:"-"`
	ISRC string `json:"-"`
	HasArtwork    bool     `json:"has_artwork"`
	MissingFields []string `json:"missing_fields,omitempty"`
}

type DuplicateGroup struct {
	Kind       string   `json:"kind"`
	Confidence float64  `json:"confidence"`
	Basis      string   `json:"basis"`
	Tracks     []Track  `json:"tracks"`
}

type Report struct {
	ScannedAt       string           `json:"scanned_at"`
	FilesScanned    int              `json:"files_scanned"`
	FilesSkipped    int              `json:"files_skipped"`
	SkippedFingerprintGroups int `json:"skipped_fingerprint_groups,omitempty"`
	ScanErrors      []string         `json:"scan_errors,omitempty"`
	MissingMetadata []Track          `json:"missing_metadata"`
	MissingArtwork  []Track          `json:"missing_artwork"`
	Duplicates      []DuplicateGroup `json:"duplicates"`
}

type artworkInfo struct {
	HasArtwork bool
	Width int
	Height int
}

type fingerprintDocument struct {
	Duration float64 `json:"duration"`
	Fingerprint []uint32 `json:"fingerprint"`
}

type probeDocument struct {
	Format struct {
		Duration string            `json:"duration"`
		Tags     map[string]string `json:"tags"`
	} `json:"format"`
	Streams []struct {
		CodecType string `json:"codec_type"`
		Width int `json:"width"`
		Height int `json:"height"`
		Disposition struct {
			AttachedPic int `json:"attached_pic"`
		} `json:"disposition"`
	} `json:"streams"`}

func (s Scanner) Scan(ctx context.Context) (Report, error) {
	root, err := s.validateRoot()
	if err != nil { return Report{}, err }
	report := Report{ScannedAt: time.Now().UTC().Format(time.RFC3339), MissingMetadata: []Track{}, MissingArtwork: []Track{}, Duplicates: []DuplicateGroup{}}
	hashGroups := map[string][]Track{}
	nearGroups := map[string][]Track{}
	folderArtworkCache := map[string]artworkInfo{}
	err = filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			report.ScanErrors = append(report.ScanErrors, filepath.ToSlash(strings.TrimPrefix(path, root+string(filepath.Separator)))+": "+walkErr.Error())
			return nil
		}
		if err := ctx.Err(); err != nil { return err }
		if path == root { return nil }
		if entry.Type()&os.ModeSymlink != 0 {
			report.FilesSkipped++
			if entry.IsDir() { return filepath.SkipDir }
			return nil
		}
		if entry.IsDir() { return nil }
		if !entry.Type().IsRegular() || !isAudio(path) {
			report.FilesSkipped++
			return nil
		}
		relative, relErr := filepath.Rel(root, path)
		if relErr != nil { return relErr }
		item, scanErr := s.inspect(ctx, root, path, filepath.ToSlash(relative), folderArtworkCache)
		if scanErr != nil {
			report.ScanErrors = append(report.ScanErrors, filepath.ToSlash(relative)+": "+scanErr.Error())
			return nil
		}
		report.FilesScanned++
		if len(item.MissingFields) > 0 { report.MissingMetadata = append(report.MissingMetadata, item) }
		if item.ArtworkIssue != "" { report.MissingArtwork = append(report.MissingArtwork, item) }
		hashGroups[item.SHA256] = append(hashGroups[item.SHA256], item)
		for _, key := range nearDuplicateKeys(item) { nearGroups[key] = append(nearGroups[key], item) }
		return nil
	})
	if err != nil { return Report{}, err }
	if err := ctx.Err(); err != nil { return Report{}, err }
	for _, tracks := range hashGroups {
		if len(tracks) > 1 {
			report.Duplicates = append(report.Duplicates, DuplicateGroup{Kind:"exact", Confidence:1, Basis:"sha256", Tracks:tracks})
		}
	}
	fingerprints := map[string][]uint32{}
	fingerprintFailures := map[string]bool{}
	seenDuplicateGroups := map[string]bool{}
	for _, tracks := range nearGroups {
		for _, cluster := range durationClusters(tracks, 15.0) {
			filtered := make([]Track, 0, len(cluster))
			seenHashes := map[string]bool{}
			for _, track := range cluster { if !seenHashes[track.SHA256] { seenHashes[track.SHA256] = true; filtered = append(filtered, track) } }
			if len(filtered) < 2 { continue }
			if len(filtered) > 100 { report.SkippedFingerprintGroups++; continue }
			matched := make([]Track, 0, len(filtered))
			bestScore := 0.0
			for i := 0; i < len(filtered); i++ {
				for j := i+1; j < len(filtered); j++ {
					left, okLeft := fingerprints[filtered[i].Path]
					if !okLeft && !fingerprintFailures[filtered[i].Path] { left, _ = s.audioFingerprint(ctx, filepath.Join(root, filepath.FromSlash(filtered[i].Path))); fingerprints[filtered[i].Path] = left; fingerprintFailures[filtered[i].Path] = len(left)==0 }
					right, okRight := fingerprints[filtered[j].Path]
					if !okRight && !fingerprintFailures[filtered[j].Path] { right, _ = s.audioFingerprint(ctx, filepath.Join(root, filepath.FromSlash(filtered[j].Path))); fingerprints[filtered[j].Path] = right; fingerprintFailures[filtered[j].Path] = len(right)==0 }
					if len(left)>0 && len(right)>0 {
						score := fingerprintSimilarity(left,right)
						if score >= 0.86 { if len(matched)==0 { matched=append(matched,filtered[i]) }; matched=append(matched,filtered[j]); if score>bestScore { bestScore=score } }
					}
				}
			}
			if len(matched)>1 {
				unique := map[string]bool{}; groupTracks := make([]Track,0,len(matched)); for _, track := range matched { if !unique[track.Path] { unique[track.Path]=true; groupTracks=append(groupTracks,track) } }; sort.Slice(groupTracks,func(i,j int) bool { return groupTracks[i].Path < groupTracks[j].Path })
				group := DuplicateGroup{Kind:"fingerprint", Confidence:bestScore, Basis:"Chromaprint audio fingerprint similarity", Tracks:groupTracks}
				key := duplicateGroupKey(group)
				if !seenDuplicateGroups[key] { seenDuplicateGroups[key]=true; report.Duplicates = append(report.Duplicates,group) }
			} else {
				fingerprintUnavailable := false; for _, track := range filtered { if fingerprintFailures[track.Path] { fingerprintUnavailable=true; break } }
				if fingerprintUnavailable {
					group := DuplicateGroup{Kind:"possible", Confidence:0.65, Basis:"matching normalized title, artist, ISRC or MusicBrainz recording ID and duration within 15 seconds; one or more audio fingerprints could not be calculated", Tracks:filtered}
					key := duplicateGroupKey(group)
					if !seenDuplicateGroups[key] { seenDuplicateGroups[key]=true; report.Duplicates = append(report.Duplicates,group) }
				}
			}
		}
	}
	if err := ctx.Err(); err != nil { return Report{}, err }
	sort.Slice(report.MissingMetadata, func(i,j int) bool { return report.MissingMetadata[i].Path < report.MissingMetadata[j].Path })
	sort.Slice(report.MissingArtwork, func(i,j int) bool { return report.MissingArtwork[i].Path < report.MissingArtwork[j].Path })
	sort.Slice(report.Duplicates, func(i,j int) bool {
		if report.Duplicates[i].Kind != report.Duplicates[j].Kind { return report.Duplicates[i].Kind < report.Duplicates[j].Kind }
		return duplicateGroupKey(report.Duplicates[i]) < duplicateGroupKey(report.Duplicates[j])
	})
	return report, nil
}

func (s Scanner) validateRoot() (string, error) {
	if !filepath.IsAbs(s.MusicRoot) { return "", errors.New("tenant music root must be an absolute path") }
	absolute, err := filepath.Abs(s.MusicRoot)
	if err != nil { return "", err }
	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil { return "", fmt.Errorf("resolve tenant music root: %w", err) }
	if resolved != absolute { return "", errors.New("tenant music root must be canonical and must not be a symlink") }
	info, err := os.Stat(absolute)
	if err != nil || !info.IsDir() { return "", errors.New("tenant music root is not a directory") }
	return absolute, nil
}

func (s Scanner) inspect(ctx context.Context, root, path, relative string, folderArtworkCache map[string]artworkInfo) (Track, error) {
	info, err := os.Lstat(path)
	if err != nil { return Track{}, err }
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 { return Track{}, errors.New("not a regular audio file") }
	hash, err := hashFile(path)
	if err != nil { return Track{}, err }
	cmd := exec.CommandContext(ctx, s.ffprobePath(), "-v", "error", "-show_entries", "format=duration:format_tags:stream=codec_type,width,height:stream_disposition=attached_pic", "-of", "json", path)
	output, err := cmd.Output()
	if err != nil { return Track{}, fmt.Errorf("read audio metadata: %w", err) }
	var probe probeDocument
	if err := json.Unmarshal(output, &probe); err != nil { return Track{}, fmt.Errorf("parse audio metadata: %w", err) }
	tags := map[string]string{}
	for key, value := range probe.Format.Tags { tags[strings.ToLower(key)] = strings.TrimSpace(value) }
	item := Track{Path:relative, Title:firstTag(tags,"title"), Artist:firstTag(tags,"artist","album_artist","albumartist"), Album:firstTag(tags,"album"), Date:firstTag(tags,"date","originaldate","original_date","year"), Genre:firstTag(tags,"genre"), TrackNumber:firstTag(tags,"track","tracknumber"), DiscNumber:firstTag(tags,"disc","discnumber"), Size:info.Size(), SHA256:hash, MusicBrainzTrackID:firstTag(tags,"musicbrainz track id","musicbrainz_track_id","musicbrainz_trackid"), ISRC:firstTag(tags,"isrc","tsrc")}
	if duration, parseErr := fmt.Sscanf(probe.Format.Duration, "%f", &item.Duration); parseErr != nil || duration != 1 { item.Duration = 0 }
	for field, value := range map[string]string{"title":item.Title,"artist":item.Artist,"album":item.Album,"date":item.Date,"genre":item.Genre,"track":item.TrackNumber,"disc":item.DiscNumber} {
		if value == "" { item.MissingFields = append(item.MissingFields, field) }
	}
	sort.Strings(item.MissingFields)
	for _, stream := range probe.Streams {
		if stream.CodecType == "video" && stream.Disposition.AttachedPic == 1 {
			item.HasArtwork = true
			item.ArtworkWidth, item.ArtworkHeight = stream.Width, stream.Height
			break
		}
	}
	if !item.HasArtwork {
		dir := filepath.Dir(path)
		info, ok := folderArtworkCache[dir]
		if !ok { info = s.findFolderArtwork(ctx,root,dir); folderArtworkCache[dir] = info }
		item.HasArtwork, item.ArtworkWidth, item.ArtworkHeight = info.HasArtwork, info.Width, info.Height
	}
	if !item.HasArtwork {
		item.ArtworkIssue = "missing"
	} else if item.ArtworkWidth < 1 || item.ArtworkHeight < 1 {
		item.ArtworkIssue = "unreadable"
	} else if item.ArtworkWidth < 500 || item.ArtworkHeight < 500 {
		item.ArtworkIssue = "low_resolution"
	}
	return item, nil
}

func (s Scanner) ffprobePath() string { if strings.TrimSpace(s.FFprobe) != "" { return s.FFprobe }; return "ffprobe" }

func isAudio(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp3",".flac",".m4a",".m4b",".mp4",".aac",".mp2",".ogg",".oga",".opus",".wav",".aiff",".aif",".ape",".wv",".mpc",".wma",".dsf",".dff": return true
	default: return false
	}
}

func firstTag(tags map[string]string, keys ...string) string {
	for _, key := range keys { if value := strings.TrimSpace(tags[key]); value != "" { return value } }
	return ""
}

func (s Scanner) findFolderArtwork(ctx context.Context, root, dir string) artworkInfo {
	rel, err := filepath.Rel(root, dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) { return artworkInfo{} }
	entries, err := os.ReadDir(dir)
	if err != nil { return artworkInfo{} }
	names := []string{"cover.jpg","cover.jpeg","cover.png","folder.jpg","folder.jpeg","folder.png","front.jpg","front.jpeg","front.png","album.jpg","album.jpeg","album.png","cover.webp","folder.webp","front.webp","album.webp"}
	for _, wanted := range names {
		for _, entry := range entries {
			if !strings.EqualFold(entry.Name(),wanted) { continue }
			if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 { continue }
			info, statErr := entry.Info()
			if statErr != nil || !info.Mode().IsRegular() || info.Size()==0 { continue }
			path := filepath.Join(dir,entry.Name())
			probe := exec.CommandContext(ctx,s.ffprobePath(),"-v","error","-select_streams","v:0","-show_entries","stream=width,height","-of","json",path)
			output, probeErr := probe.Output()
			var dimensions struct { Streams []struct { Width int `json:"width"`; Height int `json:"height"` } `json:"streams"` }
			if probeErr == nil && json.Unmarshal(output,&dimensions) == nil && len(dimensions.Streams)>0 {
				return artworkInfo{HasArtwork:true,Width:dimensions.Streams[0].Width,Height:dimensions.Streams[0].Height}
			}
			return artworkInfo{}
		}
	}
	return artworkInfo{}
}

func hashFile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil { return "", err }
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil { return "", err }
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func normalize(value string) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToLower(strings.TrimSpace(value)) {
		if unicode.IsLetter(r) || unicode.IsNumber(r) { b.WriteRune(r); space = false } else if !space && b.Len() > 0 { b.WriteByte(' '); space = true }
	}
	return strings.TrimSpace(b.String())
}

func nearDuplicateKeys(track Track) []string {
	var keys []string
	if track.MusicBrainzTrackID != "" { keys = append(keys,"mbid:"+strings.ToLower(track.MusicBrainzTrackID)) }
	if track.ISRC != "" { keys = append(keys,"isrc:"+strings.ToLower(strings.ReplaceAll(track.ISRC,"-",""))) }
	title, artist := normalize(track.Title), normalize(track.Artist)
	if title != "" && track.Duration > 0 { keys = append(keys,"title:"+title) }
	if title != "" && artist != "" && track.Duration > 0 { keys = append(keys,"track:"+title+"|"+artist) }
	return keys
}

func duplicateGroupKey(group DuplicateGroup) string {
	paths:=make([]string,0,len(group.Tracks))
	for _,track:=range group.Tracks { paths=append(paths,track.Path) }
	sort.Strings(paths)
	return group.Kind+"|"+strings.Join(paths,"\x00")
}

func durationClusters(tracks []Track, tolerance float64) [][]Track {
	sort.Slice(tracks, func(i,j int) bool {
		if tracks[i].Duration != tracks[j].Duration { return tracks[i].Duration < tracks[j].Duration }
		return tracks[i].Path < tracks[j].Path
	})
	parent := make([]int,len(tracks))
	for i := range parent { parent[i]=i }
	var find func(int) int
	find = func(x int) int { if parent[x]!=x { parent[x]=find(parent[x]) }; return parent[x] }
	union := func(a,b int) { ra,rb:=find(a),find(b); if ra!=rb { parent[rb]=ra } }
	for i:=range tracks {
		for j:=i+1; j<len(tracks) && tracks[j].Duration-tracks[i].Duration<=tolerance; j++ { union(i,j) }
	}
	groupsByRoot:=map[int][]Track{}
	for i,track:=range tracks { root:=find(i); groupsByRoot[root]=append(groupsByRoot[root],track) }
	groups:=make([][]Track,0,len(groupsByRoot))
	for _,group:=range groupsByRoot { if len(group)>1 { groups=append(groups,group) } }
	return groups
}


func (s Scanner) audioFingerprint(ctx context.Context, path string) ([]uint32, error) {
	cmd := exec.CommandContext(ctx, s.fpcalcPath(), "-raw", "-json", "-length", "120", path)
	output, err := cmd.Output()
	if err != nil { return nil, fmt.Errorf("calculate audio fingerprint: %w", err) }
	var result fingerprintDocument
	if err := json.Unmarshal(output, &result); err != nil { return nil, fmt.Errorf("parse audio fingerprint: %w", err) }
	if len(result.Fingerprint) < 20 { return nil, errors.New("audio fingerprint is too short") }
	return result.Fingerprint, nil
}

func (s Scanner) fpcalcPath() string {
	if strings.TrimSpace(s.FPCalc) != "" { return s.FPCalc }
	return "fpcalc"
}

func fingerprintSimilarity(a, b []uint32) float64 {
	if len(a) < 20 || len(b) < 20 { return 0 }
	best := 0.0
	for offset := -8; offset <= 8; offset++ {
		matches, compared := 0.0, 0
		for i := range a {
			j := i + offset
			if j < 0 || j >= len(b) { continue }
			matches += 1.0 - float64(bits.OnesCount32(a[i]^b[j]))/32.0
			compared++
		}
		if compared >= 20 {
			score := matches/float64(compared)
			if score > best { best = score }
		}
	}
	return best
}
