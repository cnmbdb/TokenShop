import {useState} from "react";
import {useMutation} from "@tanstack/react-query";
import {Button,Input,Label,Notice} from "./components/ui";
import {api} from "./identity";

export function ModelRules({provider,mode,protocol,canSync,value,change}:{
  provider:string;mode:string;protocol:string;canSync:boolean;value:Record<string,string>;
  change:(next:Record<string,string>)=>void;
}){
  const [map,setMap]=useState(false);
  const [from,setFrom]=useState("");
  const [to,setTo]=useState("");
  const sync=useMutation({
    mutationFn:(key:string)=>api<string[]>("center/models",{Provider:provider,Credentials:{api_key:key,account_mode:mode,api_protocol:protocol}}),
  });
  const entries=Object.entries(value);
  function add(){
    const source=from.trim();
    if(!source||(map&&!to.trim()))return;
    change({...value,[source]:map?to.trim():source});
    setFrom("");setTo("");
  }
  return <section className="grid min-w-0 gap-3">
    <Label>模型限制（{provider==="ollama_cloud"?"必选":"可选"}）</Label>
    <div className="grid grid-cols-2 gap-2">
      {["模型白名单","模型映射"].map((label,i)=><Button key={label} type="button" aria-pressed={map===!!i} variant={map===!!i?"default":"secondary"} onClick={()=>setMap(!!i)}>{label}</Button>)}
    </div>
    {entries.length>0&&<div className="grid max-h-64 gap-1.5 overflow-auto rounded-lg border p-2 sm:grid-cols-2">
      {entries.map(([source,target])=><button key={source} type="button" className="flex min-w-0 items-center justify-between gap-2 rounded bg-muted px-2 py-1 text-left text-xs" aria-label={"移除 "+source} onClick={()=>{const next={...value};delete next[source];change(next)}}>
        <span className="break-all">{source}{target!==source&&" → "+target}</span>×
      </button>)}
    </div>}
    <div className="flex flex-wrap gap-2">
      {canSync&&<Button type="button" variant="outline" disabled={sync.isPending} onClick={e=>{
        const key=String(new FormData(e.currentTarget.form!).get("api_key")||"").trim();
        if(!key){(e.currentTarget.form!.elements.namedItem("api_key") as HTMLInputElement).reportValidity();return}
        sync.mutate(key,{onSuccess:models=>change({...Object.fromEntries(models.map(m=>[m,m])),...value})});
      }}>{sync.isPending?"同步中…":"同步最新支持模型"}</Button>}
      <Button type="button" variant="outline" className="text-red-500" disabled={sync.isPending||!entries.length} onClick={()=>change({})}>清除所有模型</Button>
    </div>
    {sync.error&&<Notice error title="同步失败">{sync.error.message}</Notice>}
    <Label>{map?"添加映射":"自定义模型名称"}</Label>
    <div className="flex flex-wrap gap-2" onKeyDown={e=>{if(e.key==="Enter"&&!e.nativeEvent.isComposing){e.preventDefault();add()}}}>
      <Input className="min-w-32 flex-1" maxLength={150} value={from} onChange={e=>setFrom(e.target.value)} placeholder={map?"请求模型":"输入自定义模型名称"}/>
      {map&&<Input className="min-w-32 flex-1" maxLength={150} value={to} onChange={e=>setTo(e.target.value)} placeholder="上游模型"/>}
      <Button type="button" onClick={add} disabled={!from.trim()||(map&&!to.trim())}>{map?"添加映射":"填入"}</Button>
    </div>
    <p className="text-xs text-muted-foreground">已选择 {entries.length} 个模型，{provider==="ollama_cloud"?"至少选择一个可计费模型。":"留空不限制。"}白名单和映射共用上方列表。</p>
  </section>
}
