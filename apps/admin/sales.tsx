import {useState} from "react";
import {useMutation,useQuery,useQueryClient} from "@tanstack/react-query";
import {RefreshCw, Server, Network, CheckCircle2, Circle, CircleAlert, LoaderCircle, MinusCircle, ChevronRight} from "lucide-react";
import {api} from "./identity";
import {Sub2AccountEditor} from "./sub2-account-editor";
import {engineProgress,saleBusy,saleEditable,type SaleProgress,type EngineProgress} from "./sale-progress";
import {Panel,Button,Card,CardHeader,CardTitle,CardContent,CardDescription,Label,Input,Switch,Badge,Notice,LoadingRows} from "./components/ui";

type Config={ID:number;Provider:string;Enabled:boolean;Ratio:number;Models:string};
export type Listing=Config&SaleProgress&{Name:string};
export type Result={Defaults:Config[];Accounts:Listing[];Configured:boolean;AutoAdmit:boolean};
type Platform={id:string;title:string};
type Step="account"|"group"|"identity"|"key"|"channel"|"price"|"admission"|"health";
const stepKinds:readonly Step[][]=[["account","group","identity","key"],["channel","price","admission","health"]];
const stepTitles:Record<Step,string>={account:"账号授权与绑定",group:"托售专属分组",identity:"服务账号创建",key:"专属分组密钥",channel:"独立渠道创建",price:"托售定价同步",admission:"平台准入",health:"健康检查与上架"};
type StepDetails={State:string;Source:string;Message:string;Fields:{Label:string;Value:string}[];Description?:string;ServiceConcurrency?:number;MaxConcurrency?:number};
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

