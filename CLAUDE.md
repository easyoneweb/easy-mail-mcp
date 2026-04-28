# CLAUDE.md

Guidance for Claude Code when working in this repository.

## What this is

`easy-mail-mcp` is a single-purpose MCP (Model Context Protocol) server in Go that exposes **one** IMAP/SMTP mailbox to coding agents. The agent can read inbox, search, fetch full messages, mark read, send, and reply with proper threading + a copy saved to the server's Sent folder.

Use case: a teammate emails a task → agent calls `list_messages` → `get_message` → correlates with `git log` → calls `reply_message` with `In-Reply-To`/`References` set automatically.

Module path: `github.com/easyoneweb/easy-mail-mcp`. Go 1.25+ (required by the MCP SDK).

## Build, test, run

```bash
go build ./...
go vet ./...
go test ./... -race
go test ./... -cover

# Run locally
go run ./cmd/easy-mail-mcp -config ~/.easymail/config.json
```

Smoke-test the binary by pointing it at a missing config — it should fail at validation, not at a panic:

```bash
go run ./cmd/easy-mail-mcp -config /nonexistent.json   # → "from is required"
```

## Layout

```
cmd/easy-mail-mcp/main.go          entrypoint: load config → connect IMAP → http.ListenAndServe
internal/config/                   Config struct, JSON load, env overrides, Validate
internal/mailbox/
  types.go                         shared structs (MessageSummary, FullMessage, OutgoingMessage, etc.)
  mime.go                          BuildMessage / BuildReply / ParseFetched (go-message/mail)
  sentfolder.go                    SPECIAL-USE → fallback → override resolution
  imap.go                          IMAPClient: mutex-guarded, dirty-flag reconnect, NOOP keepalive
  smtp.go                          per-send SMTPS / STARTTLS sender (go-smtp + go-sasl)
  tls.go                           shared TLS helpers: SNI resolution (RFC 6066 IP rule), MaxVersion parsing
  mailbox.go                       Mailbox interface + MailboxImpl with SendAndSave / Reply
internal/mcpserver/
  server.go                        mcp.Server + Streamable HTTP at /mcp + /healthz
  auth.go                          bearer-token middleware (constant-time compare)
  tools.go                         8 tool input/output structs + handlers
config.example.json                template for ~/.easymail/config.json
```

## Architectural rules

- **`internal/mcpserver/tools.go` handlers stay thin.** They validate input, translate types, call the `Mailbox` interface. No IMAP/SMTP/MIME logic in tool handlers.
- **`Mailbox` is an interface** (`internal/mailbox/mailbox.go`). Concrete `MailboxImpl` is wired in `cmd/easy-mail-mcp/main.go`. Tool handler tests use a fake — see `internal/mcpserver/tools_test.go`.
- **All v2 IMAP calls live behind `internal/mailbox/imap.go`.** `go-imap/v2` is beta (v2.0.0-beta.8) and may shift. Anyone touching IMAP should keep it isolated to that file so a future API bump is one diff.
- **One long-lived `imapclient.Client` per process,** guarded by `sync.Mutex`. On error → mark dirty → next call redials. SMTP is per-send (short-lived).
- **APPEND uses the exact bytes that went to SMTP.** `MailboxImpl.SendAndSave` builds the MIME once and reuses the buffer for both. Don't re-build for the Sent copy.
- **APPEND failure after successful SMTP is non-fatal.** Set `AppendError` in `SendResult`, log a warning, return success. The email was delivered — the missing Sent copy is a partial degradation, not a tool failure.

## Conventions

These match the sibling project `~/Development/easyoneweb-projects/easy-simple-bot/`:

- **Logging:** stdlib `log` with prefixed lines: `log.Printf("[server]: ...")`, `log.Printf("[mailbox]: ...")`. Do not introduce `log/slog`.
- **Config:** `encoding/json` with env overrides. Do not introduce Viper or YAML.
- **HTTP:** `net/http.ServeMux` (only two routes). Do not introduce chi/gin/echo.
- **No emojis** in code, comments, or commit messages.
- **Comments:** default to none. Only add a comment for non-obvious *why* — a hidden constraint or an unexpected behavior. Never narrate what code does.

## MCP SDK quirks

- `jsonschema` struct tags are **free-text descriptions only**. The SDK's `jsonschema-go` rejects `WORD=` prefix syntax: tags like `jsonschema:"required"` or `jsonschema:"description=..."` will panic at `mcp.AddTool`. Use plain text: `jsonschema:"Folder name; default INBOX"`.
- Required-vs-optional is derived from `omitempty` in the `json` tag. Fields without `omitempty` become required in the schema.
- Runtime validation (empty `To`, missing UID, etc.) lives in the handler — the schema only enforces presence/type.
- Tool handler signature: `func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error)`. Return `nil` for the first result unless you need to set explicit content blocks.

## Testing notes

- **Unit tests cover:** config loading + validation, MIME build/reply derivation, sent-folder resolution, MCP tool input validation. All run without network access.
- **IMAP/SMTP integration is manual** — see README's "Manual end-to-end test" section. Automated `greenmail`/`mailhog` tests are deferred to 0.2.0.
- **Run `-race` before declaring done.** The IMAP client + NOOP goroutine + handler concurrency means race regressions are plausible.
- Tool handler tests use the `fakeMailbox` in `internal/mcpserver/tools_test.go` — extend it when adding new tools.

## Out of scope for v0.1.0 (do not add without discussion)

- OAuth2 / XOAUTH2 (Gmail, M365)
- Multi-account routing
- IMAP IDLE / push notifications
- Thread reconstruction (JWZ)
- Attachment download (`get_message` returns metadata only)
- Built-in TLS (use a reverse proxy for non-loopback bind)

## Common tasks

**Add a new MCP tool:**
1. Add input/output structs in `internal/mcpserver/tools.go`.
2. Add a method on `Mailbox` interface (`internal/mailbox/mailbox.go`) and implement it on `MailboxImpl`. If it needs IMAP, add the method to `IMAPClient` in `internal/mailbox/imap.go`.
3. Add a handler method on `*Server` and register it via `mcp.AddTool` in `server.go`'s `registerTools`.
4. Add a fake-mailbox test in `tools_test.go` covering input validation.

**Update an IMAP call after `go-imap/v2` API change:**
- Touch only `internal/mailbox/imap.go`. The `Mailbox` interface should stay stable.

**Change config:**
- Add the field to `Config` (and nested `IMAPConfig`/`SMTPConfig`) in `internal/config/config.go`.
- Add an env override in `applyEnvOverrides` (and add the var name to `clearEnv` in `config_test.go`).
- Add a `Validate()` rule if it's required or constrained.
- Update `config.example.json`, the README's config table, and `docs/DEPLOYMENT.md` §4.1 (example), §4.2 (full reference table), §4.3 (env vars).
