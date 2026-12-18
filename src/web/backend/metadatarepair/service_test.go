package metadatarepair

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testService(t *testing.T) Service {
	t.Helper()
	root := t.TempDir()
	music := filepath.Join(root, "music")
	data := filepath.Join(root, "data")
	if err := os.MkdirAll(music, 0700); err != nil { t.Fatal(err) }
	if err := os.MkdirAll(data, 0700); err != nil { t.Fatal(err) }
	ffprobe := filepath.Join(root, "ffprobe")
	ffmpeg := filepath.Join(root, "ffmpeg")
	if err := os.WriteFile(ffprobe, []byte("#!/bin/sh\nprintf '%s' '{\"format\":{\"tags\":{\"title\":\"Before\",\"artist\":\"Example\"}}}'\n"), 0700); err != nil { t.Fatal(err) }
	script := "#!/bin/sh\ninput=''\nprevious=''\noutput=''\nfor arg in \"$@\"; do\n  if [ \"$previous\" = '-i' ]; then input=\"$arg\"; fi\n  previous=\"$arg\"\n  output=\"$arg\"\ndone\ncp \"$input\" \"$output\"\n"
	if err := os.WriteFile(ffmpeg, []byte(script), 0700); err != nil { t.Fatal(err) }
	track := filepath.Join(music, "song.mp3")
	if err := os.WriteFile(track, []byte("original audio fixture"), 0600); err != nil { t.Fatal(err) }
	return Service{MusicRoot: music, DataRoot: data, FFmpeg: ffmpeg, FFprobe: ffprobe}
}

func TestCreateProposalRequiresSafeRelativeTrackPath(t *testing.T) {
	s := testService(t)
	_, err := s.CreateProposal(context.Background(), "../outside.mp3", map[string]string{"title":"After"})
	if err == nil { t.Fatal("expected path traversal to be rejected") }
	_, err = s.CreateProposal(context.Background(), "song.mp3", map[string]string{"unknown":"value"})
	if err == nil || !strings.Contains(err.Error(), "unsupported metadata field") { t.Fatalf("unexpected unsupported-field error: %v", err) }
}

func TestRepairApplyAndRestoreKeepsOriginalUntilAcceptance(t *testing.T) {
	s := testService(t)
	original, err := os.ReadFile(filepath.Join(s.MusicRoot, "song.mp3"))
	if err != nil { t.Fatal(err) }
	p, err := s.CreateProposal(context.Background(), "song.mp3", map[string]string{"title":"After"})
	if err != nil { t.Fatal(err) }
	if p.Status != "pending" || len(p.Changes) != 1 || p.Changes[0].Current != "Before" { t.Fatalf("unexpected preview: %#v", p) }

	applied, err := s.Apply(context.Background(), p.ID)
	if err != nil { t.Fatal(err) }
	if applied.Status != "applied" { t.Fatalf("expected applied status, got %q", applied.Status) }
	if _, err := os.Stat(applied.BackupPath); err != nil { t.Fatalf("original backup missing after apply: %v", err) }
	if got, _ := os.ReadFile(filepath.Join(s.MusicRoot, "song.mp3")); string(got) != string(original) {
		// The fake FFmpeg copies bytes; a real FFmpeg run changes container metadata.
		t.Fatal("test remux unexpectedly changed fixture bytes")
	}

	restored, err := s.Restore(p.ID)
	if err != nil { t.Fatal(err) }
	if restored.Status != "restored" { t.Fatalf("expected restored status, got %q", restored.Status) }
	got, err := os.ReadFile(filepath.Join(s.MusicRoot, "song.mp3"))
	if err != nil { t.Fatal(err) }
	if string(got) != string(original) { t.Fatal("restore did not recover the original file") }
}

func TestRepairDetectsTrackChangedAfterPreview(t *testing.T) {
	s := testService(t)
	p, err := s.CreateProposal(context.Background(), "song.mp3", map[string]string{"title":"After"})
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(s.MusicRoot, "song.mp3"), []byte("changed externally"), 0600); err != nil { t.Fatal(err) }
	_, err = s.Apply(context.Background(), p.ID)
	if !errors.Is(err, ErrConflict) { t.Fatalf("expected conflict, got %v", err) }
	if _, err := os.Stat(filepath.Join(s.backupDir(), p.ID+".mp3")); !os.IsNotExist(err) {
		t.Fatal("backup should not be created for a stale proposal")
	}
}

