package util

import "testing"

func TestEstimateBPMFromBeatTimestamps(t *testing.T) {
	tests := []struct {
		name string
		times []float64
		want int
	}{
		{name: "120 BPM", times: []float64{0, .5, 1, 1.5, 2, 2.5, 3}, want: 120},
		{name: "90 BPM", times: []float64{0, 2.0 / 3, 4.0 / 3, 2, 8.0 / 3, 10.0 / 3}, want: 90},
		{name: "missed beat outlier", times: []float64{0, .5, 1, 2, 2.5, 3, 3.5}, want: 120},
		{name: "insufficient data", times: []float64{0, .5, 1, 1.5}, want: 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := EstimateBPMFromBeatTimestamps(test.times); got != test.want {
				t.Fatalf("EstimateBPMFromBeatTimestamps() = %d, want %d", got, test.want)
			}
		})
	}
}

func TestEstimateBPMFromOutput(t *testing.T) {
	output := "0.000000\n0.500000\n1.000000\n1.500000\n2.000000\n2.500000\n"
	if got := EstimateBPMFromOutput(output); got != 120 {
		t.Fatalf("EstimateBPMFromOutput() = %d, want 120", got)
	}
}

func TestBPMMetadataTag(t *testing.T) {
	if got := BPMMetadataTag("track.mp3", 128); got != "TBPM=128" {
		t.Fatalf("MP3 BPM tag = %q, want TBPM=128", got)
	}
	if got := BPMMetadataTag("track.flac", 128); got != "BPM=128" {
		t.Fatalf("FLAC BPM tag = %q, want BPM=128", got)
	}
	if got := BPMMetadataTag("track.opus", 0); got != "" {
		t.Fatalf("empty BPM tag = %q, want empty", got)
	}
}
