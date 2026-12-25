package updater

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ares/internal/fsutil"
)

const cacheFileName = "update-check.json"

type cache struct {
	CheckedAt    time.Time `json:"checked_at"`
	Repo         string    `json:"repo"`
	LatestTag    string    `json:"latest_tag"`
	AssetName    string    `json:"asset_name"`
	AssetURL     string    `json:"asset_url"`
	ChecksumsURL string    `json:"checksums_url"`
	Size         int64     `json:"size"`
	SkippedTag   string    `json:"skipped_tag,omitempty"`
}

func cachePath(settingsDir string) string {
	return filepath.Join(settingsDir, cacheFileName)
}

// loadCache читает <settingsDir>/update-check.json; нет файла/битый JSON → nil.
func loadCache(settingsDir string) *cache {
	dir := strings.TrimSpace(settingsDir)
	if dir == "" {
		return nil
	}
	data, err := os.ReadFile(cachePath(dir))
	if err != nil {
		return nil
	}
	var c cache
	if err := json.Unmarshal(data, &c); err != nil {
		return nil
	}
	return &c
}

// saveCache атомарно пишет кэш (0600), создавая каталог настроек при необходимости.
func saveCache(settingsDir string, c *cache) error {
	dir := strings.TrimSpace(settingsDir)
	if dir == "" || c == nil {
		return nil
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	c.CheckedAt = c.CheckedAt.UTC()
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(cachePath(dir), data, 0600)
}

// isCacheFresh: кэш есть, относится к тому же репозиторию, LatestTag задан и не старше TTL.
func isCacheFresh(c *cache, repo string, ttl time.Duration, now time.Time) bool {
	if c == nil || c.LatestTag == "" || c.CheckedAt.IsZero() {
		return false
	}
	if !strings.EqualFold(strings.TrimSpace(c.Repo), strings.TrimSpace(repo)) {
		return false
	}
	return now.Sub(c.CheckedAt) < ttl
}
