package web

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"mypicture/internal/account"
	"mypicture/internal/config"
	"mypicture/internal/db"
	"mypicture/internal/models"
	"mypicture/internal/services"
)

type App struct {
	Config      config.Config
	Store       *db.Store
	Renderer    *Renderer
	Telegram    *services.TelegramClient
	Captcha     *services.CaptchaService
	Cache       *services.CacheService
	Cloudflare  *services.CloudflareClient
	Account     *account.Client
	limiter     *rateLimiter
	staticFS    http.Handler
	frontendFS  http.Handler
	hasFrontend bool
}

type contextKey string

const (
	ctxAdminKey       contextKey = "admin"
	ctxSessionKey     contextKey = "session"
	ctxAccountUserKey contextKey = "account_user"
)

type ViewData struct {
	Title                  string
	Site                   models.SiteSettings
	SiteSettings           models.SiteSettings
	Captcha                services.CaptchaPublicConfig
	CaptchaSettings        models.CaptchaSettings
	Telegram               models.TelegramSettings
	Cloudflare             models.CloudflareSettings
	CurrentAdmin           *models.Admin
	CSRFToken              string
	Error                  string
	Success                string
	Images                 []models.Image
	Image                  *models.Image
	AuditLogs              []models.AuditLog
	BatchID                string
	GeneratedAdminUsername string
	GeneratedAdminPassword string
	Query                  string
	IncludeDeleted         bool
	Total                  int
	Page                   int
	PerPage                int
	ChannelTest            *models.ChannelTestResult
	PublicBaseURL          string
	ConfirmURL             string
	Lang                   string
	CurrentPath            string
	CountryOptions         []CountryOption
	MimeOptions            []MIMEOption
	TotalPages             int
	HasPrev                bool
	HasNext                bool
	PrevPageURL            string
	NextPageURL            string
}

type rateLimiter struct {
	mu    sync.Mutex
	hits  map[string][]time.Time
	nowFn func() time.Time
}

func newRateLimiter() *rateLimiter {
	return &rateLimiter{
		hits:  map[string][]time.Time{},
		nowFn: time.Now,
	}
}

func (r *rateLimiter) Allow(key string, perMinute int) bool {
	if perMinute <= 0 {
		return true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.nowFn()
	window := now.Add(-1 * time.Minute)
	cur := r.hits[key]
	kept := cur[:0]
	for _, t := range cur {
		if t.After(window) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= perMinute {
		r.hits[key] = kept
		return false
	}
	kept = append(kept, now)
	r.hits[key] = kept
	return true
}

func NewApp(cfg config.Config, store *db.Store, renderer *Renderer) *App {
	staticSub, _ := fs.Sub(Assets, "static")
	frontendDir := strings.TrimSpace(cfg.FrontendDistDir)
	if frontendDir == "" {
		frontendDir = filepath.Join("frontend", "dist")
	}
	frontendIndex := filepath.Join(frontendDir, "index.html")
	_, frontendErr := os.Stat(frontendIndex)
	return &App{
		Config:      cfg,
		Store:       store,
		Renderer:    renderer,
		Telegram:    services.NewTelegramClient(),
		Captcha:     services.NewCaptchaService(),
		Cache:       services.NewCacheService(cfg.CacheDir, time.Duration(cfg.DownloadCacheTTLMinutes)*time.Minute, services.NewTelegramClient()),
		Cloudflare:  services.NewCloudflareClient(),
		Account:     account.NewClient(account.Config{Enabled: cfg.Account.Enabled, BaseURL: cfg.Account.BaseURL}),
		limiter:     newRateLimiter(),
		staticFS:    http.FileServer(http.FS(staticSub)),
		frontendFS:  http.FileServer(http.Dir(frontendDir)),
		hasFrontend: frontendErr == nil,
	}
}

func (a *App) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/static/", http.StripPrefix("/static/", a.staticFS))
	mux.HandleFunc("/assets/", a.handleFrontendAsset)
	mux.HandleFunc("/brand/", a.handleFrontendAsset)
	mux.HandleFunc("/healthz", a.handleHealth)
	mux.HandleFunc("/robots.txt", a.handleRobots)
	mux.HandleFunc("/llms.txt", a.handleLLMSTxt)
	mux.HandleFunc("/llms-full.txt", a.handleLLMSFullTxt)
	mux.HandleFunc("/md/", a.handleMarkdownMirror)
	mux.HandleFunc("/asset-manifest.json", a.handleCrawlerProbe404)
	mux.HandleFunc("/build-manifest.json", a.handleCrawlerProbe404)
	mux.HandleFunc("/stats.json", a.handleCrawlerProbe404)
	mux.HandleFunc("/webpack-stats.json", a.handleCrawlerProbe404)
	mux.HandleFunc("/login", a.handleFilesLogin)
	mux.HandleFunc("/auth/account/start", a.handleAccountStart)
	mux.HandleFunc("/auth/account/callback", a.handleAccountCallback)
	mux.HandleFunc("/auth/account/logout", a.handleAccountLogout)
	mux.HandleFunc("/my/files/", a.handleMyFileRoutes)
	mux.HandleFunc("/my/files", a.handleMyFiles)
	mux.HandleFunc("/api/bootstrap", a.handleAPIBootstrap)
	mux.HandleFunc("/api/account/me", a.handleAPIAccountMe)
	mux.HandleFunc("/api/uploads/", a.handleAPIUploadBatch)
	mux.HandleFunc("/api/file/", a.handleAPIFileRoutes)
	mux.HandleFunc("/api/admin/summary", a.withAdmin(a.handleAPIAdminSummary))
	mux.HandleFunc("/api/admin/images", a.withAdmin(a.handleAPIAdminImages))
	mux.HandleFunc("/sitemap.xml", a.handleSitemap)
	mux.HandleFunc("/setup", a.handleSetup)
	mux.HandleFunc("/upload", a.handleUpload)
	mux.HandleFunc("/uploads/", a.handleBatchResults)
	mux.HandleFunc("/file/", a.handleImageRoutes)
	mux.HandleFunc("/admin/login", a.handleAdminLogin)
	mux.HandleFunc("/admin/logout", a.withAdmin(a.handleAdminLogout))
	mux.HandleFunc("/admin/account", a.withAdmin(a.handleAdminAccount))
	mux.HandleFunc("/admin/images/", a.withAdmin(a.handleAdminImageRoutes))
	mux.HandleFunc("/admin/images", a.withAdmin(a.handleAdminImages))
	mux.HandleFunc("/admin/settings/site", a.withAdmin(a.handleAdminSiteSettings))
	mux.HandleFunc("/admin/settings/captcha", a.withAdmin(a.handleAdminCaptchaSettings))
	mux.HandleFunc("/admin/settings/telegram/test", a.withAdmin(a.handleAdminTelegramTest))
	mux.HandleFunc("/admin/settings/telegram", a.withAdmin(a.handleAdminTelegramSettings))
	mux.HandleFunc("/admin/settings/cdn/test", a.withAdmin(a.handleAdminCDNTest))
	mux.HandleFunc("/admin/settings/cdn", a.withAdmin(a.handleAdminCDNSettings))
	mux.HandleFunc("/admin", a.withAdmin(a.handleAdminDashboard))
	mux.HandleFunc("/", a.handleHome)
	return a.middleware(mux)
}

func (a *App) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.addSecurityHeaders(w)
		ctx := r.Context()

		if token, ok := a.accountSessionCookie(r); ok {
			hash := hashToken(token)
			sess, err := a.Store.GetAccountSessionByHash(ctx, hash)
			if err == nil && sess.ExpiresAt.After(time.Now()) {
				user := models.AccountUser{
					ID:          sess.AccountID,
					Email:       sess.Email,
					DisplayName: sess.DisplayName,
					Role:        sess.Role,
					UserType:    sess.UserType,
					Status:      "active",
				}
				ctx = context.WithValue(ctx, ctxAccountUserKey, &user)
				_ = a.Store.TouchAccountSession(ctx, sess.ID)
			}
		}

		if token, ok := a.sessionCookie(r); ok {
			hash := hashToken(token)
			sess, err := a.Store.GetSessionByHash(ctx, hash)
			if err == nil && sess.ExpiresAt.After(time.Now()) {
				admin, err := a.Store.GetAdminByID(ctx, sess.AdminID)
				if err == nil && !admin.Disabled {
					ctx = context.WithValue(ctx, ctxAdminKey, &admin)
					ctx = context.WithValue(ctx, ctxSessionKey, &sess)
					_ = a.Store.TouchSession(ctx, sess.ID)
				}
			}
		}

		if strings.HasPrefix(r.URL.Path, "/admin") {
			_ = a.Store.DeleteExpiredSessions(ctx)
		}
		if strings.HasPrefix(r.URL.Path, "/my/") || strings.HasPrefix(r.URL.Path, "/auth/account") {
			_ = a.Store.DeleteExpiredAccountSessions(ctx)
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (a *App) addSecurityHeaders(w http.ResponseWriter) {
	w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
	w.Header().Set("Content-Security-Policy", "default-src 'self' https: data: blob:; script-src 'self' 'unsafe-inline' https:; style-src 'self' 'unsafe-inline' https:; img-src 'self' data: https: blob:; frame-src https:; object-src 'none'; base-uri 'self'; form-action 'self';")
}

func (a *App) currentLang(r *http.Request) string {
	return normalizeLang(r.Header.Get("Accept-Language"))
}

func (a *App) sessionCookie(r *http.Request) (string, bool) {
	c, err := r.Cookie("mypicture_session")
	if err != nil || strings.TrimSpace(c.Value) == "" {
		return "", false
	}
	return c.Value, true
}

func (a *App) currentAdmin(r *http.Request) *models.Admin {
	v := r.Context().Value(ctxAdminKey)
	if v == nil {
		return nil
	}
	admin, _ := v.(*models.Admin)
	return admin
}

func (a *App) currentSession(r *http.Request) *models.Session {
	v := r.Context().Value(ctxSessionKey)
	if v == nil {
		return nil
	}
	sess, _ := v.(*models.Session)
	return sess
}

func (a *App) withAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if a.currentAdmin(r) == nil {
			http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
			return
		}
		next(w, r)
	}
}

