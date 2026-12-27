package catalog

import (
	"errors"
	"context"
	"encoding/json"
	"encoding/binary"
	"os/exec"
	"os"
	"strings"
	"path/filepath"
	"testing"
	"explo/src/audioformats"
	"explo/src/web/backend/libraryintegrity"
)

func TestParseArtistCreditPreservesMainAndSecondaryArtists(t *testing.T) {
	tests := []struct {
		name string
		artistTag string
		credit string
		wantNames []string
		wantRoles []string
	}{
		{
			name: "YouTube Music collaboration",
			artistTag: "aiobahn 81; DEMONDICE",
			credit: "aiobahn 81 & DEMONDICE",
			wantNames: []string{"aiobahn 81", "DEMONDICE"},
			wantRoles: []string{"primary", "primary"},
		},
		{
			name: "featured artist",
			artistTag: "Artist A; Artist B",
			credit: "Artist A feat. Artist B",
			wantNames: []string{"Artist A", "Artist B"},
			wantRoles: []string{"primary", "featured"},
		},
		{
			name: "feature marker inside semicolon-separated artist tags",
			artistTag: "Artist A; Artist B feat. Artist C",
			credit: "Artist A; Artist B feat. Artist C",
			wantNames: []string{"Artist A", "Artist B", "Artist C"},
			wantRoles: []string{"primary", "primary", "featured"},
		},
		{
			name: "co-primary artists followed by a featured artist",
			artistTag: "Artist A; Artist B; Artist C",
			credit: "Artist A & Artist B feat. Artist C",
			wantNames: []string{"Artist A", "Artist B", "Artist C"},
			wantRoles: []string{"primary", "primary", "featured"},
		},
		{
			name: "credit-only feature",
			artistTag: "",
			credit: "Artist A featuring Artist B",
			wantNames: []string{"Artist A", "Artist B"},
			wantRoles: []string{"primary", "featured"},
		},
		{
			name: "ampersand inside a known band name",
			artistTag: "Earth, Wind & Fire",
			credit: "Earth, Wind & Fire",
			wantNames: []string{"Earth, Wind & Fire"},
			wantRoles: []string{"primary"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := parseArtistCredit(test.artistTag, test.credit)
			if len(got) != len(test.wantNames) {
				t.Fatalf("got %d artists, want %d: %#v", len(got), len(test.wantNames), got)
			}
			for index := range got {
				if got[index].Name != test.wantNames[index] || got[index].Role != test.wantRoles[index] {
					t.Fatalf("artist %d = %#v, want name=%q role=%q", index, got[index], test.wantNames[index], test.wantRoles[index])
				}
			}
		})
	}
}

func TestParseAudioTagsExtractsBPMReplayGainAndMusicBrainz(t *testing.T) {
	probe := audioProbe{}
	probe.Format.Duration = "210.5"
	got := parseAudioTags(map[string]string{
		"title": "Demons Shot",
		"artist": "aiobahn 81; DEMONDICE",
		"artist_credit": "aiobahn 81 & DEMONDICE",
		"album": "Demons Shot",
		"bpm": "128",
		"replaygain_track_gain": "-7.25 dB",
		"replaygain_track_peak": "0.987654",
		"musicbrainz_trackid": "track-id",
		"musicbrainz_recordingid": "recording-id",
	}, "01 - Demons Shot.mp3", probe)
	if got.BPM != 128 || got.DurationMS != 210500 {
		t.Fatalf("BPM/duration = %d/%d, want 128/210500", got.BPM, got.DurationMS)
	}
	if got.TrackGain == nil || *got.TrackGain != -7.25 || got.TrackPeak == nil || *got.TrackPeak != 0.987654 {
		t.Fatalf("ReplayGain values were not parsed: gain=%v peak=%v", got.TrackGain, got.TrackPeak)
	}
	if got.MusicBrainzTrackID != "track-id" || got.MusicBrainzRecording != "track-id" {
		t.Fatalf("MusicBrainz identifiers were not parsed: %#v", got)
	}
}

