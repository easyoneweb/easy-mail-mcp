# DEPLOYMENT.md

How to build, run, and deploy `easy-mail-mcp`. The server is a single static binary; the two supported shapes are:

- **Local** — run on the same host (or LAN) as the coding agent. Bind `127.0.0.1:8765`, no TLS, no token. Sections §1–§7.
- **Remote server** — run on a VM/VPS, reach it from elsewhere over HTTPS. Bind loopback, terminate TLS at a reverse proxy, require a bearer token. Sections §8–§9.

For the agent-facing tool reference, see [USE_GUIDE.md](USE_GUIDE.md).

---

## 1. Requirements

| Requirement | Why |
|---|---|
| **Go 1.25+** | Required by `github.com/modelcontextprotocol/go-sdk`. Older Go versions will fail at `go build`. |
| An IMAP/SMTP mailbox with **password auth** | OAuth2 / XOAUTH2 is not supported in v0.1.0. Use an app password (Gmail, Fastmail, M365) or any plain IMAP/SMTP provider (Zoho, mailcow, Migadu, your own Dovecot+Postfix). |
| Network egress to your mail provider | TCP to IMAP `:993` (or whatever you configure) and SMTP `:465` / `:587`. |

That's it. No database, no Redis, no message broker, no external dependencies beyond the Go module cache.

Verify Go:

```bash
go version
# go version go1.25.x ...
```

---

## 2. Get the source

```bash
git clone https://github.com/easyoneweb/easy-mail-mcp.git
cd easy-mail-mcp
```

