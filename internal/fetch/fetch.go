// Package fetch is a tiny JSON-over-HTTP client with an on-disk cache.
//
// Every upstream this tool talks to (Sleeper, ESPN, Open-Meteo) is a public,
// unauthenticated GET endpoint, so a URL-keyed file cache is enough. Cache
// TTLs are chosen per call: the 5MB Sleeper player DB once a day, completed
// weeks of stats forever, forecasts for an hour, and so on.
package fetch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// Forever marks a cache entry that never expires (e.g. a completed week's stats).
const Forever time.Duration = -1

type Client struct {
	HTTP     *http.Client
	CacheDir string // empty disables caching
	NoCache  bool   // bypass reads (still writes)
}

func New(cacheDir string) *Client {
	return &Client{
		HTTP:     &http.Client{Timeout: 30 * time.Second},
		CacheDir: cacheDir,
	}
}

// GetJSON fetches url and decodes it into out. ttl == 0 skips the cache.
func (c *Client) GetJSON(ctx context.Context, url string, ttl time.Duration, out any) error {
	body, err := c.get(ctx, url, ttl)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("decode %s: %w", url, err)
	}
	return nil
}

// GetBytes fetches url as is, for sources that aren't JSON.
func (c *Client) GetBytes(ctx context.Context, url string, ttl time.Duration) ([]byte, error) {
	return c.get(ctx, url, ttl)
}

func (c *Client) get(ctx context.Context, url string, ttl time.Duration) ([]byte, error) {
	path := c.cachePath(url)
	if path != "" && ttl != 0 && !c.NoCache {
		if fi, err := os.Stat(path); err == nil && (ttl == Forever || time.Since(fi.ModTime()) < ttl) {
			if b, err := os.ReadFile(path); err == nil {
				return b, nil
			}
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "sleeper-lineup/0.1")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", url, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", url, err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: HTTP %d", url, resp.StatusCode)
	}

	if path != "" && ttl != 0 {
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		_ = os.WriteFile(path, b, 0o644)
	}
	return b, nil
}

func (c *Client) cachePath(url string) string {
	if c.CacheDir == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(url))
	return filepath.Join(c.CacheDir, hex.EncodeToString(sum[:])+".json")
}
