# Cloudflare exception for Telegram gateway tests

If Telegram channel test returns a Cloudflare challenge page, add a narrow Skip rule for gateway.js.gripe.

Recommended expression:

```text
http.host eq "gateway.js.gripe" and http.request.uri.path starts_with "/api/v1/tgbots"
```

Apply Skip only to the managed/custom rules that challenge this backend request.
