package web

import (
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"mypicture/internal/models"
	"mypicture/internal/services"
)

const accountSessionCookieName = "files_account_session"
const accountStateCookieName = "files_account_state"

func (a *App) accountClient() *services.AccountClient {
	return services.NewAccountClient(a.Config.AccountBaseURL, a.Config.AccountClientID, a.Config.AccountClientSecret)
}

func (a *App) accountAuthEnabled() bool {
	return a.Config.AccountAuthEnabled && a.accountClient().Enabled() && strings.TrimSpace(a.Config.AccountLoginURL) != "" && strings.TrimSpace(a.Config.AccountRedirectURI) != ""
}

func (a *App) currentAccountUser(r *http.Request) *models.AccountUser {
	v := r.Context().Value(ctxAccountUserKey)
	if v == nil {
		return nil
	}
	user, _ := v.(*models.AccountUser)
	return user
}

func (a *App) handleFilesLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !a.accountAuthEnabled() {
		http.Error(w, "account login is not configured", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>登录 - files.js.gripe</title><style>body{font-family:system-ui,sans-serif;max-width:720px;margin:8vh auto;padding:24px;line-height:1.7}a.button{display:inline-block;padding:.75rem 1rem;border-radius:10px;background:#111;color:#fff;text-decoration:none}</style></head><body><h1>登录 files.js.gripe</h1><p>使用 JS.Gripe 统一账户登录后，可以管理自己上传的文件。</p><p><a class="button" href="/auth/account/start">使用统一账户登录</a></p><p><a href="/">返回上传页</a></p></body></html>`)
}

func (a *App) handleAccountStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !a.accountAuthEnabled() {
		http.Error(w, "account login is not configured", http.StatusServiceUnavailable)
		return
	}
	state := randomString(32)
	http.SetCookie(w, &http.Cookie{Name: accountStateCookieName, Value: state, Path: "/", MaxAge: 600, HttpOnly: true, Secure: isSecureRequest(r), SameSite: http.SameSiteLaxMode})
	u, err := url.Parse(a.Config.AccountLoginURL)
	if err != nil {
		http.Error(w, "bad account login url", http.StatusInternalServerError)
		return
	}
	q := u.Query()
	q.Set("client_id", a.Config.AccountClientID)
	q.Set("redirect_uri", a.Config.AccountRedirectURI)
	q.Set("scope", strings.TrimSpace(a.Config.AccountScopes))
	q.Set("state", state)
	q.Set("prompt", "consent")
	u.RawQuery = q.Encode()
	http.Redirect(w, r, u.String(), http.StatusSeeOther)
}

func (a *App) handleAccountCallback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !a.accountAuthEnabled() {
		http.Error(w, "account login is not configured", http.StatusServiceUnavailable)
		return
	}
	stateCookie, err := r.Cookie(accountStateCookieName)
	if err != nil || stateCookie.Value == "" || stateCookie.Value != r.URL.Query().Get("state") {
		http.Error(w, "invalid account login state", http.StatusBadRequest)
		return
	}
	accountSession := strings.TrimSpace(r.URL.Query().Get("account_session"))
	if accountSession == "" {
		http.Error(w, "missing account session", http.StatusBadRequest)
		return
	}
	user, expiresAt, err := a.accountClient().Me(r.Context(), accountSession)
	if err != nil {
		http.Error(w, "account verify failed: "+err.Error(), http.StatusUnauthorized)
		return
	}
	if strings.TrimSpace(user.ID) == "" {
		http.Error(w, "account user id is empty", http.StatusUnauthorized)
		return
	}
	if expiresAt.IsZero() {
		ttl := time.Duration(a.Config.AccountSessionTTLHours) * time.Hour
		if ttl <= 0 {
			ttl = 7 * 24 * time.Hour
		}
		expiresAt = time.Now().UTC().Add(ttl)
	}
	token := randomString(48)
	if err := a.Store.CreateAccountSession(r.Context(), models.AccountSession{
		TokenHash: hashToken(token), AccountID: user.ID, Email: user.Email, DisplayName: user.DisplayName, Role: user.Role, UserType: user.UserType,
		ExpiresAt: expiresAt, CreatedAt: time.Now().UTC(), LastSeenAt: time.Now().UTC(), IP: clientIP(r), UserAgent: r.UserAgent(),
	}); err != nil {
		http.Error(w, "create account session failed: "+err.Error(), http.StatusInternalServerError)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: accountStateCookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: isSecureRequest(r), SameSite: http.SameSiteLaxMode})
	http.SetCookie(w, &http.Cookie{Name: accountSessionCookieName, Value: token, Path: "/", Expires: expiresAt, HttpOnly: true, Secure: isSecureRequest(r), SameSite: http.SameSiteLaxMode})
	http.Redirect(w, r, "/my/files", http.StatusSeeOther)
}

