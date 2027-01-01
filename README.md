# shmail

**Email over SSH.** No passwords, no browser, no app install — and no web UI at all. Connect with your SSH key, read and send real email from a Bubble Tea TUI.

```bash
ssh register@shmail.vaultless.dev -p 2222   # claim a username with an invite code
ssh <username>@shmail.vaultless.dev -p 2222 # open your inbox

ssh who@shmail.vaultless.dev -p 2222        # public presence directory
ssh finger@shmail.vaultless.dev -p 2222     # public user directory with presence
ssh whois@shmail.vaultless.dev -p 2222      # public channel directory and lookups
ssh help@shmail.vaultless.dev -p 2222       # public help
ssh status@shmail.vaultless.dev -p 2222     # public service status and send budget
```

shmail runs on [Hack Club Nest](https://hackclub.com/nest/), so SSH uses port `2222` and an IPv6-capable connection. Mail is sent and received through Resend.

![shmail demo — inbox, reply, recovery codes, settings, compose](docs/demo.gif)

Screenshots from the real Bubble Tea TUI over local demo data (`go run ./cmd/uilab`): [inbox](docs/screenshots/inbox.png) · [reply](docs/screenshots/reply.png) · [recovery codes](docs/screenshots/recovery.png) · [settings](docs/screenshots/settings.png) · [activity](docs/screenshots/activity.png) · [delete account](docs/screenshots/delete.png) · [compose](docs/screenshots/compose.png) · [chat](docs/screenshots/chat.png). A chat walkthrough GIF lives at [docs/demo-chat.gif](docs/demo-chat.gif).

## What you can do

- **Register over SSH** — `register@` accepts any SSH key; enter a single-use invite code minted by the owner (15-minute TTL), pick a username, and the key is enrolled as your credential. New accounts land with an unread welcome message showing their SSH command and safety reminders.
- **Read and send mail** — one timeline for incoming (`from:`) and outgoing (`to:`) threads, threaded by `In-Reply-To`/`References` with subject fallback; quoted blocks collapse by default and toggle with `z`; `[`/`]` jump between messages in long threads, and URLs in message bodies are underlined links (clickable OSC 8 hyperlinks in live terminals that support them). Unread state is tracked per message: `u` in a thread preview toggles the current incoming message's read marker, `N` (or `:first-unread`) jumps to the first unread conversation and scrolls to its first unread message, and `n` moves to the next unread thread.
- **Compose** — new mail, reply, reply-all, forward, CC/BCC, multiple recipients, and saved drafts (`:drafts`) that survive a dropped session. Drafts keep version history (`h` in the drafts modal restores or deletes older snapshots), and reusable compose templates live in `:templates` (`:template add <name> <body>`, `:template delete <name>`, or `ctrl+t` while composing).
- **Delivery visibility and durable queue** — queued/sent/failed states with `:retry`, plus Resend delivery events (delivered, bounced, complained, delayed, failed). A background worker drains queued outbound mail, retries transient failures with exponential backoff and stable `Idempotency-Key` headers so a retry cannot double-send, and recovers leases left behind by a restart; terminal failures (quota, bad key, rejected message) surface as failed for manual retry. Scheduled sends pick a future UTC time (`ctrl+g` in compose or `send --at`), reserve rate-limit slots for that send window, are listed in `:scheduled`, and can be cancelled or rescheduled until the worker claims them.
- **Search** — SQLite FTS5 full-text search over message bodies, subjects, and addresses, ranked by BM25 with matching terms highlighted in results and previews, plus `from:`, `to:`, `subject:`, `is:unread`, `is:read`, `is:spam`, `before:`, and `after:` operators. Recent queries persist across sessions (`up`/`down` in search), `:save-search <name>` saves the current query, and `:saved` opens saved searches plus recent history.
- **Built-in IRC-style chat** — `:irc` opens a self-contained terminal chat workspace with `#channels`, direct conversations (`/query <nick>`, `/msg <nick> <text>`), persisted history, live polling, replies, message edit/delete with an audit trail, `/more` pagination, rate limiting, IRC-style ranks (`~ & @ % +` for founder/admin/op/halfop/voice), and channel modes (`+m`, `+t`, `+n`, `+i`, `+k`, `+b`). Mentions highlight and notify, unread mention badges appear in the channel list, `/search` uses FTS5 with snippets, `/list` shows the channel directory, `/who`/`/whois`/`/info` show members/modes/bans/invites (the `/info` moderation modal lets `j`/`k` select a ban or invite and `x` unban/revoke it), `/uninvite <nick>` revokes a pending invite, `/export` dumps a channel, inline `code` spans are styled, links in chat are clickable OSC 8 hyperlinks where supported, and timestamps can be toggled with `ctrl+t` or `/timestamps [on|off]`. `/away [message]` sets (or clears) an away status. No external IRC server or network is required.
- **Presence over SSH** — `ssh who@shmail.vaultless.dev -p 2222` lists who is online with idle state, away messages, and active chat channels (`"who --json"` for scripts); chat members show online/idle markers. `ssh <user>@... "who"` (or `"who --json"`) works from command mode too. `ssh finger@shmail.vaultless.dev -p 2222 "finger [--json] [username]"` is a public user directory with presence and public channels, and `ssh whois@shmail.vaultless.dev -p 2222 "whois [--json] [#channel|username]"` lists public channels or shows channel members/modes or a visible user. Accounts can hide from these directories (and from `who@`) with `:settings` → public directory off.
- **SSH command mode** — `search`, `read`, `send` (including `--at` scheduling), `export`/`mbox`, `import`, `raw`, `status`, `contacts`, `rules`, `retry`, `schedule list|cancel|reschedule`, `chat list|send|log|who|export`, `audit` (owner only), and `who` over non-interactive SSH, with `--json` output for scripting. Public `status@`, `help@`, `finger@`, and `whois@` endpoints answer any SSH key; an enrolled key connecting to `status@` also sees its own mailbox summary and send limits.
- **Mbox import** — `ssh <user>@... "import [--json]" < inbox.mbox` parses an mbox stream (including mboxrd-style `From ` escaping), imports messages into the timeline, threads by `In-Reply-To`/`References` with subject fallback, sanitizes bodies, and skips messages already stored with the same `Message-ID`.
- **Spam filtering and review** — local heuristics, SPF/DKIM/DMARC signals, sender burst detection, a per-user Bayesian learner, allowlist/blocklist (`:allow`, `:unallow`, `:block`, `:unblock`, and the interactive `:rules` modal with add/remove), hidden spam threads, and `:spam`/`:not-spam`/`:spam-view`. Spam view shows each thread's score and reasons and acts as a quarantine queue: `r` restores to the inbox (training ham), `s` trains the classifier as spam, and `d` permanently deletes after a second `d` confirmation.
- **Account safety** — `:keys` lists keys with fingerprints, labels, added and last-used dates; `:keys add` enrolls a pasted public key; `:keys remove <n>` revokes one (never the last key); `:keys label <n> <name>` renames. `:sessions` lists your live SSH sessions with remote address, key fingerprint, connected time, and idle/current markers; press `x` to disconnect another session (the current one stays protected; live session state is in memory and resets on server restart).
- **Profile** — `:settings` edits your display name, mail signature, IANA timezone, theme (`auto` follows the terminal, or force `dark`/`light`), and terminal notifications (`on` rings the bell and updates the window title for new unread mail and chat mentions; `off` silences both); the display name is shown on outbound `From` while the address always stays your authenticated account address, all timestamps render in your chosen timezone, and public directory (`on`/`off`) controls whether your account appears in `finger@`, `whois@` user lookups, and `who@`. Both palettes meet WCAG AA text contrast, layouts fit terminals down to 60×20, and state is never conveyed by color alone (selected rows use `›`, unread uses `●` plus bold, toasts use `✓`/`!`, errors are prefixed with `!`).
- **Account activity** — `:activity` shows recent logins, SSH key changes, recovery-code actions, and settings updates for your account. Add filters after the command (`kind:login actor:oliver since:2027-01-01 before:2027-01-02 maya`), press `/` to edit, and `c` to clear.
- **Account deletion** — `:delete` permanently deletes a non-owner account after typing the username to confirm, removing its keys, mail, drafts, rules, recovery codes, and activity; the owner account is protected.
- **Recovery** — `:recovery` generates eight one-time recovery codes (shown once, stored only as SHA-256 hashes). `ssh recover@shmail.vaultless.dev -p 2222` redeems one to enroll a new key. The owner can mint a one-time code for a locked-out user with `:recover <username>` and inspect accounts with `:users`.
- **Owner tools** — `:invite` mints a single-use 15-minute invite code; `:recover`, `:users`, `:invite`, and `:audit` are owner-only. `:audit` opens a read-only operational console with the global send budget, all live SSH sessions, recent suspicious auth incidents, and recent account events across every account; `ssh <owner>@... "audit [--json]"` prints the same snapshot from command mode.

The live Nest deployment serves every feature above: the inbox, sending, inbound webhook, spam filter, chat workspace, command mode, mbox import/export, presence and public status/help endpoints, and the account-safety, settings, session, notification, and activity features.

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
| `:drafts` | Resume or delete saved drafts (`h` opens draft history) |
| `:scheduled` | List scheduled sends; `r` reschedules and `d` cancels |
| `:saved` | Open saved searches and recent query history |
| `:save-search <name>` | Save the current search query |
| `:templates`, `:template add <name> <body>`, `:template delete <name>` | Manage compose templates |
| `:sessions` | List active SSH sessions and disconnect another with `x` |
| `:refresh` | Sync mail from Resend |
| `:retry` | Resend the failed message in the selected thread |
| `:keys`, `:keys add`, `:keys remove <n>`, `:keys label <n> <name>` | Manage SSH keys |
| `:irc` / `:chat` | Open the built-in IRC-style chat workspace |
| `:settings` | Edit display name, mail signature, timezone, theme, terminal notifications, and public directory visibility |
| `:activity [filter]` | Show account security activity, optionally filtered by `kind:`, `actor:`, `since:`, `before:`, or text |
| `:delete` | Permanently delete your account (non-owner) |
| `:recovery` | Generate one-time recovery codes |
| `:recover <username>` | Mint a one-time recovery code for a user (owner) |
| `:users` | List accounts, key counts, and recovery codes (owner) |
| `:invite` | Mint a 15-minute invite code (owner) |
| `/` | Search the timeline |
| `:allow`, `:unallow`, `:block`, `:unblock`, `:rules` | Manage mail rules |
| `:spam`, `:not-spam`, `:spam-view` | Mark, restore, or review spam (`r` restore, `s` train spam, `d` delete twice) |
| `:raw`, `:contacts`, `:read-all` | Inspect raw mail (pretty headers + scroll), list contacts, mark everything read |
| `:help`, `:q` | Help or close the session |

Keys: `j`/`k` or arrows move, `enter` opens, `esc` goes back, `c` compose, `r` reply, `a` reply-all, `f` forward, `u` toggle read (thread in list, current incoming message in preview), `n` next unread, `N` first unread, `z` toggle quoted text, `[`/`]` previous/next message in a thread, `/` search, `:` command palette, `?` help, `q` quit. Search and the command palette keep `up`/`down` input history; compose To/Cc/Bcc fields suggest contacts from mail history (`up`/`down` choose, `tab` inserts); `ctrl+t` opens templates in compose and `ctrl+g` schedules the draft for a future UTC time. In `:scheduled`, `j`/`k` select, `r` reschedules, `d` cancels, and `R` refreshes. In `:drafts`, `h` opens draft history (`enter` restores, `d` deletes a snapshot). In `:sessions`, `r` refreshes and `x` disconnects another session. In `:activity`, `/` edits the filter and `c` clears it. In `:rules`, `a` adds an allowlist entry, `b` adds a blocklist entry, `d` removes the selected rule, and `r` refreshes. In `:spam-view`, `r` restores, `s` trains spam, and `d` twice deletes. In `:raw`, `p` toggles pretty headers and `↑/↓`, `PgUp`/`PgDn`, `g`/`G` scroll; long lines wrap instead of being cut off. Bracketed paste works in wizards and inputs (invite codes, recovery codes, usernames, public keys, compose, search).

## Built-in IRC-style chat

Type `:irc` (or `:chat`) in the inbox to switch to a terminal chat workspace; `esc` returns to mail. Channels, members, ranks, modes, bans, invites, and messages live in the same SQLite database — there is no external IRC server.

- **Ranks** mirror IRC prefixes: founder `~`, admin `&`, op `@`, halfop `%`, voice `+`, then ordinary members. The first user to join a new channel becomes its founder; if the founder parts, the highest-ranked remaining member is promoted.
- **Channel modes**: `+m` moderated (only voiced and above can speak), `+t` topic lock (halfop and above can change the topic), `+n` no external messages, `+i` invite-only, `+k <key>` join key, `+b <mask>` username ban mask.
- **Commands** typed in the chat input: `/join [#channel] [key]`, `/part`, `/topic [text]`, `/mode <modes>` (for example `/mode +m`, `/mode +o maya`, `/mode +b arjun`), `/op`, `/deop`, `/voice`, `/devoice`, `/halfop`, `/dehalfop`, `/kick <nick> [reason]`, `/ban`, `/unban`, `/invite <nick>`, `/uninvite <nick>`, `/me <text>`,  `/names`, `/list` (channel directory with topics and member counts), `/who [#channel]`, `/whois <nick>`, `/info` (moderation modal: members, mode legend, bans, invites; `j`/`k` select, `x` unban/revoke),  `/query <nick>` (open a direct conversation), `/msg <nick> <text>` (send a DM without switching), `/reply <message-id> <text>`, `/edit <message-id> <text>`, `/delete <message-id>`, `/more` (load older messages), `/timestamps [on|off]` (toggle message timestamps), `/away [message]` (set away, or clear with no message), `/search <query>` (FTS5 snippets; `esc` clears), `/export [#channel]`, `/help`, `/quit`.
- **Keys**: `tab`/`shift+tab` switch channels and DMs, `pgup`/`pgdown` scroll the buffer, `up`/`down` recall input history, `ctrl+t` toggles timestamps, `enter` sends, `esc` clears search/directory/export or returns to mail. `@username` mentions highlight and trigger a bell + window title when new unless terminal notifications are off in `:settings`; the channel list shows `@N` mention counts. Direct conversations live alongside channels in your chat sidebar and `chat list`.

## Command mode over SSH

The same SSH key auth also exposes non-interactive commands — no HTTP API, just `ssh`:

```bash
ssh oliver@shmail.vaultless.dev -p 2222 "search maya"
ssh oliver@shmail.vaultless.dev -p 2222 "search --json maya"
ssh oliver@shmail.vaultless.dev -p 2222 "read 1"
ssh oliver@shmail.vaultless.dev -p 2222 "read --json 1"
ssh oliver@shmail.vaultless.dev -p 2222 "send --to maya@chen.dev --subject hello" < message.txt
ssh oliver@shmail.vaultless.dev -p 2222 "send --at \"2027-01-02 14:00\" --to maya@chen.dev --subject later" < message.txt
ssh oliver@shmail.vaultless.dev -p 2222 "export" > inbox.mbox
ssh oliver@shmail.vaultless.dev -p 2222 "export --json" > inbox.json
ssh oliver@shmail.vaultless.dev -p 2222 "import" < inbox.mbox
ssh oliver@shmail.vaultless.dev -p 2222 "import --json" < inbox.mbox
ssh oliver@shmail.vaultless.dev -p 2222 "raw 1"
ssh oliver@shmail.vaultless.dev -p 2222 "status"
ssh oliver@shmail.vaultless.dev -p 2222 "contacts"
ssh oliver@shmail.vaultless.dev -p 2222 "rules"
ssh oliver@shmail.vaultless.dev -p 2222 "retry <message-id>"
ssh oliver@shmail.vaultless.dev -p 2222 "schedule list"
ssh oliver@shmail.vaultless.dev -p 2222 "schedule reschedule <message-id> \"2027-01-02 14:00\""
ssh oliver@shmail.vaultless.dev -p 2222 "schedule cancel <message-id>"
ssh oliver@shmail.vaultless.dev -p 2222 "audit --json"
ssh oliver@shmail.vaultless.dev -p 2222 "chat list"
ssh oliver@shmail.vaultless.dev -p 2222 "chat send #general hello"
ssh oliver@shmail.vaultless.dev -p 2222 "chat log #general"
ssh oliver@shmail.vaultless.dev -p 2222 "chat who #general"
ssh oliver@shmail.vaultless.dev -p 2222 "chat export #general"
ssh who@shmail.vaultless.dev -p 2222
ssh who@shmail.vaultless.dev -p 2222 "who --json"
ssh status@shmail.vaultless.dev -p 2222 "status --json"
ssh finger@shmail.vaultless.dev -p 2222 "finger --json"
ssh whois@shmail.vaultless.dev -p 2222 "whois #general"
ssh whois@shmail.vaultless.dev -p 2222 "whois --json maya"
ssh help@shmail.vaultless.dev -p 2222
```

`search` prints matching threads with ids and matching snippets; `read` prints one thread's messages; `send` reads the body from stdin and uses the same outbound validation, signature, rate limits, and `From` rules as the TUI (`--at` schedules it in UTC); `export` (alias `mbox`) writes matching messages as an mbox stream, escaping `From ` lines in bodies; `import` reads an mbox stream from stdin, dedupes by `Message-ID`, threads messages, and sanitizes bodies; `raw` prints stored messages with full headers. `status`, `contacts`, `rules`, `retry`, and `schedule` expose account/mailbox status, known contacts, allow/block lists, failed-send retry, and scheduled-send management; `audit` is the owner-only read-only snapshot of send budget, live sessions, suspicious auth incidents, and recent account events. `chat list|send|log|who|export` lists channels and DMs, sends, reads logs, shows members, and exports. `search`, `read`, `export`, `import`, `status`, `contacts`, `rules`, `retry`, `schedule`, `audit`, `who`, and every `chat` subcommand accept `--json`. Public endpoints: `who@` is the presence directory (filtered by directory visibility), `finger@` lists visible accounts with public channels and presence, `whois@` lists public channels and shows channel members/modes or visible-user details, `status@` reports read-only service status and the global send budget (an enrolled key also sees its own mailbox and per-user limits), and `help@` prints the onboarding reference — any SSH key works, no account required. Use `help` for command usage. Commands are available to registered accounts after key auth; `register@` and `recover@` remain interactive wizards.

## How it works

- **Go + Charm v2**: `charm.land/wish/v2`, `charm.land/ssh`, `charm.land/bubbletea/v2`, `charm.land/bubbles/v2`, `charm.land/lipgloss/v2`.
- **SQLite**, pure Go (no CGO), embedded SQL migrations applied at startup (currently 25 migrations covering mail, chat, search history, templates, draft revisions, notification settings, directory visibility, outbound queue state, scheduled sends, and per-message read markers).
- **Resend** for outbound send and inbound receiving (`email.received` webhook). HTTP exists only for that webhook; it is Svix-verified, deduped on Resend `email_id`, and sanitizes inbound text before storing/rendering.
- **Outbound rate limits**: 10/day and 3/minute per user, plus a global 60/day budget (`SHMAIL_DAILY_SEND_BUDGET`), leaving headroom under Resend's free 100/day quota that inbound mail also draws from.
- **SSH abuse protection**: per-IP connection rate limit (30/minute) and a temporary 10-minute block after 8 failed authentication attempts within 5 minutes; limiter state is in memory.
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
go test ./... -shuffle=on -count=1 -timeout 180s
bash scripts/fuzz.sh 10s                # native Go fuzz smoke (CI runs a 5s pass)
go vet ./...
gofmt -l .
go run ./cmd/uilab                      # interactive UI lab over fake data
go run ./cmd/uilab -dump -state inbox   # render one frame
go run ./cmd/uilab -state chat         # interactive chat demo (also chat-info, chat-directory, chat-search, chat-export)
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o shmail ./cmd/shmail
```

Configuration is environment-only and validated at startup; an invalid value stops the server with a clear error. Never commit `.env` or secrets.

| Variable | Default | Purpose |
|----------|---------|---------|
| `SHMAIL_DOMAIN` | `shmail.vaultless.dev` | Public mail domain; users get `<username>@<domain>`. |
| `SHMAIL_OWNER` | `oliver` | Owner username (valid non-reserved username); can register first without an invite and mint codes with `:invite`. |
| `SHMAIL_DB` | `data/shmail.db` | SQLite database path; the SSH host key is stored in the same directory. |
| `SHMAIL_SSH_ADDR` | `:2222` | SSH listen address for `register@`, `recover@`, public endpoints, and user sessions. |
| `SHMAIL_HTTP_ADDR` | `127.0.0.1:8789` | Resend webhook HTTP listener (bind `10.60.5.8:8789` on Nest). |
| `SHMAIL_DAILY_SEND_BUDGET` | `60` | Global outbound send budget per UTC day (at least 1). |
| `RESEND_API_KEY` | empty | Resend API key (`re_…`); leave empty for local dev without real mail. |
| `RESEND_WEBHOOK_SECRET` | empty | Resend webhook signing secret (`whsec_…`). |
| `SHMAIL_SEED_DEMO` | empty/false | Local only: seed the demo invite, mail, and chat data. |

## Deployment notes

- `deploy/shmail.service` is the Nest systemd unit (static binary under `/root/shmail`, env in `/root/shmail/.env`).
- Cloudflare AAAA `shmail.vaultless.dev` points at the Nest container IPv6 (DNS-only); SSH listens on `:2222`.
- Nest's domain proxy terminates TLS and forwards the Resend webhook to the private HTTP listener (`10.60.5.8:8789`); the webhook URL is `https://shmail.oliverbigbee.hackclub.app/webhooks/resend`. The container's own Caddy config is not used for shmail.
- The SSH host key and SQLite database live together in `SHMAIL_DB`'s directory.
- Backups and deploys: `scripts/backup-remote.sh` creates a fresh timestamped `/root/shmail/backups/<UTC timestamp>/` with a consistent, integrity-checked SQLite backup and the current binary; `scripts/deploy.sh` runs gofmt/vet/tests, builds, backs up, uploads, verifies sha256, swaps the binary, and checks migrations, listeners, and webhook responses; `scripts/restore-remote.sh <backup> --yes` restores a matching binary + DB pair after saving the current state. See [docs/runbook.md](docs/runbook.md) for backup, restore, and migration drills.

## Docs

- [docs/plan.md](docs/plan.md) — product plan: scope, non-goals, architecture, data model, auth, recovery, TUI, milestones, risks, testing
- [docs/roadmap.md](docs/roadmap.md) — build log and remaining ship checklist
- [docs/backlog.md](docs/backlog.md) — massive overnight backlog with a 6-hour execution plan and 50+ deep projects
- [docs/clanker-submission.md](docs/clanker-submission.md) — ready-to-paste Clanker submission copy and checklist
- [docs/architecture.md](docs/architecture.md) — package map, data flow, schema/migration notes, and security boundaries
- [docs/attachments-spike.md](docs/attachments-spike.md) — attachment MIME/Resend research and future design (deferred; no UI yet)
- [docs/guest-demo.md](docs/guest-demo.md) — proposal for guest/read-only demo access (not implemented; needs approval)
- [CHANGELOG.md](CHANGELOG.md) — human-readable release summary
- [docs/runbook.md](docs/runbook.md) — deploy, backup, restore, rollback, and migration/index drill procedures
- [AGENTS.md](AGENTS.md) — repo guide for coding agents and contributors

Built for [Hack Club Clanker](https://clanker.hackclub.com/).
