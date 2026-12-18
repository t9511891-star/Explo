package libraryintegrity

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScanFindsMissingMetadataArtworkAndExactDuplicates(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root,"music")
	if err := os.MkdirAll(filepath.Join(data,"Artist","Album"),0700); err != nil { t.Fatal(err) }
	audio := filepath.Join(data,"Artist","Album","song.mp3")
	if err := os.WriteFile(audio,[]byte("identical audio"),0600); err != nil { t.Fatal(err) }
	if err := os.MkdirAll(filepath.Join(data,"copy"),0700); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(data,"copy","song-copy.mp3"),[]byte("identical audio"),0600); err != nil { t.Fatal(err) }
	ffprobe := filepath.Join(root,"ffprobe")
	script := "#!/bin/sh\nprintf '%s' '{\"format\":{\"duration\":\"180.0\",\"tags\":{\"title\":\"Song\",\"artist\":\"Artist\",\"album\":\"Album\"}},\"streams\":[{\"codec_type\":\"audio\",\"disposition\":{\"attached_pic\":0}}]}'\n"
	if err := os.WriteFile(ffprobe,[]byte(script),0700); err != nil { t.Fatal(err) }
	report, err := (Scanner{MusicRoot:data,FFprobe:ffprobe}).Scan(context.Background())
	if err != nil { t.Fatal(err) }
	if report.FilesScanned != 2 { t.Fatalf("expected 2 files scanned, got %d",report.FilesScanned) }
	if len(report.MissingMetadata)!=2 || len(report.MissingMetadata[0].MissingFields)<4 { t.Fatalf("expected optional metadata gaps to be reported, got %#v",report.MissingMetadata) }
	if report.MissingMetadata[0].MissingFields[0] != "date" { t.Fatalf("expected stable sorted metadata fields, got %#v",report.MissingMetadata[0].MissingFields) }
	if len(report.Duplicates) != 1 || report.Duplicates[0].Kind != "exact" { t.Fatalf("expected exact duplicate group, got %#v",report.Duplicates) }
	if len(report.MissingArtwork) != 2 { t.Fatalf("expected missing artwork findings, got %d",len(report.MissingArtwork)) }
}

func TestScanRejectsSymlinkRootAndSkipsSymlinkFiles(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root,"real")
	if err := os.Mkdir(real,0700); err != nil { t.Fatal(err) }
	link := filepath.Join(root,"link")
	if err := os.Symlink(real,link); err != nil { t.Fatal(err) }
	if _, err := (Scanner{MusicRoot:link}).Scan(context.Background()); err == nil || !strings.Contains(err.Error(),"canonical") { t.Fatalf("expected symlink root rejection, got %v",err) }
}

func TestNormalizeAndNearDuplicateKey(t *testing.T) {
	if normalize("Song (Live!)") != "song live" { t.Fatalf("unexpected normalized value %q",normalize("Song (Live!)")) }
	a := Track{Title:"Song",Artist:"Artist",Duration:180.1}
	b := Track{Title:"song",Artist:"artist",Duration:181.0}
	if len(nearDuplicateKeys(a)) < 2 || nearDuplicateKeys(a)[1] != nearDuplicateKeys(b)[1] { t.Fatal("similar metadata should share a candidate group") }
	c := Track{Title:"Song",Artist:"Artist",Duration:183.0}
	clusters := durationClusters([]Track{a,b,c}, 3.0)
	if len(clusters) != 1 || len(clusters[0]) != 3 { t.Fatal("duration matching should group transitive candidates within three seconds") }
}


func TestFingerprintSimilarityHandlesOffsetAndSmallEncodingDifferences(t *testing.T) {
	a := make([]uint32, 48)
	b := make([]uint32, 48)
	for i := range a { a[i] = uint32(i*7919 + 12345) }
	copy(b[2:], a[:len(a)-2])
	b[2] ^= 3
	if score := fingerprintSimilarity(a,b); score < 0.95 {
		t.Fatalf("expected high similarity for shifted fingerprints, got %.3f",score)
	}
	if score := fingerprintSimilarity(a,make([]uint32,48)); score > 0.80 {
		t.Fatalf("expected unrelated fingerprints to score lower, got %.3f",score)
	}
}


