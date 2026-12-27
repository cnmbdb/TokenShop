import {useState} from "react";
import {useMutation,useQuery,useQueryClient} from "@tanstack/react-query";
import {Store, SlidersHorizontal, RefreshCw, Server, Network, CheckCircle2, Circle, CircleAlert, LoaderCircle, MinusCircle} from "lucide-react";
import {api} from "./identity";
import {engineProgress,saleBusy,saleEditable,type SaleProgress,type EngineProgress} from "./sale-progress";
import {Panel,Button,Card,CardHeader,CardTitle,CardContent,CardDescription,Label,Input,Switch,Badge,Notice,LoadingRows,Tabs,TabsContent,TabsList,TabsTrigger} from "./components/ui";

type Config={ID:number;Provider:string;Enabled:boolean;Ratio:number;Models:string};
export type Listing=Config&SaleProgress&{Name:string};
export type Result={Defaults:Config[];Accounts:Listing[];Configured:boolean;AutoAdmit:boolean};
type Platform={id:string;title:string};
function state(v:Listing){
 if(v.Issue)return "需处理";
 if(v.ResourceStatus==="pending")return "等待授权";
 if(v.ResourceStatus==="expired")return "授权已过期";
 if(v.ResourceStatus==="checking"&&!saleBusy(v))return "待核对";
 if(v.Phase==="queued")return "等待同步";
 if(v.Phase==="provisioning")return "内核配置中";
 if(!v.Enabled)return "未托售";
 if(v.Listed)return "已上架";
 if(!v.Approved)return "等待平台准入";
 if(!v.Active)return "账号已暂停";
 if(v.Health&&v.Health!=="正常"&&v.Health!=="待检查")return v.Health;
 return v.Health==="正常"?"等待渠道同步":v.Health;
}

