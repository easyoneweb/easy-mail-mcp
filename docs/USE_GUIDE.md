# USE_GUIDE.md

Guide for **coding agents** (Claude Code, Cursor, etc.) using the `easy-mail-mcp` MCP server.

This document describes the eight tools the server exposes, their input/output contracts, the canonical flows you should follow, and the failure modes you must handle. It assumes the server is already running and reachable; for setup see [DEPLOYMENT.md](DEPLOYMENT.md).

---

## 1. Server identity

- Server name: `easy-mail-mcp`
- Version: `0.1.0`
- Transport: **Streamable HTTP** at `POST /mcp`.
- Health probe: `GET /healthz` returns `{"status":"ok","version":"0.1.0","imap_connected":bool}` with no auth.
- Auth: `Authorization: Bearer <mcp_token>` is required for `/mcp` unless the server is bound to loopback **and** `mcp_token` is empty (dev only).
- The server fronts **one** mailbox. There is no per-tool account routing — the configured `from` address is the agent's identity for every send and reply.

---

## 2. The mental model

Email is *the inbox of a teammate who happens to be a coding agent*. Typical flow:

1. Someone emails the agent's address with a task, question, or report.
2. The agent reads the message, correlates with the local repo (`git log`, files, tests), and decides what to do.
3. The agent replies (or sends a fresh message) using `reply_message` / `send_message`. A copy lands in the server's Sent folder so the human sees both sides of the thread in their normal mail client.

You should **always reply to a task email** before declaring the work done — the requester is watching their inbox, not the agent's logs.

### What the server does for you

- Threads replies correctly (`In-Reply-To` + `References` derived from the original).
- Re-prefixes the subject (`Re:`) once, never `Re: Re: Re:`.
- Removes the agent's own address from the recipient list on `reply_all`.
- Saves a copy of every outgoing message to the IMAP Sent folder (auto-detected via SPECIAL-USE; see §6.4).
- Generates a `Message-ID` using the domain of the configured `from` address.

### What the server does **not** do

- No OAuth2 / XOAUTH2 — IMAP/SMTP password auth only.
- No multi-account routing — one mailbox per server.
- No IMAP IDLE / push — you must poll `list_messages` to check for new mail.
- No thread reconstruction (JWZ) — `list_messages` returns flat summaries; correlate threads yourself via `Message-ID` / `In-Reply-To` / `References`.
- No attachment download — `get_message` returns attachment **metadata only** (filename, MIME type, size). Body content for attachments is not retrievable in v0.1.0.
- No UIDVALIDITY tracking — UIDs are valid only as long as the folder is not rebuilt server-side. Treat UIDs as short-lived handles within a single session, not durable identifiers.
- No built-in TLS for the MCP HTTP transport — that's the deployer's problem.

---

## 3. Tool reference

All tools live under the `easy-mail-mcp` server. Names below are the exact tool names registered with MCP.

### 3.1 `list_messages` — recent summaries from a folder

**Use when:** polling the inbox, checking unread, browsing recent traffic.

**Input:**

| Field | Type | Default | Notes |
|---|---|---|---|
| `folder` | string | `INBOX` | Folder name (case-sensitive). Use `list_folders` to discover. |
| `unread_only` | bool | `false` | Only messages without `\Seen`. |
| `since` | string | (none) | RFC3339 lower bound on the `Date` header. |
| `from` | string | (none) | Substring match on `From` header. |
| `subject_contains` | string | (none) | Substring match on `Subject`. |
| `limit` | int | 50 | Max results. Hard cap 200. |
| `offset` | int | 0 | Skip N most-recent results (for pagination). |

**Output:** `{messages: MessageSummary[], total: int}`

`MessageSummary` fields: `uid`, `folder`, `from`, `to[]`, `subject`, `date` (RFC3339 UTC), `flags[]`, `snippet`, `has_attachments`, `size_bytes`.

**Notes:**
- Results are sorted newest-first.
- `snippet` is the first ~200 chars of the text body, whitespace-collapsed. Use it for triage; call `get_message` for the full body.
- The `uid` is a string — don't parse it as an integer. Pass it back verbatim to other tools.

