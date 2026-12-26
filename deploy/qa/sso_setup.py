import os,json,secrets,urllib.request,sys,time
origin=os.environ["QA_NEW_ORIGIN"]
shop=os.environ["QA_SHOP_ORIGIN"]
secret=os.environ["QA_SSO_SECRET"]
opener=urllib.request.build_opener(urllib.request.ProxyHandler({}))
def request(path,body=None,token=None,method=None):
    headers={"Content-Type":"application/json","Origin":origin}
    if token: headers.update({"Authorization":"Bearer "+token,"New-Api-User":"1"})
    req=urllib.request.Request(origin+"/api/"+path,data=None if body is None else json.dumps(body).encode(),headers=headers,method=method)
    with opener.open(req,timeout=10) as r: x=json.load(r)
    if not x.get("success"): raise RuntimeError(f"{path} failed: {x.get('message','')}")
    return x.get("data")
assert not request("setup")["status"]
password=secrets.token_hex(16)
request("setup",dict(username="qaroot",password=password,confirmPassword=password))
root=request("user/login",dict(username="qaroot",password=password))
assert root["user"]["id"]==1
token=root["access_token"]
request("option/",{"key":"ServerAddress","value":origin},token,"PUT")
request("custom-oauth-provider/",{
"name":"TokenShop","slug":"tokenshop","enabled":True,"client_id":"tokenshop-local","client_secret":secret,
"authorization_endpoint":shop+"/api/sso/authorize","token_endpoint":"http://ts-sso-qa:8080/api/sso/token","user_info_endpoint":"http://ts-sso-qa:8080/api/sso/userinfo","scopes":"profile email","user_id_field":"id","username_field":"username","display_name_field":"name","email_field":"email","auth_style":1
},token)
print(token)