function Editor({value,locked,refresh,mode="all"}:{value:Config;locked:boolean;refresh:()=>void;mode?:"all"|"channel"|"price"|"admission"}){
 const [enabled,toggle]=useState(mode==="channel"&&!value.Enabled&&!(value as Listing).Channel?true:value.Enabled);
 const [ratio,setRatio]=useState(String(value.Ratio));
 const [custom,setCustom]=useState(value.Ratio!==1);
 const [models,setModels]=useState(value.Models);
 const [filter,setFilter]=useState("");
 const discovery=useQuery({queryKey:["sale-model-options",value.ID],queryFn:()=>api<string[]>("center/account-models",{ID:value.ID}),enabled:false,retry:false});
 const selectedModels=models.split(",").map(m=>m.trim()).filter(Boolean);
 const save=useMutation({mutationFn:()=>api("sales",{ID:value.ID,Provider:value.Provider,Models:models,Enabled:enabled,Ratio:custom?Number(ratio):1}),onSuccess:refresh});
 return <form className="grid gap-4" onChange={()=>save.reset()} onSubmit={e=>{e.preventDefault();if(!save.isPending)save.mutate()}}>
   {mode!=="price"&&<label className="flex items-center justify-between gap-3 text-sm font-medium">
     {value.ID?"开启托售":"新增账号自动托售"}
     <Switch checked={enabled} onCheckedChange={v=>{toggle(v);save.reset()}}/>
   </label>}
   {mode!=="admission"&&mode!=="price"||!value.Models?<Label className="grid gap-2">托售模型
     <Input required value={models} readOnly={locked} onChange={e=>setModels(e.target.value)} placeholder="多个模型用英文逗号分隔"/>
     {locked&&<span className="text-xs text-muted-foreground">模型列表由平台管理。</span>}
   </Label>:null}
   {mode==="channel"&&value.ID>0&&<div className="grid gap-2">
     <Button type="button" variant="outline" disabled={discovery.isFetching} onClick={()=>void discovery.refetch()}><RefreshCw/>{discovery.isFetching?"读取中…":"读取 Sub2API 支持模型"}</Button>
     {discovery.error&&<Notice error title="模型读取失败">{discovery.error.message}</Notice>}
     {discovery.data&&<div className="grid gap-2 rounded-lg border p-3">
        <Input value={filter} onChange={e=>setFilter(e.target.value)} placeholder="搜索支持模型"/>
        <div className="max-h-40 overflow-y-auto grid gap-1">{discovery.data.filter(m=>m.toLowerCase().includes(filter.toLowerCase())).map(m=><label key={m} className="flex items-center gap-2 text-sm"><input type="checkbox" checked={selectedModels.includes(m)} onChange={e=>{setModels(e.target.checked?[...new Set([...selectedModels,m])].join(","):selectedModels.filter(x=>x!==m).join(","));save.reset()}}/><span className="break-all">{m}</span></label>)}</div>
        <p className="text-xs text-muted-foreground">选择映射账号原生支持模型，也可手动输入。模型列表不等于推理可用性验证。</p>
     </div>}
   </div>}
   {mode!=="admission"&&<div className="grid gap-3 sm:grid-cols-2">
     <Label className="grid gap-2">定价方式
       <select className="h-9 rounded-md border bg-background px-3 text-sm" value={custom?"ratio":"base"} onChange={e=>setCustom(e.target.value==="ratio")}>
         <option value="base">跟随 New API 基准价</option><option value="ratio">自定义倍率</option>
       </select>
     </Label>
     <Label className="grid gap-2">分组倍率<Input required type="number" min={0.01} max={100} step={0.0001} disabled={!custom} value={custom?ratio:"1"} onChange={e=>setRatio(e.target.value)}/></Label>
   </div>}
   <p className="text-xs leading-5 text-muted-foreground">按模型基准价 × {custom?ratio||"—":"1"} 计费。实际扣费还受 New API 用户分组优惠影响。{value.ID?"修改模型或定价会短暂下架，校验通过后恢复。":"仅对后续新增账号生效，原有账号请单独设置。"}</p>
   {save.error&&<Notice error title="保存失败">{save.error.message}</Notice>}
   <div className="flex items-center justify-end gap-3">{save.isSuccess&&<span role="status" className="text-sm text-emerald-600">已保存</span>}
     <Button disabled={save.isPending}>{save.isPending?"保存中…":value.ID?"保存并同步 New API":"保存平台规则"}</Button>
   </div>
 </form>
}
export function ConnectionStatus(){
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
export function WorkflowCards({value,submitting=false,manageAccount,subConfig,onStep,children}:{value:Listing;submitting?:boolean;manageAccount?:()=>void;subConfig?:React.ReactNode;onStep?:(step:Step)=>void;children?:React.ReactNode}){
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
     <EngineSteps name={name} progress={progress} onStep={onStep?i=>onStep(stepKinds[index][i]):undefined}/>
     <div className="grid gap-2 rounded-lg bg-muted/50 px-3 py-2.5 text-xs text-muted-foreground">{detail}</div>
     {index===0&&subConfig}
     {index===0&&manageAccount&&<Button type="button" size="sm" variant="outline" className="mt-auto" onClick={manageAccount}>配置 Sub2API</Button>}
     {index===1&&children}
   </Card>)}
 </div>
}
function EngineSteps({name,progress,onStep}:{name:string;progress:EngineProgress;onStep?:(i:number)=>void}){
 const {steps}=progress;
 const done=steps.filter(s=>s.state==="done").length;
 const applicable=steps.length;
 const icons={done:CheckCircle2,working:LoaderCircle,waiting:Circle,blocked:CircleAlert,skipped:MinusCircle};
 const colors={done:"text-emerald-600 dark:text-emerald-400",working:"text-primary",waiting:"text-muted-foreground",blocked:"text-destructive",skipped:"text-muted-foreground"};
 const labels={done:"已完成",working:"处理中",waiting:"等待",blocked:"待核对",skipped:"未启用"};
 return <div className="grid gap-2.5" aria-live="polite">
   <div className="flex items-center justify-between text-xs"><span className="text-muted-foreground">配置进度</span><strong className="tabular-nums">{applicable?done+"/"+applicable:"未启用"}</strong></div>
   <div aria-label={name+"配置完成步骤"} role="progressbar" aria-valuemin={0} aria-valuemax={applicable||1} aria-valuenow={done} aria-valuetext={done+" / "+applicable+" 步已完成"} className="h-1.5 overflow-hidden rounded-full bg-muted">
     <div style={{width:(applicable?done/applicable*100:0)+"%"}} className="h-full rounded-full bg-primary transition-[width] duration-300"/>
   </div>
   <ol className="grid gap-2 text-xs">{steps.map(({label,state},i)=>{const Icon=icons[state];const content=<><Icon size={15} aria-hidden className={colors[state]+(state==="working"?" motion-safe:animate-spin":"")}/>
     <span className="min-w-0 flex-1 text-left">{label}</span><span className={colors[state]}>{labels[state]}</span>{onStep&&<ChevronRight size={14} aria-hidden className="shrink-0 text-muted-foreground"/>}</>;
     return <li key={label}>{onStep?<button type="button" aria-label={name+" · "+label+" · "+labels[state]+" · 查看配置"} onClick={()=>onStep(i)} className="flex w-full items-center gap-2 rounded-md px-2 py-2 text-xs transition-colors hover:bg-muted focus-visible:outline focus-visible:outline-primary">{content}</button>:<div className="flex items-center gap-2">{content}</div>}</li>})}</ol>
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
export function Sales({owner,platforms,section,addAccount,onAccountChanged}:{owner:number;platforms:readonly Platform[];section:"list"|"rules";addAccount?:React.ReactNode;onAccountChanged?:()=>void}){
 const [platform,select]=useState("openai");
 const [subEditing,editSub]=useState(0);
 const [stepEdit,setStepEdit]=useState<{id:number;step:Step}|null>(null);
 const q=useSaleListings(owner);
 if(q.isPending)return <div className="grid gap-3 md:grid-cols-2"><LoadingRows label="正在读取 Sub2API 配置…"/><LoadingRows label="正在读取 New API 配置…"/></div>;
 if(q.isError)return <Notice error title="托售配置加载失败" retry={()=>q.refetch()}>{q.error.message}</Notice>;
 const {Accounts,Defaults,Configured,AutoAdmit}=q.data;
 const subSelected=Accounts.find(v=>v.ID===subEditing);
 const stepSelected=Accounts.find(v=>v.ID===stepEdit?.id);
 const openStep=(v:Listing,step:Step)=>{if(step==="account"&&v.AccountBound&&saleEditable(v)){editSub(v.ID);return;}setStepEdit({id:v.ID,step});};
 const refreshAll=()=>{void q.refetch();onAccountChanged?.()};
 const rule=Defaults.find(v=>v.Provider===platform)??{ID:0,Provider:platform,Enabled:false,Ratio:1,Models:""};
 const title=(p:string)=>platforms.find(v=>v.id===p)?.title??p;
 return <Card className="min-w-0 gap-4">
   <CardHeader className="flex flex-wrap items-center justify-between gap-3">
     <div className="space-y-1.5"><CardTitle>{section==="list"?"托售账号":"自动托售"}</CardTitle>
       <CardDescription>{section==="list"?`已上架 ${Accounts.filter(v=>v.Listed).length} / 全部 ${Accounts.length} 个账号`:"为新加入的账号预设托售模型与定价规则。"}</CardDescription>
     </div>
     <div className="flex flex-wrap gap-2">{section==="list"&&addAccount}<Button size="sm" variant="outline" disabled={q.isFetching} onClick={()=>void q.refetch()}><RefreshCw/>刷新</Button></div>
   </CardHeader>
   <CardContent className="grid min-w-0 gap-4">
     {!Configured&&<Notice title="New API 尚未配置">账号仍可绑定 Sub2API；托售渠道需等待管理员完成 New API 系统连接配置。</Notice>}
     {section==="list"?<div className="grid min-w-0 gap-3">
         <CardDescription>在当前页面添加账号，配置 Sub2API 调度和 New API 托售模型、倍率。点击任一步骤查看实际内核配置，系统按依赖顺序创建专属资源；管理凭据始终保留在服务端。</CardDescription>
         {!Accounts.length&&<p className="rounded-lg border border-dashed p-6 text-center text-sm text-muted-foreground">暂无托售账号。点击添加托售账号，完成授权和两套内核配置。</p>}
         {Accounts.map(v=><section key={v.ID} className="grid min-w-0 gap-3 rounded-xl border p-4">
           <div className="flex flex-wrap items-center justify-between gap-2">
             <div className="min-w-0"><strong className="break-all text-sm">{v.Name}</strong><p className="text-xs text-muted-foreground">{title(v.Provider)} · {v.Channel?"New API #"+v.Channel:"尚未分配渠道"}</p></div>
             <Badge tone={v.Listed?"success":v.Issue?"danger":"neutral"}>{state(v)}</Badge>
           </div>
           <WorkflowCards value={v} manageAccount={v.AccountBound&&saleEditable(v)?()=>editSub(v.ID):undefined} onStep={step=>openStep(v,step)}>
             <div className="grid gap-2">
               <p className="break-all text-xs text-muted-foreground">托售模型：{v.Models||"未设置"}</p>
               <Button size="sm" variant="outline" onClick={()=>openStep(v,"channel")}>配置托售</Button>
             </div>
           </WorkflowCards>
           {v.Listed&&<p className="break-all rounded-lg bg-muted px-3 py-2 text-xs">买家分组 <code className="select-all font-medium">ts_{owner}_{v.ID}</code> · 在 New API 创建令牌时选择此分组</p>}
           {v.Health.includes("余额不足")&&v.Enabled&&<Notice title="托售暂未上架">请联系管理员检查该渠道关联的 Sub2API 服务用户余额，恢复后系统会自动复查。</Notice>}
           {v.Health.includes("倍率不一致")&&v.Enabled&&<Notice title="价格发生变化">系统已暂停托售。请在配置托售中确认倍率，保存后重新同步。</Notice>}
           {v.Issue&&<Notice error title="同步未完成">{v.Issue}</Notice>}
         </section>)}
       </div>:<div className="grid gap-4">
         <Label className="grid gap-2">平台<select className="h-10 rounded-lg border bg-background px-3" value={platform} onChange={e=>select(e.target.value)}>{platforms.map(v=><option value={v.id} key={v.id}>{v.title}{Defaults.some(d=>d.Provider===v.id&&d.Enabled)?" · 已开启":""}</option>)}</select></Label>
         <Editor key={platform} value={rule} locked={false} refresh={()=>void q.refetch()}/>
       </div>}
   </CardContent>
   {section==="list"&&stepSelected&&stepEdit&&<StepEditor key={stepSelected.ID+"-"+stepEdit.step} owner={owner} value={stepSelected} step={stepEdit.step} autoAdmit={AutoAdmit} close={()=>setStepEdit(null)} navigate={step=>openStep(stepSelected,step)} refresh={refreshAll}/>}
   {section==="list"&&subSelected&&<Sub2AccountEditor owner={owner} value={subSelected} close={()=>editSub(0)} refresh={refreshAll}/>}
 </Card>
}

function StepEditor({owner,value,step,autoAdmit,close,navigate,refresh}:{owner:number;value:Listing;step:Step;autoAdmit:boolean;close:()=>void;navigate:(step:Step)=>void;refresh:()=>void}){
 const q=useQuery({queryKey:["sale-step",owner,value.ID,step],queryFn:()=>api<StepDetails>("sales/"+value.ID+"/"+step),enabled:step!=="account",retry:false,refetchOnWindowFocus:false});
 const cache=useQueryClient();
 const editable=saleEditable(value);
 const sync=()=>{refresh();void cache.invalidateQueries({queryKey:["sale-step",owner,value.ID]});};
 const details=q.data;
 const check=useMutation({mutationFn:()=>api("sales/"+value.ID+"/health",{}),onSuccess:sync});
 const start=()=>navigate("channel");
 const next=step==="group"?"identity":step==="identity"?"key":step==="key"?"channel":step==="channel"?"price":step==="price"?"admission":"health";
 return <Panel title={stepTitles[step]+" · "+value.Name} trigger={null} open onOpenChange={open=>{if(!open)close()}} className="w-[min(94vw,620px)]">
  <div className="grid gap-4">
   {step==="account"?<Notice title="账号授权与绑定">{value.AccountBound?"映射账号已经绑定。待同步结束后可在此打开 Sub2API 编辑页面。":"请先通过添加托售账号完成账号授权。"} </Notice>:<>
    <div className="flex items-center justify-between gap-2"><span className="text-xs text-muted-foreground">{details?.Source??"正在读取内核配置"}</span><Button variant="outline" size="sm" disabled={q.isFetching} onClick={()=>void q.refetch()}><RefreshCw/>刷新</Button></div>
    {q.isPending?<LoadingRows label="读取原生配置…"/>:q.isError?<Notice error title="配置读取失败" retry={()=>void q.refetch()}>{q.error.message}</Notice>:<>
      <div className="grid rounded-lg border divide-y">{details?.Fields.map(f=><div className="grid grid-cols-[minmax(0,1fr)_minmax(0,1.5fr)] items-center gap-3 px-3 py-2.5 text-sm" key={f.Label}><span className="text-muted-foreground">{f.Label}</span><strong className="break-all text-right font-medium">{f.Value||"—"}</strong></div>)}</div>
      {details?.Message&&<Notice title={details.State==="unverified"?"等待核验":"配置说明"}>{details.Message}</Notice>}
    </>}
    {value.Issue&&<Notice error title="托售同步待核对">{value.Issue}</Notice>}
    {step==="group"&&details?.Description!==undefined&&<GroupDescription key={details.Description} value={details.Description} id={value.ID} disabled={!editable||details.State!=="verified"} refresh={sync}/>}
    {step==="identity"&&details?.ServiceConcurrency!==undefined&&details.Description!==undefined&&<ServiceAccountForm key={details.Description+details.ServiceConcurrency} id={value.ID} details={details} disabled={!editable||details.State!=="verified"||!details.MaxConcurrency} refresh={sync}/>}
    {["identity","key"].includes(step)&&<Notice title="平台托管配置">服务额度、账号角色、密钥和分组权限由平台管理。此处展示对应原生系统的真实配置，不提供管理员凭据或原始密钥。</Notice>}
    {["group","identity","key"].includes(step)&&details?.State==="pending"&&editable&&<Button onClick={start}>填写模型和定价，启动专属资源配置<ChevronRight/></Button>}
    {["channel","price","admission"].includes(step)&&editable&&<div className="grid gap-3 rounded-lg border p-4">
      {step==="admission"&&<Notice title={autoAdmit?"自动准入已开启":"需要平台审核"}>开启托售即提交配置，平台准入与健康检查通过之后才会上架。</Notice>}
      <Editor key={value.ID+"-"+step} value={value} locked={false} mode={step as "channel"|"price"|"admission"} refresh={sync}/>
    </div>}
    {!editable&&step!=="health"&&<Notice title="配置暂不可修改">请等待当前授权或同步完成。若出现待核对错误，请联系管理员避免重复创建资源。</Notice>}
    {step==="health"&&<div className="grid gap-2"><Button disabled={!editable||!value.Channel||check.isPending} onClick={()=>check.mutate()}><RefreshCw/>{check.isPending?"正在提交…":"重新检查健康与上架状态"}</Button>{check.isSuccess&&<span role="status" className="text-xs text-muted-foreground">已加入检查队列，请稍后刷新真实检查结果。</span>}{check.error&&<Notice error title="检查提交失败">{check.error.message}</Notice>}</div>}
    {step!=="health"&&<div className="flex justify-end"><Button variant="outline" onClick={()=>navigate(next as Step)}>下一步：{stepTitles[next as Step]}<ChevronRight/></Button></div>}
   </>}
  </div>
 </Panel>
}
function GroupDescription({id,value,disabled,refresh}:{id:number;value:string;disabled:boolean;refresh:()=>void}){
 const [description,setDescription]=useState(value);
 const save=useMutation({mutationFn:()=>api("sales/"+id+"/group",{Description:description}),onSuccess:refresh});
 return <form className="grid gap-2 rounded-lg border p-4" onSubmit={e=>{e.preventDefault();save.mutate()}}>
  <Label className="grid gap-2">分组描述<textarea className="min-h-20 rounded-md border bg-background p-2 text-sm" maxLength={500} disabled={disabled||save.isPending} value={description} onChange={e=>setDescription(e.target.value)}/></Label>
  <p className="text-xs text-muted-foreground">分组名称、服务商、专属标记及内核计费倍率由系统锁定，描述通过 Sub2API 原生分组接口保存。</p>
  {save.error&&<Notice error title="保存失败">{save.error.message}</Notice>}
  <Button disabled={disabled||save.isPending||description===value}>{save.isPending?"保存中…":"保存分组描述"}</Button>
 </form>
}

function ServiceAccountForm({id,details,disabled,refresh}:{id:number;details:StepDetails;disabled:boolean;refresh:()=>void}){
 const [description,setDescription]=useState(details.Description??"");
 const [concurrency,setConcurrency]=useState(String(details.ServiceConcurrency??1));
 const max=details.MaxConcurrency??1;
 const save=useMutation({mutationFn:()=>api("sales/"+id+"/identity",{Description:description,Concurrency:Number(concurrency)}),onSuccess:refresh});
 return <form className="grid gap-3 rounded-lg border p-4" onSubmit={e=>{e.preventDefault();save.mutate()}}>
  <Label className="grid gap-2">服务账号备注<textarea className="min-h-20 rounded-md border bg-background p-2 text-sm" maxLength={500} disabled={disabled||save.isPending} value={description} onChange={e=>setDescription(e.target.value)}/></Label>
  <Label className="grid gap-2">服务账号并发数<Input type="number" min={1} max={Math.max(max,details.ServiceConcurrency??1)} step={1} required disabled={disabled||save.isPending} value={concurrency} onChange={e=>setConcurrency(e.target.value)}/></Label>
  <p className="text-xs text-muted-foreground">并发设置不得超过所属算力账号调度上限（{max}）。账号权限与平台余额不可由会员修改。</p>
  {save.error&&<Notice error title="保存失败">{save.error.message}</Notice>}
  <Button disabled={disabled||save.isPending||(!Number.isInteger(Number(concurrency)))||(Number(concurrency)>max&&Number(concurrency)!==details.ServiceConcurrency)}>{save.isPending?"保存中…":"保存服务账号配置"}</Button>
 </form>
}