func TestAcceptRemovesRollbackCopyOnlyAfterApply(t *testing.T) {
	s := testService(t)
	p, err := s.CreateProposal(context.Background(), "song.mp3", map[string]string{"title":"After"})
	if err != nil { t.Fatal(err) }
	if _, err := s.Accept(p.ID); !errors.Is(err, ErrState) { t.Fatalf("accept before apply should fail, got %v", err) }
	applied, err := s.Apply(context.Background(), p.ID)
	if err != nil { t.Fatal(err) }
	accepted, err := s.Accept(p.ID)
	if err != nil { t.Fatal(err) }
	if accepted.Status != "accepted" { t.Fatalf("expected accepted status, got %q", accepted.Status) }
	if _, err := os.Stat(applied.BackupPath); !os.IsNotExist(err) { t.Fatal("accepted repair should remove its rollback copy") }
}

func TestFailedRemuxLeavesOriginalAndCleansTemporaryBackup(t *testing.T) {
	s := testService(t)
	original, err := os.ReadFile(filepath.Join(s.MusicRoot, "song.mp3"))
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(s.FFmpeg, []byte("#!/bin/sh\necho simulated remux failure >&2\nexit 1\n"), 0700); err != nil { t.Fatal(err) }
	p, err := s.CreateProposal(context.Background(), "song.mp3", map[string]string{"title":"After"})
	if err != nil { t.Fatal(err) }
	if _, err := s.Apply(context.Background(), p.ID); err == nil { t.Fatal("expected remux failure") }
	got, err := os.ReadFile(filepath.Join(s.MusicRoot, "song.mp3"))
	if err != nil { t.Fatal(err) }
	if string(got) != string(original) { t.Fatal("failed remux changed the original file") }
	if _, err := os.Stat(filepath.Join(s.backupDir(), p.ID+".mp3")); !os.IsNotExist(err) {
		t.Fatal("failed remux should not leave an orphan backup")
	}
}

func TestAcceptRefusesToDiscardBackupAfterExternalChange(t *testing.T) {
	s := testService(t)
	p, err := s.CreateProposal(context.Background(), "song.mp3", map[string]string{"title":"After"})
	if err != nil { t.Fatal(err) }
	applied, err := s.Apply(context.Background(), p.ID)
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(s.MusicRoot, "song.mp3"), []byte("external edit"), 0600); err != nil { t.Fatal(err) }
	if _, err := s.Accept(p.ID); !errors.Is(err, ErrConflict) { t.Fatalf("expected conflict, got %v", err) }
	if _, err := os.Stat(applied.BackupPath); err != nil { t.Fatal("rollback backup was discarded after an external edit") }
}

func TestMultilingualTitleDetectionAndTagMapping(t *testing.T) {
	if !hasCJK("夜に駆ける") { t.Fatal("Japanese title was not recognized") }
	if !hasCJK("夜") { t.Fatal("Chinese character was not recognized") }
	if hasCJK("Yoru ni Kakeru") { t.Fatal("Latin title was incorrectly classified as CJK") }
	if got := metadataTag("title_romanized", ".flac"); got != "TITLE_ROMANIZED" { t.Fatalf("unexpected FLAC romanised-title tag: %q", got) }
	if got := metadataTag("title_romanized", ".mp3"); got != "TITLEROMANIZED" { t.Fatalf("unexpected MP3 romanised-title tag: %q", got) }
}

func TestRestoreRejectsSymlinkedBackup(t *testing.T) {
	s := testService(t)
	p, err := s.CreateProposal(context.Background(), "song.mp3", map[string]string{"title":"After"})
	if err != nil { t.Fatal(err) }
	applied, err := s.Apply(context.Background(), p.ID)
	if err != nil { t.Fatal(err) }
	outside := filepath.Join(t.TempDir(), "outside.mp3")
	if err := os.WriteFile(outside, []byte("outside data"), 0600); err != nil { t.Fatal(err) }
	if err := os.Remove(applied.BackupPath); err != nil { t.Fatal(err) }
	if err := os.Symlink(outside, applied.BackupPath); err != nil { t.Fatal(err) }
	if _, err := s.Restore(p.ID); err == nil { t.Fatal("restore accepted a symlinked backup") }
}


