#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

HOST="${SHMAIL_HOST:-oliverbigbee@hackclub.app}"
KEY="${SHMAIL_SSH_KEY:-$HOME/.ssh/id_ed25519}"
REMOTE_DIR="${SHMAIL_REMOTE_DIR:-/root/shmail}"
REMOTE_HTTP="${SHMAIL_REMOTE_HTTP_ADDR:-10.60.5.8:8789}"
SSH_OPTS=(-o BatchMode=yes -o StrictHostKeyChecking=accept-new -o LogLevel=ERROR -i "$KEY")
SCP_OPTS=("${SSH_OPTS[@]}")
if [[ -n "${SHMAIL_SSH_PORT:-}" ]]; then
  SSH_OPTS+=(-p "$SHMAIL_SSH_PORT")
  SCP_OPTS+=(-P "$SHMAIL_SSH_PORT")
fi

echo "==> gofmt"
UNFORMATTED="$(gofmt -l .)"
if [[ -n "$UNFORMATTED" ]]; then
  echo "gofmt needs to run on:" >&2
  echo "$UNFORMATTED" >&2
  exit 1
fi

echo "==> vet"
go vet ./...

echo "==> test"
go test ./... -count=1 -timeout 180s

echo "==> build"
mkdir -p dist
OUT="dist/shmail-linux-amd64"
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o "$OUT" ./cmd/shmail
LOCAL_SHA="$(sha256sum "$OUT" | awk '{print $1}')"
GZ="$OUT.gz"
gzip -c "$OUT" > "$GZ"
LOCAL_GZ_SHA="$(sha256sum "$GZ" | awk '{print $1}')"
echo "binary: $OUT ($LOCAL_SHA)"

echo "==> backup"
bash scripts/backup-remote.sh

echo "==> upload"
for attempt in 1 2 3; do
  if scp "${SCP_OPTS[@]}" "$GZ" "$HOST:$REMOTE_DIR/shmail.new.gz"; then
    break
  fi
  if [[ "$attempt" == "3" ]]; then
    echo "upload failed after 3 attempts" >&2
    exit 1
  fi
  echo "upload attempt $attempt failed; retrying..." >&2
  sleep 2
done
REMOTE_GZ_SHA="$(ssh "${SSH_OPTS[@]}" "$HOST" "sha256sum $REMOTE_DIR/shmail.new.gz; true" | awk '{print $1}')"
if [[ "$REMOTE_GZ_SHA" != "$LOCAL_GZ_SHA" ]]; then
  echo "sha256 mismatch: local $LOCAL_GZ_SHA, remote $REMOTE_GZ_SHA" >&2
  exit 1
fi

echo "==> activate"
ssh "${SSH_OPTS[@]}" "$HOST" bash -s -- "$REMOTE_DIR" "$LOCAL_SHA" <<'REMOTE'
set -euo pipefail
umask 077
DIR="$1"
WANT="$2"
cd "$DIR"
if [[ -f "$DIR/.env" ]]; then
  chmod 600 "$DIR/.env"
fi
gzip -dc shmail.new.gz > shmail.new
rm -f shmail.new.gz
GOT="$(sha256sum shmail.new | awk '{print $1}')"
if [[ "$GOT" != "$WANT" ]]; then
  echo "sha256 mismatch after decompress: local $WANT, remote $GOT" >&2
  exit 1
fi
chmod 755 shmail.new
systemctl stop shmail
mv shmail.new shmail
systemctl start shmail
sleep 2
systemctl is-active shmail
sha256sum shmail
ss -ltnp | grep -E ':2222|:8789'
true
REMOTE

echo "==> verify migrations"
EXPECTED_MIGRATIONS="$(find internal/store/migrations -name '*.sql' | wc -l | tr -d ' ')"
REMOTE_MIGRATIONS="$(ssh "${SSH_OPTS[@]}" "$HOST" "python3 -c \"import sqlite3; c=sqlite3.connect('/root/shmail/data/shmail.db'); print(c.execute('select count(*) from schema_migrations').fetchone()[0])\"; true" | tr -d '[:space:]')"
if [[ "$REMOTE_MIGRATIONS" != "$EXPECTED_MIGRATIONS" ]]; then
  echo "migration count mismatch: remote $REMOTE_MIGRATIONS, expected $EXPECTED_MIGRATIONS" >&2
  exit 1
fi
echo "migrations: $REMOTE_MIGRATIONS"

echo "==> verify webhook"
WEBHOOK="$(ssh "${SSH_OPTS[@]}" "$HOST" "curl -s -o /dev/null -w 'GET=%{http_code} ' http://$REMOTE_HTTP/webhooks/resend; curl -s -o /dev/null -w 'POST=%{http_code}' -X POST http://$REMOTE_HTTP/webhooks/resend; true")"
if [[ "$WEBHOOK" != "GET=405 POST=401" ]]; then
  echo "unexpected webhook response: $WEBHOOK" >&2
  exit 1
fi
echo "webhook: $WEBHOOK"
echo "deployed $LOCAL_SHA"
