#!/usr/bin/env python3
from pathlib import Path
import re

ROOT = Path.cwd()

def read(path):
    return (ROOT / path).read_text(encoding='utf-8')

def write(path, content):
    (ROOT / path).write_text(content, encoding='utf-8')

def find_matching_brace(s, open_pos):
    depth = 0
    i = open_pos
    in_str = None
    esc = False
    while i < len(s):
        ch = s[i]
        if in_str:
            if esc:
                esc = False
            elif ch == '\\':
                esc = True
            elif ch == in_str:
                in_str = None
        else:
            if ch in ('"', "'", '`'):
                in_str = ch
            elif ch == '{':
                depth += 1
            elif ch == '}':
                depth -= 1
                if depth == 0:
                    return i + 1
        i += 1
    raise RuntimeError('matching brace not found')

def replace_go_func(path, signature, new_body):
    s = read(path)
    idx = s.find(signature)
    if idx < 0:
        raise SystemExit(f'missing function signature: {signature}')
    open_pos = s.find('{', idx)
    end = find_matching_brace(s, open_pos)
    s = s[:idx] + new_body + s[end:]
    write(path, s)

def remove_extra_account_cookie_blocks(path):
    s = read(path)
    middleware_idx = s.find('func (a *App) middleware(next http.Handler) http.Handler')
    middleware_end = -1
    if middleware_idx >= 0:
        middleware_end = find_matching_brace(s, s.find('{', middleware_idx))

    needle = 'if token, ok := a.accountSessionCookie(r); ok {'
    pos = 0
    changed = False
    while True:
        idx = s.find(needle, pos)
        if idx < 0:
            break
        if middleware_idx <= idx < middleware_end:
            pos = idx + len(needle)
            continue
        line_start = s.rfind('\n', 0, idx) + 1
        open_pos = s.find('{', idx)
        block_end = find_matching_brace(s, open_pos)
        # remove one following blank line if present
        if block_end < len(s) and s[block_end:block_end+1] == '\n':
            block_end += 1
        s = s[:line_start] + s[block_end:]
        changed = True
        pos = line_start
    if changed:
        write(path, s)

# 1) config.go: add fields and defaults structurally, no fragile marker.
p = 'internal/config/config.go'
s = read(p)
if 'AccountAuthEnabled' not in s:
    m = re.search(r'type\s+Config\s+struct\s*\{([\s\S]*?)\n\}', s)
    if not m:
        raise SystemExit('cannot find Config struct in internal/config/config.go')
    fields = '''
\tAccountAuthEnabled     bool   `json:"account_auth_enabled"`
\tAccountBaseURL         string `json:"account_base_url"`
\tAccountLoginURL        string `json:"account_login_url"`
\tAccountClientID        string `json:"account_client_id"`
\tAccountClientSecret    string `json:"account_client_secret"`
\tAccountRedirectURI     string `json:"account_redirect_uri"`
\tAccountScopes          string `json:"account_scopes"`
\tAccountSessionTTLHours int    `json:"account_session_ttl_hours"`'''
    s = s[:m.end()-1] + fields + s[m.end()-1:]

if 'cfg.AccountBaseURL' not in s:
    defaults = '''\tif cfg.PublicBaseURL == "" {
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
'''
    s = s.replace('\treturn cfg, nil', defaults + '\treturn cfg, nil', 1)
write(p, s)

# 2) main.go: ensure account file migration runs.
p = 'cmd/mypicture/main.go'
s = read(p)
if 'MigrateAccountFiles' not in s:
    s = s.replace('''if err := store.Migrate(ctx); err != nil {
\t\tlog.Fatalf("migrate db: %v", err)
\t}''', '''if err := store.Migrate(ctx); err != nil {
\t\tlog.Fatalf("migrate db: %v", err)
\t}
\tif err := store.MigrateAccountFiles(ctx); err != nil {
\t\tlog.Fatalf("migrate account files: %v", err)
\t}''')
write(p, s)

# 3) app.go: constants/routes/middleware are normalized.
p = 'internal/web/app.go'
s = read(p)
if 'ctxAccountUserKey' not in s:
    s = s.replace('''ctxAdminKey   contextKey = "admin"
\tctxSessionKey contextKey = "session"''', '''ctxAdminKey        contextKey = "admin"
\tctxSessionKey      contextKey = "session"
\tctxAccountUserKey contextKey = "account_user"''')

