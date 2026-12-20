package backend

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"

	"explo/src/client"
	"explo/src/config"
	"explo/src/util"
	"explo/src/web/backend/settings"
)

type navidromePlaylistItem struct {
	client.Playlist
	CanEdit bool `json:"can_edit"`
	ReadOnly bool `json:"read_only"`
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
	canEdit := canEditNavidromePlaylist(p, username)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(navidromePlaylistItem{Playlist: p, CanEdit: canEdit, ReadOnly: !canEdit})
}

func (s *Server) handleNavidromePlaylistSearch(w http.ResponseWriter, r *http.Request) {
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if query == "" { http.Error(w, "search query is required", http.StatusBadRequest); return }
	sub, _, err := s.navidromeClient(r)
	if err != nil { http.Error(w, err.Error(), http.StatusServiceUnavailable); return }
	results, err := sub.SearchLibrary(query)
	if err != nil { http.Error(w, "Navidrome search failed: "+err.Error(), http.StatusBadGateway); return }
	type item struct {
		ID string `json:"id"`
		Title string `json:"title"`
		Artist string `json:"artist"`
		Album string `json:"album"`
		Duration int `json:"duration"`
	}
	out := make([]item, 0, len(results))
	for _, result := range results { out = append(out, item{result.ID, result.Title, result.Artist, result.Album, result.Duration}) }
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
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(navidromePlaylistItem{Playlist: updated, CanEdit: true, ReadOnly: false})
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