(Adjust the URL if you're cloning a fork or a private mirror.)

---

## 3. Build

### 3.1 Build for the current host

```bash
go build -o easy-mail-mcp ./cmd/easy-mail-mcp
```

Produces a single binary `./easy-mail-mcp` in the repo root. Move it anywhere on your `PATH`:

```bash
mv easy-mail-mcp ~/.local/bin/    # or /usr/local/bin/, etc.
```

### 3.2 Build a slimmer release binary

Strip debug info and the symbol table:

```bash
go build -ldflags="-s -w" -trimpath -o easy-mail-mcp ./cmd/easy-mail-mcp
```

Typical size: ~12–15 MB. No CGO is used, so the binary is fully static on Linux and works on alpine/distroless without glibc.

### 3.3 Cross-compile (optional)

```bash
GOOS=linux   GOARCH=amd64 go build -ldflags="-s -w" -trimpath -o dist/easy-mail-mcp-linux-amd64   ./cmd/easy-mail-mcp
GOOS=linux   GOARCH=arm64 go build -ldflags="-s -w" -trimpath -o dist/easy-mail-mcp-linux-arm64   ./cmd/easy-mail-mcp
GOOS=darwin  GOARCH=arm64 go build -ldflags="-s -w" -trimpath -o dist/easy-mail-mcp-darwin-arm64  ./cmd/easy-mail-mcp
```

---

## 4. Configure

The server reads config in this order (later wins): defaults → JSON file → environment variables.

### 4.1 Create the config file

Copy the example:

```bash
mkdir -p ~/.easymail
cp config.example.json ~/.easymail/config.json
chmod 600 ~/.easymail/config.json
```

Edit `~/.easymail/config.json`:

```json
{
  "bind_addr": "127.0.0.1:8765",
  "mcp_token": "",
  "from": "Agent <agent@example.com>",
  "imap": {
    "host": "imap.example.com",
    "port": 993,
    "username": "agent@example.com",
    "password": "REPLACE_ME_OR_USE_ENV",
    "use_tls": true,
    "tls_server_name": "",
    "tls_max_version": ""
  },
  "smtp": {
    "host": "smtp.example.com",
    "port": 465,
    "username": "agent@example.com",
    "password": "REPLACE_ME_OR_USE_ENV",
    "use_tls": true,
    "starttls": false,
    "tls_server_name": "",
    "tls_max_version": ""
  },
  "sent_folder": "",
  "tls_skip_verify": false
}
```

### 4.2 Config reference

| Key | Default | Required | Notes |
|---|---|---|---|
| `bind_addr` | `127.0.0.1:8765` | yes | Where the HTTP server listens. Non-loopback bind requires `mcp_token`. |
| `mcp_token` | (empty) | conditional | Bearer token for `/mcp`. Required when `bind_addr` is not loopback. Generate with `openssl rand -hex 32`. |
| `from` | (empty) | yes | RFC 5322 address. The agent's identity for all sends/replies. The domain part is reused for generated `Message-ID`s. |
| `imap.host` | (empty) | yes | |
| `imap.port` | `993` | yes | |
| `imap.username` | (empty) | yes | |
| `imap.password` | (empty) | yes | App password recommended over account password. |
| `imap.use_tls` | `true` | — | Implicit TLS (IMAPS). v0.1.0 does not support cleartext + STARTTLS for IMAP — keep this `true`. |
| `imap.tls_server_name` | (empty) | no | SNI override. Set when `imap.host` is an IP — RFC 6066 forbids IP literals in SNI, and many servers tear down the connection mid-LOGIN if you send one. With this empty *and* host is an IP, SNI is auto-omitted. With it empty *and* host is a hostname, the hostname is used. |
| `imap.tls_max_version` | (empty) | no | Pin max TLS version: `1.0`, `1.1`, `1.2`, `1.3`. Empty = Go default (currently 1.3). Use `1.2` for older servers that send TLS 1.3 `handshake_failure` instead of cleanly negotiating down. |
| `smtp.host` | (empty) | yes | |
| `smtp.port` | `465` | yes | |
| `smtp.username` | (empty) | yes | |
| `smtp.password` | (empty) | yes | |
| `smtp.use_tls` | `true` | — | Implicit TLS (port 465). Mutually exclusive with `starttls`. |
| `smtp.starttls` | `false` | — | STARTTLS (port 587). Set `use_tls: false` and `starttls: true`. |
| `smtp.tls_server_name` | (empty) | no | Same rule as `imap.tls_server_name`. |
| `smtp.tls_max_version` | (empty) | no | Same rule as `imap.tls_max_version`. |
| `sent_folder` | (empty) | no | Override only if SPECIAL-USE detection fails. Common values: `Sent`, `[Gmail]/Sent Mail`, `INBOX.Sent`. |
| `tls_skip_verify` | `false` | no | Disables TLS cert verification for both IMAP and SMTP. Required when the server presents a self-signed cert (corporate/dev mailcow). Never on for production with a public cert. |

### 4.3 Environment variables

Every config key has an `EASYMAIL_*` env override. Env wins over the JSON file, which makes it easy to keep secrets out of the file (commit a redacted file, inject creds via env at runtime).

| Env var | Maps to |
|---|---|
| `EASYMAIL_BIND_ADDR` | `bind_addr` |
| `EASYMAIL_MCP_TOKEN` | `mcp_token` |
| `EASYMAIL_FROM` | `from` |
| `EASYMAIL_SENT_FOLDER` | `sent_folder` |
| `EASYMAIL_TLS_SKIP_VERIFY` | `tls_skip_verify` |
| `EASYMAIL_IMAP_HOST` / `_PORT` / `_USERNAME` / `_PASSWORD` / `_USE_TLS` / `_TLS_SERVER_NAME` / `_TLS_MAX_VERSION` | `imap.*` |
| `EASYMAIL_SMTP_HOST` / `_PORT` / `_USERNAME` / `_PASSWORD` / `_USE_TLS` / `_STARTTLS` / `_TLS_SERVER_NAME` / `_TLS_MAX_VERSION` | `smtp.*` |

### 4.4 Generate an MCP bearer token

Required if you bind to anything other than loopback:

```bash
openssl rand -hex 32
# e.g. d4c7...e1f3
```

Put it in `mcp_token` (config) or `EASYMAIL_MCP_TOKEN` (env). The same value goes into the `Authorization: Bearer <token>` header your MCP client sends.

### 4.5 Provider hints

| Provider | IMAP host:port | SMTP host:port | Notes |
|---|---|---|---|
| Gmail / Workspace | `imap.gmail.com:993` | `smtp.gmail.com:465` | App password required (2FA on, then create one). |
| Fastmail | `imap.fastmail.com:993` | `smtp.fastmail.com:465` | App password from settings → password & security. |
| Zoho | `imap.zoho.com:993` | `smtp.zoho.com:465` | App-specific password if 2FA is on. |
| Microsoft 365 | `outlook.office365.com:993` | `smtp.office365.com:587` | STARTTLS only — set `smtp.use_tls=false`, `smtp.starttls=true`. Tenants increasingly require OAuth2; basic-auth may already be disabled — in which case v0.1.0 won't work. |
| Self-hosted (Dovecot + Postfix, mailcow, Stalwart) | your hosts | your hosts | If self-signed certs in dev: `tls_skip_verify=true`. |
| Corporate / older self-hosted reached by IP | `<ip>:993` | `<ip>:465` | Three things often need to be set together: `tls_server_name` (the cert's actual hostname — get it from the sysadmin or `openssl s_client -connect <ip>:993 -noservername` and read the cert subject/SAN), `tls_max_version: "1.2"` (older servers may abort TLS 1.3 with `handshake_failure`), and `tls_skip_verify: true` (most such certs are self-signed). See §11 for the diagnostic sequence. |

---

## 5. Run

### 5.1 Run the binary directly

```bash
./easy-mail-mcp -config ~/.easymail/config.json
```

Or via `go run` from a checkout (no build step):

```bash
go run ./cmd/easy-mail-mcp -config ~/.easymail/config.json
```

Expected stdout:

```
[server]: connected to imap imap.example.com:993 as agent@example.com
[server]: listening on http://127.0.0.1:8765 (mcp at /mcp, health at /healthz)
```

### 5.2 Run with env-only config (no JSON file)

Useful in CI, containers, or when you don't want creds on disk:

```bash
export EASYMAIL_FROM='Agent <agent@example.com>'
export EASYMAIL_IMAP_HOST=imap.example.com
export EASYMAIL_IMAP_USERNAME=agent@example.com
export EASYMAIL_IMAP_PASSWORD=...
export EASYMAIL_SMTP_HOST=smtp.example.com
export EASYMAIL_SMTP_USERNAME=agent@example.com
export EASYMAIL_SMTP_PASSWORD=...
export EASYMAIL_MCP_TOKEN=$(openssl rand -hex 32)

./easy-mail-mcp -config /dev/null
```

(Pointing `-config` at a non-existent path is fine — the loader treats missing files as "use defaults + env".)

### 5.3 Verify the server is up

```bash
curl http://127.0.0.1:8765/healthz
# {"status":"ok","version":"0.1.0","imap_connected":true}
```

If `imap_connected` is `false`, the IMAP connection dropped — the server will redial on the next tool call. If the process never connected at all, it would have exited at startup with `[server]: imap connect: ...`.

### 5.4 Verify the MCP endpoint with the official inspector

```bash
npx @modelcontextprotocol/inspector
```

In the inspector UI:
- Transport: `streamable-http`
- URL: `http://127.0.0.1:8765/mcp`
- Header: `Authorization: Bearer <your token>` (omit if loopback + empty token)

Then call `list_folders` — you should see your IMAP folder list.

### 5.5 Stop the server

`Ctrl-C` (or `SIGTERM`). The server gives in-flight HTTP requests up to 10 seconds to drain, then closes the IMAP connection cleanly:

```
[server]: shutdown requested
[server]: bye
```

---

## 6. Wiring it into a coding agent

### 6.1 Claude Code

Add to your MCP config (typically `~/.config/claude-code/mcp.json` or via the in-app config):

```json
{
  "mcpServers": {
    "easy-mail": {
      "transport": "streamable-http",
      "url": "http://127.0.0.1:8765/mcp",
      "headers": {
        "Authorization": "Bearer YOUR_MCP_TOKEN_HERE"
      }
    }
  }
}
```

If `bind_addr` is loopback and `mcp_token` is empty, omit the `headers` block.

### 6.2 Cursor / other MCP clients

Same idea — point the client at `http://<bind_addr>/mcp` with the bearer header. Each client has its own config location; consult its docs for the exact key names.

---

## 7. Run as a long-lived service

The server is a plain HTTP daemon — supervise it with whatever you already use.

### 7.1 systemd (Linux)

`/etc/systemd/system/easy-mail-mcp.service`:

```ini
[Unit]
Description=easy-mail-mcp
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=easymail
Group=easymail
ExecStart=/usr/local/bin/easy-mail-mcp -config /etc/easymail/config.json
Restart=on-failure
RestartSec=5s
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
ReadOnlyPaths=/etc/easymail
PrivateTmp=true

[Install]
WantedBy=multi-user.target
```

Then:

```bash
sudo useradd --system --no-create-home --shell /usr/sbin/nologin easymail
sudo install -m 0755 easy-mail-mcp /usr/local/bin/
sudo install -d -m 0750 -o easymail -g easymail /etc/easymail
sudo install -m 0640 -o easymail -g easymail config.example.json /etc/easymail/config.json
# edit /etc/easymail/config.json with real creds
sudo systemctl daemon-reload
sudo systemctl enable --now easy-mail-mcp
sudo journalctl -u easy-mail-mcp -f
```

### 7.2 launchd (macOS)

`~/Library/LaunchAgents/com.easyoneweb.easy-mail-mcp.plist`:

```xml
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>com.easyoneweb.easy-mail-mcp</string>
  <key>ProgramArguments</key>
  <array>
    <string>/Users/YOU/.local/bin/easy-mail-mcp</string>
    <string>-config</string>
    <string>/Users/YOU/.easymail/config.json</string>
  </array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>StandardOutPath</key><string>/Users/YOU/.easymail/stdout.log</string>
  <key>StandardErrorPath</key><string>/Users/YOU/.easymail/stderr.log</string>
</dict>
</plist>
```

```bash
launchctl load  ~/Library/LaunchAgents/com.easyoneweb.easy-mail-mcp.plist
launchctl start com.easyoneweb.easy-mail-mcp
```

### 7.3 tmux / screen (the lazy option)

Fine for personal-laptop use:

```bash
tmux new -s easymail './easy-mail-mcp -config ~/.easymail/config.json'
# Ctrl-b d to detach
```

---

## 8. Expose to remote agents (reverse proxy with TLS)

Default bind is `127.0.0.1:8765` — only accepts connections from the same host. If you need other machines (or containers) to reach the server:

1. **Keep `bind_addr` on loopback** (`127.0.0.1:8765`). Don't bind to `0.0.0.0` — there is no built-in TLS, and exposing cleartext HTTP carrying mailbox creds (via the bearer header) on the public internet is a non-starter.
2. **Set an `mcp_token`.** Even though the bind is loopback, you should set one any time the server is reachable from outside the host (i.e. through a reverse proxy on a public interface). The proxy passes the bearer header through verbatim.
3. **Front it with a TLS-terminating reverse proxy.** Suggested patterns:

> Note: if you genuinely need to bind off-loopback (e.g. exposing on a private LAN with no proxy), `mcp_token` becomes mandatory — the server refuses to start otherwise. This is a fallback, not the recommended shape.

### 8.1 Caddy

```caddyfile
mail-mcp.example.com {
    reverse_proxy 127.0.0.1:8765 {
        # MCP rejects unknown Host headers; rewrite to localhost on the loopback hop.
        header_up Host localhost
        header_up X-Forwarded-Host {host}
    }
}
```

Caddy auto-provisions the cert via Let's Encrypt. Bind the Go server to `127.0.0.1:8765` — Caddy talks to it locally and presents HTTPS to the world.

### 8.2 nginx

```nginx
server {
    listen 443 ssl http2;
    server_name mail-mcp.example.com;

    ssl_certificate     /etc/letsencrypt/live/mail-mcp.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/mail-mcp.example.com/privkey.pem;

    location / {
        proxy_pass http://127.0.0.1:8765;
        proxy_http_version 1.1;
        # The MCP Streamable HTTP transport rejects requests whose Host header
        # is not in its allowlist (DNS-rebinding defense). Since nginx already
        # terminated TLS and is forwarding over loopback, rewrite Host to
        # localhost — the rebinding risk does not exist on the loopback hop.
        proxy_set_header Host localhost;
        proxy_set_header X-Forwarded-Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        # Streamable HTTP: keep buffering off so events flow promptly
        proxy_buffering off;
        proxy_read_timeout 300s;
    }
}
```

Same idea: Go server on loopback, nginx terminates TLS.

### 8.3 What **not** to do

- Don't expose `:8765` directly to the internet — there's no TLS on that port. Always front it with a proxy that terminates HTTPS.
- Don't bind to `0.0.0.0` to "skip the proxy". The bearer token would travel in cleartext over the network on every request.
- Don't disable `mcp_token` on a non-loopback bind — the server won't start in that config, and for good reason.
- Don't share the bearer token in the URL or in client logs — it's your authentication.
- Don't reuse the IMAP password as `mcp_token` — they're independent secrets and have different blast radii.

---

## 9. Deploy to a remote server (end-to-end walkthrough)

This is the recipe for a typical small-VPS deployment: one Linux host (Debian/Ubuntu/Fedora — the steps are equivalent), one DNS name, Let's Encrypt cert via Caddy, the server supervised by systemd. End state: a coding agent on your laptop talks to `https://mail-mcp.example.com/mcp` with a bearer token; the binary itself only listens on loopback.

### 9.1 Prerequisites

- A Linux server you can SSH into as root (or with sudo). 1 vCPU / 512 MB RAM is plenty — the binary's resident memory is single-digit MB.
- A DNS A/AAAA record pointing at the server (e.g. `mail-mcp.example.com`).
- Inbound TCP `:443` open. Outbound TCP `:993` (IMAP) and `:465` or `:587` (SMTP) open. SSH (`:22`) for you. Everything else closed.
- A mailbox with app-password auth (see §1).

### 9.2 Build the binary (on your dev machine)

Cross-compile to match the server's arch (most VPS hosts are `linux/amd64`; ARM VPS images use `linux/arm64`):

```bash
GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -trimpath \
  -o dist/easy-mail-mcp-linux-amd64 ./cmd/easy-mail-mcp
```

Building on the dev machine and shipping the artifact keeps the Go toolchain off the production host.

### 9.3 Provision the host

SSH in and create a dedicated unprivileged user, drop in the binary, and lay out config dirs:

```bash
sudo useradd --system --no-create-home --shell /usr/sbin/nologin easymail

# upload the binary (from your dev machine):
#   scp dist/easy-mail-mcp-linux-amd64 user@host:/tmp/easy-mail-mcp
sudo install -m 0755 /tmp/easy-mail-mcp /usr/local/bin/easy-mail-mcp

sudo install -d -m 0750 -o easymail -g easymail /etc/easymail
```

### 9.4 Write the config

```bash
sudo tee /etc/easymail/config.json >/dev/null <<'JSON'
{
  "bind_addr": "127.0.0.1:8765",
  "mcp_token": "REPLACE_WITH_OPENSSL_RAND_HEX_32",
  "from": "Agent <agent@example.com>",
  "imap": {
    "host": "imap.example.com",
    "port": 993,
    "username": "agent@example.com",
    "password": "APP_PASSWORD",
    "use_tls": true
  },
  "smtp": {
    "host": "smtp.example.com",
    "port": 465,
    "username": "agent@example.com",
    "password": "APP_PASSWORD",
    "use_tls": true
  }
}
JSON
sudo chown root:easymail /etc/easymail/config.json
sudo chmod 0640 /etc/easymail/config.json
```

The file is owned by `root` and readable by group `easymail`. The service user can read it; nothing else on the box can.

Generate the bearer token and paste it into `mcp_token` (it goes in the agent's request header too — keep a copy):

```bash
openssl rand -hex 32
```

Prefer keeping IMAP/SMTP passwords out of the file? Drop them from the JSON and inject them via the systemd unit's `EnvironmentFile=` (see §9.5).

### 9.5 systemd unit

Use the unit from §7.1 verbatim. If you want to pull secrets from a separate file instead of inlining them in `config.json`:

```bash
sudo install -m 0640 -o root -g easymail /dev/null /etc/easymail/env
sudo tee /etc/easymail/env >/dev/null <<'ENV'
EASYMAIL_IMAP_PASSWORD=...
EASYMAIL_SMTP_PASSWORD=...
EASYMAIL_MCP_TOKEN=...
ENV
```

Add `EnvironmentFile=/etc/easymail/env` to the `[Service]` block. Env wins over the JSON file (see §4), so partial overrides are fine.

Enable and start:

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now easy-mail-mcp
sudo systemctl status easy-mail-mcp
sudo journalctl -u easy-mail-mcp -f
```

You should see the same startup lines as §5.1. If the unit fails, the error is in `journalctl` — usually a config validation message (`from is required`, etc.).

### 9.6 Reverse proxy with HTTPS

Pick **one** of the following. Both assume DNS already resolves `mail-mcp.example.com` to this host.

**Caddy** (simplest — auto Let's Encrypt):

```bash
# Debian/Ubuntu
sudo apt install -y caddy
```

`/etc/caddy/Caddyfile`:

```caddyfile
mail-mcp.example.com {
    reverse_proxy 127.0.0.1:8765 {
        header_up Host localhost
        header_up X-Forwarded-Host {host}
    }
}
```

```bash
sudo systemctl reload caddy
```

That's it — Caddy fetches a cert on first request and renews it automatically.

**nginx** (if you already run nginx):

Get a cert with certbot (`sudo apt install -y certbot python3-certbot-nginx && sudo certbot --nginx -d mail-mcp.example.com`), then drop the server block from §8.2 into `/etc/nginx/sites-available/mail-mcp` and `nginx -t && systemctl reload nginx`.

### 9.7 Lock down the firewall

```bash
sudo ufw allow 22/tcp
sudo ufw allow 443/tcp
sudo ufw default deny incoming
sudo ufw default allow outgoing
sudo ufw enable
```

`:8765` should **not** be reachable from outside — verify from a different host:

```bash
nc -vz mail-mcp.example.com 8765   # expect: refused / filtered
nc -vz mail-mcp.example.com 443    # expect: succeeded
```

### 9.8 Smoke-test from outside the server

```bash
# Health endpoint (no auth)
curl -s https://mail-mcp.example.com/healthz
# {"status":"ok","version":"0.1.0","imap_connected":true}

# MCP endpoint requires the bearer; without it you should get 401
curl -i https://mail-mcp.example.com/mcp
# HTTP/2 401

curl -i -H "Authorization: Bearer $TOKEN" \
     -H "Accept: application/json, text/event-stream" \
     -H "Content-Type: application/json" \
     -X POST https://mail-mcp.example.com/mcp \
     -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"curl","version":"0"}}}'
