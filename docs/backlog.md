# shmail feature backlog

Ideas for overnight/autonomous work. Keep the repo rules in [AGENTS.md](../AGENTS.md): SSH only, no web UI, public keys only, owner-minted single-use 15-minute invites, outbound `From` always authenticated, no secrets in git, tests green after every step. **Do not build now:** Gmail/IMAP linking, self-hosted SMTP/MX, folders/labels, multiple inboxes, attachments UI, IMAP/SMTP access, cross-posting mail↔chat.

Labels: **S** small (under an hour), **M** medium (1–3 hours), **L** large (3+ hours / architectural). Risk is regression/security risk, not effort.

## Recommended safe overnight batch

These are self-contained, testable, and don't touch the outbound mail path or auth rules:

1. **Presence + `ssh who@`** (M, low risk) — track active SSH sessions in memory; `ssh who@shmail.vaultless.dev -p 2222` prints online users, and chat shows online/idle markers. Reuses the session registry.
2. **Chat mentions + notifications** (S/M, low risk) — highlight `@username` mentions, unread mention badge in channel list, terminal bell/title count.
3. **Chat search** (M, medium risk) — FTS5 table/triggers for `chat_messages`; `/search <query>` or `/find` in chat with matching snippets.
4. **Channel directory + `/who`/`/whois` + members modal** (M, low risk) — `/list` shows public channels with topics/member counts; `/who #channel`, `/whois <user>`, and a members/modes/bans modal.
5. **Compose recipient autocomplete** (M, low risk) — suggest known contacts from mail history as you type To/Cc/Bcc, without changing send validation.
6. **Input history** (S, low risk) — up/down history in chat input, command palette, and search.
7. **Command-mode `status`, `raw`, `retry`, and `--json`** (M, low risk) — scriptable SSH commands alongside `search`/`read`/`send`/`export`.
8. **Chat demo seed + docs/screenshots/GIF** (M, low risk) — `SHMAIL_SEED_DEMO` seeds a few chat channels/messages; refresh README, screenshots, GIF, and Clanker submission packet.

## Full backlog

### Chat / IRC-style workspace

- [ ] **Direct messages / query buffers** (`/msg <nick> <text>`, `/query`, unread DMs) — L, medium risk (new privacy surface, moderation).
- [ ] **Mentions & notifications** — highlight `@user`, mention count, terminal bell, window-title unread count — S/M, low risk.
- [ ] **Chat search** — FTS5 over chat messages, `/search <query>`, snippets — M, medium risk (new migration/triggers).
- [ ] **Channel directory** — `/list` all public channels, `/join` from list, channel info modal — M, low risk.
- [ ] **`/who`, `/whois`, member/mode/ban modal** — show prefixes, topic, modes, bans, invites — M, low risk.
- [ ] **Chat history pagination** — load older messages on scroll instead of last 100 — M, low risk.
- [ ] **Chat export** — `/export [#channel]` or `ssh ... "chat export"` as text/mbox-like log — S/M, low risk.
- [ ] **Chat moderation extras** — `/invite` list, `/kick` reason display, `/mute`/`/unmute` via `+m`, ban mask help — S/M, low risk.
- [ ] **Chat rate limiting** — per-user message rate cap and duplicate suppression — S/M, medium risk (new abuse surface).
- [ ] **Chat message edit/delete** — author/op edit or redact with audit trail — M, medium risk (schema/history).
- [ ] **Chat presence/away/idle** — online list, `/away`, idle marker — M, low risk (session registry).
- [ ] **Chat reply/thread references** — quote a message in channel buffer — M, low risk.
- [ ] **Chat formatting** — timestamps toggle, link styling, `/me` already; maybe code spans — S, low risk.
- [ ] **Chat push/terminal bell on mentions** — bell + title count — S, low risk.

### Email / TUI

