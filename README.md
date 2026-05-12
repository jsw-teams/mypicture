# mypicture V11

## Astro frontend refactor

Public upload, batch result, and image confirmation screens now live in `frontend/` as an Astro static app. The Go service remains the API/runtime owner for uploads, Telegram storage, file delivery, setup, admin, sessions, and policy checks.

The Astro app uses `/opt/jsgripe-pic` artwork copied into:

- `frontend/public/brand/jsgripe-avatar.png`
- `frontend/public/brand/favicon.png`

Build the frontend before building or restarting the Go service:

```bash
cd /opt/mypicture/frontend
npm install
HOME=/tmp npm run build
```

The Go app serves `frontend/dist` automatically when it exists. Override the path with `frontend_dist_dir` in the JSON config if deployment uses a different directory.

Frontend-facing API routes:

- `GET /api/bootstrap`
- `GET /api/account/me`
- `GET /api/uploads/{batch_id}`
- `GET /api/file/{id}/info`
- `POST /api/file/{id}/consent`

Legacy server-rendered templates are still retained as a fallback, and the admin/setup pages continue to use the Go backend directly.

本版本新增：
- 仪表盘最近图片与最近审计日志固定显示 5 条
- 图片管理默认每页 5 条，支持上一页 / 下一页
- 地区与 MIME 选择器改为紧凑下拉面板，采用更接近 Cloudflare 的多选样式
- 增加 uninstall_v9.sh

V9 notes: preview requests now fall back to a friendly placeholder when the upstream gateway cannot return the file immediately; footer stays hidden when footer HTML is empty; region selection uses a dropdown checklist with search and custom code input.

# mypicture v6 (layout + region picker rebuild)

`mypicture` keeps the site, setup flow, admin panel, image policies, sessions, database, 451 logic, sensitive-image confirmation, and rendering locally.

The only external backend dependency is the deployed TGBots service:

- `https://gateway.js.gripe/api/v1/tgbots`

This service is called by the Go backend for:

- channel test
- file upload to Telegram
- file fetch / origin retrieval

## Highlights

- light theme by default, auto-switches when the browser prefers dark mode
- no manual language switch; auto-detects English vs Simplified Chinese from `Accept-Language`
- Bootstrap 5 + Bootstrap Icons via CDN
- admin login only at `/admin/login`
- sticky footer layout fixed with `min-height: 100vh`
- per-image 451 region policy
- per-image sensitive confirmation flow
- site title keeps only the site name
- CSS output kept compressed in a single line

## Routes

Public:

- `/`
- `/upload`
- `/uploads/{batch_id}`
- `/file/{id}`
- `/file/{id}/confirm`
- `/setup`
- `/healthz`

Admin:

- `/admin/login`
- `/admin`
- `/admin/settings/site`
- `/admin/settings/captcha`
- `/admin/settings/telegram`
- `/admin/images`
- `/admin/account`

## Config

See `configs/config.example.json`.

Important field:

- `tgbots_base_url`: base URL of the deployed TGBots backend, for example `https://gateway.js.gripe/api/v1/tgbots`
- `account.enabled`: enable account-center integration for personal image ownership
- `account.base_url`: account API base URL, for example `https://gateway.js.gripe/api/v1/myaccount`

The runtime also stores Telegram channel credentials inside the SQLite database from the admin panel.

## Account center integration

`mypicture` now includes an account-center client and a probe endpoint:

```bash
curl https://pic.js.gripe/api/account/me \
  -H "Authorization: Bearer <account-token>"
```

The returned `resource_owner_id` is the account-center `user.id`. Future personal image management should store that value as the owner of images, albums, tags, and upload batches.

The full vNext rebuild plan is documented in `docs/ACCOUNT_REBUILD_PLAN.md`.

## Build

Go 1.19 is supported.

```bash
cd /opt/mypicture
go mod download
CGO_ENABLED=1 go build -buildvcs=false -trimpath -ldflags="-s -w" -o /opt/mypicture/bin/mypicture ./cmd/mypicture
```

