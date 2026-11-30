package services

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"mypicture/internal/models"
)

type CacheService struct {
	Dir      string
	MaxBytes int64
	Telegram *TelegramClient
	mu       sync.Mutex
	flights  map[string]*cacheFlight
}

type cacheFlight struct {
	done chan struct{}
	path string
	err  error
}

const MaxCacheBytes int64 = 5 * 1024 * 1024 * 1024

func NewCacheService(dir string, maxBytes int64, tg *TelegramClient) *CacheService {
	if maxBytes <= 0 || maxBytes > MaxCacheBytes {
		maxBytes = MaxCacheBytes
	}
	return &CacheService{Dir: dir, MaxBytes: maxBytes, Telegram: tg, flights: make(map[string]*cacheFlight)}
}

func HashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func DetectDimensions(path string) (int, int) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return 0, 0
	}
	return cfg.Width, cfg.Height
}

func (c *CacheService) cachePath(img models.Image) string {
	ext := strings.ToLower(filepath.Ext(img.OriginalFilename))
	if ext == "" {
		ext = ".bin"
	}
	return filepath.Join(c.Dir, img.ID+ext)
}

func (c *CacheService) Remove(img models.Image) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := os.Remove(c.cachePath(img)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (c *CacheService) SeedFromLocal(img models.Image, localPath string) error {
	if strings.TrimSpace(localPath) == "" {
		return nil
	}
	if err := os.MkdirAll(c.Dir, 0o755); err != nil {
		return err
	}
	src, err := os.Open(localPath)
	if err != nil {
		return err
	}
	defer src.Close()
	cachePath := c.cachePath(img)
	out, err := os.CreateTemp(c.Dir, ".seed-*.part")
	if err != nil {
		return err
	}
	tmp := out.Name()
	defer os.Remove(tmp)
	n, err := io.Copy(out, io.LimitReader(src, c.maxBytes()+1))
	if err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	if n > c.maxBytes() {
		return fmt.Errorf("image exceeds the %d-byte L1 cache limit", c.maxBytes())
	}
	return c.installFile(tmp, cachePath, n)
}

func (c *CacheService) Ensure(ctx context.Context, tg models.TelegramSettings, img models.Image) (string, error) {
	cachePath := c.cachePath(img)
	if err := os.MkdirAll(c.Dir, 0o755); err != nil {
		return "", err
	}
	c.mu.Lock()
	if st, err := os.Stat(cachePath); err == nil && st.Mode().IsRegular() {
		now := time.Now()
		_ = os.Chtimes(cachePath, now, now)
		c.mu.Unlock()
		return cachePath, nil
	}
	if flight := c.flights[cachePath]; flight != nil {
		c.mu.Unlock()
		select {
		case <-flight.done:
			return flight.path, flight.err
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	flight := &cacheFlight{done: make(chan struct{})}
	c.flights[cachePath] = flight
	c.mu.Unlock()

	path, err := c.fetchAndCache(ctx, tg, img, cachePath)
	c.mu.Lock()
	if err != nil {
		if _, statErr := os.Stat(cachePath); statErr == nil {
			path, err = cachePath, nil
		}
	}
	flight.path, flight.err = path, err
	delete(c.flights, cachePath)
	close(flight.done)
	c.mu.Unlock()
	return path, err
}

func (c *CacheService) fetchAndCache(ctx context.Context, tg models.TelegramSettings, img models.Image, cachePath string) (string, error) {
	if c.Telegram == nil {
		return "", fmt.Errorf("Telegram client is not configured")
	}
	rc, _, err := c.Telegram.FetchDocument(ctx, tg, img.TelegramFileID, img.OriginalFilename)
	if err != nil {
		return "", err
	}
	defer rc.Close()
	out, err := os.CreateTemp(c.Dir, ".download-*.part")
	if err != nil {
		return "", err
	}
	tmp := out.Name()
	defer os.Remove(tmp)
	n, err := io.Copy(out, io.LimitReader(rc, c.maxBytes()+1))
	if err != nil {
		out.Close()
		return "", err
	}
	if err := out.Close(); err != nil {
		return "", err
	}
	if n > c.maxBytes() {
		return "", fmt.Errorf("image exceeds the %d-byte L1 cache limit", c.maxBytes())
	}
	if err := c.installFile(tmp, cachePath, n); err != nil {
		return "", err
	}
	return cachePath, nil
}

func (c *CacheService) maxBytes() int64 {
	if c.MaxBytes <= 0 || c.MaxBytes > MaxCacheBytes {
		return MaxCacheBytes
	}
	return c.MaxBytes
}

type cacheEntry struct {
	path    string
	size    int64
	lastUse time.Time
}

func (c *CacheService) installFile(tempPath, targetPath string, incomingSize int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if incomingSize < 0 || incomingSize > c.maxBytes() {
		return fmt.Errorf("image exceeds the %d-byte L1 cache limit", c.maxBytes())
	}
	if err := c.makeRoomLocked(targetPath, incomingSize); err != nil {
		return err
	}
	backup := ""
	if _, err := os.Stat(targetPath); err == nil {
		backup = filepath.Join(c.Dir, ".replace-"+filepath.Base(targetPath)+"-"+fmt.Sprint(time.Now().UnixNano()))
		if err := os.Rename(targetPath, backup); err != nil {
			return err
		}
	}
	if err := os.Rename(tempPath, targetPath); err != nil {
		if backup != "" {
			_ = os.Rename(backup, targetPath)
		}
		return err
	}
	if backup != "" {
		_ = os.Remove(backup)
	}
	return nil
}

func (c *CacheService) makeRoomLocked(targetPath string, incomingSize int64) error {
	entries, total, err := c.readCacheEntriesLocked()
	if err != nil {
		return err
	}
	var replacedSize int64
	candidates := make([]cacheEntry, 0, len(entries))
	for _, entry := range entries {
		if entry.path == targetPath {
			replacedSize = entry.size
			continue
		}
		if c.flights[entry.path] != nil {
			continue
		}
		candidates = append(candidates, entry)
	}
	projected := total - replacedSize + incomingSize
	if projected <= c.maxBytes() {
		return nil
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].lastUse.Before(candidates[j].lastUse) })
	for _, entry := range candidates {
		if projected <= c.maxBytes() {
			break
		}
		if err := os.Remove(entry.path); err != nil && !os.IsNotExist(err) {
			continue
		}
		projected -= entry.size
	}
	if projected > c.maxBytes() {
		return fmt.Errorf("unable to fit image within the %d-byte L1 cache limit", c.maxBytes())
	}
	return nil
}

func (c *CacheService) readCacheEntriesLocked() ([]cacheEntry, int64, error) {
	entries, err := os.ReadDir(c.Dir)
	if os.IsNotExist(err) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	var files []cacheEntry
	var total int64
	for _, entry := range entries {
		if entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		path := filepath.Join(c.Dir, entry.Name())
		files = append(files, cacheEntry{path: path, size: info.Size(), lastUse: info.ModTime()})
		total += info.Size()
	}
	return files, total, nil
}

func WriteTempUpload(src io.Reader, dir, suffix string) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, "mypicture-*"+suffix)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, err := io.Copy(f, src); err != nil {
		return "", err
	}
	return f.Name(), nil
}

func NewID(prefix string) string {
	buf := make([]byte, 10)
	if _, err := io.ReadFull(strings.NewReader(randomSeed()), buf); err == nil {
		_ = err
	}
	// fallback-less deterministic base from time.
	ts := time.Now().UTC().UnixNano()
	randPart := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%d-%s", ts, randomSeed()))))
	return fmt.Sprintf("%s_%x%s", prefix, ts, randPart[:10])
}

func randomSeed() string {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	host, _ := os.Hostname()
	return now + "|" + host
}
