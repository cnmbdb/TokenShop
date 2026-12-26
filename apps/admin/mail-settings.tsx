import { useState } from "react";
import { useQuery, useMutation } from "@tanstack/react-query";
import { Mail, Send, RefreshCw, ShieldCheck, KeyRound } from "lucide-react";
import { api } from "./identity";
import { Badge, Button, Card, CardHeader, CardContent, CardTitle, CardDescription, Input, Label, Switch, Notice, LoadingRows, PageTitle, Table, TableHeader, TableRow, TableHead, TableBody, TableCell, Empty } from "./components/ui";
type Settings={Provider:string;Enabled:boolean;RequireRegistration:boolean;LoginNotices:boolean;SenderName:string;SenderEmail:string;Configured:boolean;KeyConfigured:boolean;KeySource:string;EncryptionReady:boolean};
type Entry={ID:string;Recipient:string;Purpose:string;Status:"queued"|"accepted"|"failed";Attempts:number;CreatedAt:string;FinishedAt:string|null;ProviderID:string;ErrorCode:string};
const purpose:Record<string,string>={test:"测试邮件",register:"会员注册",reset:"找回密码",verify:"验证邮箱",login:"登录安全提醒"};
const errorLabels:Record<string,string>={http_400:"请求参数无效",http_401:"API Key 无效",http_403:"权限不足或发件域名未验证",http_422:"发件参数不合法或域名未验证",http_429:"Resend 限流，稍后重试",network:"连接超时或网络失败",expired:"邮件已过期",disabled:"邮件服务已关闭",superseded:"验证码已被新请求替换",invalid_payload:"无法读取加密内容",invalid_response:"Resend 响应无效"};
const describeError=(code:string)=>errorLabels[code]||(code.startsWith("http_")?"Resend HTTP "+code.slice(5):code);
const statuses={queued:["等待发送","warning"],accepted:["Resend 已受理","success"],failed:["发送失败","danger"]} as const;
function Editor({value,reload}:{value:Settings;reload:()=>void}){
 const [form,setForm]=useState(value);
 const [key,setKey]=useState("");
 const [clear,setClear]=useState(false);
 const save=useMutation({mutationFn:()=>api("mail/settings",{Enabled:form.Enabled,RequireRegistration:form.RequireRegistration,LoginNotices:form.LoginNotices,SenderName:form.SenderName,SenderEmail:form.SenderEmail,APIKey:key,ClearKey:clear}),onSuccess:()=>{setKey("");setClear(false);reload();}});
 return <form className="grid gap-5" onSubmit={e=>{e.preventDefault();save.mutate();}}>
  <Card className="gap-5">
   <CardHeader><CardTitle className="flex items-center gap-2"><Mail size={18}/>发送驱动</CardTitle><CardDescription>通过 HTTPS 调用 Resend，无需 SMTP 端口或额外容器。</CardDescription></CardHeader>
   <CardContent className="grid gap-5">
    <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border p-4"><div><div className="font-semibold">Resend API</div><div className="text-sm text-muted-foreground">HTTPS · api.resend.com</div></div><Badge tone={value.Configured?"success":"warning"}>{value.Configured?"已配置":"待配置"}</Badge></div>
    {!value.EncryptionReady&&<Notice title="尚未配置加密密钥">请在 TokenShop 服务变量中配置 32 字节十六进制 MAIL_ENCRYPTION_KEY，再保存 Resend 密钥。</Notice>}
    <div className="grid gap-4 sm:grid-cols-2"><label className="grid gap-2"><Label asChild><span>发件人名称</span></Label><Input value={form.SenderName} onChange={e=>setForm({...form,SenderName:e.target.value})} maxLength={100}/></label>
    <label className="grid gap-2"><Label asChild><span>发件人邮箱</span></Label><Input type="email" required value={form.SenderEmail} onChange={e=>setForm({...form,SenderEmail:e.target.value})} placeholder="noreply@your-domain.com"/></label></div>
    <label className="grid gap-2"><Label asChild><span><KeyRound className="mr-1 inline size-4"/>Resend API Key</span></Label><Input type="password" autoComplete="new-password" value={key} disabled={!value.EncryptionReady||clear} onChange={e=>setKey(e.target.value)} placeholder={value.KeyConfigured?"已配置 · 留空保留":"re_..."} /><span className="text-xs text-muted-foreground">密钥仅保存在服务端，页面不会回显。建议使用仅限发送权限的密钥；发件域名需先在 Resend 验证。</span></label>
    {value.KeySource==="environment"&&<Badge>使用环境变量 RESEND_API_KEY</Badge>}
    {value.KeySource==="database"&&<label className="flex gap-2 text-sm"><input type="checkbox" checked={clear} onChange={e=>{setClear(e.target.checked);setKey("");}}/>删除已保存密钥（若设有环境变量则回退使用）</label>}
   </CardContent>
  </Card>
  <Card className="gap-5"><CardHeader><CardTitle className="flex items-center gap-2"><ShieldCheck size={18}/>账号邮件策略</CardTitle><CardDescription>开启后按设置发送事务邮件；已有账号登录不受影响。</CardDescription></CardHeader>
   <CardContent className="grid gap-4">
    {([{key:"Enabled",title:"启用邮件服务",description:"关闭后暂停账号邮件，新注册无需验证。"},
       {key:"RequireRegistration",title:"注册邮箱验证",description:"新会员必须输入 6 位验证码，10 分钟内有效。"},
       {key:"LoginNotices",title:"登录安全提醒",description:"仅向已验证邮箱发送密码登录提醒，30 分钟内去重。"}] as const).map(item=><div key={item.key} className="flex items-center justify-between gap-4 border-b pb-4 last:border-0 last:pb-0"><div><div id={"mail-"+item.key} className="font-medium">{item.title}</div><p className="text-sm text-muted-foreground">{item.description}</p></div><Switch aria-labelledby={"mail-"+item.key} checked={form[item.key]} disabled={item.key!=="Enabled"&&!form.Enabled} onCheckedChange={v=>setForm({...form,[item.key]:v})}/></div>)}
    <p className="text-sm text-muted-foreground">已验证邮箱的普通会员可以找回密码；未验证的已有会员可在「我的账号」中验证邮箱。管理员保持原有安全恢复流程。</p>
    {save.error&&<Notice error title="保存失败">{save.error.message}</Notice>}{save.isSuccess&&<Notice title="已保存"/>}
    <Button className="w-full sm:w-fit" disabled={save.isPending}>{save.isPending?"正在保存…":"保存配置"}</Button>
   </CardContent>
  </Card>
 </form>
}
export function MailSettings(){
 const q=useQuery({queryKey:["mail-settings"],queryFn:()=>api<Settings>("mail/settings"),retry:false});
 const logs=useQuery({queryKey:["mail-logs"],queryFn:()=>api<Entry[]>("mail/logs"),retry:false,refetchInterval:4000});
 const [email,setEmail]=useState("");
 const test=useMutation({mutationFn:()=>api<{ID:string;Status:string}>("mail/test",{Email:email}),onSuccess:()=>logs.refetch()});
 if(q.isPending)return <LoadingRows label="正在加载邮件设置…"/>;
 if(q.isError)return <Notice error title="无法读取邮件设置" retry={()=>q.refetch()}>{q.error.message}</Notice>;
 const sent=logs.data?.find(x=>x.ID===test.data?.ID);
 return <>
  <PageTitle title="邮件设置" description="管理事务邮件发送、账号验证及发送记录。"/>
  <div className="grid gap-5 xl:grid-cols-[minmax(0,1.3fr)_minmax(0,1fr)]">
   <Editor key={JSON.stringify(q.data)} value={q.data} reload={()=>q.refetch()}/>
   <Card className="h-fit gap-4"><CardHeader><CardTitle className="flex items-center gap-2"><Send size={18}/>测试发信</CardTitle><CardDescription>使用最近保存的配置向指定邮箱发送测试邮件。Resend 受理不代表已送达收件箱。</CardDescription></CardHeader><CardContent><form className="grid gap-4" onSubmit={e=>{e.preventDefault();test.mutate();}}>
    <label className="grid gap-2"><Label asChild><span>测试收件邮箱</span></Label><Input value={email} onChange={e=>setEmail(e.target.value)} type="email" required placeholder="name@example.com"/></label>
    <Button disabled={!q.data.Configured||test.isPending}>{test.isPending?"正在提交…":"发送测试邮件"}</Button>
    {test.error&&<Notice error title="发送请求失败">{test.error.message}</Notice>}
    {test.isSuccess&&<Notice title={sent?statuses[sent.Status][0]:"已加入发送队列"} error={sent?.Status==="failed"}>{sent?.ErrorCode?describeError(sent.ErrorCode):"请查看下方发送记录。"}</Notice>}
   </form></CardContent></Card>
  </div>
  <Card className="min-w-0"><CardHeader className="flex items-center justify-between gap-3"><div className="grid gap-2"><CardTitle>发送记录</CardTitle><CardDescription>最近 100 条 · 自动刷新 · 记录保留 30 天，不保存明文验证码。</CardDescription></div><Button variant="outline" size="sm" onClick={()=>logs.refetch()} disabled={logs.isFetching}><RefreshCw size={16}/>刷新</Button></CardHeader><CardContent className="overflow-x-auto">
  {logs.isPending?<LoadingRows/>:logs.error?<Notice error title="记录加载失败" retry={()=>logs.refetch()}>{logs.error.message}</Notice>:!logs.data?.length?<Empty description="测试或账号邮件入队后将在这里显示。">暂无发送记录</Empty>:<Table><TableHeader><TableRow><TableHead>收件人</TableHead><TableHead>用途</TableHead><TableHead>状态</TableHead><TableHead>尝试</TableHead><TableHead>创建时间</TableHead><TableHead>说明</TableHead></TableRow></TableHeader><TableBody>{logs.data.map(v=><TableRow key={v.ID}><TableCell className="max-w-52 truncate" title={v.Recipient}>{v.Recipient}</TableCell><TableCell>{purpose[v.Purpose]||v.Purpose}</TableCell><TableCell><Badge tone={statuses[v.Status][1]}>{statuses[v.Status][0]}</Badge></TableCell><TableCell>{v.Attempts}</TableCell><TableCell>{new Date(v.CreatedAt).toLocaleString("zh-CN")}</TableCell><TableCell className="max-w-48 truncate text-xs text-muted-foreground" title={v.ErrorCode||v.ProviderID}>{v.ErrorCode?describeError(v.ErrorCode):v.ProviderID||"—"}</TableCell></TableRow>)}</TableBody></Table>}
  </CardContent></Card>
 </>
}
