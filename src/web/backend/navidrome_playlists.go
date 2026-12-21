package backend

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"explo/src/client"
	"explo/src/config"
	"explo/src/util"
	"explo/src/web/backend/playlist"
	"explo/src/web/backend/settings"
	"explo/src/web/backend/tenant"
)

type navidromePlaylistItem struct {
	client.Playlist
	Entry []navidromePlaylistSong `json:"entry,omitempty"`
	CanEdit bool `json:"can_edit"`
	ReadOnly bool `json:"read_only"`
}

type navidromePlaylistSong struct {
	ID string `json:"id"`
	Title string `json:"title"`
	Artist string `json:"artist"`
	Album string `json:"album"`
	Duration int `json:"duration"`
	ArtworkURL string `json:"artwork_url,omitempty"`
	FallbackArtworkURL string `json:"fallback_artwork_url,omitempty"`
}

func navidromePlaylistResponse(p client.Playlist, canEdit bool, musicRoot string) navidromePlaylistItem {
	entry := make([]navidromePlaylistSong, 0, len(p.Entry))
	for _, song := range p.Entry {
		relative := tenantRelativeArtworkPath(musicRoot, song.Path)
		artworkURL := ""
		if relative != "" { artworkURL = "/api/ui/metadata/repair/artwork?path=" + url.QueryEscape(relative) }
		fallbackArtworkURL := ""
		if strings.TrimSpace(song.CoverArt) != "" { fallbackArtworkURL = "/api/ui/navidrome/cover-art?id=" + url.QueryEscape(song.CoverArt) }
		if artworkURL == "" { artworkURL = fallbackArtworkURL }
		entry = append(entry, navidromePlaylistSong{ID: song.ID, Title: song.Title, Artist: song.Artist, Album: song.Album, Duration: song.Duration, ArtworkURL: artworkURL, FallbackArtworkURL: fallbackArtworkURL})
	}
	return navidromePlaylistItem{Playlist: p, Entry: entry, CanEdit: canEdit, ReadOnly: !canEdit}
}

func (s *Server) navidromeClient(r *http.Request) (*client.Subsonic, string, error) {
	cfg, err := s.tenantConfig(r)
	if err != nil { return nil, "", fmt.Errorf("tenant configuration unavailable") }
	st := s.settings
	if s.persistentAuth != nil { st = settings.NewSettings(cfg) }
	envPath, err := st.EnvPath(r)
	if err != nil { return nil, "", fmt.Errorf("account configuration unavailable") }
	raw, err := os.ReadFile(envPath)
	if err != nil { return nil, "", fmt.Errorf("navidrome settings are not configured") }
	values := st.ParseEnvText(string(raw))
	system := strings.ToLower(strings.TrimSpace(values["EXPLO_SYSTEM"]))
	if system != "subsonic" { return nil, "", fmt.Errorf("configure the Subsonic/Navidrome music server in Settings first") }
	username := strings.TrimSpace(values["SYSTEM_USERNAME"])
	apiKey := strings.TrimSpace(values["API_KEY"])
	password := strings.TrimSpace(values["SYSTEM_PASSWORD"])
	if strings.TrimSpace(values["SYSTEM_URL"]) == "" || username == "" || (apiKey == "" && password == "") {
		return nil, "", fmt.Errorf("navidrome URL and account credentials are required")
	}
	matchScore, _ := strconv.Atoi(values["TRACK_MATCH_SCORE"])
	if matchScore <= 0 { matchScore = 60 }
	clientCfg := config.ClientConfig{
		URL: strings.TrimRight(strings.TrimSpace(values["SYSTEM_URL"]), "/"),
		ClientID: firstPlaylistSetting(values["CLIENT_ID"], "explo-playlist-manager"),
		Creds: config.Credentials{User: username, Password: password, APIKey: apiKey},
		Subsonic: config.SubsonicConfig{Version: firstPlaylistSetting(values["SUBSONIC_VERSION"], "1.16.1")},
		TenantMode: s.persistentAuth != nil,
		MusicRoot: cfg.MusicRoot,
		MatchScore: matchScore,
	}
	sub := client.NewSubsonic(clientCfg, util.NewHttp(util.HttpClientConfig{Timeout: 20}))
	if err := sub.GetAuth(); err != nil { return nil, "", fmt.Errorf("could not initialize Navidrome authentication") }
	return sub, username, nil
}