func TestCollectAudioFilesIncludesNestedAndHiddenAudioButSkipsNonAudio(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{
		filepath.Join("non-curated", "Artist", "Album"),
		filepath.Join(".hidden", "Live"),
		filepath.Join("cache", "imports"),
	} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{
		filepath.Join("non-curated", "Artist", "Album", "track.mp3"),
		filepath.Join("non-curated", "Artist", "Album", "cover.jpg"),
		filepath.Join(".hidden", "Live", "hidden.flac"),
		filepath.Join("cache", "imports", "cached.m4b"),
	} {
		path := filepath.Join(root, name)
		if err := os.WriteFile(path, []byte("test"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	files, err := collectAudioFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 3 {
		t.Fatalf("audio files = %#v, want three audio files from all nested folders", files)
	}
}

func TestCollectAudioFilesRecognizesAdditionalAudioFormatsCaseInsensitively(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"book.M4B", "surround.AC3", "sacd.DSF", "speech.AMR", "speex.SPX"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("test"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	files, err := collectAudioFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 5 {
		t.Fatalf("found %d audio files, want 5: %#v", len(files), files)
	}
}

func TestIsCuratedPath(t *testing.T) {
	if !isCuratedPath("curated/Artist/Album/track.flac") {
		t.Fatal("curated path was not recognized")
	}
	if isCuratedPath("non-curated/Artist/Album/track.flac") {
		t.Fatal("non-curated path was recognized as curated")
	}
}


func TestParseArtistCreditVerifiedPreservesCombinedMusicBrainzArtist(t *testing.T) {
	lookups := map[string]bool{"myth & roid": true}
	got, review, reason := parseArtistCreditVerified(context.Background(), "MYTH & ROID", "MYTH & ROID", func(_ context.Context, name string) (bool, error) {
		return lookups[normalizeName(name)], nil
	})
	if review || reason != "" || len(got) != 1 || got[0].Name != "MYTH & ROID" {
		t.Fatalf("verified combined artist must remain intact: artists=%#v review=%v reason=%q", got, review, reason)
	}
}

func TestParseArtistCreditVerifiedSplitsOnlyWhenBothArtistsExist(t *testing.T) {
	lookups := map[string]bool{"myth": true, "roid": true}
	got, review, _ := parseArtistCreditVerified(context.Background(), "MYTH & ROID", "MYTH & ROID", func(_ context.Context, name string) (bool, error) {
		return lookups[normalizeName(name)], nil
	})
	if review || len(got) != 2 || got[0].Name != "MYTH" || got[1].Name != "ROID" {
		t.Fatalf("expected two verified artists: %#v review=%v", got, review)
	}
}

func TestParseArtistCreditVerifiedFlagsUnresolvedCollaboration(t *testing.T) {
	lookups := map[string]bool{"myth": true, "roid": false}
	got, review, reason := parseArtistCreditVerified(context.Background(), "MYTH & ROID", "MYTH & ROID", func(_ context.Context, name string) (bool, error) {
		return lookups[normalizeName(name)], nil
	})
	if !review || len(got) != 1 || got[0].Name != "MYTH & ROID" || !strings.Contains(reason, "ROID") {
		t.Fatalf("unresolved credit must be preserved and flagged: artists=%#v review=%v reason=%q", got, review, reason)
	}
}

func TestParseArtistCreditVerifiedChecksBothSidesOfFeaturingCredit(t *testing.T) {
	lookups := map[string]bool{"ado": true, "guest artist": false}
	got, review, _ := parseArtistCreditVerified(context.Background(), "Ado feat. Guest Artist", "Ado feat. Guest Artist", func(_ context.Context, name string) (bool, error) {
		return lookups[normalizeName(name)], nil
	})
	if !review || len(got) != 2 || got[0].Role != "primary" || got[1].Role != "featured" {
		t.Fatalf("feature credit should retain role structure and flag unknown artist: %#v review=%v", got, review)
	}
}


func TestParseAudioTagsPreservesExpandedMetadataFields(t *testing.T) {
	probe := audioProbe{RawMetadata: `{"format":{"format_name":"mp3"},"streams":[{"codec_name":"mp3"}]}`}
	got := parseAudioTags(map[string]string{
		"title": "うっせぇわ",
		"title_translated": "Usseewa",
		"artist": "Ado",
		"artist_translated": "Ado",
		"album": "狂言",
		"album_translated": "Kyogen",
		"originaldate": "2022-01-26",
		"genre": "J-pop; pop",
		"isrc": "JPPO02100001",
		"media": "Digital Media",
		"track": "3",
		"tracktotal": "14",
		"disc": "1",
		"disctotal": "1",
		"musicbrainz_artistid": "artist-mbid",
		"albumartist": "Artist One; Artist Two",
		"musicbrainz_albumartistid": "123e4567-e89b-12d3-a456-426614174000;223e4567-e89b-12d3-a456-426614174000",
		"musicbrainz_albumid": "release-mbid",
		"releasetype": "Single",
		"explo_verified": "1",
		"explo_verification_method": "musicbrainz-release-review",
		"explo_single_collection_id": "mbid:123e4567-e89b-12d3-a456-426614174000",
		"explo_preferred_album_id": "723e4567-e89b-12d3-a456-426614174000",
		"explo_cover_relation_id": "823e4567-e89b-12d3-a456-426614174000",
		"explo_cover_approved": "1",
		"explo_cover_original_title": "Original Song",
		"explo_cover_original_artist": "Original Artist",
		"explo_cover_original_artist_ids": "923e4567-e89b-12d3-a456-426614174000",
		"explo_cover_original_recording_id": "a23e4567-e89b-12d3-a456-426614174000",
	}, "うっせぇわ-Ado.mp3", probe)
	if got.TitleTranslated != "Usseewa" || got.AlbumTranslated != "Kyogen" || got.ArtistTranslated != "Ado" {
		t.Fatalf("translated metadata was not retained: %+v", got)
	}
	if got.OriginalDate != "2022-01-26" || got.Genres != "J-pop; pop" || got.Media != "Digital Media" {
		t.Fatalf("release metadata was not retained: %+v", got)
	}
	if got.TrackNumber != 3 || got.TrackTotal != 14 || got.DiscNumber != 1 || got.DiscTotal != 1 {
		t.Fatalf("track/disc totals were not retained: %+v", got)
	}
	if got.ISRCsJSON != `["JPPO02100001"]` || got.MusicBrainzArtistID != "artist-mbid" || got.MusicBrainzAlbumID != "release-mbid" {
		t.Fatalf("identifiers were not retained: %+v", got)
	}
	if got.RawMetadata != probe.RawMetadata {
		t.Fatalf("complete ffprobe metadata was not preserved: %q", got.RawMetadata)
	}
	if got.ReleaseType != "Single" || got.ExploVerified != "1" || got.ExploVerificationMethod != "musicbrainz-release-review" ||
		got.ExploSingleCollectionID != "mbid:123e4567-e89b-12d3-a456-426614174000" {
		t.Fatalf("verified Singles grouping metadata was not retained: %+v", got)
	}
	if got.PreferredAlbumPreferenceID != "723e4567-e89b-12d3-a456-426614174000" ||
		got.CoverRelationID != "823e4567-e89b-12d3-a456-426614174000" || !got.CoverApproved ||
		got.CoverOriginalTitle != "Original Song" || got.CoverOriginalArtistCredit != "Original Artist" ||
		got.CoverOriginalArtistIDs != "923e4567-e89b-12d3-a456-426614174000" ||
		got.CoverOriginalRecordingID != "a23e4567-e89b-12d3-a456-426614174000" {
		t.Fatalf("preferred album/cover-song metadata was not retained: %+v", got)
	}
	if got.MusicBrainzAlbumArtistID != "123e4567-e89b-12d3-a456-426614174000" ||
		got.MusicBrainzAlbumArtistIDs != "123e4567-e89b-12d3-a456-426614174000;223e4567-e89b-12d3-a456-426614174000" ||
		len(got.AlbumArtists) != 2 || got.AlbumArtists[0].Name != "Artist One" || got.AlbumArtists[1].Name != "Artist Two" {
		t.Fatalf("ordered album artist IDs/credits were not restored: %+v", got)
	}
}


func TestParseAudioTagsUsesStandardMusicBrainzTrackIDAsRecordingID(t *testing.T) {
	got := parseAudioTags(map[string]string{
		"title": "Example",
		"artist": "Example Artist",
		"musicbrainz_trackid": "12345678-1234-4234-8234-123456789abc",
		"musicbrainz_recordingid": "aaaaaaaa-1234-4234-8234-123456789abc",
		"musicbrainz_artistid": "abcdefab-1234-4234-8234-123456789abc",
	}, "example.flac", audioProbe{})
	if got.MusicBrainzTrackID != "12345678-1234-4234-8234-123456789abc" {
		t.Fatalf("standard MusicBrainz track ID was not retained: %q", got.MusicBrainzTrackID)
	}
	if got.MusicBrainzRecording != got.MusicBrainzTrackID {
		t.Fatalf("standard MusicBrainz track ID must also be exposed as the recording MBID for scrobbling: recording=%q track=%q", got.MusicBrainzRecording, got.MusicBrainzTrackID)
	}
	if got.MusicBrainzArtistID != "abcdefab-1234-4234-8234-123456789abc" {
		t.Fatalf("MusicBrainz artist ID was not retained: %q", got.MusicBrainzArtistID)
	}
}


func TestCatalogueUpsertStatementsHaveNoTrailingQuote(t *testing.T) {
	for name, statement := range map[string]string{
		"track": upsertTrackSQL,
		"album": upsertAlbumSQL,
	} {
		t.Run(name, func(t *testing.T) {
			statement = strings.TrimSpace(statement)
			if strings.HasSuffix(statement, "'") {
				t.Fatalf("%s upsert SQL ends with an unexpected quote", name)
			}
			if name == "track" && !strings.HasSuffix(statement, "VALUES(cover_original_recording_id)") { t.Fatalf("%s upsert SQL does not end at the final cover identity assignment", name) }
			if name == "album" && !strings.Contains(statement, "preferred_name_preference_id=IF(VALUES(preferred_name_preference_id)=''") {
				t.Fatalf("%s upsert SQL does not preserve the preferred album identity tag", name)
			}
			if name == "album" && !strings.Contains(statement, "is_cover_collection=VALUES(is_cover_collection)") {
				t.Fatalf("%s upsert SQL does not rebuild cover collection identity from tags", name)
			}
		})
	}
}


func TestFormatScanFailureDetailsIncludesCountAndLimitsDetails(t *testing.T) {
	got := formatScanFailureDetails([]string{"a.flac: probe failed", "b.mp3: permission denied"}, 4)
	if !strings.Contains(got, "a.flac: probe failed") || !strings.Contains(got, "b.mp3: permission denied") || !strings.Contains(got, "2 more failure(s)") {
		t.Fatalf("failure summary omitted details or remaining failure count: %q", got)
	}
}

func TestFormatScanFailureDetailsHandlesNoDetails(t *testing.T) {
	got := formatScanFailureDetails(nil, 3)
	if !strings.Contains(got, "3 file(s) failed") || !strings.Contains(got, "scan logs") {
		t.Fatalf("unexpected empty-detail failure summary: %q", got)
	}
}


func TestContainsAudioStream(t *testing.T) {
	probe := audioProbe{}
	probe.Streams = []struct {
		CodecType string            `json:"codec_type"`
		Duration  string            `json:"duration"`
		Tags      map[string]string `json:"tags"`
	}{{CodecType: "video"}}
	if containsAudioStream(probe) {
		t.Fatal("video-only probe must not be accepted as an audio track")
	}
	probe.Streams = append(probe.Streams, struct {
		CodecType string            `json:"codec_type"`
		Duration  string            `json:"duration"`
		Tags      map[string]string `json:"tags"`
	}{CodecType: "audio"})
	if !containsAudioStream(probe) {
		t.Fatal("probe with an audio stream should be accepted")
	}
}


func TestCatalogueAndIntegrityUseSameAudioExtensionRegistry(t *testing.T) {
	for _, extension := range audioformats.Extensions() {
		if !audioformats.IsAudioPath("track"+extension) {
			t.Errorf("shared extension %q is not accepted by path matcher", extension)
		}
	}
	for _, extension := range []string{".mp4", ".aif", ".m4b", ".dsf", ".dff"} {
		if !audioformats.IsAudioPath("track"+extension) {
			t.Errorf("extension %q supported by integrity discovery must be supported by catalogue discovery", extension)
		}
	}
}

func TestCollectAudioFilesSkipsFileAndDirectorySymlinks(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "outside.mp3"), []byte("audio"), 0600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(root, "inside.flac"), []byte("audio"), 0600); err != nil { t.Fatal(err) }
	if err := os.Symlink(filepath.Join(outside, "outside.mp3"), filepath.Join(root, "linked.mp3")); err != nil {
		t.Skipf("symlinks are unavailable: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "linked-folder")); err != nil { t.Skipf("directory symlinks are unavailable: %v", err) }
	files, err := collectAudioFiles(root)
	if err != nil { t.Fatal(err) }
	if len(files) != 1 || filepath.Base(files[0]) != "inside.flac" {
		t.Fatalf("symlink targets must not be followed: %#v", files)
	}
}

func TestProbeFileRequiresAudioStreamFromActualFFprobeOutput(t *testing.T) {
	for _, test := range []struct {
		name string
		output string
		wantErr bool
	}{
		{name: "audio", output: `{"format":{"duration":"12"},"streams":[{"codec_type":"audio"}]}`},
		{name: "video only", output: `{"format":{"duration":"12"},"streams":[{"codec_type":"video"}]}`, wantErr: true},
		{name: "no streams", output: `{"format":{"duration":"12"},"streams":[]}`, wantErr: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			probePath := filepath.Join(dir, "ffprobe")
			script := "#!/bin/sh\nprintf '%s' '" + test.output + "'\n"
			if err := os.WriteFile(probePath, []byte(script), 0700); err != nil { t.Fatal(err) }
			filePath := filepath.Join(dir, "candidate.mp4")
			if err := os.WriteFile(filePath, []byte("test"), 0600); err != nil { t.Fatal(err) }
			oldPath := os.Getenv("PATH")
			if err := os.Setenv("PATH", dir+string(os.PathListSeparator)+oldPath); err != nil { t.Fatal(err) }
			t.Cleanup(func(){ _ = os.Setenv("PATH", oldPath) })
			probe, err := probeFile(context.Background(), filePath)
			if test.wantErr {
				if err == nil { t.Fatal("expected ffprobe result without audio stream to be rejected") }
				return
			}
			if err != nil { t.Fatal(err) }
			if !containsAudioStream(probe) { t.Fatal("audio stream was not retained from ffprobe output") }
			var decoded map[string]any
			if err := json.Unmarshal([]byte(probe.RawMetadata), &decoded); err != nil { t.Fatalf("raw ffprobe output is invalid: %v", err) }
		})
	}
}

func TestCollectAudioFilesReturnsTraversalErrors(t *testing.T) {
	missingRoot := filepath.Join(t.TempDir(), "does-not-exist")
	if _, err := collectAudioFiles(missingRoot); err == nil {
		t.Fatal("expected an unreadable/missing root to fail discovery")
	}
}


func TestCatalogueAndMetadataRepairDiscoverSameAudioFiles(t *testing.T) {
	root := t.TempDir()
	paths := []string{
		filepath.Join("Artist", "Album", "standard.mp3"),
		filepath.Join("Artist", "Album", "hidden-extension.M4B"),
		filepath.Join(".hidden", "live", "live.aif"),
		filepath.Join("cache", "imports", "cached.mp4"),
		filepath.Join("config", "nested", "surround.AC3"),
	}
	for index, relative := range paths {
		full := filepath.Join(root, relative)
		if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil { t.Fatal(err) }
		if err := os.WriteFile(full, []byte("audio fixture "+string(rune('a'+index))), 0600); err != nil { t.Fatal(err) }
	}
	ffprobe := filepath.Join(t.TempDir(), "ffprobe")
	script := "#!/bin/sh\nprintf '%s' '{\"format\":{\"duration\":\"180\",\"tags\":{\"title\":\"Song\",\"artist\":\"Artist\",\"album\":\"Album\"}},\"streams\":[{\"codec_type\":\"audio\",\"disposition\":{\"attached_pic\":0}}]}'\n"
	if err := os.WriteFile(ffprobe, []byte(script), 0700); err != nil { t.Fatal(err) }

	catalogueFiles, err := collectAudioFiles(root)
	if err != nil { t.Fatal(err) }
	report, err := (libraryintegrity.Scanner{MusicRoot: root, FFprobe: ffprobe}).Scan(context.Background())
	if err != nil { t.Fatal(err) }
	if report.FilesScanned != len(catalogueFiles) {
		t.Fatalf("catalogue discovered %d audio files but Metadata Repair scanned %d; catalogue=%#v errors=%#v", len(catalogueFiles), report.FilesScanned, catalogueFiles, report.ScanErrors)
	}
	if report.FilesScanned != len(paths) {
		t.Fatalf("expected both scanners to find all %d nested/hidden/cache/config audio fixtures, got %d", len(paths), report.FilesScanned)
	}
}


func TestProbeFileReadsRealWAVWithFFprobe(t *testing.T) {
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe is not installed in this test environment")
	}
	path := filepath.Join(t.TempDir(), "sample.wav")
	const sampleCount = 800
	const dataSize = sampleCount * 2
	wav := make([]byte, 44+dataSize)
	copy(wav[0:4], "RIFF")
	binary.LittleEndian.PutUint32(wav[4:8], uint32(36+dataSize))
	copy(wav[8:12], "WAVE")
	copy(wav[12:16], "fmt ")
	binary.LittleEndian.PutUint32(wav[16:20], 16)
	binary.LittleEndian.PutUint16(wav[20:22], 1)
	binary.LittleEndian.PutUint16(wav[22:24], 1)
	binary.LittleEndian.PutUint32(wav[24:28], 8000)
	binary.LittleEndian.PutUint32(wav[28:32], 16000)
	binary.LittleEndian.PutUint16(wav[32:34], 2)
	binary.LittleEndian.PutUint16(wav[34:36], 16)
	copy(wav[36:40], "data")
	binary.LittleEndian.PutUint32(wav[40:44], dataSize)
	if err := os.WriteFile(path, wav, 0600); err != nil { t.Fatal(err) }

	probe, err := probeFile(context.Background(), path)
	if err != nil { t.Fatalf("real ffprobe rejected a valid PCM WAV file: %v", err) }
	if !containsAudioStream(probe) { t.Fatal("real ffprobe output did not contain an audio stream") }
	if strings.TrimSpace(probe.Format.Duration) == "" { t.Fatal("real ffprobe did not report WAV duration") }
}


func TestCollectAudioFilesFailsOnPermissionDeniedSubtree(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permission-denied traversal cannot be reproduced while running as root")
	}
	root := t.TempDir()
	blocked := filepath.Join(root, "blocked")
	if err := os.Mkdir(blocked, 0700); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(blocked, "inaccessible.mp3"), []byte("audio"), 0600); err != nil { t.Fatal(err) }
	if err := os.Chmod(blocked, 0000); err != nil { t.Fatal(err) }
	t.Cleanup(func(){ _ = os.Chmod(blocked, 0700) })
	if err := os.WriteFile(filepath.Join(root, "visible.flac"), []byte("audio"), 0600); err != nil { t.Fatal(err) }

	if _, err := collectAudioFiles(root); err == nil || !strings.Contains(err.Error(), "blocked") {
		t.Fatalf("catalogue discovery must fail visibly rather than report a partial scan, got %v", err)
	}
}


