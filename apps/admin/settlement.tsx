import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { CalendarDays, ChevronLeft, ChevronRight, CircleDollarSign, ListOrdered, RefreshCw, Server, Users, Wallet } from "lucide-react";
import { api } from "./identity";
import { names } from "./supplier-center";
import { Badge, Button, Panel, Card, CardHeader, CardTitle, CardDescription, CardContent, Empty, Input, LoadingRows, Notice, PageTitle, SearchField, SelectField, Table, TableBody, TableCell, TableHead, TableHeader, TableRow, Tabs, TabsList, TabsTrigger } from "./components/ui";

type Totals={Suppliers:number;Resources:number;ActiveResources:number;Entries:number;PeriodEntries:number;Today:string;Period:string;Pending:string;Settled:string;Total:string;Gross:string;Fee:string;PeriodGross:string;PeriodFee:string;Unconfigured:number;SyncErrors:number;SyncPending:number;Review:number};
type Supplier={ID:number;Name:string;Username:string;Status:string;Enabled:boolean;Archived:boolean;Resources:number;ActiveResources:number;Entries:number;PeriodEntries:number;Today:string;Period:string;Pending:string;Settled:string;Total:string;FeeRate:string|null;Gross:string;Fee:string;PeriodGross:string;PeriodFee:string;SyncErrors:number;SyncPending:number;Review:number};
type Overview={Totals:Totals;Suppliers:Supplier[];Page:number;PageSize:number;AsOf:string;SyncConfigured:boolean;CanManage:boolean};
type Entry={Event:string;Supplier:string;Username:string;Resource:string;Provider:string;Amount:string;Status:string;Owner:number;ResourceID:number;Time:string;Gross:string|null;Fee:string|null;Rate:string|null};
type Ledger={Items:Entry[];Total:number;Sum:string;Page:number;PageSize:number};
type Resource={ID:number;Owner:number;Channel:number;Name:string;Provider:string;Supplier:string;Username:string};
type Resources={Items:Resource[];Total:number;Page:number;PageSize:number};
type UsageLog={id:number;created_at:number;type:number;model_name:string;quota:number;prompt_tokens:number;completion_tokens:number;use_time:number;channel:number;request_id?:string;Gross?:string;Fee?:string;Net?:string;Rate?:string;AccountingIssue?:string};
type Usage={Resource:Resource;Items:UsageLog[];Total:number;Page:number;PageSize:number;Quota:number|null;QuotaPerUnit:number|null;Source:string};
const count=(n:number)=>n.toLocaleString("zh-CN");
const money=(v:string="0")=>{ // Keep exact ledger precision; no floating point addition.
 const negative=v.startsWith("-"),[a,b=""]=v.replace(/^-/,"").split(".");
 return (negative?"-":"")+"$"+a.replace(/\B(?=(\d{3})+(?!\d))/g,",")+"."+b.padEnd(2,"0").replace(/(\d{2,}?)0+$/,"$1");
};
const chinaDate=(d:Date)=>new Intl.DateTimeFormat("sv-SE",{timeZone:"Asia/Shanghai",year:"numeric",month:"2-digit",day:"2-digit"}).format(d);
const time=(s:string|number)=>new Date(typeof s==="number"?s*1000:s).toLocaleString("zh-CN",{timeZone:"Asia/Shanghai",hour12:false});
const today=()=>chinaDate(new Date());
const fromDefault=()=>chinaDate(new Date(Date.now()-29*86400000));
const params=(v:Record<string,string|number>)=>new URLSearchParams(Object.entries(v).map(([k,x])=>[k,String(x)])).toString();
const statusLabel:Record<string,string>={approved:"已通过",pending:"待审核",rejected:"已驳回",suspended:"已暂停"};
function Stat({label,value,sub,icon:Icon}:{label:string;value:string;sub:string;icon:typeof Wallet}){
 return <Card className="min-w-0 gap-2 py-4"><CardHeader className="flex items-center justify-between gap-1 px-4"><CardDescription>{label}</CardDescription><Icon className="size-4 shrink-0 text-muted-foreground"/></CardHeader><CardContent className="min-w-0 px-4"><div className="break-all text-xl font-bold tabular-nums sm:text-2xl">{value}</div><p className="mt-1 text-xs text-muted-foreground">{sub}</p></CardContent></Card>
}
function Pager({page,total,size,onChange}:{page:number;total:number;size:number;onChange:(n:number)=>void}){
 const pages=Math.max(1,Math.ceil(total/size));
 return <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground"><span>共 {count(total)} 条 · 第 {page}/{pages} 页</span><div className="flex gap-2"><Button size="sm" variant="outline" disabled={page<=1} onClick={()=>onChange(page-1)}><ChevronLeft/>上一页</Button><Button size="sm" variant="outline" disabled={page>=pages} onClick={()=>onChange(page+1)}>下一页<ChevronRight/></Button></div></div>
}
function SupplierStatus({s}:{s:Supplier}){
 return <Badge tone={s.Archived||!s.Enabled?"neutral":s.Status==="approved"?"success":"warning"}>{s.Archived?"已归档":!s.Enabled?"已停用":statusLabel[s.Status]??s.Status}</Badge>
}
function FeeEditor({s,onSaved}:{s:Supplier;onSaved:()=>void}){
 const [open,setOpen]=useState(false),[rate,setRate]=useState(s.FeeRate??"0");
 const save=useMutation({mutationFn:()=>api("settlement/fee",{Owner:s.ID,Rate:rate}),onSuccess:()=>{setOpen(false);onSaved()}});
 const valid=/^(?:0|[1-9][0-9]{0,2})(?:\.[0-9]{1,4})?$/.test(rate)&&Number(rate)<=100;
 return <Panel title={`${s.Name} · 手续费`} open={open} onOpenChange={v=>{setOpen(v);if(v){setRate(s.FeeRate??"0");save.reset()}}} trigger={<Button size="sm" variant="outline">设置费率</Button>}>
  <form className="grid gap-4" onSubmit={e=>{e.preventDefault();if(valid)save.mutate()}}>
   <label className="grid gap-2 text-sm">平台手续费 (%)<Input value={rate} onChange={e=>setRate(e.target.value)} inputMode="decimal" required placeholder="例如 10"/></label>
   <Notice title="计算规则">New API 实际成交额度按额度单位折算后，扣除平台手续费，剩余为供应商净收益。首次设置费率用于未入账历史订单；后续调整只影响新的消费，已入账历史不改动。</Notice>
   <div className="rounded-lg bg-muted p-3 text-sm">示例：成交 $100 → 手续费 {valid?money((Number(rate)).toFixed(4)):"—"}，供应商 {valid?money((100-Number(rate)).toFixed(4)):"—"}</div>
   {save.isError&&<Notice title="费率保存失败" error>{save.error.message}</Notice>}
   <Button disabled={!valid||save.isPending}>保存手续费比例</Button>
  </form>
 </Panel>
}
export function Settlement(){
 const [tab,setTab]=useState("suppliers"),[from,setFrom]=useState(fromDefault),[to,setTo]=useState(today),[search,setSearch]=useState(""),[owner,setOwner]=useState<Supplier|null>(null);
 const [page,setPage]=useState(1),[state,setState]=useState(""),[resourcePage,setResourcePage]=useState(1),[resource,setResource]=useState<Resource|null>(null),[useType,setUseType]=useState("consume");
 const valid=!!from&&!!to&&from<=to&&to<=today()&&(Date.parse(to)-Date.parse(from))/86400000<366;
 const query={from,to,owner:owner?.ID??0,search,page};
 const overview=useQuery({queryKey:["settlement",query],queryFn:()=>api<Overview>("settlement?"+params(query)),enabled:valid&&tab==="suppliers",retry:false});
 const ledger=useQuery({queryKey:["settlement-ledger",query,state],queryFn:()=>api<Ledger>("settlement/ledger?"+params({...query,state})),enabled:valid&&tab==="ledger",retry:false});
 const resources=useQuery({queryKey:["settlement-resources",owner?.ID,search,resourcePage],queryFn:()=>api<Resources>("settlement/resources?"+params({from,to,owner:owner?.ID??0,search,page:resourcePage})),enabled:valid&&tab==="usage",retry:false});
 const usage=useQuery({queryKey:["settlement-usage",from,to,owner?.ID,resource?.ID,useType,page],queryFn:()=>api<Usage>("settlement/usage?"+params({from,to,owner:owner?.ID??0,resource:resource!.ID,state:useType,page})),enabled:valid&&tab==="usage"&&!!resource,retry:false});
 const reset=()=>{setPage(1);setResourcePage(1);setResource(null)};
 const switchTab=(t:string)=>{setTab(t);setSearch("");reset()};
 const drill=(s:Supplier,t:string)=>{setOwner(s);switchTab(t)};
 const refresh=()=>{if(tab==="suppliers")overview.refetch();if(tab==="ledger")ledger.refetch();if(tab==="usage"){resources.refetch();if(resource)usage.refetch()}};
 const loading=tab==="suppliers"?overview.isFetching:tab==="ledger"?ledger.isFetching:resources.isFetching||usage.isFetching;
 const o=overview.data;
 return <>
  <PageTitle title="托售结算" description="集中管理所有供应商的托售消费订单、已记账收益与结算余额 · USD / 上海时间" action={<Button onClick={refresh} disabled={!valid||loading}><RefreshCw/>刷新</Button>}/>
  <Notice title="结算口径说明">New API 实际成交金额 − 平台手续费 = 供应商净收益。系统按原生计费日志去重入账，退款冲减；待结算余额仅为账本余额，不是 Sub2API 内部额度或已到账资金。无费率或未同步的记录不会计入利润。</Notice>
  <Tabs value={tab} onValueChange={switchTab}><TabsList className="h-auto max-w-full flex-wrap"><TabsTrigger value="suppliers">供应商收益</TabsTrigger><TabsTrigger value="usage">托售订单</TabsTrigger><TabsTrigger value="ledger">收益流水</TabsTrigger></TabsList></Tabs>
  <Card className="min-w-0 gap-3 p-4">
   <div className="flex flex-wrap items-end gap-3">
    <label className="grid min-w-0 flex-1 gap-1 text-xs sm:flex-none"><span>起始日期</span><Input type="date" aria-label="起始日期" value={from} max={to||today()} onChange={e=>{setFrom(e.target.value);setPage(1)}}/></label>
    <label className="grid min-w-0 flex-1 gap-1 text-xs sm:flex-none"><span>结束日期</span><Input type="date" aria-label="结束日期" value={to} min={from} max={today()} onChange={e=>{setTo(e.target.value);setPage(1)}}/></label>
    <div className="flex w-full flex-wrap gap-2 sm:w-auto"><Button size="sm" variant="outline" onClick={()=>{setFrom(today());setTo(today());setPage(1)}}><CalendarDays/>今日</Button><Button size="sm" variant="outline" onClick={()=>{setFrom(chinaDate(new Date(Date.now()-6*86400000)));setTo(today());setPage(1)}}>近7天</Button><Button size="sm" variant="outline" onClick={()=>{setFrom(fromDefault());setTo(today());setPage(1)}}>近30天</Button></div>
   </div>
   <div className="flex flex-wrap items-center gap-2"><SearchField aria-label="搜索供应商或账号" placeholder={tab==="ledger"?"搜索供应商、账号或流水号":"搜索供应商或账号"} value={search} onChange={e=>{setSearch(e.target.value);reset()}} onClear={()=>{setSearch("");reset()}}/>{owner&&<Button variant="outline" size="sm" onClick={()=>{setOwner(null);reset()}}>供应商：{owner.Name} · 清除</Button>}
   {tab==="ledger"&&<SelectField label="结算状态" value={state||"all"} onValueChange={v=>{setState(v==="all"?"":v);setPage(1)}} items={[{value:"all",label:"全部状态"},{value:"pending",label:"待结算"},{value:"settled",label:"已结算"}]}/>}</div>
   {!valid&&<Notice title="请选择有效日期" error>日期范围不超过 366 天，且不能超过今天。</Notice>}
  </Card>
  {valid&&tab==="suppliers"&&(overview.isError?<Notice title="无法读取供应商账本" error retry={()=>overview.refetch()}/>:!o?<LoadingRows label="正在读取供应商结算…"/>:<>
   {!o.SyncConfigured&&<Notice title="订单自动入账尚未配置" error>需要确认 New API 使用 SQL 日志数据库并配置日志读取权限。暂不自动入账，避免错误记账。</Notice>}
   {(o.Totals.Unconfigured>0||o.Totals.SyncErrors>0||o.Totals.SyncPending>0||o.Totals.Review>0)&&<Notice title="对账状态">未设费率 {o.Totals.Unconfigured} 位 · 待同步渠道 {o.Totals.SyncPending} 个 · 同步异常 {o.Totals.SyncErrors} 个 · 待核对退款 {o.Totals.Review} 笔</Notice>}
   <div className="grid grid-cols-2 gap-3 xl:grid-cols-3">
    <Stat label="期间成交额" value={money(o.Totals.PeriodGross)} sub="按 New API 额度折算，含退款冲减" icon={CircleDollarSign}/>
    <Stat label="期间平台手续费" value={money(o.Totals.PeriodFee)} sub="已入账手续费，含退款冲减" icon={Wallet}/>
    <Stat label="供应商" value={count(o.Totals.Suppliers)} sub={`${o.Totals.ActiveResources}/${o.Totals.Resources} 资源健康上架`} icon={Users}/>
    <Stat label="今日收益" value={money(o.Totals.Today)} sub="今日已记账分润" icon={CalendarDays}/>
    <Stat label="期间收益" value={money(o.Totals.Period)} sub={`${o.Totals.PeriodEntries} 笔账本分润及冲减`} icon={ListOrdered}/>
    <Stat label="待结算余额" value={money(o.Totals.Pending)} sub="累计未结算（不受日期筛选）" icon={Wallet}/>
    <Stat label="已结算收益" value={money(o.Totals.Settled)} sub="累计已结算（不受日期筛选）" icon={CircleDollarSign}/>
    <Stat label="累计净收益" value={money(o.Totals.Total)} sub="已结算 + 待结算，含退款冲减" icon={CircleDollarSign}/>
   </div>
   <Card className="min-w-0 gap-4 p-4"><div><CardTitle>供应商账户明细</CardTitle><CardDescription>包括已停用及归档供应商历史。手续费按供应商独立设置，金额保留六位小数。</CardDescription></div>
    {!o.Suppliers.length?<Empty>暂无匹配供应商</Empty>:<>
     <div className="grid gap-3 lg:hidden">{o.Suppliers.map(s=><Card key={s.ID} className="gap-3 p-3"><div className="flex items-start justify-between gap-2"><div className="min-w-0"><p className="break-all font-semibold">{s.Name}</p>{s.Username&&s.Username!==s.Name&&<p className="break-all text-xs text-muted-foreground">{s.Username}</p>}</div><SupplierStatus s={s}/></div><div className="grid grid-cols-2 gap-2 text-xs"><span>手续费率<br/><strong>{s.FeeRate==null?"未配置":`${Number(s.FeeRate)}%`}</strong></span><span>期间成交额<br/><strong>{money(s.PeriodGross)}</strong></span><span>期间手续费<br/><strong>{money(s.PeriodFee)}</strong></span><span>期间净收益<br/><strong className="break-all">{money(s.Period)}</strong></span><span>待结算<br/><strong className="break-all">{money(s.Pending)}</strong></span><span>已结算<br/><strong className="break-all">{money(s.Settled)}</strong></span><span>累计净收益<br/><strong className="break-all">{money(s.Total)}</strong></span><span>资源 {s.ActiveResources}/{s.Resources}</span><span>{s.PeriodEntries} 条期间流水</span></div><div className="flex flex-wrap gap-2">{o.CanManage&&<FeeEditor s={s} onSaved={()=>overview.refetch()}/>}<Button size="sm" variant="outline" onClick={()=>drill(s,"usage")}>查看订单</Button><Button size="sm" variant="outline" onClick={()=>drill(s,"ledger")}>收益流水</Button></div></Card>)}</div>
     <div className="hidden lg:block"><Table><TableHeader><TableRow>{["供应商","状态","健康资源","费率","期间成交额","期间手续费","期间净收益","待结算","已结算","累计净收益","操作"].map(h=><TableHead key={h}>{h}</TableHead>)}</TableRow></TableHeader><TableBody>{o.Suppliers.map(s=><TableRow key={s.ID}><TableCell><strong>{s.Name}</strong>{s.Username&&s.Username!==s.Name&&<p className="text-xs text-muted-foreground">{s.Username}</p>}</TableCell><TableCell><SupplierStatus s={s}/></TableCell><TableCell>{s.ActiveResources}/{s.Resources}</TableCell><TableCell>{s.FeeRate==null?<Badge tone="warning">未配置</Badge>:`${Number(s.FeeRate)}%`}</TableCell>{[s.PeriodGross,s.PeriodFee,s.Period,s.Pending,s.Settled,s.Total].map((m,i)=><TableCell key={i} className="tabular-nums">{money(m)}{i===2&&<p className="text-xs text-muted-foreground">{s.PeriodEntries} 笔流水</p>}</TableCell>)}<TableCell>{o.CanManage&&<FeeEditor s={s} onSaved={()=>overview.refetch()}/>}<Button size="sm" variant="ghost" onClick={()=>drill(s,"usage")}>查看订单</Button><Button size="sm" variant="ghost" onClick={()=>drill(s,"ledger")}>收益流水</Button></TableCell></TableRow>)}</TableBody></Table></div>
    </>}
    <Pager page={page} size={o.PageSize} total={o.Totals.Suppliers} onChange={setPage}/>
   </Card>
  </>)}
  {valid&&tab==="ledger"&&(ledger.isError?<Notice title="收益流水读取失败" error retry={()=>ledger.refetch()}/>:!ledger.data?<LoadingRows label="正在读取收益流水…"/>:
   <Card className="min-w-0 gap-3 p-4"><div><CardTitle>收益流水</CardTitle><CardDescription>仅已记账事件；负数表示冲减。当前筛选净额 {money(ledger.data.Sum)}</CardDescription></div>
   {!ledger.data.Items.length?<Empty description="尚无符合筛选条件的入账记录。">暂无收益流水</Empty>:<Table><TableHeader><TableRow>{["入账时间","供应商","托售账号","流水号","成交额","费率","平台手续费","供应商净收益","结算状态"].map(h=><TableHead key={h}>{h}</TableHead>)}</TableRow></TableHeader><TableBody>{ledger.data.Items.map(v=><TableRow key={v.Event}><TableCell>{time(v.Time)}</TableCell><TableCell>{v.Supplier}</TableCell><TableCell>{v.Resource}<p className="text-xs text-muted-foreground">{names[v.Provider]??v.Provider}</p></TableCell><TableCell><span className="block max-w-[170px] break-all text-xs">{v.Event}</span></TableCell><TableCell>{v.Gross==null?"—":money(v.Gross)}</TableCell><TableCell>{v.Rate==null?"—":`${Number(v.Rate)}%`}</TableCell><TableCell>{v.Fee==null?"—":money(v.Fee)}</TableCell><TableCell className="font-medium tabular-nums">{money(v.Amount)}</TableCell><TableCell><Badge tone={v.Status==="settled"?"success":"warning"}>{v.Status==="settled"?"已结算":"待结算"}</Badge></TableCell></TableRow>)}</TableBody></Table>}
   <Pager page={page} size={ledger.data.PageSize} total={ledger.data.Total} onChange={setPage}/></Card>)}
  {valid&&tab==="usage"&&<>
   <Card className="min-w-0 gap-3 p-4"><CardTitle>托售渠道</CardTitle><CardDescription>选择任意供应商的已绑定渠道，直接读取对应 New API 原生订单；不将预留派单当作消费。</CardDescription>
    {resources.isError?<Notice title="渠道列表读取失败" error retry={()=>resources.refetch()}/>:!resources.data?<LoadingRows label="正在读取渠道…"/>:!resources.data.Items.length?<Empty>暂无绑定的托售渠道</Empty>:<>
     <div className="grid gap-2 sm:grid-cols-2 xl:grid-cols-3">{resources.data.Items.map(v=><Button key={v.ID} variant={resource?.ID===v.ID?"default":"outline"} className="h-auto min-w-0 justify-start whitespace-normal py-3 text-left" onClick={()=>{setResource(v);setPage(1)}}><Server/><span className="min-w-0 break-all">{v.Name} · {v.Supplier}<span className="block text-xs opacity-80">{names[v.Provider]??v.Provider} · 渠道 #{v.Channel}</span></span></Button>)}</div><Pager page={resourcePage} size={resources.data.PageSize} total={resources.data.Total} onChange={n=>{setResourcePage(n);setResource(null);setPage(1)}}/>
    </>}
   </Card>
   {resource&&<Card className="min-w-0 gap-4 p-4"><div className="flex flex-wrap items-center justify-between gap-2"><div><CardTitle>{resource.Name} · 消费订单</CardTitle><CardDescription>{resource.Supplier} · 渠道 #{resource.Channel} · New API</CardDescription></div><SelectField label="订单类型" value={useType} onValueChange={v=>{setUseType(v);setPage(1)}} items={[{value:"consume",label:"消费记录"},{value:"refund",label:"退款记录"}]}/></div>
    {usage.isError?<Notice title="无法读取真实订单" error retry={()=>usage.refetch()}>{usage.error.message}</Notice>:!usage.data?<LoadingRows label="正在读取 New API 日志…"/>:<>
     <div className="grid grid-cols-2 gap-3"><Stat label="订单记录" value={count(usage.data.Total)} sub="选定日期和渠道" icon={ListOrdered}/><Stat label="选定期间消费额度" value={usage.data.Quota==null?"—":count(usage.data.Quota)} sub={usage.data.Quota!=null&&usage.data.QuotaPerUnit&&useType==="consume"?`按当前额度单位折合约 $${(usage.data.Quota/usage.data.QuotaPerUnit).toFixed(6)}（非利润）`:"额度单位，非实际收款或分润"} icon={CircleDollarSign}/></div>
     {!usage.data.Items.length?<Empty description="该渠道在选定时间内暂无相应原生计费记录。">暂无订单</Empty>:<Table><TableHeader><TableRow>{["时间","请求编号","模型","输入 Token","输出 Token","计费额度","手续费率","平台手续费","供应商净收益","入账状态"].map(h=><TableHead key={h}>{h}</TableHead>)}</TableRow></TableHeader><TableBody>{usage.data.Items.map(v=><TableRow key={v.id}><TableCell>{time(v.created_at)}</TableCell><TableCell><span className="block max-w-[160px] break-all text-xs">{v.request_id||`日志 ${v.id}`}</span></TableCell><TableCell>{v.model_name}</TableCell><TableCell>{count(v.prompt_tokens)}</TableCell><TableCell>{count(v.completion_tokens)}</TableCell><TableCell>{count(v.quota)}{usage.data.QuotaPerUnit&&<p className="text-xs text-muted-foreground">≈ ${(v.quota/usage.data.QuotaPerUnit).toFixed(6)} USD</p>}</TableCell><TableCell>{v.Rate==null?"—":`${Number(v.Rate)}%`}</TableCell><TableCell>{v.Fee==null?"—":money(v.Fee)}</TableCell><TableCell>{v.Net==null?"—":money(v.Net)}</TableCell><TableCell><Badge tone={v.AccountingIssue?"danger":v.Net==null?"warning":"success"}>{v.AccountingIssue?"待核对":v.Net==null?"未入账":"已入账"}</Badge>{v.AccountingIssue&&<p className="max-w-32 whitespace-normal text-xs">{v.AccountingIssue}</p>}</TableCell></TableRow>)}</TableBody></Table>}
     <Pager page={page} size={usage.data.PageSize} total={usage.data.Total} onChange={setPage}/>
    </>}
   </Card>}
  </>}
 </>
}
