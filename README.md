# shmail

**Email over SSH.** No passwords, no browser, no app install — and no web UI at all. Connect with your SSH key and read and send real email from a Bubble Tea TUI in your terminal.

Built for [Hack Club Clanker](https://clanker.hackclub.com/).

## Motivation

Email usually means a browser tab or a phone app. shmail asks what it looks like when mail lives where I already work: the terminal. One SSH key, no password, no web UI, and a real mailbox behind a TUI. A small IRC-style chat workspace and public SSH endpoints grew out of the same idea: if the server is already an SSH host, what else can it answer?

## Try it

```bash
ssh register@shmail.vaultless.dev -p 2222   # claim a username with an invite code
ssh <username>@shmail.vaultless.dev -p 2222 # open your inbox
```

Registration needs a single-use invite code minted by the owner from the TUI with `:invite` (15-minute TTL). shmail runs on [Hack Club Nest](https://hackclub.com/nest/), so SSH uses port `2222` and an IPv6-capable connection. Mail is sent and received through Resend.

Public endpoints need no account (any SSH key works):

```bash
ssh who@shmail.vaultless.dev -p 2222        # public presence directory
ssh finger@shmail.vaultless.dev -p 2222     # public user directory with presence
ssh whois@shmail.vaultless.dev -p 2222      # public channel directory and lookups
ssh status@shmail.vaultless.dev -p 2222     # public service status and send budget
ssh help@shmail.vaultless.dev -p 2222       # public help and onboarding
```

Once connected: `c` composes, `r` replies, `/` searches, `:` opens the command palette, `?` shows the key sheet, `d` twice deletes a conversation, `:irc` opens chat, and `q` quits.

## Screenshots and demo

![shmail demo — inbox, reply, recovery codes, settings, compose](docs/demo.gif)

![shmail inbox](docs/screenshots/inbox.png)

![shmail chat](docs/screenshots/chat.png)

More screenshots: [reply](docs/screenshots/reply.png) · [compose](docs/screenshots/compose.png) · [recovery codes](docs/screenshots/recovery.png) · [settings](docs/screenshots/settings.png) · [activity](docs/screenshots/activity.png). A chat walkthrough GIF lives at [docs/demo-chat.gif](docs/demo-chat.gif).

## What it does

- **Real email over SSH** — one threaded timeline, compose/reply/forward, drafts, templates, FTS5 search, spam filtering, scheduled sends, mbox import/export, and a durable outbound queue.
- **Built-in IRC-style chat** — `:irc` opens channels and DMs with ranks, modes, bans, invites, mentions, search, replies, and edit/delete audit.
- **Presence and public endpoints** — `who@`, `finger@`, `whois@`, `status@`, and `help@` answer over SSH.
- **Command mode** — `search`, `read`, `send`, `export`/`import`, `chat`, `audit`, `who`, and more over non-interactive SSH with `--json` output.
- **Account safety** — public keys only, backup keys, hashed one-time recovery codes, live sessions, activity log, and owner-only invites/audit.

## How it works

- **SSH entrypoint** — a Go server built on Charm's Wish v2 and `charm.land/ssh` listens on port `2222`. Public-key auth checks stored SHA-256 fingerprints; passwords and keyboard-interactive auth are rejected. The hostname prefix routes `register@`, `recover@`, public endpoints, and `<username>@` sessions.
- **Mail flow** — outbound mail goes through Resend with per-user and global rate limits, a persistent retry queue, idempotency keys, and scheduled sends. Inbound mail arrives through a Svix-verified, idempotent Resend `email.received` webhook, is sanitized, threaded, and picked up by the inbox poll.
- **Storage** — a pure-Go SQLite database with embedded migrations holds accounts, keys, mail, chat, search indexes, drafts, rules, and events. Outbound `From` is always the authenticated account; recovery codes are stored only as hashes.
- **Terminal UI** — Bubble Tea v2 and Bubbles render the inbox, compose, search, chat, and modals, with a shared key map and dark/light palettes that fit down to 60×20.
- **Hosting** — a static Linux binary runs under systemd on Hack Club Nest; Cloudflare DNS points `shmail.vaultless.dev` at the container over IPv6, and Nest's domain proxy forwards the webhook over HTTPS.

For package layout, schema, and security boundaries, see [docs/architecture.md](docs/architecture.md).

## Tech stack

- **Go** with Charm v2: `charm.land/wish/v2`, `charm.land/ssh`, `charm.land/bubbletea/v2`, `charm.land/bubbles/v2`, `charm.land/lipgloss/v2`
- **SQLite** via pure-Go `modernc.org/sqlite` with embedded SQL migrations
- **Resend** for outbound mail and inbound `email.received` webhooks
- **Hack Club Nest** (systemd, IPv6-only SSH) + Cloudflare DNS + Nest domain proxy
- **GitHub Actions** CI: `gofmt`, `go vet`, tests, Linux build, and a short native fuzz smoke

## Honest limits

- **No web UI, no passwords, no password reset** — recovery uses one-time codes at `recover@` and backup keys.
- **Registration is invite-only** — invite codes are single-use and expire after 15 minutes; public endpoints work without an account.
- **IPv6 and port `2222`** — required to reach the Nest container; there is no port 22 listener.
- **Resend free tier** — sending and receiving share the free quota, with local rate limits (10 recipients/day and 3 messages/min per user, 60 recipients/day global, max 10 recipients per message).
- **Not built** — attachments UI, Gmail/IMAP linking, self-hosted SMTP/MX, folders/labels, and a guest/read-only demo are intentionally deferred. Deleting a conversation removes the shmail copy; it does not recall mail already delivered elsewhere.

## Docs

- [docs/usage.md](docs/usage.md) — full feature guide, screenshots, TUI/chat commands, and command mode
- [docs/development.md](docs/development.md) — local development, environment variables, testing, and deployment notes
- [docs/architecture.md](docs/architecture.md) — package map, data flow, schema/migration notes, and security boundaries
- [docs/runbook.md](docs/runbook.md) — deploy, backup, restore, rollback, and migration/index drills
- [docs/plan.md](docs/plan.md) — product plan, scope, non-goals, and milestones
- [docs/roadmap.md](docs/roadmap.md) — build log and remaining ship checklist
- [docs/backlog.md](docs/backlog.md) — extended backlog and execution notes
- [docs/clanker-submission.md](docs/clanker-submission.md) — ready-to-paste Clanker submission copy and checklist
- [docs/attachments-spike.md](docs/attachments-spike.md) — attachment MIME/Resend research and future design (deferred; no UI yet)
- [docs/guest-demo.md](docs/guest-demo.md) — proposal for guest/read-only demo access (not implemented; needs approval)
- [CHANGELOG.md](CHANGELOG.md) — human-readable release summary
- [AGENTS.md](AGENTS.md) — repo guide for coding agents and contributors
