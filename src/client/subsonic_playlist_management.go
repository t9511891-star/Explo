package client

import (
	"fmt"
	"net/url"
	"strings"

	"explo/src/util"
)

// ListPlaylists returns playlists visible to the authenticated Subsonic account.
func (c *Subsonic) ListPlaylists() ([]Playlist, error) {
	body, err := c.subsonicRequest("getPlaylists?f=json")
	if err != nil { return nil, err }
	var resp SubResponse
	if err := util.ParseResp(body, &resp); err != nil { return nil, err }
	return resp.SubsonicResponse.Playlists.Playlist, nil
}

// GetPlaylist returns a playlist and its ordered Navidrome song IDs.
func (c *Subsonic) GetPlaylist(id string) (Playlist, error) {
	if strings.TrimSpace(id) == "" { return Playlist{}, fmt.Errorf("playlist ID is required") }
	body, err := c.subsonicRequest("getPlaylist?id=" + url.QueryEscape(id) + "&f=json")
	if err != nil { return Playlist{}, err }
	var resp SubResponse
	if err := util.ParseResp(body, &resp); err != nil { return Playlist{}, err }
	return resp.SubsonicResponse.Playlist, nil
}

// SearchLibrary returns songs visible to the authenticated Subsonic account.
// Navidrome's search3 endpoint is already scoped by that account's library
// permissions. In tenant mode this account permission is the authorization
// boundary for playlist tracks: a permitted shared-library song need not live
// beneath Explo's private download root. Explo tenant data and playlist ownership
// remain isolated separately by the tenant configuration and Subsonic account.
// Some servers omit paths from search3, so resolve them through getSong and
// require an exact song ID and a non-empty path before exposing the result.
func (c *Subsonic) SearchLibrary(query string) ([]SearchResult, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("search query is required")
	}

	// Keep the same expanded candidate window used by the normal library matcher.
	reqParam := fmt.Sprintf("search3?query=%s&songCount=500&albumCount=0&artistCount=0&f=json", url.QueryEscape(query))
	body, err := c.subsonicRequest(reqParam)
	if err != nil {
		return nil, err
	}
	var resp SubResponse
	if err := util.ParseResp(body, &resp); err != nil {
		return nil, err
	}

	results := make([]SearchResult, 0, len(resp.SubsonicResponse.SearchResult3.Song))
	pathLookupFailures := 0
	missingSongIDs := 0
	for _, song := range resp.SubsonicResponse.SearchResult3.Song {
		result := SearchResult{
			ID: song.ID, Title: song.Title, Album: song.Album,
			Artist: song.Artist, Path: song.Path, Duration: song.Duration,
			MBID: song.MusicBrainzID, CoverArt: song.CoverArt,
		}
		if strings.TrimSpace(result.ID) == "" {
			missingSongIDs++
			continue
		}
		if strings.TrimSpace(result.Path) == "" || strings.TrimSpace(result.CoverArt) == "" {
			detailBody, detailErr := c.subsonicRequest("getSong?id=" + url.QueryEscape(result.ID) + "&f=json")
			if detailErr != nil {
				// Do not silently turn a Navidrome hit into an empty search result.
				// The path is required for tenant isolation, so report the failed
				// verification rather than returning an unsafe, selectable song.
				pathLookupFailures++
				continue
			}
			var detail SubResponse
			if parseErr := util.ParseResp(detailBody, &detail); parseErr != nil ||
				detail.SubsonicResponse.Song.ID != result.ID ||
				(strings.TrimSpace(result.Path) == "" && strings.TrimSpace(detail.SubsonicResponse.Song.Path) == "") {
				pathLookupFailures++
				continue
			}
			if strings.TrimSpace(result.Path) == "" { result.Path = detail.SubsonicResponse.Song.Path }
			if result.Title == "" {
				result.Title = detail.SubsonicResponse.Song.Title
			}
			if result.Artist == "" {
				result.Artist = detail.SubsonicResponse.Song.Artist
			}
			if result.Album == "" {
				result.Album = detail.SubsonicResponse.Song.Album
			}
			if result.Duration == 0 {
				result.Duration = detail.SubsonicResponse.Song.Duration
			}
			if result.CoverArt == "" { result.CoverArt = detail.SubsonicResponse.Song.CoverArt }
		}
		results = append(results, result)
	}

	// Every result in this slice came from the authenticated account's search
	// response and has a verified Navidrome song ID plus a resolvable path. Do
	// not additionally require the file to sit beneath the tenant download root:
	// Navidrome account permissions intentionally define playlist-library access.
	if len(results) == 0 && len(resp.SubsonicResponse.SearchResult3.Song) > 0 {
		return nil, fmt.Errorf(
			"navidrome found %d song(s) for %q, but Explo could not verify any through this account (path lookups failed: %d; results without song IDs: %d). Check that this Navidrome account is allowed to access the tracks and that each result has a valid song ID",
			len(resp.SubsonicResponse.SearchResult3.Song), query, pathLookupFailures, missingSongIDs,
		)
	}
	return results, nil
}

