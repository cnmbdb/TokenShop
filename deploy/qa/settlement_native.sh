#!/bin/bash
set -euo pipefail
network=ts-settle-native-$(openssl rand -hex 3); db=$network-db; native=$network-native; pw=$(openssl rand -hex 20)
cleanup(){ docker rm -f "$native" "$db" >/dev/null 2>&1 || true; docker network rm "$network" >/dev/null 2>&1 || true; }
trap cleanup EXIT
docker network create "$network" >/dev/null
docker run -d --rm --name "$db" --network "$network" -e POSTGRES_PASSWORD="$pw" -e POSTGRES_DB=newapi postgres:18-alpine >/dev/null
for i in {1..40};do docker exec "$db" pg_isready -h 127.0.0.1 -U postgres >/dev/null 2>&1&&break;sleep 1;done
docker run -d --rm --name "$native" --network "$network" -p 127.0.0.1::3000 -e SQL_DSN="postgresql://postgres:$pw@$db:5432/newapi?sslmode=disable" -e SESSION_SECRET="$(openssl rand -hex 32)" "${QA_NEW_API_IMAGE:-calciumion/new-api:latest}" >/dev/null
export QA_NEW_ORIGIN="http://$(docker port "$native" 3000/tcp|head -1)" QA_NEW_ROOT_PASSWORD="$(openssl rand -hex 24)"
for i in {1..60};do curl --noproxy '*' -fsS "$QA_NEW_ORIGIN/api/setup" >/dev/null 2>&1&&break;sleep 1;done
# Test fixture only, no model request and no production data.
docker exec -i "$db" psql -U postgres -d newapi -v ON_ERROR_STOP=1 <<'SQL' >/dev/null
INSERT INTO channels (id,type,key,status,name,base_url,models,"group") VALUES(9,1,'fixture-not-real',2,'tokenshop-2-10','http://fixture.invalid','gpt-test','ts_2_10');
INSERT INTO logs (user_id,created_at,type,username,model_name,quota,prompt_tokens,completion_tokens,channel_id,request_id,content,ip,other,use_time,is_stream,token_name,token_id,"group",upstream_request_id) VALUES(1,extract(epoch FROM now())::bigint,2,'qa','gpt-test',500000,500,100,9,'qa-consume','fixture','fixture','{"is_task":true,"task_id":"task_0123456789abcdefghijklmnopqrstuv"}',2,false,'test',1,'default',''),(1,extract(epoch FROM now())::bigint,2,'qa','gpt-other',999999,1,1,10,'qa-other','fixture','fixture','{}',1,false,'test',1,'default',''),(1,extract(epoch FROM now())::bigint,6,'qa','gpt-test',100000,0,0,9,'qa-refund-different-request','fixture','fixture','{"task_id":"task_0123456789abcdefghijklmnopqrstuv","pre_consumed_quota":500000,"actual_quota":400000}',1,false,'test',1,'default','');
SQL
python3 - <<'PY'
# coding: utf-8
import json,os,urllib.request,time
origin=os.environ['QA_NEW_ORIGIN'];p=os.environ['QA_NEW_ROOT_PASSWORD'];op=urllib.request.build_opener(urllib.request.ProxyHandler({}))
def req(path,body=None,token=None,proof=None):
 h={'Content-Type':'application/json','Origin':origin}
 if token:h.update(Authorization='Bearer '+token,**{'New-Api-User':'1'})
 if proof:h['X-Security-Proof']=proof
 r=urllib.request.Request(origin+'/api/'+path,headers=h,data=None if body is None else json.dumps(body).encode())
 with op.open(r,timeout=15) as res:d=json.load(res)
 assert d['success'],path
 return d['data']
assert not req('setup')['status'];req('setup',dict(username='qa-root',password=p,confirmPassword=p))
jwt=req('user/login',dict(username='qa-root',password=p))['access_token']
scopes=['log:read']; proof=req('verify',{'scope':'access_token.generate','method':'password','password':p,'context':{'scopes':scopes,'expires_at':0}},jwt)['proof_token']
token=req('user/access_tokens',{'name':'qa-log-reader','scopes':scopes,'expires_at':0},jwt,proof)['token']
f='channel=9&type=2&start_timestamp='+str(int(time.time())-120)+'&end_timestamp='+str(int(time.time())+120)
data=req('log/?'+f+'&p=1&page_size=30',token=token)
assert data['page']==1 and data['page_size']==30 and data['total']==1 and data['items'][0]['channel']==9 and data['items'][0]['type']==2 and data['items'][0]['quota']==500000 and data['items'][0]['channel_name']=='tokenshop-2-10'
assert req('log/stat?'+f,token=token)['quota']==500000
charge=data['items'][0]
refund=req('log/?'+f.replace('type=2','type=6')+'&p=1&page_size=30',token=token)['items'][0]
assert refund['request_id']!=charge['request_id'] and refund['id']!=charge['id'] and refund['quota']==100000 and refund['channel']==9
assert json.loads(charge['other'])['task_id']==json.loads(refund['other'])['task_id']=='task_0123456789abcdefghijklmnopqrstuv'
assert json.loads(refund['other'])['pre_consumed_quota']==500000 and json.loads(refund['other'])['actual_quota']==400000
assert req('status',token=token)['quota_per_unit']>0
print('PASS native New API scoped log:read token, channel filter, real pagination, quota summary, quota unit, and same task_id across distinct native consume/refund request IDs')
PY
