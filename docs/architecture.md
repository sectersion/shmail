# shmail architecture

This is the current map of the codebase and runtime. For product scope and non-goals see [plan.md](plan.md); for shipped state see [../AGENTS.md](../AGENTS.md) and [roadmap.md](roadmap.md).

## Runtime topology

```
SSH client (:2222, IPv6)
  -> Wish v2 server (public-key auth only)
     -> register@ / recover@        interactive Bubble Tea wizards
     -> <user>@ (no command)        interactive Bubble Tea TUI
     -> <user>@ "command ..."       non-interactive command mode
     -> who@ / finger@ / whois@ / status@ / help@   public read-only endpoints (any key)

Resend email.received webhook
  -> Nest domain proxy (TLS)
  -> private listener 10.60.5.8:8789 /webhooks/resend
  -> Svix verify -> dedupe -> fetch body -> spam/blocklist -> SQLite
```

The only HTTP route is `/webhooks/resend`. Everything users touch is SSH. The binary is a single static Linux process under `shmail.service`; SQLite and the SSH host key live next to `SHMAIL_DB`.

## Packages

| Package | Responsibility |
| --- | --- |
| `cmd/shmail` | Env config, wiring, SSH session routing, command mode, public endpoints, demo seeding, webhook server |
| `cmd/uilab` | Local fake-data Bubble Tea harness for screenshots and manual UI checks |
| `internal/config` | Environment parsing and validation; host key path derived from the DB directory |
| `internal/ssh` | Wish server, public-key auth against fingerprints, register/recover and public endpoint routing, PTY command middleware |
| `internal/store` | Pure-Go SQLite, embedded migrations, all queries (mail, chat, search, templates, draft revisions, account events) |
| `internal/tui` | Bubble Tea models: inbox, preview, compose, drafts, search, chat, modals, settings, sessions, notifications, links |
| `internal/mail` | Address validation/formatting, threading helpers, sanitizer, invite codes, subject normalization |
| `internal/mbox` | mbox parsing/serialization with mboxrd-style `From ` escaping |
| `internal/mention` | `@username` parsing and highlighting helpers |
| `internal/presence` | In-memory registry of live SSH sessions: idle/away/channel state and revocation callbacks |
| `internal/spam` | Local heuristics, SPF/DKIM/DMARC signals, sender bursts, Bayesian learner |
| `internal/resend` | Outbound send, received-message fetch, Svix signature verification |
| `internal/webhook` | `email.received` and delivery-event HTTP handler (the only HTTP surface) |

## Auth and session boundaries

- `register@`, `recover@`, `who@`, `finger@`, `whois@`, `status@`, and `help@` accept any public key; the handshake still proves possession. Every other username must present a key whose SHA-256 fingerprint is enrolled on that account. First-owner bootstrap (empty invite code on an empty database) is limited to loopback connections; remote setup requires the owner account to exist already.
- Password and keyboard-interactive auth are always refused. Only public keys and fingerprints are stored. Auth-success accounting and key last-used timestamps are recorded in session middleware only after SSH verifies the key signature, so unsigned public-key queries cannot reset the failure limiter or spoof last-used times.
- `who@`, `finger@`, `whois@`, `status@`, and `help@` are read-only. `status@` adds account mailbox and send-limit details only when the offered key is enrolled. `who@`, `finger@`, and `whois@` user lookups respect `users.directory_visible`; `whois@` channel lookups expose only public channels and never DMs, invites, or keys.
- The authenticated account determines the outbound `From` address. Display name and signature are user settings; the address is never client-supplied. Outbound subjects, display names, and bodies are sanitized before storage/sending.
- Live sessions are tracked in `internal/presence` for `who@`, chat online/idle/away markers, and `:sessions`. Revoking another session invokes its disconnect callback; removing a key revokes sessions using that fingerprint, recovery/account deletion revokes affected sessions, and command-mode sessions are revocable too. The registry is process-local and resets on restart. Away text is sanitized at write time and capped.
- Outbound rate limits: 10 recipients/day and 3 messages/min per user plus a global `SHMAIL_DAILY_SEND_BUDGET` (default 60 recipients/day), with at most 10 recipients per message. Daily/global budgets count recipient fan-out; inbound and outbound share Resend's free quota.
- The owner-only read-only audit snapshot (`:audit` / `audit [--json]`) combines `SendUsage` for the global budget, `presence.List` for every live session, `ListRecentAccountEvents` across all accounts, and a bounded in-memory ring of suspicious SSH auth/connection incidents (`internal/ssh/audit.go`, reset on restart). It never mutates mail, accounts, or sessions.
- SSH abuse protection: per-IP connection limit (30/minute) and a temporary 10-minute block after 8 failed authentication attempts within 5 minutes, enforced before and during the SSH handshake. Limiter state is in memory and resets on restart.
- Recovery codes are shown once and stored only as SHA-256 hashes. Invites are single-use with a 15-minute TTL and owner-only minting.

