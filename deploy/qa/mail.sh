#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/../.."
network=ts-mail-qa-$(openssl rand -hex 4)
pg=ts-mail-db-$(openssl rand -hex 4)
shop=ts-mail-shop-$(openssl rand -hex 4)
export POSTGRES_PASSWORD=$(openssl rand -hex 20)
export MAIL_ENCRYPTION_KEY=$(openssl rand -hex 32)
cleanup(){ docker rm -f "$shop" "$pg" >/dev/null 2>&1 || true; docker network rm "$network" >/dev/null 2>&1 || true; }
test -z "$(lsof -nP -iTCP:15173 -sTCP:LISTEN 2>/dev/null || true)"
(cd apps/admin && npm run build >/tmp/tokenshop-mail-build.log 2>&1)
docker network create "$network" >/dev/null
trap cleanup EXIT
docker run -d --rm --name "$pg" --network "$network" -e POSTGRES_PASSWORD postgres:18-alpine >/dev/null
for i in {1..30}; do docker exec "$pg" pg_isready -h 127.0.0.1 -U postgres >/dev/null 2>&1 && break; sleep 1; done
export TEST_DATABASE_URL="host=$pg user=postgres password=$POSTGRES_PASSWORD dbname=postgres sslmode=disable"
docker run -d --name "$shop" --network "$network" -p 127.0.0.1:15173:8080 -e TEST_DATABASE_URL -e MAIL_ENCRYPTION_KEY -e MAIL_BROWSER_QA=1 -v "$PWD/server:/src" -v "$PWD/apps/admin/dist:/web:ro" -w /src golang:1.25-alpine go test -run '^TestMailBrowserFixture$' -count=1 -timeout 4m >/dev/null
for i in {1..120};do if curl --noproxy '*' -fsS http://127.0.0.1:15173/api/mail/config >/dev/null 2>&1;then break;fi;sleep 1;done
node deploy/qa/mail_browser.cjs || { docker logs "$shop" >&2; exit 1; }
