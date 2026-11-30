package services

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"mypicture/internal/models"
)

func TestCacheLimitClampsAtFiveGiB(t *testing.T) {
	cache := NewCacheService(t.TempDir(), MaxCacheBytes*2, nil)
	if cache.MaxBytes != MaxCacheBytes {
		t.Fatalf("MaxBytes = %d, want hard cap %d", cache.MaxBytes, MaxCacheBytes)
	}
}

func TestCacheEvictsLeastRecentlyUsedToStayWithinLimit(t *testing.T) {
	dir := t.TempDir()
	cache := NewCacheService(dir, 6, nil)
	first := models.Image{ID: "first", OriginalFilename: "first.jpg"}
	second := models.Image{ID: "second", OriginalFilename: "second.jpg"}
	firstSource := filepath.Join(t.TempDir(), "first.jpg")
	secondSource := filepath.Join(t.TempDir(), "second.jpg")
	if err := os.WriteFile(firstSource, []byte("1234"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(secondSource, []byte("5678"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := cache.SeedFromLocal(first, firstSource); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(cache.cachePath(first), old, old); err != nil {
		t.Fatal(err)
	}
	if err := cache.SeedFromLocal(second, secondSource); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cache.cachePath(first)); !os.IsNotExist(err) {
		t.Fatalf("least-recently-used entry should be evicted, stat error = %v", err)
	}
	if info, err := os.Stat(cache.cachePath(second)); err != nil || info.Size() != 4 {
		t.Fatalf("new entry should remain cached; info=%v err=%v", info, err)
	}
	entries, total, err := cache.readCacheEntriesLocked()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || total > cache.MaxBytes {
		t.Fatalf("cache entries=%d bytes=%d, limit=%d", len(entries), total, cache.MaxBytes)
	}
}

func TestCacheRejectsSingleResourceLargerThanLimit(t *testing.T) {
	cache := NewCacheService(t.TempDir(), 4, nil)
	source := filepath.Join(t.TempDir(), "large.jpg")
	if err := os.WriteFile(source, []byte("12345"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := cache.SeedFromLocal(models.Image{ID: "large", OriginalFilename: "large.jpg"}, source); err == nil {
		t.Fatal("expected oversized resource to be rejected")
	}
	if entries, total, err := cache.readCacheEntriesLocked(); err != nil || len(entries) != 0 || total != 0 {
		t.Fatalf("oversized resource was retained; entries=%d bytes=%d err=%v", len(entries), total, err)
	}
}

func TestCachedImageRemainsValidUntilLRUEviction(t *testing.T) {
	dir := t.TempDir()
	cache := NewCacheService(dir, 64, nil)
	image := models.Image{ID: "immutable-image-id", OriginalFilename: "image.jpg"}
	source := filepath.Join(t.TempDir(), "image.jpg")
	if err := os.WriteFile(source, []byte("cached-image"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := cache.SeedFromLocal(image, source); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(cache.cachePath(image), old, old); err != nil {
		t.Fatal(err)
	}
	path, err := cache.Ensure(context.Background(), models.TelegramSettings{}, image)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "cached-image" {
		t.Fatalf("cached bytes = %q, want %q", data, "cached-image")
	}
}
