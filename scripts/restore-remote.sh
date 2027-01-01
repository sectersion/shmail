#!/usr/bin/env bash
set -euo pipefail

usage() {
  echo "usage: scripts/restore-remote.sh /root/shmail/backups/<timestamp> --yes" >&2
  exit 2
}

[[ $# -eq 2 ]] || usage
BACKUP="$1"
[[ "$2" == "--yes" ]] || usage
case "$BACKUP" in
  /root/shmail/backups/*) ;;
  *) echo "backup must live under /root/shmail/backups/" >&2; exit 2 ;;
esac

HOST="${SHMAIL_HOST:-oliverbigbee@hackclub.app}"
KEY="${SHMAIL_SSH_KEY:-$HOME/.ssh/id_ed25519}"
SSH_OPTS=(-o BatchMode=yes -o StrictHostKeyChecking=accept-new -i "$KEY")
if [[ -n "${SHMAIL_SSH_PORT:-}" ]]; then
  SSH_OPTS+=(-p "$SHMAIL_SSH_PORT")
fi

ssh "${SSH_OPTS[@]}" "$HOST" bash -s -- "$BACKUP" <<'REMOTE'
set -euo pipefail
umask 077
BACKUP="$1"
if [[ ! -f "$BACKUP/shmail.db" || ! -f "$BACKUP/shmail" ]]; then
  echo "backup is missing shmail.db or shmail binary: $BACKUP" >&2
  exit 1
fi
python3 -c "import sqlite3,sys; c=sqlite3.connect(sys.argv[1]); row=c.execute('PRAGMA integrity_check').fetchone(); c.close(); sys.exit(0 if row and row[0]=='ok' else 'backup integrity check failed: %r' % (row,))" "$BACKUP/shmail.db"
PRE="/root/shmail/backups/pre-restore-$(date -u +%Y%m%d-%H%M%S)"
if [[ -e "$PRE" ]]; then
  echo "refusing to overwrite pre-restore copy: $PRE" >&2
  exit 1
fi
mkdir -p "$PRE"
systemctl stop shmail || true
cp /root/shmail/shmail "$PRE/shmail"
if [[ -f /root/shmail/data/shmail.db ]]; then
  cp /root/shmail/data/shmail.db "$PRE/shmail.db"
fi
for ext in -wal -shm; do
  if [[ -f "/root/shmail/data/shmail.db$ext" ]]; then
    cp "/root/shmail/data/shmail.db$ext" "$PRE/shmail.db$ext"
  fi
done
cp "$BACKUP/shmail" /root/shmail/shmail
chmod 755 /root/shmail/shmail
cp "$BACKUP/shmail.db" /root/shmail/data/shmail.db
chmod 600 /root/shmail/data/shmail.db
rm -f /root/shmail/data/shmail.db-wal /root/shmail/data/shmail.db-shm
systemctl start shmail
sleep 2
systemctl is-active shmail
sha256sum /root/shmail/shmail
ss -ltnp | grep -E ':2222|:8789' || true
echo "restored $BACKUP; previous state saved at $PRE"
REMOTE
