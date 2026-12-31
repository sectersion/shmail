# shmail roadmap — the 12-hour build

The UI lab (`cmd/uilab`, `internal/tui`) is done and uses the Coolors palette
(Light Coral, Baltic Blue, Ocean Mist, Turquoise, Sunlit Clay). Everything left
is real engineering: server, database, mail, deploy, polish. This is the plan
for turning the lab into the shipped product in deliberate sessions rather than
one big burst — about 12 hours of agent work across ~8 sessions, each ending in
something Oliver can run and show.

Non-negotiables from [plan.md](plan.md) still apply at every step: SSH only, no
web UI, public keys only, owner-minted single-use invite codes (15-minute TTL),
one timeline, never trust client `From`, rate limits, idempotent webhook,
sanitize inbound mail, store no private keys.

## Sessions

### S0 — Commit the lab (~15 min)

- Commit the UI lab and docs as the first real milestone commit.
- Repo hygiene: `.env.example`, README stub with the try command, GitHub Actions
  running `gofmt`, `go vet`, `go build`, `go test`.
- Done when: CI is green on the first commit and the lab still runs with
  `go run ./cmd/uilab`.

### S1 — M0: Skeleton + register over SSH (~2 h)

- `internal/config`: env parsing/validation for the documented variables.
- `internal/store`: SQLite schema + embedded migrations (users, ssh_keys,
  invites, threads, messages), temp-DB tests.
- `internal/ssh`: Wish server on `:2222` (dual-stack), public-key auth only,
  reject password/keyboard-interactive, owner bootstrap on empty DB, routing
  between `register@` and `<user>@`.
- `internal/mail`: address validation, invite code format, sanitizer.
- Register wizard wired to real invite checks (single-use, 15-minute expiry).
- Done when: `ssh -p 2222 register@localhost` with a real invite creates an
  account in SQLite, and `ssh oliver@localhost` opens the real session shell.

### S2 — M1: Real inbox + owner `:invite` (~2 h)

- Replace lab data with store queries: threads, messages, unread state,
  search, reading pane.
- `:invite` mints real single-use 15-minute codes (owner only); `:keys` lists
  real keys; `SHMAIL_SEED_DEMO=1` seeds demo mail for dev.
- Done when: Oliver logs in over SSH, reads seeded mail, mints a code, and a
  second user registers with it.

### S3 — M2: Outbound mail via Resend (~2 h)

- `internal/resend`: `Send` over raw `net/http`, reply headers
  (`In-Reply-To`/`References`), threading.
- Compose/reply sends for real; queued/sent/error states in the TUI; retry.
- Rate limits: 10/day and 3/min per user, global 60/day budget.
- Done when: a real message from `oliver@shmail.vaultless.dev` lands in
  Oliver's Gmail and a reply is threaded correctly.

### S4 — M3: Inbound mail + webhook (~2.5 h)

- Start Resend domain verification and Cloudflare records early so propagation
  happens while other work continues.
- `internal/webhook`: `email.received` handler, Svix signature verification
  against a fixture, dedupe on Resend `email_id`.
- Fetch received content from Resend, sanitize (strip ANSI/control chars),
  store, thread, refresh (poll + `:refresh`).
- Done when: a reply from Gmail appears threaded in the TUI.

### S5 — M4: Deploy to Nest (~2 h)

- Static `CGO_ENABLED=0` linux binary, `shmail.service`, Caddy site block for
  `https://shmail.vaultless.dev` → local webhook port.
- Cloudflare AAAA `shmail.vaultless.dev` → container IPv6 (DNS-only).
- Resend webhook pointed at `https://shmail.vaultless.dev/webhooks/resend`.
- Done when: `ssh register@shmail.vaultless.dev -p 2222` works for a stranger
  on an IPv6 network with a fresh invite code.

### S6 — M5: Polish, extras, ship (~2.5 h)

- `:keys add` / `:keys remove` backup-key flow (paste an authorized-key line,
  validate, store public key + SHA-256 fingerprint only).
- Empty states, no-results state, send-failure retry UI, reconnect/resume,
  expiry countdown on `:invite`.
- Real-TUI screenshots + `vhs` GIF, README as the landing page (try command
  first, setup, architecture, "no password reset" honesty), Clanker submission.
- Done when: repo public with a clean commit history, CI green, README + GIF
  done, submission sent.

## Extra craft (if time remains / to make it something to show off)

- **Welcome email** on account creation: "you're in — `ssh <user>@…`".
- **Key management**: list keys with fingerprints/last-used, rename, remove
  (never remove the last key), clear errors for malformed pasted keys.
- **Send queue**: optimistic send with visible pending → sent → failed states
  and `:retry`.
- **Search operators**: `from:`, `subject:`, `is:unread` plus match count.
- **Reading pane**: long-thread jump, quote collapsing, link detection.
- **Resilience tests**: fake Resend server (`httptest`) for send/fetch,
  fixture-based Svix verification, rate-limit and invite-expiry tables.
- **CI + release**: GitHub Actions for build/vet/test/gofmt and a release
  binary artifact.

## Working rhythm

- One session = one chunk done end to end (code + tests + verification), not a
  big-bang drop.
- Oliver runs the result (lab, local SSH, or Nest) and reacts; fixes happen
  before the next session starts.
- Small, focused commits, one per meaningful step; never commit secrets,
  `.env`, or `design/*.html`.
- Keep `go build ./...`, `go vet ./...`, `go test ./...`, `gofmt` green after
  every session.
