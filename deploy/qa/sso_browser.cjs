const { chromium }=require(process.env.PLAYWRIGHT_CORE || 'playwright-core');
const assert=require('node:assert/strict');
const shop=process.env.QA_SHOP_ORIGIN,newapi=process.env.QA_NEW_ORIGIN;
(async()=>{
const browser=await chromium.launch({executablePath:process.env.CHROME_PATH || '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',headless:true,args:['--no-proxy-server']});
try {
 const ctx=await browser.newContext(), page=await ctx.newPage();
 const pw='browser-qa-password-26';
 const setup=await ctx.request.post(shop+'/api/register',{headers:{Origin:shop},data:{Email:'qa-browser@example.test',Password:pw}});assert.equal(setup.status(),201);
 await page.goto(shop);await page.locator('input[name=Email]').fill('qa-browser@example.test');
 await page.locator('input[name=Current]').fill(pw);await page.getByRole('button',{name:'登录',exact:true}).click();
 await page.getByText('TokenShop · 会员中心').waitFor();
 await page.getByRole('button',{name:'我的账号'}).click();
 await page.getByRole('menuitem',{name:'前往 New API'}).click();
 await page.waitForURL(u=>u.origin===newapi&&!u.pathname.startsWith('/oauth/'),{timeout:25000});
 assert((await ctx.cookies(newapi+'/api/user/auth/refresh')).some(c=>c.name==='new_api_refresh'));
 console.log('PASS Chrome UI TokenShop -> official New API callback -> dashboard');
 await ctx.clearCookies({name:'ts_session'});
 await page.goto(shop);
 await page.getByText('TokenShop · 会员中心').waitFor({timeout:20000});
 await page.getByText('qa-browser@example.test',{exact:true}).waitFor();
 console.log('PASS Chrome same browser New API -> TokenShop automatic member login');
 await page.getByRole('button',{name:'退出登录',exact:true}).click();
 await page.getByRole('heading',{name:'登录账号'}).waitFor();
 await page.waitForTimeout(1000);
 assert(await page.getByRole('heading',{name:'登录账号'}).isVisible());
 console.log('PASS explicit logout does not silently re-login');
 await ctx.close();
} finally {await browser.close();}
})().catch(err=>{console.error(err.message);process.exit(1)});
