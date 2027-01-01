# AGENTS.md — shmail

Guide for coding agents and contributors working in this repo. Read [docs/plan.md](docs/plan.md) first — it is the source of truth for scope, architecture, data model, and milestones.

## What this is

shmail is email over SSH: `ssh register@shmail.vaultless.dev -p 2222` with any SSH key, enter a single-use invite code minted by the owner, pick a username, then `ssh <user>@shmail.vaultless.dev -p 2222` to read and send real email from a Bubble Tea TUI. No passwords, no web UI. Built for Hack Club Clanker; ship by January 15. Runs on Hack Club Nest (IPv6-only SSH); mail goes through Resend's free tier.

## Current status

M0–M4 are implemented and deployed to Nest: `ssh oliver@shmail.vaultless.dev -p 2222` serves the live inbox and `register@` serves the invite wizard; outbound mail goes through Resend with rate limits, queued/sent/failed states, and `:retry`; inbound mail arrives through the Resend `email.received` webhook (Svix-verified, deduped, threaded) at `https://shmail.oliverbigbee.hackclub.app/webhooks/resend`; a 15 s poll refreshes the inbox. The spam filter, compose/drafts/search/blocking features, and account safety are also deployed: `:keys add`/`:keys remove`/`:keys label` with last-used tracking, paste handling across wizards and modals, hashed one-time recovery codes (`:recovery`), the `recover@` recovery wizard, owner `:recover <username>` minting, owner `:users`, `:settings` for display name, mail signature, timezone, and theme, `:activity` for the per-account security log, `:delete` for non-owner account deletion, a welcome thread on account creation, non-interactive SSH command mode (`search`, `read`, `send`, `export`/`mbox`, `raw`, `status`, `contacts`, `rules`, `retry`, `chat export`, `who`, and `--json`), live presence (`ssh who@` + chat online/idle markers), chat mentions/notifications, chat FTS5 search, channel directory/`/who`/`/whois`/`/info`, input history, compose recipient autocomplete, chat export/demo seeding, and a built-in self-contained IRC-style chat workspace (`:irc`) with channels, ranks, modes, bans, and invites. Remaining: S6 polish and Clanker submission — see [docs/roadmap.md](docs/roadmap.md). The `design/*.html` files are local, gitignored interactive mockups (inbox TUI and register wizard) — use them as the visual and behavioral reference, never commit them.

## Stack

Decided in [docs/plan.md](docs/plan.md) § Stack; keep this list in sync when it changes.

- **Go** (module `github.com/sectersion/shmail`) + Charm v2: `charm.land/wish/v2`, `charm.land/ssh`, `charm.land/bubbletea/v2`, `charm.land/bubbles/v2`, `charm.land/lipgloss/v2`.
- **SQLite**, pure Go (no CGO), embedded SQL migrations applied at startup.
- **Resend (free tier)** for outbound send and inbound receiving (`email.received` webhook). HTTP exists only for that webhook. Sent + received share the 100/day, 3,000/month quota; free plan has 1 webhook endpoint.
- **Hosting — Hack Club Nest** (container `oliverbigbee`, 2 CPU / 2 GB RAM / 16 GB disk, nightly backups): static binary under systemd. The container's own public IPv6 `2a01:4f9:3081:399c::1406` is the network path — Cloudflare AAAA `shmail.vaultless.dev` (DNS-only) points at it. SSH listens on `:2222` (Nest can't serve port 22 and doesn't forward arbitrary IPv4 ports, so SSH is IPv6-only). The container's existing Caddy (`/etc/caddy/Caddyfile`, 80/443) gets a `shmail.vaultless.dev` site block reverse-proxying to the local webhook HTTP port for `https://shmail.vaultless.dev/webhooks/resend`. Optional `deploy/docker-compose.yml` is for self-hosting elsewhere.

## Non-negotiable product rules

