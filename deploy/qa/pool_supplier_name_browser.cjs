// Frontend-only regression test with disposable loopback build and mocked API.
const {chromium}=require(process.env.PLAYWRIGHT_CORE||'playwright-core');
const assert=require('node:assert/strict');
const shop=new URL(process.env.QA_SHOP_ORIGIN);
assert(['127.0.0.1','localhost'].includes(shop.hostname));
(async()=>{
 const browser=await chromium.launch({executablePath:process.env.CHROME_PATH,headless:true,args:['--no-proxy-server']});
 try {
  const base={Account:1,Group:1,Provider:'openai',Health:'正常',Status:1,Approved:true,Active:true,Enabled:true,Eligible:true,Busy:false,Models:['gpt-test'],Checked:null};
  const rows=[
   {...base,ID:1,Name:'Claude-01',Provider:'anthropic',Owner:13,OwnerName:'算力供应商 A',OwnerUsername:'native-member',Channel:3},
   {...base,ID:2,Name:'gpt',Owner:9,OwnerName:'hf2333',OwnerUsername:'hf2333',Channel:2},
   {...base,ID:3,Name:'gpt-old',Owner:7,OwnerName:'',OwnerUsername:'',Channel:1}
  ];
  const context=await browser.newContext({viewport:{width:1440,height:900}});
  await context.route(shop.origin+'/api/**',async route=>{
   const path=new URL(route.request().url()).pathname;
   const data=path==='/api/me'?{ID:1,Email:'qa@example.test',Permissions:['pool.manage'],RoleID:2,Role:'管理员',Enabled:true,EmailVerified:true}:path==='/api/pool'?rows:{};
   await route.fulfill({status:200,contentType:'application/json',body:JSON.stringify(data)});
  });
  const page=await context.newPage();page.setDefaultTimeout(10000);
  await page.goto(shop.origin+'/#/pool');
  await page.getByText('Claude · 供应商 算力供应商 A',{exact:true}).waitFor();
  await page.getByText('OpenAI · 供应商 hf2333',{exact:true}).waitFor();
  await page.getByText('OpenAI · 供应商 未设置名称',{exact:true}).waitFor();
  assert.equal(await page.getByText(/供应商 #\d+/).count(),0);
  const search=page.getByRole('searchbox',{name:'搜索资源'});
  await search.fill('native-member');
  assert.equal(await page.getByRole('row').count(),2);
  await search.fill('算力供应商 A');
  assert.equal(await page.getByRole('row').count(),2);
  await search.fill('');
  await page.setViewportSize({width:390,height:844});
  await page.getByText('Claude · 供应商 算力供应商 A',{exact:true}).waitFor();
  assert.equal(await page.getByText(/供应商 #\d+/).count(),0);
  console.log('PASS: alias, username, unlabeled fallback, name search, desktop/mobile, no supplier IDs');
 }finally{await browser.close()}
})().catch(e=>{console.error(e);process.exit(1)});
