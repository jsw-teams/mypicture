#!/usr/bin/env python3
import concurrent.futures
import http.client
import json
import os
import socket
import sqlite3
import statistics
import struct
import subprocess
import sys
import tempfile
import threading
import time
import urllib.error
import urllib.parse
import urllib.request
import zlib
from email import policy
from email.parser import BytesParser
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path


def png_chunk(kind, data):
    return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data) & 0xFFFFFFFF)


def small_png():
    header = struct.pack(">IIBBBBB", 2, 1, 8, 6, 0, 0, 0)
    pixels = b"\x00\xff\x00\x00\xff\x00\x00\xff\xff"
    return b"\x89PNG\r\n\x1a\n" + png_chunk(b"IHDR", header) + png_chunk(b"IDAT", zlib.compress(pixels)) + png_chunk(b"IEND", b"")


def padded_png():
    image = small_png()
    metadata = png_chunk(b"tEXt", b"Comment\x00" + (b"stream-test-" * 12000))
    return image[:-12] + metadata + image[-12:]


def image_at_size(size, value):
    image = small_png()
    if size < len(image):
        raise ValueError("requested image size is smaller than the PNG fixture")
    return image + bytes([value]) * (size - len(image))


class GatewayHandler(BaseHTTPRequestHandler):
    def do_POST(self):
        self.server.requests.append(("POST", self.path))
        if self.path == "/gateway/upload" and self.server.cloudflare_1014:
            payload = b"error code: 1014"
            self.send_response(403)
            self.send_header("Content-Type", "text/plain")
            self.send_header("Content-Length", str(len(payload)))
            self.end_headers()
            self.wfile.write(payload)
            return
        if self.path == "/bottest-bot-token/sendDocument" and self.server.telegram_chat_not_found:
            payload = json.dumps({
                "ok": False,
                "error_code": 400,
                "description": "Bad Request: chat not found",
            }).encode()
            self.send_response(400)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(payload)))
            self.end_headers()
            self.wfile.write(payload)
            return
        if self.path == "/bottest-bot-token/getFile":
            length = int(self.headers.get("Content-Length", "0"))
            post_body = self.rfile.read(length).decode("ascii")
            self.server.post_bodies.append((self.path, post_body))
            fields = urllib.parse.parse_qs(post_body)
            if fields.get("file_id") != ["telegram-file-id"]:
                self.send_error(404, "unknown file")
                return
            payload = {"ok": True, "result": {"file_id": "telegram-file-id", "file_path": "documents/fallback.png"}}
            encoded = json.dumps(payload).encode()
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(encoded)))
            self.end_headers()
            self.wfile.write(encoded)
            return
        if self.path not in ("/gateway/upload", "/bottest-bot-token/sendDocument"):
            self.send_error(404)
            return
        if self.path == "/gateway/upload" and self.server.fallback_mode:
            self.send_error(404, "custom route disabled")
            return
        length = int(self.headers.get("Content-Length", "0"))
        body = self.rfile.read(length)
        content_type = self.headers.get("Content-Type", "")
        envelope = BytesParser(policy=policy.default).parsebytes(
            (f"Content-Type: {content_type}\r\nMIME-Version: 1.0\r\n\r\n").encode() + body
        )
        fields = {}
        uploaded = None
        filename = ""
        for part in envelope.iter_parts():
            name = part.get_param("name", header="content-disposition")
            if part.get_filename() is not None:
                filename = part.get_filename()
                uploaded = part.get_payload(decode=True)
            else:
                fields[name] = part.get_payload(decode=True).decode("utf-8")
        custom_upload = self.path == "/gateway/upload"
        token_valid = fields.get("bot_token") == "test-bot-token" if custom_upload else self.path.startswith("/bottest-bot-token/")
        if not token_valid or fields.get("chat_id") != "test-chat-id" or uploaded is None:
            self.send_error(400, "missing gateway fields")
            return
        file_id = "gateway-file-id" if custom_upload else "telegram-file-id"
        self.server.files[file_id] = uploaded
        self.server.filename = filename
        if custom_upload:
            payload = {
                "ok": True,
                "file_id": file_id,
                "file_unique_id": "gateway-unique-id",
                "message_id": 71,
                "file_name": filename,
                "mime_type": "image/png",
                "size": len(uploaded),
            }
        else:
            payload = {
                "ok": True,
                "result": {
                    "message_id": 72,
                    "document": {
                        "file_id": file_id,
                        "file_unique_id": "telegram-unique-id",
                        "file_name": filename,
                        "mime_type": "image/png",
                        "file_size": len(uploaded),
                    },
                },
            }
        encoded = json.dumps(payload).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(encoded)))
        self.end_headers()
        self.wfile.write(encoded)

    def do_GET(self):
        self.server.requests.append(("GET", self.path))
        parsed = urllib.parse.urlsplit(self.path)
        if parsed.path.startswith("/file/bottest-bot-token/documents/"):
            data = self.server.files.get("telegram-file-id")
            if data is None:
                self.send_error(404, "unknown file")
                return
            self.send_response(200)
            self.send_header("Content-Type", "image/png")
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)
            return
        if parsed.path != "/gateway/fetch":
            self.send_error(404)
            return
        self.server.fetch_attempts += 1
        if self.server.fallback_mode:
            self.send_error(404, "custom route disabled")
            return
        query = urllib.parse.parse_qs(parsed.query)
        file_id = query.get("file_id", [""])[0]
        if file_id not in self.server.files:
            self.send_error(404, "unknown file")
            return
        self.server.fetch_count += 1
        self.server.fetches[file_id] = self.server.fetches.get(file_id, 0) + 1
        if self.server.slow_fetch:
            time.sleep(0.15)
        if self.server.fail_fetch:
            self.send_error(503, "temporary upstream failure")
            return
        data = self.server.files[file_id]
        self.send_response(200)
        self.send_header("Content-Type", "image/png")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def log_message(self, fmt, *args):
        return


