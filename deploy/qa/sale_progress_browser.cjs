// UI regression: use the existing member entry point with fixture API responses.
// No real account authorization, upstream credentials, or production requests.
const assert = require("node:assert/strict");
const {chromium}=require(process.env.PLAYWRIGHT_CORE || "playwright-core");
const base=process.env.QA_SHOP_ORIGIN||"http://127.0.0.1:5173";
const fixture={
 ID:7,Name:"示例托售账号",Provider:"openai",Stage:"identity",ResourceStatus:"checking",
 AccountBound:true,GroupReady:true,IdentityReady:false,KeyReady:false,Channel:0,Enabled:true,
 Models:"gpt-4o",Phase:"provisioning",Issue:"",Health:"待检查",Ratio:1.25,Applied:0,Approved:false,Active:false,Listed:false
};
(async()=>{
 const browser=await chromium.launch({executablePath:process.env.CHROME_PATH,args:["--no-sandbox","--disable-dev-shm-usage"]});
 try {
  for (const width of [1280,390]) {
   const page=await browser.newPage({viewport:{width,height:900}});
   const errors=[];page.on('pageerror',e=>errors.push(e.message));
   let listing={...fixture};
   await page.route('**/api/**',async route=>{
    const path=new URL(route.request().url()).pathname.slice(5);
    if(path==="center/start"){
     listing={...fixture,ID:9,Name:"新授权 QA",Stage:"authorization",ResourceStatus:"pending",AccountBound:false,GroupReady:false,Enabled:false,Phase:"idle"};
     return route.fulfill({json:{url:"https://auth.example.test/authorize?state=qa-state&redirect_uri=http%3A%2F%2Flocalhost%3A1455%2Fauth%2Fcallback",resource_id:9}});
    }
    if(path==="center/finish"){
     listing={...listing,Stage:"exchange",ResourceStatus:"checking"};
     await new Promise(r=>setTimeout(r,1200));
     listing={...listing,Stage:"ready",ResourceStatus:"paused",AccountBound:true};
     return route.fulfill({status:204,body:""});
    }
    const replies={
     me:{ID:2,Email:"qa@example.test",RoleID:1,Role:"会员",Enabled:true,Permissions:[],EmailVerified:true},
     supplier:[{ID:2,Name:"QA 供应商",Status:"approved",Revision:1}],
     center:{Today:"0",Yesterday:"0",Pending:"0",Settled:"0",Total:"0",Enabled:true,Providers:{openai:true},Accounts:[{ID:7,Name:listing.Name,Provider:"openai",Stage:listing.Stage,Status:listing.ResourceStatus,GroupID:1,ChannelID:listing.Channel,Created:new Date().toISOString()}]},
     sales:{Defaults:[],Accounts:[listing],Configured:true},
     "sale-connections":{sub2api:{Status:"已连接",Ms:12},newapi:{Status:"已连接",Ms:20}},
    };
    if(path in replies)return route.fulfill({json:replies[path]});
    return route.fulfill({json:{}});
   });
   await page.goto(base);
   await page.getByRole("tab",{name:"托售账号"}).click();
   const cards=page.locator('[aria-label="托售内核配置进度"]').first();
   await cards.getByText("Sub2API 内核",{exact:true}).waitFor();
   assert.equal(await cards.getByRole("progressbar").count(),2);
   assert.equal(await cards.getByRole("progressbar").first().getAttribute("aria-valuenow"),"2");
   assert.equal(await cards.getByRole("progressbar").nth(1).getAttribute("aria-valuenow"),"0");
   await cards.getByRole("button",{name:"配置托售"}).click();
   const pending=page.getByRole("dialog");
   await pending.getByText("当前只读",{exact:true}).waitFor();
   await page.keyboard.press("Escape");
   listing={...listing,Stage:"channel",IdentityReady:true,KeyReady:true};
   await page.waitForFunction(()=>document.querySelector('[aria-label="Sub2API 内核配置完成步骤"]')?.getAttribute("aria-valuenow")==="4",{},{timeout:8000});
   assert.equal(await cards.getByRole("progressbar").nth(1).getAttribute("aria-valuenow"),"0");
   if(width===1280 && process.env.QA_SCREENSHOT){await page.waitForTimeout(400);await cards.screenshot({path:process.env.QA_SCREENSHOT});}
   listing={...listing,Stage:"ready",ResourceStatus:"active",Channel:88,Phase:"synced",Applied:1.25,Active:true,Approved:true,Health:"正常",Listed:true};
   await page.waitForFunction(()=>document.querySelector('[aria-label="New API 内核配置完成步骤"]')?.getAttribute("aria-valuenow")==="4",{},{timeout:8000});
   await cards.getByText("已上架",{exact:true}).waitFor();
   await cards.getByRole("button",{name:"配置托售"}).click();
   const modal=page.getByRole("dialog");
   await modal.getByLabel("托售模型").waitFor();
   assert.equal(await modal.locator('input[placeholder="多个模型用英文逗号分隔"]').getAttribute('readonly'),"");
   await page.keyboard.press("Escape");
   const layout=await cards.evaluate(el=>({width:el.clientWidth,scroll:el.scrollWidth,cards:[...el.children].map(c=>({left:c.getBoundingClientRect().left,top:c.getBoundingClientRect().top}))}));
   assert.ok(layout.scroll<=layout.width+1,JSON.stringify(layout));
   if(width===390)assert.ok(layout.cards[1].top>layout.cards[0].top,"mobile cards must stack");
   else assert.equal(layout.cards[0].top,layout.cards[1].top,"desktop cards must sit side by side");
   await page.getByRole("tab",{name:"算力账号"}).click();
   await page.locator("#supplier-resource-7").waitFor();
   await page.getByRole("tab",{name:"托售账号"}).click();
   if(width===1280){
    await page.getByRole("button",{name:"添加托售账号"}).click();
    const dialog=page.getByRole("dialog");
    await dialog.getByPlaceholder("请输入账号名称").fill("新授权 QA");
    await dialog.getByRole("radio",{name:"仅绑定 Sub2API"}).check();
    await dialog.getByRole("button",{name:"下一步"}).click();
    await dialog.getByRole("button",{name:"生成授权链接"}).click();
    await dialog.getByText("在新标签页打开授权链接").waitFor();
    await dialog.getByPlaceholder("粘贴完整回调 URL，或直接输入 Code").fill("mock-code");
    await dialog.getByRole("button",{name:"完成授权"}).click();
    await dialog.getByText("Sub2API 内核",{exact:true}).waitFor();
    await dialog.getByText("已提交到 Sub2API",{exact:true}).waitFor();
    await dialog.getByText("未开启托售",{exact:true}).waitFor();
    assert.equal(await dialog.getByRole("progressbar").first().getAttribute("aria-valuenow"),"1");
    await dialog.getByRole("button",{name:"关闭",exact:true}).last().click();
   }
   assert.deepEqual(errors,[]);
   console.log("passed",width);
   await page.close();
  }
 } finally {await browser.close();}
})().catch(e=>{console.error(e);process.exit(1);});
