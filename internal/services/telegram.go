package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"time"

	"mypicture/internal/models"
)

type TelegramClient struct {
	HTTPClient *http.Client
}

func NewTelegramClient() *TelegramClient {
	return &TelegramClient{HTTPClient: &http.Client{Timeout: 90 * time.Second}}
}

type tgEnvelope[T any] struct {
	OK          bool   `json:"ok"`
	Description string `json:"description"`
	Result      T      `json:"result"`
}

type tgMe struct {
	ID        int64  `json:"id"`
	Username  string `json:"username"`
	FirstName string `json:"first_name"`
}

type tgChat struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	Type  string `json:"type"`
}

type tgDocument struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	FileName     string `json:"file_name"`
	MimeType     string `json:"mime_type"`
	FileSize     int64  `json:"file_size"`
}

type tgMessage struct {
	MessageID int64      `json:"message_id"`
	Document  tgDocument `json:"document"`
}

type tgFile struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	FilePath     string `json:"file_path"`
	FileSize     int64  `json:"file_size"`
}

type customTestResponse struct {
	OK          bool   `json:"ok"`
	Message     string `json:"message"`
	BotUsername string `json:"bot_username"`
	BotID       int64  `json:"bot_id"`
	ChatTitle   string `json:"chat_title"`
	ChatID      string `json:"chat_id"`
}

type customUploadResponse struct {
	OK           bool   `json:"ok"`
	Message      string `json:"message"`
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	MessageID    int64  `json:"message_id"`
	FileName     string `json:"file_name"`
	MimeType     string `json:"mime_type"`
	Size         int64  `json:"size"`
}

type customError struct {
	Error   string `json:"error"`
	Message string `json:"message"`
}

type gatewayHTTPError struct {
	Status   int
	Raw      string
	Friendly string
}

func (e *gatewayHTTPError) Error() string {
	if strings.TrimSpace(e.Friendly) != "" {
		return strings.TrimSpace(e.Friendly)
	}
	return fmt.Sprintf("gateway status %d: %s", e.Status, strings.TrimSpace(e.Raw))
}

func gatewayFriendlyMessage(status int, raw string) string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	if status == http.StatusForbidden || status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable {
		if strings.Contains(lower, "just a moment") || strings.Contains(lower, "enable javascript and cookies") || strings.Contains(lower, "cf_chl") || strings.Contains(lower, "managed challenge") || strings.Contains(lower, "<!doctype html") {
			return "gateway.js.gripe 返回了 Cloudflare 挑战页，当前测试请求未真正到达 /api/v1/tgbots。请在 Cloudflare 中为 gateway.js.gripe 的 /api/v1/tgbots* 添加放行或 Skip 规则后再重试。"
		}
	}
	return ""
}

func allowGatewayFallback(err error) bool {
	var httpErr *gatewayHTTPError
	if errors.As(err, &httpErr) {
		switch httpErr.Status {
		case http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusNotImplemented:
			return true
		default:
			return false
		}
	}
	msg := strings.ToLower(strings.TrimSpace(err.Error()))
	return strings.Contains(msg, "invalid gateway response")
}

func escapePathPreserveSlashes(v string) string {
	parts := strings.Split(v, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}

func (c *TelegramClient) methodURL(base, botToken, method string) string {
	return strings.TrimRight(base, "/") + "/bot" + url.PathEscape(botToken) + "/" + method
}

func (c *TelegramClient) fileURL(base, botToken, filePath string) string {
	return strings.TrimRight(base, "/") + "/file/bot" + url.PathEscape(botToken) + "/" + escapePathPreserveSlashes(filePath)
}

func normalizeTelegramFilePath(filePath string) string {
	fp := strings.TrimSpace(strings.ReplaceAll(filePath, "\\", "/"))
	if fp == "" {
		return ""
	}
	fp = strings.TrimPrefix(fp, "./")
	fp = strings.TrimPrefix(fp, "/")
	known := []string{
		"photos/", "documents/", "videos/", "video_notes/", "voice/", "audio/", "audios/",
		"animations/", "stickers/", "thumbnails/", "profile_photos/",
	}
	lower := strings.ToLower(fp)
	for _, k := range known {
		if i := strings.Index(lower, k); i >= 0 {
			return fp[i:]
		}
	}
	return fp
}

func (c *TelegramClient) doJSON(ctx context.Context, method, endpoint string, body io.Reader, out any, contentType string) error {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "mypicture-backend/7.0 (+https://pic.js.gripe)")
	req.Header.Set("Accept", "application/json, text/plain, */*")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 400 {
		var ce customError
		rawText := strings.TrimSpace(string(raw))
		if json.Unmarshal(raw, &ce) == nil {
			msg := strings.TrimSpace(ce.Error)
			if msg == "" {
				msg = strings.TrimSpace(ce.Message)
			}
			if msg != "" {
				rawText = msg
			}
		}
		return &gatewayHTTPError{Status: resp.StatusCode, Raw: rawText, Friendly: gatewayFriendlyMessage(resp.StatusCode, rawText)}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("invalid gateway response: %w", err)
	}
	return nil
}

