# shmail — plan

**Email over SSH.** `ssh register@shmail.vaultless.dev` with your SSH key to claim a username; `ssh oliver@shmail.vaultless.dev` to read and send real email from a Bubble Tea TUI. No passwords, no browser, no app install — and no web UI at all.

Built for **Hack Club Clanker** — open source, live link, ship by **January 15** (~16 days, 4 h minimum target). Hosted on **Hack Club Nest** (Oliver's container `oliverbigbee`), email through **Resend's free tier**.

---

## 0. Clanker rules → what they mean for shmail

- **Public repo, README, more than one commit** — `sectersion/shmail` is already public but has only the initial commit. Commit each milestone as a real commit; README leads with the try command, demo GIF, setup, and stack.
- **Anyone can try it from a link without building it** — there is no web UI; the try link *is* the SSH command. Nest shares one public IP and can't serve port 22, so the command carries an allocated high port: `ssh register@shmail.vaultless.dev -p <PORT>` (URI form `ssh://register@shmail.vaultless.dev:<PORT>`). README and the Clanker submission put the exact command front and center. A video is only a supplement.
- **Invite codes are owner-minted and short-lived** — only the owner (Oliver) can create codes, from inside the TUI with `:invite`. Each code is single-use and expires after **15 minutes**.
- **Ship asks for a screenshot** — capture a screenshot of the **real TUI** (not `design/tui-mockup.html`) on ship day and keep the README GIF fresh.
- **Personal project, open source, not school/paid work** — fits as-is.

---

## 1. What we're shipping (MVP)

- **Register over SSH**: any key can connect to `register@`; enter a single-use invite code minted by the owner (15-minute TTL) → pick a username → account created and the key is stored as the credential.
- **Owner bootstrap**: on first run (empty DB) the owner username (`SHMAIL_OWNER`, default `oliver`) can register without a code; after that every registration needs a code.
- **Login over SSH**: `ssh <user>@shmail.vaultless.dev`, public-key auth checked against stored fingerprints.
- **Owner minting**: `:invite` in the TUI (owner only) generates one single-use code valid for 15 minutes and shows it in a modal — no separate admin CLI.
- **Backup keys**: `:keys` lists the keys on the account; `:keys add` enrolls a second public key (paste an authorized-key line) while logged in — the only recovery path in the MVP.
- **Receive real email**: mail to `<user>@shmail.vaultless.dev` lands in the inbox (Resend Receiving + webhook).
- **Send real email**: compose and reply in the TUI; delivered via Resend with DKIM for the domain.
- **Threads**: replies grouped into conversations via `In-Reply-To`/`References` with a normalized-subject fallback; thread count shown in the list.
- **One timeline**: incoming and outgoing threads share a single list (incoming shows `from:`, outgoing shows `to:`) — no folders in the MVP.
- **TUI**: keyboard-first, vim bindings, `bubbles/help` menu, `:` command palette, account widget, Charm's lipgloss palette.
- **Try command**: `ssh register@shmail.vaultless.dev -p <PORT>` — the single public entry point, printed in the README and on the Clanker submission. (Bare port 22 would need a dedicated VPS; on Nest the port is the trade-off.)

## 2. Non-goals (deferred, on purpose)

- **Any web UI** — no landing page, no webmail, no browser terminal. The HTTP port exists solely for the Resend webhook. SSH only.
- **Linking existing inboxes (Gmail etc.)** — deferred. Leave room with a `source` column on accounts/messages and an importer interface so it can be added later without a migration.
- **Self-hosted SMTP/MX** — a headache; Resend handles both directions now. Keep a `Mailer` interface (`Send`, `FetchReceived`) so a Postfix/SMTP backend can be dropped in later. The shmail *app* stays self-hostable (single binary + SQLite + Dockerfile).
- **Folders/labels (Inbox/Sent/Spam), multiple inboxes per account, spam filters, attachments UI, vanity `shmail.sh` domain, key-rotation UI.** Cut from the MVP — one timeline for now; the data model keeps `direction` so folders can be layered on later.
- **One-time recovery codes / `recover@` flow** — post-MVP fast-follow (see Account recovery). Email-based recovery is never in scope: you can't email someone locked out of their email.
- **Normal email clients (IMAP/SMTP)** — keys aren't passwords; out of scope.
- **Admin CLI** — codes are minted by the owner from the TUI, not from a command line.

## 3. Architecture

```
ssh client ──▶ shmail.vaultless.dev:<SSH_PORT>  (Nest shared IP → container port)
                │
                ▼
        shmail — single Go binary + SQLite, systemd on Nest container "oliverbigbee"
                ├─ Wish SSH server :<SSH_PORT>   (from `nest get_port`)
                │    ├─ register@  → Bubble Tea signup wizard
                │    └─ <user>@    → Bubble Tea mail TUI (owner sees :invite)
                ├─ HTTP :<HTTP_PORT>/webhooks/resend   ◀── Nest Caddy (https://shmail.vaultless.dev) ◀── Resend
                ├─ SQLite: users, ssh_keys, invites, threads, messages   (~/shmail/data)
                └─ Resend API: send mail + fetch received mail content
```

### Mail flow

- **Outbound**: TUI → insert message (`queued`) → `POST https://api.resend.com/emails` with `from: <user>@shmail.vaultless.dev` and `In-Reply-To`/`References` for replies → mark `sent`. Errors surface in the TUI with retry.
- **Inbound**: MX for `shmail.vaultless.dev` → Resend Receiving → `email.received` webhook to `https://shmail.vaultless.dev/webhooks/resend` (metadata only) → verify Svix signature on the raw body → `GET https://api.resend.com/emails/receiving/{email_id}` for headers/text/HTML → dedupe by `email_id` → match recipient to a user → insert into thread → visible on next refresh (poll every 15 s, or `:refresh`).
- **DNS on `vaultless.dev`** (needs edit access — check where the domain is managed; Resend's SPF/DKIM/DMARC records already live there):
  - `shmail.vaultless.dev` **A** → `37.27.51.34`, **AAAA** → `2a01:4f9:3081:399c::4` (Nest's shared IPs — serves both the SSH port and Nest's Caddy).
  - **MX** for `shmail.vaultless.dev` → the Resend receiving MX from the dashboard; SPF/DKIM/DMARC TXT records for the sending domain. MX and A coexist on the same name.
- **Nest domain proxy**: `domains-add(domain: "shmail.vaultless.dev", proxy: <HTTP_PORT>)` (or `nest caddy add shmail.vaultless.dev --proxy localhost:<HTTP_PORT>` inside the container) so Nest's shared Caddy terminates HTTPS for the webhook. Existing Nest domains on this container: `policy.oliverbigbee.hackclub.app`, `hardwire.oliverbigbee.hackclub.app`, `relay.oliverbigbee.hackclub.app`, `tally.dino.icu` — we're well under no hard limit, but each domain is a Caddy entry.
- **Resend domain**: verify `shmail.vaultless.dev` as a sending + receiving domain in Resend (free plan allows 3 verified domains; `vaultless.dev` may already be one of them — check the dashboard first).

### Stack

- **Go** + Charm v2 modules: `charm.land/wish/v2`, `charm.land/bubbletea/v2`, `charm.land/bubbles/v2`, `charm.land/lipgloss/v2`. Pure-Go build (`CGO_ENABLED=0`) so the binary drops straight onto Nest.
- **SQLite** via `modernc.org/sqlite` (pure Go, no CGO → trivial cross-compile, single file in `~/shmail/data/shmail.db`).
- **Resend**: thin `net/http` client in `internal/resend` (send + retrieve received + Svix signature verify with `github.com/svix/svix-webhooks` or a small HMAC implementation). Free tier only — see the budget below.
- **Hosting — Hack Club Nest** (container `oliverbigbee`, vmid 1405/1406): 2 CPU, 2 GB RAM, 16 GB disk, Debian LXC, **no sudo**, nightly platform backups (PBS, verified). Plenty for a ~20 MB binary + SQLite.
  - **Process:** systemd unit `shmail.service` (`Restart=always`, `EnvironmentFile=~/shmail/.env`, `WorkingDirectory=~/shmail`). No root needed — `systemctl edit --full --force` works inside the container. Rootless Docker via `nest setup docker` is an alternative, not required.
  - **Ports:** Nest shares one public IP, so common/privileged ports are unavailable and port 22 belongs to Nest's own sshd. Allocate two free ports with `nest get_port` inside the container: one for the SSH server (`SHMAIL_SSH_ADDR=:<SSH_PORT>`), one for the webhook HTTP server (`SHMAIL_HTTP_ADDR=:<HTTP_PORT>`). Clients reach them via `hackclub.app -p <port>` / the custom domain.
  - **HTTPS for the webhook:** handled by Nest's shared Caddy through `domains-add` (no Caddy in our process).
  - **Data:** SQLite DB + SSH host key in `~/shmail/data` (persistent on the container, covered by Nest's nightly backups).
- **Self-hosting alternative:** the same binary runs on any VPS under Docker Compose (shmail + Caddy, `SHMAIL_SSH_ADDR=:22`) — keep a `deploy/docker-compose.yml` for that, but Nest is the primary target.

### Resend free tier budget

Resend's free plan (verified Dec 2026): **3,000 emails/month, 100/day**, 3 verified domains, **1 webhook endpoint**, 30-day log retention, 10 req/s API rate limit. **Sent and received emails share the same quota** — each received email counts as 1, and a send with multiple recipients counts once per recipient. When the quota stops a send the API returns `429 daily_quota_exceeded` / `monthly_quota_exceeded` and does not queue or retry.

How shmail stays comfortably inside it:
- **Invite-only + owner-minted 15-minute codes** keeps the user count tiny.
- **Per-user send limit: 10/day and 3/min** (down from 30 — a single user can no longer drain the shared 100).
- **Global daily send budget: 60/day** (`SHMAIL_DAILY_SEND_BUDGET`, default 60), enforced app-side before calling Resend, leaving ~40 emails/day of headroom for inbound mail. Once the budget is spent, compose returns a clear "Resend daily limit reached — try again after 00:00 UTC" error instead of a 429.
- **Inbound counts too:** ~1 test round trip = 2 emails. A 10-person demo day of 3 sends + 3 replies each = 60 emails, inside the cap.
- **Idempotent webhook:** dedupe on Resend `email_id` so webhook retries never double-store or double-count.
- **30-day retention doesn't matter:** Resend is transport, our SQLite is the source of truth (we fetch the received body immediately, not lazily).
- **1 webhook endpoint:** we need exactly one (`email.received`). Check the Resend dashboard first — if the team already uses its one free endpoint for another project, that project's endpoint has to be removed or the endpoint must handle both.
- **Monthly math:** 100/day × 30 = 3,000, so staying under the daily cap keeps us under the monthly cap too. Upgrade to Pro ($20/mo) only if the app outgrows invite-only.

### Data model

```sql
users(id, username UNIQUE, is_owner INTEGER, created_at)
ssh_keys(id, user_id, fingerprint UNIQUE, public_key, comment, created_at)
invites(code PK, created_by, expires_at, used_by, used_at, created_at)
threads(id, user_id, subject, norm_subject, participants,
        message_count, unread_count, last_message_at)
messages(id, thread_id, user_id, direction,
         message_id_header, in_reply_to, references,
         from_name, from_addr, to_addrs, cc_addrs, subject,
         body_text, body_html, snippet, created_at, status, resend_id)
```

- Reserved usernames: `register, admin, postmaster, abuse, root, mail, support, noreply, no-reply, www, api`.
- Username rules: 3–30 chars, `[a-z0-9._-]`, starts with a letter or digit.
- **Invite codes**: single-use, `expires_at = created_at + 15 minutes`, minted only by the owner via `:invite` in the TUI (format like `SH-7K2Q-9FMA`, unambiguous alphabet). A code is valid only if unused, unexpired, and the owner created it. Expired/used codes are rejected with a clear message in the register wizard; old rows can be pruned.
- **Owner**: `SHMAIL_OWNER` env (default `oliver`) marks the account allowed to mint codes. On an empty DB, `register@` lets that username register without a code; afterwards codes are required for everyone.

### SSH key auth (how it works)

Public-key auth is handled by the SSH handshake itself — the server never sees or stores a private key.

1. **Client side**: the user already has a keypair (`ssh-keygen -t ed25519`, default `~/.ssh/id_ed25519`). The private key stays on their machine; the public key is offered on connect.
2. **Server challenge**: `wish.WithPublicKeyAuth(handler)` decides whether to accept the offered public key. If it returns true, the SSH server sends a challenge; the client signs it with the private key and the server verifies the signature against the offered public key. Returning true therefore proves the client holds the matching private key.
3. **Who is connecting**: `ctx.User()` is the username from `ssh <user>@shmail.vaultless.dev`; `ssh.FingerprintSHA256(key)` is the key's stable ID. The handler logic:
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
- Rate limit: 10 outbound/day and 3/min per user, plus a global 60/day send budget (`SHMAIL_DAILY_SEND_BUDGET`) — keeps us inside Resend's free 100/day quota that inbound mail also draws from. 429s from Resend surface as a clear TUI error.

### Account recovery

**MVP: backup keys only.** The schema already allows many keys per user. At registration the offered key is stored; from the inbox, `:keys add` enrolls a second public key (paste a line from `~/.ssh/id_ed25519.pub` or a fresh `ssh-keygen`), and `:keys remove` revokes one. That's a real recovery path — a lost laptop key doesn't lose the account — and it costs one modal. The register success screen warns that there is no password reset and points at `:keys add`. README states this plainly.

**Post-MVP fast-follow (v0.2): one-time recovery codes.** At registration generate ~8 random codes, show them once, store only hashes. `ssh recover@shmail.vaultless.dev` asks for username + one code + a new key (the SSH handshake proves ownership of the new key), adds the key, and burns the code. ~1–2 h; add it only if M5 finishes early.

**Never:** email-based recovery (you'd be emailing the mailbox that's locked), security questions, or password fallback — passwords are the thing this project removes.

### TUI (matches `design/tui-mockup.html`)

Two interactive mockups live under `design/` (gitignored, local reference only): `tui-mockup.html` (inbox, reading pane, compose/reply, help, `:` command palette, search, SSH keys, `:invite`) and `register-mockup.html` (the full `ssh register@…` wizard: invite → username → done, with expired/used/taken states and the 15-minute countdown). Both are browser stand-ins for the Bubble Tea app — no mail is sent, no accounts are created, data is simulated.

- **Layout**: account widget top-left (`oliver@shmail.vaultless.dev`, connection + unread count); a slim list header (`✉ all mail · n threads`); left column = threads (`from:` for incoming, `to:` for outgoing, subject, `(n)` thread count, unread dot, time); right = reading pane (headers + messages); `bubbles/help`-style key bar at the bottom.
- **Keys**: `↑`/`k`, `↓`/`j`, `g`/`G`, `Enter` open, `Esc` back, `c` compose, `r` reply, `u` toggle read, `/` search, `:` command palette, `?` help, `q` quit.
- **Commands**: `:compose`, `:refresh`, `:keys`, `:keys add` (enroll a backup key), `:invite` (owner only), `:help`, `:quit`.
- **`:invite`**: owner-only; mints a single-use code valid for 15 minutes and shows it in a modal (`SH-7K2Q-9FMA`, "single use · expires in 15 minutes"). Non-owners get an "owner only" error in the command bar.
- **Compose**: `bubbles/textinput` (To, Subject) + `bubbles/textarea` (body); `Tab` cycles fields, `Ctrl+D` sends, `Esc` cancels; validation, sending spinner, error banner.
- **Help**: `bubbles/help` full view, driven by the same `key.Binding` map as the handlers.
- **Register wizard** (`design/register-mockup.html`): shows the offered key (`ed25519 SHA256:…`) and a live 15-minute countdown; invite step rejects empty, malformed, expired, and already-used codes (`SH-7K2Q-9FMA` format) → username step with live validation, availability spinner, and a taken-name suggestion → success screen with the `ssh <user>@shmail.vaultless.dev` command, key added, invite used, and the backup-key reminder (`:keys add`).
- **Colors** (Charm TUI, dark): indigo `#7571F9`, subtle indigo `#514DC1`, fuchsia `#EE6FF8`, cream `#FFFDF5`, green `#04B575`, red `#ED567A`, subtle `#5C5C5C`; logo = cream on `#5A56E0`.
- **Safety**: strip ANSI/control characters from inbound mail before rendering (terminal escape injection); wrap and truncate long subjects.

## 4. Milestones (16 days to Jan 15, ~4 h target — plan for 6–8 h with buffer)

| # | Milestone | Days | Time | Done when |
|---|-----------|------|------|-----------|
| M0 | Skeleton + register | 1 | ~1.5 h | Plan + `.gitignore` pushed; SQLite schema; Wish server; pubkey auth; owner bootstrap; `register@` wizard validates invite codes (insert a test code in SQLite); login rejects unknown keys |
| M1 | Inbox UI + `:invite` | 2–3 | ~2 h | Single-timeline layout, thread list, preview, help, `:` palette, vim keys; owner `:invite` mints a 15-minute single-use code shown in a modal; register wizard polished to match `design/register-mockup.html`; `SHMAIL_SEED_DEMO=1` inserts demo mail for dev |
| M2 | Outbound | 4–5 | ~1.5 h | Compose/reply sends via Resend; sent thread appears in the timeline as `to:`; errors shown; rate limit |
| M3 | Inbound | 6–8 | ~2.5 h | Resend domain + MX verified; webhook deployed to Nest (`domains-add` + systemd) with signature verify and `email_id` dedupe; real Gmail → shmail reply lands in the inbox and threads correctly |
| M4 | Deploy + try command | 9–10 | ~1.5 h | Static binary + `shmail.service` on Nest; `nest get_port` for the SSH port; DNS A/AAAA for `shmail.vaultless.dev`; `ssh register@shmail.vaultless.dev -p <PORT>` works from a phone/another network with a fresh `:invite` code; README leads with the try command + `vhs` demo GIF |
| M5 | Polish + ship | 11–12 | ~1.5 h | Search, unread toggle, empty states; `:keys add`/`:keys remove` backup-key enrollment; README complete (incl. "no password reset"); **real-TUI screenshot** captured; repo public with >1 commit; Clanker submission sent |
| — | Buffer | 13–15 | — | Fix what broke, final end-to-end test from a clean network |

## 5. Risks & mitigations

- **Resend receiving/DNS misconfig** → verify MX with `dig` and send a real Gmail test on day 1 of M3, not at the end.
- **Resend free quota shared by sent + received** → per-user 10/day, global 60/day send budget, 429 handled gracefully, webhook deduped by `email_id`.
- **Nest can't serve port 22** → allocate a high SSH port with `nest get_port`, point `shmail.vaultless.dev` at Nest's IP, document `ssh register@shmail.vaultless.dev -p <PORT>` and an optional `~/.ssh/config` alias (`Host shmail`, `User register`, `Port <PORT>`). Port 22 is only possible on a dedicated VPS.
- **Port blocked on some networks** → README notes the exact `-p` command; users on restrictive networks can try another connection (phone hotspot).
- **Nest downtime** → shared server, occasionally down; acceptable for a hackathon, data survives via nightly platform backups + SQLite file in `~/shmail/data`.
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
deploy/shmail.service   # systemd unit for Nest
deploy/docker-compose.yml  # optional self-hosting elsewhere (shmail + Caddy)
```

## 7. Testing

- `go test ./internal/mail/...` — threading, address validation, sanitizer.
- Webhook signature verification against a fixture payload; store tests with a temp SQLite DB.
- Invite tests: single use, 15-minute expiry, owner-only minting, bootstrap without a code on empty DB.
- Manual: Resend test addresses (`delivered@resend.dev`), Gmail round trip, register with a fresh `ssh-keygen` key.
- **Try-command test:** from a phone/another network, `ssh register@shmail.vaultless.dev -p <PORT>`, register with a fresh `:invite` code, send + receive one mail; check the Resend dashboard shows the counts within 100/day.
- `vhs` tape for the README demo GIF.

## 8. Open items (defaults chosen — change only if reality disagrees)

- **Resend domain** — assumed `shmail.vaultless.dev` for both sending and receiving (second verified domain; `vaultless.dev` may already be the first). First check in M3: confirm which domain is verified in Resend, whether the team's **one free webhook endpoint** is free, and copy the receiving MX + SPF/DKIM/DMARC records.
- **DNS access for `vaultless.dev`** — needed in M3/M4 to add A/AAAA for `shmail.vaultless.dev` (→ Nest IPs) and the Resend MX/TXT records. Oliver owns the domain/DNS; confirm the provider (Cloudflare? Resend's DNS?) before M3.
- **Nest ports** — allocated in M4 inside the container: `nest get_port` once for SSH, once for HTTP. They're fixed once written into `SHMAIL_SSH_ADDR` / `SHMAIL_HTTP_ADDR`, `.env`, and the README.
- **Nest domain proxy** — `domains-add` via the Nest MCP for `shmail.vaultless.dev` → HTTP port in M3.
- **Owner username** — `oliver` via `SHMAIL_OWNER` (default in config); no action needed unless it changes.
