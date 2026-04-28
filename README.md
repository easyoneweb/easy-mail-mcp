# easy-mail-mcp

A single-purpose [Model Context Protocol](https://modelcontextprotocol.io) server that exposes **one** IMAP/SMTP mailbox to coding agents (Claude Code, Cursor, etc.) so they can read inbox, search, fetch messages, and reply with proper threading + a copy saved to the Sent folder.

## Use case

A teammate emails a task ("please fix the timeout bug in staging"). The agent:

1. Calls `list_messages` filtered to recent unread.
2. Calls `get_message` for the relevant UID to read the full body.
3. Correlates the task with `git log` / `git diff` from the local repo, drafts a fix, runs tests.
4. Calls `reply_message` to confirm — `In-Reply-To` / `References` are set automatically and the message is saved to the server's Sent folder so the human sees the reply in-thread.

## Status

**v0.1.0** — generic IMAP/SMTP password auth, HTTP transport bound to loopback, single account.

Out of scope for this version: OAuth2, multi-account, IMAP IDLE, thread reconstruction, attachment download, built-in TLS.

## Build & run

```bash
go build ./cmd/easy-mail-mcp
./easy-mail-mcp -config ~/.easymail/config.json
```

Or with env vars:

```bash
export EASYMAIL_FROM='Agent <agent@example.com>'
export EASYMAIL_IMAP_HOST=imap.example.com
export EASYMAIL_IMAP_USERNAME=agent@example.com
export EASYMAIL_IMAP_PASSWORD=...
export EASYMAIL_SMTP_HOST=smtp.example.com
export EASYMAIL_SMTP_USERNAME=agent@example.com
export EASYMAIL_SMTP_PASSWORD=...
export EASYMAIL_MCP_TOKEN=$(openssl rand -hex 16)
./easy-mail-mcp
```

Config loading order: defaults → `~/.easymail/config.json` (or `-config <path>`) → env vars (env wins).

## Configuration

See [`config.example.json`](config.example.json). All keys are also available as `EASYMAIL_*` env vars (e.g. `imap.host` → `EASYMAIL_IMAP_HOST`).

| Key | Default | Notes |
|---|---|---|
| `bind_addr` | `127.0.0.1:8765` | Non-loopback bind requires `mcp_token` |
| `mcp_token` | (empty) | Bearer token; required if not loopback |
| `from` | (required) | RFC 5322 address, e.g. `Agent <a@b.c>` |
| `imap.host` / `port` / `username` / `password` / `use_tls` | `:993 use_tls=true` | IMAPS by default |
| `imap.tls_server_name` | (empty) | SNI override. Set when `imap.host` is an IP — otherwise SNI is omitted (RFC 6066) |
| `imap.tls_max_version` | (empty = Go default) | Pin max TLS version: `1.0`, `1.1`, `1.2`, `1.3`. Use `1.2` for older servers that hang on 1.3 |
| `smtp.host` / `port` / `username` / `password` / `use_tls` / `starttls` | `:465 use_tls=true` | Implicit TLS (465) or STARTTLS (587) |
| `smtp.tls_server_name` | (empty) | SNI override. Same rule as `imap.tls_server_name` |
| `smtp.tls_max_version` | (empty = Go default) | Same rule as `imap.tls_max_version` |
| `sent_folder` | auto-detected | Override only if SPECIAL-USE detection fails |
| `tls_skip_verify` | `false` | Off in production |

## MCP transport

HTTP only. Endpoints:

- `POST /mcp` — Streamable HTTP MCP transport, requires `Authorization: Bearer <mcp_token>` (skipped only on loopback when token is empty).
- `GET /healthz` — `{"status":"ok","version":"0.1.0","imap_connected":bool}`, no auth.

There is no built-in TLS. For non-loopback deployments, terminate TLS at a reverse proxy (nginx/caddy/traefik) and rewrite the upstream `Host` header to `localhost` — the MCP Streamable HTTP transport allowlists `localhost` only, as a DNS-rebinding defense. See [docs/DEPLOYMENT.md](docs/DEPLOYMENT.md) §8 for ready-to-paste proxy snippets.

## Tools

| Tool | Purpose |
|---|---|
| `list_messages` | Recent summaries with filters: `folder`, `unread_only`, `since`, `from`, `subject_contains`, `limit`, `offset` |
| `get_message` | Full message by UID — headers, text/html bodies, attachment metadata |
| `search_messages` | Search by `since` / `before` / `from` / `to` / `subject` / `body` |
| `mark_read` / `mark_unread` | Toggle `\Seen` on a UID set |
| `list_folders` | All visible folders + SPECIAL-USE attributes |
| `send_message` | Send via SMTP, save copy to Sent folder (default on) |
| `reply_message` | Reply to a UID — auto-derives To, Re: subject, In-Reply-To, References; optionally quotes original |

Attachments in `send_message` / `reply_message` are passed inline as base64. `get_message` returns attachment **metadata only** in v0.1.0 — content download is a 0.2.0 candidate.

## Manual end-to-end test

1. Have a test mailbox somewhere (Fastmail, Zoho, mailcow, or any IMAP/SMTP account with an app password).
2. Copy `config.example.json` to `~/.easymail/config.json`, fill in real creds.
3. `export EASYMAIL_MCP_TOKEN=$(openssl rand -hex 16)`.
4. `go run ./cmd/easy-mail-mcp`.
5. In another terminal: `npx @modelcontextprotocol/inspector`. Connect with transport `streamable-http`, URL `http://127.0.0.1:8765/mcp`, header `Authorization: Bearer <your token>`.
6. Run: `list_folders` → `list_messages` (folder=INBOX) → `get_message` <uid> → `reply_message` <uid>. Confirm the Sent folder has the copy and the recipient inbox shows the reply threaded.

## Development

```bash
go build ./...
go test ./...
go test ./... -cover
```

Tests cover: config env/file overrides + validation, MIME build (text/html/multipart/attachments), reply derivation (Re: normalization, References chain, recipient dedupe, quoting), Sent-folder resolution (override / SPECIAL-USE / fallback names), and MCP tool handler input validation. IMAP/SMTP connectivity tests are manual (see above) — automated integration tests against `greenmail`/`mailhog` are a 0.2.0 candidate.

## Architecture

```
cmd/easy-mail-mcp/main.go        load config → wire deps → http.ListenAndServe
internal/config/                 Config + Load + Validate
internal/mailbox/                IMAPClient, SMTPSender, MIME build/parse, sent-folder resolver
internal/mcpserver/              MCP server, bearer auth, 8 tool handlers
```

A single long-lived `imapclient.Client` per process is guarded by `sync.Mutex`. On any error, the client is marked dirty and reconnects on the next call. A 4-minute NOOP keepalive prevents idle disconnects. SMTP connections are per-send; pooling adds nothing.

## Risks & known limitations

- **`go-imap/v2` is beta** (v2.0.0-beta.8). API has been stable since beta.4 but may shift before 1.0. Pinned in `go.mod`; all v2 calls live behind `internal/mailbox/imap.go` so an upgrade touches one file.
- **APPEND fidelity drift.** Some servers rewrite `Received:` / strip Bcc on APPEND, so the saved-to-Sent copy may not byte-match what the recipient sees.
- **UIDVALIDITY not tracked** in v0.1.0 — if the server invalidates UIDs (rare; folder rebuild), cached UIDs will fail. 0.2.0 will switch to composite `{validity}.{uid}` strings.
- **`From` mismatch with `SMTP.username`** — some servers reject as relay-denied. Not validated at startup; surfaces as a clear SMTP error on first send.