func TestArtworkRepairApplyAndRestoreKeepsOriginalUntilAcceptance(t *testing.T) {
	s := testService(t)
	coverDir := filepath.Join(s.DataRoot,"cache","covers")
	if err := os.MkdirAll(coverDir,0700); err != nil { t.Fatal(err) }
	cover := filepath.Join(coverDir,"cover.jpg")
	if err := os.WriteFile(cover,[]byte("validated image fixture"),0600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(s.FFprobe,[]byte("#!/bin/sh\ncase \"$*\" in *select_streams*) printf '%s' '{\"streams\":[{\"width\":800,\"height\":800}]}' ;; *) printf '%s' '{\"format\":{\"tags\":{\"title\":\"Before\",\"artist\":\"Example\"}}}' ;; esac\n"),0700); err != nil { t.Fatal(err) }
	ffmpeg := "#!/bin/sh\ninput=''\nprevious=''\noutput=''\nfor arg in \"$@\"; do if [ \"$previous\" = '-i' ] && [ -z \"$input\" ]; then input=\"$arg\"; fi; previous=\"$arg\"; output=\"$arg\"; done\ncp \"$input\" \"$output\"\n"
	if err := os.WriteFile(s.FFmpeg,[]byte(ffmpeg),0700); err != nil { t.Fatal(err) }
	track := filepath.Join(s.MusicRoot,"song.mp3")
	original, err := os.ReadFile(track)
	if err != nil { t.Fatal(err) }
	proposal, err := s.CreateArtworkProposal(context.Background(),"song.mp3",cover)
	if err != nil { t.Fatal(err) }
	if len(proposal.Changes)!=1 || proposal.Changes[0].Field!="artwork" { t.Fatalf("unexpected artwork proposal: %#v",proposal.Changes) }
	applied, err := s.Apply(context.Background(),proposal.ID)
	if err != nil { t.Fatal(err) }
	if applied.Status!="applied" { t.Fatalf("expected applied status, got %q",applied.Status) }
	if _, err := os.Stat(applied.BackupPath); err != nil { t.Fatalf("original backup missing: %v",err) }
	restored, err := s.Restore(proposal.ID)
	if err != nil { t.Fatal(err) }
	if restored.Status!="restored" { t.Fatalf("expected restored status, got %q",restored.Status) }
	got, err := os.ReadFile(track)
	if err != nil { t.Fatal(err) }
	if string(got)!=string(original) { t.Fatal("artwork restore did not recover original file") }
}

func TestAlbumArtworkAlwaysTargetsFolderEvenForEmbeddedArtworkFormats(t *testing.T) {
	s := testService(t)
	coverSource := configureFolderArtworkTestTools(t, s)
	proposal, err := s.CreateAlbumArtworkProposal(context.Background(), "song.mp3", "", coverSource)
	if err != nil { t.Fatal(err) }
	if proposal.ArtworkMode != "album-folder" {
		t.Fatalf("album artwork must use album-folder mode for MP3, got %q", proposal.ArtworkMode)
	}
	if filepath.Base(proposal.ArtworkTargetPath) != "cover.jpg" {
		t.Fatalf("unexpected album artwork target: %q", proposal.ArtworkTargetPath)
	}
	if proposal.Path != "song.mp3" {
		t.Fatalf("proposal should remain anchored to selected album track, got %q", proposal.Path)
	}
}

func TestAlbumArtworkTargetsAlbumRootWhenTrackIsInNestedDiscFolder(t *testing.T) {
	s := testService(t)
	coverSource := configureFolderArtworkTestTools(t, s)
	albumDir := filepath.Join(s.MusicRoot, "Album")
	discDir := filepath.Join(albumDir, "Disc 1")
	if err := os.MkdirAll(discDir, 0700); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(discDir, "song.mp3"), []byte("nested disc track"), 0600); err != nil { t.Fatal(err) }

	proposal, err := s.CreateAlbumArtworkProposal(context.Background(), "Album/Disc 1/song.mp3", "Album", coverSource)
	if err != nil { t.Fatal(err) }
	expected := filepath.Join(albumDir, "cover.jpg")
	if proposal.ArtworkTargetPath != expected {
		t.Fatalf("album artwork should target album root %q, got %q", expected, proposal.ArtworkTargetPath)
	}
	if proposal.ArtworkAlbumPath != "Album" || proposal.ArtworkMode != "album-folder" {
		t.Fatalf("unexpected album artwork proposal metadata: %#v", proposal)
	}
	applied, err := s.Apply(context.Background(), proposal.ID)
	if err != nil { t.Fatal(err) }
	if applied.Status != "applied" { t.Fatalf("expected applied status, got %q", applied.Status) }
	if _, err := os.Stat(expected); err != nil { t.Fatalf("album-root cover was not created: %v", err) }
	if _, err := os.Stat(filepath.Join(discDir, "cover.jpg")); !os.IsNotExist(err) {
		t.Fatalf("album art should not be written into a disc subfolder: %v", err)
	}
	restored, err := s.Restore(proposal.ID)
	if err != nil { t.Fatal(err) }
	if restored.Status != "restored" { t.Fatalf("expected restored status, got %q", restored.Status) }
	if _, err := os.Stat(expected); !os.IsNotExist(err) { t.Fatalf("restored album cover should be removed, got %v", err) }
}

