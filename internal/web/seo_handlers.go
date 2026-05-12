package web

import (
	"fmt"
	"net/http"
	"strings"
)

func (a *App) handleRobots(w http.ResponseWriter, r *http.Request) {
	base := "https://files.js.gripe"
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintf(w, "User-agent: *\nAllow: /\nDisallow: /admin/\nDisallow: /api/\nDisallow: /setup\n\nSitemap: %s/sitemap.xml\n", base)
}

func (a *App) handleLLMSTxt(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprint(w, `# files.js.gripe

File upload and delivery service for JS.Gripe.

## Public pages

- https://files.js.gripe/
- https://files.js.gripe/upload
- https://files.js.gripe/login

## Markdown

- https://files.js.gripe/md/index.md

## Policy

- Public file pages may be indexed when their file policy allows public access.
- Admin, setup and API endpoints are not public content pages.
`)
}

func (a *App) handleLLMSFullTxt(w http.ResponseWriter, r *http.Request) {
	a.handleLLMSTxt(w, r)
}

func (a *App) handleMarkdownMirror(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	path := strings.TrimSuffix(r.URL.Path, "/")
	switch path {
	case "/md", "/md/index.md", "/md/zh-CN/index.md":
		fmt.Fprint(w, "# files.js.gripe\n\nJS.Gripe 文件上传与交付服务。支持统一账户登录后管理自己的上传文件。\n\n- 上传：https://files.js.gripe/\n- 登录：https://files.js.gripe/login\n- 我的文件：https://files.js.gripe/my/files\n")
	case "/md/en/index.md":
		fmt.Fprint(w, "# files.js.gripe\n\nFile upload and delivery service for JS.Gripe. Users can sign in with the unified account system to manage their own uploaded files.\n\n- Upload: https://files.js.gripe/\n- Login: https://files.js.gripe/login\n- My files: https://files.js.gripe/my/files\n")
	default:
		http.NotFound(w, r)
	}
}

func (a *App) handleCrawlerProbe404(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	http.NotFound(w, r)
}
