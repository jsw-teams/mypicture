# MyPicture Agent Guide

## Product mode

- Uploads are anonymous. Do not request, collect, infer, or claim a Telegram user ID or real-world identity.
- Images are public at their returned `/img/{id}` URL. Do not upload private or personal images unless the user explicitly asks to publish them.
- Production uploads cannot currently be deleted through a public API. Use local fixtures for routine checks; disclose any authorized production test upload because it will persist.

## Source and build workflow

- The production website source is `web/img.js.gripe/` on the `main` branch of `jsw-teams/web`.
- `frontend/` is the EdgePress frontend mirror used by this repository's CI. Keep its Markdown, block composition, `content/components/*.json`, upload styles, upload script, headers, favicon, and gallery files in sync with the production source when changing the site.
- The page's `.blocks.json` is a short composition of reusable modules. Build modules in EdgePress component files and pass data through component parameters. Do not hand-expand the page into HTML or replace it with a hand-written HTML page.
- Trusted site styles and scripts are declared in `site.config.js`; EdgePress fingerprints them during build. Never hard-code generated asset hashes or version strings into page content.
- The normal site build command is `npx --no-install edgepress build` from the frontend directory.

## Upload contract

- The page is `https://img.js.gripe/`; uploads go to `POST https://api.js.gripe/upload`.
- Send `multipart/form-data` with one or more `files` fields. The endpoint is anonymous and does not require cookies or an authorization header.
- Accepted formats are PNG, JPEG, GIF, and WebP. Each image is limited to 15 MB; one request is limited to 15 MB of image data and 10 files.
- A successful JSON response includes `ok`, `batch_id`, and an `images` array. Each image entry includes its public URL under `/img/{id}`.
- Selected images appear as local thumbnails inside the upload tray. These are temporary object URLs; revoke them when files are removed, cleared, or successfully uploaded.
- Do not use the removed `/api/bootstrap` endpoint. It is not part of the upload contract.
- `GET /api/uploads/{batch_id}` exposes the result for that batch. Treat the batch ID as a private capability; do not publish it in logs or reports.

## Agent operation and verification

- On the page, select files through `[data-mp-files]` or drop them onto `[data-mp-upload-tray]`. Selected image thumbnails are rendered inside the tray.
- Read `[data-mp-message]` for success and failure, `[data-mp-progress]` for transfer progress, and `[data-mp-selection]` for selected files. The page uses native labels, named buttons, list roles, and image alt text.
- Verify the actual HTTP status and JSON response. Do not infer success from a progress animation or button state.
- Interpret common failures from the response: `400` invalid/empty multipart input, `413` request or file too large, `415` unsupported image bytes, `429` rate limit, `502` Telegram transfer failure, and `503` unavailable or busy service.
- Do not repeat a failed production upload blindly. Inspect the response and correct the cause first.