func TestArtistArtworkWritesNavidromeArtistSidecarAndRestoresOriginal(t *testing.T) {
	s := testService(t)
	coverSource := configureFolderArtworkTestTools(t, s)
	artistDir := filepath.Join(s.MusicRoot, "Artist")
	albumDir := filepath.Join(artistDir, "Album")
	if err := os.MkdirAll(albumDir, 0700); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(albumDir, "song.mp3"), []byte("artist track"), 0600); err != nil { t.Fatal(err) }
	target := filepath.Join(artistDir, "artist.jpg")
	original := []byte("previous artist image")
	if err := os.WriteFile(target, original, 0600); err != nil { t.Fatal(err) }

	proposal, err := s.CreateArtistArtworkProposal(context.Background(), "Artist/Album/song.mp3", "Artist", coverSource)
	if err != nil { t.Fatal(err) }
	if proposal.ArtworkMode != "artist-folder" || proposal.ArtworkArtistPath != "Artist" || proposal.ArtworkTargetPath != target {
		t.Fatalf("unexpected artist artwork proposal: %#v", proposal)
	}
	if !proposal.ArtworkHadOriginal { t.Fatal("existing artist artwork must be backed up before replacement") }
	applied, err := s.Apply(context.Background(), proposal.ID)
	if err != nil { t.Fatal(err) }
	if applied.Status != "applied" { t.Fatalf("expected applied status, got %q", applied.Status) }
	if _, err := os.Stat(applied.BackupPath); err != nil { t.Fatalf("original artist artwork backup missing: %v", err) }
	restored, err := s.Restore(proposal.ID)
	if err != nil { t.Fatal(err) }
	if restored.Status != "restored" { t.Fatalf("expected restored status, got %q", restored.Status) }
	got, err := os.ReadFile(target)
	if err != nil { t.Fatal(err) }
	if string(got) != string(original) { t.Fatal("restore did not recover original artist artwork") }
}

func TestArtworkProposalRejectsPathsOutsidePrivateCoverCache(t *testing.T) {
	s := testService(t)
	outside := filepath.Join(t.TempDir(),"cover.jpg")
	if err := os.WriteFile(outside,[]byte("image"),0600); err != nil { t.Fatal(err) }
	if _, err := s.CreateArtworkProposal(context.Background(),"song.mp3",outside); err == nil { t.Fatal("expected external artwork path to be rejected") }
}


func configureFolderArtworkTestTools(t *testing.T, s Service) string {
	t.Helper()
	probeScript := "#!/bin/sh\ncase \"$*\" in *select_streams*) printf '%s' '{\"streams\":[{\"width\":800,\"height\":800}]}' ;; *) printf '%s' '{\"format\":{\"tags\":{\"title\":\"Before\",\"artist\":\"Example\"}}}' ;; esac\n"
	if err := os.WriteFile(s.FFprobe,[]byte(probeScript),0700); err != nil { t.Fatal(err) }
	ffmpegScript := "#!/bin/sh\ninput=''\nprevious=''\noutput=''\nfor arg in \"$@\"; do if [ \"$previous\" = '-i' ] && [ -z \"$input\" ]; then input=\"$arg\"; fi; previous=\"$arg\"; output=\"$arg\"; done\ncp \"$input\" \"$output\"\n"
	if err := os.WriteFile(s.FFmpeg,[]byte(ffmpegScript),0700); err != nil { t.Fatal(err) }
	coverDir:=filepath.Join(s.DataRoot,"cache","covers")
	if err:=os.MkdirAll(coverDir,0700); err!=nil { t.Fatal(err) }
	cover:=filepath.Join(coverDir,"new-cover.jpg")
	if err:=os.WriteFile(cover,[]byte("new cover artwork"),0600); err!=nil { t.Fatal(err) }
	return cover
}