### 3.2 `get_message` — full message by UID

**Use when:** you've picked a UID from `list_messages` and need the full body, headers, or attachment list.

**Input:**

| Field | Type | Default | Notes |
|---|---|---|---|
| `uid` | string | — | Required. UID from a prior list/search. |
| `folder` | string | `INBOX` | Folder the UID belongs to. UIDs are folder-scoped. |
| `include_body` | bool | `true` | Include the `text/plain` body. |
| `include_html` | bool | `false` | Include the `text/html` body. Often noisy; prefer text. |

**Output:** `FullMessage` — everything in `MessageSummary` plus:

- `headers`: map of common headers (`From`, `To`, `Cc`, `Reply-To`, `Subject`, `Date`, `Message-ID`, `In-Reply-To`, `References`).
- `text_body`, `html_body` (gated by the include flags).
- `attachments[]`: `{part_id, filename, mime_type, size_bytes}` — metadata only.
- `message_id`, `references[]`, `in_reply_to`, `reply_to[]`, `cc[]`.

**Notes:**
- Always pass `folder` if the UID came from a non-INBOX list. UIDs are not globally unique.
- If you intend to reply, you do **not** need `include_html`; `reply_message` fetches and threads on its own.

### 3.3 `search_messages` — server-side IMAP search

**Use when:** filtering by date range, sender, recipient, subject, or body substring across more results than `list_messages` would surface.

**Input:**

| Field | Type | Notes |
|---|---|---|
| `folder` | string | Default `INBOX`. |
| `since` | string | RFC3339. |
| `before` | string | RFC3339. |
| `from` | string | Substring on `From`. |
| `to` | string | Substring on `To`. |
| `subject` | string | Substring on `Subject`. |
| `body` | string | Substring in body. Slow on large mailboxes — IMAP servers may scan everything. |
| `limit` | int | Max results. |

**Output:** Same shape as `list_messages`: `{messages, total}`.

**Notes:**
- Prefer `list_messages` with `subject_contains` / `from` for recent inbox triage; reserve `search_messages` for date-bounded lookups or full-text body searches.
- IMAP search semantics differ subtly between servers (Gmail vs. Dovecot vs. M365). When in doubt, narrow with `since`/`before` first.

### 3.4 `mark_read` and `mark_unread` — toggle `\Seen`

**Input:** `{uids: string[], folder?: string}` (folder default `INBOX`).
**Output:** `{updated: int}` — how many UIDs the server actually flagged.

**Notes:**
- `uids` is required and must be non-empty.
- `updated` may be less than `len(uids)` if some UIDs no longer exist (e.g. moved/deleted).
- Marking read is a courtesy to the human — do it after you've actually processed and acted on a message, not on first read.

### 3.5 `list_folders` — discover folders

**Input:** none.
**Output:** `{folders: [{name, delimiter, special_use[]}]}`

**Notes:**
- `special_use` is the IMAP SPECIAL-USE attribute list (`\Sent`, `\Drafts`, `\Trash`, `\Junk`, `\All`, `\Archive`, `\Important`, `\Flagged`).
- Folder names are server-specific (`Sent`, `Sent Items`, `[Gmail]/Sent Mail`, `INBOX.Sent`). Always pass the exact `name` from this tool to other tools — don't guess.
- The agent does not need to call this for `send`/`reply` — the server resolves the Sent folder automatically.

### 3.6 `send_message` — send a new email

**Use when:** initiating a new thread (status report, cold question, summary). For replies, use `reply_message` instead — it preserves threading.

**Input:**

| Field | Type | Required | Notes |
|---|---|---|---|
| `to` | string[] | yes | Each entry is RFC 5322: `"name@host"` or `"Name <name@host>"`. |
| `cc` | string[] | no | |
| `bcc` | string[] | no | Stripped from the saved Sent copy on most servers. |
| `subject` | string | yes | |
| `text_body` | string | one of | At least one of `text_body` / `html_body`. |
| `html_body` | string | one of | |
| `attachments` | object[] | no | `{filename, mime_type, content_base64}`. |
| `save_to_sent` | bool | no | Default `true`. Set false for transient one-offs. |

