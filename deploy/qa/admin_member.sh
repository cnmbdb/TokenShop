#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/../.."
# Uses dedicated disposable containers. Stop if the standard QA ports are occupied.
docker build -q -t tokenshop-admin-users-qa:local . >/dev/null
export QA_SHOP_ORIGIN=http://127.0.0.1:5173 QA_NEW_ORIGIN=http://localhost:13001
export QA_NEW_ROOT_PASSWORD=$(openssl rand -hex 24) QA_SHOP_ADMIN_PASSWORD=$(openssl rand -hex 24)
export AUTH_GATEWAY_CLIENT_SECRET=$(openssl rand -hex 32) POSTGRES_PASSWORD=$(openssl rand -hex 24)
network=ts-admin-users-$(openssl rand -hex 4); pg=$network-db; native=$network-native; gateway=$network-gateway; shop=$network-shop
cleanup(){ docker rm -f "$shop" "$gateway" "$native" "$pg" >/dev/null 2>&1 || true; docker network rm "$network" >/dev/null 2>&1 || true; }
trap cleanup EXIT
docker network create "$network" >/dev/null
docker run -d --rm --name "$pg" --network "$network" -e POSTGRES_PASSWORD postgres:18-alpine >/dev/null
docker run -d --rm --name "$native" --network "$network" -e SQLITE_PATH=/tmp/qa.db "${QA_NEW_API_IMAGE:-calciumion/new-api:v1.0.0-rc.53}" >/dev/null
export AUTH_GATEWAY_ORIGIN="$QA_NEW_ORIGIN" AUTH_GATEWAY_CALLBACK="$QA_SHOP_ORIGIN/api/federated/callback" AUTH_GATEWAY_CLIENT_ID=tokenshop
export NEW_API_URL="http://$native:3000" AUTH_GATEWAY_INTERNAL_URL="http://$gateway:8080"
docker run -d --rm --name "$gateway" --network "$network" -p 127.0.0.1:13001:8080 -e AUTH_GATEWAY_ORIGIN -e AUTH_GATEWAY_CALLBACK -e AUTH_GATEWAY_CLIENT_ID -e AUTH_GATEWAY_CLIENT_SECRET -e NEW_API_URL tokenshop-admin-users-qa:local auth-gateway >/dev/null
for i in {1..60};do if docker exec "$pg" pg_isready -h 127.0.0.1 -U postgres >/dev/null 2>&1 && curl --noproxy '*' -fsS "$QA_NEW_ORIGIN/api/setup" >/dev/null 2>&1;then break;fi;sleep 1;done
export NEW_API_USER_ID=1
export NEW_API_ACCESS_TOKEN=$(python3 - <<'PY'
import json,os,urllib.request
o=os.environ['QA_NEW_ORIGIN'];op=urllib.request.build_opener(urllib.request.ProxyHandler({}))
def req(path,body=None,token=None,method=None,proof=None):
 h={'Content-Type':'application/json','Origin':o}
 if token:h.update(Authorization='Bearer '+token, **{'New-Api-User':'1'})
 if proof:h['X-Security-Proof']=proof
 q=urllib.request.Request(o+'/api/'+path,data=None if body is None else json.dumps(body).encode(),headers=h,method=method)
 with op.open(q,timeout=15) as r: d=json.load(r)
 assert d.get('success'),path
 return d.get('data')
assert not req('setup')['status']
pw=os.environ['QA_NEW_ROOT_PASSWORD']
req('setup',dict(username='qa-root',password=pw,confirmPassword=pw))
token=req('user/login',dict(username='qa-root',password=pw))['access_token']
req('option/',{'key':'ServerAddress','value':o},token,'PUT')
# Match production: scoped management PAT, not a temporary browser JWT.
scopes=['user:read','user:write']
proof=req('verify',{'scope':'access_token.generate','method':'password','password':pw,'context':{'scopes':scopes,'expires_at':0}},token)['proof_token']
print(req('user/access_tokens',{'name':'qa-integration','scopes':scopes,'expires_at':0},token,proof=proof)['token'])
PY
)
export DATABASE_URL="postgres://postgres:$POSTGRES_PASSWORD@$pg:5432/postgres?sslmode=disable"
printf '%s\n' "$QA_SHOP_ADMIN_PASSWORD" | docker run --rm -i --network "$network" -e DATABASE_URL tokenshop-admin-users-qa:local bootstrap qa-admin@example.test
export APP_ORIGIN="$QA_SHOP_ORIGIN" AUTH_MODE=newapi AUTH_LOCAL_ADMIN=1
docker run -d --rm --name "$shop" --network "$network" -p 127.0.0.1:5173:8080 -e DATABASE_URL -e APP_ORIGIN -e AUTH_MODE -e AUTH_LOCAL_ADMIN -e AUTH_GATEWAY_ORIGIN -e AUTH_GATEWAY_INTERNAL_URL -e AUTH_GATEWAY_CLIENT_ID -e AUTH_GATEWAY_CLIENT_SECRET -e NEW_API_URL -e NEW_API_USER_ID -e NEW_API_ACCESS_TOKEN tokenshop-admin-users-qa:local >/dev/null
for i in {1..40};do if curl --noproxy '*' -fsS "$QA_SHOP_ORIGIN/api/federated/config" >/dev/null 2>&1;then break;fi;sleep 1;done
node deploy/qa/admin_member_browser.cjs
# Run existing suite against the disposable database (tests each create a unique schema).
export TEST_DATABASE_URL="host=$pg user=postgres password=$POSTGRES_PASSWORD dbname=postgres sslmode=disable"
docker run --rm --network "$network" -e TEST_DATABASE_URL -v "$PWD/server:/src" -w /src golang:1.25-alpine go test -count=1 ./...
