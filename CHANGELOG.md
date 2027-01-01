# Changelog

All notable changes to shmail. The project is deployed continuously to Hack Club Nest; the dates are UTC.

## 2027-01-01 — ship build (migrations 1–25)

### Mail and delivery
- Email over SSH with public-key auth, owner-minted single-use 15-minute invites, and the register/recover wizards.
- One inbox timeline threaded by `In-Reply-To`/`References` with subject fallback; quoted text collapses with `z`, long threads jump with `[`/`]`, and links are underlined with OSC 8 hyperlinks in live sessions.
- Compose, reply, reply-all, forward, CC/BCC, saved drafts with revision history, reusable templates (`ctrl+t`), and recipient autocomplete from mail history.
- Resend outbound delivery with queued/sent/failed states, delivery events, `:retry`, and a persistent background queue that retries transient failures with exponential backoff and stable `Idempotency-Key` headers.
- Scheduled sends (`ctrl+g` in compose, `:scheduled`, `send --at`, `schedule list|cancel|reschedule`) with UTC scheduling and rate-limit reservations for the target window.
- Inbound mail through the Svix-verified, idempotent Resend `email.received` webhook; HTML is converted to sanitized text and threaded automatically.
- SQLite FTS5 search with BM25 ranking, highlighted matches, structured operators, persisted query history, and saved searches (`:saved`, `:save-search`).
- Spam heuristics, auth signals, per-user Bayesian learner, allow/block lists, interactive `:rules`, and a quarantine `:spam-view` review queue.
- mbox export (`export`/`mbox`) and import (`import`) with From escaping, sanitization, threading, and Message-ID dedupe.
- Per-message unread markers with consistent thread counts: `u` toggles the current incoming message in preview, `N`/`:first-unread` jumps to the first unread conversation and message.
- Confirmed conversation deletion from the inbox or preview (`d` twice, any other key cancels) plus `:delete-thread`; spam review keeps its dedicated delete/train flow.
- Scrollable pretty/raw message view (`:raw`) with wrapped lines.

### Chat
- Self-contained IRC-style chat workspace (`:irc`) with `#channels`, DMs, persisted history, live polling, and no external IRC server.
- Replies with quoted snippets, edit/delete with an append-only audit trail, pagination, rate limiting, and duplicate suppression.
- IRC ranks (`~ & @ % +`), channel modes (`+m +t +n +i +k +b`), bans, invites, and an interactive `/info` moderation modal (`j`/`k` select, `x` unban/revoke) plus `/uninvite <nick>`.
- Mentions and unread badges, FTS5 search with snippets, channel directory, `/who`/`/whois`/`/info`, `/export`, `/away`, `/timestamps`, inline code spans, and clickable links.
- Chat over SSH command mode (`chat list|send|log|who|export`, `--json`) and demo chat seeding in `SHMAIL_SEED_DEMO`.

### Accounts, presence, and safety
- Multiple SSH keys with fingerprints, labels, last-used dates, and safe removal; hashed one-time recovery codes with `:recovery` and `recover@`.
- Owner tools: `:invite`, `:recover <username>`, `:users`, and the read-only `:audit` / `audit [--json]` console (global send budget, live sessions, suspicious auth incidents, recent account events).
- Per-account settings (`:settings`) for display name, mail signature, IANA timezone, theme, terminal notifications, and public-directory opt-out.
- Filterable account activity log (`:activity`), live session listing/revocation (`:sessions`), and non-owner account deletion (`:delete`).
- Outbound rate limits (10/day and 3/min per user, global 60/day `SHMAIL_DAILY_SEND_BUDGET`), per-IP SSH connection limit (30/min), and a temporary 10-minute block after repeated failed auth attempts.
- Live presence registry for `who@`, chat online/idle/away markers, and session revocation.

### Public endpoints and command mode
- Public read-only SSH endpoints `who@`, `finger@`, `whois@`, `status@`, and `help@`; directory endpoints respect the account opt-out and `who`/`who@` support `--json`.
- Non-interactive command mode: `search`, `read`, `send` (including `--at`), `export`/`mbox`, `import`, `raw`, `status`, `contacts`, `rules`, `retry`, `schedule list|cancel|reschedule`, `chat list|send|log|who|export`, `audit` (owner only), and `who`, with `--json` output where useful.

