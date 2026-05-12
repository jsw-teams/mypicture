#!/usr/bin/env python3
from pathlib import Path

ROOT = Path.cwd()

def read(p):
    return (ROOT / p).read_text(encoding="utf-8")

def write(p, s):
    (ROOT / p).write_text(s, encoding="utf-8")

# config.go
p = "internal/config/config.go"
s = read(p)
if "AccountAuthEnabled" not in s:
    s = s.replace(
        'FrontendDistDir         string `json:"frontend_dist_dir"`',
        '''FrontendDistDir         string `json:"frontend_dist_dir"`
\tAccountAuthEnabled       bool   `json:"account_auth_enabled"`
\tAccountBaseURL           string `json:"account_base_url"`
\tAccountLoginURL          string `json:"account_login_url"`
\tAccountClientID          string `json:"account_client_id"`
\tAccountClientSecret      string `json:"account_client_secret"`
\tAccountRedirectURI       string `json:"account_redirect_uri"`
\tAccountScopes            string `json:"account_scopes"`
\tAccountSessionTTLHours   int    `json:"account_session_ttl_hours"`'''
    )
    s = s.replace(
        '''if cfg.TGBotsBaseURL == "" {
\t\tcfg.TGBotsBaseURL = "https://gateway.js.gripe/api/v1/tgbots"
\t}
\treturn cfg, nil''',
        '''if cfg.TGBotsBaseURL == "" {
\t\tcfg.TGBotsBaseURL = "https://gateway.js.gripe/api/v1/tgbots"
\t}
\tif cfg.PublicBaseURL == "" {
\t\tcfg.PublicBaseURL = "https://files.js.gripe"
\t}
\tif cfg.AccountBaseURL == "" {
\t\tcfg.AccountBaseURL = "https://gateway.js.gripe/api/v1/myaccount"
\t}
\tif cfg.AccountLoginURL == "" {
\t\tcfg.AccountLoginURL = "https://account.js.gripe/login"
\t}
\tif cfg.AccountRedirectURI == "" {
\t\tcfg.AccountRedirectURI = "https://files.js.gripe/auth/account/callback"
\t}
\tif cfg.AccountScopes == "" {
\t\tcfg.AccountScopes = "accounts:read identities:resolve"
\t}
\tif cfg.AccountSessionTTLHours <= 0 {
\t\tcfg.AccountSessionTTLHours = 24 * 7
\t}
\treturn cfg, nil'''
    )
write(p, s)

# main.go
p = "cmd/mypicture/main.go"
s = read(p)
if "MigrateAccountFiles" not in s:
    s = s.replace(
        '''if err := store.Migrate(ctx); err != nil {
\t\tlog.Fatalf("migrate db: %v", err)
\t}''',
        '''if err := store.Migrate(ctx); err != nil {
\t\tlog.Fatalf("migrate db: %v", err)
\t}
\tif err := store.MigrateAccountFiles(ctx); err != nil {
\t\tlog.Fatalf("migrate account files: %v", err)
\t}'''
    )
write(p, s)

# db.go
p = "internal/db/db.go"
s = read(p)
s = s.replace("upload_max_bytes INTEGER NOT NULL DEFAULT 10485760", "upload_max_bytes INTEGER NOT NULL DEFAULT 2147483648")
s = s.replace("allowed_mimes TEXT NOT NULL DEFAULT 'image/jpeg,image/png,image/gif,image/webp'", "allowed_mimes TEXT NOT NULL DEFAULT '*/*'")
write(p, s)

# app.go
p = "internal/web/app.go"
s = read(p)

if 'ctxAccountUserKey' not in s:
    s = s.replace(
        '''ctxAdminKey   contextKey = "admin"
\tctxSessionKey contextKey = "session"''',
        '''ctxAdminKey        contextKey = "admin"
\tctxSessionKey      contextKey = "session"
\tctxAccountUserKey contextKey = "account_user"'''
    )

