# shmail — plan

**Email over SSH.** `ssh register@shmail.vaultless.dev` with your SSH key to claim a username; `ssh oliver@shmail.vaultless.dev` to read and send real email from a Bubble Tea TUI. No passwords, no browser, no app install — and no web UI at all.

Built for **Hack Club Clanker** — open source, live link, ship by **January 15** (~16 days, 4 h minimum target).

---

## 0. Clanker rules → what they mean for shmail

- **Public repo, README, more than one commit** — `sectersion/shmail` is already public but has only the initial commit. Commit each milestone as a real commit; README leads with the try command, demo GIF, setup, and stack.
- **Anyone can try it from a link without building it** — there is no web UI; the try link *is* the SSH command: `ssh register@shmail.vaultless.dev` (and the `ssh://register@shmail.vaultless.dev` URI). README and the Clanker submission put the exact command front and center. A video is only a supplement.
- **Invite codes are owner-minted and short-lived** — only the owner (Oliver) can create codes, from inside the TUI with `:invite`. Each code is single-use and expires after **15 minutes**.
- **Ship asks for a screenshot** — capture a screenshot of the **real TUI** (not `design/tui-mockup.html`) on ship day and keep the README GIF fresh.
- **Personal project, open source, not school/paid work** — fits as-is.

---

## 1. What we're shipping (MVP)

- **Register over SSH**: any key can connect to `register@`; enter a single-use invite code minted by the owner (15-minute TTL) → pick a username → account created and the key is stored as the credential.
- **Owner bootstrap**: on first run (empty DB) the owner username (`SHMAIL_OWNER`, default `oliver`) can register without a code; after that every registration needs a code.
- **Login over SSH**: `ssh <user>@shmail.vaultless.dev`, public-key auth checked against stored fingerprints.
- **Owner minting**: `:invite` in the TUI (owner only) generates one single-use code valid for 15 minutes and shows it in a modal — no separate admin CLI.
- **Receive real email**: mail to `<user>@shmail.vaultless.dev` lands in the inbox (Resend Receiving + webhook).
- **Send real email**: compose and reply in the TUI; delivered via Resend with DKIM for the domain.
- **Threads**: replies grouped into conversations via `In-Reply-To`/`References` with a normalized-subject fallback; thread count shown in the list.
- **Folders**: Inbox, Sent, Spam. `!` marks a thread as spam; unread counts per folder.
- **TUI**: keyboard-first, vim bindings, `bubbles/help` menu, `:` command palette, account widget, Charm's lipgloss palette.
- **Try command**: `ssh register@shmail.vaultless.dev` — the single public entry point, printed in the README and on the Clanker submission.

## 2. Non-goals (deferred, on purpose)

- **Any web UI** — no landing page, no webmail, no browser terminal. The HTTP port exists solely for the Resend webhook. SSH only.
- **Linking existing inboxes (Gmail etc.)** — deferred. Leave room with a `source` column on accounts/messages and an importer interface so it can be added later without a migration.
- **Self-hosted SMTP/MX** — a headache; Resend handles both directions now. Keep a `Mailer` interface (`Send`, `FetchReceived`) so a Postfix/SMTP backend can be dropped in later. The shmail *app* stays self-hostable (single binary + SQLite + Dockerfile).
- **Multiple inboxes/labels per account, rich spam filters, attachments UI, vanity `shmail.sh` domain, key-rotation UI.**
- **Normal email clients (IMAP/SMTP)** — keys aren't passwords; out of scope.
- **Admin CLI** — codes are minted by the owner from the TUI, not from a command line.

## 3. Architecture

```
ssh client ──▶ shmail (single Go binary, SQLite)
                ├─ Wish SSH server :22 (fallback :2222)
                │    ├─ register@  → Bubble Tea signup wizard
                │    └─ <user>@    → Bubble Tea mail TUI (owner sees :invite)
                ├─ HTTP :8080/webhooks/resend behind Caddy  ◀── Resend "email.received"
                ├─ SQLite: users, ssh_keys, invites, threads, messages
                └─ Resend API: send mail + fetch received mail content
```

### Mail flow

