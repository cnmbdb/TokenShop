"""Initialize a disposable New API instance through its native API only."""
import json, os, urllib.request
origin=os.environ['QA_NEW_ORIGIN']
opener=urllib.request.build_opener(urllib.request.ProxyHandler({}))
def request(path,body=None,token=None,method=None):
    headers={'Content-Type':'application/json','Origin':origin}
    if token: headers.update({'Authorization':'Bearer '+token,'New-Api-User':'1'})
    req=urllib.request.Request(origin+'/api/'+path, data=None if body is None else json.dumps(body).encode(),headers=headers,method=method)
    with opener.open(req,timeout=15) as response: data=json.load(response)
    if not data.get('success'): raise RuntimeError(path+' failed')
    return data.get('data')
assert not request('setup')['status'], 'Refusing to run against an already-initialized New API instance'
root_password=os.environ['QA_NEW_ROOT_PASSWORD']
request('setup',dict(username='qa-root',password=root_password,confirmPassword=root_password))
token=request('user/login',dict(username='qa-root',password=root_password))['access_token']
request('option/',{'key':'ServerAddress','value':origin},token,'PUT')
request('user/register',dict(username=os.environ['QA_NATIVE_MEMBER'],password=os.environ['QA_NATIVE_MEMBER_PASSWORD']))
print('Official New API QA setup complete')