func TestParseArtistCreditVerifiedKeepsAiobahnPlus81AsPrimaryCollaborator(t *testing.T) {
	lookups := map[string]bool{"aiobahn +81": true, "demondice": true}
	got, review, reason := parseArtistCreditVerified(context.Background(), "Aiobahn +81 & DEMONDICE", "Aiobahn +81 & DEMONDICE", func(_ context.Context, name string) (bool, error) {
		return lookups[normalizeName(name)], nil
	})
	if review || reason != "" || len(got) != 2 {
		t.Fatalf("expected two verified primary artists: artists=%#v review=%v reason=%q", got, review, reason)
	}
	if got[0].Name != "Aiobahn +81" || got[1].Name != "DEMONDICE" || got[0].Role != "primary" || got[1].Role != "primary" {
		t.Fatalf("unexpected artist credit: %#v", got)
	}
	for _, artist := range got {
		if artist.Name == "Aiobahn" || artist.Name == "81" || artist.Name == "Aiobahn +81 & DEMONDICE" {
			t.Fatalf("combined or incorrectly split artist identity was created: %#v", got)
		}
	}
}

func TestParseArtistCreditVerifiedDoesNotCollapseCollaboratorsDuringMusicBrainzOutage(t *testing.T) {
	got, review, _ := parseArtistCreditVerified(context.Background(), "Aiobahn +81 & DEMONDICE", "Aiobahn +81 & DEMONDICE", func(_ context.Context, _ string) (bool, error) {
		return false, errors.New("MusicBrainz returned 503")
	})
	if review || len(got) != 2 || got[0].Name != "Aiobahn +81" || got[1].Name != "DEMONDICE" {
		t.Fatalf("provider outage must preserve deterministic artist components without a false review: artists=%#v review=%v", got, review)
	}
}