- [ ] **Recipient autocomplete** in compose from contacts/history — M, low risk.
- [ ] **Input history** for chat, command palette, search — S, low risk.
- [ ] **Search relevance ranking + highlighted matches** in list/preview — M, medium risk (changes result order/semantics).
- [ ] **Jump to first unread / message-level unread navigation** — S/M, low risk.
- [ ] **Compose templates/snippets** (`:templates`) — M, low risk.
- [ ] **Draft improvements** — preview body, rename, multiple draft selection, delete confirmation — S/M, low risk.
- [ ] **Rules UI** — add/remove allow/block entries from a modal instead of only commands — M, low risk.
- [ ] **Spam quarantine review** — digest/list, release/delete, train ham/spam from TUI — M, medium risk.
- [ ] **Mbox import** — `ssh ... "import"` reads mbox from stdin and threads messages — M/L, medium risk (parsing/dupes).
- [ ] **Command-mode `status`, `raw`, `retry`, `--json`** — M, low risk.
- [ ] **Terminal notifications** — bell/title for new mail and mentions — S, low risk.
- [ ] **Account sessions/device list** (`:sessions`) — active SSH sessions, last-used keys, revoke/refresh — M, medium risk.
- [ ] **Activity filters/search** — filter `:activity` by event type/date — S, low risk.
- [ ] **Raw message improvements** — copy-friendly headers, toggle raw/pretty — S, low risk.

### Reliability / security / ops

- [ ] **Persistent outbound send queue worker** — background drain of queued messages, retry with backoff, crash recovery, idempotent state updates — L, high risk (outbound path; supervise/deploy carefully).
- [ ] **SSH connection rate limiter** — Wish ratelimiter or auth-failure throttling, tests — S/M, medium risk.
- [ ] **Session registry** — active SSH sessions keyed by username/fingerprint; shared by `who@`, `:sessions`, chat presence — M, low risk.
- [ ] **Owner audit view** — global send budget, recent events, active sessions — S/M, low risk.
- [ ] **Backup/restore tooling** — owner `:backup` or documented script, integrity check — M, medium risk.
- [ ] **Fuzz tests** — sanitizer, search query parser, chat commands, webhook signature/payload — S/M, low risk.
- [ ] **Multi-session integration tests** — two SSH clients chat, reconnect, unread, presence — M, low risk.
- [ ] **Release/deploy script** — Makefile/script for test, Linux build, backup, deploy, verify — S, low risk.
- [ ] **Config validation/docs** — document every env var, validate new options — S, low risk.

### SSH-native / unconventional

- [ ] **`ssh who@` presence** — online users, idle, chat status — M, low risk.
- [ ] **`ssh status@`** — server health, mailbox summary, send budget (read-only) — S, low risk.
- [ ] **`ssh help@`** — interactive command reference/man page over SSH — S, low risk.
- [ ] **Chat over command mode** — `ssh ... "chat list"`, `"chat send #general hi"`, `"chat log #general"` — M, low risk.
- [ ] **OSC 8 hyperlinks** — clickable URLs in preview where terminal supports it — S, low risk.
- [ ] **Guest/read-only demo access** — requires product decision because invite gate is a Clanker tryability issue; do not bypass invite rules without explicit approval — L, high risk.

### Ship / demo / docs

- [ ] **Chat screenshots + GIF** and README chat section — S, low risk.
- [ ] **Update Clanker submission packet** with chat/command mode/demo links — S, low risk.
- [ ] **Seed demo chat data** under `SHMAIL_SEED_DEMO` — S/M, low risk.
- [ ] **CHANGELOG/release notes** — S, low risk.
- [ ] **Accessibility/theme contrast pass** — S, low risk.

## Suggested order for a long unattended run

1. Session registry + `who@` + chat presence.
2. Mentions/notifications + input history.
3. Chat search + channel directory + `/who`/`/whois` modal.
4. Compose recipient autocomplete + draft polish.
5. Command-mode `status`/`--json`/`raw`/`retry`.
6. Chat export + demo seed + docs/GIF/submission update.
7. Only with supervision: persistent outbound queue worker, mbox import, DMs, chat rate limiting.