if 'mux.HandleFunc("/login", a.handleFilesLogin)' not in s:
    s = s.replace(
        '''mux.HandleFunc("/healthz", a.handleHealth)''',
        '''mux.HandleFunc("/healthz", a.handleHealth)
\tmux.HandleFunc("/robots.txt", a.handleRobots)
\tmux.HandleFunc("/llms.txt", a.handleLLMSTxt)
\tmux.HandleFunc("/llms-full.txt", a.handleLLMSFullTxt)
\tmux.HandleFunc("/md/", a.handleMarkdownMirror)
\tmux.HandleFunc("/asset-manifest.json", a.handleCrawlerProbe404)
\tmux.HandleFunc("/build-manifest.json", a.handleCrawlerProbe404)
\tmux.HandleFunc("/stats.json", a.handleCrawlerProbe404)
\tmux.HandleFunc("/webpack-stats.json", a.handleCrawlerProbe404)
\tmux.HandleFunc("/login", a.handleFilesLogin)
\tmux.HandleFunc("/auth/account/start", a.handleAccountStart)
\tmux.HandleFunc("/auth/account/callback", a.handleAccountCallback)
\tmux.HandleFunc("/auth/account/logout", a.handleAccountLogout)
\tmux.HandleFunc("/my/files/", a.handleMyFileRoutes)
\tmux.HandleFunc("/my/files", a.handleMyFiles)'''
    )

if 'GetAccountSessionByHash' not in s:
    s = s.replace(
        '''if token, ok := a.sessionCookie(r); ok {''',
        '''if token, ok := a.accountSessionCookie(r); ok {
\t\t\thash := hashToken(token)
\t\t\tsess, err := a.Store.GetAccountSessionByHash(ctx, hash)
\t\t\tif err == nil && sess.ExpiresAt.After(time.Now()) {
\t\t\t\tuser := models.AccountUser{
\t\t\t\t\tID: sess.AccountID,
\t\t\t\t\tEmail: sess.Email,
\t\t\t\t\tDisplayName: sess.DisplayName,
\t\t\t\t\tRole: sess.Role,
\t\t\t\t\tUserType: sess.UserType,
\t\t\t\t\tStatus: "active",
\t\t\t\t}
\t\t\t\tctx = context.WithValue(ctx, ctxAccountUserKey, &user)
\t\t\t\t_ = a.Store.TouchAccountSession(ctx, sess.ID)
\t\t\t}
\t\t}
\t\tif token, ok := a.sessionCookie(r); ok {'''
    )

s = s.replace("site.UploadMaxBytes = 10 * 1024 * 1024", "site.UploadMaxBytes = 2 * 1024 * 1024 * 1024")
s = s.replace('site.AllowedMIMEs = "image/jpeg,image/png,image/gif,image/webp"', 'site.AllowedMIMEs = "*/*"')

old = '''func isAllowedMIME(mimeType string, allowedCSV string) bool {
\tmimeType = strings.ToLower(strings.TrimSpace(strings.Split(mimeType, ";")[0]))
\tfor _, v := range strings.Split(allowedCSV, ",") {
\t\tif strings.ToLower(strings.TrimSpace(v)) == mimeType {
\t\t\treturn true
\t\t}
\t}
\treturn false
}'''
new = '''func isAllowedMIME(mimeType string, allowedCSV string) bool {
\tmimeType = strings.ToLower(strings.TrimSpace(strings.Split(mimeType, ";")[0]))
\tallowedCSV = strings.TrimSpace(allowedCSV)
\tif allowedCSV == "" || allowedCSV == "*/*" || allowedCSV == "*" {
\t\treturn true
\t}
\tfor _, v := range strings.Split(allowedCSV, ",") {
\t\tallowed := strings.ToLower(strings.TrimSpace(v))
\t\tif allowed == "*/*" || allowed == "*" || allowed == mimeType {
\t\t\treturn true
\t\t}
\t\tif strings.HasSuffix(allowed, "/*") {
\t\t\tprefix := strings.TrimSuffix(allowed, "/*")
\t\t\tif strings.HasPrefix(mimeType, prefix+"/") {
\t\t\t\treturn true
\t\t\t}
\t\t}
\t}
\treturn false
}'''
s = s.replace(old, new)

if 'SetImageOwner(r.Context(), img.ID' not in s:
    s = s.replace(
        '''if err := a.Store.CreateImage(r.Context(), img); err != nil {
\t\t\trespondJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "保存图片记录失败: " + err.Error()})
\t\t\treturn
\t\t}''',
        '''if err := a.Store.CreateImage(r.Context(), img); err != nil {
\t\t\trespondJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "保存文件记录失败: " + err.Error()})
\t\t\treturn
\t\t}
\t\tif owner := a.currentAccountUser(r); owner != nil {
\t\t\t_ = a.Store.SetImageOwner(r.Context(), img.ID, *owner, "account")
\t\t}'''
    )

s = s.replace("请选择至少一个图片文件", "请选择至少一个文件")
s = s.replace("上传到 Telegram 通道失败", "上传到 Telegram 文件通道失败")
write(p, s)

print("[patch] mypicture source patched for files.js.gripe account-owned file uploads")