## Data model

SQLite runs in WAL mode with foreign keys enabled. Migrations are numbered SQL files in `internal/store/migrations/` embedded in the binary and applied at startup. There are 25 migrations; `internal/store/store_test.go` asserts the applied count.

Core tables:

- `users` — username, owner flag, settings (display name, signature, timezone, theme, `notifications` opt-out, `directory_visible` opt-out), timestamps.
- `ssh_keys` — public key, type, fingerprint, label, added/last-used timestamps.
- `invites`, `recovery_codes`, `account_events` — registration, recovery, and the security activity log.
- `threads`, `messages` — one timeline per account; inbound and outbound messages, threading headers, delivery state/error, spam score/reason, raw message, Resend id (unique when present), plus outbound queue fields (`attempts`, `next_attempt_at`, `idempotency_key`, `scheduled_at`) and per-message read markers (`read_at`; outbound and spam mail are stored read).
- `drafts`, `draft_revisions` — saved compose drafts and immutable snapshots for history/restore.
- `allowed_senders`, `blocked_senders`, `spam_tokens`, `spam_feedback` — rules and per-user Bayesian state.
- `search_history`, `saved_searches`, `compose_templates` — persisted query history, named searches, and reusable compose bodies.
- `chat_channels`, `chat_members`, `chat_messages`, `chat_bans`, `chat_invites`, `chat_message_audit` — self-contained channels and DMs, ranks, modes, membership, messages, bans/invites, and append-only edit/delete audit.
- `message_fts` and `chat_message_fts` — external-content FTS5 indexes kept in sync by insert/update/delete triggers.

## Mail flow