func (c *TelegramClient) tryCustomTest(ctx context.Context, tg models.TelegramSettings) (models.ChannelTestResult, error) {
	base := strings.TrimRight(tg.GatewayBaseURL, "/")
	if base == "" {
		return models.ChannelTestResult{}, fmt.Errorf("empty TGBots API base URL")
	}
	payload := map[string]string{"bot_token": tg.BotToken, "chat_id": tg.ChatID}
	b, _ := json.Marshal(payload)
	var out customTestResponse
	if err := c.doJSON(ctx, http.MethodPost, base+"/test", bytes.NewReader(b), &out, "application/json"); err != nil {
		return models.ChannelTestResult{}, err
	}
	if !out.OK {
		if strings.TrimSpace(out.Message) == "" {
			return models.ChannelTestResult{}, fmt.Errorf("channel test failed")
		}
		return models.ChannelTestResult{}, fmt.Errorf(strings.TrimSpace(out.Message))
	}
	return models.ChannelTestResult{BotUsername: out.BotUsername, BotID: out.BotID, ChatTitle: out.ChatTitle, ChatID: out.ChatID, Success: true, Message: strings.TrimSpace(out.Message)}, nil
}

func (c *TelegramClient) telegramCompatibleTest(ctx context.Context, tg models.TelegramSettings) (models.ChannelTestResult, error) {
	var me tgEnvelope[tgMe]
	if err := c.doJSON(ctx, http.MethodGet, c.methodURL(tg.GatewayBaseURL, tg.BotToken, "getMe"), nil, &me, ""); err != nil {
		return models.ChannelTestResult{}, err
	}
	if !me.OK {
		return models.ChannelTestResult{}, fmt.Errorf(me.Description)
	}
	form := url.Values{}
	form.Set("chat_id", tg.ChatID)
	var chat tgEnvelope[tgChat]
	if err := c.doJSON(ctx, http.MethodPost, c.methodURL(tg.GatewayBaseURL, tg.BotToken, "getChat"), strings.NewReader(form.Encode()), &chat, "application/x-www-form-urlencoded"); err != nil {
		return models.ChannelTestResult{}, err
	}
	if !chat.OK {
		return models.ChannelTestResult{}, fmt.Errorf(chat.Description)
	}
	return models.ChannelTestResult{BotUsername: me.Result.Username, BotID: me.Result.ID, ChatTitle: chat.Result.Title, ChatID: fmt.Sprintf("%d", chat.Result.ID), Success: true, Message: "Bot credentials are valid and the target chat is reachable."}, nil
}

func (c *TelegramClient) TestChannel(ctx context.Context, tg models.TelegramSettings) (models.ChannelTestResult, error) {
	out, err := c.tryCustomTest(ctx, tg)
	if err == nil {
		return out, nil
	}
	if !allowGatewayFallback(err) {
		return models.ChannelTestResult{}, err
	}
	return c.telegramCompatibleTest(ctx, tg)
}

func (c *TelegramClient) tryCustomUpload(ctx context.Context, tg models.TelegramSettings, localPath, filename string) (tgMessage, error) {
	var msg tgMessage
	base := strings.TrimRight(tg.GatewayBaseURL, "/")
	f, err := os.Open(localPath)
	if err != nil {
		return msg, err
	}
	defer f.Close()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("bot_token", tg.BotToken)
	_ = w.WriteField("chat_id", tg.ChatID)
	part, err := w.CreateFormFile("file", filename)
	if err != nil {
		return msg, err
	}
	if _, err := io.Copy(part, f); err != nil {
		return msg, err
	}
	if err := w.Close(); err != nil {
		return msg, err
	}
	var out customUploadResponse
	if err := c.doJSON(ctx, http.MethodPost, base+"/upload", &buf, &out, w.FormDataContentType()); err != nil {
		return msg, err
	}
	if !out.OK {
		if strings.TrimSpace(out.Message) == "" {
			return msg, fmt.Errorf("upload failed")
		}
		return msg, fmt.Errorf(strings.TrimSpace(out.Message))
	}
	msg.MessageID = out.MessageID
	msg.Document = tgDocument{FileID: out.FileID, FileUniqueID: out.FileUniqueID, FileName: out.FileName, MimeType: out.MimeType, FileSize: out.Size}
	if msg.Document.FileID == "" {
		return msg, fmt.Errorf("empty file_id returned by /upload")
	}
	return msg, nil
}

