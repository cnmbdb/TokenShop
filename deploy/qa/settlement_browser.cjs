// Run only against a disposable loopback frontend. API responses are test fixtures.
const {chromium}=require(process.env.PLAYWRIGHT_CORE||'playwright-core');
const assert=require('node:assert/strict');
const shop=new URL(process.env.QA_SHOP_ORIGIN);
assert(['127.0.0.1','localhost'].includes(shop.hostname));
(async()=>{
 const browser=await chromium.launch({executablePath:process.env.CHROME_PATH,headless:true,args:['--no-proxy-server']});
 try {
  const supplier={ID:2,Name:'Alpha 供应商',Username:'alice',Status:'approved',Enabled:true,Archived:false,Resources:1,ActiveResources:1,Entries:2,PeriodEntries:2,Today:'10.000000',Period:'10.000000',Pending:'10.000000',Settled:'0.000000',Total:'10.000000',FeeRate:'10.0000',Gross:'12.000000',Fee:'2.000000',PeriodGross:'12.000000',PeriodFee:'2.000000',SyncErrors:0,SyncPending:0,Review:0};
  const resource={ID:10,Owner:2,Channel:9,Name:'GPT QA',Supplier:supplier.Name,Username:supplier.Username,Provider:'openai'};
  const totals={Suppliers:2,Resources:2,ActiveResources:1,Entries:4,PeriodEntries:3,Today:'13.200000',Period:'13.200000',Pending:'10.000000',Settled:'5.200000',Total:'15.200000',Gross:'12.000000',Fee:'2.000000',PeriodGross:'12.000000',PeriodFee:'2.000000',Unconfigured:0,SyncErrors:0,SyncPending:0,Review:0};
  let deny=false;let observedOwner=false;let savedRate=false;
  const context=await browser.newContext({viewport:{width:1440,height:900}});
  await context.route(shop.origin+'/api/**',async route=>{
   const u=new URL(route.request().url());let data={};
   switch(u.pathname){
    case '/api/me':data={ID:1,Email:'qa@example.test',Permissions:['pool.manage','settlement.read','settlement.manage','verify.read','roles.manage','mail.manage','users.read','suppliers.review','audit.read','integrations.manage','extensions.manage'],RoleID:2,Role:'超级管理员',Enabled:true,EmailVerified:true};break;
    case '/api/settlement':data={Totals:totals,Suppliers:[supplier,{...supplier,ID:3,Name:'归档供应商',Username:'old',Enabled:false,Archived:true,ActiveResources:0,Total:'5.200000'}],Page:1,PageSize:30,CanManage:true,SyncConfigured:true};break;
    case '/api/settlement/fee':{const b=route.request().postDataJSON();assert.equal(b.Owner,2);assert.equal(b.Rate,'15.5');supplier.FeeRate='15.5000';savedRate=true;await route.fulfill({status:204});return}
    case '/api/settlement/resources':observedOwner=u.searchParams.get('owner')==='2';data={Items:[resource],Total:1,Page:1,PageSize:30};break;
    case '/api/settlement/ledger':data={Items:[{Event:'qa-ledger-1',Supplier:supplier.Name,Username:'alice',Resource:resource.Name,Provider:'openai',Amount:'10.000001',Status:'pending',Time:new Date().toISOString()}],Total:1,Sum:'10.000001',Page:1,PageSize:30};break;
    case '/api/settlement/usage':
      if(deny){await route.fulfill({status:502,contentType:'application/json',body:JSON.stringify({error:'后台 New API 管理令牌缺少日志读取权限（log:read）'})});return}
      assert.equal(u.searchParams.get('resource'),'10');
      data={Resource:resource,Items:[{id:1,created_at:Math.floor(Date.now()/1000),type:2,model_name:'gpt-test',quota:500000,prompt_tokens:500,completion_tokens:100,use_time:2,channel:9,request_id:'qa-order',Gross:'1.000000',Fee:'0.100000',Net:'0.900000',Rate:'10.0000'}],Total:1,Page:1,PageSize:30,Quota:500000,QuotaPerUnit:500000};break;
    case '/api/pool':data=[];break;
   }
   await route.fulfill({status:200,contentType:'application/json',body:JSON.stringify(data)});
  });
  const p=await context.newPage();p.setDefaultTimeout(10000);
  const errors=[];p.on('pageerror',e=>errors.push(e.message));
  await p.goto(shop.origin+'/#/settlement');await p.getByRole('heading',{name:'托售结算',exact:true}).waitFor();
  const nav=p.getByRole('navigation',{name:'主导航'});
  for(const n of ['工作台','来源核对','角色权限','邮件设置','组件库'])assert.equal(await nav.getByRole('link',{name:n,exact:true}).count(),0);
  await nav.getByRole('link',{name:'托售结算',exact:true}).waitFor();
  const row=p.getByRole('row').filter({hasText:'Alpha 供应商'});
  await row.getByRole('button',{name:'设置费率'}).click();
  const panel=p.getByRole('dialog');
  await panel.getByLabel('平台手续费 (%)').fill('15.5');
  await panel.getByRole('button',{name:'保存手续费比例'}).click();
  await panel.waitFor({state:'hidden'});assert(savedRate);
  await row.getByText('15.5%',{exact:true}).waitFor();
  await row.getByRole('button',{name:'查看订单'}).click();
  await p.getByRole('button',{name:/GPT QA · Alpha/}).click();
  await p.getByText('qa-order',{exact:true}).waitFor();await p.getByText('$0.90',{exact:true}).waitFor();assert(observedOwner);
  await p.getByRole('tab',{name:'收益流水'}).click();await p.getByText('qa-ledger-1',{exact:true}).waitFor();
  await p.getByRole('tab',{name:'供应商收益'}).click();
  await p.getByRole('row').filter({hasText:'Alpha 供应商'}).waitFor();
  await p.screenshot({path:'/tmp/ts-settlement-desktop.png'});
  await p.setViewportSize({width:390,height:844});
  await p.getByText('Alpha 供应商',{exact:true}).first().waitFor();
  assert(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+2));
  await p.screenshot({path:'/tmp/ts-settlement-mobile.png'});
  assert.deepEqual(errors,[]);
  console.log('PASS admin navigation hidden, settlement desktop/mobile, supplier drilldown, native usage and ledger list');
 }finally{await browser.close()}
})().catch(e=>{console.error(e);process.exit(1)});
