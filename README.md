# MyPicture

MyPicture is a small static upload and preview site backed by an API. Its public frontend is authored as Markdown and reusable EdgePress elements; the API stores image metadata in SQLite and sends uploaded files through the configured TGBots gateway with an official Telegram Bot API fallback. The US API node keeps a bounded L1 file cache (up to 5 GiB); api.js.gripe serves public media through its Worker L2 cache.

The frontend has no administrator panel or account system. It supports selecting, dragging, uploading, previewing uploaded images, and copying their links. Selected files are not rendered in a separate local preview panel.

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

The output is frontend/dist/. The assigned public frontend hostname is https://img.js.gripe; publish the static output through its configured host, with DNS remaining operator-managed. The browser sends anonymous upload and bootstrap requests to https://api.js.gripe; no API credentials are placed in the static site. After upload, previews use the returned public media URL through the API Worker and US VPC.

## Native C API

The API is implemented in `c-backend/` in C17. It uses CivetWeb for HTTP, SQLite's C library for metadata storage, libcurl for the TGBots and Telegram transfers, OpenSSL for image IDs and hashes, and json-c for API/config data. The database is SQLite, whose source is maintained in the [official GitHub mirror](https://github.com/sqlite/sqlite) in C. It is a general-purpose embedded SQL database and fits this single-node metadata workload without requiring a separate database service. WAL allows concurrent readers while writes are serialized. The C service reads the existing production SQLite tables without a data conversion.

The C API carries the existing routes, upload limits, image validation, batch metadata, Telegram gateway and official Bot API fallback, streamed media responses, HTTP ranges and conditional requests. When the custom TGBots gateway returns Cloudflare CNAME error 1014, uploads fall back to `https://api.telegram.org` directly from the US VPS. Its SQLite setup uses WAL, a 16-connection read pool and serialized writes. The HTTP worker pool defaults to 16 threads (configurable from 4 to 64), with 256 KiB thread stacks. The US L1 cache is capped at 5 GiB. It builds an in-memory hash and LRU index once at startup, enforces the byte budget without rescanning the full directory for every insertion, and updates on-disk LRU timestamps at most once per minute for frequently read files. Each response streams from an already-open file handle, so an eviction cannot interrupt a response in progress. Concurrent requests for the same uncached image share one upstream fetch. Upload concurrency and distinct cold-cache fetches are bounded.

Build and run on a Linux host with CMake, a C17 compiler, SQLite3, libcurl, OpenSSL, json-c, pkg-config, and pthreads. CivetWeb's CMake project also requires a C++ compiler during configuration, though MyPicture and the linked CivetWeb server sources are built as C:

~~~sh
cmake -S c-backend -B c-backend/build -DCMAKE_BUILD_TYPE=Release
cmake --build c-backend/build --parallel
python3 c-backend/tests/native_integration.py c-backend/build/mypicture-native
c-backend/build/mypicture-native --config configs/config.json
~~~

The integration check starts an isolated local C API and mock TGBots gateway. It verifies the SQLite metadata schema, five 2,000-request metadata rounds at 64 concurrent clients, five 1,000-request L1 hot-cache rounds at 64 clients, a separate 120-request/24-client comparison, regular and chunked uploads, both Telegram paths, shared success and failure results for concurrent cache misses, retry after an upstream failure, startup cache indexing, LRU eviction order, concurrent hot-image reads, and image range/ETag/HEAD behavior. The hot-cache benchmark uses one-byte range responses and asserts that all 5,000 reads increment L1 hits without increasing misses. The origin-only `/healthz` response reports aggregate L1 bytes, entries, hits, misses, and hit rate; the public Worker does not expose this origin route. Linux CI reports throughput and RSS as runner measurements; target-host measurements are separate.

## API routes

- GET /healthz — native process and SQLite health check for the local service monitor. The public Worker does not expose this origin-only route.
- GET /api/bootstrap — upload limits and public media base URL.
- POST /upload — multipart upload; repeat the files field for multiple images.
- GET /api/uploads/{batch} — retrieve the successful images in an upload batch.
- GET /api/file/{id}/info — image metadata.
- GET /file/{id} — origin preview and US L1 cache fill.
- GET /media/{id} — public API Worker L2 cache route.

The page accepts up to 10 selected images and sends them as separate sequential requests. Telegram's cloud Bot API can upload documents up to 50 MB but can download files only up to 20 MB, so MyPicture caps each image at 20,000,000 bytes to keep uploads retrievable after cache eviction. The Worker, VPS gateway, and native C API cap each multipart request at 21,048,576 bytes: the 20,000,000-byte image limit plus 1 MiB for multipart overhead. MIME type is checked from file bytes. The C service applies a per-client upload rate limit. Its on-disk image cache never exceeds 5 GiB, evicts least recently used entries, and is seeded by new uploads so an immediate preview does not re-fetch the gateway. Cached files stay valid until LRU eviction because image IDs are immutable; age alone does not trigger another Telegram download.

The public upload API is anonymous and uses no cookies. The Worker streams upload bodies to the US VPC and streams image responses back instead of buffering complete files in its 128 MiB isolate. L2 cache keys vary only by immutable image ID and download disposition; country and referrer do not split cache entries. Keep upload limits and rate controls enabled.

## Deployment

The systemd unit in `deploy/systemd/mypicture.service` starts the native C binary at `/opt/mypicture/mypicture-native`; the active US API is C17. The static frontend is deployed separately through EdgePress's configured static deployment process at `img.js.gripe`. api.js.gripe handles international media delivery and the Worker L2 cache. DNS remains operator-managed.

Install the API as the dedicated `mypicture` system user with `deploy/systemd/mypicture.service`. Keep `/etc/mypicture/config.json` readable only by root and the service group, bind the API to `127.0.0.1:8080`, and store SQLite, temporary files, and the 5 GiB L1 cache under `/var/lib/mypicture`. Set `telegram_bot_token` and `telegram_chat_id` in that private config before enabling uploads. `/api/bootstrap` reports whether both values are present; it does not validate the token or confirm that the bot can access the target chat. Add the bot to the configured group or channel with permission to send documents, then verify the target with Telegram's `getChat` and `getChatMember` methods. If either value is missing, the browser keeps file selection available but disables upload; previews are shown only after successful upload. Credentials stay only in the private config.

The upload API reports sanitized guidance when Telegram says the destination chat cannot be found or the bot lacks permission. It never returns the Bot API token or chat identifier. The scheduled GitHub verification workflow builds and exercises the C API, audits the resolved EdgePress dependency, and rebuilds the static frontend. It does not publish a hostname or deploy server credentials.
