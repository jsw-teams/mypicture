# Cloudflare WAF exception for setup

If you use an attack-score based custom rule, create a narrow **Skip** rule for the initial setup form to avoid false positives on `POST /setup`.

Suggested expression:

```text
http.host eq "pic.js.gripe" and http.request.method eq "POST" and http.request.uri.path eq "/setup"
```

Recommended action:

- Action: **Skip**
- Skip products: **Managed Rules** and any attack-score based checks you enabled for this route in custom rules

If your current block rule is based on WAF attack score, also exclude `/setup` from that rule or lower the scope so the block does not apply to the setup form.

Suggested exception logic for a block rule:

```text
not (http.host eq "pic.js.gripe" and http.request.method eq "POST" and http.request.uri.path eq "/setup")
```

You may also add `/admin/login` later if your login form is challenged unexpectedly.
