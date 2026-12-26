const { chromium }=require(process.env.PLAYWRIGHT_CORE || 'playwright-core');
const assert=require('node:assert/strict');
const shop=process.env.QA_SHOP_ORIGIN,newapi=process.env.QA_NEW_ORIGIN;
const shopPassword=process.env.QA_SHOP_ADMIN_PASSWORD,rootPassword=process.env.QA_NEW_ROOT_PASSWORD;
(async()=>{
const browser=await chromium.launch({executablePath:process.env.CHROME_PATH||'/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',headless:true,args:['--no-proxy-server','--no-sandbox']});
try{
 const ctx=await browser.newContext({viewport:{width:1440,height:900}}),page=await ctx.newPage();
 const errors=[];page.on('pageerror',e=>errors.push(e.message));
 // The native page is unchanged before the extension is enabled.
 await page.goto(newapi);assert.equal(await page.locator('script[src="/_tokenshop-navigation/index.js"]').count(),0);
 await page.goto(shop);await page.locator('input[name=Email]').fill('qa-admin@example.test');await page.locator('input[name=Current]').fill(shopPassword);await page.getByRole('button',{name:'登录',exact:true}).click();
 await page.getByRole('link',{name:'插件管理',exact:true}).click();await page.getByText('New API 导航扩展',{exact:true}).waitFor();
 await page.getByRole('switch',{name:'启用导航扩展'}).click();await page.getByRole('button',{name:'保存配置'}).click();await page.getByText('配置已保存').waitFor();
 console.log('PASS TokenShop native admin toggles the extension');
 await page.goto(newapi);await page.locator('header [data-ts-nav="desktop"] a').filter({hasText:'加入托售 Token'}).waitFor();
 assert.equal(await page.locator('header [data-ts-nav="desktop"] a').filter({hasText:'加入托售 Token'}).getAttribute('href'),shop);
 await page.setViewportSize({width:390,height:844});
 // The public native mobile overlay has the extension link as well.
 await page.getByRole('button',{name:/toggle navigation menu|导航菜单/i}).click();
 await page.locator('nav [data-ts-nav="mobile"] a').filter({hasText:'加入托售 Token'}).waitFor();
 await page.getByRole('button',{name:/toggle navigation menu|导航菜单/i}).click();
 await page.setViewportSize({width:1440,height:900});console.log('PASS official New API desktop and mobile navigation injection');
 const login=await ctx.request.post(newapi+'/api/user/login',{headers:{Origin:newapi},data:{username:'qaroot',password:rootPassword}});assert((await login.json()).success);
 await page.goto(newapi+'/system-settings/site/header-navigation');
 await page.getByRole('heading',{name:'TokenShop · 自定义导航'}).waitFor({timeout:20000});
 const panel=page.locator('[data-ts-nav-panel]');await panel.locator('input[type=text]').first().fill('供应商中心');
 await panel.getByRole('button',{name:'添加菜单'}).click();await panel.locator('input[type=text]').nth(1).fill('帮助中心');await panel.locator('input[type=url]').nth(1).fill(shop+'/#/help');
 await panel.getByRole('button',{name:'保存自定义导航'}).click();
 await page.locator('header [data-ts-nav="desktop"] a').filter({hasText:'供应商中心'}).waitFor({timeout:20000});
 const read=await ctx.request.get(shop+'/api/extensions/newapi-navigation');const cfg=await read.json();assert.equal(cfg.Config.Items.length,2);assert.equal(cfg.Config.Items[0].Title,'供应商中心');
 console.log('PASS New API Root settings update the same TokenShop configuration');
 // Native member cannot write through the reserved API; native login still works.
 const memberCtx=await browser.newContext();
 let r=await memberCtx.request.post(newapi+'/api/user/register',{headers:{Origin:newapi},data:{username:'navmember',password:'qa-member-password-26'}});assert((await r.json()).success);
 r=await memberCtx.request.post(newapi+'/api/user/login',{headers:{Origin:newapi},data:{username:'navmember',password:'qa-member-password-26'}});assert((await r.json()).success);
 r=await memberCtx.request.post(newapi+'/api/user/auth/tokenshop-navigation',{headers:{Origin:newapi},data:cfg.Config});assert.equal(r.status(),403);
 console.log('PASS native ordinary member denied extension write');
 const memberPage=await memberCtx.newPage();await memberPage.goto(newapi);await memberPage.locator('header [data-ts-nav="desktop"] a').filter({hasText:'供应商中心'}).click();await memberPage.getByText('TokenShop · 会员中心').waitFor({timeout:25000});
 console.log('PASS click through from real New API native member into TokenShop SSO');await memberCtx.close();
 await page.goto(shop+'/#/extensions');await page.getByText('New API 导航扩展',{exact:true}).waitFor();await page.getByRole('switch',{name:'启用导航扩展'}).click();await page.getByRole('button',{name:'保存配置'}).click();await page.getByText('配置已保存').waitFor();
 await page.goto(newapi);assert.equal(await page.locator('script[src="/_tokenshop-navigation/index.js"]').count(),0);assert.equal(await page.locator('[data-ts-nav]').count(),0);assert.equal(errors.length,0,errors.join('\n'));
 console.log('PASS disabling returns original official page, zero page errors');await ctx.close();
}finally{await browser.close()}
})().catch(err=>{console.error(err.message);process.exit(1)});
