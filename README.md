# shmail

**Email over SSH.** No passwords, no browser, no app install — and no web UI at all. Connect with your SSH key, read and send real email from a Bubble Tea TUI.

```bash
ssh register@shmail.vaultless.dev -p 2222   # claim a username with an invite code
ssh <username>@shmail.vaultless.dev -p 2222 # open your inbox
```

shmail runs on [Hack Club Nest](https://hackclub.com/nest/), so SSH uses port `2222` and an IPv6-capable connection. Mail is sent and received through Resend.

![shmail demo — inbox, reply, recovery codes, settings, compose](docs/demo.gif)

Screenshots from the real Bubble Tea TUI over local demo data (`go run ./cmd/uilab`): [inbox](docs/screenshots/inbox.png) · [reply](docs/screenshots/reply.png) · [recovery codes](docs/screenshots/recovery.png) · [settings](docs/screenshots/settings.png) · [activity](docs/screenshots/activity.png) · [delete account](docs/screenshots/delete.png) · [compose](docs/screenshots/compose.png).

## What you can do

- **Register over SSH** — `register@` accepts any SSH key; enter a single-use invite code minted by the owner (15-minute TTL), pick a username, and the key is enrolled as your credential. New accounts land with an unread welcome message showing their SSH command and safety reminders.
- **Read and send mail** — one timeline for incoming (`from:`) and outgoing (`to:`) threads, threaded by `In-Reply-To`/`References` with subject fallback; quoted blocks collapse by default and toggle with `z`; `[`/`]` jump between messages in long threads, and URLs in message bodies are underlined as links.
- **Compose** — new mail, reply, reply-all, forward, CC/BCC, multiple recipients, and saved drafts (`:drafts`) that survive a dropped session.
- **Delivery visibility** — queued/sent/failed states with `:retry`, plus Resend delivery events (delivered, bounced, complained, delayed, failed).
- **Search** — SQLite FTS5 full-text search over message bodies, subjects, and addresses, with matching-snippet previews plus `from:`, `to:`, `subject:`, `is:unread`, `is:read`, `is:spam`, `before:`, and `after:` operators.
- **Built-in IRC-style chat** — `:irc` opens a self-contained terminal chat workspace with `#channels`, persisted history, live polling, IRC-style ranks (`~ & @ % +` for founder/admin/op/halfop/voice), and channel modes (`+m`, `+t`, `+n`, `+i`, `+k`, `+b`). Mentions highlight and ring a bell, unread mention badges appear in the channel list, `/search` uses FTS5 with snippets, `/list` shows the channel directory, `/who`/`/whois`/`/info` show members/modes/bans/invites, and `/export` dumps a channel. No external IRC server or network is required.
- **Presence over SSH** — `ssh who@shmail.vaultless.dev -p 2222` lists who is online with idle state, away messages, and active chat channels; chat members show online/idle markers. `ssh <user>@... "who"` works from command mode too.
- **SSH command mode** — `search`, `read`, `send`, `export`/`mbox`, `raw`, `status`, `contacts`, `rules`, `retry`, `chat export`, and `who` over non-interactive SSH, with `--json` output for scripting.
- **Spam filtering** — local heuristics, SPF/DKIM/DMARC signals, sender burst detection, a per-user Bayesian learner, allowlist/blocklist (`:allow`, `:unallow`, `:block`, `:unblock`, `:rules`), hidden spam threads, and `:spam`/`:not-spam`/`:spam-view`.
- **Account safety** — `:keys` lists keys with fingerprints, labels, added and last-used dates; `:keys add` enrolls a pasted public key; `:keys remove <n>` revokes one (never the last key); `:keys label <n> <name>` renames.
- **Profile** — `:settings` edits your display name, mail signature, IANA timezone, and theme (`auto` follows the terminal, or force `dark`/`light`); the display name is shown on outbound `From` while the address always stays your authenticated account address, and all timestamps render in your chosen timezone.
- **Account activity** — `:activity` shows recent logins, SSH key changes, recovery-code actions, and settings updates for your account.
- **Account deletion** — `:delete` permanently deletes a non-owner account after typing the username to confirm, removing its keys, mail, drafts, rules, recovery codes, and activity; the owner account is protected.
- **Recovery** — `:recovery` generates eight one-time recovery codes (shown once, stored only as SHA-256 hashes). `ssh recover@shmail.vaultless.dev -p 2222` redeems one to enroll a new key. The owner can mint a one-time code for a locked-out user with `:recover <username>` and inspect accounts with `:users`.
- **Owner tools** — `:invite` mints a single-use 15-minute invite code; `:recover`, `:users`, `:invite` are owner-only.

The live Nest deployment serves the inbox, sending, inbound webhook, spam filter, and the account-safety, settings, and activity commands above.

## Account recovery and honest limits

There is **no password reset** and **no email-based recovery** — you can't email someone locked out of their email. Instead:

1. Add a backup key while signed in with `:keys add`.
2. Generate one-time recovery codes with `:recovery` and store them offline.
3. If you lose every key, connect with a new key to `recover@` and enter your username plus a recovery code. The code is burned and the new key is enrolled.
4. If you lose your codes too, ask the owner: `:recover <username>` mints a fresh one-time code.

Only public keys and SHA-256 fingerprints are stored — never private keys. Recovery codes are stored as SHA-256 hashes only.

## TUI commands

Type `:` in the inbox to open the command palette, or press `?` for the key map.

| Command | What it does |
| --- | --- |
| `:compose` / `c` | Write a new message |
| `:reply-all`, `:forward` | Reply to everyone or forward the selected thread |
| `:drafts` | Resume or delete saved drafts |
| `:refresh` | Sync mail from Resend |
| `:retry` | Resend the failed message in the selected thread |
| `:keys`, `:keys add`, `:keys remove <n>`, `:keys label <n> <name>` | Manage SSH keys |
| `:irc` / `:chat` | Open the built-in IRC-style chat workspace |
| `:settings` | Edit display name, mail signature, timezone, and theme |
| `:activity` | Show recent account security activity |
| `:delete` | Permanently delete your account (non-owner) |
| `:recovery` | Generate one-time recovery codes |
| `:recover <username>` | Mint a one-time recovery code for a user (owner) |
| `:users` | List accounts, key counts, and recovery codes (owner) |
| `:invite` | Mint a 15-minute invite code (owner) |
| `/` | Search the timeline |
| `:allow`, `:unallow`, `:block`, `:unblock`, `:rules` | Manage mail rules |
| `:spam`, `:not-spam`, `:spam-view` | Mark, restore, or view spam |
| `:raw`, `:contacts`, `:read-all` | Inspect raw mail, list contacts, mark everything read |
| `:help`, `:q` | Help or close the session |

Keys: `j`/`k` or arrows move, `enter` opens, `esc` goes back, `c` compose, `r` reply, `a` reply-all, `f` forward, `u` toggle read, `n` next unread, `z` toggle quoted text, `[`/`]` previous/next message in a thread, `/` search, `:` command palette, `?` help, `q` quit. Search and the command palette keep `up`/`down` input history; compose To/Cc/Bcc fields suggest contacts from mail history (`up`/`down` choose, `tab` inserts). Bracketed paste works in wizards and inputs (invite codes, recovery codes, usernames, public keys, compose, search).

## Built-in IRC-style chat

Type `:irc` (or `:chat`) in the inbox to switch to a terminal chat workspace; `esc` returns to mail. Channels, members, ranks, modes, bans, invites, and messages live in the same SQLite database — there is no external IRC server.

- **Ranks** mirror IRC prefixes: founder `~`, admin `&`, op `@`, halfop `%`, voice `+`, then ordinary members. The first user to join a new channel becomes its founder; if the founder parts, the highest-ranked remaining member is promoted.
- **Channel modes**: `+m` moderated (only voiced and above can speak), `+t` topic lock (halfop and above can change the topic), `+n` no external messages, `+i` invite-only, `+k <key>` join key, `+b <mask>` username ban mask.
- **Commands** typed in the chat input: `/join [#channel] [key]`, `/part`, `/topic [text]`, `/mode <modes>` (for example `/mode +m`, `/mode +o maya`, `/mode +b arjun`), `/op`, `/deop`, `/voice`, `/devoice`, `/halfop`, `/dehalfop`, `/kick <nick> [reason]`, `/ban`, `/unban`, `/invite <nick>`, `/me <text>`, `/names`, `/list` (channel directory with topics and member counts), `/who [#channel]`, `/whois <nick>`, `/info` (members/modes/bans/invites modal), `/search <query>` (FTS5 snippets; `esc` clears), `/export [#channel]`, `/help`, `/quit`.
- **Keys**: `tab`/`shift+tab` switch channels, `pgup`/`pgdown` scroll the buffer, `up`/`down` recall input history, `enter` sends, `esc` clears search/directory/export or returns to mail. `@username` mentions highlight and trigger a bell + window title when new; the channel list shows `@N` mention counts.

## Command mode over SSH

The same SSH key auth also exposes non-interactive commands — no HTTP API, just `ssh`:

```bash
ssh oliver@shmail.vaultless.dev -p 2222 "search maya"
ssh oliver@shmail.vaultless.dev -p 2222 "search --json maya"
ssh oliver@shmail.vaultless.dev -p 2222 "read 1"
ssh oliver@shmail.vaultless.dev -p 2222 "read --json 1"
ssh oliver@shmail.vaultless.dev -p 2222 "send --to maya@chen.dev --subject hello" < message.txt
ssh oliver@shmail.vaultless.dev -p 2222 "export" > inbox.mbox
ssh oliver@shmail.vaultless.dev -p 2222 "export --json" > inbox.json
ssh oliver@shmail.vaultless.dev -p 2222 "raw 1"
ssh oliver@shmail.vaultless.dev -p 2222 "status"
ssh oliver@shmail.vaultless.dev -p 2222 "contacts"
ssh oliver@shmail.vaultless.dev -p 2222 "rules"
ssh oliver@shmail.vaultless.dev -p 2222 "retry <message-id>"
ssh oliver@shmail.vaultless.dev -p 2222 "chat export #general"
ssh who@shmail.vaultless.dev -p 2222
```

`search` prints matching threads with ids and matching snippets; `read` prints one thread's messages; `send` reads the body from stdin and uses the same outbound validation, signature, rate limits, and `From` rules as the TUI; `export` (alias `mbox`) writes matching messages as an mbox stream, escaping `From ` lines in bodies; `raw` prints stored messages with full headers. `status`, `contacts`, `rules`, and `retry` expose account/mailbox status, known contacts, allow/block lists, and failed-send retry. `chat export [#channel]` exports a joined channel. `search`, `read`, `export`, `status`, `contacts`, `rules`, `retry`, and `chat export` accept `--json`; `who@` is a public presence directory (any SSH key, no account required). Use `help` for usage. Commands are available to registered accounts after key auth; `register@` and `recover@` remain interactive wizards.

## How it works

- **Go + Charm v2**: `charm.land/wish/v2`, `charm.land/ssh`, `charm.land/bubbletea/v2`, `charm.land/bubbles/v2`, `charm.land/lipgloss/v2`.
- **SQLite**, pure Go (no CGO), embedded SQL migrations applied at startup.
- **Resend** for outbound send and inbound receiving (`email.received` webhook). HTTP exists only for that webhook; it is Svix-verified, deduped on Resend `email_id`, and sanitizes inbound text before storing/rendering.
- **Outbound rate limits**: 10/day and 3/minute per user, plus a global 60/day budget (`SHMAIL_DAILY_SEND_BUDGET`), leaving headroom under Resend's free 100/day quota that inbound mail also draws from.
- **From is never client-supplied**: outbound mail always uses the authenticated user's address; `:settings` only controls the display name and signature.

## Local development

```bash
cp .env.example .env   # fill in RESEND_API_KEY / RESEND_WEBHOOK_SECRET for real mail
SHMAIL_SEED_DEMO=1 go run ./cmd/shmail
# in another terminal:
ssh -p 2222 register@localhost
# local demo invite code: SH-7K2Q-9FMA
# SHMAIL_SEED_DEMO seeds demo mail plus #general/#dev chat channels and messages.
```

Other useful commands:

```bash
go test ./... -count=1
go vet ./...
gofmt -l .
go run ./cmd/uilab                      # interactive UI lab over fake data
go run ./cmd/uilab -dump -state inbox   # render one frame
go run ./cmd/uilab -state chat         # interactive chat demo (also chat-info, chat-directory, chat-search, chat-export)
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o shmail ./cmd/shmail
```

Configuration is environment-only: `SHMAIL_DOMAIN`, `SHMAIL_OWNER`, `SHMAIL_DB`, `SHMAIL_SSH_ADDR`, `SHMAIL_HTTP_ADDR`, `SHMAIL_DAILY_SEND_BUDGET`, `RESEND_API_KEY`, `RESEND_WEBHOOK_SECRET`, `SHMAIL_SEED_DEMO`. Never commit `.env` or secrets.

## Deployment notes

- `deploy/shmail.service` is the Nest systemd unit (static binary under `/root/shmail`, env in `/root/shmail/.env`).
- Cloudflare AAAA `shmail.vaultless.dev` points at the Nest container IPv6 (DNS-only); SSH listens on `:2222`.
- Nest's domain proxy terminates TLS and forwards the Resend webhook to the private HTTP listener; the webhook URL is `https://shmail.oliverbigbee.hackclub.app/webhooks/resend`.
- The SSH host key and SQLite database live together in `SHMAIL_DB`'s directory.

## Docs

- [docs/plan.md](docs/plan.md) — product plan: scope, non-goals, architecture, data model, auth, recovery, TUI, milestones, risks, testing
- [docs/roadmap.md](docs/roadmap.md) — build log and remaining ship checklist
- [docs/backlog.md](docs/backlog.md) — massive overnight backlog with a 6-hour execution plan and 50+ deep projects
- [docs/clanker-submission.md](docs/clanker-submission.md) — ready-to-paste Clanker submission copy and checklist
- [AGENTS.md](AGENTS.md) — repo guide for coding agents and contributors

Built for [Hack Club Clanker](https://clanker.hackclub.com/).
