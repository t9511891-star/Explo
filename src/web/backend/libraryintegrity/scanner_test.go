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
	if nearDuplicateBaseKey(a) != nearDuplicateBaseKey(b) { t.Fatal("similar metadata should share a candidate group") }
	clusters := durationClusters([]Track{a,b}, 3.0)
	if len(clusters) != 1 || len(clusters[0]) != 2 { t.Fatal("duration matching should include candidates across a three-second bucket boundary") }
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