func TestFolderArtworkFallbackRestoresPreviousCoverForOpus(t *testing.T) {
	s:=testService(t)
	coverSource:=configureFolderArtworkTestTools(t,s)
	track:=filepath.Join(s.MusicRoot,"song.opus")
	if err:=os.WriteFile(track,[]byte("original opus audio"),0600); err!=nil { t.Fatal(err) }
	targetCover:=filepath.Join(s.MusicRoot,"folder.png")
	originalCover:=[]byte("old folder cover")
	if err:=os.WriteFile(targetCover,originalCover,0644); err!=nil { t.Fatal(err) }
	proposal,err:=s.CreateArtworkProposal(context.Background(),"song.opus",coverSource)
	if err!=nil { t.Fatal(err) }
	if proposal.ArtworkMode!="folder" || !proposal.ArtworkHadOriginal { t.Fatalf("expected folder fallback with existing cover, got mode=%q hadOriginal=%v",proposal.ArtworkMode,proposal.ArtworkHadOriginal) }
	applied,err:=s.Apply(context.Background(),proposal.ID)
	if err!=nil { t.Fatal(err) }
	if applied.Status!="applied" { t.Fatalf("expected applied status, got %q",applied.Status) }
	if _,err:=os.Stat(applied.BackupPath); err!=nil { t.Fatalf("original folder cover backup missing: %v",err) }
	got,err:=os.ReadFile(targetCover)
	if err!=nil { t.Fatal(err) }
	if string(got)!="new cover artwork" { t.Fatalf("expected new folder cover, got %q",got) }
	if err:=os.Remove(targetCover); err!=nil { t.Fatal(err) }
	restored,err:=s.Restore(proposal.ID)
	if err!=nil { t.Fatal(err) }
	if restored.Status!="restored" { t.Fatalf("expected restored status, got %q",restored.Status) }
	got,err=os.ReadFile(targetCover)
	if err!=nil { t.Fatal(err) }
	if string(got)!=string(originalCover) { t.Fatal("folder artwork restore did not recover the original cover") }
}

func TestFolderArtworkFallbackCreatesCoverAndAcceptsForWAV(t *testing.T) {
	s:=testService(t)
	coverSource:=configureFolderArtworkTestTools(t,s)
	track:=filepath.Join(s.MusicRoot,"song.wav")
	if err:=os.WriteFile(track,[]byte("original wav audio"),0600); err!=nil { t.Fatal(err) }
	targetCover:=filepath.Join(s.MusicRoot,"cover.jpg")
	proposal,err:=s.CreateArtworkProposal(context.Background(),"song.wav",coverSource)
	if err!=nil { t.Fatal(err) }
	if proposal.ArtworkMode!="folder" || proposal.ArtworkHadOriginal { t.Fatalf("expected new folder cover mode, got %#v",proposal) }
	applied,err:=s.Apply(context.Background(),proposal.ID)
	if err!=nil { t.Fatal(err) }
	if applied.Status!="applied" { t.Fatalf("expected applied status, got %q",applied.Status) }
	if _,err:=os.Stat(targetCover); err!=nil { t.Fatalf("folder cover was not created: %v",err) }
	accepted,err:=s.Accept(proposal.ID)
	if err!=nil { t.Fatal(err) }
	if accepted.Status!="accepted" { t.Fatalf("expected accepted status, got %q",accepted.Status) }
	if _,err:=os.Stat(targetCover); err!=nil { t.Fatal("accepted folder cover was unexpectedly removed") }
}


func TestFolderArtworkRestoreRemovesNewCoverWhenNoOriginalExisted(t *testing.T) {
	s:=testService(t)
	coverSource:=configureFolderArtworkTestTools(t,s)
	track:=filepath.Join(s.MusicRoot,"song.opus")
	if err:=os.WriteFile(track,[]byte("original opus audio"),0600); err!=nil { t.Fatal(err) }
	targetCover:=filepath.Join(s.MusicRoot,"cover.jpg")
	proposal,err:=s.CreateArtworkProposal(context.Background(),"song.opus",coverSource)
	if err!=nil { t.Fatal(err) }
	applied,err:=s.Apply(context.Background(),proposal.ID)
	if err!=nil { t.Fatal(err) }
	if applied.Status!="applied" { t.Fatalf("expected applied status, got %q",applied.Status) }
	if _,err:=os.Stat(targetCover); err!=nil { t.Fatalf("folder cover was not created: %v",err) }
	restored,err:=s.Restore(proposal.ID)
	if err!=nil { t.Fatal(err) }
	if restored.Status!="restored" { t.Fatalf("expected restored status, got %q",restored.Status) }
	if _,err:=os.Stat(targetCover); !os.IsNotExist(err) { t.Fatalf("new folder cover should be removed on restore, got %v",err) }
}