func (a *App) handleAccountLogout(w http.ResponseWriter, r *http.Request) {
	if token, ok := a.accountSessionCookie(r); ok {
		_ = a.Store.DeleteAccountSessionByHash(r.Context(), hashToken(token))
	}
	http.SetCookie(w, &http.Cookie{Name: accountSessionCookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: isSecureRequest(r), SameSite: http.SameSiteLaxMode})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (a *App) handleMyFiles(w http.ResponseWriter, r *http.Request) {
	user := a.currentAccountUser(r)
	if user == nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	perPage := 20
	offset := (page - 1) * perPage
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	files, total, err := a.Store.ListImagesByOwner(r.Context(), user.ID, q, perPage, offset)
	if err != nil {
		http.Error(w, "load files failed: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>我的文件 - files.js.gripe</title><style>body{font-family:system-ui,sans-serif;max-width:1040px;margin:40px auto;padding:0 18px;line-height:1.7}.top{display:flex;justify-content:space-between;gap:1rem;align-items:center}.card{border:1px solid #ddd;border-radius:12px;padding:14px;margin:12px 0}code{background:#f5f5f5;padding:.1rem .25rem;border-radius:5px}.danger{color:#b00020}</style></head><body><div class="top"><div><h1>我的文件</h1><p>%s %s · 共 %d 个文件</p></div><p><a href="/">上传</a> · <a href="/auth/account/logout">退出登录</a></p></div><form method="get"><input name="q" value="%s" placeholder="搜索文件名、ID、SHA256"><button>搜索</button></form>`,
		template.HTMLEscapeString(user.DisplayName), template.HTMLEscapeString(user.Email), total, template.HTMLEscapeString(q))
	for _, file := range files {
		fmt.Fprintf(w, `<article class="card"><h2>%s</h2><p><code>%s</code> · %s · %d bytes</p><p><a href="/file/%s">打开</a> · <a href="/api/file/%s/info">信息</a></p><form method="post" action="/my/files/%s/delete" onsubmit="return confirm('确认删除这个文件？')"><button class="danger">删除</button></form></article>`,
			template.HTMLEscapeString(file.OriginalFilename), template.HTMLEscapeString(file.ID), template.HTMLEscapeString(file.MIMEType), file.SizeBytes,
			template.URLQueryEscaper(file.ID), template.URLQueryEscaper(file.ID), template.URLQueryEscaper(file.ID))
	}
	fmt.Fprintf(w, `<p>第 %d 页</p></body></html>`, page)
}

func (a *App) handleMyFileRoutes(w http.ResponseWriter, r *http.Request) {
	user := a.currentAccountUser(r)
	if user == nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/delete") {
		http.NotFound(w, r)
		return
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/my/files/"), "/")
	if len(parts) < 2 || parts[0] == "" {
		http.NotFound(w, r)
		return
	}
	if err := a.Store.HardDeleteImageForOwner(r.Context(), user.ID, parts[0], "deleted by owner"); err != nil {
		http.Error(w, "delete failed: "+err.Error(), http.StatusNotFound)
		return
	}
	a.audit(r, nil, "file.owner.delete", "image", parts[0], "ok", "owner="+user.ID)
	http.Redirect(w, r, "/my/files", http.StatusSeeOther)
}

func (a *App) accountSessionCookie(r *http.Request) (string, bool) {
	c, err := r.Cookie(accountSessionCookieName)
	if err != nil || strings.TrimSpace(c.Value) == "" {
		return "", false
	}
	return c.Value, true
}

func isSecureRequest(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") || strings.Contains(strings.ToLower(r.Header.Get("CF-Visitor")), `"scheme":"https"`)
}