def free_port():
    with socket.socket() as server_socket:
        server_socket.bind(("127.0.0.1", 0))
        return server_socket.getsockname()[1]


def process_rss_kib(pid):
    status_file = Path("/proc") / str(pid) / "status"
    try:
        for line in status_file.read_text(encoding="ascii").splitlines():
            if line.startswith("VmRSS:"):
                return int(line.split()[1])
    except OSError:
        pass
    return None


def sample_peak_rss_kib(pid, stop_event, peak):
    while True:
        current = process_rss_kib(pid)
        if current is not None and (peak["rss_kib"] is None or current > peak["rss_kib"]):
            peak["rss_kib"] = current
        if stop_event.wait(0.01):
            return


def request(base, path, method="GET", data=None, headers=None):
    req = urllib.request.Request(base + path, data=data, headers=headers or {}, method=method)
    try:
        response = urllib.request.urlopen(req, timeout=15)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        return response.status, response.headers, response.read()


def request_chunked(base, path, data, content_type):
    parsed = urllib.parse.urlsplit(base)
    connection = http.client.HTTPConnection(parsed.hostname, parsed.port, timeout=15)
    connection.putrequest("POST", path)
    connection.putheader("Transfer-Encoding", "chunked")
    connection.putheader("Content-Type", content_type)
    connection.endheaders()
    for offset in range(0, len(data), 4096):
        chunk = data[offset : offset + 4096]
        connection.send(f"{len(chunk):X}\r\n".encode("ascii") + chunk + b"\r\n")
    connection.send(b"0\r\n\r\n")
    response = connection.getresponse()
    result = response.status, response.headers, response.read()
    connection.close()
    return result


def multipart_file(data, filename="sample.png", *, extended_filename=False):
    boundary = "mypicture-integration-boundary"
    disposition = (
        f"Content-Disposition: form-data; name=\"files\"; filename*=UTF-8''"
        + urllib.parse.quote(filename.encode("utf-8"))
        if extended_filename
        else f'Content-Disposition: form-data; name="files"; filename="{filename}"'
    )
    body = (
        f"--{boundary}\r\n"
        f"{disposition}\r\n"
        "Content-Type: image/png\r\n\r\n"
    ).encode() + data + f"\r\n--{boundary}--\r\n".encode()
    return body, f"multipart/form-data; boundary={boundary}"