func TestScanUsesChromaprintToVerifyPossibleDuplicates(t *testing.T) {
	root := t.TempDir()
	music := filepath.Join(root,"music")
	if err := os.MkdirAll(music,0700); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(music,"one.mp3"),[]byte("encoded version one"),0600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(music,"two.mp3"),[]byte("encoded version two"),0600); err != nil { t.Fatal(err) }
	ffprobe := filepath.Join(root,"ffprobe")
	if err := os.WriteFile(ffprobe,[]byte("#!/bin/sh\nprintf '%s' '{\"format\":{\"duration\":\"180.0\",\"tags\":{\"title\":\"Same Song\",\"artist\":\"Same Artist\",\"album\":\"Album\"}},\"streams\":[{\"codec_type\":\"audio\",\"disposition\":{\"attached_pic\":0}}]}'\n"),0700); err != nil { t.Fatal(err) }
	fpcalc := filepath.Join(root,"fpcalc")
	fingerprint := "{\"duration\":120,\"fingerprint\":[123,456,789,101112,131415,161718,192021,222324,252627,282930,313233,343536,373839,404142,434445,464748,495051,525354,555657,585960,616263,646566,676869,707172,737475,767778,798081,828384,858687,888990]}"
	if err := os.WriteFile(fpcalc,[]byte("#!/bin/sh\nprintf '%s' '"+fingerprint+"'\n"),0700); err != nil { t.Fatal(err) }
	report, err := (Scanner{MusicRoot:music,FFprobe:ffprobe,FPCalc:fpcalc}).Scan(context.Background())
	if err != nil { t.Fatal(err) }
	if len(report.Duplicates)!=1 || report.Duplicates[0].Kind!="fingerprint" { t.Fatalf("expected verified fingerprint duplicate group, got %#v",report.Duplicates) }
	if report.Duplicates[0].Confidence < 0.99 { t.Fatalf("expected near-perfect fingerprint confidence, got %.3f",report.Duplicates[0].Confidence) }
}


func TestScanFlagsLowResolutionFolderArtwork(t *testing.T) {
	root := t.TempDir()
	album := filepath.Join(root,"music","Artist","Album")
	if err := os.MkdirAll(album,0700); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(album,"song.mp3"),[]byte("audio"),0600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(album,"cover.jpg"),[]byte("image"),0600); err != nil { t.Fatal(err) }
	ffprobe := filepath.Join(root,"ffprobe")
	script := "#!/bin/sh\ncase \"$*\" in *select_streams*) printf '%s' '{\"streams\":[{\"width\":320,\"height\":320}]}' ;; *) printf '%s' '{\"format\":{\"duration\":\"180.0\",\"tags\":{\"title\":\"Song\",\"artist\":\"Artist\",\"album\":\"Album\",\"date\":\"2020\",\"genre\":\"Rock\",\"track\":\"1\",\"disc\":\"1\"}},\"streams\":[{\"codec_type\":\"audio\",\"disposition\":{\"attached_pic\":0}}]}' ;; esac\n"
	if err := os.WriteFile(ffprobe,[]byte(script),0700); err != nil { t.Fatal(err) }
	report, err := (Scanner{MusicRoot:filepath.Join(root,"music"),FFprobe:ffprobe}).Scan(context.Background())
	if err != nil { t.Fatal(err) }
	if len(report.MissingArtwork)!=1 || report.MissingArtwork[0].ArtworkIssue!="low_resolution" { t.Fatalf("expected low-resolution artwork finding, got %#v",report.MissingArtwork) }
	if report.MissingArtwork[0].ArtworkWidth!=320 || report.MissingArtwork[0].ArtworkHeight!=320 { t.Fatalf("expected measured artwork dimensions, got %dx%d",report.MissingArtwork[0].ArtworkWidth,report.MissingArtwork[0].ArtworkHeight) }
}

func TestEdgeComponentsKeepIndependentFingerprintPairsSeparate(t *testing.T) {
	edges := []componentEdge{
		{left: 0, right: 1, score: 0.99},
		{left: 2, right: 3, score: 0.97},
	}
	components := edgeComponents(4, edges)
	if len(components) != 2 {
		t.Fatalf("expected two independent fingerprint groups, got %#v", components)
	}
	if len(components[0]) != 2 || components[0][0] != 0 || components[0][1] != 1 {
		t.Fatalf("unexpected first fingerprint group: %#v", components[0])
	}
	if len(components[1]) != 2 || components[1][0] != 2 || components[1][1] != 3 {
		t.Fatalf("unexpected second fingerprint group: %#v", components[1])
	}
}