func TestFolderArtworkAcceptRemovesRollbackBackup(t *testing.T) {
	s:=testService(t)
	coverSource:=configureFolderArtworkTestTools(t,s)
	track:=filepath.Join(s.MusicRoot,"song.opus")
	if err:=os.WriteFile(track,[]byte("original opus audio"),0600); err!=nil { t.Fatal(err) }
	targetCover:=filepath.Join(s.MusicRoot,"cover.jpg")
	if err:=os.WriteFile(targetCover,[]byte("old folder cover"),0644); err!=nil { t.Fatal(err) }
	proposal,err:=s.CreateArtworkProposal(context.Background(),"song.opus",coverSource)
	if err!=nil { t.Fatal(err) }
	applied,err:=s.Apply(context.Background(),proposal.ID)
	if err!=nil { t.Fatal(err) }
	backup:=applied.BackupPath
	if _,err:=os.Stat(backup); err!=nil { t.Fatalf("expected rollback backup before acceptance: %v",err) }
	accepted,err:=s.Accept(proposal.ID)
	if err!=nil { t.Fatal(err) }
	if accepted.Status!="accepted" { t.Fatalf("expected accepted status, got %q",accepted.Status) }
	if _,err:=os.Stat(backup); !os.IsNotExist(err) { t.Fatalf("rollback backup should be removed after acceptance, got %v",err) }
}


func TestManualMusicBrainzIdentifiersRequireUUIDs(t *testing.T) {
	s := testService(t)
	for _, field := range []string{"musicbrainz_track_id", "musicbrainz_artist_id"} {
		_, err := s.CreateProposal(context.Background(), "song.mp3", map[string]string{field: "not-a-mbid"})
		if err == nil || !strings.Contains(err.Error(), "expected a MusicBrainz UUID") {
			t.Fatalf("%s should reject malformed identifiers, got %v", field, err)
		}
	}
}

func TestManualMusicBrainzIdentifiersAreAcceptedAndMappedToStandardTags(t *testing.T) {
	s := testService(t)
	recordingID := "12345678-1234-4234-8234-123456789abc"
	artistID := "abcdefab-1234-4234-8234-123456789abc"
	proposal, err := s.CreateProposal(context.Background(), "song.mp3", map[string]string{
		"musicbrainz_track_id": recordingID,
		"musicbrainz_artist_id": artistID,
	})
	if err != nil { t.Fatal(err) }
	if len(proposal.Changes) != 2 { t.Fatalf("expected both identifier changes, got %#v", proposal.Changes) }
	if got := metadataTag("musicbrainz_track_id", ".mp3"); got != "MusicBrainz Track Id" {
		t.Fatalf("unexpected MP3 recording MBID tag: %q", got)
	}
	if got := metadataTag("musicbrainz_artist_id", ".flac"); got != "MusicBrainz_ArtistId" {
		t.Fatalf("unexpected FLAC artist MBID tag: %q", got)
	}
	if got := metadataTag("musicbrainz_track_id", ".ogg"); got != "MusicBrainz_TrackId" {
		t.Fatalf("unexpected Ogg recording MBID tag: %q", got)
	}
}


func TestArtworkTextMatchScore(t *testing.T) {
	cases := []struct {
		wanted string
		candidate string
		want int
	}{
		{wanted: "Song Title", candidate: "Song Title", want: 3},
		{wanted: "Song Title", candidate: "Song Title (Live)", want: 1},
		{wanted: "Different Song", candidate: "Song Title", want: 0},
		{wanted: "", candidate: "Song Title", want: 0},
	}
	for _, test := range cases {
		if got := artworkTextMatchScore(test.wanted, test.candidate); got != test.want {
			t.Errorf("artworkTextMatchScore(%q, %q) = %d, want %d", test.wanted, test.candidate, got, test.want)
		}
	}
}


