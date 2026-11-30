# MyPicture

MyPicture is a small static upload and preview site backed by an API. Its public frontend is authored as Markdown and reusable EdgePress elements; the API stores image metadata in SQLite and sends uploaded files to the configured TGBots gateway. The US API node keeps a bounded L1 file cache (up to 5 GiB); api.js.gripe serves public media through its Worker L2 cache.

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

## Native C API

The native API rewrite is implemented in `c-backend/` in C17. It uses CivetWeb for HTTP, SQLite's C library for metadata storage, libcurl for the TGBots and Telegram transfers, OpenSSL for image IDs and hashes, and json-c for API/config data. The database is SQLite, whose source is maintained in the [official GitHub mirror](https://github.com/sqlite/sqlite) in C. It is a general-purpose embedded SQL database and fits this single-node metadata workload without requiring a separate database service. WAL allows concurrent readers while writes are serialized. The existing tables remain compatible with the Go service, so the C binary can read the current database without a data conversion.

The C API carries the existing routes, upload limits, image validation, batch metadata, Telegram gateway and Bot API fallback, streamed media responses, HTTP ranges and conditional requests. Its SQLite setup uses WAL, a 16-connection read pool and serialized writes. The HTTP worker pool defaults to 16 threads (configurable from 4 to 64), with 256 KiB thread stacks. The US L1 cache is capped at 5 GiB. It builds an in-memory hash and LRU index once at startup, enforces the byte budget without rescanning the full directory for every insertion, and updates on-disk LRU timestamps at most once per minute for frequently read files. Each response streams from an already-open file handle, so an eviction cannot interrupt a response in progress. Concurrent requests for the same uncached image share one upstream fetch. Upload concurrency and distinct cold-cache fetches are bounded.

Build and run on a Linux host with CMake, a C17 compiler, SQLite3, libcurl, OpenSSL, json-c, pkg-config, and pthreads. CivetWeb's CMake project also requires a C++ compiler during configuration, though MyPicture and the linked CivetWeb server sources are built as C:

~~~sh
cmake -S c-backend -B c-backend/build -DCMAKE_BUILD_TYPE=Release
cmake --build c-backend/build --parallel
python3 c-backend/tests/native_integration.py c-backend/build/mypicture-native
c-backend/build/mypicture-native --config configs/config.json
~~~

The integration check starts an isolated local API and mock TGBots gateway. It verifies existing Go-schema database reads, five 2,000-request metadata rounds at 64 concurrent clients, five 1,000-request L1 hot-cache rounds at 64 clients, a separate 120-request/24-client comparison, regular and chunked uploads, both Telegram paths, shared success and failure results for concurrent cache misses, retry after an upstream failure, startup cache indexing, LRU eviction order, concurrent hot-image reads, and image range/ETag/HEAD behavior. The hot-cache benchmark uses one-byte range responses and asserts that all 5,000 reads increment L1 hits without increasing misses. The origin-only `/healthz` response reports aggregate L1 bytes, entries, hits, misses, and hit rate; the public Worker does not expose this origin route. Linux CI reports throughput and RSS as runner measurements; target-host measurements are separate.

## Go API compatibility baseline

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

## API routes

- GET /healthz — native process and SQLite health check for the local service monitor. The public Worker does not expose this origin-only route.
- GET /api/bootstrap — upload limits and public media base URL.
- POST /upload — multipart upload; repeat the files field for multiple images.
- GET /api/uploads/{batch} — retrieve the successful images in an upload batch.
- GET /api/file/{id}/info — image metadata.
- GET /file/{id} — origin preview and US L1 cache fill.
- GET /media/{id} — public API Worker L2 cache route.

The page accepts up to 10 selected images and sends them as separate sequential requests so each request stays within Cloudflare's 100 MB free/pro request-body limit. The Worker and native C API both cap a multipart request at 90 MiB; each image defaults to 50 MiB. MIME type is checked from file bytes. The C service applies a per-client upload rate limit. Its on-disk image cache never exceeds 5 GiB, evicts least recently used entries, and is seeded by new uploads so an immediate preview does not re-fetch the gateway. Cached files stay valid until LRU eviction because image IDs are immutable; age alone does not trigger another Telegram download.

The public upload API is anonymous and uses no cookies. The Worker streams upload bodies to the US VPC and streams image responses back instead of buffering complete files in its 128 MiB isolate. L2 cache keys vary only by immutable image ID and download disposition; country and referrer do not split cache entries. Keep upload limits and rate controls enabled.

## Deployment

The systemd unit in `deploy/systemd/mypicture.service` starts the native binary at `/opt/mypicture/mypicture-native`. The C API is active on the US server; the previous Go binary remains at `/opt/mypicture/mypicture` for rollback. The static frontend is deployed separately through EdgePress's configured static deployment process. api.js.gripe handles international media delivery and the Worker L2 cache. Do not configure an upload hostname until its name and DNS are provided.

Install the API as the dedicated `mypicture` system user with `deploy/systemd/mypicture.service`. Keep `/etc/mypicture/config.json` readable only by root and the service group, bind the API to `127.0.0.1:8080`, and store SQLite, temporary files, and the 5 GiB L1 cache under `/var/lib/mypicture`. Set `telegram_bot_token` and `telegram_chat_id` in that private config before enabling uploads. `/api/bootstrap` reports whether both values are configured; if they are missing, the browser keeps local image selection and previews available while disabling upload. The production host currently reports uploads available; credentials stay only in its private config.

The scheduled GitHub verification workflow builds and exercises the C API, runs the Go compatibility tests, audits the resolved EdgePress dependency, and rebuilds the static frontend. It does not publish a hostname or deploy server credentials.
