# shmail massive overnight backlog

This is the big list for long autonomous runs. Estimates are rough wall-clock implementation + tests + docs; each item is meant to be committed and deployed independently with `gofmt`, `go vet`, `go test ./...`, and CI green. Keep the repo rules in [AGENTS.md](../AGENTS.md): SSH only, no web UI, public keys only, owner-minted single-use 15-minute invites, outbound `From` always authenticated, no secrets in git, colors only in `internal/tui/styles.go`, shared `key.Binding` map, no `design/*.html` commits.

**Explicitly out of scope unless Oliver changes the rules:** Gmail/IMAP linking, self-hosted SMTP/MX, folders/labels, multiple inboxes, attachments UI, IMAP/SMTP access, mail↔chat cross-posting, web UI/landing page/webmail/browser terminal.

## Suggested 6-hour overnight run (≈7.5 h with buffer)

Do these in order; each is independently shippable and leaves the tree green:

1. **Session registry + presence + `ssh who@`** — 60 min. In-memory registry of active SSH sessions keyed by username/fingerprint; `ssh who@shmail.vaultless.dev -p 2222` lists online users, idle state, and chat channels; chat sidebar marks online members. Tests for registry add/remove/cleanup and command output.
2. **Chat mentions + notifications** — 45 min. Highlight `@username` in chat buffers, track unread mentions per channel, show mention count in the channel list, ring the terminal bell/title on new mentions. Tests for mention parsing/highlighting.
3. **Chat FTS5 search** — 75 min. Migration for `chat_message_fts` external-content table + insert/update/delete triggers + backfill; `/search <query>` in chat opens matching messages with snippets. Tests for triggers, escaping, unicode, rebuild.
4. **Channel directory + `/who` + `/whois` + members/modes/bans modal** — 75 min. `/list` lists public channels with topic/member count; `/join` from directory; `/who #chan`, `/whois nick`; a modal showing members with prefixes, topic, modes, bans, invites. Store + TUI tests.
5. **Input history + compose recipient autocomplete** — 60 min. Up/down history in chat input, command palette, and search; compose To/Cc/Bcc suggests known contacts from mail history without changing validation. Tests for cycling/history and autocomplete insertion.
6. **Command mode v2** — 75 min. Add `status`, `raw <thread-id>`, `retry <message-id>`, `contacts`, `rules`, and `--json` output for `search`/`read`/`export`; preserve exit codes and stderr errors. Integration tests against the test SSH server.
7. **Chat export + demo seed + docs/media** — 60 min. `/export [#channel]` or `ssh ... "chat export #channel"`; `SHMAIL_SEED_DEMO` seeds chat channels/messages; chat screenshots/GIF; update README and Clanker submission packet. Tests for export/seed.

If the run has more time, continue with the **Deep projects** below in priority order; keep the outbound queue worker supervised.

## Deep projects (2–6 h each)

### Chat / IRC-style

- [x] **Direct messages / query buffers** — 2–3 h. `/msg <nick> <text>`, `/query <nick>`, per-pair DM history, unread counts, no channel modes; privacy/moderation tests. New `chat_dms` schema or channel rows with kind.
- [x] **Chat message edit/redact/delete** — 1.5–2 h. Author or op can edit/redact/delete; preserve audit trail; system event; tests for permissions.
- [x] **Chat rate limiting and duplicate suppression** — 1–1.5 h. Per-user messages/minute and repeated-line suppression; friendly errors; tests with fake clock.
- [x] **Chat history pagination** — 1 h. Load older than last 100 on scroll; stable cursor by message id; tests.
- [x] **Chat reply/quote references** — 1 h. `/reply <id> <text>` or selecting a message; render quoted snippet; store reply-to message id.
- [x] **Chat formatting and timestamps** — 45 min. Toggle timestamps, link styling, code spans, `/me` polish; tests.
- [x] **Chat moderation modal** — 1 h. Visual ban/invite lists, `/unban`, `/invite` management, mode help in `/help`. Shipped: `/info` modal selects bans/invites with `j`/`k` and removes with `x`, `/uninvite <nick>` revokes pending invites (op+), and `/help` lists mode and rank help.
- [x] **Chat over SSH command mode** — 1.5 h. `ssh ... "chat list"`, `"chat send #general hi"`, `"chat log #general"`, `"chat who #general"` with plain/JSON output.
- [x] **Chat presence/away/idle** — 1 h. `/away [message]`, idle time from session registry, `/who` shows away; tests.
- [x] **Chat notifications** — 45 min. Terminal bell/title unread count for mentions/DMs; no duplicate bell on poll.
- [x] **Chat export formats** — 45 min. Plain text and JSON export per channel; date/username/prefix/body; tests.

