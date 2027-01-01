# Attachments research spike (design only)

Status: research and design spike only. Attachments UI is explicitly deferred in [AGENTS.md](../AGENTS.md); do not implement it without a product-rule change. This document records the MIME/Resend constraints and a design that fits shmail's SSH-only, SQLite, 2 GB / 16 GB Nest deployment.

Researched 2027-01-01 against Resend's docs:
- [Send attachments](https://resend.com/docs/dashboard/emails/attachments)
- [Unsupported attachment types](https://resend.com/docs/knowledge-base/what-attachment-types-are-not-supported)
- [Process receiving attachments](https://resend.com/docs/dashboard/receiving/attachments)
- [List received email attachments](https://resend.com/docs/api-reference/emails/list-received-email-attachments)
- [Retrieve received email attachment](https://resend.com/docs/api-reference/emails/retrieve-received-email-attachment)
- [Retrieve received email](https://resend.com/docs/api-reference/emails/retrieve-received-email)

## Resend limits and API facts

### Sending

- Attachments are passed to `POST /emails` as an array of `{ filename, content }` or `{ filename, path }`. `content` is Base64-encoded file content; `path` is a remote URL Resend fetches. shmail should use `content` only, never `path`, because a user-supplied URL would make Resend fetch arbitrary remote resources.
- **40 MB maximum per email, including attachments after Base64 encoding.** Base64 expands bytes by roughly 4/3, so the decoded attachment budget is below 30 MB in practice; shmail should pick a lower app-level cap.
- Resend does not support attachments on its batch endpoint (shmail does not use batch sends, so this is not a blocker).
- Resend rejects a long list of executable/script extensions on **send** (for example `.exe`, `.bat`, `.cmd`, `.js`, `.ps1`, `.vbs`, `.msi`, `.scr`, `.lnk`, `.reg`, `.sys`, and many others). **Receiving is unrestricted**; the restriction only applies to sending. shmail should reject the same extension set before queueing so failures are immediate and clear.
- Resend documents no separate per-attachment count limit; practical limits are the 40 MB encoded total and shmail's own quotas. Plan for a small count cap (for example 10) to keep the TUI and JSON payloads sane.
- Sent and received email share the free plan's 100/day and 3,000/month quota. An email with attachments is still one email for quota purposes (a send with multiple recipients counts once per recipient); verify in the Resend dashboard when implementing. shmail's existing per-user (10/day, 3/min) and global (60/day) send limits stay unchanged.

### Receiving

- The `email.received` webhook payload includes attachment **metadata only** (in the event's `data.attachments`): `id`, `filename`, `content_type`, `content_disposition`, and `content_id` for inline images. It does **not** include bytes.
- The server must call the Attachments API after the webhook:
  - `GET /emails/receiving/:email_id/attachments` returns `data[]` with `id`, `filename`, `size`, `content_type`, `content_disposition`, `content_id`, `download_url`, and `expires_at`.
  - `GET /emails/receiving/:email_id/attachments/:attachment_id` retrieves one attachment's metadata and download URL.
  - The `download_url` is valid for **1 hour**; after that, call the Attachments API again for a fresh URL.
- `GET /emails/receiving/:email_id` retrieves the received email body. With `html_format=data_uri` (default) inline images appear as base64 `data:` URIs in HTML; with `html_format=cid` they keep `cid:` references matching each attachment's `content_id`. Emails whose inlined HTML would exceed 100 MB are always returned with `cid` references and `html_format: "cid"`.
- Resend's free plan log retention is 30 days (per [docs/plan.md](plan.md)); do not assume a Resend attachment can be fetched months later. If shmail wants attachments to behave like part of the mailbox, bytes must be stored at ingest or while the Resend copy is still retained.
- Webhook handling is currently idempotent by `email_id` and fetches the body synchronously before storing. Attachment downloads add latency and failure modes; keep the webhook fast and move downloads to a bounded background worker.

## MIME model

Attachments arrive in standard MIME structures:

- `multipart/mixed` for a body plus attachments; the first part is usually `text/plain` or `multipart/alternative` (`text/plain` + `text/html`), followed by attachment parts.
- Inline images use `multipart/related` with `Content-ID: <img001>` and `Content-Disposition: inline`; regular attachments use `Content-Disposition: attachment; filename="..."`.
- Filenames can be encoded with RFC 2047 or RFC 2231 (`filename*=UTF-8''...`), and may contain path separators, control characters, or very long Unicode strings. Treat them as untrusted display labels: sanitize control characters, strip directory components, cap length (for example 200 runes), and keep the original bytes' SHA-256 for integrity.
- Content-Type is a hint, not a security boundary. Never execute, render, or inline HTML from attachments in the TUI; display metadata only. Default unknown types to `application/octet-stream`.

## Proposed design for shmail

### Storage and schema (future migration 26)

Do not put attachment bytes in SQLite rows. A 25 MB attachment would bloat WAL, slow backups, and make `VACUUM`/queries heavy. Use a content-addressed file store next to the database:

```
<data dir>/attachments/<sha256[0:2]>/<sha256>
```

A future migration adds metadata only:

```sql
CREATE TABLE message_attachments (
  id                    INTEGER PRIMARY KEY,
  message_id            INTEGER NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
  user_id               INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  direction             TEXT NOT NULL CHECK(direction IN ('in','out')),
  filename              TEXT NOT NULL,
  content_type          TEXT NOT NULL DEFAULT 'application/octet-stream',
  content_disposition   TEXT NOT NULL DEFAULT 'attachment',
  content_id            TEXT NOT NULL DEFAULT '',
  size                  INTEGER NOT NULL DEFAULT 0,
  sha256                TEXT NOT NULL DEFAULT '',
  storage_path          TEXT NOT NULL DEFAULT '',
  resend_attachment_id  TEXT NOT NULL DEFAULT '',
  status                TEXT NOT NULL DEFAULT 'pending'
                        CHECK(status IN ('pending','stored','failed','skipped')),
  error_text            TEXT NOT NULL DEFAULT '',
  created_at            INTEGER NOT NULL
);
CREATE INDEX idx_message_attachments_message ON message_attachments(message_id, id);
CREATE INDEX idx_message_attachments_user ON message_attachments(user_id, created_at);
CREATE INDEX idx_message_attachments_sha ON message_attachments(sha256);
```

- Files are written atomically (temp file + rename), deduplicated by SHA-256, and only deleted when no metadata row references the hash. Deleting a thread/user removes its rows and unreferenced blobs.
- `storage_path` stores the hash or relative path, never an absolute user-controlled path.
- Backups: `scripts/backup-remote.sh` must include the attachments directory (or a tar alongside the SQLite backup) when attachments ship; restore must restore both. The runbook and migration drill need an attachment-integrity check (hash each stored blob).
- Quotas are required on a 16 GB container: for example 100 MB per user and 2 GB globally (configurable via future env vars), plus a per-attachment cap (for example 20 MB decoded) and a per-message count cap (for example 10). On ingest, if a quota or cap would be exceeded, keep the metadata row with `status='skipped'` and a clear reason instead of failing the whole email.

### Inbound flow

1. Webhook verifies Svix, dedupes by `email_id`, fetches the received email body, stores the message as today, and records attachment metadata from the webhook payload.
2. Enqueue a background download job (same worker pattern as the outbound queue, bounded concurrency, retry with backoff). The worker calls the Attachments API, validates `download_url` is `https` and comes from the Resend API response, downloads with a timeout and a hard size limit (using `io.LimitReader`), hashes the bytes, checks quota, stores the blob, and marks the row `stored`.
3. If download fails transiently, keep `status='pending'` and retry while the Resend copy is retained (30 days); if it fails permanently or the email is too large, mark `failed`/`skipped` and show that in the attachment list. Never block the webhook on downloads.
4. The text conversion for the message body should append a plain-text attachment summary such as `[attachment: report.pdf, 1.2 MB, application/pdf]` so search/preview and mbox readers know something was attached. Do not inline base64 into `body_text`.
5. Inline images (`content_disposition=inline`, `content_id`) are stored as attachments too, with their `content_id`; the TUI does not render them.

### Outbound flow

The SSH client cannot expose its local filesystem to the server, so the server cannot open a path from the user's laptop. Upload must travel over the SSH stream:

- **Phase 1 (command mode, single attachment):** add `send --attach <filename>` where stdin is the raw file bytes and the body comes from `--body <text>` (or `--body-file` is impossible server-side; use `--body`). Reject if both body-on-stdin and `--attach` are used ambiguously. This covers the common "attach one file" case without new staging state.
- **Phase 2 (staged uploads / multiple attachments):** add `attachment upload <filename>` (stdin bytes → returns an attachment id and metadata), then `send --attachment <id>` (repeatable), and TUI `:attach <id>`/`:detach <id>` in compose. Staged uploads expire after a short TTL (for example 1 hour) if not referenced by a draft/scheduled/sent message, and count against the user's quota while staged. This supports multiple attachments, drafts, templates, and scheduled sends cleanly.
- **Validation before queueing:** enforce filename sanitization, the Resend unsupported-extension list (case-insensitive), decoded size cap, count cap, and per-user/global attachment quota. Base64-encode only when building the Resend request; store raw bytes. Attachments are part of the message snapshot, so retries with the same `Idempotency-Key` send the same bytes.
- **Queue worker:** `internal/resend.Send` gains an optional `Attachments` slice; the worker loads blobs from storage, builds the JSON request, and sends. A missing/corrupt blob is a terminal failure with a clear error. Scheduled sends reserve quota/rate-limit slots as today; cancellation/reschedule leaves attachment rows attached to the message until deletion/cleanup.
- **Command mode:** `attachments <thread-id> [--json]` lists metadata and ids; `attachment <id>` streams raw bytes to stdout (binary-safe; users redirect to a file, for example `ssh oliver@... "attachment 12" > report.pdf`); `--json` includes metadata but never bytes. Interactive TUI shows metadata and the exact command to download; it never tries to save binary through the terminal UI.
- **Mbox export/import:** once attachments exist, `export` should optionally emit MIME multipart (or keep text-only by default and document that attachments are omitted) so exported mail is faithful. `import` should parse MIME attachments, store blobs, and preserve metadata; treat this as a follow-up after the core inbound/outbound path.

### TUI UX (future, after rules change)

- Preview footer lists attachments: `attach: report.pdf (1.2 MB, application/pdf) · ssh oliver@... "attachment 12" > report.pdf`. Keep it to one or two lines and truncate with ansi-safe width handling.
- Compose shows staged attachments and accepts `:attach <id>` / `:detach <id>` (or a modal picker); no local file picker because the server cannot read the client's disk.
- No attachment bytes are ever written to the terminal in the interactive TUI; downloads happen through command mode redirection. This preserves SSH-only, keeps the TUI responsive, and avoids terminal escape/binary corruption.
- Errors (blocked extension, too large, quota exceeded, expired staged upload) are shown as normal `! ...` error lines.

### Security and operational rules

- Never use Resend's `path` send parameter; never fetch a user-supplied URL.
- Sanitize filenames and headers; cap lengths; store bytes as opaque blobs; never render HTML/active content; never execute attachments.
- Restrict inbound download URLs to the Resend API response, require `https`, limit redirects and response size, use timeouts, and hash-verify before exposing.
- No virus scanning in the spike; document that attachments are untrusted and block executable extensions on send (matching Resend). Add a warning in help/docs.
- Keep attachment storage out of SQLite and out of TUI memory; stream upload/download where possible. On the 2 GB Nest container, avoid loading multiple 20 MB files concurrently; the worker should process one or two at a time.
- Rate limits and send budgets stay unchanged; add per-user attachment upload/storage limits. Attachment failures must not break webhook idempotency or cause duplicate messages.

## Phased implementation estimate (only if rules change)

1. **Schema + storage + inbound metadata/download worker** — 3–4 h. Migration, content-addressed store, quota checks, worker with retries, webhook metadata capture, tests with fake Resend attachment fixtures.
2. **Outbound single attachment over command mode** — 2–3 h. `send --attach` with `--body`, validation, queue/retry support, tests for extension blocking/size caps/retries.
3. **Command-mode listing/download + TUI metadata** — 1–2 h. `attachments`/`attachment <id>` streaming, preview footer, help/docs/tests.
4. **Staged uploads, multiple attachments, compose/drafts/templates/scheduled integration** — 3–4 h. TTL cleanup, quota accounting, TUI picker, draft/scheduled snapshot tests.
5. **MIME mbox export/import fidelity** — 2–3 h. Multipart export/import round-trip, attachment dedupe, tests.
6. **Backup/restore/runbook updates** — 1 h. Include attachments directory, integrity check, restore drill.

Total: roughly 12–17 h, so it should not be attempted in the remaining ship window.

## Open questions / decisions for Oliver

- Should shmail store inbound attachment bytes at ingest (recommended for mailbox fidelity; costs disk/backup) or fetch on demand from Resend while the 30-day log exists (cheaper, but attachments disappear after retention)? A hybrid (store small files, lazy-fetch larger ones) is possible but adds complexity.
- What are the per-user/global storage quotas and max attachment size on the 16 GB Nest container? Recommended starting point: 20 MB per attachment, 10 attachments per message, 100 MB per user, 2 GB global.
- Should outbound attachments be phase 1 single-stdin only, or should staged uploads/multiple attachments land together? Single-stdin is much smaller and matches command-mode use; staged uploads are needed for a real compose UI.
- Do we need mbox fidelity for attachments at launch, or can text-only mbox export be documented as lossy for attachments?
- Is malware scanning required? Resend blocks many executable extensions on send; inbound can carry any type, and shmail should at minimum never execute/render content and warn users.
- Confirm Resend quota accounting for attachment emails and any inbound attachment size limit on the current plan before implementation.

## Non-goals

- No web UI, download page, browser upload, or CDN links (SSH only).
- No attachments UI unless the deferred-attachments rule is changed.
- No attachment support in chat.
- No remote `path` attachments on send and no arbitrary URL fetching on inbound beyond Resend's API-provided download URL.
- No inline image rendering in the TUI.
