#!/usr/bin/env bash
set -euo pipefail

HOST="${SHMAIL_HOST:-oliverbigbee@hackclub.app}"
KEY="${SHMAIL_SSH_KEY:-$HOME/.ssh/id_ed25519}"
SSH_OPTS=(-o BatchMode=yes -o StrictHostKeyChecking=accept-new -i "$KEY")
if [[ -n "${SHMAIL_SSH_PORT:-}" ]]; then
  SSH_OPTS+=(-p "$SHMAIL_SSH_PORT")
fi

TS="$(date -u +%Y%m%d-%H%M%S)"
DEST="/root/shmail/backups/$TS"

ssh "${SSH_OPTS[@]}" "$HOST" bash -s -- "$DEST" <<'REMOTE'
set -euo pipefail
umask 077
DEST="$1"
if [[ -e "$DEST" ]]; then
  echo "refusing to overwrite existing backup: $DEST" >&2
  exit 1
fi
mkdir -p "$DEST"
python3 -c "import sqlite3,sys; src=sqlite3.connect('/root/shmail/data/shmail.db'); dst=sqlite3.connect(sys.argv[1]); src.backup(dst); dst.close(); src.close(); chk=sqlite3.connect(sys.argv[1]); row=chk.execute('PRAGMA integrity_check').fetchone(); chk.close(); sys.exit(0 if row and row[0]=='ok' else 'integrity check failed: %r' % (row,))" "$DEST/shmail.db"
cp /root/shmail/shmail "$DEST/shmail"
sha256sum "$DEST/shmail" "$DEST/shmail.db"
echo "backup: $DEST"
REMOTE