func TestSameRecordingMetadataRequiresMatchingRecordingEvidence(t *testing.T) {
	a := Track{Title: "Song", Artist: "Artist One", Duration: 180, ISRC: "USABC1234567"}
	b := Track{Title: "Song", Artist: "Artist Two", Duration: 181}
	if sameRecordingMetadata(a, b) {
		t.Fatal("same title and duration must not make different artists possible duplicates")
	}
	b.ISRC = "US-ABC-1234567"
	if !sameRecordingMetadata(a, b) {
		t.Fatal("matching normalized ISRC should identify a possible same recording")
	}
	b.ISRC = ""
	b.Artist = "artist one"
	if !sameRecordingMetadata(a, b) {
		t.Fatal("matching normalized title, artist, and duration should identify a possible same recording")
	}
	b.Duration = 200
	if sameRecordingMetadata(a, b) {
		t.Fatal("recordings outside the duration tolerance must not be grouped")
	}
}

func TestScanMetadataFallbackDoesNotMergeDifferentArtists(t *testing.T) {
	root := t.TempDir()
	music := filepath.Join(root, "music")
	if err := os.MkdirAll(music, 0700); err != nil { t.Fatal(err) }
	for _, name := range []string{"one.mp3", "two.mp3", "three.mp3"} {
		if err := os.WriteFile(filepath.Join(music, name), []byte(name), 0600); err != nil { t.Fatal(err) }
	}
	ffprobe := filepath.Join(root, "ffprobe")
	script := `#!/bin/sh
case "$*" in
  *three.mp3*) artist="Other Artist" ;;
  *) artist="Same Artist" ;;
esac
printf '{"format":{"duration":"180.0","tags":{"title":"Same Song","artist":"%s","album":"Album"}},"streams":[{"codec_type":"audio","disposition":{"attached_pic":0}}]}' "$artist"
`
	if err := os.WriteFile(ffprobe, []byte(script), 0700); err != nil { t.Fatal(err) }
	fpcalc := filepath.Join(root, "fpcalc")
	if err := os.WriteFile(fpcalc, []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil { t.Fatal(err) }

	report, err := (Scanner{MusicRoot: music, FFprobe: ffprobe, FPCalc: fpcalc}).Scan(context.Background())
	if err != nil { t.Fatal(err) }
	if len(report.Duplicates) != 1 || report.Duplicates[0].Kind != "possible" {
		t.Fatalf("expected one metadata-supported possible duplicate group, got %#v", report.Duplicates)
	}
	if len(report.Duplicates[0].Tracks) != 2 {
		t.Fatalf("expected only the two matching-artist recordings in the group, got %#v", report.Duplicates[0].Tracks)
	}
}


func TestScanRejectsVideoOnlyMP4AsAudioCandidate(t *testing.T) {
	root := t.TempDir()
	music := filepath.Join(root, "music")
	if err := os.MkdirAll(music, 0700); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(music, "video.mp4"), []byte("video"), 0600); err != nil { t.Fatal(err) }
	ffprobe := filepath.Join(root, "ffprobe")
	script := "#!/bin/sh\nprintf '%s' '{\"format\":{\"duration\":\"10\"},\"streams\":[{\"codec_type\":\"video\",\"width\":1920,\"height\":1080}]}'\n"
	if err := os.WriteFile(ffprobe, []byte(script), 0700); err != nil { t.Fatal(err) }
	report, err := (Scanner{MusicRoot: music, FFprobe: ffprobe}).Scan(context.Background())
	if err != nil { t.Fatal(err) }
	if report.FilesScanned != 0 { t.Fatalf("video-only MP4 was incorrectly scanned as audio: %d", report.FilesScanned) }
	if len(report.ScanErrors) != 1 || !strings.Contains(report.ScanErrors[0], "audio stream") {
		t.Fatalf("expected a visible video-only scan diagnostic, got %#v", report.ScanErrors)
	}
}


func TestHasNonLatinLetters(t *testing.T) {
	for _, value := range []string{"オトノケ", "最低界隈", "안녕하세요", "Привет", "مرحبا", "你好"} {
		if !hasNonLatinLetters(value) {
			t.Errorf("expected non-Latin script to be detected in %q", value)
		}
	}
	if !hasLatinLetters("オトノケ - Otonoke") {
		t.Fatal("mixed-script titles should be recognized as already containing Latin text")
	}
	for _, value := range []string{"Otonoke", "Radiohead", "123 - Live", "A & B"} {
		if hasNonLatinLetters(value) {
			t.Errorf("Latin text should not be flagged: %q", value)
		}
	}
}

