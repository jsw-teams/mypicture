package web

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"mypicture/internal/config"
	"mypicture/internal/db"
	"mypicture/internal/models"
	"mypicture/internal/services"
)

const maxUploadFiles = 10
const maxUploadRequestBytes int64 = 90 * 1024 * 1024

type App struct {
	Config   config.Config
	Store    *db.Store
	Telegram *services.TelegramClient
	Cache    *services.CacheService
	limiter  *rateLimiter
}

type rateLimiter struct {
	mu     sync.Mutex
	hits   map[string][]time.Time
	checks uint8
	nowFn  func() time.Time
}

func newRateLimiter() *rateLimiter {
	return &rateLimiter{hits: make(map[string][]time.Time), nowFn: time.Now}
}

func (r *rateLimiter) Allow(key string, perMinute int) bool {
	if perMinute <= 0 {
		return true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.nowFn()
	window := now.Add(-time.Minute)
	kept := r.hits[key][:0]
	for _, hit := range r.hits[key] {
		if hit.After(window) {
			kept = append(kept, hit)
		}
	}
	if len(kept) >= perMinute {
		r.hits[key] = kept
		return false
	}
	r.hits[key] = append(kept, now)
	r.checks++
	if r.checks == 0 {
		for ip, hits := range r.hits {
			if len(hits) == 0 || !hits[len(hits)-1].After(window) {
				delete(r.hits, ip)
			}
		}
	}
	return true
}

func NewApp(cfg config.Config, store *db.Store) *App {
	return &App{
		Config:   cfg,
		Store:    store,
		Telegram: services.NewTelegramClient(),
		Cache: services.NewCacheService(
			cfg.CacheDir,
			cfg.CacheMaxBytes,
			services.NewTelegramClient(),
		),
		limiter: newRateLimiter(),
	}
}

func (a *App) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", a.handleHealth)
	mux.HandleFunc("/api/bootstrap", a.handleAPIBootstrap)
	mux.HandleFunc("/api/uploads/", a.handleAPIUploadBatch)
	mux.HandleFunc("/api/file/", a.handleAPIFileInfo)
	mux.HandleFunc("/upload", a.handleUpload)
	mux.HandleFunc("/file/", a.handleImage)
	return a.middleware(mux)
}

func (a *App) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		next.ServeHTTP(w, r)
	})
}

func (a *App) handleHealth(w http.ResponseWriter, r *http.Request) {
	if err := a.Store.DB.PingContext(r.Context()); err != nil {
		http.Error(w, "storage unavailable", http.StatusServiceUnavailable)
		return
	}
	respondJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *App) handleAPIBootstrap(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	respondJSON(w, http.StatusOK, map[string]any{
		"ok": true,
		"upload": map[string]any{
			"available":  strings.TrimSpace(a.Config.TelegramBotToken) != "" && strings.TrimSpace(a.Config.TelegramChatID) != "",
			"max_bytes":  a.Config.UploadMaxBytes,
			"max_files":  maxUploadFiles,
			"mime_types": splitCSV(a.Config.AllowedMIMEs),
		},
		"media_base_url": strings.TrimRight(a.Config.MediaBaseURL, "/"),
	})
}

type stagedUpload struct {
	filename string
	path     string
	mimeType string
	size     int64
	hash     string
	width    int
	height   int
}