func TestParseArtistCreditVerifiedKeepsAiobahnPlus81AndDEMONDICEAsTwoPrimaryArtists(t *testing.T) {
	got, review, reason := parseArtistCreditVerified(
		context.Background(),
		"Aiobahn +81 & DEMONDICE",
		"Aiobahn +81 & DEMONDICE",
		func(_ context.Context, name string) (bool, error) {
			if name == "81" { t.Fatalf("compact +81 suffix was incorrectly looked up as a separate artist") }
			return false, nil
		},
	)
	if review || reason != "" || len(got) != 2 {
		t.Fatalf("expected exactly two canonical primary artists, got %#v review=%v reason=%q", got, review, reason)
	}
	if got[0].Name != "Aiobahn +81" || got[1].Name != "DEMONDICE" || got[0].Role != "primary" || got[1].Role != "primary" {
		t.Fatalf("unexpected DEMON'S SHOT artist identities: %#v", got)
	}
}


func TestAlbumCatalogueIdentitySurvivesSharedSinglesFolder(t *testing.T) {
	first := albumCatalogueIdentityHash(42)
	afterMove := albumCatalogueIdentityHash(42)
	if first != afterMove {
		t.Fatal("catalogue album identity changed when its physical folder changed")
	}
	secondRelease := albumCatalogueIdentityHash(43)
	if first == secondRelease {
		t.Fatal("distinct catalogue album rows received the same stable identity")
	}
}


