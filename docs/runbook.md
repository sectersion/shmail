# shmail operations runbook

Day-to-day deploy, backup, restore, and migration-drill procedures for the Nest deployment. Keep secrets out of shell history and logs: never print or commit `/root/shmail/.env`, `RESEND_API_KEY`, or `RESEND_WEBHOOK_SECRET`.

## Deploy

Prerequisites: a green CI run on the commit being deployed, local `go`, `gofmt`, `bash`, `ssh`/`scp` access to the Nest container, and a key at `~/.ssh/id_ed25519` (override with `SHMAIL_SSH_KEY`, `SHMAIL_HOST`, or `SHMAIL_SSH_PORT`). Keep `/root/shmail/.env` at mode `0600`; `scripts/deploy.sh` tightens it during activation.

```bash
git status --short          # know what you are shipping
gh run list --repo sectersion/shmail --limit 3
bash scripts/deploy.sh
```

`scripts/deploy.sh` runs `gofmt -l .` (must be empty), `go vet ./...`, `go test ./... -count=1`, cross-compiles `dist/shmail-linux-amd64` with `CGO_ENABLED=0`, takes a timestamped backup with `scripts/backup-remote.sh`, gzips and uploads the binary to `/root/shmail/shmail.new.gz`, verifies the compressed sha256, decompresses and verifies the binary sha256, stops `shmail.service`, swaps the binary, restarts, and checks:

- `systemctl is-active shmail`
- listeners `*:2222` and `10.60.5.8:8789`
- remote `schema_migrations` count equals the number of files in `internal/store/migrations`
- `GET /webhooks/resend` returns `405` and an unsigned `POST` returns `401`

After deploy, smoke-check the live endpoints from an IPv6-capable machine:

```bash
ssh status@shmail.vaultless.dev -p 2222 "status --json"
ssh help@shmail.vaultless.dev -p 2222
ssh who@shmail.vaultless.dev -p 2222
ssh who@shmail.vaultless.dev -p 2222 "who --json"
ssh finger@shmail.vaultless.dev -p 2222 "finger --json"
ssh whois@shmail.vaultless.dev -p 2222 "whois #general"
ssh oliver@shmail.vaultless.dev -p 2222 "status --json"
```

On Windows, use an SSH `ProxyCommand` through the Nest container to reach `127.0.0.1:2222` if the local network is IPv4-only.

## Backup

`scripts/backup-remote.sh` creates a fresh `0700` directory `/root/shmail/backups/<UTC timestamp>/` (files `0600`, via `umask 077`) on Nest containing:

- `shmail.db` — a consistent SQLite backup made with Python's `sqlite3.Connection.backup` and checked with `PRAGMA integrity_check`.
- `shmail` — the currently deployed binary, for matching rollback.

It refuses to overwrite an existing backup directory and prints both sha256 sums plus the backup path. Nest's nightly platform backups remain a second line of defense; copy a backup off the container periodically if you want an independent copy. Use `scp`/`sftp` (or another binary-safe transfer) and compare the sha256 after copying — piping `ssh host cat shmail.db` through a Windows shell can translate line endings and corrupt SQLite bytes.

```bash
bash scripts/backup-remote.sh
```

## Restore and rollback

Restores are destructive and require the explicit `--yes` flag plus a backup directory under `/root/shmail/backups/`:

```bash
bash scripts/restore-remote.sh /root/shmail/backups/20270101-085124 --yes
```

The script verifies the backup DB's `PRAGMA integrity_check`, stops `shmail.service`, copies the current binary, database, and any `-wal`/`-shm` files into a new `/root/shmail/backups/pre-restore-<UTC timestamp>/` directory, restores the backup binary and DB, removes stale SQLite WAL/SHM files, restarts the service, and verifies active state, binary sha256, and listeners. Restore the binary and DB as a matching pair from the same backup; migrations are forward-only, so an old binary should not be started against a newer schema.

### Rolling back a bad migration or deploy