func (a *App) handleUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !a.limiter.Allow(clientIP(r), a.Config.UploadRateLimitPerMin) {
		respondJSON(w, http.StatusTooManyRequests, map[string]any{"ok": false, "error": "上传过于频繁，请稍后再试"})
		return
	}
	if strings.TrimSpace(a.Config.TelegramBotToken) == "" || strings.TrimSpace(a.Config.TelegramChatID) == "" {
		respondJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error": "上传通道尚未配置"})
		return
	}
	maxFileBytes := a.Config.UploadMaxBytes
	if maxFileBytes <= 0 {
		maxFileBytes = 50 * 1024 * 1024
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadRequestBytes)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		status := http.StatusBadRequest
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			status = http.StatusRequestEntityTooLarge
		}
		respondJSON(w, status, map[string]any{"ok": false, "error": "无法解析上传表单"})
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	files := r.MultipartForm.File["files"]
	if len(files) == 0 {
		respondJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请选择至少一个图片文件"})
		return
	}
	if len(files) > maxUploadFiles {
		respondJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"ok": false, "error": "一次最多上传 10 个文件"})
		return
	}

	staged := make([]stagedUpload, 0, len(files))
	cleanup := func() {
		for _, item := range staged {
			_ = os.Remove(item.path)
		}
	}
	defer cleanup()
	for _, header := range files {
		if header.Size <= 0 || header.Size > maxFileBytes {
			respondJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"ok": false, "error": fmt.Sprintf("%s 超出大小限制", filepath.Base(header.Filename))})
			return
		}
		file, err := header.Open()
		if err != nil {
			respondJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "无法读取上传文件"})
			return
		}
		path, err := services.WriteTempUpload(file, a.Config.TempDir, filepath.Ext(header.Filename))
		_ = file.Close()
		if err != nil {
			respondJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "临时文件写入失败"})
			return
		}
		item := stagedUpload{filename: filepath.Base(header.Filename), path: path}
		staged = append(staged, item)
		f, err := os.Open(path)
		if err != nil {
			respondJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "无法读取临时文件"})
			return
		}
		head := make([]byte, 512)
		n, _ := io.ReadFull(f, head)
		_ = f.Close()
		item.mimeType = http.DetectContentType(head[:n])
		if !isAllowedMIME(item.mimeType, a.Config.AllowedMIMEs) || !strings.HasPrefix(item.mimeType, "image/") {
			respondJSON(w, http.StatusUnsupportedMediaType, map[string]any{"ok": false, "error": fmt.Sprintf("%s 不是受支持的图片", item.filename)})
			return
		}
		item.hash, item.size, err = services.HashFile(path)
		if err != nil || item.size > maxFileBytes {
			respondJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "文件校验失败"})
			return
		}
		item.width, item.height = services.DetectDimensions(path)
		staged[len(staged)-1] = item
	}

	tg := models.TelegramSettings{
		GatewayBaseURL: a.Config.TGBotsBaseURL,
		BotToken:       a.Config.TelegramBotToken,
		ChatID:         a.Config.TelegramChatID,
	}
	batchID := randomString(22)
	if err := a.Store.CreateBatch(r.Context(), models.UploadBatch{
		ID:        batchID,
		SourceIP:  clientIP(r),
		UserAgent: r.UserAgent(),
		CreatedAt: time.Now().UTC(),
	}); err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "无法创建上传批次"})
		return
	}

	results := make([]map[string]any, 0, len(staged))
	for _, item := range staged {
		msg, err := a.Telegram.SendDocument(r.Context(), tg, item.path, item.filename)
		if err != nil {
			respondJSON(w, http.StatusBadGateway, map[string]any{
				"ok": false, "error": "图片传输失败", "batch_id": batchID, "images": results,
			})
			return
		}
		if strings.TrimSpace(msg.Document.FileID) == "" {
			respondJSON(w, http.StatusBadGateway, map[string]any{
				"ok": false, "error": "上传通道未返回文件标识", "batch_id": batchID, "images": results,
			})
			return
		}
		now := time.Now().UTC()
		img := models.Image{
			ID:                randomString(16),
			BatchID:           batchID,
			OriginalFilename:  item.filename,
			MIMEType:          item.mimeType,
			SizeBytes:         item.size,
			SHA256:            item.hash,
			Width:             item.width,
			Height:            item.height,
			TelegramChatID:    tg.ChatID,
			TelegramMessageID: msg.MessageID,
			TelegramFileID:    msg.Document.FileID,
			TelegramUniqueID:  msg.Document.FileUniqueID,
			AccessMode:        "public",
			GeoPolicyMode:     "none",
			HotlinkPolicy:     "allow",
			SensitiveMode:     "normal",
			CreatedAt:         now,
			UpdatedAt:         now,
		}
		if err := a.Store.CreateImage(r.Context(), img); err != nil {
			respondJSON(w, http.StatusInternalServerError, map[string]any{
				"ok": false, "error": "无法保存图片信息", "batch_id": batchID, "images": results,
			})
			return
		}
		_ = a.Cache.SeedFromLocal(img, item.path)
		results = append(results, a.imageResult(r, img))
	}
	respondJSON(w, http.StatusOK, map[string]any{
		"ok": true, "batch_id": batchID, "count": len(results), "images": results,
	})
}

func (a *App) handleAPIUploadBatch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	batchID := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/uploads/"), "/")
	if batchID == "" {
		respondJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "batch not found"})
		return
	}
	images, err := a.Store.ListImagesByBatch(r.Context(), batchID)
	if err != nil || len(images) == 0 {
		respondJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "batch not found"})
		return
	}
	results := make([]map[string]any, 0, len(images))
	for _, img := range images {
		if img.DeletedAt == nil {
			results = append(results, a.imageResult(r, img))
		}
	}
	respondJSON(w, http.StatusOK, map[string]any{"ok": true, "batch_id": batchID, "images": results})
}

