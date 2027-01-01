# shmail

**Email over SSH.** No passwords, no browser, no app install — and no web UI at all. Connect with your SSH key and read and send real email from a Bubble Tea TUI in your terminal.

## Start using it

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

## What it is

- **Real email over SSH** — one threaded timeline, compose/reply/forward, drafts, templates, FTS5 search, spam filtering, scheduled sends, mbox import/export, and a durable outbound queue.
- **Built-in IRC-style chat** — `:irc` opens channels and DMs with ranks, modes, bans, invites, mentions, search, replies, and edit/delete audit.
- **Presence and public endpoints** — `who@`, `finger@`, `whois@`, `status@`, and `help@` answer over SSH.
- **Command mode** — `search`, `read`, `send`, `export`/`import`, `chat`, `audit`, `who`, and more over non-interactive SSH with `--json` output.
- **Account safety** — public keys only, backup keys, hashed one-time recovery codes, live sessions, activity log, and owner-only invites/audit.

![shmail demo — inbox, reply, recovery codes, settings, compose](docs/demo.gif)

For the full feature guide, screenshots, TUI/chat commands, and command-mode examples, see [docs/usage.md](docs/usage.md). For local setup, configuration, testing, and deployment, see [docs/development.md](docs/development.md).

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

Built for [Hack Club Clanker](https://clanker.hackclub.com/).