**Output:** `SendResult`

| Field | Notes |
|---|---|
| `message_id` | The `Message-ID` the server generated. Save this if you may need to thread on it later. |
| `saved_to_sent` | `true` only if APPEND succeeded. |
| `sent_folder` | The folder name the copy was appended to (e.g. `Sent`, `[Gmail]/Sent Mail`). |
| `append_error` | Non-empty if the SMTP send succeeded but APPEND failed. **The email was still delivered.** |

**Notes:**
- The `from` address is fixed by server config and cannot be overridden per-call.
- Provide both `text_body` and `html_body` if you want a multipart/alternative — most clients prefer HTML but accessibility tools and threading-aware clients use text.
- Attachments are passed inline as base64 strings. Keep them small — there is no streaming.
- A non-empty `append_error` is **not** a failure of `send_message`; the recipient got the email, only the local Sent copy is missing. Surface this as a warning, not an error.

### 3.7 `reply_message` — reply to an existing UID

**Use when:** any time you're answering a message that already exists in the mailbox. **Always prefer this over `send_message` for replies** — it handles threading correctly.

**Input:**

| Field | Type | Required | Notes |
|---|---|---|---|
| `in_reply_to_uid` | string | yes | UID of the original. |
| `folder` | string | no | Folder of the original. Default `INBOX`. |
| `text_body` | string | one of | At least one of text/html required. |
| `html_body` | string | one of | |
| `attachments` | object[] | no | Same shape as `send_message`. |
| `include_quoted_original` | bool | no | Default `false`. If true, appends the standard `On <date>, <from> wrote: > ...` quote block. |
| `reply_all` | bool | no | Default `false`. If true, includes original `To` + `Cc` (minus self). |
| `save_to_sent` | bool | no | Default `true`. |

**Output:** Same `SendResult` shape as `send_message`.