func (a *App) handleAPIFileInfo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/file/"), "/")
	parts := strings.Split(path, "/")
	if len(parts) != 2 || parts[1] != "info" || !validImageID(parts[0]) {
		http.NotFound(w, r)
		return
	}
	img, err := a.Store.GetImage(r.Context(), parts[0])
	if err != nil || img.DeletedAt != nil {
		http.NotFound(w, r)
		return
	}
	respondJSON(w, http.StatusOK, a.imageResult(r, img))
}

func (a *App) handleImage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/file/"), "/")
	if !validImageID(id) {
		http.NotFound(w, r)
		return
	}
	img, err := a.Store.GetImage(r.Context(), id)
	if err != nil || img.DeletedAt != nil {
		http.NotFound(w, r)
		return
	}
	tg := models.TelegramSettings{
		GatewayBaseURL: a.Config.TGBotsBaseURL,
		BotToken:       a.Config.TelegramBotToken,
		ChatID:         img.TelegramChatID,
	}
	cachePath, err := a.Cache.Ensure(r.Context(), tg, img)
	if err != nil {
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "image transfer temporarily unavailable", http.StatusBadGateway)
		return
	}
	f, err := os.Open(cachePath)
	if err != nil {
		http.Error(w, "image cache unavailable", http.StatusBadGateway)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", img.MIMEType)
	w.Header().Set("Cache-Control", "public, max-age=86400, immutable")
	w.Header().Set("Cloudflare-CDN-Cache-Control", "public, s-maxage=2592000, immutable, stale-if-error=2592000")
	w.Header().Set("ETag", `"`+img.SHA256+`"`)
	w.Header().Set("Cache-Tag", "img:"+img.ID)
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": img.OriginalFilename}))
	}
	http.ServeContent(w, r, img.OriginalFilename, img.UpdatedAt, f)
}

func (a *App) imageResult(r *http.Request, img models.Image) map[string]any {
	url := a.mediaURL(r, img.ID)
	return map[string]any{
		"ok":           true,
		"id":           img.ID,
		"name":         img.OriginalFilename,
		"url":          url,
		"download_url": url + "?download=1",
		"mime_type":    img.MIMEType,
		"size_bytes":   img.SizeBytes,
		"width":        img.Width,
		"height":       img.Height,
		"created_at":   img.CreatedAt,
	}
}

func (a *App) mediaURL(r *http.Request, id string) string {
	base := strings.TrimRight(strings.TrimSpace(a.Config.MediaBaseURL), "/")
	if base == "" {
		base = strings.TrimRight(publicOrigin(r), "/") + "/file"
	}
	return base + "/" + id
}

func publicOrigin(r *http.Request) string {
	host := strings.TrimSpace(r.Header.Get("X-Forwarded-Host"))
	if host == "" {
		host = r.Host
	}
	if strings.Contains(host, ",") {
		host = strings.TrimSpace(strings.Split(host, ",")[0])
	}
	scheme := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto"))
	if scheme != "https" && scheme != "http" {
		if r.TLS != nil {
			scheme = "https"
		} else {
			scheme = "http"
		}
	}
	return scheme + "://" + host
}

func validImageID(id string) bool {
	if len(id) != 16 {
		return false
	}
	for _, r := range id {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return false
		}
	}
	return true
}

func isAllowedMIME(mimeType, allowedCSV string) bool {
	mimeType = strings.ToLower(strings.TrimSpace(strings.Split(mimeType, ";")[0]))
	for _, entry := range strings.Split(allowedCSV, ",") {
		allowed := strings.ToLower(strings.TrimSpace(entry))
		if allowed == "*/*" || allowed == "*" || allowed == mimeType {
			return true
		}
		if strings.HasSuffix(allowed, "/*") && strings.HasPrefix(mimeType, strings.TrimSuffix(allowed, "*")) {
			return true
		}
	}
	return false
}

func clientIP(r *http.Request) string {
	for _, value := range []string{r.Header.Get("CF-Connecting-IP"), r.Header.Get("X-Forwarded-For"), r.Header.Get("X-Real-IP"), r.RemoteAddr} {
		value = strings.TrimSpace(strings.Split(value, ",")[0])
		if value == "" {
			continue
		}
		if host, _, err := net.SplitHostPort(value); err == nil {
			return host
		}
		return value
	}
	return "unknown"
}

func randomString(n int) string {
	bytes := make([]byte, n)
	if _, err := rand.Read(bytes); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return hex.EncodeToString(bytes)[:n]
}

func splitCSV(v string) []string {
	var out []string
	for _, part := range strings.Split(v, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func respondJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