function Editor({value,locked,refresh}:{value:Config;locked:boolean;refresh:()=>void}){
 const [enabled,toggle]=useState(value.Enabled);
 const [ratio,setRatio]=useState(String(value.Ratio));
 const [custom,setCustom]=useState(value.Ratio!==1);
 const [models,setModels]=useState(value.Models);
 const save=useMutation({mutationFn:()=>api("sales",{ID:value.ID,Provider:value.Provider,Models:models,Enabled:enabled,Ratio:custom?Number(ratio):1}),onSuccess:refresh});
 return <form className="grid gap-4" onChange={()=>save.reset()} onSubmit={e=>{e.preventDefault();if(!save.isPending)save.mutate()}}>
   <label className="flex items-center justify-between gap-3 text-sm font-medium">
     {value.ID?"开启托售":"新增账号自动托售"}
     <Switch checked={enabled} onCheckedChange={v=>{toggle(v);save.reset()}}/>
   </label>
   <Label className="grid gap-2">托售模型
     <Input required value={models} readOnly={locked} onChange={e=>setModels(e.target.value)} placeholder="多个模型用英文逗号分隔"/>
     {locked&&<span className="text-xs text-muted-foreground">已有渠道，模型列表保留；可调整托售开关和倍率。</span>}
   </Label>
   <div className="grid gap-3 sm:grid-cols-2">
     <Label className="grid gap-2">定价方式
       <select className="h-9 rounded-md border bg-background px-3 text-sm" value={custom?"ratio":"base"} onChange={e=>setCustom(e.target.value==="ratio")}>
         <option value="base">跟随 New API 基准价</option><option value="ratio">自定义倍率</option>
       </select>
     </Label>
     <Label className="grid gap-2">分组倍率<Input required type="number" min={0.01} max={100} step={0.0001} disabled={!custom} value={custom?ratio:"1"} onChange={e=>setRatio(e.target.value)}/></Label>
   </div>
   <p className="text-xs leading-5 text-muted-foreground">按模型基准价 × {custom?ratio||"—":"1"} 计费。实际扣费还受 New API 用户分组优惠影响。{value.ID?"变更价格会短暂下架，校验通过后恢复。":"仅对后续新增账号生效，原有账号请单独设置。"}</p>
   {save.error&&<Notice error title="保存失败">{save.error.message}</Notice>}
   <div className="flex items-center justify-end gap-3">{save.isSuccess&&<span role="status" className="text-sm text-emerald-600">已保存</span>}
     <Button disabled={save.isPending}>{save.isPending?"保存中…":value.ID?"保存并同步 New API":"保存平台规则"}</Button>
   </div>
 </form>
}
type MemberSettings={Concurrency:number;Priority:number;LoadFactor?:number|null;Remark:string;AutoPauseOnExpiry:boolean;ExpiresAt:string};
function AccountSettings({owner,value,refresh}:{owner:number;value:Listing;refresh:()=>void}){
 const cache=useQueryClient();
 const q=useQuery({queryKey:["member-account",owner,value.ID],queryFn:()=>api<MemberSettings>("center/account-settings",{ID:value.ID}),retry:false,staleTime:10000});
 if(q.isPending)return <LoadingRows label="读取 Sub2API 账号配置…"/>;
 if(q.isError)return <Notice error title="配置读取失败" retry={()=>q.refetch()}>{q.error.message}</Notice>;
 return <AccountSettingsForm key={value.ID} value={value} settings={q.data} saved={next=>{cache.setQueryData(["member-account",owner,value.ID],next);refresh()}}/>;
}
function AccountSettingsForm({value,settings,saved}:{value:Listing;settings:MemberSettings;saved:(v:MemberSettings)=>void}){
 const [concurrency,setConcurrency]=useState(String(settings.Concurrency));
 const [priority,setPriority]=useState(String(settings.Priority));
 const [load,setLoad]=useState(settings.LoadFactor==null?"":String(settings.LoadFactor));
 const [remark,setRemark]=useState(settings.Remark||"");
 const [pause,setPause]=useState(settings.AutoPauseOnExpiry);
 const [expiry,setExpiry]=useState("");
 const save=useMutation({mutationFn:()=>api<MemberSettings>("center/update-settings",{ID:value.ID,Settings:{Concurrency:Number(concurrency),Priority:Number(priority),LoadFactor:load?Number(load):null,Remark:remark,AutoPauseOnExpiry:pause,ExpiresAt:expiry?new Date(expiry).toISOString():""}}),onSuccess:next=>{setExpiry("");saved(next)}});
 const toggle=useMutation({mutationFn:()=>api("center/"+(value.Active?"pause":"enable"),{ID:value.ID}),onSuccess:()=>saved(settings)});
 return <div className="grid gap-3">
  <label className="flex justify-between items-center gap-2 text-sm">账号调度<Switch aria-label="账号调度" checked={value.Active} disabled={toggle.isPending||save.isPending} onCheckedChange={()=>toggle.mutate()}/></label>
  {toggle.error&&<Notice error title="调度修改失败">{toggle.error.message}</Notice>}
  <form className="grid gap-3" onSubmit={e=>{e.preventDefault();if(!save.isPending)save.mutate()}}>
   <div className="grid gap-3 sm:grid-cols-2"><Label className="grid gap-1.5">并发数<Input required type="number" min={1} max={100} value={concurrency} onChange={e=>{setConcurrency(e.target.value);save.reset()}}/></Label><Label className="grid gap-1.5">优先级<Input required type="number" min={0} max={1000} value={priority} onChange={e=>{setPriority(e.target.value);save.reset()}}/></Label></div>
   <Label className="grid gap-1.5">负载因子<Input type="number" min={1} max={100} value={load} placeholder="留空保留原设置" onChange={e=>{setLoad(e.target.value);save.reset()}}/></Label>
   <Label className="grid gap-1.5">备注<Input maxLength={500} value={remark} onChange={e=>{setRemark(e.target.value);save.reset()}}/></Label>
   <label className="flex justify-between items-center gap-2 text-sm">过期自动暂停<Switch aria-label="过期自动暂停" checked={pause} onCheckedChange={v=>{setPause(v);save.reset()}}/></label>
   <Label className="grid gap-1.5">现有过期时间 <span className="text-xs text-muted-foreground">{settings.ExpiresAt?new Date(settings.ExpiresAt).toLocaleString():"未设置"}</span>设置新过期时间（可选）<Input type="datetime-local" value={expiry} onChange={e=>{setExpiry(e.target.value);save.reset()}}/></Label>
   <p className="text-xs text-muted-foreground">留空保留已有过期时间。修改只影响本账号。</p>
   {save.error&&<Notice error title="保存失败">{save.error.message}</Notice>}
   {save.isSuccess&&<p role="status" className="text-xs text-emerald-600">Sub2API 配置已同步</p>}
   <Button disabled={save.isPending||toggle.isPending}>{save.isPending?"保存中…":"保存 Sub2API 配置"}</Button>
  </form>
 </div>;
}
function ConnectionStatus(){
 const q=useQuery({
   queryKey:["sale-connections"],
   queryFn:()=>api<Record<"sub2api"|"newapi",{Status:string;Ms:number}>>("sale-connections"),
   retry:false,refetchInterval:60000
 });
 return <div className="grid gap-3 sm:grid-cols-2">
  {([["Sub2API","sub2api"],["New API","newapi"]] as const).map(([name,key])=>{
    const status=q.data?.[key];
    return <Card key={name} className="gap-2 p-3">
      <div className="flex flex-wrap items-center justify-between gap-2"><strong className="flex items-center gap-2 text-sm">{key==="sub2api"?<Server size={16}/>:<Network size={16}/>} {name} 内核连接</strong>
      <Badge tone={q.isPending?"neutral":q.isError?"danger":status?.Status==="已连接"?"success":"warning"}>
        {q.isPending?"检查中":q.isError?"检查失败":status?.Status}
      </Badge></div>
      {q.isPending?<span className="flex items-center gap-2 text-xs text-muted-foreground"><LoaderCircle size={14} className="motion-safe:animate-spin"/>正在检测内核连接…</span>:status&&<span className="text-xs text-muted-foreground">{status.Status==="已连接"?status.Ms+" ms":"请联系管理员检查系统连接"}</span>}
    </Card>
  })}
 </div>;
}
export function WorkflowCards({value,submitting=false,manageAccount,subConfig,children}:{value:Listing;submitting?:boolean;manageAccount?:()=>void;subConfig?:React.ReactNode;children?:React.ReactNode}){
 const [sub,native]=engineProgress(value,submitting);
 const sections=[{name:"Sub2API 内核",description:"账号绑定 · 中转服务",Icon:Server,progress:sub,detail:<>
   <div className="flex justify-between gap-2"><span>服务商</span><strong className="break-all text-right text-foreground">{({openai:"OpenAI",anthropic:"Claude",gemini:"Gemini"} as Record<string,string>)[value.Provider]||value.Provider}</strong></div>
   <div className="flex justify-between gap-2"><span>账号调度</span><strong className="text-foreground">{value.Active?"已启用":value.AccountBound?"未启用":"未绑定"}</strong></div>
 </>},{name:"New API 内核",description:"渠道配置 · 定价与上架",Icon:Network,progress:native,detail:<>
   <div className="flex justify-between gap-2"><span>独立渠道</span><strong className="text-foreground">{value.Channel?"#"+value.Channel:"未创建"}</strong></div>
   <div className="flex justify-between gap-2"><span>定价倍率</span><strong className="text-foreground">{value.Applied?(value.Applied===value.Ratio&&value.Phase==="synced"?"已同步 "+value.Applied+"×":value.Applied+"× → "+value.Ratio+"× · 待同步"):value.Enabled?value.Ratio+"× · 待同步":"未配置"}</strong></div>
 </>}];
 return <div className="grid min-w-0 items-stretch gap-3 md:grid-cols-2" aria-label="托售内核配置进度">
   {sections.map(({name,description,Icon,progress,detail},index)=><Card key={name} className="min-w-0 gap-4 border-border/80 p-4 shadow-none">
     <div className="flex flex-wrap items-center justify-between gap-2"><div className="flex min-w-0 items-center gap-2.5">
       <span className="grid size-10 shrink-0 place-items-center rounded-lg bg-primary/10 text-primary"><Icon size={20}/></span>
       <div><CardTitle className="text-sm">{name}</CardTitle><p className="mt-1 text-xs text-muted-foreground">{description}</p></div>
     </div><Badge tone={progress.tone}>{progress.label}</Badge></div>
     <EngineSteps name={name} progress={progress}/>
     <div className="grid gap-2 rounded-lg bg-muted/50 px-3 py-2.5 text-xs text-muted-foreground">{detail}</div>
     {index===0&&subConfig}
     {index===0&&manageAccount&&<Button type="button" size="sm" variant="outline" className="mt-auto" onClick={manageAccount}>配置 Sub2API</Button>}
     {index===1&&children}
   </Card>)}
 </div>
}
function EngineSteps({name,progress}:{name:string;progress:EngineProgress}){
 const {steps}=progress;
 const done=steps.filter(s=>s.state==="done").length;
 const applicable=steps.filter(s=>s.state!=="skipped").length;
 const icons={done:CheckCircle2,working:LoaderCircle,waiting:Circle,blocked:CircleAlert,skipped:MinusCircle};
 const colors={done:"text-emerald-600 dark:text-emerald-400",working:"text-primary",waiting:"text-muted-foreground",blocked:"text-destructive",skipped:"text-muted-foreground"};
 const labels={done:"已完成",working:"处理中",waiting:"等待",blocked:"待核对",skipped:"未启用"};
 return <div className="grid gap-2.5" aria-live="polite">
   <div className="flex items-center justify-between text-xs"><span className="text-muted-foreground">配置进度</span><strong className="tabular-nums">{applicable?done+"/"+applicable:"未启用"}</strong></div>
   <div aria-label={name+"配置完成步骤"} role="progressbar" aria-valuemin={0} aria-valuemax={applicable||1} aria-valuenow={done} aria-valuetext={done+" / "+applicable+" 步已完成"} className="h-1.5 overflow-hidden rounded-full bg-muted">
     <div style={{width:(applicable?done/applicable*100:0)+"%"}} className="h-full rounded-full bg-primary transition-[width] duration-300"/>
   </div>
   <ol className="grid gap-2 text-xs">{steps.map(({label,state})=>{const Icon=icons[state];return <li key={label} className="flex items-center gap-2">
     <Icon size={15} aria-hidden className={colors[state]+(state==="working"?" motion-safe:animate-spin":"")}/>
     <span className="min-w-0 flex-1">{label}</span><span className={colors[state]}>{labels[state]}</span>
   </li>})}</ol>
 </div>
}
export function useSaleListings(owner:number,enabled=true,fast=false){
 return useQuery({queryKey:["sales",owner],queryFn:()=>api<Result>("sales"),enabled,refetchInterval:q=>fast||q.state.data?.Accounts.some(saleBusy)?3000:30000,retry:false});
}
export function SubmissionProgress({owner,resourceID,submitting}:{owner:number;resourceID?:number;submitting:boolean}){
 const q=useSaleListings(owner,!!resourceID,submitting);
 const value=q.data?.Accounts.find(v=>v.ID===resourceID);
 if(value)return <WorkflowCards value={value} submitting={submitting}/>;
 return <div className="grid gap-3 md:grid-cols-2" role="status">
   <Card className="min-w-0 gap-3 p-4"><CardTitle className="flex items-center gap-2 text-sm"><Server size={19}/>Sub2API 内核</CardTitle>
     <p className="flex items-center gap-2 text-sm text-muted-foreground">{submitting?<><LoaderCircle className="animate-spin" size={16}/>正在提交账号，等待服务确认…</>:q.isError?"暂时无法读取账号进度":"等待读取账号配置进度"}</p></Card>
   <Card className="min-w-0 gap-3 p-4"><CardTitle className="flex items-center gap-2 text-sm"><Network size={19}/>New API 内核</CardTitle>
     <p className="text-sm text-muted-foreground">等待 Sub2API 确认绑定后同步</p></Card>
 </div>;
}
export function Sales({owner,platforms,addAccount,onAccountChanged}:{owner:number;platforms:readonly Platform[];addAccount?:React.ReactNode;onAccountChanged?:()=>void}){
 const [platform,select]=useState("openai");
 const [editing,edit]=useState(0);
 const cache=useQueryClient();
 const q=useSaleListings(owner);
 if(q.isPending)return <div className="grid gap-3 md:grid-cols-2"><LoadingRows label="正在读取 Sub2API 配置…"/><LoadingRows label="正在读取 New API 配置…"/></div>;
 if(q.isError)return <Notice error title="托售配置加载失败" retry={()=>q.refetch()}>{q.error.message}</Notice>;
 const {Accounts,Defaults,Configured,AutoAdmit}=q.data;
 const selected=Accounts.find(v=>v.ID===editing);
 const refreshAll=()=>{void q.refetch();onAccountChanged?.()};
 const rule=Defaults.find(v=>v.Provider===platform)??{ID:0,Provider:platform,Enabled:false,Ratio:1,Models:""};
 const title=(p:string)=>platforms.find(v=>v.id===p)?.title??p;
 return <Card className="min-w-0 gap-4">
   <CardHeader className="flex flex-wrap items-center justify-between gap-3"><CardTitle>托售配置中心</CardTitle><div className="flex flex-wrap gap-2">{addAccount}<Button size="sm" variant="outline" onClick={()=>{void q.refetch();void cache.invalidateQueries({queryKey:["sale-connections"]})}}><RefreshCw/>刷新</Button></div></CardHeader>
   <CardContent className="grid min-w-0 gap-4">
     <ConnectionStatus/>
     {!Configured&&<Notice title="New API 尚未配置">账号仍可绑定 Sub2API；托售渠道需等待管理员完成 New API 系统连接配置。</Notice>}
     <Tabs defaultValue="list" className="min-w-0 gap-4">
       <TabsList><TabsTrigger value="list"><Store/>托售账号 · {Accounts.filter(v=>v.Listed).length}/{Accounts.length}</TabsTrigger><TabsTrigger value="rules"><SlidersHorizontal/>自动托售</TabsTrigger></TabsList>
       <TabsContent value="list" className="grid min-w-0 gap-3">
         <CardDescription>在当前页面添加账号，配置 Sub2API 调度和 New API 托售模型、倍率。系统自动创建专属分组、服务账号、密钥及渠道；不会向会员开放内核管理凭据。</CardDescription>
         {!Accounts.length&&<p className="rounded-lg border border-dashed p-6 text-center text-sm text-muted-foreground">暂无托售账号。点击添加托售账号，完成授权和两套内核配置。</p>}
         {Accounts.map(v=><section key={v.ID} className="grid min-w-0 gap-3 rounded-xl border p-4">
           <div className="flex flex-wrap items-center justify-between gap-2">
             <div className="min-w-0"><strong className="break-all text-sm">{v.Name}</strong><p className="text-xs text-muted-foreground">{title(v.Provider)} · {v.Channel?"New API #"+v.Channel:"尚未分配渠道"}</p></div>
             <Badge tone={v.Listed?"success":v.Issue?"danger":"neutral"}>{state(v)}</Badge>
           </div>
           <WorkflowCards value={v} manageAccount={()=>edit(v.ID)}>
             <div className="grid gap-2">
               <p className="break-all text-xs text-muted-foreground">托售模型：{v.Models||"未设置"}</p>
               <Button size="sm" variant="outline" onClick={()=>edit(v.ID)}>配置托售</Button>
             </div>
           </WorkflowCards>
           {v.Listed&&<p className="break-all rounded-lg bg-muted px-3 py-2 text-xs">买家分组 <code className="select-all font-medium">ts_{owner}_{v.ID}</code> · 在 New API 创建令牌时选择此分组</p>}
           {v.Health.includes("余额不足")&&v.Enabled&&<Notice title="托售暂未上架">请联系管理员检查该渠道关联的 Sub2API 服务用户余额，恢复后系统会自动复查。</Notice>}
           {v.Health.includes("倍率不一致")&&v.Enabled&&<Notice title="价格发生变化">系统已暂停托售。请在配置托售中确认倍率，保存后重新同步。</Notice>}
           {v.Issue&&<Notice error title="同步未完成">{v.Issue}</Notice>}
         </section>)}
       </TabsContent>
       <TabsContent value="rules" className="grid gap-4">
         <Label className="grid gap-2">平台<select className="h-10 rounded-lg border bg-background px-3" value={platform} onChange={e=>select(e.target.value)}>{platforms.map(v=><option value={v.id} key={v.id}>{v.title}{Defaults.some(d=>d.Provider===v.id&&d.Enabled)?" · 已开启":""}</option>)}</select></Label>
         <Editor key={platform} value={rule} locked={false} refresh={()=>void q.refetch()}/>
       </TabsContent>
     </Tabs>
   </CardContent>
   <Panel title={selected?"托售配置 · "+selected.Name:"托售配置"} trigger={null} open={!!selected} onOpenChange={open=>{if(!open)edit(0)}} className="w-[min(95vw,960px)]">
    {selected&&<div className="grid gap-4">
     <Notice title="双内核自助配置">{AutoAdmit?"平台已开启新托售账号自动准入，健康与额度检查通过后上架。":"平台未开启自动准入；完成配置后等待管理员审核。"}专属密钥与服务额度由系统管理。</Notice>
     <WorkflowCards value={selected} subConfig={selected.AccountBound&&saleEditable(selected)?<AccountSettings key={selected.ID} owner={owner} value={selected} refresh={refreshAll}/>:<p className="text-xs text-muted-foreground">账号绑定完成且同步结束后可修改配置。</p>}>
      {saleEditable(selected)?<Editor key={selected.ID} value={selected} locked={!!selected.Channel} refresh={refreshAll}/>:<Notice title="当前只读">授权、同步或异常核对完成后才能再次配置。</Notice>}
     </WorkflowCards>
     {selected.Issue&&<Notice error title="同步待处理">{selected.Issue}</Notice>}
     {selected.Health.includes("余额不足")&&<Notice title="内部服务额度不足">请联系管理员补充该专属服务账号额度。会员不能自行发放平台额度。</Notice>}
     <div className="flex justify-end"><Button variant="outline" onClick={()=>{refreshAll();void cache.invalidateQueries({queryKey:["member-account",owner,selected.ID]})}}><RefreshCw/>刷新进度</Button></div>
    </div>}
   </Panel>
 </Card>
}