# HTTP/1.1 200 OK
# Content-Type: text/event-stream
#
# event: message
# data: {"jsonrpc":"2.0","id":1,"result":{"capabilities":{...},"protocolVersion":"2025-03-26","serverInfo":{"name":"easy-mail-mcp","version":"0.1.0"}}}
```

### 9.9 Point your agent at it

Use the §6.1 Claude Code config but swap the URL for HTTPS:

```json
{
  "mcpServers": {
    "easy-mail": {
      "transport": "streamable-http",
      "url": "https://mail-mcp.example.com/mcp",
      "headers": { "Authorization": "Bearer YOUR_MCP_TOKEN" }
    }
  }
}
```

### 9.10 Operations

- **Logs:** `sudo journalctl -u easy-mail-mcp -f` (server) and `/var/log/caddy/access.log` or nginx's logs (proxy).
- **Restart after config change:** `sudo systemctl restart easy-mail-mcp`. The IMAP connection redials automatically; in-flight HTTP requests drain over 10 s (see §5.5).
- **Upgrade:** rebuild on dev → `scp` the new binary into `/tmp` → `sudo install -m 0755 /tmp/easy-mail-mcp /usr/local/bin/` → `sudo systemctl restart easy-mail-mcp`. systemd's `Restart=on-failure` covers crashes; expected restarts (config edit, upgrade) are manual.
- **Rotate the bearer token:** generate a new one, update `/etc/easymail/config.json` (or the env file), `systemctl restart`, then update the agent's MCP config. The proxy needs no change.
- **Rotate mailbox creds:** revoke the old app password at the provider, generate a new one, update the config/env, restart.
- **Backups:** `/etc/easymail/config.json` is the only state. The mailbox itself lives on the IMAP server and is not the MCP host's concern.

### 9.11 What this deployment does *not* give you

- **No high availability.** Single-process, single-host. If the host is down, the agent's mail tools are down. Two instances would race on `\Seen` flag changes and APPEND to Sent — there's no coordination.
- **No horizontal scaling.** A long-lived `imapclient.Client` is single-process by design.
- **No per-agent auth.** All callers share the one `mcp_token`. If you need per-team access, run separate instances on separate subdomains, each with its own token and (typically) its own mailbox.

---

## 10. Verification before declaring it deployed

Run through this checklist after every fresh deployment:

```bash
# 1. Build cleanly
go build ./...
go vet ./...