## Clean rebuild deployment

This version is intended for destructive rebuilds instead of in-place compatibility upgrades.

```bash
systemctl stop mypicture || true
systemctl disable mypicture || true
rm -f /var/lib/mypicture/mypicture.db
rm -rf /var/lib/mypicture/cache
rm -rf /var/lib/mypicture/tmp
mkdir -p /var/lib/mypicture/cache /var/lib/mypicture/tmp /etc/mypicture
```

## systemd

Use `deploy/systemd/mypicture.service`.

## Nginx / OpenResty

Use `deploy/nginx/mypicture.conf` and proxy to `127.0.0.1:8080`.

## Notes on the TGBots adapter

The client in `internal/services/telegram.go` first tries custom endpoints such as:

- `POST {base}/test`
- `POST {base}/upload`
- `GET {base}/fetch?...`

If those are unavailable, it falls back to Telegram-compatible gateway paths like `.../bot<TOKEN>/getMe` and `.../bot<TOKEN>/sendDocument`.

That makes the adapter easier to fit to an already deployed local TGBots service.


## V7 notes

- Setup and admin sign-in cards are widened and centered to match the main upload card style more closely.
- Region selection in site settings and image attributes now uses checkbox groups instead of Ctrl / Command multi-select.
- Non-essential helper descriptions such as the auto-generated public URL note are removed from the UI.
- Public URLs are still generated dynamically from the current request host and forwarded protocol.
- Cloudflare WAF guidance for `POST /setup` remains at `deploy/cloudflare/waf-setup-exception.md`.


## Remove old V6 environment

```bash
bash /opt/mypicture/scripts/uninstall_v6.sh
```

## Notes

- Empty site settings now fall back to built-in defaults on the public frontend.
- Region selection uses a dropdown panel with checkboxes and an extra input for custom region codes.
- Telegram channel test now returns a friendly message when Cloudflare challenges gateway requests.

## Account center vNext

The account center was rebuilt in May 2026 with a separate `/login` login page, `/dashboard` account console, and role-based capabilities (`system_admin`, `operator`, `auditor`, `member`). The mypicture vNext plan should use account-center `user.id` as the only owner key for images, albums, tags, and upload batches.

If account-center data is deleted during redeploy, mypicture must not treat old local `admins`, anonymous batch URLs, or email addresses as identity owners. New uploads should resolve the account token first, then write `owner_user_id`; old assets should move into an unassigned pool for `system_admin` review. The detailed rebuild plan is in `docs/ACCOUNT_REBUILD_PLAN.md`.


V14 fixes Telegram file_path normalization and returns 502 instead of 200 when upstream image retrieval fails.


## V16 gateway fetch local-path fix

This release assumes the runtime chain is: mypicture -> gateway.js.gripe -> local telegram-bot-api.

When telegram-bot-api is running in local mode, `getFile` may return an **absolute local filesystem path** such as `/var/lib/telegram-bot-api/.../documents/file_3.jpg`. The app now expects `gateway.js.gripe` to expose a stable `GET /api/v1/tgbots/fetch?bot_token=...&file_id=...` endpoint that converts that result into a binary file response.

Deploy the included OpenResty assets:

- copy `deploy/openresty/tgbots_fetch.lua` to `/etc/openresty/lua/tgbots_fetch.lua`
- merge `deploy/openresty/gateway_tgbots_fetch.conf` into the `gateway.js.gripe` server block
- reload OpenResty


## Cloudflare CDN cache purge

This version adds an admin page at `/admin/settings/cdn` for:

- setting `Cloudflare-CDN-Cache-Control: s-maxage=300` style CDN cache TTL for public files;
- configuring Cloudflare Zone ID, Host and API Token;
- testing purge API access before enabling instant single-image purge;
- manually purging a single image from its image edit page.

The purge enhancement remains disabled until the API test succeeds.
