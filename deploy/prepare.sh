#!/bin/sh
set -eu
cd "$(dirname "$0")"
umask 077
set -C
[ ! -e .env ] || { echo ".env already exists"; exit 1; }
command -v openssl >/dev/null
tmp=$(mktemp)
trap 'rm -f "$tmp"' EXIT
for key in POSTGRES_PASSWORD SHOP_DB SUB_DB NEW_DB SUB_CACHE SUB_ADMIN_PASSWORD JWT_SECRET TOTP_ENCRYPTION_KEY SESSION_SECRET MAIL_ENCRYPTION_KEY; do
 val=$(openssl rand -hex 32)
 echo "$key=$val" >> "$tmp"
done
cat >> "$tmp" <<'ENV'
APP_ORIGIN=http://127.0.0.1:5173
ADMIN_EMAIL=admin@example.com
SUB2API_ADMIN_API_KEY=
NEW_API_USER_ID=
NEW_API_ACCESS_TOKEN=
ENV
for pair in SUB_IMAGE=weishaw/sub2api NEW_IMAGE=calciumion/new-api; do
 image=${pair#*=}
 docker pull "$image:latest"
 digest=$(docker image inspect --format '{{index .RepoDigests 0}}' "$image:latest")
 case "$digest" in *@sha256:*) echo "${pair%=*}=$digest" >> "$tmp";; *) exit 1;; esac
done
ln "$tmp" .env 2>/dev/null || cat "$tmp" > .env
