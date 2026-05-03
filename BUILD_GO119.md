# Build on Go 1.19

```bash
cd /opt/mypicture
go mod download
go mod verify
CGO_ENABLED=1 go build -buildvcs=false -trimpath -ldflags="-s -w" -o /opt/mypicture/bin/mypicture ./cmd/mypicture
```

This rebuild keeps image business logic inside `mypicture` and only calls the deployed `/api/v1/tgbots` service for Telegram transport.


Cloudflare WAF note: if `POST /setup` is blocked by an attack-score based custom rule, add the narrow route exception documented in `deploy/cloudflare/waf-setup-exception.md`.


V14 fixes Telegram file_path normalization and returns 502 instead of 200 when upstream image retrieval fails.


### Gateway fetch local-path support (V16)

If your gateway proxies a local `telegram-bot-api`, also deploy:

```bash
mkdir -p /etc/openresty/lua
cp /opt/mypicture/deploy/openresty/tgbots_fetch.lua /etc/openresty/lua/tgbots_fetch.lua
```

Then merge `deploy/openresty/gateway_tgbots_fetch.conf` into the `gateway.js.gripe` server block and reload OpenResty.
