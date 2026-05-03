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
	"strings"
	"time"

	"mypicture/internal/models"
)

type CacheService struct {
	Dir      string
	TTL      time.Duration
	Telegram *TelegramClient
}

func NewCacheService(dir string, ttl time.Duration, tg *TelegramClient) *CacheService {
	return &CacheService{Dir: dir, TTL: ttl, Telegram: tg}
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
	_ = os.Remove(c.cachePath(img))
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
	tmp := cachePath + ".seed"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, src); err != nil {
		out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, cachePath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func (c *CacheService) Ensure(ctx context.Context, tg models.TelegramSettings, img models.Image) (string, error) {
	cachePath := c.cachePath(img)
	var staleExists bool
	if st, err := os.Stat(cachePath); err == nil {
		if time.Since(st.ModTime()) < c.TTL {
			return cachePath, nil
		}
		staleExists = true
	}
	if err := os.MkdirAll(c.Dir, 0o755); err != nil {
		if staleExists {
			return cachePath, nil
		}
		return "", err
	}
	rc, _, err := c.Telegram.FetchDocument(ctx, tg, img.TelegramFileID, img.OriginalFilename)
	if err != nil {
		if staleExists {
			return cachePath, nil
		}
		return "", err
	}
	defer rc.Close()

	tmp := cachePath + ".part"
	out, err := os.Create(tmp)
	if err != nil {
		if staleExists {
			return cachePath, nil
		}
		return "", err
	}
	if _, err := io.Copy(out, rc); err != nil {
		out.Close()
		_ = os.Remove(tmp)
		if staleExists {
			return cachePath, nil
		}
		return "", err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		if staleExists {
			return cachePath, nil
		}
		return "", err
	}
	if err := os.Rename(tmp, cachePath); err != nil {
		_ = os.Remove(tmp)
		if staleExists {
			return cachePath, nil
		}
		return "", err
	}
	return cachePath, nil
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