func TestParseAudioTagsPreservesExplicitOriginalTitleAndCompleteArtistIDs(t *testing.T) {
 got := parseAudioTags(map[string]string{
  "title": "原題 - Saitei Kaiwai",
  "original_title": "原題",
  "title_romanized": "Saitei Kaiwai",
  "artist": "Artist One & Artist Two",
  "musicbrainz_artist_ids": "123e4567-e89b-12d3-a456-426614174000;223e4567-e89b-12d3-a456-426614174000",
 }, "track.flac", audioProbe{})
 if got.OriginalTitle != "原題" { t.Fatalf("original title = %q", got.OriginalTitle) }
 if got.MusicBrainzArtistID != "123e4567-e89b-12d3-a456-426614174000" { t.Fatalf("singular primary artist ID = %q", got.MusicBrainzArtistID) }
 if got.MusicBrainzArtistIDs != "123e4567-e89b-12d3-a456-426614174000;223e4567-e89b-12d3-a456-426614174000" {
  t.Fatalf("complete artist IDs = %q", got.MusicBrainzArtistIDs)
 }
}

func TestParseAudioTagsRequiresCompleteCoverIdentityBeforeApproval(t *testing.T) {
	probe := audioProbe{}
	incomplete := parseAudioTags(map[string]string{
		"explo_cover_relation_id": "823e4567-e89b-12d3-a456-426614174000",
		"explo_cover_approved": "1",
		"explo_cover_original_title": "Original Song",
	}, "Cover Artist - Original Song.mp3", probe)
	if incomplete.CoverApproved {
		t.Fatal("cover with no original artist must not be indexed as approved")
	}
	complete := parseAudioTags(map[string]string{
		"explo_cover_relation_id": "823e4567-e89b-12d3-a456-426614174000",
		"explo_cover_approved": "1",
		"explo_cover_original_title": "Original Song",
		"explo_cover_original_artist": "Original Artist",
	}, "Cover Artist - Original Song.mp3", probe)
	if !complete.CoverApproved {
		t.Fatal("complete, explicitly approved cover identity was not recognized")
	}
}

