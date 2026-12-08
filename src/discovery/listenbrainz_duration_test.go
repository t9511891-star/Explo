package discovery

import (
	"encoding/json"
	"testing"

	"explo/src/models"
)

func TestMBRecordingParsesDuration(t *testing.T) {
	var recording MBRecording
	if err := json.Unmarshal([]byte(`{"id":"recording-id","length":243000}`), &recording); err != nil {
		t.Fatalf("unmarshal MusicBrainz recording: %v", err)
	}
	if recording.Length != 243000 {
		t.Fatalf("recording length = %d, want 243000", recording.Length)
	}
}

func TestEnrichMissingDurationsPreservesKnownDurations(t *testing.T) {
	lb := &ListenBrainz{}
	tracks := []*models.Track{
		{Duration: 183000, MusicBrainzTrackID: "recording-with-known-duration"},
		{Duration: 0},
	}
	lb.enrichMissingDurations(tracks)
	if tracks[0].Duration != 183000 {
		t.Fatalf("known duration changed to %d", tracks[0].Duration)
	}
	if tracks[1].Duration != 0 {
		t.Fatalf("track without a MusicBrainz ID received duration %d", tracks[1].Duration)
	}
}
