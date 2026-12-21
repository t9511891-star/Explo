package client

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// GetCoverArt retrieves an image through the authenticated Subsonic account.
// The opaque coverArt ID comes from a song returned by that same account; no
// caller-controlled host or URL is accepted.
func (c *Subsonic) GetCoverArt(id string) ([]byte, string, error) {
	id = strings.TrimSpace(id)
	if id == "" || len(id) > 512 {
		return nil, "", fmt.Errorf("a valid Navidrome cover-art ID is required")
	}
	for _, r := range id {
		if r < 0x20 || r == 0x7f {
			return nil, "", fmt.Errorf("invalid Navidrome cover-art ID")
		}
	}
	authParams := url.Values{}
	if apiKey := strings.TrimSpace(c.Cfg.Creds.APIKey); apiKey != "" {
		authParams.Set("apiKey", apiKey)
	} else {
		authParams.Set("u", c.Cfg.Creds.User)
		authParams.Set("t", c.Token)
		authParams.Set("s", c.Salt)
	}
	version := c.Cfg.Subsonic.Version
	if version == "" { version = "1.16.1" }
	clientID := c.Cfg.ClientID
	if clientID == "" { clientID = "explo" }
	authParams.Set("v", version)
	authParams.Set("c", clientID)
	reqURL, err := buildSubsonicRequestURL(c.Cfg.URL, "getCoverArt?id="+url.QueryEscape(id)+"&size=600", authParams)
	if err != nil { return nil, "", err }
	body, err := c.HttpClient.MakeRequest(http.MethodGet, reqURL, nil, nil)
	if err != nil { return nil, "", fmt.Errorf("navidrome cover-art request failed: %w", err) }
	if len(body) == 0 || len(body) > 8<<20 {
		return nil, "", fmt.Errorf("navidrome cover art is empty or exceeds 8 MiB")
	}
	contentType := http.DetectContentType(body)
	switch contentType {
	case "image/jpeg", "image/png", "image/webp", "image/gif":
		return body, contentType, nil
	default:
		return nil, "", fmt.Errorf("navidrome did not return a supported cover-art image")
	}
}
