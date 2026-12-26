import { useState, useEffect } from 'react';
import { useQuery, useMutation } from '@tanstack/react-query';
import { ArrowDown, ArrowUp, Plus, Trash2 } from 'lucide-react';
import { api } from './identity';
import { Badge, Button, Card, Input, LoadingRows, Notice, PageTitle, Switch } from './components/ui';
type Item={Title:string;URL:string;Enabled:boolean;NewTab:boolean;LoginOnly:boolean};
type Config={Enabled:boolean;Items:Item[];Revision:number};
type Info={Config:Config;ProxyURL:string;ShopURL:string;ScriptOrigin:string;ScriptURL:string};
export function ExtensionSettings(){
 const q=useQuery({queryKey:['newapi-navigation'],queryFn:()=>api<Info>('extensions/newapi-navigation'),retry:false});
 const [draft,setDraft]=useState<Config|null>(null);
 useEffect(()=>{if(q.data)setDraft(structuredClone(q.data.Config));},[q.data]);
 const save=useMutation({mutationFn:(c:Config)=>api('extensions/newapi-navigation',c),onSuccess:()=>q.refetch()});
 const update=(i:number,patch:Partial<Item>)=>setDraft(c=>c?{...c,Items:c.Items.map((v,n)=>n===i?{...v,...patch}:v)}:c);
 const move=(i:number,n:number)=>setDraft(c=>{if(!c)return c;const items=[...c.Items];[items[i],items[n]]=[items[n],items[i]];return {...c,Items:items};});
 return <><PageTitle title="插件管理" description="仅扩展 TokenShop，New API 保留官方镜像。"/>
 {q.isPending?<LoadingRows label="正在加载插件…"/>:q.isError?<Notice error title="无法读取插件配置" retry={()=>q.refetch()}>{q.error.message}</Notice>:draft&&<Card className="p-5 gap-4">
 <div className="flex flex-wrap items-center justify-between gap-4"><div><h2 className="text-lg font-semibold">New API 导航扩展</h2><p className="text-sm text-muted-foreground">前台顶部导航与 New API Root 后台配置共用本设置。</p></div><div className="flex items-center gap-2"><Badge tone={q.data.ScriptURL||q.data.ProxyURL?'success':'warning'}>{q.data.ScriptURL?'脚本入口已配置':q.data.ProxyURL?'备用代理已配置':'待配置脚本入口'}</Badge><Switch aria-label="启用导航扩展" checked={draft.Enabled} onCheckedChange={v=>setDraft(c=>c?{...c,Enabled:v}:c)}/></div></div>
 {!q.data.ScriptURL&&!q.data.ProxyURL&&<Notice title="配置 New API 脚本加载">先给 TokenShop 设置 NEW_API_SCRIPT_ORIGIN 为 New API 的现有公网地址，再在 New API 容器设置 UMAMI_SCRIPT_URL 与 UMAMI_WEBSITE_ID；无需新增域名或网页代理。</Notice>}
 {q.data.ScriptURL&&<div className="grid gap-2 rounded-lg border p-3 text-sm"><p className="font-medium">官方脚本加载（无需代理）</p><p className="text-muted-foreground">将以下环境变量设在 New API 容器中。若已配置 Umami 网站统计，请不要直接覆盖。</p><label className="grid gap-1">UMAMI_SCRIPT_URL<Input readOnly value={q.data.ScriptURL}/></label><label className="grid gap-1">UMAMI_WEBSITE_ID<Input readOnly value="tokenshop-navigation"/></label><p className="text-muted-foreground">脚本加载后，启停和菜单修改均在此管理。此状态表示 TokenShop 已配置，不代表 New API 已加载。</p></div>}
 {(q.data.ScriptOrigin||q.data.ProxyURL)&&<a href={(q.data.ScriptOrigin||q.data.ProxyURL)+'/system-settings/site/header-navigation'} target="_blank" rel="noreferrer" className="text-sm text-primary hover:underline">打开 New API 顶部导航设置 ↗</a>}
 <div className="grid gap-3">{draft.Items.map((v,i)=><div key={i} className="grid gap-3 rounded-lg border p-3 lg:grid-cols-[1fr_2fr_auto]">
 <label className="grid gap-1 text-sm">菜单名称<Input maxLength={40} value={v.Title} onChange={e=>update(i,{Title:e.target.value})}/></label>
 <label className="grid gap-1 text-sm">跳转 URL<Input type="url" maxLength={2048} value={v.URL} onChange={e=>update(i,{URL:e.target.value})}/></label>
 <div className="flex flex-wrap gap-2 items-end"><Button size="icon" variant="outline" disabled={i===0} aria-label="上移" onClick={()=>move(i,i-1)}><ArrowUp/></Button><Button size="icon" variant="outline" disabled={i===draft.Items.length-1} aria-label="下移" onClick={()=>move(i,i+1)}><ArrowDown/></Button><Button size="icon" variant="outline" aria-label="移除" onClick={()=>setDraft(c=>c?{...c,Items:c.Items.filter((_,n)=>n!==i)}:c)}><Trash2/></Button></div>
 <div className="flex flex-wrap items-center gap-4 lg:col-span-3 text-sm">{([['Enabled','启用'],['NewTab','新窗口'],['LoginOnly','登录后显示']] as const).map(([key,title])=><label key={key} className="flex items-center gap-2"><Switch checked={v[key]} onCheckedChange={checked=>update(i,{[key]:checked})}/>{title}</label>)}</div>
 </div>)}</div>
 <div className="flex flex-wrap gap-2"><Button variant="outline" disabled={draft.Items.length>=12} onClick={()=>setDraft(c=>c?{...c,Items:[...c.Items,{Title:'',URL:'',Enabled:true,NewTab:false,LoginOnly:false}]}:c)}><Plus/>添加菜单</Button><Button disabled={save.isPending} onClick={()=>save.mutate(draft)}>{save.isPending?'正在保存…':'保存配置'}</Button><Button variant="ghost" onClick={()=>{save.reset();q.refetch();}}>刷新</Button></div>
 {save.isSuccess&&<Notice title="配置已保存">New API 页面刷新后生效。</Notice>}{save.error&&<Notice error title="保存失败">{save.error.message}</Notice>}
 </Card>}</>;
}