func firstPlaylistSetting(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" { return strings.TrimSpace(value) }
	}
	return ""
}

func canEditNavidromePlaylist(p client.Playlist, username string) bool {
	return username != "" && p.Owner == username && !p.ReadOnly
}

func tenantRelativeArtworkPath(musicRoot, rawPath string) string {
	rawPath = strings.TrimSpace(rawPath)
	if rawPath == "" || strings.ContainsRune(rawPath, 0) { return "" }
	clean := filepath.Clean(filepath.FromSlash(rawPath))
	if filepath.IsAbs(clean) {
		relative, err := filepath.Rel(musicRoot, clean)
		if err != nil { return "" }
		clean = relative
	}
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) { return "" }
	if _, err := tenant.ResolveWithinRoot(musicRoot, filepath.ToSlash(clean)); err != nil { return "" }
	return filepath.ToSlash(clean)
}


func (s *Server) handleNavidromeCoverArt(w http.ResponseWriter, r *http.Request) {
	coverArtID := strings.TrimSpace(r.URL.Query().Get("id"))
	if coverArtID == "" || len(coverArtID) > 512 { http.Error(w, "valid cover-art ID is required", http.StatusBadRequest); return }
	sub, _, err := s.navidromeClient(r)
	if err != nil { http.Error(w, "Navidrome artwork is unavailable for this account", http.StatusServiceUnavailable); return }
	data, contentType, err := sub.GetCoverArt(coverArtID)
	if err != nil { http.Error(w, "Navidrome could not provide this cover image", http.StatusBadGateway); return }
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleNavidromePlaylists(w http.ResponseWriter, r *http.Request) {
	sub, username, err := s.navidromeClient(r)
	if err != nil { http.Error(w, err.Error(), http.StatusServiceUnavailable); return }
	playlists, err := sub.ListPlaylists()
	if err != nil { http.Error(w, "Navidrome could not list playlists: "+err.Error(), http.StatusBadGateway); return }
	out := make([]navidromePlaylistItem, 0, len(playlists))
	for _, p := range playlists {
		canEdit := canEditNavidromePlaylist(p, username)
		out = append(out, navidromePlaylistItem{Playlist: p, CanEdit: canEdit, ReadOnly: !canEdit})
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"playlists": out, "account": username})
}

func (s *Server) handleNavidromePlaylistDetail(w http.ResponseWriter, r *http.Request) {
	sub, username, err := s.navidromeClient(r)
	if err != nil { http.Error(w, err.Error(), http.StatusServiceUnavailable); return }
	p, err := sub.GetPlaylist(r.PathValue("id"))
	if err != nil { http.Error(w, "Navidrome could not load playlist: "+err.Error(), http.StatusBadGateway); return }
	env, envErr := tenant.FromContext(r.Context())
	if envErr != nil { http.Error(w, "tenant music library unavailable", http.StatusServiceUnavailable); return }
	canEdit := canEditNavidromePlaylist(p, username)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(navidromePlaylistResponse(p, canEdit, env.MusicRoot))
}

