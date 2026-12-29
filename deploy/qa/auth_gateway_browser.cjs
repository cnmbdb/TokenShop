// Run only against a disposable native New API and TokenShop QA database.
const {chromium}=require(process.env.PLAYWRIGHT_CORE||'playwright-core');
const assert=require('node:assert/strict');
const shop=process.env.QA_SHOP_ORIGIN||'http://127.0.0.1:5173';
const newapi=process.env.QA_NEW_ORIGIN||'http://localhost:13001';
const member=process.env.QA_NATIVE_MEMBER||'qa-user';
const memberPassword=process.env.QA_NATIVE_MEMBER_PASSWORD||'Qa-member-pass-2026';
const nativeRootPassword=process.env.QA_NEW_ROOT_PASSWORD;
const localRootPassword=process.env.QA_SHOP_ADMIN_PASSWORD||'qa-local-admin-test-password';
async function nativeLogin(p,username,password){
 await p.waitForURL(u=>u.origin===newapi&&['/login','/sign-in'].includes(u.pathname),{timeout:25000});
 await p.locator('input[name=username]').fill(username);
 await p.locator('input[name=password]').fill(password);
 await p.locator('button[type=submit]').first().click();
}
async function me(ctx){const r=await ctx.request.get(shop+'/api/me');assert.equal(r.status(),200);return r.json()}
async function memberPage(p){await p.getByRole('heading',{name:'TokenShop · 会员中心'}).waitFor({timeout:30000})}
(async()=>{const browser=await chromium.launch({executablePath:process.env.CHROME_PATH,headless:true,args:['--no-sandbox','--no-proxy-server']});try{
 const ctx=await browser.newContext(),page=await ctx.newPage();
 await page.goto(shop);await nativeLogin(page,member,memberPassword);await memberPage(page);
 const first=await me(ctx);assert.equal(first.RoleID,1);assert(first.NewAPIID>0);assert([member,member+"@example.test"].includes(first.IdentityLabel));
 console.log('PASS native New API password login -> automatic cross-origin member callback');
 await ctx.clearCookies({name:'ts_session'});await page.goto(shop);await memberPage(page);assert.equal((await me(ctx)).ID,first.ID);
 console.log('PASS existing New API browser session -> same TokenShop identity without credentials');
 await page.getByRole('button',{name:'退出登录',exact:true}).click();await page.getByRole('heading',{name:'登录账号'}).waitFor();assert.equal(await page.locator('input[type=password]').count(),0);assert.equal(await page.getByText('New API').count(),0);await page.getByRole('button',{name:'登录',exact:true}).waitFor();await page.getByRole('button',{name:'注册账号',exact:true}).waitFor();await page.getByRole('link',{name:'忘记密码？',exact:true}).waitFor();
 console.log('PASS logout and no local normal-member password input');await ctx.close();
 if(process.env.QA_ROLE_ONLY!=="1"){
 const reg=await browser.newContext(),rp=await reg.newPage();const newUser='qa-reg-'+Date.now().toString(36),password='Qa-registration-2026';
 await rp.goto(shop+'/api/federated/start?action=register');await rp.waitForURL(u=>u.origin===newapi&&u.pathname==='/register',{timeout:20000});
 await rp.locator('input[name=username]').fill(newUser);await rp.locator('input[name=password]').fill(password);await rp.locator('input[name=confirmPassword]').fill(password);await rp.getByRole('button',{name:'Create account',exact:true}).click();
 const result=await Promise.race([rp.waitForURL(u=>u.origin===newapi&&['/login','/sign-in'].includes(u.pathname),{timeout:30000}).then(()=> 'login'),rp.getByRole('heading',{name:'TokenShop · 会员中心'}).waitFor({timeout:30000}).then(()=> 'member')]);
 if(result==='login')await nativeLogin(rp,newUser,password);await memberPage(rp);const created=await me(reg);assert.equal(created.RoleID,1);assert.notEqual(created.ID,first.ID);assert.equal(created.IdentityLabel,newUser);console.log('PASS official New API registration and first login -> automatic new TokenShop member');await reg.close();
 }
 if(nativeRootPassword&&process.env.QA_ROLE_ONLY==="1"){
 const root=await browser.newContext(),ap=await root.newPage();
 await ap.goto(shop);await nativeLogin(ap,'qa-root',nativeRootPassword);
 await ap.getByRole('button',{name:'我的账号'}).waitFor({timeout:30000});
 const user=await me(root);assert.equal(user.RoleID,2);assert.equal(user.NewAPIID,1);
 await ap.getByText('插件管理',{exact:true}).first().waitFor();
 assert.equal((await root.request.get(shop+'/api/roles')).status(),200);
 assert.equal((await root.request.get(shop+'/api/extensions/newapi-navigation')).status(),200);
 await root.clearCookies({name:'ts_session'});await ap.goto(shop);await ap.getByRole('button',{name:'我的账号'}).waitFor({timeout:30000});
 assert.equal((await me(root)).ID,user.ID);
 console.log('PASS first native Root SSO automatically opens TokenShop administration; same identity on repeat');
 await root.close();
 }else if(nativeRootPassword){const root=await browser.newContext(),ap=await root.newPage();await ap.goto(shop+'/?admin=1');await ap.locator('input[name=Email]').fill('qa-admin@example.test');await ap.locator('input[name=Current]').fill(localRootPassword);await ap.getByRole('button',{name:'管理员登录',exact:true}).click();await ap.getByRole('button',{name:'我的账号'}).waitFor();assert.equal((await me(root)).RoleID,2);await ap.getByRole('button',{name:'我的账号'}).click();await ap.getByRole('menuitem',{name:'关联当前 TokenShop 账号'}).click();await nativeLogin(ap,'qa-root',nativeRootPassword);await ap.getByRole('button',{name:'我的账号'}).waitFor({timeout:30000});const linked=await me(root);assert.equal(linked.RoleID,2);assert.equal(linked.NewAPIID,1);await root.clearCookies({name:'ts_session'});await ap.goto(shop);await ap.getByRole('button',{name:'我的账号'}).waitFor({timeout:30000});assert.equal((await me(root)).ID,linked.ID);console.log('PASS explicit dual-auth root binding and subsequent native root SSO');await root.close();}
 }finally{await browser.close()}})().catch(e=>{console.error(e.message);process.exit(1)});
