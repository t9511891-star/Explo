package catalog

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"explo/src/web/backend/tenant"
)

type verificationTagProbe struct {
	Format struct {
		Tags map[string]string `json:"tags"`
	} `json:"format"`
	Streams []struct {
		Tags map[string]string `json:"tags"`
	} `json:"streams"`
}

// populateLastVerifiedMetadata reads the timestamp from the audio file itself.
// A missing tag is distinct from an unreadable or unsafe file: only a successful
// metadata read with neither verification tag is reported as "never".
func populateLastVerifiedMetadata(ctx context.Context, env tenant.Environment, candidates []AlbumRepairCandidate) {
	const maxConcurrentProbes = 8
	semaphore := make(chan struct{}, maxConcurrentProbes)
	var workers sync.WaitGroup

	for i := range candidates {
		index := i
		workers.Add(1)
		go func() {
			defer workers.Done()
			select {
			case semaphore <- struct{}{}:
			case <-ctx.Done():
				candidates[index].VerificationTagStatus = "unavailable"
				return
			}
			defer func() { <-semaphore }()

			relativePath := strings.TrimSpace(candidates[index].RelativePath)
			if relativePath == "" || candidates[index].TrackID <= 0 {
				candidates[index].VerificationTagStatus = "unavailable"
				return
			}
			target, err := tenant.ResolveWithinRoot(env.MusicRoot, relativePath)
			if err != nil {
				candidates[index].VerificationTagStatus = "unavailable"
				return
			}
			info, err := os.Lstat(target)
			if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
				candidates[index].VerificationTagStatus = "unavailable"
				return
			}

			probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			command := exec.CommandContext(probeCtx, "ffprobe", "-v", "error", "-show_format", "-show_streams", "-show_entries", "format_tags:stream_tags", "-of", "json", target)
			output, err := command.Output()
			if err != nil {
				candidates[index].VerificationTagStatus = "unavailable"
				return
			}
			var probe verificationTagProbe
			if err := json.Unmarshal(output, &probe); err != nil {
				candidates[index].VerificationTagStatus = "unavailable"
				return
			}

			verifiedAt := ""
			verifiedFlag := ""
			readTags := func(tags map[string]string) {
				for key, value := range tags {
					switch strings.ToLower(strings.TrimSpace(key)) {
					case "explo_verified_at":
						if strings.TrimSpace(value) != "" && verifiedAt == "" {
							verifiedAt = strings.TrimSpace(value)
						}
					case "explo_verified":
						if strings.TrimSpace(value) != "" && verifiedFlag == "" {
							verifiedFlag = strings.TrimSpace(value)
						}
					}
				}
			}
			readTags(probe.Format.Tags)
			for _, stream := range probe.Streams {
				readTags(stream.Tags)
			}

			if verifiedAt != "" {
				candidates[index].LastVerifiedAt = verifiedAt
				candidates[index].VerificationTagStatus = "date"
			} else if strings.EqualFold(verifiedFlag, "1") || strings.EqualFold(verifiedFlag, "true") || strings.EqualFold(verifiedFlag, "yes") {
				candidates[index].VerificationTagStatus = "date-missing"
			} else {
				candidates[index].VerificationTagStatus = "never"
			}
		}()
	}
	workers.Wait()
}
