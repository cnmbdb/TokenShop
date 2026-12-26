import urllib.request,urllib.error,http.cookiejar,json,os,secrets,urllib.parse,time
shop=os.environ['QA_SHOP_ORIGIN']; new=os.environ['QA_NEW_ORIGIN']
class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self,*a,**k):return None
def browser():
    jar=http.cookiejar.CookieJar(); return jar,urllib.request.build_opener(urllib.request.ProxyHandler({}),urllib.request.HTTPCookieProcessor(jar),NoRedirect())
def call(c,base,path,body=None,headers=None,expected=200,method=None):
    hdr={"Content-Type":"application/json","Origin":base};hdr.update(headers or {})
    req=urllib.request.Request(base+path,data=None if body is None else json.dumps(body).encode(),headers=hdr,method=method)
    try:r=c.open(req,timeout=30)
    except urllib.error.HTTPError as error:r=error
    with r:
        raw=r.read()
        if r.code!=expected:raise AssertionError((path,r.code,raw[:200].decode(errors="replace")))
        return (json.loads(raw) if raw and raw[:1] in (b'{',b'[') else None,r.headers)
def newcall(c,path,body=None,headers=None):
    result,_=call(c,new,"/api/"+path,body,headers)
    assert result.get("success"),(path,result.get("message"))
    return result.get("data")
def clear_shop(jar):
    for ck in list(jar):
        if ck.name=="ts_session":jar.clear(ck.domain,ck.path,ck.name)
jar,c=browser()
pw=secrets.token_hex(16)
call(c,shop,"/api/register",{"Email":"qa-buyer@example.test","Password":pw},expected=201)
call(c,shop,"/api/login",{"Email":"qa-buyer@example.test","Password":pw},expected=204)
local=call(c,shop,"/api/me")[0];assert local["RoleID"]==1
start=call(c,shop,"/api/sso/open",{})[0]["URL"]
_,headers=call(c,shop,start,expected=303)
callback=urllib.parse.urlsplit(headers["Location"])
assert callback.netloc==urllib.parse.urlsplit(new).netloc
login=newcall(c,"oauth/tokenshop?"+callback.query)
assert login["user"]["role"]==1
assert any(x.name=="new_api_refresh" for x in jar)
new_id=login["user"]["id"]
print("PASS TokenShop -> official New API OAuth: member account",new_id)
clear_shop(jar)
call(c,shop,"/api/user/auth/tokenshop",{"Mode":"login"},expected=204)
back=call(c,shop,"/api/me")[0]
assert back["ID"]==local["ID"] and back["RoleID"]==1
print("PASS official New API session -> same TokenShop member")
opened=call(c,shop,"/api/user/auth/tokenshop",{"Mode":"open"})[0]["URL"]
assert opened==new+"/dashboard"
print("PASS linked returning user -> New API dashboard")
# New API-native user without previous TokenShop account.
jar2,c2=browser(); p2=secrets.token_hex(16)
newcall(c2,"user/register",{"username":"qanative","password":p2})
native=newcall(c2,"user/login",{"username":"qanative","password":p2})
assert native["user"]["role"]==1
call(c2,shop,"/api/user/auth/tokenshop",{"Mode":"login"},expected=204)
member=call(c2,shop,"/api/me")[0]
assert member["RoleID"]==1 and member["Email"].endswith("@sso.tokenshop.invalid")
assert member["ID"]!=local["ID"]
clear_shop(jar2)
call(c2,shop,"/api/user/auth/tokenshop",{"Mode":"login"},expected=204)
assert call(c2,shop,"/api/me")[0]["ID"]==member["ID"]
assert call(c2,shop,"/api/user/auth/tokenshop",{"Mode":"open"})[0]["URL"]==new+"/dashboard"
call(c2,shop,"/api/sso/open",{},expected=409)
print("PASS existing New API user -> safe ordinary member + stable identity, no duplicate")
# Origin and cookie must be valid; ordinary members cannot read directory.
call(c2,shop,"/api/newapi-directory",expected=403)
call(c2,shop,"/api/user/auth/tokenshop",{"Mode":"login"},headers={"Origin":"http://untrusted.invalid"},expected=403)
j3,c3=browser()
call(c3,shop,"/api/user/auth/tokenshop",{"Mode":"login"},expected=401)
print("PASS no session, cross-origin and directory permission checks")
# Admin directory synchronization reflects both created upstream members.
j4,c4=browser()
call(c4,shop,"/api/login",{"Email":"qa-admin@example.test","Password":os.environ["QA_SHOP_ADMIN_PASSWORD"]},expected=204)
call(c4,shop,"/api/newapi-directory",{},expected=204)
d=call(c4,shop,"/api/newapi-directory")[0]
assert d["LastSuccess"] and not d["Error"]
ids={u["ID"]:u for u in d["Users"]}
assert ids[new_id]["LinkedUserID"]==local["ID"] and ids[native["user"]["id"]]["LinkedUserID"]==member["ID"]
print("PASS real New API directory sync with matched IDs:",len(ids),"users")