func TestSuggestYTMusicArtworkUsesConfiguredBrowserAuthAndSearchScript(t *testing.T) {
	s := testService(t)
	authDir := filepath.Join(t.TempDir(), "web-config")
	if err := os.MkdirAll(authDir, 0700); err != nil { t.Fatal(err) }
	authFile := filepath.Join(authDir, "browser.json")
	if err := os.WriteFile(authFile, []byte("{}"), 0600); err != nil { t.Fatal(err) }
	s.YTMusicAuthFile = authFile
	binDir := t.TempDir()
	python := filepath.Join(binDir, "python3")
	if err := os.WriteFile(python, []byte("#!/bin/sh\nprintf '%s' '[]'\n"), 0700); err != nil { t.Fatal(err) }
	oldPath := os.Getenv("PATH")
	if err := os.Setenv("PATH", binDir+string(os.PathListSeparator)+oldPath); err != nil { t.Fatal(err) }
	t.Cleanup(func(){ _ = os.Setenv("PATH", oldPath) })
	suggestion, err := s.SuggestYTMusicArtwork(context.Background(), "song.mp3")
	if err != nil { t.Fatal(err) }
	if suggestion.Found { t.Fatal("empty YouTube Music result list must not produce an artwork suggestion") }
}

func TestSuggestYTMusicArtworkRequiresConfiguredAuthPath(t *testing.T) {
	s := testService(t)
	_, err := s.SuggestYTMusicArtwork(context.Background(), "song.mp3")
	if err == nil || !strings.Contains(err.Error(), "authentication path is not configured") {
		t.Fatalf("expected a clear missing-auth-path error, got %v", err)
	}
}


func TestAcceptMovesTrackIntoExistingAlbumFolderAndKeepsCurationSide(t *testing.T) {
	s := testService(t)
	s.AlbumArtworkLookup = func(context.Context, string) (string, error) { return "", nil }
	oldAlbum := filepath.Join(s.MusicRoot, "non-curated", "Example Artist", "Old Album")
	newAlbum := filepath.Join(s.MusicRoot, "non-curated", "Example Artist", "New Album")
	if err := os.MkdirAll(oldAlbum, 0700); err != nil { t.Fatal(err) }
	if err := os.MkdirAll(newAlbum, 0700); err != nil { t.Fatal(err) }
	source := filepath.Join(oldAlbum, "01 - Song.mp3")
	if err := os.WriteFile(source, []byte("audio"), 0600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(newAlbum, "02 - Existing.mp3"), []byte("other audio"), 0600); err != nil { t.Fatal(err) }
	relative := "non-curated/Example Artist/Old Album/01 - Song.mp3"
	proposal, err := s.CreateProposal(context.Background(), relative, map[string]string{"album":"New Album"})
	if err != nil { t.Fatal(err) }
	if _, err := s.Apply(context.Background(), proposal.ID); err != nil { t.Fatal(err) }
	accepted, err := s.AcceptContext(context.Background(), proposal.ID)
	if err != nil { t.Fatal(err) }
	expected := filepath.Join(newAlbum, "01 - Song.mp3")
	if _, err := os.Stat(expected); err != nil { t.Fatalf("track was not moved into existing album: %v", err) }
	if _, err := os.Stat(source); !os.IsNotExist(err) { t.Fatalf("old track location still exists: %v", err) }
	if accepted.Path != "non-curated/Example Artist/New Album/01 - Song.mp3" {
		t.Fatalf("proposal path was not updated: %q", accepted.Path)
	}
	if accepted.OriginalPath != relative { t.Fatalf("original path should remain available for catalogue synchronization: %q", accepted.OriginalPath) }
}

func TestAcceptCreatesAlbumFolderAndPreservesDiscSubfolder(t *testing.T) {
	s := testService(t)
	s.AlbumArtworkLookup = func(context.Context, string) (string, error) { return "", nil }
	oldAlbum := filepath.Join(s.MusicRoot, "curated", "Example Artist", "Old Album", "Disc 1")
	if err := os.MkdirAll(oldAlbum, 0700); err != nil { t.Fatal(err) }
	source := filepath.Join(oldAlbum, "01 - Song.flac")
	if err := os.WriteFile(source, []byte("audio"), 0600); err != nil { t.Fatal(err) }
	relative := "curated/Example Artist/Old Album/Disc 1/01 - Song.flac"
	proposal, err := s.CreateProposal(context.Background(), relative, map[string]string{"album":"New: Album?"})
	if err != nil { t.Fatal(err) }
	if _, err := s.Apply(context.Background(), proposal.ID); err != nil { t.Fatal(err) }
	accepted, err := s.AcceptContext(context.Background(), proposal.ID)
	if err != nil { t.Fatal(err) }
	expected := filepath.Join(s.MusicRoot, "curated", "Example Artist", "New- Album-", "Disc 1", "01 - Song.flac")
	if _, err := os.Stat(expected); err != nil { t.Fatalf("track was not moved into sanitized album folder with disc path preserved: %v", err) }
	if accepted.Path != "curated/Example Artist/New- Album-/Disc 1/01 - Song.flac" {
		t.Fatalf("unexpected relocated path: %q", accepted.Path)
	}
}

