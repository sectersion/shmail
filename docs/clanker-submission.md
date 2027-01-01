# Clanker submission packet

Ready-to-paste copy for [clanker.hackclub.com](https://clanker.hackclub.com/). The submission form also asks for a screenshot, your name, birthday, and address — those are Oliver's to fill in.

## Short description

**shmail — email over SSH.** No passwords, no browser, no app install, and no web UI at all. Connect with your SSH key, claim a username, and read and send real email from a Bubble Tea TUI in your terminal.

## Try it

```bash
ssh register@shmail.vaultless.dev -p 2222
```

The server runs on Hack Club Nest, so port `2222` and an IPv6-capable connection are required. Registration needs a single-use invite code minted by the owner with `:invite` (valid for 15 minutes); include a fresh code with the submission or mint one right before sending reviewers through.

Repo: https://github.com/sectersion/shmail

## What it does

- Register over SSH with any public key and an owner-minted single-use invite code.
- One timeline for incoming (`from:`) and outgoing (`to:`) threads, threaded by `In-Reply-To`/`References`.
- Compose, reply, reply-all, forward, CC/BCC, drafts, search operators, and quoted-text collapsing.
- Real delivery through Resend, with queued/sent/failed states, `:retry`, and delivery events.
- Inbound mail arrives through a Svix-verified, idempotent Resend `email.received` webhook.
- Spam filtering with local heuristics, SPF/DKIM/DMARC signals, a per-user Bayesian learner, allow/block lists, and hidden spam.
- Account safety: multiple SSH keys, fingerprints and last-used dates, hashed one-time recovery codes, `recover@` wizard, security activity log, per-account settings (display name, signature, timezone, theme), and non-owner account deletion.
- Built-in IRC-style chat: `:irc` channels, ranks, modes, bans, invites, mentions with bell/title notifications, unread mention badges, FTS5 `/search`, channel directory (`/list`), `/who`, `/whois`, `/info`, `/export`, and input history.
- Presence: `ssh who@shmail.vaultless.dev -p 2222` lists online users, idle state, away messages, and active chat channels; chat members show online/idle markers.
- SSH command mode v2: `search`, `read`, `send`, `export`/`mbox`, `raw`, `status`, `contacts`, `rules`, `retry`, `chat export`, and `who`, with `--json` output for scripting.

## How it was built

Go + Charm v2 (`wish/v2`, `ssh`, `bubbletea/v2`, `bubbles/v2`, `lipgloss/v2`), pure-Go SQLite with embedded migrations, Resend for outbound and inbound mail, deployed as a static Linux binary under systemd on Hack Club Nest. The only HTTP surface is the Resend webhook; everything users touch is SSH.

## Screenshot / demo

- Demo GIF: `docs/demo.gif`
- Inbox screenshot: `docs/screenshots/inbox.png`
- Settings screenshot: `docs/screenshots/settings.png`
- Chat demo: `go run ./cmd/uilab -state chat` (also `chat-info`, `chat-directory`, `chat-search`, `chat-export`; VHS tape in `docs/demo-chat.tape`)
- Presence: `ssh who@shmail.vaultless.dev -p 2222`

## Submission checklist

- [ ] Mint a fresh invite code (or decide how reviewers get one).
- [ ] Paste the short description and repo link.
- [ ] Attach a screenshot (inbox or settings).
- [ ] Fill in name, birthday, and address.
- [ ] Submit and mark the roadmap item done.
