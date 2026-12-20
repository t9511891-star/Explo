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
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"explo/src/audioformats"
	"unicode"
)

type Scanner struct {
	MusicRoot string
	FFprobe   string
	FPCalc    string
}

type Track struct {
	ID            int64    `json:"id,omitempty"`
	Path          string   `json:"path"`
	Title         string   `json:"title,omitempty"`
	OriginalTitle string   `json:"original_title,omitempty"`
	TitleRomanized string  `json:"title_romanized,omitempty"`
	Artist        string   `json:"artist,omitempty"`
	AlbumArtist   string   `json:"album_artist,omitempty"`
	Album         string   `json:"album,omitempty"`
	ArtistCreditReviewReason string `json:"artist_credit_review_reason,omitempty"`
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
	ArtistCreditIssues []Track       `json:"artist_credit_issues"`
	RomanisationNeeded []Track       `json:"romanisation_needed"`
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
	scanStarted := time.Now()
	root, err := s.validateRoot()
	if err != nil { return Report{}, err }
	report := Report{ScannedAt: time.Now().UTC().Format(time.RFC3339), MissingMetadata: []Track{}, MissingArtwork: []Track{}, ArtistCreditIssues: []Track{}, RomanisationNeeded: []Track{}, Duplicates: []DuplicateGroup{}}
	hashGroups := map[string][]Track{}
	nearGroups := map[string][]Track{}
	folderArtworkCache := map[string]artworkInfo{}
	files, skipped, traversalErrors, walkErr := audioformats.WalkAudioFiles(ctx, root)
	if walkErr != nil { return Report{}, walkErr }
	report.FilesSkipped = skipped
	report.ScanErrors = append(report.ScanErrors, traversalErrors...)
	slog.Info("library integrity scan traversal completed", "candidate_files", len(files), "skipped_files", skipped, "traversal_errors", len(traversalErrors), "elapsed", time.Since(scanStarted))
	logIntegrityMemory("after traversal")
	for _, path := range files {
		if err := ctx.Err(); err != nil { return Report{}, err }
		relative, relErr := filepath.Rel(root, path)
		if relErr != nil { return Report{}, relErr }
		item, scanErr := s.inspect(ctx, root, path, filepath.ToSlash(relative), folderArtworkCache)
		if scanErr != nil {
			report.ScanErrors = append(report.ScanErrors, filepath.ToSlash(relative)+": "+scanErr.Error())
			continue
		}
		report.FilesScanned++
		if report.FilesScanned%500 == 0 {
			slog.Info("library integrity scan progress", "inspected_files", report.FilesScanned, "candidate_files", len(files), "scan_errors", len(report.ScanErrors), "elapsed", time.Since(scanStarted))
		}
		if len(item.MissingFields) > 0 { report.MissingMetadata = append(report.MissingMetadata, item) }
		if item.ArtworkIssue != "" { report.MissingArtwork = append(report.MissingArtwork, item) }
		if item.TitleRomanized == "" {
			if item.OriginalTitle != "" && hasNonLatinLetters(item.OriginalTitle) {
				report.RomanisationNeeded = append(report.RomanisationNeeded, item)
			} else if item.OriginalTitle == "" && hasNonLatinLetters(item.Title) && !hasLatinLetters(item.Title) {
				// A mixed-script title may already contain a readable provider suffix.
				// Without a separate original-title tag, do not mislabel it as missing.
				report.RomanisationNeeded = append(report.RomanisationNeeded, item)
			}
		}
		hashGroups[item.SHA256] = append(hashGroups[item.SHA256], item)
		for _, key := range nearDuplicateKeys(item) { nearGroups[key] = append(nearGroups[key], item) }
	}
	if err := ctx.Err(); err != nil { return Report{}, err }
	slog.Info("library integrity scan inspection completed", "inspected_files", report.FilesScanned, "hash_groups", len(hashGroups), "near_duplicate_buckets", len(nearGroups), "missing_metadata", len(report.MissingMetadata), "missing_artwork", len(report.MissingArtwork), "romanisation_needed", len(report.RomanisationNeeded), "scan_errors", len(report.ScanErrors), "elapsed", time.Since(scanStarted))
	logIntegrityMemory("after inspection")
	for _, tracks := range hashGroups {
		if len(tracks) > 1 {
			report.Duplicates = append(report.Duplicates, DuplicateGroup{Kind:"exact", Confidence:1, Basis:"sha256", Tracks:tracks})
		}
	}
	fingerprints := map[string][]uint32{}
	fingerprintLoaded := map[string]bool{}
	fingerprintStarted := time.Now()
	fingerprintGroups := 0
	fingerprintTracks := 0
	fingerprintFailures := 0
	slog.Info("library integrity fingerprint analysis started", "candidate_buckets", len(nearGroups), "elapsed", time.Since(scanStarted))
	seenDuplicateGroups := map[string]bool{}
	skippedClusters := map[string]bool{}
	for _, tracks := range nearGroups {
		fingerprintGroups++
		for _, cluster := range durationClusters(tracks, 15.0) {
			filtered := make([]Track, 0, len(cluster))
			seenHashes := map[string]bool{}
			for _, track := range cluster {
				if !seenHashes[track.SHA256] {
					seenHashes[track.SHA256] = true
					filtered = append(filtered, track)
				}
			}
			if len(filtered) < 2 {
				continue
			}
			clusterKey := duplicateGroupKey(DuplicateGroup{Kind: "candidate", Tracks: filtered})
			if len(filtered) > 100 {
				if !skippedClusters[clusterKey] {
					report.SkippedFingerprintGroups++
					skippedClusters[clusterKey] = true
				}
				continue
			}

			for _, track := range filtered {
				if fingerprintLoaded[track.Path] {
					continue
				}
				fingerprintLoaded[track.Path] = true
				fingerprint, fingerprintErr := s.audioFingerprint(ctx, filepath.Join(root, filepath.FromSlash(track.Path)))
				fingerprintTracks++
				if fingerprintErr == nil {
					fingerprints[track.Path] = fingerprint
				} else {
					fingerprintFailures++
				}
				if fingerprintTracks%100 == 0 {
					slog.Info("library integrity fingerprint progress", "candidate_buckets", len(nearGroups), "processed_buckets", fingerprintGroups, "fingerprinted_tracks", fingerprintTracks, "fingerprint_failures", fingerprintFailures, "elapsed", time.Since(fingerprintStarted))
				}
			}

			verifiedEdges := make([]componentEdge, 0)
			possibleEdges := make([]componentEdge, 0)
			for i := 0; i < len(filtered); i++ {
				for j := i + 1; j < len(filtered); j++ {
					left, leftOK := fingerprints[filtered[i].Path]
					right, rightOK := fingerprints[filtered[j].Path]
					if leftOK && rightOK {
						score := fingerprintSimilarity(left, right)
						if score >= 0.86 {
							verifiedEdges = append(verifiedEdges, componentEdge{left: i, right: j, score: score})
						}
					} else if sameRecordingMetadata(filtered[i], filtered[j]) {
						possibleEdges = append(possibleEdges, componentEdge{left: i, right: j, score: 0.65})
					}
				}
			}

			for _, component := range edgeComponents(len(filtered), verifiedEdges) {
				if len(component) < 2 {
					continue
				}
				componentTracks := make([]Track, 0, len(component))
				inComponent := make(map[int]bool, len(component))
				for _, index := range component {
					componentTracks = append(componentTracks, filtered[index])
					inComponent[index] = true
				}
				confidence := 1.0
				for _, edge := range verifiedEdges {
					if inComponent[edge.left] && inComponent[edge.right] && edge.score < confidence {
						confidence = edge.score
					}
				}
				sort.Slice(componentTracks, func(i, j int) bool { return componentTracks[i].Path < componentTracks[j].Path })
				group := DuplicateGroup{Kind: "fingerprint", Confidence: confidence, Basis: "Chromaprint audio fingerprint similarity; every track is connected by verified matching fingerprint evidence", Tracks: componentTracks}
				key := duplicateGroupKey(group)
				if !seenDuplicateGroups[key] {
					seenDuplicateGroups[key] = true
					report.Duplicates = append(report.Duplicates, group)
				}
			}

			for _, component := range edgeComponents(len(filtered), possibleEdges) {
				if len(component) < 2 {
					continue
				}
				componentTracks := make([]Track, 0, len(component))
				for _, index := range component {
					componentTracks = append(componentTracks, filtered[index])
				}
				sort.Slice(componentTracks, func(i, j int) bool { return componentTracks[i].Path < componentTracks[j].Path })
				group := DuplicateGroup{Kind: "possible", Confidence: 0.65, Basis: "matching normalized title and artist, ISRC, or MusicBrainz recording ID with duration within 15 seconds; audio fingerprint could not be calculated for at least one track", Tracks: componentTracks}
				key := duplicateGroupKey(group)
				if !seenDuplicateGroups[key] {
					seenDuplicateGroups[key] = true
					report.Duplicates = append(report.Duplicates, group)
				}
			}
		}
	}
	slog.Info("library integrity fingerprint analysis completed", "candidate_buckets", len(nearGroups), "processed_buckets", fingerprintGroups, "fingerprinted_tracks", fingerprintTracks, "fingerprint_failures", fingerprintFailures, "elapsed", time.Since(fingerprintStarted))
	logIntegrityMemory("after fingerprint analysis")
	if err := ctx.Err(); err != nil { return Report{}, err }
	sort.Slice(report.MissingMetadata, func(i,j int) bool { return report.MissingMetadata[i].Path < report.MissingMetadata[j].Path })
	sort.Slice(report.MissingArtwork, func(i,j int) bool { return report.MissingArtwork[i].Path < report.MissingArtwork[j].Path })
	sort.Slice(report.RomanisationNeeded, func(i,j int) bool { return report.RomanisationNeeded[i].Path < report.RomanisationNeeded[j].Path })
	sort.Slice(report.Duplicates, func(i,j int) bool {
		if report.Duplicates[i].Kind != report.Duplicates[j].Kind { return report.Duplicates[i].Kind < report.Duplicates[j].Kind }
		return duplicateGroupKey(report.Duplicates[i]) < duplicateGroupKey(report.Duplicates[j])
	})
	slog.Info("library integrity scan completed", "inspected_files", report.FilesScanned, "duplicate_groups", len(report.Duplicates), "elapsed", time.Since(scanStarted))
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
	inspectStarted := time.Now()
	info, err := os.Lstat(path)
	if err != nil { return Track{}, err }
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 { return Track{}, errors.New("not a regular audio file") }
	hashStarted := time.Now()
	hash, err := hashFile(path)
	if err != nil { return Track{}, err }
	hashElapsed := time.Since(hashStarted)
	probeStarted := time.Now()
	cmd := exec.CommandContext(ctx, s.ffprobePath(), "-v", "error", "-show_entries", "format=duration:format_tags:stream=codec_type,width,height:stream_disposition=attached_pic", "-of", "json", path)
	output, err := cmd.Output()
	if err != nil { return Track{}, fmt.Errorf("read audio metadata: %w", err) }
	probeElapsed := time.Since(probeStarted)
	var probe probeDocument
	if err := json.Unmarshal(output, &probe); err != nil { return Track{}, fmt.Errorf("parse audio metadata: %w", err) }
	hasAudioStream := false
	for _, stream := range probe.Streams {
		if stream.CodecType == "audio" {
			hasAudioStream = true
			break
		}
	}
	if !hasAudioStream { return Track{}, errors.New("ffprobe did not find an audio stream") }
	tags := map[string]string{}
	for key, value := range probe.Format.Tags { tags[strings.ToLower(key)] = strings.TrimSpace(value) }
	item := Track{Path:relative, Title:firstTag(tags,"title"), OriginalTitle:firstTag(tags,"originaltitle","original_title"), TitleRomanized:firstTag(tags,"titleromanized","title_romanized","title romanized"), Artist:firstTag(tags,"artist","album_artist","albumartist"), Album:firstTag(tags,"album"), Date:firstTag(tags,"date","originaldate","original_date","year"), Genre:firstTag(tags,"genre"), TrackNumber:firstTag(tags,"track","tracknumber"), DiscNumber:firstTag(tags,"disc","discnumber"), Size:info.Size(), SHA256:hash, MusicBrainzTrackID:firstTag(tags,"musicbrainz track id","musicbrainz_track_id","musicbrainz_trackid"), ISRC:firstTag(tags,"isrc","tsrc")}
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
	if elapsed := time.Since(inspectStarted); elapsed >= 5*time.Second {
		slog.Warn("library integrity track inspection was slow", "path", relative, "file_size", info.Size(), "hash_elapsed", hashElapsed, "ffprobe_elapsed", probeElapsed, "total_elapsed", elapsed)
	}
	return item, nil
}