func (a *App) requireInitialized(w http.ResponseWriter, r *http.Request) (models.SiteSettings, bool) {
	site, err := a.Store.GetSiteSettings(r.Context())
	if err != nil {
		http.Error(w, "failed to load site settings", http.StatusInternalServerError)
		return site, false
	}
	applySiteDefaults(&site)
	if !site.Initialized && r.URL.Path != "/setup" {
		http.Redirect(w, r, "/setup", http.StatusSeeOther)
		return site, false
	}
	return site, true
}

func (a *App) render(w http.ResponseWriter, r *http.Request, status int, tmpl string, data ViewData) {
	if data.Site.ID == 0 {
		site, _ := a.Store.GetSiteSettings(r.Context())
		data.Site = site
	}
	applySiteDefaults(&data.Site)
	if data.PublicBaseURL == "" {
		data.PublicBaseURL = a.publicBaseURL(r, data.Site)
	}
	if data.CurrentAdmin == nil {
		data.CurrentAdmin = a.currentAdmin(r)
	}
	if data.CSRFToken == "" {
		if sess := a.currentSession(r); sess != nil {
			data.CSRFToken = sess.CSRFToken
		}
	}
	if data.Lang == "" {
		data.Lang = a.currentLang(r)
	}
	if data.CurrentPath == "" {
		data.CurrentPath = r.URL.RequestURI()
	}
	if len(data.CountryOptions) == 0 {
		data.CountryOptions = countryOptions
	}
	if len(data.MimeOptions) == 0 {
		data.MimeOptions = mimeOptions
	}
	a.Renderer.HTML(w, status, tmpl, data)
}