func (s *Server) handleNavidromePlaylistSearch(w http.ResponseWriter, r *http.Request) {
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if query == "" { http.Error(w, "search query is required", http.StatusBadRequest); return }
	sub, _, err := s.navidromeClient(r)
	if err != nil { http.Error(w, err.Error(), http.StatusServiceUnavailable); return }
	results, err := sub.SearchLibrary(query)
	if err != nil { http.Error(w, "Navidrome search failed: "+err.Error(), http.StatusBadGateway); return }
	env, envErr := tenant.FromContext(r.Context())
	if envErr != nil { http.Error(w, "tenant music library unavailable", http.StatusServiceUnavailable); return }
	type item struct {
		ID string `json:"id"`
		Title string `json:"title"`
		Artist string `json:"artist"`
		Album string `json:"album"`
		Duration int `json:"duration"`
		ArtworkURL string `json:"artwork_url,omitempty"`
		FallbackArtworkURL string `json:"fallback_artwork_url,omitempty"`
	}
	out := make([]item, 0, len(results))
	for _, result := range results { relative := tenantRelativeArtworkPath(env.MusicRoot, result.Path)
		artworkURL := ""
		if relative != "" { artworkURL = "/api/ui/metadata/repair/artwork?path=" + url.QueryEscape(relative) }
		fallbackArtworkURL := ""
		if strings.TrimSpace(result.CoverArt) != "" { fallbackArtworkURL = "/api/ui/navidrome/cover-art?id=" + url.QueryEscape(result.CoverArt) }
		if artworkURL == "" { artworkURL = fallbackArtworkURL }
		out = append(out, item{result.ID, result.Title, result.Artist, result.Album, result.Duration, artworkURL, fallbackArtworkURL}) }
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"results": out})
}

func (s *Server) handleCreateNavidromePlaylist(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
		SongIDs []string `json:"song_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil { http.Error(w, "invalid JSON", http.StatusBadRequest); return }
	sub, _, err := s.navidromeClient(r)
	if err != nil { http.Error(w, err.Error(), http.StatusServiceUnavailable); return }
	if err := sub.ValidateLibrarySongIDs(body.SongIDs); err != nil {
		http.Error(w, "invalid Navidrome track selection: "+err.Error(), http.StatusBadRequest)
		return
	}
	p, err := sub.CreateManagedPlaylist(body.Name, body.SongIDs)
	if err != nil { http.Error(w, "Navidrome could not create playlist: "+err.Error(), http.StatusBadGateway); return }
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(p)
}

func (s *Server) handleUpdateNavidromePlaylist(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
		Comment *string `json:"comment"`
		Public *bool `json:"public"`
		AddSongIDs []string `json:"add_song_ids"`
		RemoveIndexes []int `json:"remove_indexes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil { http.Error(w, "invalid JSON", http.StatusBadRequest); return }
	sub, username, err := s.navidromeClient(r)
	if err != nil { http.Error(w, err.Error(), http.StatusServiceUnavailable); return }
	id := r.PathValue("id")
	current, err := sub.GetPlaylist(id)
	if err != nil { http.Error(w, "playlist is unavailable: "+err.Error(), http.StatusBadGateway); return }
	if !canEditNavidromePlaylist(current, username) { http.Error(w, "only the playlist owner can modify this playlist", http.StatusForbidden); return }
	for _, index := range body.RemoveIndexes {
		if index < 0 || index >= len(current.Entry) { http.Error(w, "a removal index is outside the current playlist", http.StatusBadRequest); return }
	}
	existingIDs := make(map[string]bool, len(current.Entry))
	for _, song := range current.Entry { existingIDs[song.ID] = true }
	newSongIDs := make([]string, 0, len(body.AddSongIDs))
	for _, songID := range body.AddSongIDs { if !existingIDs[strings.TrimSpace(songID)] { newSongIDs = append(newSongIDs, songID) } }
	if err := sub.ValidateLibrarySongIDs(newSongIDs); err != nil {
		http.Error(w, "invalid Navidrome track selection: "+err.Error(), http.StatusBadRequest)
		return
	}
	if err := sub.UpdateManagedPlaylist(id, body.Name, body.Comment, body.Public, body.AddSongIDs, body.RemoveIndexes); err != nil {
		http.Error(w, "Navidrome could not update playlist: "+err.Error(), http.StatusBadGateway)
		return
	}
	updated, err := sub.GetPlaylist(id)
	if err != nil { http.Error(w, "playlist was updated but could not be reloaded: "+err.Error(), http.StatusBadGateway); return }
	env, envErr := tenant.FromContext(r.Context())
	if envErr != nil { http.Error(w, "tenant music library unavailable", http.StatusServiceUnavailable); return }
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(navidromePlaylistResponse(updated, true, env.MusicRoot))
}

