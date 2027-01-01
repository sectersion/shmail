# Clanker submission packet

Ready-to-paste copy for [clanker.hackclub.com](https://clanker.hackclub.com/). The submission form also asks for a screenshot, your name, birthday, and address — those are Oliver's to fill in.

## Short description

**shmail — email over SSH.** No passwords, no browser, no app install, and no web UI at all. Connect with your SSH key, claim a username with a one-time invite code, and read and send real email from a Bubble Tea TUI in your terminal. It also includes a self-contained IRC-style chat workspace, live presence, and non-interactive SSH commands for scripting.

## Try it

```bash
ssh register@shmail.vaultless.dev -p 2222   # claim a username with an invite code
ssh <username>@shmail.vaultless.dev -p 2222 # open your inbox
ssh who@shmail.vaultless.dev -p 2222        # public presence directory
ssh finger@shmail.vaultless.dev -p 2222     # public user directory with presence
ssh whois@shmail.vaultless.dev -p 2222      # public channel directory and lookups
ssh help@shmail.vaultless.dev -p 2222       # public help and onboarding
ssh status@shmail.vaultless.dev -p 2222     # public service status
```

The server runs on Hack Club Nest, so port `2222` and an IPv6-capable connection are required. Registration needs a single-use invite code minted by the owner with `:invite` (valid for 15 minutes); mint a fresh code right before sending reviewers through rather than pasting a static code in the submission. `who@`, `finger@`, `whois@`, `help@`, and `status@` work with any SSH key and need no account.

Repo: https://github.com/sectersion/shmail

## What it does

- **Email over SSH:** register with any public key and an owner-minted single-use invite code; no passwords, no keyboard-interactive auth, no web surface.
- **One timeline:** incoming threads show `from:`, outgoing show `to:`, threaded by `In-Reply-To`/`References` with subject fallback; quoted blocks collapse, long threads jump with `[`/`]`, per-message unread markers show new mail with `N`/`:first-unread` jumping to the first unread message, conversations delete with `d` twice (confirmed) or `:delete-thread`, and links are clickable OSC 8 hyperlinks in terminals that support them.
- **Compose and organize:** compose, reply, reply-all, forward, CC/BCC, saved drafts with version history and restore, reusable compose templates, and recipient autocomplete from mail history.
- **Real delivery through Resend:** queued/sent/failed states, a persistent retry queue with idempotency keys, scheduled sends, `:retry`, and delivery events; inbound mail arrives through a Svix-verified, idempotent Resend `email.received` webhook and is sanitized before rendering.
- **Search:** SQLite FTS5 full-text search ranked with BM25, highlighted matches, structured operators (`from:`, `to:`, `subject:`, `is:unread`, `is:spam`, `before:`, `after:`), persisted query history, and saved searches.
- **Spam filtering:** local heuristics, SPF/DKIM/DMARC signals, sender burst detection, a per-user Bayesian learner, allow/block lists, and hidden spam threads.
- **Built-in IRC-style chat:** `:irc` opens channels and DMs with persisted history, live polling, replies, edit/delete with an audit trail, pagination, rate limiting, IRC ranks (`~` `&` `@` `%` `+`), channel modes (`+m +t +n +i +k +b`), bans, invites with an interactive `/info` moderation modal, mentions with unread badges, FTS5 search, channel directory, `/who`/`/whois`/`/info`, `/export`, and `/away` status. No external IRC server is required.
- **Presence over SSH:** `ssh who@shmail.vaultless.dev -p 2222` lists online users, idle state, away messages, and active chat channels; chat shows online/idle markers. `finger@` is a public user directory with presence and public channels, and `whois@` lists public channels or shows channel members/modes and visible-user details; accounts can opt out of all three directories in `:settings`.
- **SSH command mode:** `search`, `read`, `send` (including `--at`), `export`/`mbox`, `import`, `raw`, `status`, `contacts`, `rules`, `retry`, `schedule list|cancel|reschedule`, `chat list|send|log|who|export`, `audit` (owner only), and `who`, with `--json` output for scripting. `import` reads an mbox stream, dedupes by `Message-ID`, threads messages, and sanitizes bodies.
- **Public endpoints:** `who@` presence directory, `finger@` user directory, `whois@` channel/user directory, `status@` read-only service status and send budget (enrolled keys also see their mailbox summary), and `help@` onboarding reference.
- **Account safety:** multiple SSH keys with fingerprints and last-used dates, live session listing with disconnect, hashed one-time recovery codes and the `recover@` wizard, a filterable security activity log, an owner-only read-only audit console (`:audit` / `audit --json`) for send budget, live sessions, suspicious auth incidents, and account events, per-account settings (display name, mail signature, timezone, theme, terminal notifications, public directory opt-out), and non-owner account deletion.

## How it was built

Go + Charm v2 (`wish/v2`, `ssh`, `bubbletea/v2`, `bubbles/v2`, `lipgloss/v2`), pure-Go SQLite with 25 embedded migrations, Resend for outbound and inbound mail, deployed as a static Linux binary under systemd on Hack Club Nest. The only HTTP surface is the Resend webhook; everything users touch is SSH. Security: public keys only, SHA-256 fingerprints, hashed recovery codes, Svix-verified idempotent webhook with timestamp bounds and delivery replay protection, sanitized inbound/chat/away/outbound text, verified-session auth accounting, live-session revocation on key removal/recovery, recipient-capped send budgets, directory/private-channel filtering, per-IP SSH limits, and a Go 1.26.12 toolchain with `govulncheck` and `gosec` clean.

## Screenshot / demo

- Demo GIF: `docs/demo.gif`
- Inbox screenshot: `docs/screenshots/inbox.png`
- Settings screenshot: `docs/screenshots/settings.png`
- Chat screenshot: `docs/screenshots/chat.png`
- Chat GIF: `docs/demo-chat.gif` (recorded with VHS from `docs/demo-chat.tape`)
- Chat demo: `go run ./cmd/uilab -state chat` (also `chat-info`, `chat-directory`, `chat-search`, `chat-export`)
- Public try commands: `ssh who@shmail.vaultless.dev -p 2222`, `ssh help@shmail.vaultless.dev -p 2222`, `ssh status@shmail.vaultless.dev -p 2222`

## General shipping readiness

Checked against Hack Club's general shipping guide:

- [x] **Public repo** — `https://github.com/sectersion/shmail` is public with incremental commits (115+ commits since Dec 30).
- [x] **Hosted indefinitely** — live on Hack Club Nest, not localhost or a tunnel; systemd restarts it.
- [x] **README basics** — description, motivation, how to use it, how it works, tech stack, screenshots/demo, and honest limits are in the README; deeper docs are linked.
- [x] **Live demo works** — owner and public endpoints verified after deploy; CI is green on the deployed commit.
- [ ] **Reviewer access** — core inbox requires an invite code; decide whether to mint a fresh code right before review or build the drafted guest/read-only demo. Public `who@`/`help@`/`status@` work without an account.
- [ ] **Hackatime** — link the correct project and confirm tracked hours meet the program minimum (Oliver).
- [x] **AI policy** — Clanker allows 100% AI-assisted builds; tracked time is deflated by 2/3. No need to hide AI usage.

## Submission checklist

- [ ] Mint a fresh invite code (or decide how reviewers get one).
- [ ] Paste the short description and repo link.
- [ ] Attach a screenshot (inbox or settings).
- [ ] Fill in name, birthday, and address.
- [ ] Submit and mark the roadmap item done.
