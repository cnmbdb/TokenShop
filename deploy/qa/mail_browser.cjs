const { chromium }=require(process.env.PLAYWRIGHT_CORE || 'playwright-core');
const assert=require('node:assert/strict');
const shop='http://127.0.0.1:15173';
(async()=>{
 const browser=await chromium.launch({executablePath:process.env.CHROME_PATH||'/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',headless:true,args:['--no-proxy-server']});
 const ctx=await browser.newContext(),page=await ctx.newPage();
 const errors=[];page.on('pageerror',e=>errors.push(e.message));
 const getCode=async(email,subject)=>{
  for(let i=0;i<60;i++){
   const r=await ctx.request.get(shop+'/__mail_qa',{params:{email,subject}});
   if(r.ok()){const m=await r.json();const code=m.text.match(/\b\d{6}\b/);return code?.[0]||m.text;}
   await page.waitForTimeout(200);
  }throw Error('mock inbox timeout');
 };
 const login=async(email,password)=>{await page.goto(shop);await page.locator('input[name=Email]').fill(email);await page.locator('input[name=Current]').fill(password);await page.getByRole('button',{name:'登录',exact:true}).click();};
 const logout=async()=>{await page.getByRole('button',{name:'退出登录',exact:true}).click();await page.getByRole('heading',{name:'登录账号'}).waitFor();};
 try{
  await login('qa-admin@example.test','qa-local-admin-password');
  await page.getByRole('link',{name:'邮件设置',exact:true}).click();
  await page.getByRole('heading',{name:'邮件设置',exact:true}).waitFor();
  await page.getByPlaceholder('noreply@your-domain.com').fill('sender@example.test');
  await page.getByPlaceholder('re_...').fill('re_browser_qa_fake');
  await page.getByRole('switch',{name:'启用邮件服务'}).click();
  await page.getByRole('switch',{name:'登录安全提醒'}).click();
  await page.getByRole('button',{name:'保存配置'}).click();
  await page.getByText('已配置',{exact:true}).waitFor();
  await page.getByPlaceholder('name@example.com').fill('qa-inbox@example.test');
  await page.getByRole('button',{name:'发送测试邮件'}).click();
  await getCode('qa-inbox@example.test','TokenShop 邮件发送测试');
  await page.getByText('Resend 已受理',{exact:true}).first().waitFor();
  assert.equal(await page.locator('input[type=password]').inputValue(),'');
  console.log('PASS Chrome admin save masked Resend config, send test and accepted log');
  await logout();
  await page.getByRole('button',{name:'注册普通会员'}).click();
  const member='qa-member@example.test',pw='qa-member-password-long';
  await page.locator('input[name=Email]').fill(member);
  await page.getByRole('button',{name:'获取验证码'}).click();
  const registerCode=await getCode(member,'TokenShop 注册验证码');
  await page.locator('input[name=Code]').fill(registerCode);
  await page.locator('input[name=Password]').fill(pw);
  await page.getByRole('button',{name:'注册',exact:true}).click();
  await page.getByRole('heading',{name:'登录账号'}).waitFor();
  await page.locator('input[name=Email]').fill(member);
  await page.locator('input[name=Current]').fill(pw);
  await page.getByRole('button',{name:'登录',exact:true}).click();
  await page.getByText('TokenShop · 会员中心').waitFor();
  await getCode(member,'TokenShop 登录安全提醒');
  await page.getByRole('button',{name:'我的账号'}).click();
  await page.getByRole('menuitem',{name:'邮箱已验证'}).waitFor();
  await page.keyboard.press('Escape');
  console.log('PASS Chrome registration code, verified member login, security notice');
  await logout();
  await page.getByRole('button',{name:'忘记密码？'}).click();
  await page.locator('input[name=Email]').fill(member);
  await page.getByRole('button',{name:'获取验证码'}).click();
  const resetCode=await getCode(member,'TokenShop 密码重置验证码');
  await page.locator('input[name=Code]').fill(resetCode);
  await page.locator('input[name=Password]').fill('qa-member-new-password');
  await page.getByRole('button',{name:'重置密码'}).click();
  await page.getByRole('heading',{name:'登录账号'}).waitFor();
  await page.locator('input[name=Email]').fill(member);
  await page.locator('input[name=Current]').fill('qa-member-new-password');
  await page.getByRole('button',{name:'登录',exact:true}).click();
  await page.getByText('TokenShop · 会员中心').waitFor();
  assert.deepEqual(errors,[]);
  console.log('PASS Chrome reset, login with new password; no frontend exceptions');
 }finally{await ctx.request.post(shop+'/__mail_qa_done').catch(()=>{});await browser.close();}
})().catch(err=>{console.error(err.message);process.exit(1)});