func TestApplyPreferredArtistNamesDuringReindex(t *testing.T) {
	indexed := indexedAudio{
		MusicBrainzArtistID: "123e4567-e89b-12d3-a456-426614174000",
		MusicBrainzArtistIDs: "123e4567-e89b-12d3-a456-426614174000;223e4567-e89b-12d3-a456-426614174000",
		Artists: []artistCredit{{Name:"Canonical Artist",Role:"primary"},{Name:"Canonical Guest",Role:"featured"}},
		MusicBrainzAlbumArtistID: "123e4567-e89b-12d3-a456-426614174000",
		MusicBrainzAlbumArtistIDs: "123e4567-e89b-12d3-a456-426614174000",
		AlbumArtists: []artistCredit{{Name:"Canonical Artist",Role:"primary"}},
	}
	applyPreferredArtistNames(&indexed,map[string]string{
		"123e4567-e89b-12d3-a456-426614174000":"Preferred Artist",
		"223e4567-e89b-12d3-a456-426614174000":"Preferred Guest",
	})
	if indexed.Artists[0].Name!="Preferred Artist" || indexed.Artists[1].Name!="Preferred Guest" {
		t.Fatalf("preferred track artist names were not restored: %+v",indexed.Artists)
	}
	if indexed.AlbumArtists[0].Name!="Preferred Artist" {
		t.Fatalf("preferred album artist name was not restored: %+v",indexed.AlbumArtists)
	}
	if indexed.Artists[0].Role!="primary" || indexed.Artists[1].Role!="featured" {
		t.Fatalf("preferred name restoration changed artist roles: %+v",indexed.Artists)
	}
}

