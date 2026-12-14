package util

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"explo/src/config"
)

type HttpClientConfig struct {
	Timeout int
}

type HttpClient struct {
	Client    *http.Client
	UserAgent string
}

func NewHttp(cfg HttpClientConfig) *HttpClient {
	return &HttpClient{
		Client: &http.Client{
			Timeout: time.Duration(cfg.Timeout) * time.Second,
		},
		UserAgent: fmt.Sprintf("Explo/%s ( https://github.com/LumePart/explo )", config.Version),
	}
}

func (c *HttpClient) MakeRequest(method, url string, payload io.Reader, headers map[string]string) ([]byte, error) {
	req, err := http.NewRequest(method, url, payload)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize %s request to %s", method, requestEndpoint(url))
	}
	req.Header.Add("Content-Type", "application/json")
	req.Header.Add("Accept", "application/json")
	req.Header.Add("User-Agent", c.UserAgent)

	for key, value := range headers {
		req.Header.Add(key, value)
	}

	resp, err := c.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to make %s request to %s", method, requestEndpoint(url))
	}

	defer func() {
		if err := resp.Body.Close(); err != nil {
			slog.Warn("response body close failed", "context", err.Error())
		}
	}()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response body: %s", err.Error())
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("got %d from %s", resp.StatusCode, requestEndpoint(url))
	}

	return body, nil
}

func requestEndpoint(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "remote endpoint"
	}
	u.User = nil
	u.RawQuery = ""
	u.ForceQuery = false
	u.Fragment = ""
	return u.String()
}

func ParseResp[T any](body []byte, target *T) error {
	if err := json.Unmarshal(body, target); err != nil {
		return fmt.Errorf("error unmarshaling response body: %s", err.Error())
	}
	return nil
}

// DownloadFile downloads a URL to destPath, creating parent directories as needed.
// No-op if destPath already exists. Returns the resolved local path on success.
func DownloadFile(url, destPath string) (string, error) {
	if url == "" {
		return "", fmt.Errorf("empty url")
	}
	if _, err := os.Stat(destPath); err == nil {
		return destPath, nil
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0755); err != nil {
		return "", fmt.Errorf("mkdir: %w", err)
	}
	resp, err := http.Get(url) //nolint:noctx
	if err != nil {
		return "", fmt.Errorf("failed to download from %s", requestEndpoint(url))
	}
	defer func() {
		if cerr := resp.Body.Close(); cerr != nil {
			slog.Warn("DownloadFile: close failed", "err", cerr.Error())
		}
	}()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("status %d from %s", resp.StatusCode, requestEndpoint(url))
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("read body: %w", err)
	}
	if err := os.WriteFile(destPath, data, 0644); err != nil {
		return "", fmt.Errorf("write: %w", err)
	}
	return destPath, nil
}

// coverCacheID returns a stable filename stem for an artwork URL. Preserve the
// existing readable IDs for Cover Art Archive and Spotify, whose URL paths
// contain unique release/image identifiers. Other providers (including YouTube
// Music) use a hash of the complete URL to avoid collisions between image URLs
// hosted on the same CDN hostname.
func coverCacheID(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return ""
	}

	host := strings.ToLower(u.Hostname())
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if host == "coverartarchive.org" && len(parts) >= 2 {
		// Cover Art Archive exposes multiple resolutions under the same
		// release ID (front, front-500, front-1200). Keep variants separate
		// so selecting a larger image cannot reuse a stale smaller cached file.
		return parts[len(parts)-2] + "-" + parts[len(parts)-1]
	}
	if strings.Contains(host, "scdn.co") || strings.Contains(host, "spotifycdn.com") {
		if len(parts) > 0 && parts[len(parts)-1] != "" {
			return parts[len(parts)-1]
		}
	}

	sum := sha256.Sum256([]byte(rawURL))
	return hex.EncodeToString(sum[:])
}

// DownloadCover downloads coverURL into coversDir and returns cover api and filesystem path.
// Returns "" if url is empty or cannot be parsed.
func DownloadCover(coverURL, coversDir string) (string, string) {
	if coverURL == "" {
		return "", ""
	}
	id := coverCacheID(coverURL)
	if id == "" {
		return "", ""
	}

	destPath := filepath.Join(coversDir, id+".jpg")
	if _, err := os.Stat(destPath); os.IsNotExist(err) {
		resp, err := http.Get(coverURL) //nolint:noctx
		if err == nil {
			func() {
				defer func() {
					if cerr := resp.Body.Close(); cerr != nil {
						slog.Error("failed to close cover response", "err", cerr.Error())
					}
				}()
				if resp.StatusCode == http.StatusOK {
					if data, err := io.ReadAll(resp.Body); err == nil {
						if err := os.WriteFile(destPath, data, 0644); err != nil {
							slog.Error("failed writing cover", "path", destPath, "err", err.Error())
						}
					}
				}
			}()
		}
	}
	apiURL := fmt.Sprintf("/api/covers/%s.jpg", id)
	return apiURL, destPath
}
