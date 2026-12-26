const { chromium }=require(process.env.PLAYWRIGHT_CORE || 'playwright-core');
const assert=require('node:assert/strict');
const shop=process.env.QA_SHOP_ORIGIN,newapi=process.env.QA_NEW_ORIGIN;
const script=shop+'/api/extensions/newapi-navigation/script/';
const password=process.env.QA_SHOP_ADMIN_PASSWORD, rootPassword=process.env.QA_NEW_ROOT_PASSWORD;
(async()=>{
 const browser=await chromium.launch({executablePath:process.env.CHROME_PATH,headless:true,args:['--no-proxy-server','--no-sandbox']});
 try {
  const ctx=await browser.newContext({viewport:{width:1440,height:900}}),page=await ctx.newPage();
  const errors=[];page.on('pageerror',e=>errors.push(e.message));
  page.on("requestfailed",r=>{if(r.url().startsWith(script))console.log("script request failed",r.failure()?.errorText)});
  await page.goto(newapi);
  assert.equal(await page.locator('script[src="'+script+'index.js"]').count(),1);
  assert.equal(await page.locator('[data-ts-nav]').count(),0);
  await page.goto(shop);await page.locator('input[name=Email]').fill('qa-admin@example.test');await page.locator('input[name=Current]').fill(password);await page.getByRole('button',{name:'登录',exact:true}).click();
  await page.getByRole('link',{name:'插件管理',exact:true}).click();await page.getByText('New API 导航扩展',{exact:true}).waitFor();
  await page.getByText('脚本入口已配置',{exact:true}).waitFor();
  await page.getByRole('switch',{name:'启用导航扩展'}).click();await page.getByRole('button',{name:'保存配置'}).click();await page.getByText('配置已保存').waitFor();
  console.log('PASS TokenShop admin controls native external script');
  await page.goto(newapi);const nav=page.locator('header [data-ts-nav="desktop"] a').filter({hasText:'加入托售 Token'});await nav.waitFor();
  assert.equal(await nav.getAttribute('href'),shop);
  assert.equal(new URL(page.url()).origin,newapi);
  await page.setViewportSize({width:390,height:844});await page.getByRole('button',{name:/toggle navigation menu|导航菜单/i}).click();await page.locator('nav [data-ts-nav="mobile"] a').filter({hasText:'加入托售 Token'}).waitFor();
  await page.getByRole('button',{name:/toggle navigation menu|导航菜单/i}).click();await page.setViewportSize({width:1440,height:900});
  console.log('PASS real official New API desktop and mobile on its original origin');
  const login=await ctx.request.post(newapi+'/api/user/login',{headers:{Origin:newapi},data:{username:'qaroot',password:rootPassword}});assert((await login.json()).success);
  await page.goto(newapi+'/system-settings/site/header-navigation');
  await page.getByRole('heading',{name:'TokenShop · 自定义导航'}).waitFor({timeout:20000});
  // Regression: plugin must not shrink the native form or occupy a fixed
  // slot outside the official settings scroll body. Verify on short desktop
  // and narrow mobile viewports, including access to the very last button.
  for(const viewport of [{width:1440,height:900},{width:1024,height:600},{width:390,height:740}]){
   await page.setViewportSize(viewport);
   const geometry=await page.evaluate(()=>{
    const p=document.querySelector('[data-ts-nav-panel]'), form=p.parentElement.querySelector('form');
    let scroll=p.parentElement;while(scroll&&scroll.tagName!=='MAIN'&&!['auto','scroll'].includes(getComputedStyle(scroll).overflowY))scroll=scroll.parentElement;
    const last=[...p.querySelectorAll('button')].at(-1);
    if(!scroll||scroll.tagName==='MAIN'||!form||p.closest('form'))return {mounted:false};
    scroll.scrollTop=0;
    const viewport=scroll.getBoundingClientRect(), f=form.getBoundingClientRect(), b=p.getBoundingClientRect();
    const nativeTop=f.top>=viewport.top-2&&f.top<viewport.bottom;
    const nativeHeight=f.height, nativeScroll=form.scrollHeight;
    scroll.scrollTop=scroll.scrollHeight;
    const end=last.getBoundingClientRect();
    return {mounted:true,ordered:b.top>=f.bottom-1,nativeTop,nativeHeight,nativeScroll,visibleBottom:end.bottom<=viewport.bottom+2&&end.top>=viewport.top-2,overflow:scroll.scrollHeight>scroll.clientHeight,width:p.scrollWidth,client:p.clientWidth};
   });
   assert(geometry.mounted&&geometry.ordered&&geometry.nativeTop&&geometry.visibleBottom&&geometry.nativeHeight>=geometry.nativeScroll-2&&geometry.width<=geometry.client+2,JSON.stringify({viewport,geometry}));
   if(viewport.height<800)assert(geometry.overflow,'expected shared scrolling at reduced height');
  }
  await page.setViewportSize({width:1440,height:900});
  console.log('PASS Root form and extension share normal scrolling on desktop, short screen and mobile');
  const panel=page.locator('[data-ts-nav-panel]');await panel.locator('input[type=text]').first().fill('供应商中心');
  await panel.getByRole('button',{name:'添加菜单'}).click();await panel.locator('input[type=text]').nth(1).fill('帮助中心');await panel.locator('input[type=url]').nth(1).fill(shop+'/#/help');
  const saveResponse=page.waitForResponse(r=>r.url()===script+'save'&&r.request().method()==='POST');
  await panel.getByRole('button',{name:'保存自定义导航'}).click();
  const result=await saveResponse;assert.equal(result.status(),204);
  assert.equal((await result.request().allHeaders()).cookie,undefined,'cross-origin write must not carry cookies');
  await page.locator('header [data-ts-nav="desktop"] a').filter({hasText:'供应商中心'}).waitFor({timeout:20000});
  let cfg=await (await ctx.request.get(shop+'/api/extensions/newapi-navigation')).json();assert.equal(cfg.Config.Items.length,2);assert.equal(cfg.Config.Items[0].Title,'供应商中心');
  console.log('PASS real native Root saves cross-origin shared config; no credentials in config');
  const member=await browser.newContext();
  const r=await member.request.post(newapi+'/api/user/register',{headers:{Origin:newapi},data:{username:'navmember',password:'qa-member-password-26'}});assert((await r.json()).success);
  const m=await member.request.post(newapi+'/api/user/login',{headers:{Origin:newapi},data:{username:'navmember',password:'qa-member-password-26'}});const data=await m.json();assert(data.success);
  assert.equal((await member.request.post(script+'save',{headers:{Origin:newapi,Authorization:'Bearer '+data.data.access_token},data:cfg.Config})).status(),403);
  assert.equal((await member.request.get(script+'config',{headers:{Origin:'http://untrusted.test'}})).status(),403);
  const mpage=await member.newPage();await mpage.goto(newapi);await mpage.locator('header [data-ts-nav="desktop"] a').filter({hasText:'供应商中心'}).waitFor();
  await mpage.goto(newapi+'/system-settings/site/header-navigation');await mpage.waitForTimeout(1000);assert.equal(await mpage.locator('[data-ts-nav-panel]').count(),0);
  console.log('PASS member and unrelated origins cannot edit, native member page remains usable');await member.close();
  await page.goto(shop+'/#/extensions');await page.getByText('New API 导航扩展',{exact:true}).waitFor();await page.getByRole('switch',{name:'启用导航扩展'}).click();await page.getByRole('button',{name:'保存配置'}).click();await page.getByText('配置已保存').waitFor();
  await page.goto(newapi);await page.waitForTimeout(1500);assert.equal(await page.locator('script[src="'+script+'index.js"]').count(),1);
  assert.equal(await page.locator('[data-ts-nav],link[data-ts-nav-css],[data-ts-nav-panel]').count(),0);assert.equal(errors.length,0,errors.join('\n'));
  console.log('PASS disabled script is inert; original page intact, zero page errors');
  await ctx.close();
 } finally {await browser.close()}
})().catch(err=>{console.error(err.message);process.exit(1)});