### Security hardening (shipping audit)
- Away messages are sanitized at write and render time so ANSI/OSC/control sequences cannot leak into other users' TUIs or public `who@`/`finger@`/`whois@` output.
- Outbound mail caps total To/Cc/Bcc recipients at 10 per message; daily and global send budgets count recipient fan-out, while the per-minute limit counts messages. Outbound subjects, display names, and bodies are sanitized before storage/sending.
- `whois@` hides invite-only/keyed channels and directory-hidden members; `finger@`/`whois@` list only public channels; private-channel member lists require membership; `SharedChatChannels` excludes DMs; banning removes matching memberships and blocks posting/rejoining.
- SSH auth-success accounting and key last-used timestamps now run only in verified-session middleware, so unsigned public-key queries cannot reset the failure limiter or spoof timestamps.
- Session revocation now closes command-mode sessions, key removal revokes sessions using that fingerprint, and recovery/account deletion revoke affected sessions. First-owner bootstrap is limited to loopback; `recover@` no longer reveals whether a username exists; reserved system names include `shmail` and role addresses; the store validates usernames too.
- Svix timestamp checks use overflow-safe Unix comparisons; delivery events use an in-memory `svix-id` replay guard and cap detail/reference processing. SQLite files and host keys are tightened to `0600`/`0700`; backup/restore/deploy scripts use `umask 077` and tighten `.env`.

### Operations and quality
- Environment-only configuration validated at startup (domain, owner, DB path, listen addresses, send budget, Resend key/webhook secret prefixes, demo seed) with a documented `.env.example` and README table.
- Self-hosted deployments show the configured SSH port and domain in command help, public-endpoint usage, registration/recovery screens, invite modal, recovery modal, and the welcome message.
- Static Linux binary under systemd on Hack Club Nest, private HTTP listener for the Resend webhook, and Nest-managed domain proxy.
- `scripts/deploy.sh` (gofmt, vet, tests, build, fresh timestamped backup, gzip upload with retry, compressed and binary sha256 verification, restart, migration/listener/webhook checks), `scripts/backup-remote.sh`, `scripts/restore-remote.sh`, and `docs/runbook.md`.
- GitHub Actions CI runs gofmt, vet, tests, Linux build, and a short native fuzz smoke; `scripts/fuzz.sh` runs sanitizer, search parser, mbox parser, spam scoring, webhook verification, and chat normalization fuzz targets locally.
- Go toolchain pinned to 1.26.12 in `go.mod`; `govulncheck ./...` reports 0 called vulnerabilities (stdlib fixes from 1.26.4 through 1.26.12), and `gosec -quiet ./...` reports no issues after switching chat-mode updates to explicit whitelisted SQL statements and formatting session fallback IDs in decimal.
- Store, mail, mbox, spam, Resend, webhook, presence, SSH, config, TUI, command-mode, public-endpoint, chat-permission, and feature-flow tests against temp SQLite databases and `httptest` servers.
- Multi-session integration coverage: two real SSH clients chat, observe presence, receive/clear mention unread badges, reconnect, and converge on persisted history; concurrent presence-registry operations are exercised in tests.

### Accessibility
- Dark and light palettes tuned to WCAG AA contrast (4.5:1 text roles on normal and selected backgrounds, 3:1 borders/separators), with automated contrast tests.
- State is never color-only: selected rows use `›`, unread uses `●` plus bold, toasts use `✓`/`!`, and all error lines carry a `!` prefix.
- Inbox, chat, modal, audit, and wizard layouts are tested from 60×20 up to 140×40.
- Compact `?` help sheet (essential keys in two columns, 16 lines at 60×20) and a primary-first command palette that filters the full command list and windows long results.

### Documentation
- `docs/plan.md`, `docs/architecture.md`, `docs/roadmap.md`, `docs/backlog.md`, `docs/runbook.md`, `docs/clanker-submission.md`, and the README are kept in sync with shipped behavior and migration count (25); the README includes motivation, how-it-works, tech stack, screenshots, and honest limits for shipping review.
- `docs/attachments-spike.md` records Resend/MIME attachment limits and a future SSH-stream design; attachments UI remains deferred.
- Local gitignored `design/*.html` mockups remain the visual reference and are never committed.
- Chat media: `docs/demo-chat.gif` recorded with VHS from `docs/demo-chat.tape`, plus `docs/screenshots/chat.png`; README and Clanker submission packet link both.
- `docs/guest-demo.md` records a guest/read-only demo proposal (reviewer invites, synthetic `demo@`, guest accounts); no guest code shipped pending a product decision.