- **Outbound**: TUI → insert message (`queued`) → `POST https://api.resend.com/emails` with `from: <user>@shmail.vaultless.dev` and `In-Reply-To`/`References` for replies → mark `sent`. Errors surface in the TUI with retry.
- **Inbound**: MX for `shmail.vaultless.dev` → Resend Receiving → `email.received` webhook (metadata only) → verify Svix signature on the raw body → `GET https://api.resend.com/emails/receiving/{email_id}` for headers/text/HTML → match recipient to a user → insert into thread → visible on next refresh (poll every 15 s, or `:refresh`).
- **DNS** (Resend dashboard): sending domain `shmail.vaultless.dev` with SPF/DKIM/DMARC records; receiving needs the MX record on the same (sub)domain. Check which domain is already verified in Resend — `vaultless.dev` vs `shmail.vaultless.dev`.

### Stack

- **Go** + Charm v2 modules: `charm.land/wish/v2`, `charm.land/bubbletea/v2`, `charm.land/bubbles/v2`, `charm.land/lipgloss/v2`.
- **SQLite** via `modernc.org/sqlite` (pure Go, no CGO → trivial cross-compile + Docker).
- **Resend**: thin `net/http` client in `internal/resend` (send + retrieve received + Svix signature verify with `github.com/svix/svix-webhooks` or a small HMAC implementation).
- **Deploy**: small VPS + Docker Compose (shmail + Caddy for TLS on the webhook only). A record `shmail.vaultless.dev` → VPS.

### Data model

```sql
users(id, username UNIQUE, is_owner INTEGER, created_at)
ssh_keys(id, user_id, fingerprint UNIQUE, public_key, comment, created_at)
invites(code PK, created_by, expires_at, used_by, used_at, created_at)
threads(id, user_id, folder, subject, norm_subject, participants,
        message_count, unread_count, last_message_at)
messages(id, thread_id, user_id, direction, folder,
         message_id_header, in_reply_to, references,
         from_name, from_addr, to_addrs, cc_addrs, subject,
         body_text, body_html, snippet, created_at, status, resend_id)
```

- Reserved usernames: `register, admin, postmaster, abuse, root, mail, support, noreply, no-reply, www, api`.
- Username rules: 3–30 chars, `[a-z0-9._-]`, starts with a letter or digit.
- **Invite codes**: single-use, `expires_at = created_at + 15 minutes`, minted only by the owner via `:invite` in the TUI (format like `SH-7K2Q-9FMA`, unambiguous alphabet). A code is valid only if unused, unexpired, and the owner created it. Expired/used codes are rejected with a clear message in the register wizard; old rows can be pruned.
- **Owner**: `SHMAIL_OWNER` env (default `oliver`) marks the account allowed to mint codes. On an empty DB, `register@` lets that username register without a code; afterwards codes are required for everyone.

### Auth

- `wish.WithPublicKeyAuth`: hash the offered key to a SHA-256 fingerprint.
  - `register@`: accept any key; the wizard records the fingerprint.
  - `<user>@`: fingerprint must exist in `ssh_keys` for that username.
- Never trust a `From` from the client: outbound mail is always sent from the authenticated user's address.
- Rate limit: 30 outbound/day and 5/min per user (protect Resend quota and domain reputation).

### TUI (matches `design/tui-mockup.html`)

An interactive mockup lives at `design/tui-mockup.html` (gitignored, local reference only): keyboard-navigable, covers the inbox, reading pane, compose/reply, help, `:` command palette, search, SSH keys, `:invite`, and the register wizard. It's a browser stand-in for the Bubble Tea app — no mail is sent and data is simulated.

- **Layout**: account widget top-left (`oliver@shmail.vaultless.dev`, connection + unread count); folder tabs above the thread list; left column = threads (`from:`, subject, `(n)` thread count, unread dot, time); right = reading pane (headers + messages); `bubbles/help`-style key bar at the bottom.
- **Keys**: `↑`/`k`, `↓`/`j`, `g`/`G`, `Enter` open, `Esc` back, `c` compose, `r` reply, `!` spam, `u` toggle read, `/` search, `:` command palette, `?` help, `1`/`2`/`3` folders, `q` quit.
- **Commands**: `:inbox`, `:sent`, `:spam`, `:compose`, `:refresh`, `:keys`, `:invite` (owner only), `:help`, `:quit`.
- **`:invite`**: owner-only; mints a single-use code valid for 15 minutes and shows it in a modal (`SH-7K2Q-9FMA`, "single use · expires in 15 minutes"). Non-owners get an "owner only" error in the command bar.
- **Compose**: `bubbles/textinput` (To, Subject) + `bubbles/textarea` (body); `Tab` cycles fields, `Ctrl+D` sends, `Esc` cancels; validation, sending spinner, error banner.
- **Help**: `bubbles/help` full view, driven by the same `key.Binding` map as the handlers.
- **Register wizard**: invite code (format, expiry, single-use) → username (validation + availability) → success screen showing `ssh <user>@shmail.vaultless.dev` and the key fingerprint.
- **Colors** (Charm TUI, dark): indigo `#7571F9`, subtle indigo `#514DC1`, fuchsia `#EE6FF8`, cream `#FFFDF5`, green `#04B575`, red `#ED567A`, subtle `#5C5C5C`; logo = cream on `#5A56E0`.
- **Safety**: strip ANSI/control characters from inbound mail before rendering (terminal escape injection); wrap and truncate long subjects.