### Email / TUI

- [x] **Search relevance ranking + highlighted matches** — 2–3 h. FTS5 bm25 ordering for free-text queries, match highlighting in list/preview, operator compatibility tests.
- [x] **Saved searches + search history** — 1.5–2 h. Persist recent queries and named saved searches per user; command palette integration; tests.
- [x] **Jump to first unread + message-level unread** — 1.5 h. `n`/`N` or `:first-unread`, per-message read markers, thread unread count consistency; tests. Shipped: migration 25 (`messages.read_at`), `u` toggles the current message in preview, `N`/`:first-unread` scrolls to the first unread message.
- [x] **Compose templates/snippets** — 1.5 h. `:templates` list/add/delete; insert into compose; sanitize; tests.
- [x] **Draft history/versioning** — 1.5–2 h. Keep previous draft snapshots on save, restore/delete; schema + tests.
- [x] **Rules management modal** — 1.5–2 h. View/add/remove allow/block entries without remembering commands; validation; tests.
- [x] **Spam quarantine review** — 2–3 h. Digest/list of spam, release/delete, train ham/spam from TUI; tests.
- [x] **Mbox import** — 3–4 h. `ssh ... "import"` reads mbox from stdin, parses headers/body, dedupes by Message-ID, threads, sanitizes; fixture tests.
- [x] **Message raw/copy polish** — 45 min. Toggle raw/pretty, copy-friendly headers, width-safe rendering.
- [x] **Account sessions/devices** — 2–3 h. `:sessions` lists active SSH sessions and recent key usage; revoke/refresh semantics where possible; tests.
- [x] **Activity filters/search** — 1 h. Filter `:activity` by event type/date/query; tests.
- [x] **Terminal notifications** — 1 h. Bell/title unread counts for mail/mentions; opt-out setting in `:settings`.
- [x] **OSC 8 hyperlinks** — 45 min. Clickable links in preview/chat where terminal supports OSC 8; fallback underline; tests for escaping.
- [x] **Attachment research spike only** — 1–2 h. Document MIME/Resend attachment limits and a design; do not build attachments UI unless rules change. Shipped: [docs/attachments-spike.md](attachments-spike.md) documents Resend send/receive limits, MIME behavior, content-addressed storage, inbound download worker, SSH-stream upload phases, quotas, security, and open decisions; no attachments code or UI was added.

### Reliability / security / ops

- [x] **Persistent outbound send queue worker** — 4–6 h. Background worker drains queued messages, retries with exponential backoff, recovers after crash, avoids double-send, updates delivery state; extensive store + fake-Resend tests; deploy supervised. Migration 23 adds `attempts`, `next_attempt_at`, and `idempotency_key`; the worker runs inside the systemd-supervised server process (startup drain, 5 s ticker, lease recovery, `Idempotency-Key` retries), transient failures stay queued while terminal failures become failed for manual `:retry`, and tests cover store claims/leases, exponential backoff, max-attempt give-up, crash recovery, startup drain, and a lost-response double-send guard.
- [x] **Scheduled send** — 2–3 h. Compose a future UTC time; worker sends when due; cancel/reschedule; depends on queue worker. Migration 24 adds `scheduled_at`; compose `ctrl+g` opens the UTC prompt, `:scheduled` lists/cancels/reschedules, and command mode adds `send --at` plus `schedule list|cancel|reschedule` with `--json`. Rate limits reserve slots in the scheduled send window, the worker finalizes `created_at`/thread activity at send time, transient failures keep retrying, and tests cover store windows/cancel/reschedule locks, backend, worker timing/retries, command mode, and TUI flows.
- [x] **SSH connection rate limiter** — 1–2 h. Throttle repeated auth failures/connections with Wish ratelimiter or custom middleware; tests.
- [x] **Owner audit console** — 1.5–2 h. Global send budget, active sessions, recent account events, suspicious auth failures; read-only modal/command. Shipped: owner-only `:audit` modal and `audit [--json]` command, global recent-events store query, in-memory SSH auth incident ring, tests.
- [x] **Backup/restore tooling** — 2 h. Owner command or documented script for SQLite backup, verify integrity, restore drill; never overwrite backups.
- [x] **Fuzz/property tests** — 2–3 h. Fuzz sanitizer, search parser, chat command parser, webhook signature/payload, mbox import; add CI targets if fast. Native Go fuzz targets cover sanitizer/HTML/search parser, mbox parse, spam scoring, webhook verify, and chat channel normalization; seed corpus runs in `go test ./...`, and `bash scripts/fuzz.sh [duration]` (also a short CI job) runs live fuzzing.
- [x] **Multi-session integration tests** — 2–3 h. Two SSH clients chat, presence, unread, reconnect, poll convergence; race-safe registry. Shipped: real two-client SSH test (`cmd/shmail/multisession_test.go`) covers chat delivery, presence, mention unread badge, read clearing, reconnect, and persisted history; `internal/presence/concurrency_test.go` exercises concurrent registry operations.
- [x] **Deploy/release script** — 1–2 h. Makefile or script: test, vet, Linux build, backup, deploy, verify migration/listeners/webhook; release artifact.
- [x] **Config validation/docs** — 1 h. Every env var documented in `.env.example`/README; startup validation tests. Shipped: README env table, trimmed/prefix-validated Resend secrets, negative budget and port-zero tests.
- [x] **Migration/backup drill docs** — 1 h. Runbook for rolling back a bad migration, restoring DB, checking FTS/chat indexes.

