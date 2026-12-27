// Isolated UI regression: route every API request to synthetic member records.
const {chromium}=require(process.env.PLAYWRIGHT_CORE||'playwright-core');
const assert=require('node:assert/strict');
const base=process.env.QA_SHOP_ORIGIN||'http://127.0.0.1:5197';
if(!/^http:\/\/(127\.0\.0\.1|localhost):\d+$/.test(base)) throw Error('Use a local QA server');
(async()=>{
 const browser=await chromium.launch({executablePath:process.env.CHROME_PATH,headless:true,args:['--no-sandbox','--no-proxy-server']});
 try{
 for(const width of [390,1440]){
  const ctx=await browser.newContext({viewport:{width,height:844},isMobile:width<500,hasTouch:width<500});
  const page=await ctx.newPage();
  let settings={Concurrency:10,Priority:1,Remark:'QA',AutoPauseOnExpiry:true,ExpiresAt:''},account={ID:42,Name:'qa-member',Provider:'openai',Models:'gpt-test',Ratio:1,Applied:0,Enabled:false,Channel:0,Stage:'ready',ResourceStatus:'paused',AccountBound:true,GroupReady:false,IdentityReady:false,KeyReady:false,Phase:'idle',Issue:'',Health:'待检查',Approved:false,Active:false,Listed:false};
  let updates=0,sales=0,created=0,createdAccount;
  await page.route('**/api/**',async route=>{
   const path=new URL(route.request().url()).pathname.replace('/api/','');
   let body=route.request().postDataJSON();
   if(path==='me') return route.fulfill({json:{ID:7,Email:'qa@example.test',RoleID:1,Enabled:true,Permissions:[],EmailVerified:true,IdentityLabel:'qa'}});
   if(path==='supplier')return route.fulfill({json:[{ID:7,Name:'QA',Status:'approved'}]});
   if(path==='center')return route.fulfill({json:{Today:'0',Yesterday:'0',Pending:'0',Settled:'0',Total:'0',Accounts:[{ID:42,Name:'qa-member',Provider:'openai',Status:'paused',Stage:'ready',GroupID:0,ChannelID:0,Created:'2026-01-01T00:00:00Z'}],Enabled:true,Providers:{openai:true}}});
   if(path==='sale-connections')return route.fulfill({json:{sub2api:{Status:'已连接',Ms:1},newapi:{Status:'已连接',Ms:1}}});
   if(path==='sales' && !body)return route.fulfill({json:{Defaults:[],Accounts:createdAccount?[account,createdAccount]:[account],Configured:true,AutoAdmit:true}});
   if(path==='center/manual'){
    assert.equal(body.Name,'new-qa');assert.equal(body.Provider,'openai');assert.equal(body.Credentials.api_key,'synthetic-test-key');
    assert.deepEqual(body.Sale,{Enabled:true,Models:'gpt-test',Ratio:1});
    created++;createdAccount={...account,ID:43,Name:'new-qa',Enabled:true,Phase:'queued'};
    return route.fulfill({json:{id:8003,resource_id:43,status:'paused'}});
   }
   if(path==='center/account-settings'){assert.equal(body.ID,42);return route.fulfill({json:settings})}
   if(path==='center/update-settings'){assert.equal(body.ID,42);assert.equal(body.Settings.Concurrency,6);settings={...settings,...body.Settings};updates++;return route.fulfill({json:settings})}
   if(path==='sales'){assert.equal(body.ID,42);assert.equal(body.Enabled,true);assert.equal(body.Models,'gpt-test');assert.equal(body.Ratio,1);sales++;account={...account,Enabled:true,Phase:'queued'};return route.fulfill({status:204})}
   return route.fulfill({status:404,body:'unexpected mock endpoint'});
  });
  await page.goto(base);
  await page.getByRole('button',{name:'添加托售账号'}).waitFor({timeout:15000});
  await page.getByRole('button',{name:'添加托售账号'}).click();
  await page.getByRole('dialog',{name:'添加托售账号 · 双内核配置'}).waitFor();
  assert(await page.getByText('New API 内核 · 托售配置',{exact:true}).isVisible());
  const add=page.getByRole('dialog',{name:'添加托售账号 · 双内核配置'});
  await add.locator('input[name=name]').fill('new-qa');
  await add.getByRole('button',{name:/OpenAI API Key/}).click();
  await add.locator('input[name=api_key]').fill('synthetic-test-key');
  await add.getByLabel('托售模型').fill('gpt-test');
  await add.getByRole('button',{name:'添加账号',exact:true}).click();
  await add.getByText('已提交到 Sub2API').waitFor();
  assert.equal(created,1);
  await add.getByRole('button',{name:'关闭',exact:true}).last().click();
  await page.getByRole('button',{name:'配置 Sub2API'}).first().click();
  const modal=page.getByRole('dialog',{name:'托售配置 · qa-member'});
  await modal.getByRole('button',{name:'保存 Sub2API 配置'}).waitFor();
  await modal.getByLabel('并发数').fill('6');
  await modal.getByRole('button',{name:'保存 Sub2API 配置'}).click();
  await modal.getByText('Sub2API 配置已同步').waitFor();
  assert.equal(updates,1);
  await modal.getByRole('switch',{name:'开启托售'}).click();
  await modal.getByRole('button',{name:'保存并同步 New API'}).click();
  await modal.getByText('当前只读').first().waitFor();
  assert.equal(sales,1);
  const bounds=await modal.boundingBox();assert(bounds.width<=width&&bounds.x>=0,'dialog overflows viewport');
  console.log('PASS '+width+'px: unified add submission, account settings, sale settings and queued state');
  await ctx.close();
 }
 }finally{await browser.close()}
})().catch(e=>{console.error(e);process.exit(1)})
