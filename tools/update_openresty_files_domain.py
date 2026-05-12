#!/usr/bin/env python3
from pathlib import Path
import re, shutil, datetime, sys

conf_dir = Path("/usr/local/openresty/nginx/conf/conf.d")
matches = []
for p in conf_dir.glob("*.conf"):
    try:
        s = p.read_text(encoding="utf-8", errors="ignore")
    except Exception:
        continue
    if "pic.js.gripe" in s or "files.js.gripe" in s or "mypicture" in s:
        matches.append(p)

if not matches:
    print("[openresty] no candidate conf found; skipped")
    sys.exit(0)

for p in matches:
    s = p.read_text(encoding="utf-8", errors="ignore")
    backup = p.with_suffix(p.suffix + ".bak.files-domain." + datetime.datetime.utcnow().strftime("%Y%m%d%H%M%S"))
    shutil.copy2(p, backup)

    # Do NOT touch ssl_certificate / ssl_certificate_key lines.
    s = re.sub(r"server_name\s+pic\.js\.gripe\s*;", "server_name files.js.gripe;", s)
    s = s.replace("pic.js.gripe", "files.js.gripe")

    if "client_max_body_size" not in s:
        s = s.replace("{", "{\n    client_max_body_size 0;\n    proxy_request_buffering off;", 1)

    if "proxy_read_timeout" not in s and "proxy_pass" in s:
        s = s.replace("proxy_pass", "proxy_read_timeout 3600s;\n        proxy_send_timeout 3600s;\n        proxy_pass", 1)

    if "/.next/" not in s and "location /" in s:
        block = r'''
    location ~* ^/(?:\.next|_next|_nuxt|\.astro|\.vite|dist/\.vite)/ {
        add_header X-Robots-Tag "noindex, nofollow" always;
        return 404;
    }

    location ~* ^/(?:asset-manifest|build-manifest|stats|webpack-stats)\.json$ {
        add_header X-Robots-Tag "noindex, nofollow" always;
        return 404;
    }

'''
        s = s.replace("    location /", block + "    location /", 1)

    p.write_text(s, encoding="utf-8")
    print(f"[openresty] patched {p}; backup {backup}")
    print("[openresty] ssl_certificate lines preserved")