func (s *Server) handleDeleteNavidromePlaylist(w http.ResponseWriter, r *http.Request) {
	sub, username, err := s.navidromeClient(r)
	if err != nil { http.Error(w, err.Error(), http.StatusServiceUnavailable); return }
	id := r.PathValue("id")
	current, err := sub.GetPlaylist(id)
	if err != nil { http.Error(w, "playlist is unavailable: "+err.Error(), http.StatusBadGateway); return }
	if !canEditNavidromePlaylist(current, username) { http.Error(w, "only the playlist owner can delete this playlist", http.StatusForbidden); return }
	if err := sub.DeleteManagedPlaylist(id); err != nil { http.Error(w, "Navidrome could not delete playlist: "+err.Error(), http.StatusBadGateway); return }
	w.WriteHeader(http.StatusNoContent)
}


// handleSaveJam keeps Explo's local saved-jam snapshot and also creates or
// updates the corresponding playlist in Navidrome when Subsonic is configured.
// The Navidrome playlist is created even when no tracks are indexed yet; the
// next normal run resolves downloaded tracks and fills that same playlist by name.
func (s *Server) handleSaveJam(p *playlist.Playlist) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "could not read save request", http.StatusBadRequest)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))

		cfg, err := s.tenantConfig(r)
		if err != nil {
			http.Error(w, "account configuration is unavailable", http.StatusServiceUnavailable)
			return
		}
		st := s.settings
		if s.persistentAuth != nil {
			st = settings.NewSettings(cfg)
		}
		envPath, err := st.EnvPath(r)
		if err != nil {
			http.Error(w, "account configuration is unavailable", http.StatusServiceUnavailable)
			return
		}
		envRaw, err := os.ReadFile(envPath)
		if err != nil {
			http.Error(w, "account configuration is unavailable", http.StatusServiceUnavailable)
			return
		}
		values := st.ParseEnvText(string(envRaw))
		if !strings.EqualFold(strings.TrimSpace(values["EXPLO_SYSTEM"]), "subsonic") {
			p.HandleSaveJam(w, r)
			return
		}

		sub, username, err := s.navidromeClient(r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}

		localResponse := httptest.NewRecorder()
		p.HandleSaveJam(localResponse, r)
		if localResponse.Code < http.StatusOK || localResponse.Code >= http.StatusMultipleChoices {
			for key, headerValues := range localResponse.Header() {
				w.Header()[key] = headerValues
			}
			w.WriteHeader(localResponse.Code)
			_, _ = w.Write(localResponse.Body.Bytes())
			return
		}

		var saved struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}
		if err := json.Unmarshal(localResponse.Body.Bytes(), &saved); err != nil || saved.ID == "" || saved.Name == "" {
			http.Error(w, "saved the Explo playlist but could not read its details", http.StatusInternalServerError)
			return
		}

		cachePath := filepath.Join(cfg.WebDataDir, "cache", saved.ID+".json")
		cacheRaw, err := os.ReadFile(cachePath)
		if err != nil {
			s.rollbackSavedJam(p, r, saved.ID)
			http.Error(w, "could not read the saved playlist tracks", http.StatusInternalServerError)
			return
		}
		var cache struct {
			Tracks []struct {
				Title  string `json:"title"`
				Artist string `json:"artist"`
			} `json:"tracks"`
		}
		if err := json.Unmarshal(cacheRaw, &cache); err != nil {
			s.rollbackSavedJam(p, r, saved.ID)
			http.Error(w, "saved playlist track data is invalid", http.StatusInternalServerError)
			return
		}

		songIDs := make([]string, 0, len(cache.Tracks))
		seenIDs := make(map[string]bool, len(cache.Tracks))
		for _, track := range cache.Tracks {
			if strings.TrimSpace(track.Title) == "" || strings.TrimSpace(track.Artist) == "" {
				continue
			}
			results, searchErr := sub.SearchLibrary(track.Title)
			if searchErr != nil {
				s.rollbackSavedJam(p, r, saved.ID)
				http.Error(w, "could not match saved tracks against Navidrome: "+searchErr.Error(), http.StatusBadGateway)
				return
			}
			if songID := exactNavidromePlaylistSongID(track.Title, track.Artist, results); songID != "" && !seenIDs[songID] {
				seenIDs[songID] = true
				songIDs = append(songIDs, songID)
			}
		}

		playlists, err := sub.ListPlaylists()
		if err != nil {
			s.rollbackSavedJam(p, r, saved.ID)
			http.Error(w, "could not check existing Navidrome playlists: "+err.Error(), http.StatusBadGateway)
			return
		}
		var owned *client.Playlist
		for i := range playlists {
			if playlists[i].Name == saved.Name && canEditNavidromePlaylist(playlists[i], username) {
				owned = &playlists[i]
				break
			}
		}
		var navidromePlaylist client.Playlist
		if owned == nil {
			if len(songIDs) > 0 {
				if err := sub.ValidateLibrarySongIDs(songIDs); err != nil {
					s.rollbackSavedJam(p, r, saved.ID)
					http.Error(w, "Navidrome rejected one or more matched tracks: "+err.Error(), http.StatusBadGateway)
					return
				}
			}
			navidromePlaylist, err = sub.CreateManagedPlaylist(saved.Name, songIDs)
		} else {
			navidromePlaylist, err = sub.GetPlaylist(owned.ID)
			if err == nil && len(songIDs) > 0 {
				if validateErr := sub.ValidateLibrarySongIDs(songIDs); validateErr != nil {
					err = validateErr
				} else {
					removeIndexes := make([]int, len(navidromePlaylist.Entry))
					for i := range navidromePlaylist.Entry {
						removeIndexes[i] = i
					}
					err = sub.UpdateManagedPlaylist(owned.ID, saved.Name, nil, nil, songIDs, removeIndexes)
					if err == nil {
						navidromePlaylist, err = sub.GetPlaylist(owned.ID)
					}
				}
			}
		}
		if err != nil {
			s.rollbackSavedJam(p, r, saved.ID)
			http.Error(w, "could not save the playlist in Navidrome: "+err.Error(), http.StatusBadGateway)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": saved.ID, "name": saved.Name, "track_count": len(cache.Tracks),
			"navidrome_synced": true, "navidrome_playlist_id": navidromePlaylist.ID,
			"navidrome_tracks_added": len(songIDs), "navidrome_tracks_pending": len(cache.Tracks) - len(songIDs),
		})
	}
}

