# shmail roadmap — the 12-hour build

The UI lab (`cmd/uilab`, `internal/tui`) and the Wish SSH baseline
(`cmd/shmail`) are done and committed. What's left is the real product: server,
database, mail in both directions, deploy to Nest, polish, and ship. This is the
plan for about **12 hours of agent work across ~8 sessions**, each ending in
something Oliver can run and show — deliberately paced instead of one-shot.

Non-negotiables from [plan.md](plan.md) apply at every step: SSH only, no web
UI, public keys only, owner-minted single-use invite codes (15-minute TTL), one
timeline, never trust client `From`, rate limits (10/day + 3/min per user,
60/day global), idempotent webhook, sanitize inbound mail, store no private
keys.

## Status

| Piece | State |
|-------|-------|
| UI lab: Bubble Tea/Bubbles inbox, compose, search, help, `:invite`, keys, register wizard, chat states, Coolors palette | Done (`df413d8`) |
| Wish v2 server on `:2222`, public-key auth, register/recover routing | Done |
| `internal/config`, `internal/mail`, `internal/store`, `internal/ssh`, `internal/resend`, `internal/webhook`, `internal/spam`, `internal/mbox`, `internal/mention`, `internal/presence` | Done — 24 embedded SQLite migrations |
| Live inbox, compose/reply/forward, drafts with history, templates, search with FTS5/BM25 + saved searches/history, spam filter, rules, raw/contacts | Done |
| Account safety: keys, recovery codes + `recover@`, owner tools, settings (name/signature/timezone/theme/notifications), activity filters, sessions, non-owner deletion, welcome thread | Done |
| Built-in IRC-style chat: channels, DMs, ranks, modes, bans, invites, replies, edit/delete audit, pagination, rate limits, mentions, FTS5 search, directory, `who`/`whois`/`info`, export, away | Done |
| Presence `who@`, public `status@`/`help@`, non-interactive command mode (`search`, `read`, `send`, `export`/`mbox`, `import`, `raw`, `status`, `contacts`, `rules`, `retry`, `chat`, `who`, `--json`) | Done |
| Nest deploy: static Linux binary under systemd, data in `/root/shmail/data`, Nest-managed domain proxy for the webhook, owner account seeded with Oliver's key | Done — live at `shmail.vaultless.dev` (SSH `:2222`) and `https://shmail.oliverbigbee.hackclub.app/webhooks/resend`; outbound delivered via Resend |
| CI, README, `.env.example`, architecture docs | Done — CI runs gofmt/vet/build/test plus a short native fuzz smoke; README and docs refreshed |
| Clanker submission | Oliver's action — ready-to-paste packet in [clanker-submission.md](clanker-submission.md) |

## Time budget

| Session | Scope | Est. |
|---------|-------|------|
| S0 | Commit hygiene, CI, README stub, `.env.example` | 0.5 h |
| S1 | M0: config, SQLite, Wish pubkey auth, owner bootstrap, register wizard on real invites | 2 h |
| S2 | M1: real inbox from SQLite, unread, search, owner `:invite`, `:keys`, demo seed | 2 h |
| S3 | M2: Resend send, reply threading, rate limits, send states | 2 h |
| S4 | M3: inbound webhook, Svix verify, fetch received, sanitize, dedupe, threading | 2.5 h |
| S5 | M4: Nest deploy, systemd, Nest domain proxy, Cloudflare AAAA, live try command | 2 h |
| S6 | M5: backup keys, empty/error/reconnect states, screenshots + GIF, README, submission | 2 h |
| **Total** | | **~13 h** |

DNS/Resend verification waits happen inside S4/S5 and count as elapsed time; no
padding needed.

## Sessions

### S0 — Repo hygiene (~0.5 h)

- [x] `.github/workflows/ci.yml`: `gofmt -l`, `go vet ./...`, `go build ./...`, `go test ./...` on push/PR.
- [x] `.env.example` with the documented variables (`SHMAIL_DOMAIN`, `SHMAIL_OWNER`, `SHMAIL_DB`, `SHMAIL_SSH_ADDR`, `SHMAIL_HTTP_ADDR`, `SHMAIL_DAILY_SEND_BUDGET`, `RESEND_API_KEY`, `RESEND_WEBHOOK_SECRET`, `SHMAIL_SEED_DEMO`); the host key is stored next to `SHMAIL_DB`.
- [x] README: what it is, the try command, screenshots/demo GIF, `go run ./cmd/uilab`, `go run ./cmd/shmail`, architecture, layout.
- Done when: CI is green on `main` and the README explains how to run both binaries.

### S1 — M0: Skeleton + register over SSH (~2 h)

