# AGENTS.md — shmail

Guide for coding agents and contributors working in this repo. Read [docs/plan.md](docs/plan.md) first — it is the source of truth for scope, architecture, data model, and milestones. [docs/architecture.md](docs/architecture.md) maps the current packages and schema.

## What this is

shmail is email over SSH: `ssh register@shmail.vaultless.dev -p 2222` with any SSH key, enter a single-use invite code minted by the owner, pick a username, then `ssh <user>@shmail.vaultless.dev -p 2222` to read and send real email from a Bubble Tea TUI. It also includes a self-contained IRC-style chat workspace (`:irc`), live presence (`who@`), public `status@`/`help@`/`finger@`/`whois@` endpoints, and non-interactive SSH command mode with `--json` output. No passwords, no web UI. Built for Hack Club Clanker; ship by January 15. Runs on Hack Club Nest (IPv6-only SSH); mail goes through Resend's free tier.

## Current status

M0–M4 are implemented and deployed to Nest: `ssh oliver@shmail.vaultless.dev -p 2222` serves the live inbox and `register@` serves the invite wizard; outbound mail goes through Resend with rate limits, queued/sent/failed states, a persistent background queue that retries transient failures with exponential backoff and idempotency keys, scheduled sends (`ctrl+g` in compose, `:scheduled`, `send --at`, `schedule list|cancel|reschedule`), and `:retry`; inbound mail arrives through the Resend `email.received` webhook (Svix-verified, deduped, threaded) at `https://shmail.oliverbigbee.hackclub.app/webhooks/resend`; a 15 s poll refreshes the inbox. The spam filter, compose/drafts/search/blocking features, account safety, chat, and command mode are also deployed: `:keys add`/`:keys remove`/`:keys label` with last-used tracking, paste handling across wizards and modals, hashed one-time recovery codes (`:recovery`), the `recover@` wizard, owner `:recover <username>` and `:users`, `:settings` for display name, mail signature, timezone, theme, and terminal notifications, `:activity` with `kind:`/`actor:`/`since:`/`before:` filters, `:delete` for non-owner account deletion, `:sessions` live session listing and disconnect, an owner-only read-only `:audit` / `audit [--json]` console (send budget, live sessions, in-memory suspicious auth incidents, recent account events), and a welcome thread on account creation. Search uses FTS5 with BM25 ranking and highlighting, persisted query history, and saved searches (`:saved`, `:save-search`). Unread state is tracked per inbound message with consistent thread badges; `u` toggles the current message in preview (incoming mail only), and `N`/`:first-unread` jumps to the first unread conversation and scrolls to its first unread message. Conversations delete with `d` twice (confirmation; any other key cancels) or `:delete-thread`. The `?` help overlay is a compact two-column key sheet, and the command palette shows primary commands first while filtering the full list with a windowed result cap. Compose supports saved drafts with revision history (`h` in `:drafts`) and reusable templates (`:templates`, `:template add|delete`, `ctrl+t`). Chat is a built-in self-contained IRC-style workspace (`:irc`) with channels, DMs, replies, edit/delete audit, pagination, rate limits, ranks, modes, bans, invites (including `/uninvite` and the interactive `/info` moderation modal), mentions/notifications, FTS5 search, directory, `/who` `/whois` `/info`, `/export`, `/away`, `/timestamps`, inline code spans, and OSC 8 hyperlinks. Presence: `ssh who@` plus chat online/idle markers. SSH has a per-IP connection rate limit (30/min) and a temporary 10-minute block after repeated failed auth attempts. Spam view is a quarantine review queue (`r` restore/train ham, `s` train spam, `d` twice to delete), `:rules` supports interactive add/remove, and `:raw` has scrollable pretty/raw views with wrapped lines. Command mode: `search`, `read`, `send` (including `--at`), `export`/`mbox`, `import`, `raw`, `status`, `contacts`, `rules`, `retry`, `schedule list|cancel|reschedule`, `chat list|send|log|who|export`, `audit` (owner only), and `who`, all with `--json` where useful; public `status@`, `help@`, `finger@`, and `whois@` answer any SSH key; `finger@`/`whois@`/`who@` respect each account's public-directory opt-out (`:settings` public directory off). Migrations are at 25 (outbound queue attempts, backoff schedule, idempotency keys, scheduled send time, and per-message read markers). Remaining: Clanker submission — see [docs/roadmap.md](docs/roadmap.md) and [docs/backlog.md](docs/backlog.md); guest/read-only demo access is drafted in [docs/guest-demo.md](docs/guest-demo.md) but not implemented, and SSH session sharing stays out of scope unless approved. The `design/*.html` files are local, gitignored interactive mockups (inbox TUI and register wizard) — use them as the visual and behavioral reference, never commit them.