### SSH-native / unconventional

- [x] **`ssh status@`** — 1 h. Read-only health/mailbox summary/send budget over SSH; key auth policy explicit.
- [x] **`ssh help@`** — 45 min. Interactive/manual-style command reference over SSH.
- [x] **SSH command-mode chat** — 1.5 h. `chat list/send/log/who` with JSON; shares chat backend.
- [x] **`ssh finger@`/`whois@`** — 1 h. Public-safe user/channel presence directory with privacy settings.
- [ ] **Guest/read-only demo access** — 3–4 h + product decision. Needed for Clanker tryability, but must not bypass invite/single-use rules; requires Oliver approval and a documented security model. Proposal drafted: [docs/guest-demo.md](guest-demo.md) compares reviewer invites, a synthetic read-only `demo@` endpoint, and guest accounts; awaiting Oliver's decision, no code added.
- [ ] **SSH session sharing/pair mode** — 4+ h. Experimental; likely out of scope unless product decision.

### Ship / demo / docs

- [x] **Chat screenshots + GIF** — 1 h. Use `cmd/uilab` or live demo data; add chat states to uilab. Shipped: [docs/demo-chat.gif](demo-chat.gif) recorded with VHS from `cmd/uilab -state chat` (tape in [docs/demo-chat.tape](demo-chat.tape)), and [docs/screenshots/chat.png](screenshots/chat.png).
- [x] **README + Clanker packet refresh** — 1 h. Document chat, command mode, FTS search, mbox export, demo links, invite caveat.
- [x] **CHANGELOG/release notes** — 45 min. Human-readable per-commit/release summary. Shipped: [CHANGELOG.md](../CHANGELOG.md) covering mail, chat, accounts, endpoints, operations, and docs.
- [x] **Accessibility/theme contrast pass** — 1 h. Check dark/light palette, small terminals, color-only signals. Shipped: refined dark/light palette to WCAG AA, contrast tests for text/selected/borders/code/logo, `!` prefixes on all error lines, chat/audit layout tests across 60×20–140×40, and non-color cue tests.
- [x] **Demo seed expansion** — 1 h. `SHMAIL_SEED_DEMO` seeds mail + chat channels/messages/users for screenshots/tests.
- [x] **Architecture docs refresh** — 1 h. Update `docs/plan.md`/`AGENTS.md`/repo layout for chat, FTS, command mode, mbox, migrations.

## Guardrails for an unattended run

- One feature per commit; run `gofmt -l .`, `go vet ./...`, `go test ./... -count=1`, and shuffled tests before every push.
- Deploy only after green CI; back up DB + binary first; verify migration count, listeners, webhook 405/401, and live smoke checks.
- Never touch secrets or `/root/shmail/.env`; never commit `.env`, `design/*.html`, or credentials.
- Do not weaken/delete tests; add tests for every behavior and permission edge case.
- Keep `register@`/`recover@` interactive; command mode only for registered accounts.
- Chat is self-contained: no external IRC protocol/network and no mail↔chat cross-posting.
- If a deploy or migration fails, stop deploying and restore from the newest backup rather than stacking risky changes.