**Outbound:** TUI compose/reply or command-mode `send` validates addresses and content, applies the user's signature, checks per-user and global limits, and inserts a queued message with a stable `Idempotency-Key` and a short grace window. The interactive path leases the row (`StartOutboundAttempt`) and calls Resend immediately. Transient failures (network, 5xx, 429) stay queued with exponential backoff (`30s` doubling to `30m`, six attempts) and are drained by the background worker (`cmd/shmail/outbound.go`) on startup and every 5 seconds; permanent failures (quota, auth, validation) become `failed` with a friendly error for manual `:retry`/`retry <message-id>`, which rotates the idempotency key. Claims increment `attempts` and lease `next_attempt_at` so a crashed worker's row is recovered after the lease expires; retries reuse the same idempotency key so Resend deduplicates a send whose response was lost. Delivery events update the delivery state. Scheduled sends use the same queue with `scheduled_at` and a future `next_attempt_at`: reservation checks rate limits in the scheduled send window, the worker claims and sends them when due, and unattempted scheduled messages can be cancelled or rescheduled (which excludes themselves from the new window's limit check). A scheduled message that fails transiently keeps retrying through the queue; a terminal failure can be retried immediately with `:retry`/`retry`, which clears `scheduled_at`.

**Inbound:** Resend POSTs `email.received` to `/webhooks/resend`. The handler verifies the Svix signature with bounded timestamp arithmetic, dedupes on Resend `email_id`, resolves the local recipient, checks blocklists, fetches the message body, converts HTML to sanitized text, runs spam heuristics/learner, threads by a capped `In-Reply-To`/`References` set with normalized-subject fallback, and stores the message. Non-received delivery events update the matching outbound message and use an in-memory `svix-id` replay guard; delivery detail is sanitized and length-capped.

**Polling:** The TUI refreshes mail every 15 seconds (and on `:refresh`), updating unread counts and terminal notifications.

**Import/export:** `export`/`mbox` streams matching messages as mbox with `From ` body escaping. `import` parses an mbox from stdin, threads and sanitizes each message, and dedupes by `Message-ID` (or content hash when absent).

## Chat flow

Chat lives entirely in SQLite and the TUI; there is no IRC protocol or external server. Channels are `#name` rows with modes; DMs are channel rows of kind `dm` keyed by an ordered user pair. Membership rows carry IRC-style ranks (founder/admin/op/halfop/voice/member). Channel modes cover moderation, topic lock, no-external, invite-only, key, and ban masks. Messages support replies, edits, deletes, and an append-only audit log; edits/deletes retain history in `chat_message_audit`. Chat search uses `chat_message_fts` with snippets. Chat send enforces rank/mode rules, ban checks, rate limits, and duplicate suppression. Ops and above manage bans and revoke pending invites (`/ban`, `/unban`, `/uninvite`, or the interactive `/info` moderation modal); banning removes matching memberships and blocks posting/rejoining. Private (+i/+k) channel member lists require membership, public directory lookups only show public channels and directory-visible members, and `SharedChatChannels` never returns DMs. `chat list|send|log|who|export` exposes the same store from command mode.

## Search

Mail search parses structured operators (`from:`, `to:`, `subject:`, `is:unread`, `is:read`, `is:spam`, `before:`, `after:`) and sends free-text terms to FTS5 with BM25 ranking. Results carry snippets with highlighted matches in the TUI. Recent queries are stored per account in `search_history`; named queries live in `saved_searches`.

## Notifications, presence, and links

- Unread state lives on inbound messages (`messages.read_at`); `threads.unread_count` is recomputed whenever a thread or message is marked read or unread. The TUI shows per-message unread markers, lets `u` toggle the current incoming message in preview, and uses `N`/`:first-unread` to jump to the first unread conversation and message.
- Terminal notifications ring the bell and update the window title for new unread mail and new chat mentions; `:settings` stores an opt-out in `users.notifications`.
- `internal/presence` tracks per-session last activity (idle after 2 minutes), away messages, and current chat channel. `who@`, `finger@`, `whois@`, and chat members read it; `:sessions` lists the account's own sessions. `finger@`/`whois@` list only directory-visible accounts and public `#channels`.
- TUI link rendering underlines URLs everywhere and emits OSC 8 hyperlinks for live sessions. The UI lab keeps plain underlined links so golden/dump output stays stable.
- Accessibility: `internal/tui/contrast_test.go` asserts WCAG AA contrast (4.5:1 for text roles on dark/light and selected backgrounds, 3:1 for borders/separators), non-color cues for selection/unread/errors/toasts, and layout tests cover inbox, chat, modals, and wizards down to 60×20.

## Testing and verification

- `go test ./... -count=1` and `go test ./... -shuffle=on -count=1 -timeout 180s` cover store, mail, mbox, spam, resend, webhook, presence, ssh routing, TUI models, command mode, public endpoints, chat permissions, and feature-specific flows against temp SQLite databases and `httptest` servers. A real two-client SSH integration test covers chat delivery, presence, mention unread badges, reconnect, and poll convergence, and a concurrent presence-registry test exercises race-safe add/list/touch/revoke.
- `go vet ./...`, `gofmt -l .`, `govulncheck ./...` (0 called vulnerabilities on the pinned Go 1.26.12 toolchain), and `gosec -quiet ./...` (0 issues) are expected clean.
- Native fuzz targets cover sanitizer/HTML/search parsing, mbox parsing, spam scoring, Svix verification, and chat channel normalization (`bash scripts/fuzz.sh 5s`; CI runs a smoke job).
- Deploys use a timestamped backup directory under `/root/shmail/backups/` containing the previous binary and a consistent SQLite backup, then swap the binary and restart `shmail.service`. Verify listeners (`*:2222` and `10.60.5.8:8789`), migration count, webhook GET/POST status codes, and live SSH endpoints after each deploy. Backup restore drills verify `PRAGMA integrity_check`, migration count, FTS integrity, and row counts on a copy; copy backups with `scp` rather than text-mode shell redirection.