## Stack

Decided in [docs/plan.md](docs/plan.md) § Stack; keep this list in sync when it changes.

- **Go** (module `github.com/sectersion/shmail`) + Charm v2: `charm.land/wish/v2`, `charm.land/ssh`, `charm.land/bubbletea/v2`, `charm.land/bubbles/v2`, `charm.land/lipgloss/v2`.
- **SQLite**, pure Go (no CGO), embedded SQL migrations applied at startup.
- **Resend (free tier)** for outbound send and inbound receiving (`email.received` webhook). HTTP exists only for that webhook. Sent + received share the 100/day, 3,000/month quota; free plan has 1 webhook endpoint.
- **Hosting — Hack Club Nest** (container `oliverbigbee`, 2 CPU / 2 GB RAM / 16 GB disk, nightly backups): static binary under systemd. The container's own public IPv6 `2a01:4f9:3081:399c::1406` is the network path — Cloudflare AAAA `shmail.vaultless.dev` (DNS-only) points at it. SSH listens on `:2222` (Nest can't serve port 22 and doesn't forward arbitrary IPv4 ports, so SSH is IPv6-only). Nest's domain proxy terminates TLS for `shmail.oliverbigbee.hackclub.app` and forwards to the container's private HTTP listener `10.60.5.8:8789` for `https://shmail.oliverbigbee.hackclub.app/webhooks/resend`; the container's own Caddy config is not used for shmail. Optional `deploy/docker-compose.yml` is for self-hosting elsewhere.

## Non-negotiable product rules

- **SSH only.** Do not add a web UI, landing page, webmail, or browser terminal.
- **Public keys only.** No passwords, keyboard-interactive auth, or email-based recovery. Recovery uses one-time codes at `recover@` that enroll a new public key.
- **Invite codes:** owner-minted from the TUI with `:invite`, single-use, 15-minute TTL. No admin CLI.
- **Recovery codes:** hashed (SHA-256) at rest, one-time, shown once in the TUI. `:recovery` replaces the user's unused codes; owner `:recover <username>` mints an extra one-time code.
- **One timeline:** incoming threads show `from:`, outgoing threads show `to:`; spam is hidden behind `:spam-view`, with no folders or labels.
- **Never trust client-supplied sender data:** outbound `From` is always the authenticated user's address.
- **Rate limit** outbound mail per user: 10 recipients/day and 3 messages/min, plus a global 60 recipients/day send budget (`SHMAIL_DAILY_SEND_BUDGET`), with at most 10 recipients per message — leaves headroom under Resend's 100/day free quota, which inbound mail also draws from.
- **Webhook must be idempotent:** dedupe on Resend `email_id` before storing a received message.
- **Sanitize inbound mail** (strip ANSI/control characters) before rendering in the TUI; imported mbox bodies and chat message bodies are sanitized too.
- **Store only public keys + SHA-256 fingerprints**, never private keys. Store recovery codes only as SHA-256 hashes, never plaintext.
- **Public endpoints are read-only:** `who@`, `finger@`, `whois@`, `status@`, and `help@` accept any SSH key and never change mail or account state. `finger@`/`whois@`/`who@` respect the account's public-directory opt-out, and `whois@` hides invite-only/keyed channels and directory-hidden members.
- **Deferred — do not build now:** linking Gmail/IMAP, self-hosted SMTP/MX, folders/labels, multiple inboxes, attachments UI, vanity `shmail.sh`, IMAP/SMTP access, mail↔chat cross-posting.

## Repo layout

