// Isolated UI regression: route every API request to synthetic member records.
const {chromium}=require(process.env.PLAYWRIGHT_CORE||'playwright-core');
const assert=require('node:assert/strict');
const base=process.env.QA_SHOP_ORIGIN||'http://127.0.0.1:5197';
if(!/^http:\/\/(127\.0\.0\.1|localhost):\d+$/.test(base)) throw Error('Use a local QA server');
(async()=>{
 const browser=await chromium.launch({executablePath:process.env.CHROME_PATH,headless:true,args:['--no-sandbox','--no-proxy-server']});
 try{
 for(const width of [320,390,1440]){
  const ctx=await browser.newContext({viewport:{width,height:844},isMobile:width<500,hasTouch:width<500});
  const page=await ctx.newPage();
  let settings={Concurrency:10,Priority:1,Remark:'QA',AutoPauseOnExpiry:true,ExpiresAt:''},account={ID:42,Name:'qa-member',Provider:'openai',Models:'gpt-test',Ratio:1,Applied:0,Enabled:false,Channel:0,Stage:'ready',ResourceStatus:'paused',AccountBound:true,GroupReady:false,IdentityReady:false,KeyReady:false,Phase:'idle',Issue:'',Health:'待检查',Approved:false,Active:false,Listed:false};
  let updates=0,sales=0,created=0,createdAccount,rules=0,computeUpdates=0;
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
   if(path==='sales' && body.ID===0){assert.equal(body.Provider,'openai');assert.equal(body.Models,'gpt-rule');assert.equal(body.Enabled,true);rules++;return route.fulfill({status:204})}
   if(path==='center/enable'){assert.equal(body.ID,42);computeUpdates++;return route.fulfill({status:204})}
   if(path==='sales'){assert.equal(body.ID,42);assert.equal(body.Enabled,true);assert.equal(body.Models,'gpt-test');assert.equal(body.Ratio,1);sales++;account={...account,Enabled:true,Phase:'queued'};return route.fulfill({status:204})}
   return route.fulfill({status:404,body:'unexpected mock endpoint'});
  });
  await page.goto(base);
  const nav=page.getByRole('tablist',{name:'会员中心导航'});
  await nav.waitFor({timeout:15000});
  const tabs=nav.getByRole('tab');
  assert.equal(await tabs.count(),4);
  assert.equal(await tabs.first().getAttribute('aria-selected'),'true');
  await page.getByText('今日收益',{exact:true}).waitFor();
  await page.getByText('Sub2API 内核连接',{exact:true}).waitFor();
  assert.equal(await page.getByRole('button',{name:'添加托售账号'}).count(),0);
  assert.equal(await page.getByRole('table').count(),0);
  const layout=await nav.evaluate(el=>{const rail=el.getBoundingClientRect();const active=el.querySelector('[aria-selected="true"]').getBoundingClientRect();return {width:el.clientWidth,scroll:el.scrollWidth,body:document.documentElement.scrollWidth,viewport:innerWidth,contained:active.top>=rail.top&&active.bottom<=rail.bottom}});
  assert(layout.scroll<=layout.width+1&&layout.body<=layout.viewport+1&&layout.contained,JSON.stringify(layout));
  if(process.env.QA_SCREENSHOT)await page.screenshot({path:process.env.QA_SCREENSHOT+'-'+width+'-overview.png'});
  await nav.getByRole('tab',{name:'自动托售'}).click();
  await page.getByRole('button',{name:'保存平台规则'}).waitFor();
  assert.equal(await page.getByText('今日收益',{exact:true}).count(),0);
  assert.equal(await page.getByRole('button',{name:'添加托售账号'}).count(),0);
  await page.getByRole('switch',{name:'新增账号自动托售'}).click();
  await page.getByLabel('托售模型').fill('gpt-rule');
  await page.getByRole('button',{name:'保存平台规则'}).click();
  await page.getByText('已保存',{exact:true}).waitFor();
  assert.equal(rules,1);
  await nav.getByRole('tab',{name:'算力账号'}).click();
  await page.getByRole('table').waitFor();
  assert.equal(await page.getByRole('button',{name:'保存平台规则'}).count(),0);
  await page.getByRole('switch',{name:'qa-member'}).click();
  await page.waitForFunction(()=>!document.querySelector('[aria-label="qa-member"]')?.disabled);
  assert.equal(computeUpdates,1);
  await nav.getByRole('tab',{name:'托售账号'}).click();
  await page.getByRole('button',{name:'添加托售账号'}).waitFor({timeout:15000});
  assert.equal(await page.getByRole('table').count(),0);
  assert.equal(await page.getByText('今日收益',{exact:true}).count(),0);
  if(process.env.QA_SCREENSHOT)await page.screenshot({path:process.env.QA_SCREENSHOT+'-'+width+'-sales.png'});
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
