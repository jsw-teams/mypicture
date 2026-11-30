# MyPicture

MyPicture is a small static upload and preview site backed by a Go API. Its public frontend is authored as Markdown and reusable EdgePress elements; the API stores image metadata in SQLite and sends uploaded files to the configured TGBots gateway. The US API node keeps a bounded L1 file cache (up to 5 GiB); api.js.gripe serves public media through its Worker L2 cache.

The frontend has no administrator panel or account system. It supports selecting, dragging, uploading, locally previewing, and copying links for images.

## Local frontend

The static site source is in frontend/. It uses EdgePress's default theme and stores the upload UI as Markdown plus a .blocks.json sidecar. No consent banner is needed because this page has no optional tracking services or cookies.

~~~
cd frontend
npm install
edgepress s
~~~

Open the local Studio preview shown by EdgePress. Build the static site with:

~~~
edgepress build
~~~

The output is frontend/dist/. Deploy it to the future upload hostname after that hostname is assigned. The browser sends anonymous upload and bootstrap requests to https://api.js.gripe; no API credentials are placed in the static site. Selected images stay in local object URLs until the user starts an upload.

## Go API

Requirements: Go 1.19 or newer and CGO enabled for SQLite.

~~~
go mod download
go test ./...
go build -trimpath -o bin/mypicture ./cmd/mypicture
~~~

Copy configs/config.example.json to configs/config.json and set the Telegram credentials in the private server environment. Supported overrides are:

- MYPIC_TGBOTS_BASE_URL
- MYPIC_TELEGRAM_BOT_TOKEN
- MYPIC_TELEGRAM_CHAT_ID
- MYPIC_MEDIA_BASE_URL

Never commit bot credentials.

## Public API routes

- GET /healthz — storage and process health.
- GET /api/bootstrap — upload limits and public media base URL.
- POST /upload — multipart upload; repeat the files field for multiple images.
- GET /api/uploads/{batch} — retrieve the successful images in an upload batch.
- GET /api/file/{id}/info — image metadata.
- GET /file/{id} — origin preview and US L1 cache fill.
- GET /media/{id} — public API Worker L2 cache route.

The page accepts up to 10 selected images and sends them as separate sequential requests so each request stays within Cloudflare's 100 MB free/pro request-body limit. The Worker and Go API both cap a multipart request at 90 MiB; each image defaults to 50 MiB. MIME type is checked from file bytes. The Go service applies a per-client upload rate limit. Its on-disk image cache never exceeds 5 GiB, evicts least recently used entries, and is seeded by new uploads so an immediate preview does not re-fetch the gateway. Cached files stay valid until LRU eviction because image IDs are immutable; age alone does not trigger another Telegram download.

The public upload API is anonymous and uses no cookies. The Worker streams upload bodies to the US VPC and streams image responses back instead of buffering complete files in its 128 MiB isolate. L2 cache keys vary only by immutable image ID and download disposition; country and referrer do not split cache entries. Keep upload limits and rate controls enabled.

## Deployment

Run the Go API on the US server only. The static frontend is deployed separately through EdgePress's configured static deployment process. api.js.gripe handles international media delivery and the Worker L2 cache. Do not configure an upload hostname until its name and DNS are provided.
