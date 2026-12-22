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

	start := time.Now()
	b, passing, err := c.request(ctx, url)
	for try := 1; passing && try <= retries && time.Since(start) < giveUp; try++ {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Duration(try) * 300 * time.Millisecond):
		}
		b, passing, err = c.request(ctx, url)
	}
	if err != nil {
		return nil, err
	}

	if path != "" && ttl != 0 {
		save(path, b)
	}
	return b, nil
}

// Losing a source changes the advice, so failures that might pass get another
// go, unless the source has already been slow.
const (
	retries = 2
	giveUp  = 5 * time.Second
)

// request makes one attempt, and says whether a failure might pass.
func (c *Client) request(ctx context.Context, url string) (body []byte, passing bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("User-Agent", "sleeper-lineup/0.1")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, true, fmt.Errorf("GET %s: %w", url, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, true, fmt.Errorf("read %s: %w", url, err)
	}
	if resp.StatusCode != http.StatusOK {
		busy := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
		return nil, busy, fmt.Errorf("GET %s: HTTP %d", url, resp.StatusCode)
	}
	return b, false, nil
}

// save replaces the cached file in one step, so another request never reads a
// half-written one. The cache is optional, so failures are ignored.
func save(path string, b []byte) {
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	tmp, err := os.CreateTemp(filepath.Dir(path), "tmp-*")
	if err != nil {
		return
	}
	defer os.Remove(tmp.Name()) // does nothing once renamed
	_, err = tmp.Write(b)
	if cerr := tmp.Close(); err == nil && cerr == nil {
		_ = os.Rename(tmp.Name(), path)
	}
}

func (c *Client) cachePath(url string) string {
	if c.CacheDir == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(url))
	return filepath.Join(c.CacheDir, hex.EncodeToString(sum[:])+".json")
}