**What the server derives automatically — don't try to set these yourself:**
- `To`: from original `Reply-To` if present, else original `From`. With `reply_all`, also adds original `To` + `Cc`, deduped, with the agent's own address removed.
- `Subject`: original subject with a single `Re:` prefix (idempotent — won't double-prefix).
- `In-Reply-To`: original `Message-ID`.
- `References`: original `References` chain + original `Message-ID`, deduped, capped at 10 (keeps the first ref + the most recent 9 per RFC recommendations).

**Notes:**
- If the original message has no derivable recipients (rare, malformed mail), the call returns an error.
- `include_quoted_original=true` is friendly to humans reading on mobile clients that don't show context — turn it on for substantive replies, off for one-line acks.

---

## 4. Canonical flows

### 4.1 The "respond to a task email" loop

```
1. list_folders                                 (once per session, optional)
2. list_messages {folder: "INBOX", unread_only: true, limit: 20}
3. For each candidate UID:
     get_message {uid, folder: "INBOX"}
     -> decide: relevant? actionable?
4. Do the work in the local repo (read/edit/test).
5. reply_message {
     in_reply_to_uid: <uid>,
     text_body: "<your response — what you did, links to commits, caveats>",
     include_quoted_original: true
   }
6. mark_read {uids: [<uid>]}                    (only after the reply lands)
```

**Why mark_read last:** if `reply_message` fails, the human still sees the message as unread and knows to follow up. Marking read first hides the bug.

### 4.2 Sending a status report (no original to reply to)

```
send_message {
  to: ["maintainer@example.com"],
  subject: "Weekly status: ingest pipeline",
  text_body: "...",
  save_to_sent: true
}
```

### 4.3 Searching for context

If a teammate references "the email I sent last Tuesday about the migration":

```
search_messages {
  from: "teammate@example.com",
  subject: "migration",
  since: "2026-04-20T00:00:00Z",
  before: "2026-04-23T00:00:00Z",
  limit: 10
}
-> pick the right uid -> get_message
```

### 4.4 Threading a follow-up to your own previous send

The cleanest approach: find your prior message in the Sent folder via `list_messages` (the saved copy lives there), then call `reply_message` against that UID with `reply_all=true` to keep the original recipient list. Note that the Sent folder name varies (`Sent`, `[Gmail]/Sent Mail`, `INBOX.Sent`) — call `list_folders` and pick the entry whose `special_use` contains `\Sent`.

---

## 5. Error handling

All tool errors come back as MCP tool errors (the call failed). Common causes:

| Error message | Meaning | What to do |
|---|---|---|
| `uid is required` | Empty `uid` on `get_message`. | Pass a real UID from a prior list. |
| `to is required` | Empty `to` on `send_message`. | Provide at least one recipient. |
| `text_body or html_body is required` | Neither body set. | Provide at least one. |
| `invalid since: ...` | `since` / `before` not RFC3339. | Format like `2026-04-28T15:00:00Z`. |
| `no recipients derivable from original message` | `reply_message` against a malformed message. | Fall back to `send_message` with explicit `to`. |
| `configured sent_folder "X" not found on server` | Operator misconfigured the override. | Out of agent's control — surface to the human. |
| Generic IMAP / SMTP errors | Connectivity hiccup. | Retry once; on second failure surface. |

A `SendResult` with non-empty `append_error` is **not** an error — the email was delivered. Treat it as a warning and continue.

---

## 6. Subtleties worth knowing

### 6.1 UIDs are folder-scoped and short-lived

UID `1234` in `INBOX` is unrelated to UID `1234` in `Sent`. Always pair `uid` with `folder`. Don't store UIDs across sessions — if the server rebuilds a folder, the UIDs change. (v0.2.0 will switch to `{validity}.{uid}` composites; v0.1.0 does not.)

### 6.2 The `from` identity is fixed

You cannot send from a different address than the configured one. If the user asks for that, surface it — it requires server-side config change.

### 6.3 No attachment download

`get_message` lists attachments but doesn't return their bytes. If a teammate emails a patch as an attachment, you cannot apply it via this server in v0.1.0 — ask them to paste it inline or push to a branch.

### 6.4 Sent folder resolution

When a send succeeds, the server picks the Sent folder by:
1. Operator-configured override (`sent_folder` in config).
2. SPECIAL-USE flag `\Sent` reported by the server.
3. Fallback names: `Sent`, `Sent Items`, `Sent Messages`, `[Gmail]/Sent Mail`, `INBOX.Sent`.

If none match, `append_error` will be set. You don't need to handle this — it's a server config issue.

### 6.5 `bcc` and the saved copy

Most servers strip `Bcc` from the appended Sent copy. If you BCC someone and then re-read your own Sent message, expect the BCC line to be gone. The actual recipient still received it.

### 6.6 Polling cadence

There is no push. If you're watching for a reply, poll `list_messages {unread_only: true}` at human-scale intervals (every 1–5 minutes) — the IMAP server is not a websocket. Aggressive polling burns rate limits on shared providers.

### 6.7 HTML bodies

`include_html=true` returns raw HTML — there is no sanitization, no rendering. For reading comprehension, prefer `text_body`. Use `html_body` only when the text body is missing or stripped.

---

## 7. Quick reference: tool ↔ field cheat sheet

| Tool | Required | Optional |
|---|---|---|
| `list_messages` | (none) | folder, unread_only, since, from, subject_contains, limit, offset |
| `get_message` | uid | folder, include_body, include_html |
| `search_messages` | (none) | folder, since, before, from, to, subject, body, limit |
| `mark_read` | uids | folder |
| `mark_unread` | uids | folder |
| `list_folders` | (none) | (none) |
| `send_message` | to, subject, (text_body OR html_body) | cc, bcc, attachments, save_to_sent |
| `reply_message` | in_reply_to_uid, (text_body OR html_body) | folder, attachments, include_quoted_original, reply_all, save_to_sent |
