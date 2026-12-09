package playlist

import (
	"explo/src/util"
	"explo/src/web/backend/jobs"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/go-co-op/gocron/v2"
)

// RegisterCustomPlaylistRefresh registers a cache-refresh job for each custom playlist
// using its stored schedule. Falls back to daily at 4 AM if no schedule is set.
// RegisterCustomPlaylistRefresh registers tenant-owned custom playlist refreshes.
// When an explicit schedule is configured, afterSchedule starts the normal
// tenant run after the refresh decision has completed.
func (p *Playlist) RegisterCustomPlaylistRefresh(j *jobs.Jobs, afterSchedule ...func(string, bool) error) error {
	playlists := loadCustomPlaylists(p.cfg.WebDataDir)
	if len(playlists) == 0 {
		return nil
	}

	var envValues map[string]string
	if data, err := os.ReadFile(p.cfg.WebEnvPath); err == nil {
		envValues = p.settings.ParseEnvText(string(data))
	} else {
		envValues = map[string]string{}
	}

	for _, plist := range playlists {
		plist := plist
		prefix := util.CustomEnvPrefix(plist.Name)
		flags := envValues[prefix+"_FLAGS"]
		if flags == "" {
			continue // disabled
		}
		schedule := envValues[prefix+"_SCHEDULE"]
		scheduledRun := schedule != ""
		if plist.RefreshDays <= 0 && !scheduledRun {
			continue
		}
		if schedule == "" {
			schedule = "0 4 * * *"
		}
		replacePlaylist := !strings.Contains(flags, "--replace-playlist=false")
		jobOptions := []gocron.JobOption{}
		if len(p.JobTags) > 0 {
			jobOptions = append(jobOptions, gocron.WithTags(p.JobTags...))
		}
		_, err := j.Scheduler.NewJob(
			gocron.CronJob(schedule, false),
			gocron.NewTask(func() {
				if p.IsActive != nil && !p.IsActive() {
					return
				}

				// Read the latest timestamp rather than the copy captured when
				// the scheduler was registered, so refresh intervals persist.
				current := plist
				for _, stored := range loadCustomPlaylists(p.cfg.WebDataDir) {
					if stored.ID == plist.ID {
						current = stored
						break
					}
				}
				if current.RefreshDays <= 0 || time.Since(current.LastFetched) >= time.Duration(current.RefreshDays)*24*time.Hour {
					slog.Info("custom-playlists: refreshing", "id", current.ID, "name", current.Name, "source", current.Source)
					result, fetchErr := fetchCustomPlaylistTracks(current)
					if fetchErr != nil {
						slog.Warn("custom-playlists: refresh fetch failed", "id", current.ID, "err", fetchErr)
					} else {
						writePrefetchCache(p.cfg.WebDataDir, current.ID, result.Tracks)
						storedPlaylists := loadCustomPlaylists(p.cfg.WebDataDir)
						for i, stored := range storedPlaylists {
							if stored.ID == current.ID {
								storedPlaylists[i].LastFetched = time.Now().UTC()
								break
							}
						}
						if saveErr := saveCustomPlaylists(p.cfg.WebDataDir, storedPlaylists); saveErr != nil {
							slog.Error("custom-playlists: failed to save after refresh", "id", current.ID, "err", saveErr)
						}
					}
				}

				if scheduledRun && len(afterSchedule) > 0 && afterSchedule[0] != nil {
					if runErr := afterSchedule[0](plist.ID, replacePlaylist); runErr != nil {
						slog.Warn("custom-playlists: scheduled run could not start", "id", plist.ID, "err", runErr)
					}
				}
			}),
			jobOptions...,
		)
		if err != nil {
			slog.Warn("custom-playlists: failed to register refresh job", "id", plist.ID, "err", err)
		}
	}
	return nil
}