func logIntegrityMemory(stage string) {
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	slog.Info("library integrity memory snapshot", "stage", stage, "heap_alloc_bytes", stats.HeapAlloc, "heap_in_use_bytes", stats.HeapInuse, "heap_sys_bytes", stats.HeapSys, "total_alloc_bytes", stats.TotalAlloc, "gc_cycles", stats.NumGC)
}

func (s Scanner) ffprobePath() string { if strings.TrimSpace(s.FFprobe) != "" { return s.FFprobe }; return "ffprobe" }


// hasNonLatinLetters detects titles whose letters use a non-Latin script.
 // It deliberately does not infer a reading or generate a romanisation.
func hasNonLatinLetters(value string) bool {
	for _, r := range value {
		if unicode.IsLetter(r) && !unicode.In(r, unicode.Latin) {
			return true
		}
	}
	return false
}

func hasLatinLetters(value string) bool {
	for _, r := range value {
		if unicode.IsLetter(r) && unicode.In(r, unicode.Latin) {
			return true
		}
	}
	return false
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
			continue
		}
	}
	return artworkInfo{}
}

func hashFile(path string) (result string, retErr error) {
	file, err := os.Open(path)
	if err != nil { return "", err }
	defer func() { if closeErr := file.Close(); closeErr != nil { retErr = errors.Join(retErr, fmt.Errorf("close file after hashing: %w", closeErr)) } }()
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
	// Group by the full recording identity. A title-only bucket makes common
	// titles (for example "Intro" or "Outro") join unrelated artists into one
	// enormous duration graph, causing quadratic work during an integrity scan.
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
	if len(tracks) < 2 {
		return nil
	}
	sort.Slice(tracks, func(i, j int) bool {
		if tracks[i].Duration != tracks[j].Duration {
			return tracks[i].Duration < tracks[j].Duration
		}
		return tracks[i].Path < tracks[j].Path
	})

	// The candidate graph connects every pair whose duration difference is at
	// most tolerance. After sorting, its connected components are contiguous
	// runs where each adjacent duration gap is within tolerance. This is
	// equivalent to the former pairwise union, but O(n log n) rather than O(n²).
	groups := make([][]Track, 0)
	current := make([]Track, 0)
	for _, track := range tracks {
		if len(current) > 0 && track.Duration-current[len(current)-1].Duration > tolerance {
			if len(current) > 1 {
				groups = append(groups, current)
			}
			current = nil
		}
		current = append(current, track)
	}
	if len(current) > 1 {
		groups = append(groups, current)
	}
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

type componentEdge struct {
	left  int
	right int
	score float64
}

func edgeComponents(size int, edges []componentEdge) [][]int {
	parent := make([]int, size)
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(value int) int {
		if parent[value] != value {
			parent[value] = find(parent[value])
		}
		return parent[value]
	}
	for _, edge := range edges {
		left, right := find(edge.left), find(edge.right)
		if left != right {
			parent[right] = left
		}
	}
	groups := make(map[int][]int)
	for i := 0; i < size; i++ {
		root := find(i)
		groups[root] = append(groups[root], i)
	}
	components := make([][]int, 0, len(groups))
	for _, component := range groups {
		if len(component) > 1 {
			components = append(components, component)
		}
	}
	sort.Slice(components, func(i, j int) bool {
		return components[i][0] < components[j][0]
	})
	return components
}

func sameRecordingMetadata(a, b Track) bool {
	if a.Duration <= 0 || b.Duration <= 0 || absFloat(a.Duration-b.Duration) > 15 {
		return false
	}
	if a.MusicBrainzTrackID != "" && strings.EqualFold(a.MusicBrainzTrackID, b.MusicBrainzTrackID) {
		return true
	}
	normalizeISRC := func(value string) string {
		return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(value), "-", ""))
	}
	if isrc := normalizeISRC(a.ISRC); isrc != "" && isrc == normalizeISRC(b.ISRC) {
		return true
	}
	return normalize(a.Title) != "" &&
		normalize(a.Title) == normalize(b.Title) &&
		normalize(a.Artist) != "" &&
		normalize(a.Artist) == normalize(b.Artist)
}

func absFloat(value float64) float64 {
	if value < 0 {
		return -value
	}
	return value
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
