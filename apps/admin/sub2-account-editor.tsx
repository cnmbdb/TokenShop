import {useState,type Dispatch,type SetStateAction} from "react";
import {useMutation,useQuery,useQueryClient} from "@tanstack/react-query";
import {api} from "./identity";
import type {Listing} from "./sales";
import {modelMappingPatch,toggleDiscoveredModel,addDiscoveredModels} from "./sub2-models";
import {Panel, Button, Label, Input, Textarea, Switch, Notice, LoadingRows} from "./components/ui";
import {RefreshCw, Plus, X, Server} from "lucide-react";

type Settings={
 Name:string;MappedName:string;Platform:string;Type:string;UpstreamID:number;
 ModelMapping:Record<string,string>|null;RateMultiplier:number;InterceptWarmup:boolean;
 Concurrency:number;Priority:number;LoadFactor?:number|null;Remark:string;AutoPauseOnExpiry:boolean;ExpiresAt:string;
};

function ModelEditor({value,change,id}:{value:Record<string,string>;change:Dispatch<SetStateAction<Record<string,string>>>;id:number}){
 const [mapping,setMapping]=useState(Object.entries(value).some(([a,b])=>a!==b));
 const [from,setFrom]=useState("");
 const [to,setTo]=useState("");
 const [search,setSearch]=useState("");
 const [catalog,setCatalog]=useState<string[]>([]);
 const [expanded,setExpanded]=useState(false);
 const sync=useMutation({mutationFn:(live:boolean)=>api<string[]>(live?"center/account-sync-models":"center/account-models",{ID:id}),
  onSuccess:models=>{setCatalog(models);setExpanded(true)}});
 const list=Object.entries(value);
 const add=()=>{const f=from.trim(),t=mapping?to.trim():f;if(!f||!t||(!Object.hasOwn(value,f)&&list.length>=150))return;change({...value,[f]:t});setFrom("");setTo("")};
 const remove=(name:string)=>{const next={...value};delete next[name];change(next)};
 return <section className="grid gap-3 border-t pt-5">
  <Label>模型限制（可选）</Label>
  <div className="grid grid-cols-2 gap-2 rounded-lg bg-muted p-1">{["模型白名单","模型映射"].map((label,i)=><Button key={label} type="button" variant={mapping===!!i?"outline":"ghost"} aria-pressed={mapping===!!i} onClick={()=>setMapping(!!i)}>{label}</Button>)}</div>
  <div className="rounded-lg border p-3">
   {list.length>0&&<div className="grid max-h-48 gap-2 overflow-auto sm:grid-cols-2">{list.map(([a,b])=><div className="flex min-w-0 items-center justify-between gap-2 rounded bg-muted px-2 py-1 text-xs" key={a}><span className="break-all">{a}{a!==b?" → "+b:""}</span><Button type="button" variant="ghost" size="icon-sm" aria-label={"移除 "+a} onClick={()=>remove(a)}><X size={14}/></Button></div>)}</div>}
   <Button type="button" variant="ghost" className="mt-1 w-full justify-between" aria-expanded={expanded} onClick={()=>setExpanded(!expanded)}>{list.length} 个模型 <span className="text-xs">{expanded?"收起":"展开"}</span></Button>
   {expanded&&<div className="grid gap-2 border-t pt-2"><Input placeholder="搜索已同步的模型" value={search} onChange={e=>setSearch(e.target.value)}/><div className="max-h-48 overflow-auto">{catalog.filter(m=>m.includes(search)).map(m=><label className="flex items-center gap-2 p-1 text-sm" key={m}><input type="checkbox" checked={Object.hasOwn(value,m)} disabled={!Object.hasOwn(value,m)&&list.length>=150} onChange={e=>{const checked=e.target.checked;change(previous=>toggleDiscoveredModel(previous,m,checked))}}/>{m}</label>)}{!catalog.length&&<p className="text-xs text-muted-foreground">先同步支持的模型，或在下方添加自定义名称。</p>}</div>{catalog.length>0&&<div className="flex flex-wrap items-center justify-between gap-2"><p className="text-xs text-muted-foreground">同步仅更新可选模型。勾选后才修改白名单或映射，最多 150 项。</p><Button type="button" size="sm" variant="outline" disabled={list.length>=150||catalog.every(m=>Object.hasOwn(value,m))} onClick={()=>change(previous=>addDiscoveredModels(previous,catalog))}>添加全部同步模型</Button></div>}</div>}
  </div>
  <div className="flex flex-wrap gap-2">
   <Button type="button" variant="outline" disabled={sync.isPending} title="读取 Sub2API 为当前账号返回的支持模型；可能受现有模型限制影响" onClick={()=>sync.mutate(false)}><RefreshCw size={14}/>同步最新支持模型</Button>
   <Button type="button" variant="outline" disabled={sync.isPending} onClick={()=>sync.mutate(true)}>同步上游支持模型</Button>
   <Button type="button" variant="outline" className="text-destructive" disabled={!list.length||sync.isPending} onClick={()=>change({})}>清除所有模型</Button>
  </div>
  {sync.isPending&&<p role="status" className="text-xs text-muted-foreground">正在从对应 Sub2API 账号读取模型…</p>}
  {sync.isSuccess&&!sync.data.length&&<p className="text-xs text-muted-foreground">未返回可确认的模型，请尝试手动添加。</p>}
  {sync.error&&<Notice error title="模型同步失败">{sync.error.message}</Notice>}
  <Label>{mapping?"自定义模型映射":"自定义模型名称"}</Label>
  <div className="flex flex-wrap gap-2" onKeyDown={e=>{if(e.key==="Enter"&&!e.nativeEvent.isComposing){e.preventDefault();add()}}}>
   <Input className="min-w-32 flex-1" maxLength={200} placeholder={mapping?"请求模型":"模型名称"} value={from} onChange={e=>setFrom(e.target.value)}/>
   {mapping&&<Input className="min-w-32 flex-1" maxLength={200} placeholder="上游模型" value={to} onChange={e=>setTo(e.target.value)}/>}
   <Button type="button" onClick={add} disabled={!from.trim()||(mapping&&!to.trim())}><Plus size={14}/>添加</Button>
  </div>
  <p className="text-xs text-muted-foreground">模型白名单与映射共用 Sub2API 原生 model_mapping 配置。留空表示不额外限制；保存前不会修改托售模型或凭据。</p>
 </section>
}
function localDate(s:string){if(!s)return "";const d=new Date(s);return new Date(d.getTime()-d.getTimezoneOffset()*60000).toISOString().slice(0,16)}
function Form({settings,value,close,refresh}:{settings:Settings;value:Listing;close:()=>void;refresh:()=>void}){
 const [name,setName]=useState(settings.Name),[remark,setRemark]=useState(settings.Remark||"");
 const [models,setModels]=useState(settings.ModelMapping||{});
 const [concurrency,setConcurrency]=useState(String(settings.Concurrency)),[priority,setPriority]=useState(String(settings.Priority)),[load,setLoad]=useState(settings.LoadFactor==null?"":String(settings.LoadFactor));
 const [pause,setPause]=useState(settings.AutoPauseOnExpiry),[expiry,setExpiry]=useState(localDate(settings.ExpiresAt)),[warm,setWarm]=useState(settings.InterceptWarmup);
 const save=useMutation({mutationFn:()=>api<Settings>("center/update-settings",{ID:value.ID,Settings:{Name:name,Concurrency:Number(concurrency),Priority:Number(priority),LoadFactor:load?Number(load):null,ClearLoadFactor:!load&&settings.LoadFactor!=null,Remark:remark,AutoPauseOnExpiry:pause,ExpiresAt:expiry&&expiry!==localDate(settings.ExpiresAt)?new Date(expiry).toISOString():"",ClearExpiry:!expiry&&!!settings.ExpiresAt,ModelMapping:modelMappingPatch(settings.ModelMapping,models),InterceptWarmup:warm===settings.InterceptWarmup?undefined:warm}}),onSuccess:()=>{refresh();close()}});
 const toggle=useMutation({mutationFn:()=>api("center/"+(value.Active?"pause":"enable"),{ID:value.ID}),onSuccess:refresh});
 return <form className="grid gap-5" onSubmit={e=>{e.preventDefault();if(!save.isPending&&!toggle.isPending)save.mutate()}}>
  <div className="flex items-center gap-3 rounded-lg border bg-muted/30 p-3"><Server className="shrink-0 text-primary"/><div className="min-w-0"><strong className="text-sm">Sub2API · 映射账号 #{settings.UpstreamID}</strong><p className="break-all text-xs text-muted-foreground">{settings.MappedName||settings.Name} · {settings.Platform} / {settings.Type||"已绑定"}</p></div></div>
  <Label className="grid gap-2">名称<Input aria-label="名称" required maxLength={80} value={name} onChange={e=>setName(e.target.value)}/><span className="text-xs text-muted-foreground">映射账号名称自动保留当前会员前缀。</span></Label>
  <Label className="grid gap-2">备注<Textarea aria-label="备注" rows={3} maxLength={500} value={remark} onChange={e=>setRemark(e.target.value)}/></Label>
  <ModelEditor value={models} change={setModels} id={value.ID}/>
  <section className="grid gap-4 border-t pt-5">
   <h3 className="text-sm font-semibold">账号行为与调度</h3>
   <label className="flex items-center justify-between gap-3 text-sm">账号调度（立即生效）<Switch checked={value.Active} disabled={toggle.isPending||save.isPending} onCheckedChange={()=>toggle.mutate()}/></label>
   {toggle.error&&<Notice error title="调度修改失败">{toggle.error.message}</Notice>}
   <label className="flex items-center justify-between gap-3 text-sm">拦截预热请求<Switch checked={warm} onCheckedChange={setWarm}/></label>
   <div className="grid gap-3 sm:grid-cols-3">
    <Label className="grid gap-2">并发数<Input required type="number" min={1} max={100} value={concurrency} onChange={e=>setConcurrency(e.target.value)}/></Label>
    <Label className="grid gap-2">负载因子<Input type="number" min={1} max={100} value={load} placeholder="默认跟随并发数" onChange={e=>setLoad(e.target.value)}/></Label>
    <Label className="grid gap-2">优先级<Input required type="number" min={0} max={1000} value={priority} onChange={e=>setPriority(e.target.value)}/></Label>
   </div>
   <Label className="grid gap-2">过期时间<Input type="datetime-local" value={expiry} onChange={e=>setExpiry(e.target.value)}/><span className="text-xs text-muted-foreground">留空表示不过期。</span></Label>
   <label className="flex items-center justify-between gap-3 text-sm">过期自动暂停调度<Switch checked={pause} onCheckedChange={setPause}/></label>
   <Notice title="平台管理配置">账号计费倍率（{settings.RateMultiplier??"—"}×）、专属分组、代理、上游凭据及服务额度由平台管理，不在会员端开放。New API 托售价格仍在自己的内核卡片配置。</Notice>
  </section>
  {save.error&&<Notice error title="更新失败">{save.error.message}</Notice>}
  <div className="sticky bottom-0 flex justify-end gap-2 border-t bg-card py-3"><Button type="button" variant="outline" disabled={save.isPending} onClick={close}>取消</Button><Button disabled={save.isPending||toggle.isPending}>{save.isPending?"更新中…":"更新"}</Button></div>
 </form>
}
export function Sub2AccountEditor({owner,value,close,refresh}:{owner:number;value:Listing;close:()=>void;refresh:()=>void}){
 const cache=useQueryClient();
 const key=["member-account",owner,value.ID];
 const q=useQuery({queryKey:key,queryFn:()=>api<Settings>("center/account-settings",{ID:value.ID}),retry:false,staleTime:0,refetchOnWindowFocus:false});
 return <Panel title="编辑账号 · Sub2API" trigger={null} open onOpenChange={v=>{if(!v)close()}} className="w-[min(95vw,900px)]">
  {q.isFetching?<LoadingRows label="正在读取 Sub2API 映射账号…"/>:q.isError?<Notice error title="配置读取失败" retry={()=>q.refetch()}>{q.error.message}</Notice>:q.data&&<Form key={value.ID} settings={q.data} value={value} close={close} refresh={()=>{void cache.invalidateQueries({queryKey:key,refetchType:"none"});refresh()}}/>}
 </Panel>
}
