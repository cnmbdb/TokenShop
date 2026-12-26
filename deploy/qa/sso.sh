#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/../.."
export QA_NEW_ORIGIN=http://127.0.0.1:13001 QA_SHOP_ORIGIN=http://127.0.0.1:5173
export QA_SSO_SECRET=$(openssl rand -hex 32) QA_SHOP_ADMIN_PASSWORD=$(openssl rand -hex 16)
network=ts-sso-qa-$(openssl rand -hex 4)
export POSTGRES_PASSWORD=$(openssl rand -hex 20)
pg=ts-sso-db-$(openssl rand -hex 4)
new=ts-sso-new-$(openssl rand -hex 4)
shop=ts-sso-qa
cleanup(){ docker rm -f "$shop" "$new" "$pg" >/dev/null 2>&1 || true; docker network rm "$network" >/dev/null 2>&1 || true; }
test -z "$(docker ps -a --filter name=^/$shop'$' --format '{{.Names}}')"
test -z "$(lsof -nP -iTCP:5173 -sTCP:LISTEN 2>/dev/null || true)"
test -z "$(lsof -nP -iTCP:13001 -sTCP:LISTEN 2>/dev/null || true)"
docker build -q -t tokenshop-sso-qa:local . >/dev/null
docker network create "$network" >/dev/null
trap cleanup EXIT
docker run -d --rm --name "$pg" --network "$network" -e POSTGRES_PASSWORD postgres:18-alpine >/dev/null
image=$(docker inspect tokenshop-stack-new-api --format '{{.Config.Image}}')
docker run -d --rm --name "$new" --network "$network" -e SQLITE_PATH=/tmp/qa.db -p 127.0.0.1:13001:3000 "$image" >/dev/null
for i in {1..60};do
 if docker exec "$pg" pg_isready -h 127.0.0.1 -U postgres >/dev/null 2>&1 && curl --noproxy '*' -fsS "$QA_NEW_ORIGIN/api/setup" >/dev/null 2>&1;then break;fi
 sleep 1
done
export NEW_API_ACCESS_TOKEN=$(python3 deploy/qa/sso_setup.py)
export DATABASE_URL="postgres://postgres:$POSTGRES_PASSWORD@$pg:5432/postgres?sslmode=disable"
printf '%s\n' "$QA_SHOP_ADMIN_PASSWORD" | docker run --rm -i --network "$network" -e DATABASE_URL tokenshop-sso-qa:local bootstrap qa-admin@example.test
docker run -d --rm --name "$shop" --network "$network" -p 127.0.0.1:5173:8080 -e DATABASE_URL -e APP_ORIGIN="$QA_SHOP_ORIGIN" -e SSO_CLIENT_ID=tokenshop-local -e SSO_CLIENT_SECRET="$QA_SSO_SECRET" -e SSO_REDIRECT_URI="$QA_NEW_ORIGIN/oauth/tokenshop" -e SSO_SHARED_BROWSER=1 -e NEW_API_URL="http://$new:3000" -e NEW_API_USER_ID=1 -e NEW_API_ACCESS_TOKEN tokenshop-sso-qa:local >/dev/null
for i in {1..35};do if curl --noproxy '*' -fsS "$QA_SHOP_ORIGIN/api/sso/config" >/dev/null 2>&1;then break;fi;sleep 1;done
python3 deploy/qa/sso_test.py
if [[ "${SSO_BROWSER_QA:-0}" == 1 ]]; then node deploy/qa/sso_browser.cjs; fi