func (a *App) publicBaseURL(r *http.Request, site models.SiteSettings) string {
	host := strings.TrimSpace(r.Header.Get("X-Forwarded-Host"))
	if host == "" {
		host = strings.TrimSpace(r.Header.Get("Host"))
	}
	if host == "" {
		host = strings.TrimSpace(r.Host)
	}
	if host == "" && strings.TrimSpace(site.PublicBaseURL) != "" {
		return strings.TrimRight(site.PublicBaseURL, "/")
	}
	if host == "" && strings.TrimSpace(a.Config.PublicBaseURL) != "" {
		return strings.TrimRight(a.Config.PublicBaseURL, "/")
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	if cfv := strings.TrimSpace(r.Header.Get("CF-Visitor")); cfv != "" {
		var v struct {
			Scheme string `json:"scheme"`
		}
		if json.Unmarshal([]byte(cfv), &v) == nil && strings.EqualFold(v.Scheme, "https") {
			scheme = "https"
		}
	}
	if strings.Contains(host, ",") {
		host = strings.TrimSpace(strings.Split(host, ",")[0])
	}
	return scheme + "://" + host
}

func randomString(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return hex.EncodeToString(buf)[:n]
}

func hashToken(v string) string {
	sum := sha256.Sum256([]byte(v))
	return hex.EncodeToString(sum[:])
}

func buildPageURL(r *http.Request, page int) string {
	if page < 1 {
		page = 1
	}
	q := r.URL.Query()
	q.Set("page", strconv.Itoa(page))
	return r.URL.Path + "?" + q.Encode()
}

func applySiteDefaults(site *models.SiteSettings) {
	if site == nil {
		return
	}
	if strings.TrimSpace(site.SiteName) == "" {
		site.SiteName = "pic.js.gripe"
	}
	if strings.TrimSpace(site.DefaultAccessMode) == "" {
		site.DefaultAccessMode = "public"
	}
	if strings.TrimSpace(site.DefaultHotlinkPolicy) == "" {
		site.DefaultHotlinkPolicy = "allow"
	}
	if strings.TrimSpace(site.DefaultGeoPolicyMode) == "" {
		site.DefaultGeoPolicyMode = "none"
	}
	if site.UploadMaxBytes <= 0 {
		site.UploadMaxBytes = 2 * 1024 * 1024 * 1024
	}
	if strings.TrimSpace(site.AllowedMIMEs) == "" {
		site.AllowedMIMEs = "*/*"
	}
	if site.UploadRateLimitPerMin <= 0 {
		site.UploadRateLimitPerMin = 20
	}
}

func clientIP(r *http.Request) string {
	candidates := []string{
		r.Header.Get("CF-Connecting-IP"),
		r.Header.Get("X-Forwarded-For"),
		r.Header.Get("X-Real-IP"),
		r.RemoteAddr,
	}
	for _, c := range candidates {
		c = strings.TrimSpace(strings.Split(c, ",")[0])
		if c == "" {
			continue
		}
		if host, _, err := net.SplitHostPort(c); err == nil {
			return host
		}
		return c
	}
	return ""
}

func isAllowedMIME(mimeType string, allowedCSV string) bool {
	mimeType = strings.ToLower(strings.TrimSpace(strings.Split(mimeType, ";")[0]))
	allowedCSV = strings.TrimSpace(allowedCSV)
	if allowedCSV == "" || allowedCSV == "*/*" || allowedCSV == "*" {
		return true
	}
	for _, v := range strings.Split(allowedCSV, ",") {
		allowed := strings.ToLower(strings.TrimSpace(v))
		if allowed == "*/*" || allowed == "*" || allowed == mimeType {
			return true
		}
		if strings.HasSuffix(allowed, "/*") {
			prefix := strings.TrimSuffix(allowed, "/*")
			if strings.HasPrefix(mimeType, prefix+"/") {
				return true
			}
		}
	}
	return false
}

func wantsHTML(r *http.Request) bool {
	accept := r.Header.Get("Accept")
	dest := r.Header.Get("Sec-Fetch-Dest")
	mode := r.Header.Get("Sec-Fetch-Mode")
	if strings.Contains(accept, "text/html") {
		return true
	}
	if dest == "document" || dest == "iframe" {
		return true
	}
	if mode == "navigate" {
		return true
	}
	return false
}

func isExternalHotlink(r *http.Request) bool {
	ref := strings.TrimSpace(r.Referer())
	if ref == "" {
		return false
	}
	u, err := http.NewRequest(http.MethodGet, ref, nil)
	if err != nil {
		return false
	}
	return !strings.EqualFold(u.URL.Hostname(), r.Host)
}

func readBoolForm(r *http.Request, key string) bool {
	v := strings.ToLower(strings.TrimSpace(r.FormValue(key)))
	return v == "1" || v == "true" || v == "on" || v == "yes"
}

func (a *App) verifyCSRF(r *http.Request) bool {
	sess := a.currentSession(r)
	if sess == nil {
		return false
	}
	return subtleEqual(sess.CSRFToken, r.FormValue("csrf_token"))
}

func subtleEqual(a, b string) bool {
	sumA := sha256.Sum256([]byte(a))
	sumB := sha256.Sum256([]byte(b))
	return sumA == sumB
}

func (a *App) audit(r *http.Request, admin *models.Admin, action, targetType, targetID, status, detail string) {
	var adminID *int64
	if admin != nil {
		v := admin.ID
		adminID = &v
	}
	_ = a.Store.CreateAuditLog(r.Context(), models.AuditLog{
		AdminID:    adminID,
		Action:     action,
		TargetType: targetType,
		TargetID:   targetID,
		Status:     status,
		Detail:     detail,
		IP:         clientIP(r),
		CreatedAt:  time.Now().UTC(),
	})
}

func (a *App) handleHealth(w http.ResponseWriter, r *http.Request) {
	_, err := a.Store.GetSiteSettings(r.Context())
	if err != nil {
		http.Error(w, "db error: "+err.Error(), http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, `{"ok":true}`)
}

func (a *App) handleSetup(w http.ResponseWriter, r *http.Request) {
	site, err := a.Store.GetSiteSettings(r.Context())
	if err != nil {
		http.Error(w, "failed to load settings", http.StatusInternalServerError)
		return
	}
	applySiteDefaults(&site)
	if site.Initialized {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	switch r.Method {
	case http.MethodGet:
		a.render(w, r, http.StatusOK, "setup", ViewData{Title: "初始化", Site: site})
	case http.MethodPost:
		if err := r.ParseForm(); err != nil {
			a.render(w, r, http.StatusBadRequest, "setup", ViewData{Title: "初始化", Site: site, Error: "表单解析失败"})
			return
		}
		token := strings.TrimSpace(r.FormValue("t"))
		if token == "" || token != a.Config.BootstrapToken {
			a.render(w, r, http.StatusUnauthorized, "setup", ViewData{Title: "初始化", Site: site, Error: "bootstrap token 不正确"})
			return
		}
		username := strings.TrimSpace(r.FormValue("u"))
		password := r.FormValue("p")
		confirmPassword := r.FormValue("p2")
		if username == "" {
			a.render(w, r, http.StatusBadRequest, "setup", ViewData{Title: "初始化", Site: site, Error: "管理员用户名不能为空"})
			return
		}
		if len(password) < 8 {
			a.render(w, r, http.StatusBadRequest, "setup", ViewData{Title: "初始化", Site: site, Error: "管理员密码至少需要 8 位"})
			return
		}
		if password != confirmPassword {
			a.render(w, r, http.StatusBadRequest, "setup", ViewData{Title: "初始化", Site: site, Error: "两次输入的管理员密码不一致"})
			return
		}
		host := strings.TrimSpace(r.Header.Get("X-Forwarded-Host"))
		if host == "" {
			host = strings.TrimSpace(r.Host)
		}
		if host == "" {
			host = "pic.js.gripe"
		}
		site.SiteName = host
		site.SiteDescription = ""
		site.PublicBaseURL = ""
		adminCount, err := a.Store.CountAdmins(r.Context())
		if err != nil {
			http.Error(w, "failed to count admins", http.StatusInternalServerError)
			return
		}
		if adminCount > 0 {
			a.render(w, r, http.StatusConflict, "setup", ViewData{Title: "初始化", Site: site, Error: "已存在管理员账号，请清理旧数据库后重新初始化"})
			return
		}
		hash, _ := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		if _, err := a.Store.CreateAdmin(r.Context(), username, string(hash), false); err != nil {
			a.render(w, r, http.StatusInternalServerError, "setup", ViewData{Title: "初始化", Site: site, Error: "创建管理员失败: " + err.Error()})
			return
		}
		site.Initialized = true
		if err := a.Store.UpdateSiteSettings(r.Context(), site); err != nil {
			a.render(w, r, http.StatusInternalServerError, "setup", ViewData{Title: "初始化", Site: site, Error: "保存站点设置失败: " + err.Error()})
			return
		}
		a.audit(r, nil, "site.setup", "site", "1", "ok", "site initialized")
		http.Redirect(w, r, "/admin/login?setup=done", http.StatusSeeOther)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (a *App) handleHome(w http.ResponseWriter, r *http.Request) {
	site, ok := a.requireInitialized(w, r)
	if !ok {
		return
	}
	if r.URL.Path != "/" {
		if a.serveFrontendRoute(w, r) {
			return
		}
		if a.serveFrontend404(w, r) {
			return
		}
		a.render(w, r, http.StatusNotFound, "not_found", ViewData{Title: "未找到", Site: site})
		return
	}
	if a.serveFrontendRoute(w, r) {
		return
	}
	captchaCfg, _ := a.Store.GetCaptchaSettings(r.Context())
	a.render(w, r, http.StatusOK, "home", ViewData{
		Title:   site.SiteName,
		Site:    site,
		Captcha: a.Captcha.PublicConfig(captchaCfg),
	})
}

func (a *App) handleUpload(w http.ResponseWriter, r *http.Request) {
	site, ok := a.requireInitialized(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !a.limiter.Allow(clientIP(r), site.UploadRateLimitPerMin) {
		respondJSON(w, http.StatusTooManyRequests, map[string]any{"ok": false, "error": "上传过于频繁，请稍后再试"})
		return
	}
	captchaCfg, _ := a.Store.GetCaptchaSettings(r.Context())
	if err := a.Captcha.Verify(r.Context(), captchaCfg, r.FormValue("captcha_token"), clientIP(r)); err != nil {
		respondJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	maxMemory := site.UploadMaxBytes * 2
	if maxMemory < 16<<20 {
		maxMemory = 16 << 20
	}
	if err := r.ParseMultipartForm(maxMemory); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "无法解析上传表单: " + err.Error()})
		return
	}
	files := r.MultipartForm.File["files"]
	if len(files) == 0 {
		respondJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请选择至少一个文件"})
		return
	}
	tg, err := a.Store.GetTelegramSettings(r.Context())
	if err == nil && strings.TrimSpace(tg.GatewayBaseURL) == "" {
		tg.GatewayBaseURL = a.Config.TGBotsBaseURL
	}
	if err != nil || strings.TrimSpace(tg.BotToken) == "" || strings.TrimSpace(tg.ChatID) == "" {
		respondJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "上传通道尚未配置完成"})
		return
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
	var uploaded []map[string]any
	for _, fh := range files {
		if fh.Size > site.UploadMaxBytes {
			respondJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": fmt.Sprintf("%s 超出大小限制", fh.Filename)})
			return
		}
		src, err := fh.Open()
		if err != nil {
			respondJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "无法读取文件"})
			return
		}
		tmpPath, err := services.WriteTempUpload(src, a.Config.TempDir, filepath.Ext(fh.Filename))
		src.Close()
		if err != nil {
			respondJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "临时保存失败: " + err.Error()})
			return
		}
		defer os.Remove(tmpPath)

		head, _ := os.ReadFile(tmpPath)
		mtype := http.DetectContentType(head)
		if !isAllowedMIME(mtype, site.AllowedMIMEs) {
			respondJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": fmt.Sprintf("%s 文件类型不允许：%s", fh.Filename, mtype)})
			return
		}
		hash, size, err := services.HashFile(tmpPath)
		if err != nil {
			respondJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "计算文件哈希失败"})
			return
		}
		width, height := services.DetectDimensions(tmpPath)
		msg, err := a.Telegram.SendDocument(r.Context(), tg, tmpPath, fh.Filename)
		if err != nil {
			a.audit(r, nil, "image.upload", "telegram", fh.Filename, "error", err.Error())
			respondJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": "上传到 Telegram 文件通道失败: " + err.Error()})
			return
		}
		img := models.Image{
			ID:                randomString(16),
			BatchID:           batchID,
			OriginalFilename:  fh.Filename,
			MIMEType:          mtype,
			SizeBytes:         size,
			SHA256:            hash,
			Width:             width,
			Height:            height,
			TelegramChatID:    tg.ChatID,
			TelegramMessageID: msg.MessageID,
			TelegramFileID:    msg.Document.FileID,
			TelegramUniqueID:  msg.Document.FileUniqueID,
			AccessMode:        site.DefaultAccessMode,
			GeoPolicyMode:     site.DefaultGeoPolicyMode,
			GeoCountries:      site.DefaultGeoCountries,
			HotlinkPolicy:     site.DefaultHotlinkPolicy,
			RequireConfirm:    site.DefaultRequireConfirm,
			SensitiveMode:     "normal",
			SensitiveReason:   "",
			SensitiveNote:     "",
			CreatedAt:         time.Now().UTC(),
			UpdatedAt:         time.Now().UTC(),
		}
		if err := a.Store.CreateImage(r.Context(), img); err != nil {
			respondJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "保存文件记录失败: " + err.Error()})
			return
		}
		if owner := a.currentAccountUser(r); owner != nil {
			_ = a.Store.SetImageOwner(r.Context(), img.ID, *owner, "account")
		}
		_ = a.Cache.SeedFromLocal(img, tmpPath)
		_ = os.Remove(tmpPath)
		uploaded = append(uploaded, map[string]any{
			"id":   img.ID,
			"name": img.OriginalFilename,
		})
	}
	respondJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"batch_id": batchID,
		"count":    len(uploaded),
	})
}

func respondJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (a *App) serveFrontendRoute(w http.ResponseWriter, r *http.Request) bool {
	if !a.hasFrontend || r.Method != http.MethodGet {
		return false
	}
	file, ok := a.frontendRouteFile(r.URL.Path)
	if !ok {
		return false
	}
	frontendDir := strings.TrimSpace(a.Config.FrontendDistDir)
	if frontendDir == "" {
		frontendDir = filepath.Join("frontend", "dist")
	}
	http.ServeFile(w, r, filepath.Join(frontendDir, file))
	return true
}

func (a *App) frontendRouteFile(path string) (string, bool) {
	path = strings.TrimSuffix(path, "/")
	if path == "" {
		path = "/"
	}
	switch path {
	case "/":
		return "index.html", true
	case "/admin":
		return filepath.Join("admin", "index.html"), true
	case "/admin/login":
		return filepath.Join("admin", "login", "index.html"), true
	case "/admin/images":
		return filepath.Join("admin", "images", "index.html"), true
	case "/admin/settings/site":
		return filepath.Join("admin", "settings", "site", "index.html"), true
	case "/admin/settings/captcha":
		return filepath.Join("admin", "settings", "captcha", "index.html"), true
	case "/admin/settings/telegram":
		return filepath.Join("admin", "settings", "telegram", "index.html"), true
	case "/admin/settings/cdn":
		return filepath.Join("admin", "settings", "cdn", "index.html"), true
	case "/admin/account":
		return filepath.Join("admin", "account", "index.html"), true
	}
	if strings.HasPrefix(path, "/uploads/") || (strings.HasPrefix(path, "/file/") && strings.HasSuffix(path, "/confirm")) {
		return "index.html", true
	}
	return "", false
}