func TestScanFlagsNonLatinTitlesOnlyWhenRomanisationTagIsMissing(t *testing.T) {
	root := t.TempDir()
	music := filepath.Join(root, "music")
	if err := os.MkdirAll(music, 0700); err != nil { t.Fatal(err) }
	for _, name := range []string{"needs-romanisation.mp3", "already-romanised.mp3", "mixed-script-title.mp3"} {
		if err := os.WriteFile(filepath.Join(music, name), []byte(name), 0600); err != nil { t.Fatal(err) }
	}
	ffprobe := filepath.Join(root, "ffprobe")
	script := `#!/bin/sh
case "$*" in
  *already-romanised.mp3*) extra=',"title_romanized":"Otonoke"'; title='オトノケ' ;;
  *mixed-script-title.mp3*) extra=''; title='オトノケ - Otonoke' ;;
  *) extra=''; title='オトノケ' ;;
esac
if [ "$title" = 'オトノケ - Otonoke' ]; then
  printf '{"format":{"duration":"180.0","tags":{"title":"%s","artist":"Creepy Nuts","album":"Legion","date":"2024","genre":"Hip-Hop","track":"1","disc":"1"%s}},"streams":[{"codec_type":"audio","disposition":{"attached_pic":0}}]}' "$title" "$extra"
else
  printf '{"format":{"duration":"180.0","tags":{"title":"%s","originaltitle":"オトノケ","artist":"Creepy Nuts","album":"Legion","date":"2024","genre":"Hip-Hop","track":"1","disc":"1"%s}},"streams":[{"codec_type":"audio","disposition":{"attached_pic":0}}]}' "$title" "$extra"
fi
`
	if err := os.WriteFile(ffprobe, []byte(script), 0700); err != nil { t.Fatal(err) }
	report, err := (Scanner{MusicRoot: music, FFprobe: ffprobe}).Scan(context.Background())
	if err != nil { t.Fatal(err) }
	if len(report.RomanisationNeeded) != 1 {
		t.Fatalf("expected exactly one missing-romanisation finding, got %#v", report.RomanisationNeeded)
	}
	if report.RomanisationNeeded[0].Path != "needs-romanisation.mp3" {
		t.Fatalf("unexpected romanisation finding: %#v", report.RomanisationNeeded[0])
	}
}


func TestScanReportsOnlyArtistTreesWithoutAudio(t *testing.T) {
	root := t.TempDir()
	music := filepath.Join(root, "music")
	emptyArtist := filepath.Join(music, "non-curated", "Empty Artist")
	if err := os.MkdirAll(filepath.Join(emptyArtist, "Empty Album", "Disc 1"), 0700); err != nil { t.Fatal(err) }
	liveArtist := filepath.Join(music, "curated", "Artist With Songs", "Album")
	if err := os.MkdirAll(liveArtist, 0700); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(liveArtist, "song.mp3"), []byte("audio"), 0600); err != nil { t.Fatal(err) }
	files := []string{filepath.Join(liveArtist, "song.mp3")}
	findings, err := findEmptyArtistFolders(music, files)
	if err != nil { t.Fatal(err) }
	if len(findings) != 1 { t.Fatalf("expected one empty artist finding, got %#v", findings) }
	if findings[0].ArtistPath != "non-curated/Empty Artist" { t.Fatalf("unexpected artist path %q", findings[0].ArtistPath) }
	if len(findings[0].AlbumPaths) != 2 { t.Fatalf("expected nested empty album/disc directories, got %#v", findings[0].AlbumPaths) }
}

func TestScanDoesNotReportArtistWithAudioInNestedAlbum(t *testing.T) {
	root := t.TempDir()
	music := filepath.Join(root, "music")
	artist := filepath.Join(music, "curated", "Artist", "Album", "Disc 1")
	if err := os.MkdirAll(artist, 0700); err != nil { t.Fatal(err) }
	audio := filepath.Join(artist, "song.flac")
	if err := os.WriteFile(audio, []byte("audio"), 0600); err != nil { t.Fatal(err) }
	findings, err := findEmptyArtistFolders(music, []string{audio})
	if err != nil { t.Fatal(err) }
	if len(findings) != 0 { t.Fatalf("artist with nested audio must not be reported: %#v", findings) }
}