func TestAlbumRelocationRefusesDestinationCollision(t *testing.T) {
	s := testService(t)
	s.AlbumArtworkLookup = func(context.Context, string) (string, error) { return "", nil }
	oldAlbum := filepath.Join(s.MusicRoot, "Artist", "Old Album")
	newAlbum := filepath.Join(s.MusicRoot, "Artist", "New Album")
	if err := os.MkdirAll(oldAlbum, 0700); err != nil { t.Fatal(err) }
	if err := os.MkdirAll(newAlbum, 0700); err != nil { t.Fatal(err) }
	source := filepath.Join(oldAlbum, "song.mp3")
	destination := filepath.Join(newAlbum, "song.mp3")
	if err := os.WriteFile(source, []byte("source audio"), 0600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(destination, []byte("destination audio"), 0600); err != nil { t.Fatal(err) }
	proposal, err := s.CreateProposal(context.Background(), "Artist/Old Album/song.mp3", map[string]string{"album":"New Album"})
	if err != nil { t.Fatal(err) }
	if _, err := s.Apply(context.Background(), proposal.ID); err != nil { t.Fatal(err) }
	if _, err := s.AcceptContext(context.Background(), proposal.ID); err == nil || !strings.Contains(err.Error(), "already contains a file") {
		t.Fatalf("expected destination collision, got %v", err)
	}
	if got, _ := os.ReadFile(source); string(got) != "audio" {
		t.Fatalf("source track was unexpectedly lost: %q", got)
	}
	if got, _ := os.ReadFile(destination); string(got) != "destination audio" {
		t.Fatalf("existing destination track was overwritten: %q", got)
	}
}

func TestSafeFolderComponentRejectsTraversalAndSanitizesSeparators(t *testing.T) {
	if got := safeFolderComponent("../"); got != "" { t.Fatalf("expected traversal-only album name to be rejected, got %q", got) }
	if got := safeFolderComponent("New: Album?"); got != "New- Album-" { t.Fatalf("unexpected sanitized album name %q", got) }
}


func TestRestoreReturnsRelocatedTrackToOriginalAlbumPath(t *testing.T) {
	s := testService(t)
	oldDir := filepath.Join(s.MusicRoot, "Artist", "Old Album")
	if err := os.MkdirAll(oldDir, 0700); err != nil { t.Fatal(err) }
	source := filepath.Join(oldDir, "song.mp3")
	original := []byte("audio before metadata change")
	if err := os.WriteFile(source, original, 0600); err != nil { t.Fatal(err) }
	proposal, err := s.CreateProposal(context.Background(), "Artist/Old Album/song.mp3", map[string]string{"album":"New Album"})
	if err != nil { t.Fatal(err) }
	applied, err := s.Apply(context.Background(), proposal.ID)
	if err != nil { t.Fatal(err) }
	newRelative, err := s.relocateTrackForAlbum(applied.Path, "New Album")
	if err != nil { t.Fatal(err) }
	applied.Path = newRelative
	if err := s.saveProposal(applied); err != nil { t.Fatal(err) }
	restored, err := s.Restore(proposal.ID)
	if err != nil { t.Fatal(err) }
	if restored.Path != "Artist/Old Album/song.mp3" || restored.Status != "restored" {
		t.Fatalf("restore did not reset original path/state: %#v", restored)
	}
	got, err := os.ReadFile(source)
	if err != nil { t.Fatal(err) }
	if string(got) != string(original) { t.Fatal("restore did not recover original audio bytes") }
	if _, err := os.Stat(filepath.Join(s.MusicRoot, "Artist", "New Album", "song.mp3")); !os.IsNotExist(err) {
		t.Fatalf("relocated copy should no longer exist after restore: %v", err)
	}
}
