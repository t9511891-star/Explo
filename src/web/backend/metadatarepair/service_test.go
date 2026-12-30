package metadatarepair

import (
	"context"
	"encoding/json"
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
	if err := os.WriteFile(ffprobe, []byte("#!/bin/sh\ncase \"$*\" in\n  *-show_packets*) printf '%s\\n' 'SHA256:fixture-audio-packet' ;;\n  *) printf '%s' '{\"format\":{\"tags\":{\"title\":\"Before\",\"artist\":\"Example\"}}}' ;;\nesac\n"), 0700); err != nil { t.Fatal(err) }
	script := "#!/bin/sh\ninput=''\nprevious=''\noutput=''\nfor arg in \"$@\"; do\n  if [ \"$previous\" = '-i' ]; then input=\"$arg\"; fi\n  previous=\"$arg\"\n  output=\"$arg\"\ndone\ncp \"$input\" \"$output\"\n"
	if err := os.WriteFile(ffmpeg, []byte(script), 0700); err != nil { t.Fatal(err) }
	track := filepath.Join(music, "song.mp3")
	if err := os.WriteFile(track, []byte("original audio fixture"), 0600); err != nil { t.Fatal(err) }
	return Service{MusicRoot: music, DataRoot: data, FFmpeg: ffmpeg, FFprobe: ffprobe}
}

func setTestFFprobeTags(t *testing.T, s Service, tags map[string]string) {
	t.Helper()
	payload, err := json.Marshal(map[string]any{"format": map[string]any{"tags": tags}})
	if err != nil { t.Fatal(err) }
	script := "#!/bin/sh\ncase \"$*\" in\n  *-show_packets*) printf '%s\\n' 'SHA256:fixture-audio-packet' ;;\n  *) printf '%s' '" + strings.ReplaceAll(string(payload), "'", "'\\''") + "' ;;\nesac\n"
	if err := os.WriteFile(s.FFprobe, []byte(script), 0700); err != nil { t.Fatal(err) }
}

func TestCreateProposalRequiresSafeRelativeTrackPath(t *testing.T) {
	s := testService(t)
	_, err := s.CreateProposal(context.Background(), "../outside.mp3", map[string]string{"title":"After"})
	if err == nil { t.Fatal("expected path traversal to be rejected") }
	_, err = s.CreateProposal(context.Background(), "song.mp3", map[string]string{"unknown":"value"})
	if err == nil || !strings.Contains(err.Error(), "unsupported metadata field") { t.Fatalf("unexpected unsupported-field error: %v", err) }
}

