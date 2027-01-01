# shmail — plan

**Email over SSH.** `ssh register@shmail.vaultless.dev -p 2222` with your SSH key to claim a username; `ssh oliver@shmail.vaultless.dev -p 2222` to read and send real email from a Bubble Tea TUI. No passwords, no browser, no app install — and no web UI at all.

Built for **Hack Club Clanker** — open source, live link, ship by **January 15** (~16 days, 4 h minimum target). Hosted on **Hack Club Nest** (Oliver's container `oliverbigbee`, reached over IPv6), email through **Resend's free tier**.

---

## 0. Clanker rules → what they mean for shmail

- **Public repo, README, more than one commit** — `sectersion/shmail` is public with a long commit history. Keep committing each change as a real commit; README leads with the try command, demo GIF, setup, and stack.
- **Anyone can try it from a link without building it** — there is no web UI; the try link *is* the SSH command: `ssh register@shmail.vaultless.dev -p 2222` (URI form `ssh://register@shmail.vaultless.dev:2222`). Nest can't serve port 22 and only exposes the container over IPv6, so the command carries `-p 2222` and requires an IPv6-capable client. README and the Clanker submission put the exact command front and center. A video is only a supplement.
- **Invite codes are owner-minted and short-lived** — only the owner (Oliver) can create codes, from inside the TUI with `:invite`. Each code is single-use and expires after **15 minutes**.
- **Ship asks for a screenshot** — capture a screenshot of the **real TUI** (not `design/tui-mockup.html`) on ship day and keep the README GIF fresh.
- **Personal project, open source, not school/paid work** — fits as-is.

---

## 1. What we're shipping (MVP)

- **Register over SSH**: any key can connect to `register@`; enter a single-use invite code minted by the owner (15-minute TTL) → pick a username → account created and the key is stored as the credential.
- **Owner bootstrap**: on first run (empty DB) the owner username (`SHMAIL_OWNER`, default `oliver`) can register without a code; after that every registration needs a code.
- **Login over SSH**: `ssh <user>@shmail.vaultless.dev -p 2222`, public-key auth checked against stored fingerprints.
- **Owner minting**: `:invite` in the TUI (owner only) generates one single-use code valid for 15 minutes and shows it in a modal — no separate admin CLI.
- **Account safety**: `:keys` lists keys with fingerprints, labels, and last-used times; `:keys add` enrolls a second public key (paste an authorized-key line), `:keys remove` revokes one (never the last), `:keys label` renames. One-time recovery codes (`:recovery`, hashed at rest) and `recover@` add a new key from a locked-out machine; the owner can mint a one-time code with `:recover <username>`. `:settings` edits the display name, mail signature, IANA timezone, theme (`auto` follows the terminal, or force `dark`/`light`; the address is always the authenticated account; timestamps use the chosen timezone), terminal notifications, and public directory visibility (`finger@`/`whois@`/`who@`). `:activity` shows the account's recent security log: logins, key changes, recovery actions, and settings updates. `:delete` permanently removes a non-owner account after username confirmation (keys, mail, drafts, rules, recovery codes, and activity cascade; owner protected).
- **Receive real email**: mail to `<user>@shmail.vaultless.dev` lands in the inbox (Resend Receiving + webhook).
- **Send real email**: compose and reply in the TUI; delivered via Resend with DKIM for the domain.
- **Threads**: replies grouped into conversations via `In-Reply-To`/`References` with a normalized-subject fallback; thread count shown in the list.
- **One timeline**: incoming and outgoing threads share a single list (incoming shows `from:`, outgoing shows `to:`) — no folders in the MVP.
- **TUI**: keyboard-first, vim bindings, `bubbles/help` menu, `:` command palette, account widget, custom Coolors palette (see TUI section).
- **Try command**: `ssh register@shmail.vaultless.dev -p 2222` — the single public entry point, printed in the README and on the Clanker submission. (Bare port 22 would need a dedicated VPS; on Nest, port 2222 + IPv6 is the trade-off.)

## 2. Non-goals (deferred, on purpose)

- **Any web UI** — no landing page, no webmail, no browser terminal. The HTTP port exists solely for the Resend webhook. SSH only.
- **Linking existing inboxes (Gmail etc.)** — deferred. Leave room with a `source` column on accounts/messages and an importer interface so it can be added later without a migration.
- **Self-hosted SMTP/MX** — a headache; Resend handles both directions now. Keep a `Mailer` interface (`Send`, `FetchReceived`) so a Postfix/SMTP backend can be dropped in later. The shmail *app* stays self-hostable (single binary + SQLite + Dockerfile).
- **Folders/labels (Inbox/Sent/Spam), multiple inboxes per account, attachments UI, vanity `shmail.sh` domain.** Cut from the MVP — one timeline; spam filtering and key management shipped in the post-M5 backlog, and the data model keeps `direction` so folders can be layered on later. Attachments remain a research spike only ([docs/attachments-spike.md](attachments-spike.md)).
- **Email-based recovery** — never in scope: you can't email someone locked out of their email. One-time recovery codes and the `recover@` flow are implemented instead (see Account recovery).
- **Normal email clients (IMAP/SMTP)** — keys aren't passwords; out of scope.
- **Admin CLI** — codes are minted by the owner from the TUI, not from a command line.

## 3. Architecture

```
ssh client ──▶ shmail.vaultless.dev:2222  (Cloudflare AAAA → container IPv6, DNS-only)
                │
                ▼
        shmail — single Go binary + SQLite, systemd on Nest container "oliverbigbee"
                ├─ Wish SSH server :2222 (dual-stack, public IPv6 2a01:4f9:3081:399c::1406)
                │    ├─ register@ / recover@ → Bubble Tea wizards
                │    ├─ <user>@ (interactive) → Bubble Tea mail + chat TUI
                │    ├─ <user>@ "command ..." → non-interactive command mode
                │    └─ who@ / finger@ / whois@ / status@ / help@ → public read-only endpoints
                ├─ HTTP 10.60.5.8:8789/webhooks/resend
                │      ◀── Nest domain proxy (https://shmail.oliverbigbee.hackclub.app) ◀── Resend
                ├─ SQLite (25 migrations: mail, chat, search history, templates, draft revisions, events, directory visibility, outbound queue, scheduled sends, per-message read markers) (~/shmail/data)
                └─ Resend API: send mail + fetch received mail content
```

### Mail flow

- **Outbound**: TUI → insert message (`queued`, stable idempotency key, lease) → `POST https://api.resend.com/emails` with `from: <user>@shmail.vaultless.dev`, `Idempotency-Key`, and `In-Reply-To`/`References` for replies → mark `sent`. Transient failures stay queued for the background worker's exponential-backoff retries; terminal errors surface as `failed` with manual retry.
- **Inbound**: MX for `shmail.vaultless.dev` → Resend Receiving → `email.received` webhook to `https://shmail.oliverbigbee.hackclub.app/webhooks/resend` (metadata only) → verify Svix signature on the raw body → `GET https://api.resend.com/emails/receiving/{email_id}` for headers/text/HTML → dedupe by `email_id` → match recipient to a user → check blocklist → sanitize + spam score → insert into thread → visible on next refresh (poll every 15 s, or `:refresh`).
- **DNS on Cloudflare** (`vaultless.dev` is managed there; Resend records already live in the zone):
  - `shmail.vaultless.dev` **AAAA** → `2a01:4f9:3081:399c::1406` (the container's own public IPv6), **DNS-only / grey cloud** — Cloudflare's proxy can't carry SSH and would break port 2222.
  - **MX** for `shmail.vaultless.dev` → the Resend receiving MX from the dashboard; **TXT** SPF/DKIM/DMARC for the sending domain. MX and AAAA coexist on the same name.
- **HTTPS for the webhook (deployed):** Nest's managed domain proxy terminates TLS for `shmail.oliverbigbee.hackclub.app` and forwards to the container's private IPv4 `10.60.5.8:8789`, so the webhook is `https://shmail.oliverbigbee.hackclub.app/webhooks/resend`. The container's own Caddy config is not used for shmail; the HTTP server binds only the private IPv4, not the public IPv6.
- **Resend domain (verified):** `shmail.vaultless.dev` is verified in Resend for sending and receiving; its MX/SPF/DKIM/DMARC records live in Cloudflare, and the one `email.received` webhook points at `https://shmail.oliverbigbee.hackclub.app/webhooks/resend`.

### Stack

- **Go** + Charm v2 modules: `charm.land/wish/v2`, `charm.land/bubbletea/v2`, `charm.land/bubbles/v2`, `charm.land/lipgloss/v2`. Pure-Go build (`CGO_ENABLED=0`) so the binary drops straight onto Nest.
- **SQLite** via `modernc.org/sqlite` (pure Go, no CGO → trivial cross-compile, single file in `~/shmail/data/shmail.db`).
- **Resend**: thin `net/http` client in `internal/resend` (send + retrieve received + Svix signature verify with `github.com/svix/svix-webhooks` or a small HMAC implementation). Free tier only — see the budget below.
- **Hosting — Hack Club Nest** (container `oliverbigbee`, vmid 1405/1406): 2 CPU, 2 GB RAM, 16 GB disk, Debian LXC, **no sudo**, nightly platform backups (PBS, verified). Plenty for a ~20 MB binary + SQLite.
  - **Process:** systemd unit `shmail.service` (`Restart=always`, `EnvironmentFile=~/shmail/.env`, `WorkingDirectory=~/shmail`). The container's root can manage systemd units directly (`systemctl edit --full --force` works); Docker 28 and Go are already installed in the container, but a plain static binary built locally with Go 1.26.12 + systemd is the plan.
  - **Network path — IPv6 direct (verified):** the container has its own public IPv6 `2a01:4f9:3081:399c::1406`; inbound port 2222 is reachable from the internet over IPv6. Nest's IPv4 front is HTTP-only (Caddy/Bun proxy by Host header) and does **not** forward arbitrary container ports, so IPv4-only clients cannot reach SSH. SSH listens on `:2222` dual-stack (`SHMAIL_SSH_ADDR=:2222`), which keeps Nest's own sshd on 22 untouched; the webhook HTTP server binds the private IPv4 `10.60.5.8:8789` behind Nest's managed domain proxy.
  - **IPv4-only fallback (if it ever matters):** a tiny VPS TCP relay (or `cloudflared access ssh` ProxyCommand, which needs client setup) — not part of the MVP; README notes the IPv6 requirement.
  - **Data:** SQLite DB + SSH host key in `~/shmail/data` (persistent on the container, covered by Nest's nightly backups).
- **Self-hosting alternative:** the same binary runs on any VPS under Docker Compose (shmail + Caddy, `SHMAIL_SSH_ADDR=:22`) — keep a `deploy/docker-compose.yml` for that, but Nest is the primary target.

### Resend free tier budget

Resend's free plan (verified Dec 2026): **3,000 emails/month, 100/day**, 3 verified domains, **1 webhook endpoint**, 30-day log retention, 10 req/s API rate limit. **Sent and received emails share the same quota** — each received email counts as 1, and a send with multiple recipients counts once per recipient. When the quota stops a send the API returns `429 daily_quota_exceeded` / `monthly_quota_exceeded` and does not queue or retry.

How shmail stays comfortably inside it:
- **Invite-only + owner-minted 15-minute codes** keeps the user count tiny.
- **Per-user send limit: 10 recipients/day and 3 messages/min**, with at most 10 recipients per message (down from 30 — a single user can no longer drain the shared 100).
- **Global daily send budget: 60 recipients/day** (`SHMAIL_DAILY_SEND_BUDGET`, default 60), enforced app-side before calling Resend, leaving ~40 emails/day of headroom for inbound mail. Once the budget is spent, compose returns a clear "Resend daily limit reached — try again after 00:00 UTC" error instead of a 429.
- **Inbound counts too:** ~1 test round trip = 2 emails. A 10-person demo day of 3 sends + 3 replies each = 60 emails, inside the cap.
- **Idempotent webhook:** dedupe on Resend `email_id` so webhook retries never double-store or double-count.
- **30-day retention doesn't matter:** Resend is transport, our SQLite is the source of truth (we fetch the received body immediately, not lazily).
- **1 webhook endpoint:** we need exactly one (`email.received`). Check the Resend dashboard first — if the team already uses its one free endpoint for another project, that project's endpoint has to be removed or the endpoint must handle both.
- **Monthly math:** 100/day × 30 = 3,000, so staying under the daily cap keeps us under the monthly cap too. Upgrade to Pro ($20/mo) only if the app outgrows invite-only.

### Data model

The schema now spans 25 embedded migrations; see [architecture.md](architecture.md) for the full table list and flows. The original core tables remain:

```sql
-- migrations in internal/store/migrations; timestamps are Unix seconds (UTC),
-- address lists are JSON arrays of strings
users(id, username UNIQUE, is_owner INTEGER, created_at)
ssh_keys(id, user_id, fingerprint UNIQUE, public_key, key_type, comment, created_at)
invites(code PK, created_by, expires_at, used_by, used_at, created_at)
threads(id, user_id, subject, norm_subject, participants,
        message_count, unread_count, last_message_at)
messages(id, thread_id, user_id, direction CHECK(in|out),
         message_id_header, in_reply_to, refs,
         from_name, from_addr, to_addrs, cc_addrs, subject,
         body_text, body_html, snippet, created_at,
         status CHECK(received|queued|sent|failed), resend_id)
-- unique partial index on messages(resend_id) WHERE resend_id <> '' (webhook dedupe)
```

Later migrations add drafts + draft revisions, allow/block rules, spam learner state, recovery codes, account events/settings, FTS5 indexes (`message_fts`, `chat_message_fts`), chat channels/members/messages/bans/invites/audit, saved searches + history, compose templates, notification preferences, public-directory visibility, outbound queue state, scheduled sends, and per-message read markers.

- Reserved usernames: `register, admin, postmaster, abuse, root, mail, support, noreply, no-reply, www, api`.
- Username rules: 3–30 chars, `[a-z0-9._-]`, starts with a letter or digit.
- **Invite codes**: single-use, `expires_at = created_at + 15 minutes`, minted only by the owner via `:invite` in the TUI (format like `SH-7K2Q-9FMA`, unambiguous alphabet). A code is valid only if unused, unexpired, and the owner created it. Expired/used codes are rejected with a clear message in the register wizard; old rows can be pruned.
- **Owner**: `SHMAIL_OWNER` env (default `oliver`) marks the account allowed to mint codes. On an empty DB, `register@` lets that username register without a code; afterwards codes are required for everyone.

### SSH key auth (how it works)

Public-key auth is handled by the SSH handshake itself — the server never sees or stores a private key.

1. **Client side**: the user already has a keypair (`ssh-keygen -t ed25519`, default `~/.ssh/id_ed25519`). The private key stays on their machine; the public key is offered on connect.
2. **Server challenge**: `wish.WithPublicKeyAuth(handler)` decides whether to accept the offered public key. If it returns true, the SSH server sends a challenge; the client signs it with the private key and the server verifies the signature against the offered public key. Returning true therefore proves the client holds the matching private key.
3. **Who is connecting**: `ctx.User()` is the username from `ssh <user>@shmail.vaultless.dev -p 2222`; `ssh.FingerprintSHA256(key)` is the key's stable ID. The handler logic:
   - `register` → return true for **any** key (signup accepts all keys; the handshake still proves the client owns it).
   - `<username>` → return true only if `(username, fingerprint)` exists in `ssh_keys`.
4. **Storing the key**: in the register wizard, save `fingerprint` (SHA-256), the authorized-key line (`ssh.MarshalAuthorizedKey(key)`), the key type, and the comment. From then on, connecting as `ssh <username>@…` with that private key authenticates the session as that user. Only public keys and fingerprints are stored.
5. **Session routing**: the Bubble Tea handler receives `ssh.Session`; `s.User()` picks the model and `s.PublicKey()` gives the key that just authenticated, so `register@` can show "key offered: ed25519 SHA256:…" and the inbox knows exactly which user is connected.
6. **No other auth methods**: Wish accepts password and public key by default, so explicitly reject the others. Persist the server host key (`wish.WithHostKeyPath`) so clients don't get host-key-changed warnings.

```go
srv, _ := wish.NewServer(
    wish.WithAddress(":22"),
    wish.WithHostKeyPath("/data/ssh/shmail_ed25519"),
    wish.WithPublicKeyAuth(func(ctx ssh.Context, key ssh.PublicKey) bool {
        fp := ssh.FingerprintSHA256(key)
        if ctx.User() == "register" {
            return true // any key can start signup; the handshake proves ownership
        }
        ok, err := store.KeyBelongsTo(ctx.User(), fp)
        return err == nil && ok
    }),
    wish.WithPasswordAuth(func(ssh.Context, string) bool { return false }),
    wish.WithKeyboardInteractiveAuth(func(ssh.Context, gossh.KeyboardInteractiveChallenge) bool { return false }),
    wish.WithMiddleware(
        bubbletea.Middleware(teaHandler),
        activeterm.Middleware(),
        logging.Middleware(),
    ),
)

func teaHandler(s ssh.Session) (tea.Model, []tea.ProgramOption) {
    fp := ssh.FingerprintSHA256(s.PublicKey())
    if s.User() == "register" {
        return newRegisterModel(store, s.PublicKey(), fp), nil
    }
    return newInboxModel(store, s.User(), fp), nil
}
```

- **Consequences**: no password reset and no email verification — if you lose every key on an account, you lose the account (v2: add/remove keys from an authenticated session via `:keys`). The SSH client may offer several keys from its agent; the server accepts whichever one matches, so `IdentitiesOnly`/`-i ~/.ssh/id_ed25519` is the troubleshooting tip if a client offers the wrong key first.
- Never trust a `From` from the client: outbound mail is always sent from the authenticated user's address.
- Rate limit: 10 outbound recipients/day and 3 messages/min per user (max 10 recipients per message), plus a global 60 recipients/day send budget (`SHMAIL_DAILY_SEND_BUDGET`) — keeps us inside Resend's free 100/day quota that inbound mail also draws from. 429s from Resend surface as a clear TUI error.

### Account recovery

**Backup keys.** At registration the offered key is stored; from the inbox, `:keys add` enrolls another public key (paste a line from `~/.ssh/id_ed25519.pub` or a fresh `ssh-keygen`), `:keys remove` revokes one while refusing the last key, and `:keys label` renames. Keys show their fingerprint, added date, and last-used date. The register success screen warns that there is no password reset and points at `:keys add` and `:recovery`.

**One-time recovery codes.** `:recovery` generates eight random codes, shows them once, and stores only SHA-256 hashes. `ssh recover@shmail.vaultless.dev -p 2222` asks for username + one code (the SSH handshake proves ownership of the new key), enrolls the session's key, and burns the code atomically. The owner can also mint a one-time code for a locked-out user with `:recover <username>`, and list accounts with `:users`. Generating a fresh set revokes the user's unused codes; used codes stay as an audit trail.

**Never:** email-based recovery (you'd be emailing the mailbox that's locked), security questions, or password fallback — passwords are the thing this project removes.

### TUI (matches `design/tui-mockup.html`)

Two interactive mockups live under `design/` (gitignored, local reference only): `tui-mockup.html` (inbox, reading pane, compose/reply, help, `:` command palette, search, SSH keys, `:invite`) and `register-mockup.html` (the full `ssh register@…` wizard: invite → username → done, with expired/used/taken states and the 15-minute countdown). Both are browser stand-ins for the Bubble Tea app — no mail is sent, no accounts are created, data is simulated.

- **Layout**: account widget top-left (`oliver@shmail.vaultless.dev`, connection + unread count); a slim list header (`✉ all mail · n threads`); left column = threads (`from:` for incoming, `to:` for outgoing, subject, `(n)` thread count, unread dot, time); right = reading pane (headers + messages); `bubbles/help`-style key bar at the bottom. Keep chrome minimal: no top-right status/port label and no thread count in the footer (only the search match count appears there while searching).
- **Keys**: `↑`/`k`, `↓`/`j`, `g`/`G`, `Enter` open, `Esc` back, `c` compose, `r` reply, `u` toggle read, `z` toggle quoted text, `[`/`]` previous/next message in a thread, `/` search, `:` command palette, `?` help, `q` quit.
- **Commands**: `:compose`, `:refresh`, `:keys` (`:keys add`, `:keys remove <n>`, `:keys label <n> <name>`), `:recovery`, `:recover <username>` (owner), `:users` (owner), `:settings` (name/signature/timezone/theme/notifications/directory visibility), `:activity [filter]`, `:sessions`, `:delete`, `:invite` (owner), `:drafts` (with `h` history), `:saved`/`:save-search <name>`, `:templates`/`:template add|delete`, `:raw`, `:contacts`, `:rules`, `:allow`/`:unallow`, `:block`/`:unblock`, `:spam`/`:not-spam`/`:spam-view`, `:read-all`, `:help`, `:quit`.
- **SSH command mode**: non-interactive `search`, `read`, `send` (including `--at`), `export`/`mbox`, `import`, `raw`, `status`, `contacts`, `rules`, `retry`, `schedule list|cancel|reschedule`, `chat list|send|log|who|export`, and `who` over the same SSH key auth, with `--json` where useful; public `status@`, `help@`, `finger@`, and `whois@` answer any key. Output is plain text/JSON/mbox so it composes with normal shell tools.
- **IRC-style chat**: `:irc` opens a self-contained workspace backed by SQLite (`chat_channels`, `chat_members`, `chat_messages`, `chat_bans`, `chat_invites`, `chat_message_audit`). It mirrors IRC ranks (`~` founder, `&` admin, `@` op, `%` halfop, `+` voice), channel modes (`+m`, `+t`, `+n`, `+i`, `+k`, `+b`), DMs (`/query`, `/msg`), replies, edit/delete with audit, pagination, rate limits, and commands (`/join`, `/part`, `/topic`, `/mode`, `/op`, `/voice`, `/halfop`, `/kick`, `/ban`, `/invite`, `/me`, `/names`, `/list`, `/who`, `/whois`, `/info`, `/search`, `/export`, `/away`). No external IRC server is involved; cross-posting with mail is intentionally out of scope.
- **`:invite`**: owner-only; mints a single-use code valid for 15 minutes and shows it in a modal (`SH-7K2Q-9FMA`, "single use · expires in 15 minutes"). Non-owners get an "owner only" error in the command bar.
- **Compose**: `bubbles/textinput` (To, Subject) + `bubbles/textarea` (body); `Tab` cycles fields, `Ctrl+D` sends, `Esc` cancels; validation, sending spinner, error banner.
- **Help**: `bubbles/help` full view, driven by the same `key.Binding` map as the handlers.
- **Register wizard** (`design/register-mockup.html`): shows the offered key (`ed25519 SHA256:…`) and a live 15-minute countdown; invite step rejects empty, malformed, expired, and already-used codes (`SH-7K2Q-9FMA` format) → username step with live validation, availability spinner, and a taken-name suggestion → success screen with the `ssh <user>@shmail.vaultless.dev -p 2222` command, key added, invite used, and the backup-key reminder (`:keys add`).
- **Colors** (Oliver's Coolors palette — Light Coral `#EF767A`, Baltic Blue `#456990`, Ocean Mist `#49BEAA`, Turquoise `#49DCB1`, Sunlit Clay `#EEB868`; every role has a light/dark adaptive tint or shade in `internal/tui/styles.go`): primary interactive (from:, links, keys) baltic `#8FB6D9` dark / `#3D6188` light; accent markers, unread dots, active labels turquoise `#49DCB1` / `#0F7463`; success/connected ocean mist `#49BEAA` / `#1F7466`; errors coral `#F48A8D` / `#BE3C44`; warnings clay `#EEB868` / `#8C5817`; ink `#EAF0F4` / `#1E2832`, dim `#95A7B4` / `#586672`, faint `#738593` / `#596874`, selection `#1F3D52` / `#E4EEF0`, border `#486B85` / `#7F939E`; logo = cream `#F5F2EA` on baltic `#456990`. Text roles meet WCAG AA contrast (4.5:1) on dark/light backgrounds and selected rows; borders/separators meet 3:1.
- **Safety**: strip ANSI/control characters from inbound mail before rendering (terminal escape injection); wrap and truncate long subjects.

## 4. Milestones (16 days to Jan 15, ~4 h target — plan for 6–8 h with buffer)

| # | Milestone | Days | Time | Done when |
|---|-----------|------|------|-----------|
| M0 | Skeleton + register | 1 | ~1.5 h | Plan + `.gitignore` pushed; SQLite schema; Wish server; pubkey auth; owner bootstrap; `register@` wizard validates invite codes (insert a test code in SQLite); login rejects unknown keys |
| M1 | Inbox UI + `:invite` | 2–3 | ~2 h | Single-timeline layout, thread list, preview, help, `:` palette, vim keys; owner `:invite` mints a 15-minute single-use code shown in a modal; register wizard polished to match `design/register-mockup.html`; `SHMAIL_SEED_DEMO=1` inserts demo mail for dev |
| M2 | Outbound | 4–5 | ~1.5 h | Compose/reply sends via Resend; sent thread appears in the timeline as `to:`; errors shown; rate limit |
| M3 | Inbound | 6–8 | ~2.5 h | `shmail.vaultless.dev` verified in Resend + Cloudflare MX/TXT; container Caddy site block + `shmail.service` deployed to Nest with signature verify and `email_id` dedupe; real Gmail → shmail reply lands in the inbox and threads correctly |
| M4 | Deploy + try command | 9–10 | ~1.5 h | Static binary + `shmail.service` on Nest; Cloudflare AAAA `shmail.vaultless.dev` → `2a01:4f9:3081:399c::1406` (DNS-only); `ssh register@shmail.vaultless.dev -p 2222` works from an IPv6 network/phone with a fresh `:invite` code; README leads with the try command + `vhs` demo GIF |
| M5 | Polish + ship | 11–12 | ~1.5 h | Search, unread toggle, empty states; `:keys add`/`:keys remove` backup-key enrollment; README complete (incl. "no password reset"); **real-TUI screenshot** captured; repo public with >1 commit; Clanker submission sent |
| — | Buffer | 13–15 | — | Fix what broke, final end-to-end test from a clean network |

## 5. Risks & mitigations

- **Resend receiving/DNS misconfig** → verify MX with `dig` and send a real Gmail test on day 1 of M3, not at the end.
- **Resend free quota shared by sent + received** → per-user 10 recipients/day and 3 messages/min (max 10 recipients per message), global 60 recipients/day send budget, 429 handled gracefully, webhook deduped by `email_id`.
- **Nest can't serve port 22** → SSH on port 2222, documented as `ssh register@shmail.vaultless.dev -p 2222` plus an optional `~/.ssh/config` alias (`Host shmail`, `User register`, `Port 2222`). Bare port 22 is only possible on a dedicated VPS.
- **SSH is IPv6-only on Nest** → verified working from an external IPv6 host; document the requirement in the README. Most home Wi-Fi and mobile networks have IPv6; IPv4-only networks can't reach it without a VPS relay.
- **Port blocked on some networks** → README notes the exact `-p 2222` command; users on restrictive networks can try another connection (phone hotspot).
- **Nest downtime** → shared server, occasionally down; acceptable for a hackathon, data survives via nightly platform backups + SQLite file in `~/shmail/data`.
- **Try-ability relies on SSH** → README + submission lead with the exact command; test it from a phone/another network; demo GIF shows the flow for anyone who can't run ssh.
- **Invite codes leak** → single-use, 15-minute TTL, owner-only minting; a leaked code expires on its own.
- **Terminal escape injection** → sanitize all mail content before rendering.
- **Scope creep** → the non-goals list is binding until M5 is done.

## 6. Repo layout

```
cmd/shmail/            # config, wiring, SSH routing, command mode, public endpoints, webhook server
cmd/uilab/             # local Bubble Tea demo/screenshot harness
internal/store/        # sqlite schema, migrations, queries (mail, chat, search, templates, revisions, events)
internal/ssh/          # wish server, pubkey auth, register/recover/who/status/help routing
internal/tui/          # bubbletea: inbox, compose, search, chat, drafts, templates, sessions, notifications, links
internal/mail/         # message model, threading, sanitize, address validation, invite codes
internal/mbox/         # mbox parser/serializer with From escaping
internal/mention/      # @mention parsing/highlighting
internal/presence/     # live SSH session registry (idle/away/channels/revocation)
internal/spam/         # heuristics, auth signals, Bayesian learner
internal/resend/       # send, fetch received, webhook verify
internal/webhook/      # HTTP handler for Resend email.received (the only HTTP surface)
deploy/shmail.service  # systemd unit for Nest
deploy/docker-compose.yml  # optional self-hosting elsewhere (shmail + Caddy)
```

## 7. Testing

- `go test ./...` and shuffled runs — mail threading/address/sanitizer, mbox parsing, webhook Svix verification + dedupe, invite single-use/expiry/owner-only, spam, presence/revocation, chat permissions/modes/DMs/search/edit audit, saved searches, templates, draft history, sessions, activity filters, notifications, command mode, `status@`/`help@`/`who@`, and TUI models.
- Store tests run against a temp SQLite DB and assert the migration count (25).
- Manual: Resend test addresses (`delivered@resend.dev`), Gmail round trip, register with a fresh `ssh-keygen` key.
- **Try-command test:** from a phone/another network (with IPv6), `ssh register@shmail.vaultless.dev -p 2222`, register with a fresh `:invite` code, send + receive one mail; check the Resend dashboard shows the counts within 100/day.
- `vhs` tape for the README demo GIF.

## 8. Open items (defaults chosen — change only if reality disagrees)

- **Resend domain** — `shmail.vaultless.dev` is added and verified in Resend with sending and receiving enabled; its MX + SPF/DKIM/DMARC records live in Cloudflare, and the single free webhook endpoint points at `https://shmail.oliverbigbee.hackclub.app/webhooks/resend`.
- **Cloudflare DNS for `shmail.vaultless.dev`** — AAAA → `2a01:4f9:3081:399c::1406` (DNS-only, grey cloud) for SSH; Resend MX + TXT records are live in the zone; optionally add an `~/.ssh/config` alias note to the README.
- **Nest ports (deployed)** — SSH is fixed at **2222** (`SHMAIL_SSH_ADDR=:2222`, dual-stack, verified reachable over IPv6). The webhook HTTP server binds the container's private IPv4 `10.60.5.8:8789` (`SHMAIL_HTTP_ADDR`), reachable through Nest's managed domain proxy.
- **Container Caddy (not used)** — shmail's webhook is served through Nest's domain proxy at `https://shmail.oliverbigbee.hackclub.app/webhooks/resend`; do not add a container Caddy block for it.
- **Owner username** — `oliver` via `SHMAIL_OWNER` (default in config); no action needed unless it changes.