if 'mux.HandleFunc("/login", a.handleFilesLogin)' not in s:
    s = s.replace('mux.HandleFunc("/healthz", a.handleHealth)', '''mux.HandleFunc("/healthz", a.handleHealth)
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
\tmux.HandleFunc("/my/files", a.handleMyFiles)''', 1)
write(p, s)

middleware = '''func (a *App) middleware(next http.Handler) http.Handler {
\treturn http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
\t\ta.addSecurityHeaders(w)
\t\tctx := r.Context()

\t\tif token, ok := a.accountSessionCookie(r); ok {
\t\t\thash := hashToken(token)
\t\t\tsess, err := a.Store.GetAccountSessionByHash(ctx, hash)
\t\t\tif err == nil && sess.ExpiresAt.After(time.Now()) {
\t\t\t\tuser := models.AccountUser{
\t\t\t\t\tID:          sess.AccountID,
\t\t\t\t\tEmail:       sess.Email,
\t\t\t\t\tDisplayName: sess.DisplayName,
\t\t\t\t\tRole:        sess.Role,
\t\t\t\t\tUserType:    sess.UserType,
\t\t\t\t\tStatus:      "active",
\t\t\t\t}
\t\t\t\tctx = context.WithValue(ctx, ctxAccountUserKey, &user)
\t\t\t\t_ = a.Store.TouchAccountSession(ctx, sess.ID)
\t\t\t}
\t\t}

\t\tif token, ok := a.sessionCookie(r); ok {
\t\t\thash := hashToken(token)
\t\t\tsess, err := a.Store.GetSessionByHash(ctx, hash)
\t\t\tif err == nil && sess.ExpiresAt.After(time.Now()) {
\t\t\t\tadmin, err := a.Store.GetAdminByID(ctx, sess.AdminID)
\t\t\t\tif err == nil && !admin.Disabled {
\t\t\t\t\tctx = context.WithValue(ctx, ctxAdminKey, &admin)
\t\t\t\t\tctx = context.WithValue(ctx, ctxSessionKey, &sess)
\t\t\t\t\t_ = a.Store.TouchSession(ctx, sess.ID)
\t\t\t\t}
\t\t\t}
\t\t}

\t\tif strings.HasPrefix(r.URL.Path, "/admin") {
\t\t\t_ = a.Store.DeleteExpiredSessions(ctx)
\t\t}
\t\tif strings.HasPrefix(r.URL.Path, "/my/") || strings.HasPrefix(r.URL.Path, "/auth/account") {
\t\t\t_ = a.Store.DeleteExpiredAccountSessions(ctx)
\t\t}
\t\tnext.ServeHTTP(w, r.WithContext(ctx))
\t})
}
'''
replace_go_func(p, 'func (a *App) middleware(next http.Handler) http.Handler', middleware)
remove_extra_account_cookie_blocks(p)

s = read(p)
s = s.replace('site.UploadMaxBytes = 10 * 1024 * 1024', 'site.UploadMaxBytes = 2 * 1024 * 1024 * 1024')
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
\t\tif strings.HasSuffix(allowed, "/*") && strings.HasPrefix(mimeType, strings.TrimSuffix(allowed, "/*")+"/") {
\t\t\treturn true
\t\t}
\t}
\treturn false
}'''
s = s.replace(old, new)
if 'SetImageOwner(r.Context(), img.ID' not in s:
    s = s.replace('''if err := a.Store.CreateImage(r.Context(), img); err != nil {
\t\t\trespondJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "保存图片记录失败: " + err.Error()})
\t\t\treturn
\t\t}''', '''if err := a.Store.CreateImage(r.Context(), img); err != nil {
\t\t\trespondJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "保存文件记录失败: " + err.Error()})
\t\t\treturn
\t\t}
\t\tif owner := a.currentAccountUser(r); owner != nil {
\t\t\t_ = a.Store.SetImageOwner(r.Context(), img.ID, *owner, "account")
\t\t}''')
s = s.replace('请选择至少一个图片文件', '请选择至少一个文件')
s = s.replace('上传到 Telegram 通道失败', '上传到 Telegram 文件通道失败')
write(p, s)
print('[refactor] mypicture source normalized safely')