func (a *App) serveFrontend404(w http.ResponseWriter, r *http.Request) bool {
	if !a.hasFrontend || r.Method != http.MethodGet {
		return false
	}
	frontendDir := strings.TrimSpace(a.Config.FrontendDistDir)
	if frontendDir == "" {
		frontendDir = filepath.Join("frontend", "dist")
	}
	body, err := os.ReadFile(filepath.Join(frontendDir, "404.html"))
	if err != nil {
		return false
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write(body)
	return true
}

func (a *App) handleFrontendAsset(w http.ResponseWriter, r *http.Request) {
	if !a.hasFrontend || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		http.NotFound(w, r)
		return
	}
	a.frontendFS.ServeHTTP(w, r)
}

func (a *App) handleAPIBootstrap(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		respondJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	site, err := a.Store.GetSiteSettings(r.Context())
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "failed to load site settings"})
		return
	}
	applySiteDefaults(&site)
	captchaCfg, _ := a.Store.GetCaptchaSettings(r.Context())
	respondJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"initialized": site.Initialized,
		"setup_url":   "/setup",
		"lang":        a.currentLang(r),
		"site": map[string]any{
			"site_name":        site.SiteName,
			"site_description": site.SiteDescription,
			"seo_title":        site.SEOTitle,
			"seo_description":  site.SEODescription,
			"seo_keywords":     site.SEOKeywords,
			"upload_max_bytes": site.UploadMaxBytes,
			"allowed_mimes":    splitCSV(site.AllowedMIMEs),
			"public_base_url":  a.publicBaseURL(r, site),
		},
		"captcha": a.Captcha.PublicConfig(captchaCfg),
	})
}

func (a *App) handleAPIAccountMe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		respondJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	if !a.Config.Account.Enabled {
		respondJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error": "account integration disabled"})
		return
	}
	user, err := a.Account.Me(r.Context(), account.BearerToken(r))
	if err != nil {
		respondJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "invalid account session"})
		return
	}
	respondJSON(w, http.StatusOK, map[string]any{
		"ok": true,
		"user": map[string]any{
			"id":                   user.ID,
			"email":                user.Email,
			"display_name":         user.DisplayName,
			"role":                 user.Role,
			"must_change_password": user.MustChangePassword,
		},
		"resource_owner_id": user.ID,
		"next": map[string]any{
			"image_owner_column": "images.owner_user_id",
			"purpose":            "use this id to isolate each user's images, albums, tags, and upload batches",
		},
	})
}

func splitCSV(v string) []string {
	out := []string{}
	for _, part := range strings.Split(v, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func (a *App) handleAPIUploadBatch(w http.ResponseWriter, r *http.Request) {
	site, ok := a.requireInitialized(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodGet {
		respondJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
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
	baseURL := a.publicBaseURL(r, site)
	items := make([]map[string]any, 0, len(images))
	for _, img := range images {
		if img.DeletedAt != nil {
			continue
		}
		fileURL := "/file/" + img.ID
		items = append(items, map[string]any{
			"id":           img.ID,
			"name":         img.OriginalFilename,
			"url":          fileURL,
			"absolute_url": baseURL + fileURL,
			"download_url": fileURL + "?download=1",
			"mime_type":    img.MIMEType,
			"size_bytes":   img.SizeBytes,
			"width":        img.Width,
			"height":       img.Height,
			"created_at":   img.CreatedAt,
		})
	}
	respondJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"batch_id": batchID,
		"images":   items,
	})
}

func (a *App) handleAPIFileRoutes(w http.ResponseWriter, r *http.Request) {
	site, ok := a.requireInitialized(w, r)
	if !ok {
		return
	}
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/file/"), "/")
	parts := strings.Split(path, "/")
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" {
		respondJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "file route not found"})
		return
	}
	imageID, action := parts[0], parts[1]
	switch action {
	case "info":
		if r.Method != http.MethodGet {
			respondJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		img, err := a.Store.GetImage(r.Context(), imageID)
		if err != nil || img.DeletedAt != nil {
			respondJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "image not found"})
			return
		}
		respondJSON(w, http.StatusOK, map[string]any{
			"ok":                    true,
			"id":                    img.ID,
			"name":                  img.OriginalFilename,
			"url":                   "/file/" + img.ID,
			"confirm_url":           "/file/" + img.ID + "/confirm",
			"requires_confirmation": img.RequireConfirm || img.SensitiveMode == "warn",
			"message":               consentMessage(a.currentLang(r), img),
			"site_name":             site.SiteName,
		})
	case "consent":
		if r.Method != http.MethodPost {
			respondJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		img, err := a.Store.GetImage(r.Context(), imageID)
		if err != nil || img.DeletedAt != nil {
			respondJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "image not found"})
			return
		}
		http.SetCookie(w, &http.Cookie{
			Name:     "mypicture_view_" + imageID,
			Value:    "1",
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			MaxAge:   60 * 60 * 24,
		})
		respondJSON(w, http.StatusOK, map[string]any{"ok": true, "url": "/file/" + img.ID})
	default:
		respondJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "file route not found"})
	}
}

func (a *App) handleAPIAdminSummary(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		respondJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	admin := a.currentAdmin(r)
	site, _ := a.Store.GetSiteSettings(r.Context())
	applySiteDefaults(&site)
	captchaCfg, _ := a.Store.GetCaptchaSettings(r.Context())
	tg, _ := a.Store.GetTelegramSettings(r.Context())
	if strings.TrimSpace(tg.GatewayBaseURL) == "" {
		tg.GatewayBaseURL = a.Config.TGBotsBaseURL
	}
	cf, _ := a.Store.GetCloudflareSettings(r.Context())
	images, total, _ := a.Store.ListImages(r.Context(), "", false, 5, 0)
	logs, _ := a.Store.RecentAuditLogs(r.Context(), 5)
	imageItems := make([]map[string]any, 0, len(images))
	for _, img := range images {
		imageItems = append(imageItems, map[string]any{
			"id":         img.ID,
			"name":       img.OriginalFilename,
			"mime_type":  img.MIMEType,
			"size_bytes": img.SizeBytes,
			"created_at": img.CreatedAt.Local().Format("2006-01-02 15:04"),
			"url":        "/file/" + img.ID,
		})
	}
	logItems := make([]map[string]any, 0, len(logs))
	for _, log := range logs {
		logItems = append(logItems, map[string]any{
			"action":     log.Action,
			"status":     log.Status,
			"detail":     log.Detail,
			"created_at": log.CreatedAt.Local().Format("2006-01-02 15:04"),
		})
	}
	username := ""
	if admin != nil {
		username = admin.Username
	}
	csrf := ""
	if sess := a.currentSession(r); sess != nil {
		csrf = sess.CSRFToken
	}
	respondJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"site_name":  site.SiteName,
		"total":      total,
		"csrf_token": csrf,
		"admin": map[string]any{
			"username": username,
		},
		"images":     imageItems,
		"audit_logs": logItems,
		"site": map[string]any{
			"site_name":                 site.SiteName,
			"site_description":          site.SiteDescription,
			"footer_html":               site.FooterHTML,
			"seo_title":                 site.SEOTitle,
			"seo_description":           site.SEODescription,
			"seo_keywords":              site.SEOKeywords,
			"default_access_mode":       site.DefaultAccessMode,
			"default_hotlink_policy":    site.DefaultHotlinkPolicy,
			"default_geo_policy_mode":   site.DefaultGeoPolicyMode,
			"default_geo_countries":     site.DefaultGeoCountries,
			"default_require_confirm":   site.DefaultRequireConfirm,
			"upload_max_bytes":          site.UploadMaxBytes,
			"allowed_mimes":             site.AllowedMIMEs,
			"upload_rate_limit_per_min": site.UploadRateLimitPerMin,
		},
		"captcha": map[string]any{
			"enabled":    captchaCfg.Enabled,
			"provider":   captchaCfg.Provider,
			"site_key":   captchaCfg.SiteKey,
			"secret_key": maskToken(captchaCfg.SecretKey),
		},
		"telegram": map[string]any{
			"gateway_base_url": tg.GatewayBaseURL,
			"bot_token":        maskToken(tg.BotToken),
			"chat_id":          tg.ChatID,
			"last_test_status": tg.LastTestStatus,
			"last_test_detail": tg.LastTestDetail,
		},
		"cloudflare": map[string]any{
			"cache_enabled":     cf.CacheEnabled,
			"cache_ttl_seconds": cf.CacheTTLSeconds,
			"purge_enabled":     cf.PurgeEnabled,
			"zone_id":           cf.ZoneID,
			"api_token":         maskToken(cf.APIToken),
			"host":              cf.Host,
			"last_test_status":  cf.LastTestStatus,
			"last_test_detail":  cf.LastTestDetail,
		},
	})
}

func (a *App) handleAPIAdminImages(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		respondJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page <= 0 {
		page = 1
	}
	perPage := 10
	images, total, _ := a.Store.ListImages(r.Context(), q, false, perPage, (page-1)*perPage)
	items := make([]map[string]any, 0, len(images))
	for _, img := range images {
		policy := img.GeoPolicyMode
		if img.GeoCountries != "" {
			policy += " / " + img.GeoCountries
		}
		items = append(items, map[string]any{
			"id":         img.ID,
			"name":       img.OriginalFilename,
			"mime_type":  img.MIMEType,
			"size_bytes": img.SizeBytes,
			"created_at": img.CreatedAt.Local().Format("2006-01-02 15:04"),
			"policy":     policy,
			"deleted":    img.DeletedAt != nil,
		})
	}
	respondJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"page":     page,
		"per_page": perPage,
		"total":    total,
		"images":   items,
	})
}