```
cmd/shmail/             # env config + wiring: ssh server, webhook server, command mode, public who@/finger@/whois@/status@/help@, mbox import
cmd/uilab/              # local Bubble Tea demo/screenshot harness over fake data
internal/config/        # env parsing/validation
internal/store/         # sqlite schema, embedded migrations, queries (mail, chat, searches, templates, draft revisions, events)
internal/ssh/           # wish server, pubkey auth, register/recover/status/help/who vs user session routing
internal/tui/           # bubbletea: inbox, compose, search, chat, drafts, templates, sessions, saved searches, notifications, links
internal/mail/          # message model, threading, sanitize, address validation, invite codes
internal/mbox/          # mbox parser/serializer with From escaping and Message-ID threading inputs
internal/mention/       # @mention parsing and highlighting helpers
internal/presence/      # in-memory live SSH session registry (idle/away/channels/revocation)
internal/spam/          # local heuristics, auth signals, Bayesian learner
internal/resend/        # send + fetch received + webhook verify
internal/webhook/       # HTTP handler for Resend email.received (the only HTTP surface)
deploy/                 # shmail.service (Nest systemd unit), optional docker-compose.yml for self-hosting
docs/                   # plan, architecture, roadmap, backlog, Clanker packet
design/                 # local mockups — gitignored
```

## Conventions

- **Go:** `gofmt`, `go vet ./...`, small focused packages, wrap errors with context (`fmt.Errorf("...: %w", err)`), structured logs with `log/slog`.
- **Config:** env vars only (`SHMAIL_DOMAIN`, `SHMAIL_OWNER`, `SHMAIL_DB`, `SHMAIL_SSH_ADDR`, `SHMAIL_HTTP_ADDR`, `SHMAIL_DAILY_SEND_BUDGET`, `RESEND_API_KEY`, `RESEND_WEBHOOK_SECRET`, `SHMAIL_SEED_DEMO`). Keep `.env.example` updated; never commit secrets or `.env`.
- **TUI:** keep all lipgloss colors in `internal/tui/styles.go` with dark/light adaptive values, using the palette in [docs/plan.md](docs/plan.md) § TUI. Text roles meet WCAG AA contrast on dark/light backgrounds and selected rows (`internal/tui/contrast_test.go`); state is never color-only, and layouts must fit down to 60×20. Share one `key.Binding` map between handlers and `bubbles/help`. OSC 8 hyperlinks are enabled only for live sessions; the UI lab keeps plain underlined fallbacks.
- **Search:** SQLite FTS5 external-content indexes (`message_fts` and `chat_message_fts`) over bodies/subjects/addresses, kept in sync by triggers; free-text terms use FTS5 with BM25 ranking and highlighted snippets while structured operators use indexed filters. Saved searches and query history are persisted per account.
- **Migrations:** numbered SQL files in `internal/store/migrations/` applied at startup; currently 25. Bump the migration-count assertion in `internal/store/store_test.go` when adding one, and keep [docs/architecture.md](docs/architecture.md) in sync.
- **Tests:** `go test ./...`, `go test ./... -shuffle=on -count=1 -timeout 180s`, and `bash scripts/fuzz.sh 10s` for native Go fuzz targets (seed corpus also runs in `go test`). Table tests for threading, address validation, sanitizer, mbox parsing, invite single-use/15-minute expiry/owner-only minting, webhook signature verification, chat permissions, saved searches, templates, sessions, draft history, notifications, status@/help@, and command mode; a two-client SSH integration test covers multi-session chat, presence, unread, reconnect, and poll convergence. Store tests run against a temp SQLite DB.
- **Commits:** small and focused, one per meaningful step or milestone, imperative mood.

## Commands

```bash
go build ./...
go test ./...
go vet ./...
SHMAIL_SEED_DEMO=1 go run ./cmd/shmail   # local server: ssh -p 2222 register@localhost (binds :2222 dual-stack)
go run ./cmd/uilab -states              # list UI lab demo states
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o shmail ./cmd/shmail   # binary for Nest
```

## Docs

- [docs/plan.md](docs/plan.md) — product plan: MVP, non-goals, architecture, data model, SSH key auth, account recovery, TUI, milestones, risks, testing.
- [docs/architecture.md](docs/architecture.md) — current package map, data flow, schema/migrations, and security boundaries.
- [docs/roadmap.md](docs/roadmap.md) — milestones and remaining ship checklist.
- [docs/backlog.md](docs/backlog.md) — extended backlog and execution notes.
- [docs/runbook.md](docs/runbook.md) — deploy, backup, restore, rollback, and migration/index drill procedures.
- [docs/clanker-submission.md](docs/clanker-submission.md) — ready-to-paste Clanker submission copy and checklist.