- [x] `internal/config`: parse/validate env; tests for defaults and bad values.
- [x] `internal/store`: pure-Go SQLite (`modernc.org/sqlite`), embedded migrations for `users`, `ssh_keys`, `invites`, `threads`, `messages`; temp-DB tests.
- [x] `internal/ssh`: Wish server on `:2222` (dual-stack), public-key auth against stored fingerprints, reject password/keyboard-interactive, owner bootstrap on empty DB (`SHMAIL_OWNER`, default `oliver`), route `register@` → wizard, `<user>@` → inbox shell.
- [x] `internal/mail`: username rules + reserved names, address validation/parsing, invite code format/minting, subject normalization, sanitizer; table tests.
- [x] Wire the register wizard to real invites: single-use, 15-minute TTL, owner-only minting path ready for S2.
- [x] `cmd/shmail`: replace the hello model with config + store + SSH server; keep the PTY integration tests green.
- Done when: `ssh -p 2222 register@localhost` with a real invite creates a user in SQLite, `ssh -p 2222 oliver@localhost` opens a real session, unknown keys are rejected, and `go test ./...` passes.

### S2 — M1: Real inbox + owner `:invite` (~2 h)

- [x] Store queries for threads/messages/unread/search; thread ordering; mark-read.
- [x] Swap lab fake data for store data in `internal/tui` (keep `cmd/uilab` working as a demo harness if cheap).
- [x] Owner `:invite` mints real single-use 15-minute codes and shows the modal; non-owner gets "owner only".
- [x] `:keys` lists the account's real keys (label, type, fingerprint, added).
- [x] `SHMAIL_SEED_DEMO=1` seeds demo mail for dev.
- Done when: Oliver logs in over SSH, reads mail, toggles unread, searches, mints a code, and a second user registers with it.

### S3 — M2: Outbound mail via Resend (~2 h)

- [x] `internal/resend`: raw `net/http` `Send` with `from` forced to the authenticated user's address; reply headers (`In-Reply-To`/`References`).
- [x] Compose/reply sends for real: queued → sent → failed states in the TUI, error text, retry.
- [x] Rate limits: 10/day and 3/min per user, global 60/day `SHMAIL_DAILY_SEND_BUDGET`; tests.
- [x] Store sent messages and append/prepend to the timeline as `to:` threads.
- Done when: a real email from `oliver@shmail.vaultless.dev` lands in Oliver's Gmail, and a rate-limited send shows a clear error. Live: a TUI compose send from `oliver@shmail.vaultless.dev` to `oliver@vaultless.dev` was accepted by Resend (`last_event: delivered`); rate limits are covered by store/backend tests.

### S4 — M3: Inbound mail + webhook (~2.5 h)

- [x] Oliver: add + verify `shmail.vaultless.dev` in Resend; add MX/TXT/DKIM records in Cloudflare. (Done via Resend + Cloudflare APIs: domain verified with sending + receiving enabled.)
- [x] `internal/webhook`: `email.received` handler, Svix signature verification (fixture test), dedupe on Resend `email_id`.
- [x] `internal/resend`: `FetchReceived` for headers/text/HTML; `internal/mail`: HTML→text + strip ANSI/control chars; store + thread by `In-Reply-To`/`References` with normalized-subject fallback.
- [x] Refresh: periodic poll (15 s) + `:refresh`; new mail appears without reconnect.
- Done when: a reply from Gmail shows up threaded in the TUI. Live verified with Resend inbound from `oliver@vaultless.dev` and a self-send threaded under the outbound message; Gmail forwarding can be enabled from Oliver's account whenever he wants real mail flowing in.

### S5 — M4: Deploy to Nest (~2 h)

- [x] `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o shmail ./cmd/shmail`.
- [x] `deploy/shmail.service` (systemd, `Restart=always`, `EnvironmentFile=~/shmail/.env`, `WorkingDirectory=~/shmail`).
- [x] Nest-managed domain `shmail.oliverbigbee.hackclub.app` → container `10.60.5.8:8789` (Nest front Caddy terminates TLS; container Caddy left untouched, webhook bound to the private IPv4 only). Webhook URL: `https://shmail.oliverbigbee.hackclub.app/webhooks/resend`.
- [x] Cloudflare AAAA `shmail.vaultless.dev` → `2a01:4f9:3081:399c::1406` (DNS-only) for SSH on `:2222`; explicit record overrides the `*.vaultless.dev` catch-all, no A record remains.
- [x] Resend webhook → `https://shmail.oliverbigbee.hackclub.app/webhooks/resend`; `RESEND_API_KEY` + `RESEND_WEBHOOK_SECRET` are in `/root/shmail/.env` and shmail is restarted.
- [x] `SHMAIL_SSH_ADDR=:2222`, data in `~/shmail/data`; confirm container host key persisted.
- Done when: `ssh register@shmail.vaultless.dev -p 2222` works from Oliver's phone on IPv6 with a fresh `:invite` code, and Gmail → shmail reply lands live. Live now: DNS points at the container, SSH `:2222` answers on the hostname, outbound through the TUI was delivered by Resend, and inbound mail was stored/threaded via the webhook; external phone/Gmail-forwarding check is Oliver's next step.

