import {useState} from "react";
import {useMutation,useQuery} from "@tanstack/react-query";
import {Store, SlidersHorizontal, RefreshCw} from "lucide-react";
import {api} from "./identity";
import {Button,Card,CardHeader,CardTitle,CardContent,CardDescription,Label,Input,Switch,Badge,Notice,LoadingRows,Tabs,TabsContent,TabsList,TabsTrigger} from "./components/ui";

type Config={ID:number;Provider:string;Enabled:boolean;Ratio:number;Models:string};
type Listing=Config&{Name:string;Phase:string;Issue:string;Channel:number;Health:string;Approved:boolean;Active:boolean;Listed:boolean;Applied:number};
type Result={Defaults:Config[];Accounts:Listing[];Configured:boolean};
type Platform={id:string;title:string};
function state(v:Listing){
 if(v.Issue)return "需处理";
 if(v.Phase==="queued")return "等待同步";
 if(v.Phase==="provisioning")return "创建渠道中";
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
     <Button disabled={save.isPending}>{save.isPending?"保存中…":value.ID?"保存并同步":"保存平台规则"}</Button>
   </div>
 </form>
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
      <div className="flex items-center justify-between gap-2"><strong className="text-sm">{name}</strong>
      <Badge tone={q.isPending?"neutral":q.isError?"danger":status?.Status==="已连接"?"success":"warning"}>
        {q.isPending?"检查中":q.isError?"检查失败":status?.Status}
      </Badge></div>
      {status&&<span className="text-xs text-muted-foreground">{status.Ms} ms</span>}
    </Card>
  })}
 </div>;
}
export function Sales({owner,platforms}:{owner:number;platforms:readonly Platform[]}){
 const [platform,select]=useState("openai");
 const [editing,edit]=useState(0);
 const q=useQuery({queryKey:["sales",owner],queryFn:()=>api<Result>("sales"),refetchInterval:q=>q.state.data?.Accounts.some(v=>["queued","provisioning"].includes(v.Phase))?3000:30000});
 if(q.isPending)return <LoadingRows label="正在读取托售配置…"/>;
 if(q.isError)return <Notice error title="托售配置加载失败" retry={()=>q.refetch()}>{q.error.message}</Notice>;
 const {Accounts,Defaults,Configured}=q.data;
 const rule=Defaults.find(v=>v.Provider===platform)??{ID:0,Provider:platform,Enabled:false,Ratio:1,Models:""};
 const title=(p:string)=>platforms.find(v=>v.id===p)?.title??p;
 return <Card className="min-w-0 gap-4">
   <CardHeader className="flex items-center justify-between"><CardTitle>渠道托售与定价</CardTitle><Button size="sm" variant="outline" onClick={()=>q.refetch()}><RefreshCw/>刷新</Button></CardHeader>
   <CardContent className="grid min-w-0 gap-4">
     <ConnectionStatus/>
     <Tabs defaultValue="list" className="min-w-0 gap-4">
       <TabsList><TabsTrigger value="list"><Store/>托售账号 · {Accounts.filter(v=>v.Listed).length}/{Accounts.length}</TabsTrigger><TabsTrigger value="rules"><SlidersHorizontal/>自动托售</TabsTrigger></TabsList>
       <TabsContent value="list" className="grid min-w-0 gap-3">
         <CardDescription>每个账号使用独立渠道。开启托售后，平台准入与健康检查通过才会上架。</CardDescription>
         {!Accounts.length&&<p className="rounded-lg border border-dashed p-6 text-center text-sm text-muted-foreground">暂无已绑定账号。可先设置自动托售规则。</p>}
         {Accounts.map(v=><section key={v.ID} className="grid min-w-0 gap-3 rounded-xl border p-4">
           <div className="flex flex-wrap items-center justify-between gap-2">
             <div className="min-w-0"><strong className="break-all text-sm">{v.Name}</strong><p className="text-xs text-muted-foreground">{title(v.Provider)} · {v.Channel?"New API #"+v.Channel:"尚未分配渠道"}</p></div>
             <Badge tone={v.Listed?"success":v.Issue?"danger":"neutral"}>{state(v)}</Badge>
           </div>
           <div className="flex flex-wrap items-center justify-between gap-2 text-sm"><span className="break-all">{v.Models||"未设置模型"} · {v.Applied?"上次同步 "+v.Applied+"×":"未同步价格"}</span>
             <Button size="sm" variant="outline" disabled={["provisioning","review","queued"].includes(v.Phase)} onClick={()=>edit(editing===v.ID?0:v.ID)}>{editing===v.ID?"收起":"配置托售"}</Button>
           </div>
           {v.Listed&&<p className="break-all rounded-lg bg-muted px-3 py-2 text-xs">买家分组 <code className="select-all font-medium">ts_{owner}_{v.ID}</code> · 在 New API 创建令牌时选择此分组</p>}
           {v.Health.includes("余额不足")&&v.Enabled&&<Notice title="托售暂未上架">请联系管理员检查该渠道关联的 Sub2API 服务用户余额，恢复后系统会自动复查。</Notice>}
           {v.Health.includes("倍率不一致")&&v.Enabled&&<Notice title="价格发生变化">系统已暂停托售。请在配置托售中确认倍率，保存后重新同步。</Notice>}
           {v.Issue&&<Notice error title="同步未完成">{v.Issue}</Notice>}
           {editing===v.ID&&<Editor value={v} locked={!!v.Channel} refresh={()=>{edit(0);void q.refetch()}}/>}
         </section>)}
       </TabsContent>
       <TabsContent value="rules" className="grid gap-4">
         <Label className="grid gap-2">平台<select className="h-10 rounded-lg border bg-background px-3" value={platform} onChange={e=>select(e.target.value)}>{platforms.map(v=><option value={v.id} key={v.id}>{v.title}{Defaults.some(d=>d.Provider===v.id&&d.Enabled)?" · 已开启":""}</option>)}</select></Label>
         <Editor key={platform} value={rule} locked={false} refresh={()=>void q.refetch()}/>
       </TabsContent>
     </Tabs>
   </CardContent>
 </Card>
}