def main():
    executable = str(Path(sys.argv[1]).resolve())
    with tempfile.TemporaryDirectory(prefix="mypicture-native-") as directory:
        root = Path(directory)
        gateway = ThreadingHTTPServer(("127.0.0.1", 0), GatewayHandler)
        image_bytes = padded_png()
        gateway.files = {"legacy-file-id": image_bytes}
        gateway.fetch_count = 0
        gateway.fetch_attempts = 0
        gateway.fetches = {}
        gateway.requests = []
        gateway.post_bodies = []
        gateway.slow_fetch = False
        gateway.fail_fetch = False
        gateway.fallback_mode = False
        gateway.cloudflare_1014 = False
        gateway.telegram_chat_not_found = False
        gateway_thread = threading.Thread(target=gateway.serve_forever, daemon=True)
        gateway_thread.start()

        api_port = free_port()
        database_path = root / "mypicture.sqlite"
        legacy_batch_id = "legacybatch00000000000"
        database = sqlite3.connect(database_path)
        try:
            database.executescript(
                """
                CREATE TABLE upload_batches (
                  id TEXT PRIMARY KEY, source_ip TEXT NOT NULL DEFAULT '',
                  user_agent TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL
                );
                CREATE TABLE images (
                  id TEXT PRIMARY KEY, batch_id TEXT NOT NULL DEFAULT '', original_filename TEXT NOT NULL,
                  mime_type TEXT NOT NULL, size_bytes INTEGER NOT NULL, sha256 TEXT NOT NULL,
                  width INTEGER NOT NULL DEFAULT 0, height INTEGER NOT NULL DEFAULT 0,
                  telegram_chat_id TEXT NOT NULL, telegram_message_id INTEGER NOT NULL,
                  telegram_file_id TEXT NOT NULL, telegram_unique_id TEXT NOT NULL,
                  access_mode TEXT NOT NULL DEFAULT 'public', geo_policy_mode TEXT NOT NULL DEFAULT 'none',
                  geo_countries TEXT NOT NULL DEFAULT '', hotlink_policy TEXT NOT NULL DEFAULT 'allow',
                  require_confirm INTEGER NOT NULL DEFAULT 0, sensitive_mode TEXT NOT NULL DEFAULT 'normal',
                  sensitive_reason TEXT NOT NULL DEFAULT '', sensitive_note TEXT NOT NULL DEFAULT '',
                  deleted_at TEXT, delete_reason TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL,
                  updated_at TEXT NOT NULL, FOREIGN KEY(batch_id) REFERENCES upload_batches(id)
                );
                CREATE INDEX idx_images_batch_id ON images(batch_id);
                CREATE INDEX idx_images_sha256 ON images(sha256);
                CREATE INDEX idx_images_created_at ON images(created_at);
                """
            )
            database.execute(
                "INSERT INTO upload_batches(id,source_ip,user_agent,created_at) VALUES(?,?,?,?)",
                (legacy_batch_id, "192.0.2.50", "legacy-test", "2026-11-29T12:00:00Z"),
            )
            database.execute(
                "INSERT INTO images(id,batch_id,original_filename,mime_type,size_bytes,sha256,width,height,"
                "telegram_chat_id,telegram_message_id,telegram_file_id,telegram_unique_id,created_at,updated_at) "
                "VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
                (
                    "aaaaaaaaaaaaaaaa", legacy_batch_id, "legacy.png", "image/png", len(image_bytes),
                    "a" * 64, 2, 1, "test-chat-id", 70, "legacy-file-id", "legacy-unique-id",
                    "2026-11-29T12:00:00Z", "2026-11-29T12:00:00Z",
                ),
            )
            database.commit()
        finally:
            database.close()
        config = {
            "bind_addr": f"127.0.0.1:{api_port}",
            "database_dsn": str(database_path),
            "temp_dir": str(root / "tmp"),
            "cache_dir": str(root / "cache"),
            "cache_max_bytes": 2097152,
            "tgbots_base_url": f"http://127.0.0.1:{gateway.server_port}/gateway",
            "telegram_api_base_url": f"http://127.0.0.1:{gateway.server_port}",
            "media_base_url": "https://api.js.gripe/img",
            "telegram_bot_token": "test-bot-token",
            "telegram_chat_id": "test-chat-id",
            "upload_max_bytes": 1048576,
            "upload_rate_limit_per_min": 200,
            "allowed_mimes": "image/png",
            "worker_threads": 64,
        }
        config_path = root / "config.json"
        config_path.write_text(json.dumps(config), encoding="utf-8")
        process = subprocess.Popen([executable, "--config", str(config_path)], stdout=subprocess.DEVNULL, stderr=subprocess.PIPE)
        base = f"http://127.0.0.1:{api_port}"
        rss_sampler_stop = None
        rss_sampler = None
        peak_rss = {"rss_kib": None}
        try:
            for _ in range(100):
                if process.poll() is not None:
                    raise RuntimeError(f"native service exited: {process.stderr.read().decode(errors='replace')}")
                try:
                    status, _, _ = request(base, "/healthz")
                    if status == 200:
                        break
                except (OSError, urllib.error.URLError):
                    time.sleep(0.1)
            else:
                raise RuntimeError("native service did not become ready")

            peak_rss["rss_kib"] = process_rss_kib(process.pid)
            rss_sampler_stop = threading.Event()
            rss_sampler = threading.Thread(
                target=sample_peak_rss_kib,
                args=(process.pid, rss_sampler_stop, peak_rss),
                daemon=True,
            )
            rss_sampler.start()

            status, headers, body = request(base, "/healthz")
            health = json.loads(body)
            assert status == 200 and health["ok"] is True
            assert headers.get("X-Content-Type-Options") == "nosniff"
            status, _, _ = request(base, "/api/bootstrap")
            assert status == 404
            status, _, body = request(base, f"/api/uploads/{legacy_batch_id}")
            assert status == 200 and json.loads(body)["images"][0]["id"] == "aaaaaaaaaaaaaaaa"
            status, _, body = request(base, "/api/file/aaaaaaaaaaaaaaaa/info")
            assert status == 200 and json.loads(body)["name"] == "legacy.png"
            status, _, _ = request(base, "/api/file/bbbbbbbbbbbbbbbb/info")
            assert status == 404, "a missing image should return a not-found response"
            status, _, body = request(base, "/api/file/aaaaaaaaaaaaaaaa/info")
            assert status == 200 and json.loads(body)["id"] == "aaaaaaaaaaaaaaaa"
            try:
                status, _, body = request(base, "/file/aaaaaaaaaaaaaaaa")
            except Exception as error:
                exit_code = process.poll()
                if exit_code is None:
                    process.terminate()
                    try:
                        process.wait(timeout=5)
                    except subprocess.TimeoutExpired:
                        process.kill()
                        process.wait(timeout=5)
                    exit_code = process.returncode
                server_log = process.stderr.read().decode(errors="replace") if process.stderr is not None else ""
                raise RuntimeError(
                    f"legacy image request disconnected; process_exit={exit_code}; server_log={server_log[-6000:]}"
                ) from error
            assert status == 200 and body == image_bytes
            assert gateway.fetches.get("legacy-file-id") == 1, "C should read and serve records from the existing SQLite schema"
            with concurrent.futures.ThreadPoolExecutor(max_workers=24) as executor:
                health_results = list(executor.map(lambda _: request(base, "/healthz"), range(120)))
            assert all(result[0] == 200 and json.loads(result[2])["ok"] for result in health_results)
            metadata_round_rates = []
            metadata_round_elapsed_ms = []
            with concurrent.futures.ThreadPoolExecutor(max_workers=24) as executor:
                for _ in range(5):
                    metadata_started = time.perf_counter()
                    metadata_results = list(
                        executor.map(lambda _: request(base, "/api/file/aaaaaaaaaaaaaaaa/info"), range(120))
                    )
                    metadata_elapsed = time.perf_counter() - metadata_started
                    assert all(
                        result[0] == 200 and json.loads(result[2])["id"] == "aaaaaaaaaaaaaaaa"
                        for result in metadata_results
                    )
                    metadata_round_rates.append(len(metadata_results) / metadata_elapsed)
                    metadata_round_elapsed_ms.append(metadata_elapsed * 1000)
            metadata_requests_per_second = statistics.median(metadata_round_rates)

            high_concurrency_metadata_rates = []
            high_concurrency_metadata_elapsed_ms = []
            with concurrent.futures.ThreadPoolExecutor(max_workers=64) as executor:
                for _ in range(5):
                    high_concurrency_started = time.perf_counter()
                    high_concurrency_results = list(
                        executor.map(lambda _: request(base, "/api/file/aaaaaaaaaaaaaaaa/info"), range(2000))
                    )
                    high_concurrency_elapsed = time.perf_counter() - high_concurrency_started
                    assert all(
                        result[0] == 200 and json.loads(result[2])["id"] == "aaaaaaaaaaaaaaaa"
                        for result in high_concurrency_results
                    )
                    high_concurrency_metadata_rates.append(len(high_concurrency_results) / high_concurrency_elapsed)
                    high_concurrency_metadata_elapsed_ms.append(high_concurrency_elapsed * 1000)
            high_concurrency_metadata_rps_median = statistics.median(high_concurrency_metadata_rates)

            form, content_type = multipart_file(image_bytes)
            status, _, body = request(base, "/upload", "POST", form, {"Content-Type": content_type})
            assert status == 200, body.decode(errors="replace")
            uploaded = json.loads(body)
            assert uploaded["ok"] and uploaded["count"] == 1 and len(uploaded["images"]) == 1
            image = uploaded["images"][0]
            assert image["name"] == "sample.png" and image["mime_type"] == "image/png"
            assert image["width"] == 2 and image["height"] == 1
            assert image["url"] == f"https://api.js.gripe/img/{image['id']}"
            image_id = image["id"]

            unicode_form, unicode_content_type = multipart_file(image_bytes, "屏幕截图 2026-12-01 082915.png")
            status, _, body = request(
                base, "/upload", "POST", unicode_form, {"Content-Type": unicode_content_type}
            )
            assert status == 200, body.decode(errors="replace")
            unicode_upload = json.loads(body)
            assert unicode_upload["ok"] and unicode_upload["images"][0]["name"] == "屏幕截图 2026-12-01 082915.png"

            extended_form, extended_content_type = multipart_file(
                image_bytes, "屏幕截图.png", extended_filename=True
            )
            status, _, body = request(
                base, "/upload", "POST", extended_form, {"Content-Type": extended_content_type}
            )
            assert status == 200, body.decode(errors="replace")
            extended_upload = json.loads(body)
            assert extended_upload["ok"] and extended_upload["count"] == 1
            assert extended_upload["images"][0]["name"] == "image"

            status, _, body = request(base, f"/api/file/{image_id}/info")
            assert status == 200 and json.loads(body)["id"] == image_id
            status, _, body = request(base, f"/api/uploads/{uploaded['batch_id']}")
            assert status == 200 and json.loads(body)["images"][0]["id"] == image_id

            status, headers, body = request(base, f"/file/{image_id}")
            assert status == 200 and body == image_bytes and headers.get("ETag")
            assert headers.get("Cache-Tag") == f"img:{image_id}"
            assert gateway.fetches.get("gateway-file-id", 0) == 0, "new upload should seed the 5 GiB-bounded L1 cache"

            etag = headers["ETag"]
            status, _, body = request(base, f"/file/{image_id}", headers={"If-None-Match": etag})
            assert status == 304 and body == b""
            status, headers, body = request(base, f"/file/{image_id}", headers={"Range": "bytes=0-7"})
            assert status == 206 and body == image_bytes[:8] and headers.get("Content-Range", "").startswith("bytes 0-7/")
            status, _, body = request(base, f"/file/{image_id}", "HEAD")
            assert status == 200 and body == b""

            cache_files = list((root / "cache").glob(f"{image_id}.*"))
            assert len(cache_files) == 1
            cache_files[0].unlink()
            gateway.slow_fetch = True
            with concurrent.futures.ThreadPoolExecutor(max_workers=8) as executor:
                results = list(executor.map(lambda _: request(base, f"/file/{image_id}"), range(8)))
            assert all(result[0] == 200 and result[2] == image_bytes for result in results)
            assert gateway.fetches.get("gateway-file-id") == 1, "parallel L1 misses for one immutable image should share one upstream fetch"
            assert list((root / "cache").glob(f"{image_id}.*")), "origin fetch should atomically refill L1"

            gateway.fallback_mode = True
            fallback_form, fallback_content_type = multipart_file(image_bytes)
            status, _, body = request_chunked(base, "/upload", fallback_form, fallback_content_type)
            assert status == 200, body.decode(errors="replace")
            fallback_upload = json.loads(body)
            assert fallback_upload["ok"] and fallback_upload["images"][0]["id"]
            fallback_image_id = fallback_upload["images"][0]["id"]
            fallback_cache = list((root / "cache").glob(f"{fallback_image_id}.*"))
            assert len(fallback_cache) == 1
            fallback_cache[0].unlink()
            status, _, body = request(base, f"/file/{fallback_image_id}")
            assert status == 200 and body == image_bytes, (
                body[:160], gateway.requests, gateway.post_bodies,
                gateway.fail_fetch, gateway.fallback_mode,
            )
            assert list((root / "cache").glob(f"{fallback_image_id}.*")), "Bot API fallback should refill L1"

            gateway.fallback_mode = False
            gateway.cloudflare_1014 = True
            cf_form, cf_content_type = multipart_file(image_bytes)
            status, _, body = request_chunked(base, "/upload", cf_form, cf_content_type)
            assert status == 200, body.decode(errors="replace")
            cf_upload = json.loads(body)
            assert cf_upload["ok"] and cf_upload["images"][0]["id"]
            assert ("POST", "/bottest-bot-token/sendDocument") in gateway.requests, (
                "Cloudflare CNAME error 1014 must fall back to the official Telegram Bot API"
            )
            gateway.cloudflare_1014 = False

            gateway.cloudflare_1014 = True
            gateway.telegram_chat_not_found = True
            failed_form, failed_content_type = multipart_file(image_bytes)
            status, _, body = request_chunked(base, "/upload", failed_form, failed_content_type)
            assert status == 502
            assert json.loads(body)["error"] == "Telegram 目标聊天不可访问，请检查 chat ID 并确认机器人已加入目标聊天。"
            gateway.telegram_chat_not_found = False
            gateway.cloudflare_1014 = False

            gateway.fallback_mode = False
            cache_dir = root / "cache"
            original_cache = list(cache_dir.glob(f"{image_id}.*"))
            for entry in original_cache:
                entry.unlink()
            gateway.slow_fetch = True
            gateway.fail_fetch = True
            before_failed_flight = gateway.fetch_attempts
            with concurrent.futures.ThreadPoolExecutor(max_workers=8) as executor:
                failed_results = list(executor.map(lambda _: request(base, f"/file/{image_id}"), range(8)))
            assert all(result[0] == 502 for result in failed_results)
            assert gateway.fetch_attempts - before_failed_flight == 1, "concurrent requests should share one failed upstream fetch"
            gateway.fail_fetch = False
            gateway.slow_fetch = False
            status, _, body = request(base, f"/file/{image_id}")
            assert status == 200 and body == image_bytes, "a later request should retry after the shared upstream failure"
            assert gateway.fetch_attempts - before_failed_flight == 2

            process.terminate()
            try:
                process.wait(timeout=5)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait(timeout=5)
            if process.stderr is not None:
                process.stderr.close()
            for entry in cache_dir.iterdir():
                if entry.is_file():
                    entry.unlink()
            oldest = cache_dir / "oldest.bin"
            recent = cache_dir / "recent.bin"
            oldest.write_bytes(b"o" * (700 * 1024))
            recent.write_bytes(b"r" * (400 * 1024))
            now = time.time()
            os.utime(oldest, (now - 3600, now - 3600))
            os.utime(recent, (now - 60, now - 60))

            process = subprocess.Popen([executable, "--config", str(config_path)], stdout=subprocess.DEVNULL, stderr=subprocess.PIPE)
            for _ in range(100):
                if process.poll() is not None:
                    raise RuntimeError(f"native cache test service exited: {process.stderr.read().decode(errors='replace')}")
                try:
                    status, _, health_body = request(base, "/healthz")
                    if status == 200:
                        break
                except (OSError, urllib.error.URLError):
                    time.sleep(0.1)
            else:
                raise RuntimeError("native cache test service did not become ready")
            startup_health = json.loads(health_body)
            assert startup_health["cache"]["l1_entries"] == 2
            assert startup_health["cache"]["l1_bytes"] == 1100 * 1024
            assert oldest.exists() and recent.exists(), "startup should retain files that fit within the L1 budget"

            def upload_cache_image(value):
                data = image_at_size(700 * 1024, value)
                form, content_type = multipart_file(data, f"cache-{value}.png")
                status, _, response_body = request(base, "/upload", "POST", form, {"Content-Type": content_type})
                assert status == 200, response_body.decode(errors="replace")
                result = json.loads(response_body)
                assert result["ok"] and len(result["images"]) == 1
                return result["images"][0]["id"], data

            first_id, first_data = upload_cache_image(ord("a"))
            second_id, _ = upload_cache_image(ord("b"))
            assert not oldest.exists() and recent.exists(), "runtime trimming should evict the oldest file first"
            status, _, body = request(base, f"/file/{first_id}")
            assert status == 200 and body == first_data, "a hot image should be promoted in the in-memory LRU"
            third_id, _ = upload_cache_image(ord("c"))
            assert list(cache_dir.glob(f"{first_id}.*")), "a recently read image should survive eviction"
            assert not list(cache_dir.glob(f"{second_id}.*")), "the least recently read image should be evicted"
            assert list(cache_dir.glob(f"{third_id}.*")), "the newest image should remain in the L1 cache"
            assert not recent.exists(), "older cached entries should be removed before recently used images"
            disk_bytes = sum(entry.stat().st_size for entry in cache_dir.iterdir() if entry.is_file())
            assert disk_bytes <= 2097152, "L1 cache must stay within its configured byte limit"

            hot_reads_started = time.perf_counter()
            with concurrent.futures.ThreadPoolExecutor(max_workers=32) as executor:
                hot_reads = list(executor.map(lambda _: request(base, f"/file/{first_id}"), range(32)))
            hot_reads_elapsed = time.perf_counter() - hot_reads_started
            assert all(result[0] == 200 and result[2] == first_data for result in hot_reads)
            l1_health_before = json.loads(request(base, "/healthz")[2])["cache"]
            high_concurrency_l1_rates = []
            high_concurrency_l1_elapsed_ms = []
            with concurrent.futures.ThreadPoolExecutor(max_workers=64) as executor:
                for _ in range(5):
                    high_concurrency_l1_started = time.perf_counter()
                    high_concurrency_l1_results = list(
                        executor.map(
                            lambda _: request(base, f"/file/{first_id}", headers={"Range": "bytes=0-0"}),
                            range(1000),
                        )
                    )
                    high_concurrency_l1_elapsed = time.perf_counter() - high_concurrency_l1_started
                    assert all(
                        result[0] == 206
                        and result[2] == first_data[:1]
                        and result[1].get("Content-Range", "").startswith("bytes 0-0/")
                        for result in high_concurrency_l1_results
                    )
                    high_concurrency_l1_rates.append(len(high_concurrency_l1_results) / high_concurrency_l1_elapsed)
                    high_concurrency_l1_elapsed_ms.append(high_concurrency_l1_elapsed * 1000)
            high_concurrency_l1_rps_median = statistics.median(high_concurrency_l1_rates)
            final_health = json.loads(request(base, "/healthz")[2])
            high_concurrency_l1_hit_delta = final_health["cache"]["l1_hits"] - l1_health_before["l1_hits"]
            high_concurrency_l1_miss_delta = final_health["cache"]["l1_misses"] - l1_health_before["l1_misses"]
            assert high_concurrency_l1_hit_delta == 5000
            assert high_concurrency_l1_miss_delta == 0
            assert final_health["cache"]["l1_hits"] >= 5033
            assert final_health["cache"]["l1_hit_rate"] == 1.0

            def concurrent_upload(_):
                upload_form, upload_type = multipart_file(image_bytes)
                return request(base, "/upload", "POST", upload_form, {"Content-Type": upload_type})

            upload_round_rates = []
            concurrent_write_results = []
            with concurrent.futures.ThreadPoolExecutor(max_workers=4) as executor:
                for _ in range(5):
                    concurrent_write_started = time.perf_counter()
                    round_results = list(executor.map(concurrent_upload, range(24)))
                    concurrent_write_elapsed = time.perf_counter() - concurrent_write_started
                    upload_round_rates.append(len(round_results) / concurrent_write_elapsed)
                    concurrent_write_results.extend(round_results)
            concurrent_write_batches = []
            concurrent_write_images = []
            for status, _, response_body in concurrent_write_results:
                assert status == 200, response_body.decode(errors="replace")
                response = json.loads(response_body)
                assert response["ok"] and response["count"] == 1 and len(response["images"]) == 1
                concurrent_write_batches.append(response["batch_id"])
                concurrent_write_images.append(response["images"][0]["id"])
            assert len(set(concurrent_write_batches)) == len(concurrent_write_results)
            assert len(set(concurrent_write_images)) == len(concurrent_write_results)
            concurrent_uploads_per_second_median = statistics.median(upload_round_rates)
            if rss_sampler_stop is not None:
                rss_sampler_stop.set()
            if rss_sampler is not None:
                rss_sampler.join(timeout=2)
            process_rss = peak_rss["rss_kib"]

            summary = {
                "passed": True,
                "routes": 5,
                "existing_sqlite_schema": True,
                "health_concurrency": 120,
                "metadata_read_rounds": len(metadata_round_rates),
                "metadata_read_requests_per_round": 120,
                "metadata_read_concurrency": 24,
                "metadata_read_requests_per_second_median": round(metadata_requests_per_second, 1),
                "metadata_read_requests_per_second_min": round(min(metadata_round_rates), 1),
                "metadata_read_requests_per_second_max": round(max(metadata_round_rates), 1),
                "metadata_read_elapsed_ms_median": round(statistics.median(metadata_round_elapsed_ms), 1),
                "high_concurrency_metadata_rounds": len(high_concurrency_metadata_rates),
                "high_concurrency_metadata_requests_per_round": 2000,
                "high_concurrency_metadata_total_requests": len(high_concurrency_metadata_rates) * 2000,
                "high_concurrency_metadata_concurrency": 64,
                "high_concurrency_metadata_requests_per_second_median": round(high_concurrency_metadata_rps_median, 1),
                "high_concurrency_metadata_requests_per_second_min": round(min(high_concurrency_metadata_rates), 1),
                "high_concurrency_metadata_requests_per_second_max": round(max(high_concurrency_metadata_rates), 1),
                "high_concurrency_metadata_elapsed_ms_median": round(statistics.median(high_concurrency_metadata_elapsed_ms), 1),
                "high_concurrency_l1_read_rounds": len(high_concurrency_l1_rates),
                "high_concurrency_l1_reads_per_round": 1000,
                "high_concurrency_l1_total_reads": len(high_concurrency_l1_rates) * 1000,
                "high_concurrency_l1_concurrency": 64,
                "high_concurrency_l1_reads_per_second_median": round(high_concurrency_l1_rps_median, 1),
                "high_concurrency_l1_reads_per_second_min": round(min(high_concurrency_l1_rates), 1),
                "high_concurrency_l1_reads_per_second_max": round(max(high_concurrency_l1_rates), 1),
                "high_concurrency_l1_elapsed_ms_median": round(statistics.median(high_concurrency_l1_elapsed_ms), 1),
                "high_concurrency_l1_hit_delta": high_concurrency_l1_hit_delta,
                "high_concurrency_l1_miss_delta": high_concurrency_l1_miss_delta,
                "concurrent_upload_rounds": len(upload_round_rates),
                "concurrent_uploads_per_round": 24,
                "concurrent_uploads": len(concurrent_write_results),
                "upload_concurrency": 4,
                "concurrent_uploads_per_second_median": round(concurrent_uploads_per_second_median, 1),
                "concurrent_uploads_per_second_min": round(min(upload_round_rates), 1),
                "concurrent_uploads_per_second_max": round(max(upload_round_rates), 1),
                "process_peak_rss_kib": process_rss,
                "upload": True,
                "chunked_upload": True,
                "sqlite": True,
                "l1_cache_seed": True,
                "l1_cache_refill": True,
                "l1_cache_startup_index": True,
                "l1_cache_lru_eviction": True,
                "l1_cache_hot_reads": len(hot_reads),
                "l1_cache_hot_reads_per_second": round(len(hot_reads) / hot_reads_elapsed, 1),
                "l1_cache_hit_rate": final_health["cache"]["l1_hit_rate"],
                "l1_cache_bytes": final_health["cache"]["l1_bytes"],
                "parallel_fetches": 1,
                "failed_fetch_coalescing": True,
                "retry_after_failure": True,
                "telegram_custom": True,
                "telegram_bot_api_fallback": True,
                "range": True,
                "etag": True,
            }
            print(json.dumps(summary))
        finally:
            if rss_sampler_stop is not None:
                rss_sampler_stop.set()
            if rss_sampler is not None:
                rss_sampler.join(timeout=2)
            if process.poll() is None:
                process.terminate()
                try:
                    process.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    process.kill()
                    process.wait(timeout=5)
            gateway.shutdown()
            gateway.server_close()
            gateway_thread.join(timeout=2)


if __name__ == "__main__":
    main()
