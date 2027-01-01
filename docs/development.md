# Development and deployment

How shmail is built, run locally, configured, tested, and deployed.

## How it works

- **Go + Charm v2**: `charm.land/wish/v2`, `charm.land/ssh`, `charm.land/bubbletea/v2`, `charm.land/bubbles/v2`, `charm.land/lipgloss/v2`.
- **SQLite**, pure Go (no CGO), embedded SQL migrations applied at startup (currently 25 migrations covering mail, chat, search history, templates, draft revisions, notification settings, directory visibility, outbound queue state, scheduled sends, and per-message read markers).
- **Resend** for outbound send and inbound receiving (`email.received` webhook). HTTP exists only for that webhook; it is Svix-verified, deduped on Resend `email_id`, and sanitizes inbound text before storing/rendering.
- **Outbound rate limits**: 10 recipients/day and 3 messages/minute per user, plus a global 60 recipients/day budget (`SHMAIL_DAILY_SEND_BUDGET`), with at most 10 recipients per message, leaving headroom under Resend's free 100/day quota that inbound mail also draws from.
- **SSH abuse protection**: per-IP connection rate limit (30/minute) and a temporary 10-minute block after 8 failed authentication attempts within 5 minutes; limiter state is in memory. First-owner bootstrap is loopback-only. SQLite files and the SSH host key are created 0600 in a 0700 directory.
- **From is never client-supplied**: outbound mail always uses the authenticated user's address; `:settings` only controls the display name and signature.

For package layout, data flow, schema, and security boundaries, see [architecture.md](architecture.md).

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

## Deployment

- `deploy/shmail.service` is the Nest systemd unit (static binary under `/root/shmail`, env in `/root/shmail/.env`).
- Cloudflare AAAA `shmail.vaultless.dev` points at the Nest container IPv6 (DNS-only); SSH listens on `:2222`.
- Nest's domain proxy terminates TLS and forwards the Resend webhook to the private HTTP listener (`10.60.5.8:8789`); the webhook URL is `https://shmail.oliverbigbee.hackclub.app/webhooks/resend`. The container's own Caddy config is not used for shmail.
- The SSH host key and SQLite database live together in `SHMAIL_DB`'s directory.
- Backups and deploys: `scripts/backup-remote.sh` creates a fresh timestamped `/root/shmail/backups/<UTC timestamp>/` with a consistent, integrity-checked SQLite backup and the current binary; `scripts/deploy.sh` runs gofmt/vet/tests, builds, backs up, gzips and uploads the binary, verifies the compressed sha256, decompresses and verifies the binary sha256, swaps the binary, and checks migrations, listeners, and webhook responses; `scripts/restore-remote.sh <backup> --yes` restores a matching binary + DB pair after saving the current state. See [runbook.md](runbook.md) for backup, restore, and migration drills.
