#!/bin/sh
# Runs only against the local development Sub2API. Requires an acknowledged
# local test admin. All other services are disposable. Never source production env.
set -eu
cd "$(dirname "$0")/../.."
network=tokenshop-stack_default
sub=tokenshop-stack-sub2api
image=$(docker inspect tokenshop-stack-new-api --format '{{.Config.Image}}')
test "$(docker inspect "$sub" --format '{{index .Config.Labels "com.docker.compose.project"}}')" = tokenshop-stack
TS_TEST_LOCAL_SUB_JWT=$(sed -n 's/^SUB2API_ADMIN_JWT=//p' deploy/.env)
: "${TS_TEST_LOCAL_SUB_JWT:?Local Sub2API test admin session required}"
export TS_TEST_LOCAL_SUB_JWT
cleanup(){
 for container in "${model:-}" "${new:-}" "${db:-}"; do
   if [ -n "$container" ]; then docker stop "$container" >/dev/null || true; fi
 done
}
trap cleanup EXIT
trap 'exit 1' INT TERM
export POSTGRES_PASSWORD=$(openssl rand -hex 20) POSTGRES_DB=shoptest
db=$(docker run -d --rm --network "$network" -e POSTGRES_PASSWORD -e POSTGRES_DB postgres:18-alpine)
new=$(docker run -d --rm --network "$network" --name ts-sale-qa -e SQLITE_PATH=/tmp/qa.db -p 127.0.0.1::3000 "$image")
model=$(docker run -d --rm --network "$network" --name ts-qa-model -v "$PWD/deploy/qa/model.conf:/etc/nginx/conf.d/default.conf:ro" nginx:alpine)
addr=$(docker port "$new" 3000/tcp)
for attempt in $(seq 1 45); do
 if docker exec "$db" pg_isready -h 127.0.0.1 -U postgres >/dev/null && curl --noproxy '*' -fs "http://$addr/api/setup" >/dev/null; then break; fi
 sleep 1
done
NEW_API_ACCESS_TOKEN=$(python3 - "$addr" <<'PY'
import json, secrets, sys, urllib.request
client=urllib.request.build_opener(urllib.request.ProxyHandler({}))
def call(path,data=None):
    req=urllib.request.Request("http://"+sys.argv[1]+"/api/"+path,None if data is None else json.dumps(data).encode(),headers={"Content-Type":"application/json"})
    result=json.load(client.open(req,timeout=10))
    if not result.get("success"): raise RuntimeError(path+" failed")
    return result.get("data")
if call("setup")["status"]: raise RuntimeError("Expected empty test instance")
password=secrets.token_hex(12)
call("setup",dict(username="qatest",password=password,confirmPassword=password))
print(call("user/login",dict(username="qatest",password=password))["access_token"])
PY
)
export NEW_API_ACCESS_TOKEN
export TEST_DATABASE_URL="host=$(docker inspect "$db" --format '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}') user=postgres dbname=shoptest sslmode=disable password=$POSTGRES_PASSWORD"
docker run --rm --network "$network" -v "$PWD/server:/src:ro" -v ts-gocache:/root/.cache/go-build -v ts-mod:/go/pkg/mod -w /src -e TS_DIRECT_CL="${TS_DIRECT_CL:-0}" -e TS_SALE_QA=1 -e TS_RELAY_QA=1 -e NEW_API_ACCESS_TOKEN -e TEST_DATABASE_URL -e TS_TEST_LOCAL_SUB_JWT golang:1.25-alpine go test -count=1 -v -run '^TestLocalSale$' ./...