// CreateManagedPlaylist creates a playlist using actual Navidrome song IDs.
func uniqueSubsonicSongIDs(ids []string) ([]string, error) {
	seen := make(map[string]bool, len(ids))
	unique := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" { return nil, fmt.Errorf("empty Navidrome song ID is not allowed") }
		if seen[id] { continue }
		seen[id] = true
		unique = append(unique, id)
	}
	return unique, nil
}

func (c *Subsonic) CreateManagedPlaylist(name string, songIDs []string) (Playlist, error) {
	name = strings.TrimSpace(name)
	if name == "" { return Playlist{}, fmt.Errorf("playlist name is required") }
	uniqueIDs, err := uniqueSubsonicSongIDs(songIDs)
	if err != nil { return Playlist{}, err }
	values := url.Values{}
	values.Set("name", name)
	values.Set("f", "json")
	for _, id := range uniqueIDs { values.Add("songId", id) }
	body, err := c.subsonicRequest("createPlaylist?" + values.Encode())
	if err != nil { return Playlist{}, err }
	var resp SubResponse
	if err := util.ParseResp(body, &resp); err != nil { return Playlist{}, err }
	return resp.SubsonicResponse.Playlist, nil
}

// UpdateManagedPlaylist applies metadata, additions and removals in one Subsonic request.
// Removal indexes refer to the unmodified playlist snapshot and are zero-based.
func (c *Subsonic) UpdateManagedPlaylist(id, name string, comment *string, public *bool, addSongIDs []string, removeIndexes []int) error {
	if strings.TrimSpace(id) == "" { return fmt.Errorf("playlist ID is required") }
	uniqueIDs, err := uniqueSubsonicSongIDs(addSongIDs)
	if err != nil { return err }
	values := url.Values{}
	values.Set("playlistId", id)
	values.Set("f", "json")
	if name != "" { values.Set("name", name) }
	if comment != nil { values.Set("comment", *comment) }
	if public != nil { values.Set("public", fmt.Sprintf("%t", *public)) }
	for _, songID := range uniqueIDs { values.Add("songIdToAdd", songID) }
	for _, index := range removeIndexes {
		if index < 0 { return fmt.Errorf("playlist removal index cannot be negative") }
		values.Add("songIndexToRemove", fmt.Sprintf("%d", index))
	}
	_, err = c.subsonicRequest("updatePlaylist?" + values.Encode())
	return err
}

// DeleteManagedPlaylist deletes a playlist by its exact Navidrome ID.
func (c *Subsonic) DeleteManagedPlaylist(id string) error {
	if strings.TrimSpace(id) == "" { return fmt.Errorf("playlist ID is required") }
	_, err := c.subsonicRequest("deletePlaylist?id=" + url.QueryEscape(id) + "&f=json")
	return err
}

// ValidateLibrarySongIDs rejects IDs that the authenticated Navidrome account cannot resolve.
// Navidrome account permissions scope shared-library access; Explo still scopes tenant
// configuration and playlist ownership independently.
func (c *Subsonic) ValidateLibrarySongIDs(ids []string) error {
	if len(ids) > 100 {
		return fmt.Errorf("at most 100 new tracks can be added per request")
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			return fmt.Errorf("empty Navidrome song ID is not allowed")
		}
		if seen[id] { continue }
		seen[id] = true
		body, err := c.subsonicRequest("getSong?id=" + url.QueryEscape(id) + "&f=json")
		if err != nil { return fmt.Errorf("song %q is not accessible to this account", id) }
		var resp SubResponse
		if err := util.ParseResp(body, &resp); err != nil { return fmt.Errorf("could not validate Navidrome song %q", id) }
		if resp.SubsonicResponse.Song.ID != id { return fmt.Errorf("navidrome returned an unexpected song for ID %q", id) }
		// getSong is authenticated with the configured Navidrome account. A
		// successful response for this exact ID is the account-permission check;
		// the song may intentionally be in a shared library outside MusicRoot.
		if strings.TrimSpace(resp.SubsonicResponse.Song.Path) == "" {
			return fmt.Errorf("song %q is accessible but Navidrome did not provide a verifiable file path", id)
		}
	}
	return nil
}


// findOwnedPlaylistID never reuses a playlist owned by another Navidrome account.
// When an exact ID is configured, a missing or non-editable playlist is an error;
// name-based discovery only considers writable playlists owned by this account.
func findOwnedPlaylistID(playlists []Playlist, owner, desiredID, name string) (string, error) {
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return "", fmt.Errorf("subsonic username is required to safely match playlists")
	}
	if desiredID != "" {
		for _, playlist := range playlists {
			if playlist.ID != desiredID {
				continue
			}
			if playlist.Owner != owner || playlist.ReadOnly {
				return "", fmt.Errorf("configured playlist is not editable by the authenticated account")
			}
			return playlist.ID, nil
		}
		return "", fmt.Errorf("configured playlist ID was not found for the authenticated account")
	}
	for _, playlist := range playlists {
		if playlist.Name == name && playlist.Owner == owner && !playlist.ReadOnly {
			return playlist.ID, nil
		}
	}
	return "", nil
}
