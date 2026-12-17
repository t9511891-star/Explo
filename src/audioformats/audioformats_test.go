package audioformats

import "testing"

func TestIsAudioPathRecognizesSupportedFormatsCaseInsensitively(t *testing.T) {
	for _, path := range []string{
		"song.mp3", "song.FLAC", "book.m4b", "track.aif", "track.aiff",
		"surround.ac3", "surround.eac3", "audio.caf", "audio.tta",
		"audio.tak", "audio.dsf", "audio.dff", "audio.ra", "audio.mka",
		"audio.spx", "audio.mp1", "audio.mp2", "audio.mp4",
	} {
		if !IsAudioPath(path) {
			t.Errorf("IsAudioPath(%q) = false, want true", path)
		}
	}
}

func TestIsAudioPathRejectsNonAudioExtensions(t *testing.T) {
	for _, path := range []string{"cover.jpg", "video.mkv", "notes.txt", "folder"} {
		if IsAudioPath(path) {
			t.Errorf("IsAudioPath(%q) = true, want false", path)
		}
	}
}

func TestExtensionsReturnsDefensiveCopy(t *testing.T) {
	first := Extensions()
	if len(first) == 0 {
		t.Fatal("expected supported extensions")
	}
	first[0] = ".corrupted"
	for _, extension := range Extensions() {
		if extension == ".corrupted" {
			t.Fatal("Extensions exposed the internal allowlist")
		}
	}
}
