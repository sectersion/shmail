# AGENTS.md — shmail

Guide for coding agents and contributors working in this repo. Read [docs/plan.md](docs/plan.md) first — it is the source of truth for scope, architecture, data model, and milestones.

## What this is

shmail is email over SSH: `ssh register@shmail.vaultless.dev` with any SSH key, enter a single-use invite code minted by the owner, pick a username, then `ssh <user>@shmail.vaultless.dev` to read and send real email from a Bubble Tea TUI. No passwords, no web UI. Built for Hack Club Clanker; ship by January 15.

## Current status

Planning is done; implementation starts at M0 in [docs/plan.md](docs/plan.md) § Milestones. The `design/*.html` files are local, gitignored interactive mockups (inbox TUI and register wizard) — use them as the visual and behavioral reference, never commit them.

## Stack

Decided in [docs/plan.md](docs/plan.md) § Stack; keep this list in sync when it changes.

- **Go** (module `github.com/sectersion/shmail`) + Charm v2: `charm.land/wish/v2`, `charm.land/ssh`, `charm.land/bubbletea/v2`, `charm.land/bubbles/v2`, `charm.land/lipgloss/v2`.
- **SQLite**, pure Go (no CGO), embedded SQL migrations applied at startup.
- **Resend** for outbound send and inbound receiving (`email.received` webhook). HTTP exists only for that webhook.
- **Deploy:** Docker Compose on a VPS — shmail + Caddy (TLS for the webhook only).

## Non-negotiable product rules

- **SSH only.** Do not add a web UI, landing page, webmail, or browser terminal.
- **Public keys only.** No passwords, keyboard-interactive auth, or email-based recovery.
- **Invite codes:** owner-minted from the TUI with `:invite`, single-use, 15-minute TTL. No admin CLI.
- **One timeline in the MVP:** no folders, labels, or spam actions. Incoming threads show `from:`, outgoing threads show `to:`.
- **Never trust client-supplied sender data:** outbound `From` is always the authenticated user's address.
- **Rate limit** outbound mail per user: 30/day, 5/min.
- **Sanitize inbound mail** (strip ANSI/control characters) before rendering in the TUI.
- **Store only public keys + SHA-256 fingerprints**, never private keys.
- **Deferred — do not build now:** linking Gmail/IMAP, self-hosted SMTP/MX, folders/labels, multiple inboxes, attachments UI, recovery codes/`recover@`, vanity `shmail.sh`, IMAP/SMTP access.

## Repo layout

```
cmd/shmail/main.go      # env config + wiring: ssh server + webhook server
internal/config/        # env parsing/validation
internal/store/         # sqlite schema, migrations, queries
internal/ssh/           # wish server, pubkey auth, register vs user session routing
internal/tui/           # bubbletea: inbox, compose, help, keys, invite, register
internal/mail/          # message model, threading, sanitize, address validation
internal/resend/        # send + fetch received + webhook verify
internal/webhook/       # HTTP handler for Resend email.received (the only HTTP surface)
docs/                   # plan and project docs
design/                 # local mockups — gitignored
```

## Conventions

- **Go:** `gofmt`, `go vet ./...`, small focused packages, wrap errors with context (`fmt.Errorf("...: %w", err)`), structured logs with `log/slog`.
- **Config:** env vars only (`SHMAIL_DOMAIN`, `SHMAIL_OWNER`, `SHMAIL_DB`, `SHMAIL_SSH_ADDR`, `SHMAIL_HTTP_ADDR`, `RESEND_API_KEY`, `RESEND_WEBHOOK_SECRET`, `SHMAIL_SEED_DEMO`). Keep `.env.example` updated; never commit secrets or `.env`.
- **TUI:** keep all lipgloss colors in one styles file with dark/light adaptive values, using the palette in [docs/plan.md](docs/plan.md) § TUI. Share one `key.Binding` map between handlers and `bubbles/help`.
- **Tests:** `go test ./...`. Table tests for threading, address validation, sanitizer, invite single-use/15-minute expiry/owner-only minting, and webhook signature verification against a fixture. Store tests run against a temp SQLite DB.
- **Commits:** small and focused, one per meaningful step or milestone, imperative mood.

## Commands

Expected once M0 lands:

```bash
go build ./...
go test ./...
go vet ./...
SHMAIL_SEED_DEMO=1 go run ./cmd/shmail   # local server: ssh -p 2222 register@localhost
```

## Docs

- [docs/plan.md](docs/plan.md) — product plan: MVP, non-goals, architecture, data model, SSH key auth, account recovery, TUI, milestones, risks, testing.