func TestOrdinaryReleaseVerificationPreservesMarkedCoverIdentity(t *testing.T) {
	s := testService(t)
	ffprobe := filepath.Join(filepath.Dir(s.FFprobe), "ffprobe-cover")
	s.FFprobe = ffprobe
script := `#!/bin/sh
printf '%s' '{"format":{"tags":{"title":"Cover Display Title","artist":"Cover Artist","EXPLO_IS_COVER":"1","EXPLO_COVER_APPROVED":"1"}}}'
`
	if err := os.WriteFile(ffprobe, []byte(script), 0700); err != nil { t.Fatal(err) }
	proposal, err := s.CreateProposal(context.Background(), "song.mp3", map[string]string{
		"title": "Original Song", "artist": "Original Artist", "album": "Original Release",
		"musicbrainz_artist_ids": "c23e4567-e89b-12d3-a456-426614174000",
		"musicbrainz_album_artist_ids": "d23e4567-e89b-12d3-a456-426614174000",
		"musicbrainz_album_id": "b23e4567-e89b-12d3-a456-426614174000",
	})
	if err != nil { t.Fatal(err) }
	if _, ok := proposal.Proposed["title"]; ok { t.Fatal("ordinary release verification must not replace the cover display title") }
	if _, ok := proposal.Proposed["artist"]; ok { t.Fatal("ordinary release verification must not replace the cover artist") }
	if _, ok := proposal.Proposed["album"]; ok { t.Fatal("ordinary release verification must not replace the cover album grouping") }
	if _, ok := proposal.Proposed["musicbrainz_artist_ids"]; ok { t.Fatal("ordinary release verification must not replace the cover artist IDs") }
	if _, ok := proposal.Proposed["musicbrainz_album_artist_ids"]; ok { t.Fatal("ordinary release verification must not replace the cover album-artist IDs") }
	if proposal.Proposed["musicbrainz_album_id"] == "" { t.Fatal("original release identity should still be refreshable") }
	if len(proposal.Changes) != 1 { t.Fatalf("expected only the original release ID change, got %#v", proposal.Changes) }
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

func TestAcceptedCoverUsesDisplayTitleAndArtistForFilename(t *testing.T) {
	s := testService(t)
	proposal, err := s.CreateProposal(context.Background(), "song.mp3", map[string]string{
		"title": "Cover Display Title", "artist": "Cover Artist",
		"explo_is_cover": "1", "explo_cover_title": "Cover Display Title",
		"explo_cover_artist": "Cover Artist",
		"explo_cover_original_release_id": "b23e4567-e89b-12d3-a456-426614174000",
		"explo_cover_original_release_title": "Original Album",
		"explo_cover_original_release_artist": "Original Album Artist",
		"explo_cover_original_release_artist_ids": "c23e4567-e89b-12d3-a456-426614174000,d23e4567-e89b-12d3-a456-426614174000",
	})
	if err != nil { t.Fatal(err) }
	setTestFFprobeTags(t, s, map[string]string{"title":"Cover Display Title","artist":"Cover Artist","EXPLO_IS_COVER":"1","EXPLO_COVER_TITLE":"Cover Display Title","EXPLO_COVER_ARTIST":"Cover Artist","EXPLO_COVER_ORIGINAL_RELEASE_ID":"b23e4567-e89b-12d3-a456-426614174000","EXPLO_COVER_ORIGINAL_RELEASE_TITLE":"Original Album","EXPLO_COVER_ORIGINAL_RELEASE_ARTIST":"Original Album Artist","EXPLO_COVER_ORIGINAL_RELEASE_ARTIST_IDS":"c23e4567-e89b-12d3-a456-426614174000,d23e4567-e89b-12d3-a456-426614174000"})
	preflightTags, err := s.readTags(context.Background(), filepath.Join(s.MusicRoot, "song.mp3"))
	if err != nil { t.Fatal(err) }
	if preflightTags["explo_cover_original_release_artist_ids"] != "c23e4567-e89b-12d3-a456-426614174000,d23e4567-e89b-12d3-a456-426614174000" { t.Fatalf("preflight original release artist IDs = %q", preflightTags["explo_cover_original_release_artist_ids"]) }
	if _, err := s.Apply(context.Background(), proposal.ID); err != nil { t.Fatal(err) }
	accepted, err := s.Accept(proposal.ID)
	if err != nil { t.Fatal(err) }
	want := filepath.Join(s.MusicRoot, "Cover-Display-Title-Cover-Artist.mp3")
	if _, err := os.Stat(want); err != nil { t.Fatalf("accepted cover filename missing: %v", err) }
	if accepted.Path != "Cover-Display-Title-Cover-Artist.mp3" { t.Fatalf("accepted path = %q", accepted.Path) }
	if _, err := os.Stat(filepath.Join(s.MusicRoot, "song.mp3")); !os.IsNotExist(err) { t.Fatal("original filename should no longer exist after accepted rename") }
}

func TestOrdinaryReleaseVerificationDoesNotRenameMarkedCover(t *testing.T) {
	s := testService(t)
	setTestFFprobeTags(t, s, map[string]string{
		"title":"Cover Display Title", "artist":"Cover Artist",
		"EXPLO_IS_COVER":"1", "EXPLO_COVER_APPROVED":"1",
		"EXPLO_COVER_TITLE":"Cover Display Title", "EXPLO_COVER_ARTIST":"Cover Artist",
	})
	proposal, err := s.CreateProposal(context.Background(), "song.mp3", map[string]string{
		"title":"Original Song", "artist":"Original Artist", "album":"Original Release",
		"title_romanized":"Original Romanized",
	})
	if err != nil { t.Fatal(err) }
	setTestFFprobeTags(t, s, map[string]string{
		"title":"Cover Display Title", "artist":"Cover Artist",
		"EXPLO_IS_COVER":"1", "EXPLO_COVER_APPROVED":"1",
		"EXPLO_COVER_TITLE":"Cover Display Title", "EXPLO_COVER_ARTIST":"Cover Artist",
		"title_romanized":"Original Romanized",
	})
	if _, err := s.Apply(context.Background(), proposal.ID); err != nil { t.Fatal(err) }
	if _, err := s.Accept(proposal.ID); err != nil { t.Fatal(err) }
	if _, err := os.Stat(filepath.Join(s.MusicRoot, "song.mp3")); err != nil {
		t.Fatal("ordinary release verification must keep the cover filename unchanged")
	}
	if _, err := os.Stat(filepath.Join(s.MusicRoot, "Original-Romanized-Cover-Artist.mp3")); err == nil {
		t.Fatal("ordinary release verification renamed a marked cover to the original romanised title")
	}
}

func TestCoverFilenameCollisionKeepsAppliedFileAndRollbackBackup(t *testing.T) {
	s := testService(t)
	destination := filepath.Join(s.MusicRoot, "Cover-Display-Title-Cover-Artist.mp3")
	if err := os.WriteFile(destination, []byte("existing destination"), 0600); err != nil { t.Fatal(err) }
	proposal, err := s.CreateProposal(context.Background(), "song.mp3", map[string]string{
		"title": "Cover Display Title", "artist": "Cover Artist",
		"explo_is_cover": "1", "explo_cover_title": "Cover Display Title",
		"explo_cover_artist": "Cover Artist",
	})
	if err != nil { t.Fatal(err) }
	setTestFFprobeTags(t, s, map[string]string{"title":"Cover Display Title","artist":"Cover Artist","EXPLO_IS_COVER":"1","EXPLO_COVER_TITLE":"Cover Display Title","EXPLO_COVER_ARTIST":"Cover Artist"})
	applied, err := s.Apply(context.Background(), proposal.ID)
	if err != nil { t.Fatal(err) }
	if _, err := s.Accept(proposal.ID); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected destination collision to block acceptance, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(s.MusicRoot, "song.mp3")); err != nil { t.Fatal("original source path should remain after collision") }
	if _, err := os.Stat(destination); err != nil { t.Fatal("pre-existing destination should remain untouched") }
	if _, err := os.Stat(applied.BackupPath); err != nil { t.Fatal("rollback backup must remain available after rename collision") }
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

func TestRomanisationProposalChangesOnlyRomanisedTitle(t *testing.T) {
	s := testService(t)
	proposal, err := s.CreateProposal(context.Background(), "song.mp3", map[string]string{"title_romanized": "Saitei Kaiwai"})
	if err != nil { t.Fatal(err) }
	if len(proposal.Proposed) != 1 || proposal.Proposed["title_romanized"] != "Saitei Kaiwai" {
		t.Fatalf("romanisation proposal included unexpected fields: %#v", proposal.Proposed)
	}
	if len(proposal.Changes) != 1 || proposal.Changes[0].Field != "title_romanized" {
		t.Fatalf("expected exactly one TITLEROMANIZED change, got %#v", proposal.Changes)
	}
}

func TestArtistCreditTagMappings(t *testing.T) {
	for _, extension := range []string{".mp3", ".flac", ".opus", ".ogg"} {
		if got := metadataTag("artist_credit", extension); got == "" {
			t.Errorf("artist credit tag missing for %s", extension)
		}
		if got := metadataTag("album_artist_credit", extension); got == "" {
			t.Errorf("album artist credit tag missing for %s", extension)
		}
	}
	if got := metadataTag("artist_credit", ".flac"); got != "ARTIST_CREDIT" {
		t.Fatalf("FLAC artist-credit tag = %q", got)
	}
	if got := metadataTag("album_artist_credit", ".flac"); got != "ALBUMARTIST_CREDIT" {
		t.Fatalf("FLAC album-artist-credit tag = %q", got)
	}
	if got := metadataTag("artist_credit", ".mp3"); got != "ARTIST_CREDIT" {
		t.Fatalf("MP3 artist-credit tag = %q", got)
	}
	if got := metadataTag("album_artist_credit", ".mp3"); got != "ALBUM_ARTIST_CREDIT" {
		t.Fatalf("MP3 album-artist-credit tag = %q", got)
	}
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
	if err := os.WriteFile(s.FFprobe,[]byte("#!/bin/sh\ncase \"$*\" in *show_packets*) printf '%s\\n' 'SHA256:fixture-audio-packet' ;; *select_streams*) printf '%s' '{\"streams\":[{\"width\":800,\"height\":800}]}' ;; *) printf '%s' '{\"format\":{\"tags\":{\"title\":\"Before\",\"artist\":\"Example\"}}}' ;; esac\n"),0700); err != nil { t.Fatal(err) }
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


func TestApplyBatchAppliesOnlyExplicitProposalsAndCompletesJournal(t *testing.T) {
	s := testService(t)
	if err := os.WriteFile(filepath.Join(s.MusicRoot, "second.mp3"), []byte("second original"), 0600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(s.MusicRoot, "third.mp3"), []byte("third original"), 0600); err != nil { t.Fatal(err) }
	first, err := s.CreateProposal(context.Background(), "song.mp3", map[string]string{"title":"First"})
	if err != nil { t.Fatal(err) }
	second, err := s.CreateProposal(context.Background(), "second.mp3", map[string]string{"title":"Second"})
	if err != nil { t.Fatal(err) }
	untouched, err := s.CreateProposal(context.Background(), "third.mp3", map[string]string{"title_romanized":"Untouched"})
	if err != nil { t.Fatal(err) }
	results, err := s.ApplyBatch(context.Background(), []string{first.ID, second.ID})
	if err != nil { t.Fatal(err) }
	if len(results) != 2 || results[0].Status != "applied" || results[1].Status != "applied" { t.Fatalf("unexpected batch results: %#v", results) }
	for _, result := range results {
		journalDir := filepath.Join(s.DataRoot, "metadata-repairs", "batches")
		entries, readErr := os.ReadDir(journalDir)
		if readErr != nil || len(entries) != 1 { t.Fatalf("expected one durable batch journal, entries=%d err=%v", len(entries), readErr) }
		var journal metadataBatchJournal
		data, readErr := os.ReadFile(filepath.Join(journalDir, entries[0].Name()))
		if readErr != nil { t.Fatal(readErr) }
		if err := json.Unmarshal(data, &journal); err != nil { t.Fatal(err) }
		if journal.Status != "completed" { t.Fatalf("batch journal status = %q", journal.Status) }
		_ = result
	}
	untouchedAfter, err := s.GetProposal(untouched.ID)
	if err != nil { t.Fatal(err) }
	if untouchedAfter.Status != "pending" { t.Fatalf("unselected proposal was changed: %q", untouchedAfter.Status) }
	thirdBytes, err := os.ReadFile(filepath.Join(s.MusicRoot, "third.mp3"))
	if err != nil || string(thirdBytes) != "third original" { t.Fatal("unselected track was modified") }
}

func TestApplyBatchRollsBackEarlierTracksWhenLaterRemuxFails(t *testing.T) {
	s := testService(t)
	if err := os.WriteFile(filepath.Join(s.MusicRoot, "second.mp3"), []byte("second original"), 0600); err != nil { t.Fatal(err) }
	first, err := s.CreateProposal(context.Background(), "song.mp3", map[string]string{"title":"First"})
	if err != nil { t.Fatal(err) }
	second, err := s.CreateProposal(context.Background(), "second.mp3", map[string]string{"title":"Second"})
	if err != nil { t.Fatal(err) }
	script := "#!/bin/sh\noutput=''\ninput=''\nprevious=''\nfor arg in \"$@\"; do if [ \"$previous\" = '-i' ]; then input=\"$arg\"; fi; previous=\"$arg\"; output=\"$arg\"; done\ncase \"$output\" in *"+second.ID+"*) echo simulated second-track failure >&2; exit 1;; esac\ncp \"$input\" \"$output\"\n"
	if err := os.WriteFile(s.FFmpeg, []byte(script), 0700); err != nil { t.Fatal(err) }
	_, err = s.ApplyBatch(context.Background(), []string{first.ID, second.ID})
	if err == nil || !strings.Contains(err.Error(), "all previously applied tracks were restored") { t.Fatalf("expected fully rolled-back batch error, got %v", err) }
	p, err := s.GetProposal(first.ID)
	if err != nil { t.Fatal(err) }
	if p.Status != "restored" { t.Fatalf("first proposal state after rollback = %q", p.Status) }
	if _, err := os.Stat(filepath.Join(s.backupDir(), first.ID+".mp3")); !os.IsNotExist(err) { t.Fatal("rolled-back batch retained an unnecessary backup") }
}

func TestApplyBatchRecoversInterruptedBatchBeforeStartingAnother(t *testing.T) {
	s := testService(t)
	if err := os.WriteFile(filepath.Join(s.MusicRoot, "second.mp3"), []byte("second original"), 0600); err != nil { t.Fatal(err) }
	interrupted, err := s.CreateProposal(context.Background(), "song.mp3", map[string]string{"title":"Interrupted"})
	if err != nil { t.Fatal(err) }
	if _, err := s.applyLocked(context.Background(), interrupted.ID); err != nil { t.Fatal(err) }
	batchID, err := newID()
	if err != nil { t.Fatal(err) }
	if err := s.saveBatchJournal(metadataBatchJournal{ID:batchID, ProposalIDs:[]string{interrupted.ID}, Status:"applying", UpdatedAt:nowUTC()}); err != nil { t.Fatal(err) }
	next, err := s.CreateProposal(context.Background(), "second.mp3", map[string]string{"title":"Next"})
	if err != nil { t.Fatal(err) }
	if _, err := s.ApplyBatch(context.Background(), []string{next.ID}); err != nil { t.Fatal(err) }
	recovered, err := s.GetProposal(interrupted.ID)
	if err != nil { t.Fatal(err) }
	if recovered.Status != "restored" { t.Fatalf("interrupted proposal state = %q", recovered.Status) }
}

func TestMusicBrainzArtistIDListValidationAndTagMapping(t *testing.T) {
 s := testService(t)
 valid := "123e4567-e89b-12d3-a456-426614174000;223e4567-e89b-12d3-a456-426614174000"
 proposal, err := s.CreateProposal(context.Background(), "song.mp3", map[string]string{"musicbrainz_artist_ids": valid})
 if err != nil { t.Fatalf("valid ordered artist ID list rejected: %v", err) }
 if proposal.Proposed["musicbrainz_artist_ids"] != valid { t.Fatalf("artist IDs changed during preview: %q", proposal.Proposed["musicbrainz_artist_ids"]) }
 if _, err := s.CreateProposal(context.Background(), "song.mp3", map[string]string{"musicbrainz_artist_ids": "123e4567-e89b-12d3-a456-426614174000;not-a-uuid"}); err == nil {
  t.Fatal("invalid member of artist ID list was accepted")
 }
 if _, err := s.CreateProposal(context.Background(), "song.mp3", map[string]string{"musicbrainz_release_track_id": "not-a-uuid"}); err == nil {
  t.Fatal("invalid MusicBrainz release-track ID was accepted")
 }
 albumArtistID := "123e4567-e89b-12d3-a456-426614174000"
 albumArtistIDs := albumArtistID + ";223e4567-e89b-12d3-a456-426614174000"
 if proposal, err := s.CreateProposal(context.Background(), "song.mp3", map[string]string{"musicbrainz_album_artist_ids": albumArtistIDs}); err != nil {
  t.Fatalf("valid ordered album-artist ID list rejected: %v", err)
 } else if proposal.Proposed["musicbrainz_album_artist_ids"] != albumArtistIDs {
  t.Fatalf("ordered album-artist ID list changed during preview: %q", proposal.Proposed["musicbrainz_album_artist_ids"])
 }
 if _, err := s.CreateProposal(context.Background(), "song.mp3", map[string]string{"musicbrainz_album_artist_ids": albumArtistID + ";not-a-uuid"}); err == nil {
  t.Fatal("invalid member of album artist ID list was accepted")
 }
 if _, err := s.CreateProposal(context.Background(), "song.mp3", map[string]string{"musicbrainz_album_artist_id": albumArtistID}); err != nil {
  t.Fatalf("valid singular album-artist ID rejected: %v", err)
 }
 if _, err := s.CreateProposal(context.Background(), "song.mp3", map[string]string{"musicbrainz_album_artist_id": valid}); err == nil {
  t.Fatal("multiple IDs were accepted in the singular album-artist field")
 }

 for _, extension := range []string{".mp3", ".flac", ".opus", ".ogg", ".ape"} {
  if got := metadataTag("musicbrainz_artist_ids", extension); got == "" { t.Errorf("artist ID list tag missing for %s", extension) }
 }
}

func TestVerifiedReleaseMetadataTagMappings(t *testing.T) {
	fields := []string{
		"musicbrainz_album_id", "musicbrainz_release_group_id",
		"musicbrainz_track_id", "musicbrainz_release_track_id",
		"musicbrainz_artist_id", "musicbrainz_artist_ids",
		"musicbrainz_album_artist_id", "musicbrainz_album_artist_ids", "release_type", "release_status",
		"explo_verified", "explo_verification_version",
		"explo_verification_method", "explo_verified_at", "explo_evidence_hash", "explo_single_collection_id",
		"explo_preferred_album_id", "explo_cover_relation_id", "explo_cover_approved",
		"explo_cover_original_title", "explo_cover_original_artist", "explo_cover_original_artist_ids",
		"explo_cover_original_recording_id", "explo_is_cover", "explo_cover_title", "explo_cover_artist", "explo_cover_original_release_id",
	}
	extensions := []string{".mp3", ".flac", ".opus", ".ogg", ".ape"}
	for _, extension := range extensions {
		for _, field := range fields {
			if got := metadataTag(field, extension); strings.TrimSpace(got) == "" {
				t.Errorf("verified-release field %q has no tag mapping for %s", field, extension)
			}
		}
	}
	for _, field := range fields {
		if !requiresMetadataReadback(field) {
			t.Errorf("verified-release field %q is not included in metadata read-back validation", field)
		}
	}
}

func TestCreateProposalWithExpectedHashRejectsChangedCatalogueSnapshot(t *testing.T) {
 s := testService(t)
 expected, err := fileSHA256(filepath.Join(s.MusicRoot, "song.mp3"))
 if err != nil { t.Fatal(err) }
 proposal, err := s.CreateProposalWithExpectedHash(context.Background(), "song.mp3", map[string]string{"title":"After"}, expected)
 if err != nil { t.Fatalf("matching catalogue hash rejected: %v", err) }
 if proposal.Status != "pending" { t.Fatalf("proposal status = %q", proposal.Status) }
 if _, err := s.CreateProposalWithExpectedHash(context.Background(), "song.mp3", map[string]string{"title":"Different"}, strings.Repeat("0", 64)); !errors.Is(err, ErrConflict) {
  t.Fatalf("stale catalogue hash error = %v, want ErrConflict", err)
 }
}

func TestAlbumArtistMusicBrainzFieldAcceptsOnlyOneUUID(t *testing.T) {
	s := testService(t)
	_, err := s.CreateProposal(context.Background(), "song.mp3", map[string]string{
		"musicbrainz_album_artist_id": "123e4567-e89b-12d3-a456-426614174000;223e4567-e89b-12d3-a456-426614174000",
	})
	if err == nil || !strings.Contains(err.Error(), "exactly one MusicBrainz artist UUID") {
		t.Fatalf("multi-value album artist ID should be rejected, got %v", err)
	}
}

func TestEqualPacketHashesRequiresIdenticalAudioPayloads(t *testing.T) {
	if !equalPacketHashes([]string{"SHA256:one","SHA256:two"}, []string{"SHA256:one","SHA256:two"}) {
		t.Fatal("identical audio packet hashes should match")
	}
	if equalPacketHashes([]string{"SHA256:one","SHA256:two"}, []string{"SHA256:one","SHA256:changed"}) {
		t.Fatal("changed audio packet payload must be rejected")
	}
	if equalPacketHashes(nil,nil) { t.Fatal("empty audio packet streams must not be accepted") }
}

func TestReadTagsIncludesCompleteVerifiedReleaseMetadata(t *testing.T) {
	s := testService(t)
	tags := map[string]string{
		"MusicBrainz Album Id": "123e4567-e89b-12d3-a456-426614174000",
		"MusicBrainz Release Group Id": "223e4567-e89b-12d3-a456-426614174000",
		"MusicBrainz Track Id": "323e4567-e89b-12d3-a456-426614174000",
		"MusicBrainz Release Track Id": "423e4567-e89b-12d3-a456-426614174000",
		"MusicBrainz Artist Id": "523e4567-e89b-12d3-a456-426614174000;623e4567-e89b-12d3-a456-426614174000",
		"MusicBrainz Album Artist Id": "723e4567-e89b-12d3-a456-426614174000;823e4567-e89b-12d3-a456-426614174000",
		"MusicBrainz Album Type": "Single",
		"MusicBrainz Album Status": "Official",
		"EXPLO_VERIFIED": "1",
		"EXPLO_VERIFICATION_VERSION": "1",
		"EXPLO_VERIFICATION_METHOD": "musicbrainz-release-review",
		"EXPLO_VERIFIED_AT": "2026-12-22T00:00:00Z",
		"EXPLO_EVIDENCE_HASH": strings.Repeat("a",64),
	}
	payload, err := json.Marshal(map[string]any{"format":map[string]any{"tags":tags}})
	if err != nil { t.Fatal(err) }
	script := "#!/bin/sh\nprintf '%s' '" + strings.ReplaceAll(string(payload), "'", "'\\''") + "'\n"
	if err := os.WriteFile(s.FFprobe, []byte(script), 0700); err != nil { t.Fatal(err) }
	got, err := s.readTags(context.Background(), "song.mp3")
	if err != nil { t.Fatal(err) }
	want := map[string]string{
		"musicbrainz_album_id": tags["MusicBrainz Album Id"],
		"musicbrainz_release_group_id": tags["MusicBrainz Release Group Id"],
		"musicbrainz_track_id": tags["MusicBrainz Track Id"],
		"musicbrainz_release_track_id": tags["MusicBrainz Release Track Id"],
		"musicbrainz_artist_ids": tags["MusicBrainz Artist Id"],
		"musicbrainz_album_artist_ids": tags["MusicBrainz Album Artist Id"],
		"release_type": "Single", "release_status": "Official",
		"explo_verified": "1", "explo_verification_version": "1",
		"explo_verification_method": "musicbrainz-release-review",
		"explo_verified_at": "2026-12-22T00:00:00Z",
		"explo_evidence_hash": strings.Repeat("a",64),
	}
	for field, expected := range want {
		if got[field] != expected { t.Errorf("verified metadata field %q = %q, want %q (all tags: %#v)", field, got[field], expected, got) }
	}
}

func TestReadTagsIncludesStreamLevelVorbisAndOpusTags(t *testing.T) {
	s := testService(t)
	script := "#!/bin/sh\nprintf '%s' '{\"streams\":[{\"tags\":{\"EXPLO_VERIFIED\":\"1\",\"MusicBrainz Album Id\":\"123e4567-e89b-12d3-a456-426614174000\"}}]}'\n"
	if err := os.WriteFile(s.FFprobe, []byte(script), 0700); err != nil { t.Fatal(err) }
	tags, err := s.readTags(context.Background(), "song.opus")
	if err != nil { t.Fatal(err) }
	if tags["explo_verified"] != "1" || tags["musicbrainz_album_id"] != "123e4567-e89b-12d3-a456-426614174000" {
		t.Fatalf("stream-level verified metadata tags were not read: %#v", tags)
	}
}

func TestPreferredAlbumAndCoverMetadataFieldsValidate(t *testing.T) {
	s := testService(t)
	fields := map[string]string{
		"album": "Covers - Covering Artist",
		"artist": "Covering Artist",
		"title": "My Cover Title",
		"explo_preferred_album_id": "723e4567-e89b-12d3-a456-426614174000",
		"explo_cover_relation_id": "823e4567-e89b-12d3-a456-426614174000",
		"explo_cover_approved": "1",
		"explo_cover_original_title": "Original Song",
		"explo_cover_original_artist": "Original Artist",
		"explo_cover_original_artist_ids": "923e4567-e89b-12d3-a456-426614174000",
		"explo_cover_original_recording_id": "a23e4567-e89b-12d3-a456-426614174000",
		"explo_is_cover": "1",
		"explo_cover_title": "My Cover Title",
		"explo_cover_artist": "Covering Artist",
		"explo_cover_original_release_id": "b23e4567-e89b-12d3-a456-426614174000",
	}
	proposal, err := s.CreateProposal(context.Background(), "song.mp3", fields)
	if err != nil { t.Fatalf("valid preferred album/cover metadata rejected: %v", err) }
	if len(proposal.Changes) != len(fields) { t.Fatalf("proposal contains %d changes; want %d", len(proposal.Changes), len(fields)) }

	for field, value := range map[string]string{
		"explo_preferred_album_id": "not-a-uuid",
		"explo_cover_relation_id": "not-a-uuid",
		"explo_cover_approved": "yes",
		"explo_cover_original_recording_id": "not-a-mbid",
		"explo_cover_original_artist_ids": "not-a-mbid",
		"explo_cover_original_release_artist_ids": "not-a-mbid",
	} {
		if _, err := s.CreateProposal(context.Background(), "song.mp3", map[string]string{field:value}); err == nil {
			t.Errorf("invalid %s value %q was accepted", field, value)
		}
	}
}