func (c *TelegramClient) telegramCompatibleUpload(ctx context.Context, tg models.TelegramSettings, localPath, filename string) (tgMessage, error) {
	var out tgEnvelope[tgMessage]
	f, err := os.Open(localPath)
	if err != nil {
		return out.Result, err
	}
	defer f.Close()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if err := w.WriteField("chat_id", tg.ChatID); err != nil {
		return out.Result, err
	}
	part, err := w.CreateFormFile("document", filename)
	if err != nil {
		return out.Result, err
	}
	if _, err := io.Copy(part, f); err != nil {
		return out.Result, err
	}
	_ = w.WriteField("disable_content_type_detection", "false")
	if err := w.Close(); err != nil {
		return out.Result, err
	}
	if err := c.doJSON(ctx, http.MethodPost, c.methodURL(tg.GatewayBaseURL, tg.BotToken, "sendDocument"), &buf, &out, w.FormDataContentType()); err != nil {
		return out.Result, err
	}
	if !out.OK {
		return out.Result, fmt.Errorf(out.Description)
	}
	if out.Result.Document.FileID == "" {
		return out.Result, fmt.Errorf("gateway returned empty document file_id")
	}
	return out.Result, nil
}

func (c *TelegramClient) SendDocument(ctx context.Context, tg models.TelegramSettings, localPath, filename string) (tgMessage, error) {
	msg, err := c.tryCustomUpload(ctx, tg, localPath, filename)
	if err == nil {
		return msg, nil
	}
	if !allowGatewayFallback(err) {
		return tgMessage{}, err
	}
	return c.telegramCompatibleUpload(ctx, tg, localPath, filename)
}

func (c *TelegramClient) telegramCompatibleFetch(ctx context.Context, tg models.TelegramSettings, fileID string) (io.ReadCloser, string, error) {
	form := url.Values{}
	form.Set("file_id", fileID)
	var out tgEnvelope[tgFile]
	if err := c.doJSON(ctx, http.MethodPost, c.methodURL(tg.GatewayBaseURL, tg.BotToken, "getFile"), strings.NewReader(form.Encode()), &out, "application/x-www-form-urlencoded"); err != nil {
		return nil, "", err
	}
	if !out.OK {
		return nil, "", fmt.Errorf(out.Description)
	}
	normalizedPath := normalizeTelegramFilePath(out.Result.FilePath)
	if normalizedPath == "" {
		return nil, "", fmt.Errorf("empty file_path returned by getFile")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.fileURL(tg.GatewayBaseURL, tg.BotToken, normalizedPath), nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	if resp.StatusCode >= 400 {
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, "", fmt.Errorf("file download failed: %d %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	ct := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
	if strings.Contains(ct, "application/json") {
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, "", fmt.Errorf("file download returned json instead of binary: %s", strings.TrimSpace(string(raw)))
	}
	if ct == "" {
		ct = mimeByExt(path.Ext(normalizedPath))
	}
	return resp.Body, ct, nil
}

func (c *TelegramClient) FetchDocument(ctx context.Context, tg models.TelegramSettings, fileID string, originalName string) (io.ReadCloser, string, error) {
	base := strings.TrimRight(tg.GatewayBaseURL, "/")
	q := url.Values{}
	q.Set("bot_token", tg.BotToken)
	q.Set("chat_id", tg.ChatID)
	q.Set("file_id", fileID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/fetch?"+q.Encode(), nil)
	if err == nil {
		req.Header.Set("User-Agent", "mypicture-backend/15.0 (+https://pic.js.gripe)")
		resp, err := c.HTTPClient.Do(req)
		if err == nil {
			if resp.StatusCode < 400 {
				ct := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
				if !strings.Contains(ct, "application/json") {
					if ct == "" {
						ct = mimeByExt(path.Ext(originalName))
					}
					return resp.Body, ct, nil
				}
			}
			resp.Body.Close()
		}
	}
	return c.telegramCompatibleFetch(ctx, tg, fileID)
}

func mimeByExt(ext string) string {
	switch strings.ToLower(ext) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".mp4":
		return "video/mp4"
	default:
		return "application/octet-stream"
	}
}