func exactNavidromePlaylistSongID(title, artist string, results []client.SearchResult) string {
	normalizedTitle := util.NormalizeTitle(title)
	normalizedArtist := normalizePlaylistArtist(artist)
	if normalizedTitle == "" || normalizedArtist == "" {
		return ""
	}
	for _, result := range results {
		if result.ID == "" || util.NormalizeTitle(result.Title) != normalizedTitle {
			continue
		}
		if normalizePlaylistArtist(result.Artist) == normalizedArtist {
			return result.ID
		}
		for _, credit := range result.Artists {
			if normalizePlaylistArtist(credit) == normalizedArtist {
				return result.ID
			}
		}
	}
	return ""
}

func normalizePlaylistArtist(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(value)), " "))
}

func (s *Server) rollbackSavedJam(p *playlist.Playlist, r *http.Request, id string) {
	if id == "" {
		return
	}
	cleanup := r.Clone(r.Context())
	cleanup.SetPathValue("id", id)
	cleanup.URL.Path = "/api/ui/custom-playlists/" + id
	response := httptest.NewRecorder()
	p.HandleDeleteCustomPlaylist(response, cleanup)
	if response.Code >= http.StatusMultipleChoices {
		slog.Warn("saved-jam: failed to roll back local snapshot after Navidrome sync failure", "id", id, "status", response.Code)
	}
}