func (a *App) handleSitemap(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	site, _ := a.Store.GetSiteSettings(r.Context())
	base := "https://pic.js.gripe"
	if strings.TrimSpace(site.PublicBaseURL) != "" {
		base = strings.TrimRight(site.PublicBaseURL, "/")
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
  <url><loc>%s/</loc><changefreq>weekly</changefreq><priority>1.0</priority></url>
</urlset>
`, template.HTMLEscapeString(base))
}

func (a *App) handleBatchResults(w http.ResponseWriter, r *http.Request) {
	site, ok := a.requireInitialized(w, r)
	if !ok {
		return
	}
	if a.serveFrontendRoute(w, r) {
		return
	}
	if !strings.HasPrefix(r.URL.Path, "/uploads/") {
		a.render(w, r, http.StatusNotFound, "not_found", ViewData{Title: "未找到", Site: site})
		return
	}
	batchID := strings.TrimPrefix(r.URL.Path, "/uploads/")
	if batchID == "" {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	images, err := a.Store.ListImagesByBatch(r.Context(), batchID)
	if err != nil || len(images) == 0 {
		a.render(w, r, http.StatusNotFound, "not_found", ViewData{Title: "未找到", Site: site})
		return
	}
	a.render(w, r, http.StatusOK, "result", ViewData{
		Title:         "上传结果",
		Site:          site,
		Images:        images,
		BatchID:       batchID,
		PublicBaseURL: a.publicBaseURL(r, site),
	})
}

func countryCode(r *http.Request) string {
	v := strings.ToUpper(strings.TrimSpace(r.Header.Get("CF-IPCountry")))
	if v == "" {
		v = strings.ToUpper(strings.TrimSpace(r.Header.Get("X-Country-Code")))
	}
	return v
}

func (a *App) handleImageRoutes(w http.ResponseWriter, r *http.Request) {
	site, ok := a.requireInitialized(w, r)
	if !ok {
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/file/")
	if path == "" {
		a.render(w, r, http.StatusNotFound, "not_found", ViewData{Title: "未找到", Site: site})
		return
	}
	if strings.HasSuffix(path, "/confirm") {
		imgID := strings.TrimSuffix(path, "/confirm")
		if a.serveFrontendRoute(w, r) {
			return
		}
		a.handleImageConfirm(w, r, site, imgID)
		return
	}
	imgID := strings.Trim(path, "/")
	img, err := a.Store.GetImage(r.Context(), imgID)
	if errors.Is(err, sql.ErrNoRows) || img.DeletedAt != nil {
		a.render(w, r, http.StatusNotFound, "not_found", ViewData{Title: "资源不存在", Site: site})
		return
	}
	if err != nil {
		http.Error(w, "failed to load image", http.StatusInternalServerError)
		return
	}
	if blockedByCountry(img, countryCode(r)) {
		a.render(w, r, http.StatusUnavailableForLegalReasons, "legal", ViewData{Title: "451", Site: site, Image: &img})
		return
	}
	if img.HotlinkPolicy == "deny" && isExternalHotlink(r) && !wantsHTML(r) {
		renderPolicySVG(w, http.StatusForbidden, t(a.currentLang(r), "region_restricted_placeholder"))
		return
	}
	if img.RequireConfirm || img.SensitiveMode == "warn" {
		if !a.hasConsent(r, img.ID) {
			if wantsHTML(r) {
				a.render(w, r, http.StatusForbidden, "confirm", ViewData{
					Title:      "访问确认",
					Site:       site,
					Image:      &img,
					ConfirmURL: "/file/" + img.ID + "/confirm",
				})
				return
			}
			msg := t(a.currentLang(r), "confirm_placeholder")
			if img.SensitiveMode == "warn" {
				msg = t(a.currentLang(r), "sensitive_placeholder")
			}
			renderPolicySVG(w, http.StatusForbidden, msg)
			return
		}
	}
	tg, err := a.Store.GetTelegramSettings(r.Context())
	if err == nil && strings.TrimSpace(tg.GatewayBaseURL) == "" {
		tg.GatewayBaseURL = a.Config.TGBotsBaseURL
	}
	if err != nil {
		http.Error(w, "failed to load telegram settings", http.StatusInternalServerError)
		return
	}
	cachePath, err := a.Cache.Ensure(r.Context(), tg, img)
	if err != nil {
		w.Header().Set("X-Mypicture-File-State", "unavailable")
		renderPolicySVG(w, http.StatusOK, t(a.currentLang(r), "preview_unavailable_placeholder"))
		return
	}
	f, err := os.Open(cachePath)
	if err != nil {
		http.Error(w, "failed to open cached file", http.StatusInternalServerError)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", img.MIMEType)
	if cfCfg, err := a.Store.GetCloudflareSettings(r.Context()); err == nil && cfCfg.CacheEnabled && img.AccessMode == "public" {
		ttl := cfCfg.CacheTTLSeconds
		if ttl <= 0 {
			ttl = 300
		}
		w.Header().Set("Cache-Control", "public, max-age=0, must-revalidate")
		w.Header().Set("Cloudflare-CDN-Cache-Control", fmt.Sprintf("public, s-maxage=%d, stale-if-error=%d", ttl, ttl))
	} else {
		w.Header().Set("Cache-Control", "public, max-age=300")
	}
	w.Header().Set("ETag", img.SHA256)
	w.Header().Set("Cache-Tag", "img:"+img.ID)
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": img.OriginalFilename}))
	}
	http.ServeContent(w, r, img.OriginalFilename, img.UpdatedAt, f)
}

func blockedByCountry(img models.Image, code string) bool {
	if code == "" || strings.EqualFold(code, "XX") {
		return false
	}
	inList := false
	for _, c := range strings.Split(img.GeoCountries, ",") {
		if strings.EqualFold(strings.TrimSpace(c), code) {
			inList = true
			break
		}
	}
	switch strings.TrimSpace(img.GeoPolicyMode) {
	case "block_selected":
		return inList
	case "allow_selected":
		return !inList
	default:
		return false
	}
}

func renderPolicySVG(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `<svg xmlns="http://www.w3.org/2000/svg" width="900" height="500"><rect width="100%%" height="100%%" fill="#0f172a"/><text x="50%%" y="46%%" dominant-baseline="middle" text-anchor="middle" fill="#e2e8f0" font-size="28" font-family="sans-serif">Preview blocked</text><text x="50%%" y="58%%" dominant-baseline="middle" text-anchor="middle" fill="#94a3b8" font-size="18" font-family="sans-serif">%s</text></svg>`, template.HTMLEscapeString(message))
}

func (a *App) hasConsent(r *http.Request, imageID string) bool {
	c, err := r.Cookie("mypicture_view_" + imageID)
	return err == nil && c.Value == "1"
}

func (a *App) handleImageConfirm(w http.ResponseWriter, r *http.Request, site models.SiteSettings, imageID string) {
	img, err := a.Store.GetImage(r.Context(), imageID)
	if err != nil || img.DeletedAt != nil {
		a.render(w, r, http.StatusNotFound, "not_found", ViewData{Title: "资源不存在", Site: site})
		return
	}
	switch r.Method {
	case http.MethodGet:
		a.render(w, r, http.StatusOK, "confirm", ViewData{
			Title:      "访问确认",
			Site:       site,
			Image:      &img,
			ConfirmURL: "/file/" + imageID + "/confirm",
		})
	case http.MethodPost:
		http.SetCookie(w, &http.Cookie{
			Name:     "mypicture_view_" + imageID,
			Value:    "1",
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			MaxAge:   60 * 60 * 24,
		})
		http.Redirect(w, r, "/file/"+imageID, http.StatusSeeOther)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (a *App) handleAdminLogin(w http.ResponseWriter, r *http.Request) {
	site, err := a.Store.GetSiteSettings(r.Context())
	if err != nil {
		http.Error(w, "failed to load site settings", http.StatusInternalServerError)
		return
	}
	if !site.Initialized {
		http.Redirect(w, r, "/setup", http.StatusSeeOther)
		return
	}
	if a.currentAdmin(r) != nil {
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
		return
	}
	switch r.Method {
	case http.MethodGet:
		if a.serveFrontendRoute(w, r) {
			return
		}
		vd := ViewData{Title: "管理员登录", Site: site}
		if r.URL.Query().Get("setup") == "done" {
			vd.Success = "初始化完成，请使用刚创建的管理员账号登录"
		}
		a.render(w, r, http.StatusOK, "admin_login", vd)
	case http.MethodPost:
		if err := r.ParseForm(); err != nil {
			a.render(w, r, http.StatusBadRequest, "admin_login", ViewData{Title: "管理员登录", Site: site, Error: "表单解析失败"})
			return
		}
		admin, err := a.Store.GetAdminByUsername(r.Context(), strings.TrimSpace(r.FormValue("username")))
		if err != nil {
			a.audit(r, nil, "admin.login", "admin", "", "error", "username not found")
			a.render(w, r, http.StatusUnauthorized, "admin_login", ViewData{Title: "管理员登录", Site: site, Error: "账号或密码错误"})
			return
		}
		if err := bcrypt.CompareHashAndPassword([]byte(admin.PasswordHash), []byte(r.FormValue("password"))); err != nil {
			a.audit(r, &admin, "admin.login", "admin", strconv.FormatInt(admin.ID, 10), "error", "password mismatch")
			a.render(w, r, http.StatusUnauthorized, "admin_login", ViewData{Title: "管理员登录", Site: site, Error: "账号或密码错误"})
			return
		}
		token := randomString(48)
		csrf := randomString(32)
		if err := a.Store.CreateSession(r.Context(), admin.ID, hashToken(token), csrf, clientIP(r), r.UserAgent(), time.Now().Add(time.Duration(a.Config.SessionTTLHours)*time.Hour)); err != nil {
			a.render(w, r, http.StatusInternalServerError, "admin_login", ViewData{Title: "管理员登录", Site: site, Error: "会话创建失败"})
			return
		}
		http.SetCookie(w, &http.Cookie{
			Name:     "mypicture_session",
			Value:    token,
			HttpOnly: true,
			Path:     "/",
			SameSite: http.SameSiteLaxMode,
			MaxAge:   a.Config.SessionTTLHours * 3600,
		})
		_ = a.Store.TouchAdminLogin(r.Context(), admin.ID)
		a.audit(r, &admin, "admin.login", "admin", strconv.FormatInt(admin.ID, 10), "ok", "login success")
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (a *App) handleAdminLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
		return
	}
	if !a.verifyCSRF(r) {
		http.Error(w, "bad csrf token", http.StatusBadRequest)
		return
	}
	if token, ok := a.sessionCookie(r); ok {
		_ = a.Store.DeleteSessionByHash(r.Context(), hashToken(token))
	}
	http.SetCookie(w, &http.Cookie{Name: "mypicture_session", Path: "/", MaxAge: -1, HttpOnly: true})
	http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
}

func (a *App) handleAdminDashboard(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && a.serveFrontendRoute(w, r) {
		return
	}
	admin := a.currentAdmin(r)
	site, _ := a.Store.GetSiteSettings(r.Context())
	logs, _ := a.Store.RecentAuditLogs(r.Context(), 5)
	images, total, _ := a.Store.ListImages(r.Context(), "", false, 5, 0)
	a.render(w, r, http.StatusOK, "admin_dashboard", ViewData{
		Title:        "仪表盘",
		Site:         site,
		CurrentAdmin: admin,
		AuditLogs:    logs,
		Images:       images,
		Total:        total,
	})
}

func (a *App) handleAdminSiteSettings(w http.ResponseWriter, r *http.Request) {
	admin := a.currentAdmin(r)
	site, _ := a.Store.GetSiteSettings(r.Context())
	switch r.Method {
	case http.MethodGet:
		if a.serveFrontendRoute(w, r) {
			return
		}
		a.render(w, r, http.StatusOK, "admin_site_settings", ViewData{Title: "站点设置", Site: site, SiteSettings: site, CurrentAdmin: admin})
	case http.MethodPost:
		if err := r.ParseForm(); err != nil || !a.verifyCSRF(r) {
			a.render(w, r, http.StatusBadRequest, "admin_site_settings", ViewData{Title: "站点设置", Site: site, SiteSettings: site, CurrentAdmin: admin, Error: "提交无效"})
			return
		}
		site.SiteName = strings.TrimSpace(r.FormValue("site_name"))
		site.SiteDescription = strings.TrimSpace(r.FormValue("site_description"))
		site.FooterHTML = r.FormValue("footer_html")
		site.SEOTitle = strings.TrimSpace(r.FormValue("seo_title"))
		site.SEODescription = strings.TrimSpace(r.FormValue("seo_description"))
		site.SEOKeywords = strings.TrimSpace(r.FormValue("seo_keywords"))
		site.PublicBaseURL = ""
		site.DefaultAccessMode = strings.TrimSpace(r.FormValue("default_access_mode"))
		if site.DefaultAccessMode == "" {
			site.DefaultAccessMode = "public"
		}
		site.DefaultHotlinkPolicy = strings.TrimSpace(r.FormValue("default_hotlink_policy"))
		if site.DefaultHotlinkPolicy == "" {
			site.DefaultHotlinkPolicy = "allow"
		}
		site.DefaultGeoPolicyMode = strings.TrimSpace(r.FormValue("default_geo_policy_mode"))
		if site.DefaultGeoPolicyMode == "" {
			site.DefaultGeoPolicyMode = "none"
		}
		site.DefaultGeoCountries = parseCountrySelections(r.Form["default_geo_countries"], r.FormValue("default_geo_countries_other"))
		site.DefaultRequireConfirm = readBoolForm(r, "default_require_confirm")
		maxMB, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("upload_max_mb")))
		if maxMB <= 0 {
			maxMB = 10
		}
		site.UploadMaxBytes = int64(maxMB) * 1024 * 1024
		site.AllowedMIMEs = parseMIMESelections(r.Form["allowed_mimes"], r.FormValue("allowed_mimes_other"))
		if site.AllowedMIMEs == "" {
			site.AllowedMIMEs = "*/*"
		}
		rpm, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("upload_rate_limit_per_min")))
		if rpm <= 0 {
			rpm = 20
		}
		site.UploadRateLimitPerMin = rpm
		applySiteDefaults(&site)
		if err := a.Store.UpdateSiteSettings(r.Context(), site); err != nil {
			a.audit(r, admin, "site.update", "site", "1", "error", err.Error())
			a.render(w, r, http.StatusInternalServerError, "admin_site_settings", ViewData{Title: "站点设置", Site: site, SiteSettings: site, CurrentAdmin: admin, Error: err.Error()})
			return
		}
		a.audit(r, admin, "site.update", "site", "1", "ok", "site settings saved")
		a.render(w, r, http.StatusOK, "admin_site_settings", ViewData{Title: "站点设置", Site: site, SiteSettings: site, CurrentAdmin: admin, Success: t(a.currentLang(r), "site_saved")})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (a *App) handleAdminCaptchaSettings(w http.ResponseWriter, r *http.Request) {
	admin := a.currentAdmin(r)
	site, _ := a.Store.GetSiteSettings(r.Context())
	cfg, _ := a.Store.GetCaptchaSettings(r.Context())
	switch r.Method {
	case http.MethodGet:
		if a.serveFrontendRoute(w, r) {
			return
		}
		a.render(w, r, http.StatusOK, "admin_captcha_settings", ViewData{Title: "人机验证", Site: site, CaptchaSettings: cfg, CurrentAdmin: admin})
	case http.MethodPost:
		if err := r.ParseForm(); err != nil || !a.verifyCSRF(r) {
			a.render(w, r, http.StatusBadRequest, "admin_captcha_settings", ViewData{Title: "人机验证", Site: site, CaptchaSettings: cfg, CurrentAdmin: admin, Error: "提交无效"})
			return
		}
		cfg.Enabled = readBoolForm(r, "enabled")
		cfg.Provider = strings.TrimSpace(r.FormValue("provider"))
		if cfg.Provider == "" {
			cfg.Provider = "turnstile"
		}
		cfg.SiteKey = strings.TrimSpace(r.FormValue("site_key"))
		cfg.SecretKey = strings.TrimSpace(r.FormValue("secret_key"))
		if err := a.Store.UpdateCaptchaSettings(r.Context(), cfg); err != nil {
			a.audit(r, admin, "captcha.update", "captcha", "1", "error", err.Error())
			a.render(w, r, http.StatusInternalServerError, "admin_captcha_settings", ViewData{Title: "人机验证", Site: site, CaptchaSettings: cfg, CurrentAdmin: admin, Error: err.Error()})
			return
		}
		a.audit(r, admin, "captcha.update", "captcha", "1", "ok", "captcha settings saved")
		a.render(w, r, http.StatusOK, "admin_captcha_settings", ViewData{Title: "人机验证", Site: site, CaptchaSettings: cfg, CurrentAdmin: admin, Success: "人机验证配置已保存"})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func maskedOrOld(input, old string) string {
	in := strings.TrimSpace(input)
	if in == "" {
		return old
	}
	if strings.Contains(in, "*") {
		return old
	}
	return in
}

func (a *App) handleAdminTelegramSettings(w http.ResponseWriter, r *http.Request) {
	admin := a.currentAdmin(r)
	site, _ := a.Store.GetSiteSettings(r.Context())
	cfg, _ := a.Store.GetTelegramSettings(r.Context())
	if strings.TrimSpace(cfg.GatewayBaseURL) == "" {
		cfg.GatewayBaseURL = a.Config.TGBotsBaseURL
	}
	switch r.Method {
	case http.MethodGet:
		if a.serveFrontendRoute(w, r) {
			return
		}
		a.render(w, r, http.StatusOK, "admin_telegram_settings", ViewData{Title: "Telegram 通道", Site: site, Telegram: cfg, CurrentAdmin: admin})
	case http.MethodPost:
		if err := r.ParseForm(); err != nil || !a.verifyCSRF(r) {
			a.render(w, r, http.StatusBadRequest, "admin_telegram_settings", ViewData{Title: "Telegram 通道", Site: site, Telegram: cfg, CurrentAdmin: admin, Error: "提交无效"})
			return
		}
		cfg.GatewayBaseURL = strings.TrimRight(strings.TrimSpace(r.FormValue("gateway_base_url")), "/")
		if cfg.GatewayBaseURL == "" {
			cfg.GatewayBaseURL = a.Config.TGBotsBaseURL
		}
		cfg.BotToken = maskedOrOld(r.FormValue("bot_token"), cfg.BotToken)
		cfg.ChatID = strings.TrimSpace(r.FormValue("chat_id"))
		if cfg.ChatID == "" {
			cfg.ChatID = cfg.ChatID
		}
		if err := a.Store.UpdateTelegramSettings(r.Context(), cfg); err != nil {
			a.audit(r, admin, "telegram.update", "telegram", "1", "error", err.Error())
			a.render(w, r, http.StatusInternalServerError, "admin_telegram_settings", ViewData{Title: "Telegram 通道", Site: site, Telegram: cfg, CurrentAdmin: admin, Error: err.Error()})
			return
		}
		a.audit(r, admin, "telegram.update", "telegram", "1", "ok", "telegram settings saved")
		a.render(w, r, http.StatusOK, "admin_telegram_settings", ViewData{Title: "Telegram 通道", Site: site, Telegram: cfg, CurrentAdmin: admin, Success: "Telegram 通道配置已保存"})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (a *App) handleAdminTelegramTest(w http.ResponseWriter, r *http.Request) {
	admin := a.currentAdmin(r)
	site, _ := a.Store.GetSiteSettings(r.Context())
	cfg, _ := a.Store.GetTelegramSettings(r.Context())
	if strings.TrimSpace(cfg.GatewayBaseURL) == "" {
		cfg.GatewayBaseURL = a.Config.TGBotsBaseURL
	}
	if r.Method != http.MethodPost || !a.verifyCSRF(r) {
		http.Redirect(w, r, "/admin/settings/telegram", http.StatusSeeOther)
		return
	}
	result, err := a.Telegram.TestChannel(r.Context(), cfg)
	if err != nil {
		_ = a.Store.UpdateTelegramTestResult(r.Context(), "error", err.Error())
		a.audit(r, admin, "telegram.test", "telegram", "1", "error", err.Error())
		a.render(w, r, http.StatusOK, "admin_telegram_settings", ViewData{Title: "Telegram 通道", Site: site, Telegram: cfg, CurrentAdmin: admin, Error: "测试失败: " + err.Error()})
		return
	}
	_ = a.Store.UpdateTelegramTestResult(r.Context(), "ok", result.Message+" / chat="+result.ChatTitle)
	a.audit(r, admin, "telegram.test", "telegram", "1", "ok", result.Message)
	a.render(w, r, http.StatusOK, "admin_telegram_settings", ViewData{Title: "Telegram 通道", Site: site, Telegram: cfg, CurrentAdmin: admin, Success: "测试成功", ChannelTest: &result})
}

func (a *App) handleAdminCDNSettings(w http.ResponseWriter, r *http.Request) {
	admin := a.currentAdmin(r)
	site, _ := a.Store.GetSiteSettings(r.Context())
	cfg, _ := a.Store.GetCloudflareSettings(r.Context())
	switch r.Method {
	case http.MethodGet:
		if a.serveFrontendRoute(w, r) {
			return
		}
		a.render(w, r, http.StatusOK, "admin_cdn_settings", ViewData{Title: "CDN 缓存设置", Site: site, Cloudflare: cfg, CurrentAdmin: admin})
	case http.MethodPost:
		if err := r.ParseForm(); err != nil || !a.verifyCSRF(r) {
			a.render(w, r, http.StatusBadRequest, "admin_cdn_settings", ViewData{Title: "CDN 缓存设置", Site: site, Cloudflare: cfg, CurrentAdmin: admin, Error: "提交无效"})
			return
		}
		oldZone := cfg.ZoneID
		oldToken := cfg.APIToken
		oldHost := cfg.Host
		cfg.CacheEnabled = readBoolForm(r, "cache_enabled")
		ttl, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("cache_ttl_seconds")))
		if ttl <= 0 {
			ttl = 300
		}
		cfg.CacheTTLSeconds = ttl
		cfg.ZoneID = strings.TrimSpace(r.FormValue("zone_id"))
		cfg.APIToken = maskedOrOld(r.FormValue("api_token"), cfg.APIToken)
		cfg.Host = strings.TrimSpace(r.FormValue("host"))
		if cfg.Host == "" {
			cfg.Host = strings.TrimPrefix(strings.TrimPrefix(a.publicBaseURL(r, site), "https://"), "http://")
		}
		if cfg.ZoneID != oldZone || cfg.APIToken != oldToken || cfg.Host != oldHost {
			cfg.PurgeEnabled = false
			cfg.LastTestStatus = ""
			cfg.LastTestDetail = ""
			cfg.LastTestAt = nil
		}
		if err := a.Store.UpdateCloudflareSettings(r.Context(), cfg); err != nil {
			a.audit(r, admin, "cloudflare.update", "cloudflare", "1", "error", err.Error())
			a.render(w, r, http.StatusInternalServerError, "admin_cdn_settings", ViewData{Title: "CDN 缓存设置", Site: site, Cloudflare: cfg, CurrentAdmin: admin, Error: err.Error()})
			return
		}
		a.audit(r, admin, "cloudflare.update", "cloudflare", "1", "ok", "cdn settings saved")
		success := "CDN 缓存设置已保存"
		if !cfg.PurgeEnabled && strings.TrimSpace(cfg.ZoneID) != "" && strings.TrimSpace(cfg.APIToken) != "" {
			success += "，请点击“测试并启用即时清理”后再使用即时失效功能"
		}
		a.render(w, r, http.StatusOK, "admin_cdn_settings", ViewData{Title: "CDN 缓存设置", Site: site, Cloudflare: cfg, CurrentAdmin: admin, Success: success})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (a *App) handleAdminCDNTest(w http.ResponseWriter, r *http.Request) {
	admin := a.currentAdmin(r)
	site, _ := a.Store.GetSiteSettings(r.Context())
	cfg, _ := a.Store.GetCloudflareSettings(r.Context())
	if r.Method != http.MethodPost || !a.verifyCSRF(r) {
		http.Redirect(w, r, "/admin/settings/cdn", http.StatusSeeOther)
		return
	}
	if err := a.Cloudflare.TestPurge(r.Context(), cfg); err != nil {
		_ = a.Store.UpdateCloudflareTestResult(r.Context(), "error", err.Error(), false)
		cfg, _ = a.Store.GetCloudflareSettings(r.Context())
		a.audit(r, admin, "cloudflare.test", "cloudflare", "1", "error", err.Error())
		a.render(w, r, http.StatusOK, "admin_cdn_settings", ViewData{Title: "CDN 缓存设置", Site: site, Cloudflare: cfg, CurrentAdmin: admin, Error: "测试失败：" + err.Error()})
		return
	}
	_ = a.Store.UpdateCloudflareTestResult(r.Context(), "ok", "purge api available", true)
	cfg, _ = a.Store.GetCloudflareSettings(r.Context())
	a.audit(r, admin, "cloudflare.test", "cloudflare", "1", "ok", "purge api available")
	a.render(w, r, http.StatusOK, "admin_cdn_settings", ViewData{Title: "CDN 缓存设置", Site: site, Cloudflare: cfg, CurrentAdmin: admin, Success: "测试成功，已启用即时清理功能"})
}

func (a *App) purgeImageCDN(ctx context.Context, r *http.Request, site models.SiteSettings, img models.Image) error {
	cfg, err := a.Store.GetCloudflareSettings(ctx)
	if err != nil || !cfg.PurgeEnabled {
		return nil
	}
	base := a.publicBaseURL(r, site)
	return a.Cloudflare.PurgeURL(ctx, cfg, strings.TrimRight(base, "/")+"/file/"+img.ID)
}

func (a *App) handleAdminImages(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && a.serveFrontendRoute(w, r) {
		return
	}
	admin := a.currentAdmin(r)
	site, _ := a.Store.GetSiteSettings(r.Context())
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	includeDeleted := false
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page <= 0 {
		page = 1
	}
	perPage := 5
	images, total, _ := a.Store.ListImages(r.Context(), q, includeDeleted, perPage, (page-1)*perPage)
	totalPages := 0
	if total > 0 {
		totalPages = (total + perPage - 1) / perPage
	}
	if totalPages == 0 {
		totalPages = 1
	}
	hasPrev := page > 1
	hasNext := page < totalPages
	a.render(w, r, http.StatusOK, "admin_images", ViewData{
		Title:          "图片管理",
		Site:           site,
		CurrentAdmin:   admin,
		Images:         images,
		Query:          q,
		IncludeDeleted: includeDeleted,
		Page:           page,
		PerPage:        perPage,
		Total:          total,
		TotalPages:     totalPages,
		HasPrev:        hasPrev,
		HasNext:        hasNext,
		PrevPageURL:    buildPageURL(r, page-1),
		NextPageURL:    buildPageURL(r, page+1),
		PublicBaseURL:  a.publicBaseURL(r, site),
	})
}

func (a *App) handleAdminImageRoutes(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/admin/images/")
	if path == "" {
		http.Redirect(w, r, "/admin/images", http.StatusSeeOther)
		return
	}
	if strings.HasSuffix(path, "/delete") {
		id := strings.TrimSuffix(path, "/delete")
		a.handleAdminImageDelete(w, r, strings.Trim(id, "/"))
		return
	}
	if strings.HasSuffix(path, "/purge") {
		id := strings.TrimSuffix(path, "/purge")
		a.handleAdminImagePurge(w, r, strings.Trim(id, "/"))
		return
	}
	a.handleAdminImageEdit(w, r, strings.Trim(path, "/"))
}

func imagePolicyChanged(aImg, bImg models.Image) bool {
	return aImg.AccessMode != bImg.AccessMode ||
		aImg.GeoPolicyMode != bImg.GeoPolicyMode ||
		aImg.GeoCountries != bImg.GeoCountries ||
		aImg.HotlinkPolicy != bImg.HotlinkPolicy ||
		aImg.RequireConfirm != bImg.RequireConfirm ||
		aImg.SensitiveMode != bImg.SensitiveMode ||
		aImg.SensitiveReason != bImg.SensitiveReason ||
		aImg.SensitiveNote != bImg.SensitiveNote
}

func (a *App) handleAdminImageEdit(w http.ResponseWriter, r *http.Request, id string) {
	admin := a.currentAdmin(r)
	site, _ := a.Store.GetSiteSettings(r.Context())
	img, err := a.Store.GetImage(r.Context(), id)
	if err != nil || img.DeletedAt != nil {
		a.render(w, r, http.StatusNotFound, "not_found", ViewData{Title: "未找到", Site: site})
		return
	}
	originalImg := img
	switch r.Method {
	case http.MethodGet:
		a.render(w, r, http.StatusOK, "admin_image_edit", ViewData{Title: "编辑图片", Site: site, CurrentAdmin: admin, Image: &img, PublicBaseURL: a.publicBaseURL(r, site)})
	case http.MethodPost:
		if err := r.ParseForm(); err != nil || !a.verifyCSRF(r) {
			a.render(w, r, http.StatusBadRequest, "admin_image_edit", ViewData{Title: "编辑图片", Site: site, CurrentAdmin: admin, Image: &img, Error: "提交无效"})
			return
		}
		img.AccessMode = strings.TrimSpace(r.FormValue("access_mode"))
		if img.AccessMode == "" {
			img.AccessMode = "public"
		}
		img.RequireConfirm = readBoolForm(r, "require_confirm")
		img.GeoPolicyMode = strings.TrimSpace(r.FormValue("geo_policy_mode"))
		if img.GeoPolicyMode == "" {
			img.GeoPolicyMode = "none"
		}
		img.GeoCountries = parseCountrySelections(r.Form["geo_countries"], r.FormValue("geo_countries_other"))
		img.HotlinkPolicy = strings.TrimSpace(r.FormValue("hotlink_policy"))
		if img.HotlinkPolicy == "" {
			img.HotlinkPolicy = "allow"
		}
		img.SensitiveMode = strings.TrimSpace(r.FormValue("sensitive_mode"))
		if img.SensitiveMode == "" {
			img.SensitiveMode = "normal"
		}
		img.SensitiveReason = strings.TrimSpace(r.FormValue("sensitive_reason"))
		img.SensitiveNote = strings.TrimSpace(r.FormValue("sensitive_note"))
		if err := a.Store.UpdateImagePolicy(r.Context(), img); err != nil {
			a.audit(r, admin, "image.update", "image", img.ID, "error", err.Error())
			a.render(w, r, http.StatusInternalServerError, "admin_image_edit", ViewData{Title: "编辑图片", Site: site, CurrentAdmin: admin, Image: &img, Error: err.Error()})
			return
		}
		purgeMsg := ""
		if imagePolicyChanged(originalImg, img) {
			if err := a.purgeImageCDN(r.Context(), r, site, img); err != nil {
				purgeMsg = "；CDN 刷新失败：" + err.Error()
			}
		}
		a.audit(r, admin, "image.update", "image", img.ID, "ok", "image policy saved")
		a.render(w, r, http.StatusOK, "admin_image_edit", ViewData{Title: "编辑图片", Site: site, CurrentAdmin: admin, Image: &img, Success: "图片属性已保存" + purgeMsg, PublicBaseURL: a.publicBaseURL(r, site)})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (a *App) handleAdminImageDelete(w http.ResponseWriter, r *http.Request, id string) {
	admin := a.currentAdmin(r)
	if r.Method != http.MethodPost || !a.verifyCSRF(r) {
		http.Redirect(w, r, "/admin/images/"+id, http.StatusSeeOther)
		return
	}
	img, err := a.Store.GetImage(r.Context(), id)
	if err != nil {
		http.Redirect(w, r, "/admin/images", http.StatusSeeOther)
		return
	}
	reason := strings.TrimSpace(r.FormValue("reason"))
	if reason == "" {
		reason = "manual hard delete"
	}
	if err := a.Store.HardDeleteImage(r.Context(), id, reason); err != nil {
		a.audit(r, admin, "image.delete", "image", id, "error", err.Error())
		http.Redirect(w, r, "/admin/images/"+id, http.StatusSeeOther)
		return
	}
	_ = a.Cache.Remove(img)
	a.audit(r, admin, "image.delete", "image", id, "ok", reason)
	http.Redirect(w, r, "/admin/images", http.StatusSeeOther)
}

func (a *App) handleAdminImagePurge(w http.ResponseWriter, r *http.Request, id string) {
	admin := a.currentAdmin(r)
	site, _ := a.Store.GetSiteSettings(r.Context())
	if r.Method != http.MethodPost || !a.verifyCSRF(r) {
		http.Redirect(w, r, "/admin/images/"+id, http.StatusSeeOther)
		return
	}
	img, err := a.Store.GetImage(r.Context(), id)
	if err != nil {
		http.Redirect(w, r, "/admin/images", http.StatusSeeOther)
		return
	}
	if err := a.purgeImageCDN(r.Context(), r, site, img); err != nil {
		a.audit(r, admin, "image.purge", "image", id, "error", err.Error())
		a.render(w, r, http.StatusOK, "admin_image_edit", ViewData{Title: "编辑图片", Site: site, CurrentAdmin: admin, Image: &img, Error: "CDN 即时清理失败：" + err.Error(), PublicBaseURL: a.publicBaseURL(r, site)})
		return
	}
	a.audit(r, admin, "image.purge", "image", id, "ok", "cdn purge ok")
	a.render(w, r, http.StatusOK, "admin_image_edit", ViewData{Title: "编辑图片", Site: site, CurrentAdmin: admin, Image: &img, Success: "已请求清理该图片的 CDN 缓存", PublicBaseURL: a.publicBaseURL(r, site)})
}

func (a *App) handleAdminAccount(w http.ResponseWriter, r *http.Request) {
	admin := a.currentAdmin(r)
	site, _ := a.Store.GetSiteSettings(r.Context())
	switch r.Method {
	case http.MethodGet:
		if a.serveFrontendRoute(w, r) {
			return
		}
		a.render(w, r, http.StatusOK, "admin_account", ViewData{Title: "账号安全", Site: site, CurrentAdmin: admin})
	case http.MethodPost:
		if err := r.ParseForm(); err != nil || !a.verifyCSRF(r) {
			a.render(w, r, http.StatusBadRequest, "admin_account", ViewData{Title: "账号安全", Site: site, CurrentAdmin: admin, Error: "提交无效"})
			return
		}
		current := r.FormValue("current_password")
		newPass := r.FormValue("new_password")
		confirm := r.FormValue("confirm_password")
		dbAdmin, _ := a.Store.GetAdminByID(r.Context(), admin.ID)
		if err := bcrypt.CompareHashAndPassword([]byte(dbAdmin.PasswordHash), []byte(current)); err != nil {
			a.render(w, r, http.StatusBadRequest, "admin_account", ViewData{Title: "账号安全", Site: site, CurrentAdmin: admin, Error: "当前密码不正确"})
			return
		}
		if len(newPass) < 10 {
			a.render(w, r, http.StatusBadRequest, "admin_account", ViewData{Title: "账号安全", Site: site, CurrentAdmin: admin, Error: "新密码至少 10 位"})
			return
		}
		if newPass != confirm {
			a.render(w, r, http.StatusBadRequest, "admin_account", ViewData{Title: "账号安全", Site: site, CurrentAdmin: admin, Error: "两次输入的新密码不一致"})
			return
		}
		hash, _ := bcrypt.GenerateFromPassword([]byte(newPass), bcrypt.DefaultCost)
		if err := a.Store.UpdateAdminPassword(r.Context(), admin.ID, string(hash), false); err != nil {
			a.audit(r, admin, "admin.password", "admin", strconv.FormatInt(admin.ID, 10), "error", err.Error())
			a.render(w, r, http.StatusInternalServerError, "admin_account", ViewData{Title: "账号安全", Site: site, CurrentAdmin: admin, Error: "更新密码失败"})
			return
		}
		a.audit(r, admin, "admin.password", "admin", strconv.FormatInt(admin.ID, 10), "ok", "password changed")
		a.render(w, r, http.StatusOK, "admin_account", ViewData{Title: "账号安全", Site: site, CurrentAdmin: admin, Success: "密码已更新"})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}
