#!/bin/sh
set -eu

BUCKET=${S3_BUCKET:?S3_BUCKET is required}
KEY_NAME=pageplayer-app
CAPACITY=10G
ZONE=dc1
CREDS_FILE=${CREDS_FILE:-/run/pageplayer/s3-credentials}

log() { echo "garage-init: $*"; }

i=0
until garage status >/dev/null 2>&1; do
  i=$((i + 1))
  [ "$i" -ge 30 ] && { log "garage did not answer"; exit 1; }
  sleep 1
done

node_id=$(garage node id -q 2>/dev/null | cut -d@ -f1)
short_id=$(echo "$node_id" | cut -c1-16)
if garage layout show 2>/dev/null | grep -q "^$short_id .* $ZONE "; then
  log "layout: node $short_id already has a role"
else
  garage layout assign -z "$ZONE" -c "$CAPACITY" "$node_id" >/dev/null 2>&1
  version=$(garage layout show 2>/dev/null | sed -n 's/.*garage layout apply --version \([0-9][0-9]*\).*/\1/p' | head -n 1)
  [ -n "$version" ] || { log "could not read the staged layout version"; exit 1; }
  garage layout apply --version "$version" >/dev/null 2>&1
  log "layout: applied version $version (zone $ZONE, capacity $CAPACITY)"
fi

if garage bucket info "$BUCKET" >/dev/null 2>&1; then
  log "bucket: $BUCKET exists"
else
  garage bucket create "$BUCKET" >/dev/null 2>&1
  log "bucket: created $BUCKET"
fi

if garage key info "$KEY_NAME" >/dev/null 2>&1; then
  log "key: $KEY_NAME exists"
else
  garage key create "$KEY_NAME" >/dev/null 2>&1
  log "key: created $KEY_NAME"
fi
garage bucket allow --read --write --owner "$BUCKET" --key "$KEY_NAME" >/dev/null 2>&1
log "key: $KEY_NAME has read, write and owner on $BUCKET"

info=$(garage key info --show-secret "$KEY_NAME" 2>/dev/null)
key_id=$(echo "$info" | sed -n 's/^Key ID: *//p')
secret=$(echo "$info" | sed -n 's/^Secret key: *//p')
[ -n "$key_id" ] && [ -n "$secret" ] || { log "could not read key $KEY_NAME"; exit 1; }

umask 077
mkdir -p "$(dirname "$CREDS_FILE")"
chmod 0755 "$(dirname "$CREDS_FILE")"
tmp=$CREDS_FILE.tmp
printf 'S3_ACCESS_KEY_ID=%s\nS3_SECRET_ACCESS_KEY=%s\n' "$key_id" "$secret" > "$tmp"
chown "${APP_UID:-10001}" "$tmp"
mv "$tmp" "$CREDS_FILE"
log "credentials written to $CREDS_FILE"
