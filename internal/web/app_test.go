package web

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"mypicture/internal/config"
	"mypicture/internal/db"
)

func TestUploadPreviewAndOriginCacheFill(t *testing.T) {
	var imageBytes bytes.Buffer
	if err := png.Encode(&imageBytes, image.NewRGBA(image.Rect(0, 0, 2, 1))); err != nil {
		t.Fatal(err)
	}
	wantImage := append([]byte(nil), imageBytes.Bytes()...)
	var fetchCalls atomic.Int32
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/upload":
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				http.Error(w, "bad multipart", http.StatusBadRequest)
				return
			}
			if r.FormValue("bot_token") != "test-bot-token" || r.FormValue("chat_id") != "test-chat-id" {
				http.Error(w, "missing gateway credentials", http.StatusBadRequest)
				return
			}
			file, header, err := r.FormFile("file")
			if err != nil {
				http.Error(w, "missing file", http.StatusBadRequest)
				return
			}
			defer file.Close()
			contents, err := io.ReadAll(file)
			if err != nil || !bytes.Equal(contents, wantImage) || header.Filename != "sample.png" {
				http.Error(w, "unexpected upload", http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": true, "file_id": "gateway-file-id", "file_unique_id": "gateway-unique-id",
				"message_id": 71, "file_name": "sample.png", "mime_type": "image/png", "size": len(wantImage),
			})
		case r.Method == http.MethodGet && r.URL.Path == "/fetch":
			if r.URL.Query().Get("file_id") != "gateway-file-id" {
				http.Error(w, "wrong file id", http.StatusBadRequest)
				return
			}
			fetchCalls.Add(1)
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(wantImage)
		default:
			http.NotFound(w, r)
		}
	}))
	defer gateway.Close()

	tmp := t.TempDir()
	store, err := db.Open(filepath.Join(tmp, "test.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		DatabaseDSN:           filepath.Join(tmp, "test.sqlite"),
		TempDir:               filepath.Join(tmp, "tmp"),
		CacheDir:              filepath.Join(tmp, "cache"),
		CacheMaxBytes:         1 << 20,
		TGBotsBaseURL:         gateway.URL,
		TelegramBotToken:      "test-bot-token",
		TelegramChatID:        "test-chat-id",
		MediaBaseURL:          "https://api.js.gripe/media",
		UploadMaxBytes:        1 << 20,
		AllowedMIMEs:          "image/png",
		UploadRateLimitPerMin: 10,
	}
	app := NewApp(cfg, store)

	var form bytes.Buffer
	writer := multipart.NewWriter(&form)
	part, err := writer.CreateFormFile("files", "sample.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(wantImage); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	upload := httptest.NewRequest(http.MethodPost, "/upload", &form)
	upload.Header.Set("Content-Type", writer.FormDataContentType())
	upload.RemoteAddr = "192.0.2.10:4321"
	uploadResponse := httptest.NewRecorder()
	app.Routes().ServeHTTP(uploadResponse, upload)
	if uploadResponse.Code != http.StatusOK {
		t.Fatalf("upload status = %d, body = %s", uploadResponse.Code, uploadResponse.Body.String())
	}
	var uploaded struct {
		OK      bool   `json:"ok"`
		BatchID string `json:"batch_id"`
		Count   int    `json:"count"`
		Images  []struct {
			ID  string `json:"id"`
			URL string `json:"url"`
		} `json:"images"`
	}
	if err := json.Unmarshal(uploadResponse.Body.Bytes(), &uploaded); err != nil {
		t.Fatal(err)
	}
	if !uploaded.OK || uploaded.Count != 1 || len(uploaded.Images) != 1 || uploaded.BatchID == "" {
		t.Fatalf("incomplete upload response: %s", uploadResponse.Body.String())
	}
	imageID := uploaded.Images[0].ID
	if got, want := uploaded.Images[0].URL, "https://api.js.gripe/media/"+imageID; got != want {
		t.Fatalf("media URL = %q, want %q", got, want)
	}

	info := httptest.NewRecorder()
	app.Routes().ServeHTTP(info, httptest.NewRequest(http.MethodGet, "/api/file/"+imageID+"/info", nil))
	if info.Code != http.StatusOK || !strings.Contains(info.Body.String(), uploaded.Images[0].URL) {
		t.Fatalf("file info status/body = %d %s", info.Code, info.Body.String())
	}
	batch := httptest.NewRecorder()
	app.Routes().ServeHTTP(batch, httptest.NewRequest(http.MethodGet, "/api/uploads/"+uploaded.BatchID, nil))
	if batch.Code != http.StatusOK || !strings.Contains(batch.Body.String(), imageID) {
		t.Fatalf("batch status/body = %d %s", batch.Code, batch.Body.String())
	}

	preview := httptest.NewRecorder()
	app.Routes().ServeHTTP(preview, httptest.NewRequest(http.MethodGet, "/file/"+imageID, nil))
	if preview.Code != http.StatusOK || !bytes.Equal(preview.Body.Bytes(), wantImage) {
		t.Fatalf("seeded preview status/body mismatch: %d", preview.Code)
	}
	if got := preview.Header().Get("Content-Type"); !strings.HasPrefix(got, "image/png") {
		t.Fatalf("preview content-type = %q", got)
	}
	if fetchCalls.Load() != 0 {
		t.Fatalf("origin fetch called %d times even though upload seeded L1", fetchCalls.Load())
	}

	cachePath := filepath.Join(cfg.CacheDir, imageID+".png")
	if err := os.Remove(cachePath); err != nil {
		t.Fatal(err)
	}
	originPreview := httptest.NewRecorder()
	app.Routes().ServeHTTP(originPreview, httptest.NewRequest(http.MethodGet, "/file/"+imageID, nil))
	if originPreview.Code != http.StatusOK || !bytes.Equal(originPreview.Body.Bytes(), wantImage) {
		t.Fatalf("origin fallback status/body mismatch: %d", originPreview.Code)
	}
	if fetchCalls.Load() != 1 {
		t.Fatalf("origin fetch count = %d, want 1", fetchCalls.Load())
	}
	if _, err := os.Stat(cachePath); err != nil {
		t.Fatalf("origin response was not saved into L1: %v", err)
	}
}

func TestAPIBootstrapReportsUploadAvailability(t *testing.T) {
	tmp := t.TempDir()
	databasePath := filepath.Join(tmp, "test.sqlite")
	store, err := db.Open(databasePath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	app := NewApp(config.Config{
		DatabaseDSN:    databasePath,
		UploadMaxBytes: 50 * 1024 * 1024,
		AllowedMIMEs:   "image/png,image/jpeg,image/gif,image/webp",
		MediaBaseURL:   "https://api.js.gripe/media",
	}, store)

	request := httptest.NewRequest(http.MethodGet, "/api/bootstrap", nil)
	response := httptest.NewRecorder()
	app.Routes().ServeHTTP(response, request)
	var unavailable struct {
		Upload struct {
			Available bool `json:"available"`
		} `json:"upload"`
	}
	if response.Code != http.StatusOK {
		t.Fatalf("unconfigured bootstrap status = %d, body = %s", response.Code, response.Body.String())
	}
	if err := json.Unmarshal(response.Body.Bytes(), &unavailable); err != nil {
		t.Fatal(err)
	}
	if unavailable.Upload.Available {
		t.Fatal("upload should be unavailable without Telegram credentials")
	}

	app.Config.TelegramBotToken = "configured-bot-token"
	app.Config.TelegramChatID = "configured-chat-id"
	request = httptest.NewRequest(http.MethodGet, "/api/bootstrap", nil)
	response = httptest.NewRecorder()
	app.Routes().ServeHTTP(response, request)
	var available struct {
		Upload struct {
			Available bool `json:"available"`
		} `json:"upload"`
	}
	if response.Code != http.StatusOK {
		t.Fatalf("configured bootstrap status = %d, body = %s", response.Code, response.Body.String())
	}
	if err := json.Unmarshal(response.Body.Bytes(), &available); err != nil {
		t.Fatal(err)
	}
	if !available.Upload.Available {
		t.Fatal("upload should be available after Telegram credentials are configured")
	}
}