- **SSH only.** Do not add a web UI, landing page, webmail, or browser terminal.
- **Public keys only.** No passwords, keyboard-interactive auth, or email-based recovery. Recovery uses one-time codes at `recover@` that enroll a new public key.
- **Invite codes:** owner-minted from the TUI with `:invite`, single-use, 15-minute TTL. No admin CLI.
- **Recovery codes:** hashed (SHA-256) at rest, one-time, shown once in the TUI. `:recovery` replaces the user's unused codes; owner `:recover <username>` mints an extra one-time code.
- **One timeline:** incoming threads show `from:`, outgoing threads show `to:`; spam is hidden behind `:spam-view`, with no folders or labels.
- **Never trust client-supplied sender data:** outbound `From` is always the authenticated user's address.
- **Rate limit** outbound mail per user: 10/day, 3/min, plus a global 60/day send budget (`SHMAIL_DAILY_SEND_BUDGET`) — leaves headroom under Resend's 100/day free quota, which inbound mail also draws from.
- **Webhook must be idempotent:** dedupe on Resend `email_id` before storing a received message.
- **Sanitize inbound mail** (strip ANSI/control characters) before rendering in the TUI.
- **Store only public keys + SHA-256 fingerprints**, never private keys. Store recovery codes only as SHA-256 hashes, never plaintext.
- **Deferred — do not build now:** linking Gmail/IMAP, self-hosted SMTP/MX, folders/labels, multiple inboxes, attachments UI, vanity `shmail.sh`, IMAP/SMTP access.

## Repo layout

```
cmd/shmail/main.go      # env config + wiring: ssh server + webhook server
internal/config/        # env parsing/validation
internal/store/         # sqlite schema, migrations, queries
internal/ssh/           # wish server, pubkey auth, register/recover vs user session routing
internal/tui/           # bubbletea: inbox, compose, help, keys, invite, register, recover
internal/mail/          # message model, threading, sanitize, address validation
internal/resend/        # send + fetch received + webhook verify
internal/webhook/       # HTTP handler for Resend email.received (the only HTTP surface)
deploy/                 # shmail.service (Nest systemd unit), optional docker-compose.yml for self-hosting
docs/                   # plan and project docs
design/                 # local mockups — gitignored
```

## Conventions

- **Go:** `gofmt`, `go vet ./...`, small focused packages, wrap errors with context (`fmt.Errorf("...: %w", err)`), structured logs with `log/slog`.
- **Config:** env vars only (`SHMAIL_DOMAIN`, `SHMAIL_OWNER`, `SHMAIL_DB`, `SHMAIL_SSH_ADDR`, `SHMAIL_HTTP_ADDR`, `SHMAIL_DAILY_SEND_BUDGET`, `RESEND_API_KEY`, `RESEND_WEBHOOK_SECRET`, `SHMAIL_SEED_DEMO`). Keep `.env.example` updated; never commit secrets or `.env`.
- **TUI:** keep all lipgloss colors in one styles file with dark/light adaptive values, using the palette in [docs/plan.md](docs/plan.md) § TUI. Share one `key.Binding` map between handlers and `bubbles/help`.
- **Search:** SQLite FTS5 external-content index (`message_fts`) over message bodies, subjects, and addresses, kept in sync by triggers; free-text terms use FTS5 while structured operators use indexed thread/message filters. Matching snippets appear in search results.
- **Tests:** `go test ./...`. Table tests for threading, address validation, sanitizer, invite single-use/15-minute expiry/owner-only minting, and webhook signature verification against a fixture. Store tests run against a temp SQLite DB.
- **Commits:** small and focused, one per meaningful step or milestone, imperative mood.

## Commands

Expected once M0 lands:

```bash
go build ./...
go test ./...
go vet ./...
SHMAIL_SEED_DEMO=1 go run ./cmd/shmail   # local server: ssh -p 2222 register@localhost (binds :2222 dual-stack)
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o shmail ./cmd/shmail   # binary for Nest
```

## Docs

- [docs/plan.md](docs/plan.md) — product plan: MVP, non-goals, architecture, data model, SSH key auth, account recovery, TUI, milestones, risks, testing.