# 2. Tests pass with the race detector
go test ./... -race

# 3. The binary refuses to start on missing config (proves validation works)
./easy-mail-mcp -config /nonexistent.json
# Expected: "[server]: invalid config: from is required" (exit 1)

# 4. With real config, the server starts and connects
./easy-mail-mcp -config ~/.easymail/config.json &
sleep 2
curl -s http://127.0.0.1:8765/healthz
# Expected: {"status":"ok","version":"0.1.0","imap_connected":true}

# 5. End-to-end through the MCP inspector — see USE_GUIDE.md §1.
```

---

## 11. Troubleshooting

| Symptom | Likely cause | Fix |
|---|---|---|
| `[server]: invalid config: from is required` | No `from` set anywhere. | Add `from` to JSON or `EASYMAIL_FROM` env. |
| `[server]: invalid config: mcp_token is required when bind_addr is not loopback` | Non-loopback bind with no token. | Generate one or rebind to `127.0.0.1`. |
| `[server]: imap connect: ... certificate signed by unknown authority` | Self-signed cert (e.g. dev mailcow, corporate mail). | `tls_skip_verify: true`. Set `tls_server_name` if the host is an IP — without it, even with verify off, some servers drop the connection mid-LOGIN because the SNI was an IP literal (RFC 6066 violation). |
| `[server]: imap connect: ... LOGIN failed` | Wrong creds or password auth disabled. | Verify app password / provider basic-auth policy (M365 may have it disabled). |
| `[server]: imap connect: ... unexpected EOF` (during LOGIN) | Server hung up after TLS came up. Usually an SNI mismatch when `imap.host` is an IP. | Set `imap.tls_server_name` to the cert's hostname (find it via `openssl s_client -connect <ip>:993 -noservername` → read `subject=` / `Subject Alternative Name`). |
| `[server]: imap connect: dial imap ...: context deadline exceeded` (and `nc -vz` shows TCP works) | TLS handshake hangs. Most often the server rejects TLS 1.3 with `handshake_failure` instead of negotiating down. | Set `imap.tls_max_version: "1.2"`. Verify with `openssl s_client -connect <ip>:993 -tls1_3` — if that fails and `-tls1_2` succeeds, this is your case. |
| `imap_connected: false` in `/healthz` after running for a while | Connection dropped between calls. | Expected; the next tool call redials automatically. The 4-minute NOOP keepalive minimizes drops. |
| Send works but no copy in Sent | `append_error` set in tool result. | Check tool output; usually a folder-name mismatch. Set `sent_folder` override or fix server SPECIAL-USE config. |
| `mcp_token is required when bind_addr is not loopback` but you *did* set one | Token is empty string in JSON, env not exported. | `echo $EASYMAIL_MCP_TOKEN` to confirm it's set in the process's environment. |
| Port already in use | Another instance is running. | `lsof -i :8765` then kill or pick a different port. |
| `403 Forbidden: invalid Host header "..."` from `/mcp` through a proxy | The MCP Streamable HTTP transport allowlists `localhost` only; the proxy is forwarding the public hostname unchanged. | Rewrite the upstream `Host` to `localhost`. nginx: `proxy_set_header Host localhost;`. Caddy: `header_up Host localhost`. Move the original to `X-Forwarded-Host` if you want it in logs. |
| `415 Unsupported Media Type: Content-Type must be 'application/json'` on `curl -d` | `curl -d` defaults to `application/x-www-form-urlencoded`. | Add `-H "Content-Type: application/json"`. |
| systemd: `status=217/USER` | The unit's `User=` does not exist on the host. | `sudo useradd --system --no-create-home --shell /usr/sbin/nologin easymail`, then restart. |
| systemd: `status=203/EXEC ... No such file or directory` (binary path under `/home`) | `ProtectHome=` hides `/home` from the service mount namespace. | Move the binary to `/usr/local/bin/` (recommended) or drop `ProtectHome=` from the unit. |

For deeper IMAP/SMTP debugging, run with `tcpdump` against `:993` / `:465` or use your provider's webmail's "recent activity" log to confirm whether the server even reached the provider.