## 4. Milestones (16 days to Jan 15, ~4 h target — plan for 6–8 h with buffer)

| # | Milestone | Days | Time | Done when |
|---|-----------|------|------|-----------|
| M0 | Skeleton + register | 1 | ~1.5 h | Plan + `.gitignore` pushed; SQLite schema; Wish server; pubkey auth; owner bootstrap; `register@` wizard validates invite codes (insert a test code in SQLite); login rejects unknown keys |
| M1 | Inbox UI + `:invite` | 2–3 | ~2 h | Layout, thread list, preview, help, `:` palette, vim keys; owner `:invite` mints a 15-minute single-use code shown in a modal; `SHMAIL_SEED_DEMO=1` inserts demo mail for dev |
| M2 | Outbound | 4–5 | ~1.5 h | Compose/reply sends via Resend; Sent folder updates; errors shown; rate limit |
| M3 | Inbound | 6–8 | ~2 h | MX + webhook + signature verify; real Gmail → shmail reply lands in the inbox and threads correctly |
| M4 | Deploy + try command | 9–10 | ~1.5 h | VPS + Docker + Caddy (webhook TLS) + DNS + Resend domain/receiving; `ssh register@shmail.vaultless.dev` works from a phone/another network with a fresh `:invite` code; README leads with the try command + `vhs` demo GIF |
| M5 | Polish + ship | 11–12 | ~1 h | Spam action, search, empty states; README complete; **real-TUI screenshot** captured; repo public with >1 commit; Clanker submission sent |
| — | Buffer | 13–15 | — | Fix what broke, final end-to-end test from a clean network |

## 5. Risks & mitigations

- **Resend receiving/DNS misconfig** → verify MX with `dig` and send a real Gmail test on day 1 of M3, not at the end.
- **Port 22 blocked on some networks** → listen on 2222 too; document `ssh -p 2222 user@shmail.vaultless.dev`; README shows both.
- **Try-ability relies on SSH** → README + submission lead with the exact command; test it from a phone/another network; demo GIF shows the flow for anyone who can't run ssh.
- **Invite codes leak** → single-use, 15-minute TTL, owner-only minting; a leaked code expires on its own.
- **Terminal escape injection** → sanitize all mail content before rendering.
- **Scope creep** → the non-goals list is binding until M5 is done.

## 6. Repo layout

```
cmd/shmail/main.go      # config via env, wiring: ssh server + webhook server
internal/store/         # sqlite schema + queries
internal/ssh/           # wish server, auth, register vs user session routing
internal/tui/           # bubbletea: inbox, compose, help, keys, invite, register
internal/mail/          # message model, threading, sanitize, address validation
internal/resend/        # send, fetch received, webhook verify
internal/webhook/       # HTTP handler for Resend email.received (the only HTTP surface)
```

## 7. Testing

- `go test ./internal/mail/...` — threading, address validation, sanitizer.
- Webhook signature verification against a fixture payload; store tests with a temp SQLite DB.
- Invite tests: single use, 15-minute expiry, owner-only minting, bootstrap without a code on empty DB.
- Manual: Resend test addresses (`delivered@resend.dev`), Gmail round trip, register with a fresh `ssh-keygen` key.
- **Try-command test:** from a phone/another network, `ssh register@shmail.vaultless.dev`, register with a fresh `:invite` code, send + receive one mail.
- `vhs` tape for the README demo GIF.

## 8. Open questions

- Is the Resend-verified domain `vaultless.dev` or `shmail.vaultless.dev`? Receiving MX must be on the exact domain users get mail at.
- Which VPS (any provider that allows inbound 22 and outbound HTTP to Resend).
- Confirm the owner username (`oliver`) for `SHMAIL_OWNER`.