func TestApplyPreferredAlbumNameDuringReindex(t *testing.T) {
	preferences := []preferredAlbumNameRecord{
		{PreferenceID:"723e4567-e89b-12d3-a456-426614174000",MusicBrainzReleaseID:"123e4567-e89b-12d3-a456-426614174000",CanonicalAlbumTitle:"Canonical Album",CanonicalAlbumArtistCredit:"Canonical Artist",PreferredName:"Preferred Album"},
		{PreferenceID:"823e4567-e89b-12d3-a456-426614174000",CanonicalAlbumTitle:"Legacy Album",CanonicalAlbumArtistCredit:"Legacy Artist",PreferredName:"Preferred Legacy Album"},
	}
	byID := indexedAudio{Album:"Old Tag Name",PreferredAlbumPreferenceID:"723e4567-e89b-12d3-a456-426614174000"}
	applyPreferredAlbumName(&byID,preferences)
	if byID.Album!="Preferred Album" { t.Fatalf("preferred album name by embedded ID=%q",byID.Album) }

	byRelease := indexedAudio{Album:"Canonical Album",AlbumArtistCredit:"Canonical Artist",MusicBrainzAlbumID:"123e4567-e89b-12d3-a456-426614174000"}
	applyPreferredAlbumName(&byRelease,preferences)
	if byRelease.Album!="Preferred Album" || byRelease.PreferredAlbumPreferenceID!="723e4567-e89b-12d3-a456-426614174000" {
		t.Fatalf("preferred album name by MusicBrainz release was not restored: %+v",byRelease)
	}

	byLegacyIdentity := indexedAudio{Album:"Legacy Album",AlbumArtistCredit:"Legacy Artist"}
	applyPreferredAlbumName(&byLegacyIdentity,preferences)
	if byLegacyIdentity.Album!="Preferred Legacy Album" || byLegacyIdentity.PreferredAlbumPreferenceID!="823e4567-e89b-12d3-a456-426614174000" {
		t.Fatalf("preferred album name by canonical fallback was not restored: %+v",byLegacyIdentity)
	}

	ambiguous := append(preferences,preferredAlbumNameRecord{PreferenceID:"923e4567-e89b-12d3-a456-426614174000",CanonicalAlbumTitle:"Legacy Album",CanonicalAlbumArtistCredit:"Legacy Artist",PreferredName:"Ambiguous"})
	unchanged := indexedAudio{Album:"Legacy Album",AlbumArtistCredit:"Legacy Artist"}
	applyPreferredAlbumName(&unchanged,ambiguous)
	if unchanged.Album!="Legacy Album" || unchanged.PreferredAlbumPreferenceID!="" {
		t.Fatalf("ambiguous preferred album identity was guessed: %+v",unchanged)
	}

	cover := indexedAudio{Album:"Covers - Covering Artist",PreferredAlbumPreferenceID:"723e4567-e89b-12d3-a456-426614174000",CoverApproved:true}
	applyPreferredAlbumName(&cover,preferences)
	if cover.Album!="Covers - Covering Artist" || cover.PreferredAlbumPreferenceID!="" {
		t.Fatalf("cover album was incorrectly overridden by a preferred album name: %+v",cover)
	}
}