### S6 — M5: Polish, extras, ship (~2 h)

- [x] `:keys add` / `:keys remove` backup-key flow (paste authorized-key line, validate, store public key + SHA-256 fingerprint; refuse removing the last key). Also `:keys label` and last-used tracking.
- [x] Pasteable inputs: handle Bubble Tea paste messages in the register/recover wizards and modals (invite codes, usernames, recovery codes, public keys, compose, search, command palette).
- [x] Empty states, no-results, send-failure retry, reconnect/resume, invite expiry countdown.
- [x] One-time recovery codes: hashed at rest, `:recovery`, `recover@` wizard, owner `:recover <username>` and `:users`.
- [x] `:settings` account profile: display name and mail signature applied to outbound mail, sanitized server-side.
- [x] `:activity` account security log: logins, key changes, recovery actions, settings updates (per-user SQLite events).
- [x] `:delete` non-owner account deletion with typed confirmation, full cascade, consumed-invite preservation, and owner protection.
- [x] `:settings` timezone (IANA name) applied to thread list, message dates, raw Date headers, keys, users, drafts, and activity timestamps.
- [x] `:settings` theme override (`auto`, `dark`, `light`) persisted per account; explicit themes ignore the terminal background while `auto` follows it.
- [x] Real-TUI screenshots + `vhs` GIF; README as the landing page (try command first, setup, architecture, "no password reset" honesty).
- [x] Post-M5 backlog: chat DMs/away/replies/edit-delete/rate limits/pagination/formatting/export, presence and `who@`, public `status@`/`help@`/`finger@`/`whois@` with directory opt-out, command mode v2, mbox import/export, saved searches/history, compose templates, draft history, rules modal, spam quarantine review, raw message view, sessions + disconnect, activity filters, terminal notifications, OSC 8 hyperlinks, per-IP SSH rate limiting, persistent outbound send queue with exponential backoff and idempotency keys, scheduled sends with cancel/reschedule, deploy/backup/restore scripts + runbook, native fuzz targets with CI smoke job, architecture docs.
- [ ] Clanker submission with live link + repo (Oliver's action).
- Done when: repo public with clean commits, CI green, README + GIF done, submission sent.

## Extras that make it something to show off (folded into S3–S6 when cheap)

- **Welcome email** on account creation: [x] an unread local welcome thread with the SSH command, backup-key, and recovery-code reminders.
- **Key management**: [x] fingerprints, added/last-used, rename, remove (never the last key), clear errors for malformed pasted keys.
- **Pasteable invite codes**: [x] clipboard paste (bracketed paste / `Ctrl+V` / right-click) into the invite field, normalized to `SH-XXXX-XXXX`.
- **Send queue**: optimistic pending → sent → failed with `:retry`.
- **Search operators**: [x] `from:`, `to:`, `subject:`, `is:unread`, `before:`, `after:`, match count, and SQLite FTS5 full-text indexing with matching snippets.
- **Reading pane**: [x] long-thread jump (`[`/`]` move between messages), [x] quote collapsing (`z` toggles quoted blocks), [x] link detection (underlined URLs in bodies and quotes).
- **Built-in IRC-style chat**: [x] `:irc` workspace with self-contained channels, persisted messages, polling, IRC rank prefixes (`~ & @ % +`), channel modes (`+m`, `+t`, `+n`, `+i`, `+k`, `+b`), bans, invites, topic lock, kick, and names.
- **SSH command mode**: [x] non-interactive `search`, `read`, `send`, and `export`/`mbox` over SSH with the same public-key auth, validation, signatures, and send limits.
- **Mbox export**: [x] `ssh ... "export [query]"` streams matching messages in mbox format with `From ` body escaping.
- **Resilience tests**: fake Resend server (`httptest`), fixture-based Svix verify, rate-limit and invite-expiry tables.
- **CI + release**: Actions for build/vet/test/gofmt, release binary artifact.

## Working rhythm

- One session = one chunk done end to end (code + tests + verification), not a
  big-bang drop.
- Oliver runs the result (lab, local SSH, or Nest) and reacts; fixes happen
  before the next session starts.
- Small focused commits, one per meaningful step; never commit secrets, `.env`,
  or `design/*.html`.
- `gofmt`, `go build ./...`, `go vet ./...`, `go test ./...` stay green after
  every session.
