package util

import (
	"context"
	"fmt"
	"math"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// DetectBPM estimates a track's tempo from beat timestamps produced by aubio.
func DetectBPM(path string) (int, error) {
	if strings.TrimSpace(path) == "" {
		return 0, fmt.Errorf("audio path is empty")
	}
	if _, err := exec.LookPath("aubiotrack"); err != nil {
		return 0, fmt.Errorf("aubio beat detector is unavailable: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "aubiotrack", path)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return 0, fmt.Errorf("aubio beat analysis failed: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return EstimateBPMFromOutput(string(output)), nil
}

// EstimateBPMFromOutput parses aubiotrack's beat timestamps and uses the median
// interval to reduce the effect of missed or duplicated beat detections.
func EstimateBPMFromOutput(output string) int {
	timestamps := make([]float64, 0)
	for _, line := range strings.Split(output, "\n") {
		for _, field := range strings.Fields(line) {
			field = strings.Trim(field, "[](),:")
			value, err := strconv.ParseFloat(field, 64)
			if err == nil && value >= 0 && !math.IsNaN(value) && !math.IsInf(value, 0) {
				timestamps = append(timestamps, value)
				break
			}
		}
	}
	return EstimateBPMFromBeatTimestamps(timestamps)
}

// EstimateBPMFromBeatTimestamps returns zero when there is insufficient or
// implausible beat data rather than writing a potentially misleading BPM tag.
func EstimateBPMFromBeatTimestamps(timestamps []float64) int {
	if len(timestamps) < 5 {
		return 0
	}
	times := append([]float64(nil), timestamps...)
	sort.Float64s(times)

	intervals := make([]float64, 0, len(times)-1)
	last := math.NaN()
	for _, timestamp := range times {
		if !math.IsNaN(last) && timestamp-last > 0.001 {
			interval := timestamp - last
			if interval >= 0.25 && interval <= 2.0 {
				intervals = append(intervals, interval)
			}
		}
		last = timestamp
	}
	if len(intervals) < 4 {
		return 0
	}
	sort.Float64s(intervals)
	middle := len(intervals) / 2
	median := intervals[middle]
	if len(intervals)%2 == 0 {
		median = (intervals[middle-1] + intervals[middle]) / 2
	}
	if median <= 0 {
		return 0
	}
	bpm := int(math.Round(60 / median))
	if bpm < 30 || bpm > 240 {
		return 0
	}
	return bpm
}

// ReadBPMTag reads an existing BPM/TBPM tag so analysis does not overwrite
// a tempo value already embedded in the downloaded recording.
func ReadBPMTag(path string) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-show_entries", "format_tags=BPM,TBPM", "-of", "default=noprint_wrappers=1:nokey=1", path)
	output, err := cmd.Output()
	if err != nil {
		return 0, fmt.Errorf("could not read existing BPM metadata: %w", err)
	}
	for _, line := range strings.Split(string(output), "\n") {
		value, parseErr := strconv.Atoi(strings.TrimSpace(line))
		if parseErr == nil && value > 0 {
			return value, nil
		}
	}
	return 0, nil
}

// BPMMetadataTag returns the metadata key appropriate for the file container.
func BPMMetadataTag(path string, bpm int) string {
	if bpm <= 0 {
		return ""
	}
	key := "BPM"
	if strings.EqualFold(filepath.Ext(path), ".mp3") {
		key = "TBPM"
	}
	return fmt.Sprintf("%s=%d", key, bpm)
}