1. Identify the last known-good backup directory: `ls -lt /root/shmail/backups/`.
2. Stop and inspect if needed: `ssh oliverbigbee@hackclub.app "systemctl status shmail --no-pager; journalctl -u shmail -n 80 --no-pager"`.
3. Run `scripts/restore-remote.sh /root/shmail/backups/<timestamp> --yes`.
4. Verify `systemctl is-active shmail`, listeners, migration count, webhook 405/401, and live `status@`/`help@`. Check `journalctl -u shmail -n 50 --no-pager` for errors.
5. Do not delete the `pre-restore-*` copy; it is the forensic snapshot of the failed state.

## Migration and index drill

Run these read-only checks on Nest after a deploy or restore. They do not print secrets.

```bash
ssh oliverbigbee@hackclub.app "python3 - <<'PY'
import sqlite3
c = sqlite3.connect('/root/shmail/data/shmail.db')
print('integrity:', c.execute('PRAGMA integrity_check').fetchone()[0])
print('migrations:', c.execute('select count(*) from schema_migrations').fetchone()[0])
for table in ('message_fts', 'chat_message_fts'):
    try:
        c.execute(f\"INSERT INTO {table}({table}) VALUES('integrity-check')\")
        print(table + ': ok')
    except Exception as exc:
        print(table + ': FAIL', exc)
for table in ('users', 'threads', 'messages', 'chat_channels', 'chat_messages', 'draft_revisions', 'compose_templates', 'saved_searches'):
    print(table + ':', c.execute(f'select count(*) from {table}').fetchone()[0])
c.close()
PY"
```

If an FTS index reports corruption or drift after a restore, rebuild it while the service is stopped (or on a copy) with `INSERT INTO message_fts(message_fts) VALUES('rebuild');` and `INSERT INTO chat_message_fts(chat_message_fts) VALUES('rebuild');`, then run the integrity check again. FTS triggers keep both indexes in sync during normal operation.

### Local restore drill

Use a temporary database so the live inbox is never touched:

```bash
TMP=$(mktemp -d)
SHMAIL_DB="$TMP/shmail.db" SHMAIL_SEED_DEMO=1 go run ./cmd/shmail &
# wait for startup, register/login or use seeded owner, then stop the server
python3 -c "import sqlite3; src=sqlite3.connect('$TMP/shmail.db'); dst=sqlite3.connect('$TMP/backup.db'); src.backup(dst); dst.close(); src.close()"
python3 -c "import sqlite3; c=sqlite3.connect('$TMP/backup.db'); print(c.execute('PRAGMA integrity_check').fetchone()[0])"
```

## Vulnerability scan

After dependency or Go toolchain changes, run `go run golang.org/x/vuln/cmd/govulncheck@latest ./...` and confirm it reports `No vulnerabilities found`. `go.mod` pins Go 1.26.12 so the deployed binary includes the current standard-library security fixes. Also run `go run github.com/securego/gosec/v2/cmd/gosec@latest -quiet ./...`; the current tree reports no issues (the chat mode update uses explicit whitelisted SQL statements, and session fallback IDs use decimal formatting).

## Troubleshooting

- **Service won't start:** `journalctl -u shmail -n 100 --no-pager`. Check that `/root/shmail/.env` exists, is mode `0600`, and has the expected keys without printing values. Config validation fails fast on bad env values. SQLite files and `data/host_key` should be `0600` in a `0700` data directory; the server repairs permissions on startup.
- **Webhook errors:** check Nest domain proxy status and `curl -s -o /dev/null -w '%{http_code}\n' http://10.60.5.8:8789/webhooks/resend` (GET should be 405; unsigned POST 401). The HTTP listener binds only the container's private IPv4 `10.60.5.8`, not loopback or public IPv6.
- **SSH unreachable:** confirm DNS AAAA `shmail.vaultless.dev` is DNS-only and points at the container IPv6, and that `ss -ltnp | grep :2222` shows `*:2222`.
- **Empty database / owner bootstrap:** first-owner registration with a blank invite code is only accepted from a loopback connection. Register the owner from the container itself (or pre-seed the owner) before exposing `register@` remotely; a normal database with the owner already present is unaffected.
- **Backup timestamp collision:** scripts use UTC second timestamps and refuse to overwrite; wait a second or pick the existing backup explicitly. Never reuse a backup directory name.
- **After restore:** migrations run at startup; verify the remote migration count matches the deployed binary's embedded migrations, and check FTS integrity.
