import {OpenAIOptions,defaults} from "./openai-settings";
import {Sales,SubmissionProgress,ConnectionStatus} from "./sales";
import {buildSaleChoice, type SaleMode, type SaleChoice} from "./sale-form";
import {ModelRules} from "./model-rules";
import { useState, useEffect, useRef } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  Plus,
  ArrowLeft,
  ArrowRight,
  Check,
  Link2,
  KeyRound,
  Cloud,
  Code2,
  Sparkles,
  Globe2,
  Bot,
  Shield,
  Orbit,
  Search,
  Waves,
  TerminalSquare,
  Server,
  RefreshCw,
  Wallet,
  CalendarDays,
  Clock,
  ChartNoAxesCombined,
  BadgeCheck,
  Trash2,
} from "lucide-react";
import {
  Tabs,
  TabsList,
  TabsTrigger,
  TabsContent,
  Badge,
  Button,
  Card,
  CardHeader,
  CardTitle,
  CardContent,
  CardDescription,
  Input,
  Label,
  Panel,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  Empty,
  Switch,
  LoadingRows, Notice,
  Separator,
} from "./components/ui";
import { api, AccountReviewRequired } from "./identity";

const labels = {
  active: "已启用",
  paused: "已暂停",
  checking: "待核对",
  pending: "等待授权",
  expired: "授权过期",
};
export const names: Record<string, string> = {
  openai: "OpenAI",
  anthropic: "Claude",
  gemini: "Gemini",
};
export const stages: Record<string, string> = {
  pause:"等待暂停",
  legacy: "旧版绑定",
  authorization: "等待授权",
  exchange: "授权验证",
  group: "创建分组",
  account: "绑定账号",
  identity: "创建服务账号",
  key: "生成分组密钥",
  channel: "创建渠道",
  ready: "已完成",
};
type Source = {
  Provider: string;
  Stage: string;
  GroupID: number;
  ChannelID: number;
  ID: number;
  Name: string;
  Status: keyof typeof labels;
  Created: string;
};
type ChannelRoutes = Record<string,Record<string,Record<string,string>>>;
type Center = {
  Routes?: ChannelRoutes;
  OllamaModels?:string[];
  Today: string;
  Yesterday: string;
  Total: string;
  Pending: string;
  Settled: string;
  Accounts: Source[];
  Enabled: boolean;
  Providers: Record<string, boolean>;
};
const metrics = [
  ["Today", "今日收益", CalendarDays],
  ["Yesterday", "昨日收益", Clock],
  ["Pending", "待结算", Wallet],
  ["Settled", "已结算", BadgeCheck],
  ["Total", "累计收益", ChartNoAxesCombined],
] as const;
function Earnings({ data }: { data: Center }) {
  return (
    <section className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="font-semibold">收益概览</h3>
        <span className="text-xs text-muted-foreground">
          USD · 上海时间 · 仅统计已入账分润
        </span>
      </div>
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-5">
        {metrics.map(([key, title, Icon]) => (
          <Card
            key={key}
            className="gap-3 py-4 last:col-span-2 lg:last:col-span-1"
          >
            <CardHeader className="flex items-center justify-between px-4">
              <CardDescription>{title}</CardDescription>
              <Icon size={17} className="text-muted-foreground" />
            </CardHeader>
            <CardContent className="break-all px-4 text-lg font-semibold tabular-nums">
              ${data[key] === "0" ? "0.00" : data[key]}
            </CardContent>
          </Card>
        ))}
      </div>
    </section>
  );
}
const platformOptions = [
  { id: "anthropic", title: "Anthropic", subtitle: "Claude", Icon: Sparkles },
  { id: "openai", title: "OpenAI", subtitle: "GPT", Icon: Code2 },
  { id: "gemini", title: "Gemini", subtitle: "Google AI", Icon: Cloud },
  { id: "antigravity", title: "Antigravity", subtitle: "Google", Icon: Globe2 },
  { id: "grok", title: "Grok", subtitle: "xAI", Icon: Bot },
  { id: "typesafe", title: "TypeSafe / Jev", subtitle: "代理平台", Icon: Shield },
  { id: "kimi", title: "Kimi", subtitle: "Moonshot", Icon: Orbit },
  { id: "zhipu", title: "Zhipu GLM", subtitle: "智谱", Icon: Sparkles },
  { id: "deepseek", title: "DeepSeek", subtitle: "DeepSeek", Icon: Search },
  { id: "minimax", title: "MiniMax", subtitle: "MiniMax", Icon: Waves },
  { id: "opencode_go", title: "OpenCode", subtitle: "OpenCode", Icon: TerminalSquare },
  { id: "command_code", title: "Command Code", subtitle: "Cohere", Icon: Code2 },
  { id: "cline", title: "Cline", subtitle: "Cline", Icon: Code2 },
  { id: "ollama_cloud", title: "Ollama", subtitle: "Ollama Cloud", Icon: Server },
] as const;
const providerTypes: Record<string, { id: string; title: string; subtitle: string }[]> = {
  ...Object.fromEntries(platformOptions.map(({id,title})=>[id,[
    ...(["anthropic","openai","gemini","grok","antigravity"].includes(id)?[{id:"oauth",title:id==="anthropic"?"Claude Code":title+" OAuth",subtitle:"OAuth"}]:[]),
    ...(id==="antigravity"?[]:id==="ollama_cloud"?[{id:"ollama_legacy",title:"Ollama Legacy",subtitle:"API Key"},{id:"ollama_credits",title:"Ollama Credits",subtitle:"API Key"}]:id==="opencode_go"?[{id:"zen",title:"Zen",subtitle:"API Key"},{id:"go",title:"Go",subtitle:"API Key"}]:
    ["kimi","zhipu","minimax","deepseek"].includes(id)?[{id:"payg",title:"按量付费",subtitle:"API Key"},...(id==="deepseek"?[]:[{id:"coding",title:"编程套餐",subtitle:"Coding Plan"}])]:
    [{id:"api_key",title:id==="anthropic"?"Claude Console":title+" API Key",subtitle:"API Key"}])
  ]])),
};
function localExpiry(months:number){
  const date=new Date();
  const day=date.getDate();
  date.setDate(1);
  date.setMonth(date.getMonth()+months);
  date.setDate(Math.min(day,new Date(date.getFullYear(),date.getMonth()+1,0).getDate()));
  return new Date(date.getTime()-date.getTimezoneOffset()*60000).toISOString().slice(0,16);
}

export function AddSource({ owner,onChanged, providers, routes={},ollamaModels=[] }: { owner:number;onChanged?:()=>void; ollamaModels?:string[];providers: Record<string, boolean>; routes?:ChannelRoutes }) {
  const [step, setStep] = useState(1);
  const scrollArea=useRef<HTMLDivElement>(null);
  useEffect(()=>{scrollArea.current?.scrollTo(0,0)},[step]);
  const [accountName, setAccountName] = useState("");
  const [remark, setRemark] = useState("");
  const [oauthUrl, setOauthUrl] = useState("");
  const [oauthCallback, setOauthCallback] = useState("");
  const [oauthDone, setOauthDone] = useState(false);
  const [provider, select] = useState<string>(platformOptions.find((p) => providers[p.id])?.id ?? "openai");
  const [accountType, setAccountType] = useState(providerTypes[provider][0].id);
  const authMethod = accountType==="oauth"?"oauth":"apikey";
  const channel=platformOptions.find(p=>p.id===provider)!.title;
  const [open,setOpen]=useState(false);
  const [method,setMethod]=useState(provider==="gemini"?"google_one":"oauth");
  const gemini = useQuery({
    queryKey:["center","gemini-capabilities"],
    queryFn:()=>api<{aiStudio:boolean;automatic:boolean}>("center/gemini-capabilities",{}),
    enabled:open && provider==="gemini" && authMethod==="oauth",
    retry:false,
    refetchOnWindowFocus:false,
  });
  const geminiOAuth=provider==="gemini"&&authMethod==="oauth";
  const needsClient=geminiOAuth&&(gemini.data?.automatic||method==="ai_studio")&&!gemini.data?.aiStudio;
  const waitingForClient=geminiOAuth&&method==="ai_studio"&&gemini.isFetching;
  const [protocol,setProtocol]=useState("adaptive");
  const endpoints=routes[provider]?.[accountType==="api_key"?"payg":accountType];
  const [project,setProject]=useState("");
  const [options,setOptions]=useState(defaults);
  const [saleMode,setSaleMode]=useState<SaleMode>("auto");
  const [saleModels,setSaleModels]=useState("");
  const [saleRate,setSaleRate]=useState("1");

  function resetSale(){setSaleMode("auto");setSaleModels("");setSaleRate("1")}
  const [advanced, setAdvanced] = useState(false);
  const [credentialError, setCredentialError] = useState("");
  const [mapping,setMapping]=useState<Record<string,string>>({});
  const start = useMutation({
    onSettled:onChanged,
    mutationFn: (input: Record<string, unknown>) => api<{ id: number;resource_id?:number }>("center/manual", input),
  });
  const oauth = useMutation({ mutationFn: (input: Record<string, unknown>) => api<{ url?: string;resource_id?:number }>("center/start", input), onSuccess:onChanged, onMutate:()=>{setOauthUrl("");setOauthCallback("");setCredentialError("")} });
  const oauthFinish = useMutation({ onSettled:onChanged, mutationFn: (input: Record<string, unknown>) => api("center/finish", input), onMutate: () => { setCredentialError(""); setOauthDone(false); }, onSuccess: () => setOauthDone(true) });
  const reviewError = [start.error,oauthFinish.error].find(error=>error instanceof AccountReviewRequired);
  const submitted=!!(reviewError||oauthDone||start.data);
  const submitBusy=start.isPending||oauthFinish.isPending;
  const resourceID=start.data?.resource_id||oauth.data?.resource_id;
  const busy=start.isPending||oauthFinish.isPending||oauth.isPending;
  const types = providerTypes[provider] ?? [{ id: "manual", title: names[provider] ?? provider, subtitle: "凭证" }];
  function resetAuth(){
    setOauthUrl("");setOauthDone(false);setOauthCallback("");setCredentialError("");
    oauth.reset();oauthFinish.reset();start.reset();
  }
  function defaultMapping(id:string):Record<string,string>{
    return id==="ollama_cloud"?Object.fromEntries(ollamaModels.map(m=>[m,m])):{};
  }
  const pickProvider = (id: string) => { if(id===provider)return;resetSale();setOptions(defaults);setMapping(defaultMapping(id));setProtocol("adaptive");select(id);setMethod(id==="gemini"?"google_one":"oauth");setProject(""); setAccountType(providerTypes[id]?.[0]?.id ?? "manual"); resetAuth(); start.reset(); };
  return (
    <Panel title="添加托售账号 · 双内核配置" className="flex flex-col overflow-hidden w-[min(95vw,896px)]" scrollContent open={open} onOpenChange={next=>{if(busy)return;resetSale();setOpen(next);setMethod(provider==="gemini"?"google_one":"oauth");setAccountName("");setRemark("");setAdvanced(false);setProject("");setOptions(defaults);setMapping(defaultMapping(provider));setStep(1);resetAuth()}} trigger={<Button size="sm"><Plus />添加托售账号</Button>}>
      <form className="flex min-h-0 flex-col" onSubmit={(e) => {
        e.preventDefault(); const d = new FormData(e.currentTarget);
        setCredentialError("");
        if(needsClient||waitingForClient||oauth.isPending||busy||submitted)return;
        if(!accountName.trim()){setCredentialError("请填写账号名称");return}
        let Sale: SaleChoice | undefined;
        try { Sale=buildSaleChoice(saleMode,saleModels,saleRate); }
        catch(error){setCredentialError((error as Error).message);return}
        const expires=String(d.get("expires_at")||"");
        const Settings={
          Remark:remark,Concurrency:Number(d.get("concurrency")||10),
          Priority:Number(d.get("priority")||1),LoadFactor:d.get("load_factor")?Number(d.get("load_factor")):null,
          ExpiresAt:expires?new Date(expires).toISOString():"",
          AutoPauseOnExpiry:d.has("auto_pause")
        };
        if(expires&&Date.parse(Settings.ExpiresAt)<=Date.now()){setCredentialError("请选择未来的过期时间");return}
        if(step===1 && authMethod==="oauth"){setStep(2);return}
        if (authMethod === "oauth") {
          if(!oauthUrl||!oauthCallback.trim()||oauthFinish.isPending)return;
          const authorization=new URL(oauthUrl);
          const state=authorization.searchParams.get("state");
          let code=oauthCallback.trim();
          if (/^https?:/i.test(code)){
            try {
              const callback=new URL(code);
              const expected=new URL(authorization.searchParams.get("redirect_uri")||"");
              if(callback.origin!==expected.origin||callback.pathname!==expected.pathname||callback.username||callback.password)throw Error();
              const q=callback.searchParams;
              if(q.getAll("code").length!==1||q.getAll("state").length!==1)throw Error();
              code=q.get("state")===state&&!q.has("error")?q.get("code")||"":"";
            }catch{code=""}
          }
          if(!state||!code||/\s/.test(code)){setCredentialError("回调与当前授权不匹配，请检查链接。");return}
          oauthFinish.mutate({ Name: accountName, Provider: provider, Code: code, State: state, Settings,OpenAI:provider==="openai"?options:undefined,ModelMapping:mapping }); return;
        }
        if(provider==="ollama_cloud"&&!Object.keys(mapping).length){setAdvanced(true);setCredentialError("Ollama Cloud 至少需要一个可计费模型");return}
        const credentials={monthly_credit_usd:accountType==="ollama_credits"?Number(d.get("monthly_credit_usd")):undefined,api_key:String(d.get("api_key")||"").trim(),account_mode:accountType,api_protocol:protocol};
        if(!credentials.api_key){setCredentialError("请输入 API Key");return}
        start.mutate({ Sale, Name: accountName, Remark: remark, Provider: provider, AccountType: accountType, AuthMethod: authMethod, Credentials: credentials, Settings,OpenAI:provider==="openai"?options:undefined,ModelMapping:mapping,
          ProxyURL: String(d.get("proxy_url") === "custom" ? d.get("proxy_custom_url") || "" : d.get("proxy_url") || ""), UpstreamID: String(d.get("upstream_id") || ""), Concurrency: Number(d.get("concurrency") || 10), LoadFactor: Number(d.get("load_factor") || 10), Priority: Number(d.get("priority") || 1), BillingMultiplier: Number(d.get("billing_multiplier") || 1), ExpiresAt: String(d.get("expires_at") || ""), AutoPauseOnExpiry: d.get("auto_pause") === "on", TemporaryUnavailable: d.get("temporary_unavailable") === "on", InterceptWarmup: d.get("intercept_warmup") === "on", TLSFingerprint: d.get("tls_fingerprint") === "on", SessionMasking: d.get("session_masking") === "on", CacheTTLOverride: d.get("cache_ttl") === "on", Quota5h: d.get("quota_5h") === "on", QuotaSession: d.get("quota_session") === "on", QuotaRPM: d.get("quota_rpm") === "on", QuotaUserRate: d.get("quota_user_rate") === "on", UserRateMode: String(d.get("user_rate_mode") || "off"), CustomRelayURL: String(d.get("relay_url") || ""), Groups: String(d.get("groups") || "") });
      }}>
        {submitted ? <div className="grid gap-3 overflow-y-auto p-6" role="status">
          {resourceID&&<SubmissionProgress owner={owner} resourceID={resourceID} submitting={false}/>}
          {reviewError ? <Notice title="提交待核对" error>{reviewError.message}</Notice> :
            <Notice title="已提交到 Sub2API">{saleMode==="auto"?"账号已绑定。请在渠道托售与定价中查看密钥生成、定价和上架进度。":saleMode==="off"?"账号已绑定，未开启托售。":"账号已绑定，托售状态请查看平台规则和账号列表。"}</Notice>}
        </div> : <div ref={scrollArea} className="grid min-w-0 grid-cols-1 gap-5 overflow-y-auto overscroll-contain px-3 py-5 sm:px-6">
          {authMethod==="oauth"&&<div className="flex items-center justify-center gap-2 text-sm"><span className="grid size-8 place-items-center rounded-full bg-teal-500 text-white">1</span>授权方式<span className="mx-2 h-px w-8 bg-border"/><span className={step===2?"grid size-8 place-items-center rounded-full bg-teal-500 text-white":"grid size-8 place-items-center rounded-full bg-muted"}>2</span>{channel} 账户授权</div>}
        <div className={step===1?"grid min-w-0 gap-5":"hidden"}>
          <div className="grid gap-2"><Label>账号名称</Label><Input name="name" value={accountName} onChange={(e) => setAccountName(e.target.value)} required maxLength={48} placeholder="请输入账号名称" disabled={start.isPending} /><span className="text-xs text-muted-foreground">系统会自动加上用户编号前缀。</span></div>
          <Label className="grid gap-2">备注<textarea name="remark" value={remark} onChange={(e) => setRemark(e.target.value)} rows={3} className="w-full rounded-md border border-input bg-transparent px-3 py-2 text-sm outline-none focus-visible:ring-2 focus-visible:ring-ring" placeholder="请输入备注（可选）" disabled={start.isPending} /><span className="text-xs text-muted-foreground">备注可选</span></Label>
          <fieldset className="min-w-0">
            <legend className="mb-2 text-sm font-medium">平台</legend>
            <div className="grid grid-cols-2 gap-1 rounded-lg bg-muted p-1 sm:grid-cols-12">
              {platformOptions.map(({ id, title, Icon }, index) => (
                <button
                  key={id}
                  type="button"
                  aria-pressed={provider === id}
                  onClick={() => pickProvider(id)}
                  className={`flex min-h-11 min-w-0 items-center gap-1.5 rounded-lg border border-transparent px-2 py-2 text-left text-xs font-semibold transition sm:justify-center sm:text-center
                    ${index < 6 ? "sm:col-span-4 md:col-span-2" : "sm:col-span-3"}
                    ${provider === id ? "border-primary bg-background text-primary shadow-sm" : "hover:bg-background/70"}`}
                >
                  <Icon className="shrink-0" size={15} />
                  <span className="min-w-0 whitespace-normal [overflow-wrap:anywhere]">{title}</span>
                  {provider === id && <Check className="ml-auto shrink-0 sm:ml-0" size={14} />}
                </button>
              ))}
            </div>
          </fieldset>
          <div className="grid gap-2"><Label>账号类型</Label><div className="grid gap-2 sm:grid-cols-4">{types.map((t) => <button type="button" key={t.id} aria-pressed={accountType===t.id} onClick={() => {if(t.id===accountType)return;resetAuth();setOptions(defaults);setMapping(defaultMapping(provider));setProtocol("adaptive");setAccountType(t.id)}} className={`group min-h-20 rounded-xl border p-3 text-left transition ${accountType === t.id ? "border-primary bg-primary/10 shadow-sm ring-1 ring-primary" : "hover:border-primary/50 hover:bg-muted/60"}`}><span className={`mb-2 grid size-7 place-items-center rounded-lg ${accountType === t.id ? "bg-primary text-primary-foreground" : "bg-muted text-muted-foreground"}`}><Sparkles size={14} /></span><strong className="block text-sm">{t.title}</strong><span className="text-xs text-muted-foreground">{t.subtitle}</span></button>)}</div></div>
          {authMethod==="oauth" && (provider==="anthropic"||provider==="gemini") && (
            <fieldset className="grid gap-3">
              <legend className="mb-2 text-sm font-medium">添加方式</legend>
              <div className="flex flex-wrap gap-4">
                {(provider==="anthropic" ? [["oauth","OAuth"],["setup-token","Setup Token（长期有效）"]] :
                  gemini.data?.automatic ? [["oauth","AI Studio"]] : [["google_one","Google One"],["code_assist","Code Assist"],["ai_studio","AI Studio（自定义客户端）"]]
                ).map(([id,title])=><label className="flex cursor-pointer items-center gap-2 text-sm" key={id}>
                  <input type="radio" name="method" value={id} checked={geminiOAuth&&gemini.data?.automatic?id==="oauth":method===id} onChange={()=>{resetAuth();setMethod(id)}}/>{title}
                </label>)}
              </div>
              {geminiOAuth&&gemini.isFetching&&<p role="status" className="text-xs text-muted-foreground">正在检查 Gemini 授权配置…</p>}
              {geminiOAuth&&(needsClient||gemini.isError)&&!gemini.isFetching&&
                <div role="alert" className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-amber-500/40 bg-amber-500/10 p-3 text-sm">
                  <span>{gemini.isError?gemini.error.message:gemini.data?.automatic?"请管理员配置 Gemini 客户端和自动开通参数。":"Sub2API 尚未启用 AI Studio OAuth。可切换至 Google One、Code Assist 或 Gemini API Key。"}</span>
                  <Button type="button" size="sm" variant="outline" onClick={()=>gemini.refetch()}>重新检查</Button>
                </div>}
              {geminiOAuth&&!gemini.data?.automatic&&method==="code_assist"&&<Label className="grid gap-2">GCP 项目 ID<Input value={project} onChange={e=>setProject(e.target.value)} placeholder="留空自动检测"/></Label>}
            </fieldset>
          )}
          {accountType==="ollama_credits"&&<Label className="grid gap-2">每月额度（USD）<Input name="monthly_credit_usd" required type="number" min="0.01" step="0.01" defaultValue={60}/></Label>}
          {endpoints && <fieldset className="grid min-w-0 gap-3">
            <legend className="mb-2 text-sm font-medium">API 协议</legend>
            <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
              {Object.entries({adaptive:"自适应",anthropic:"Anthropic",chat_completions:"Chat Completions",responses:"Responses"})
                .filter(([id])=>id==="adaptive"||endpoints[id])
                .map(([id,title])=><button key={id} type="button" aria-pressed={protocol===id}
                  onClick={()=>setProtocol(id)}
                  className="min-h-11 rounded-lg border p-2 text-sm hover:bg-muted aria-pressed:border-primary aria-pressed:bg-primary/10 aria-pressed:text-primary">{title}</button>)}
            </div>
            {Object.entries(endpoints).filter(([id])=>protocol==="adaptive"||protocol===id).map(([id,url])=>
              <Label className="grid min-w-0 gap-1" key={id}>{id==="chat_completions"?"Chat Completions":id==="anthropic"?"Anthropic":"Responses"} 地址
                <Input readOnly value={url} className="font-mono text-xs"/>
              </Label>)}
          </fieldset>}
          {authMethod==="apikey" && <Label key={provider+accountType} className="grid gap-2">{channel} API Key<Input type="password" autoComplete="off" required name="api_key" placeholder="请输入 API Key"/></Label>}
          <fieldset className="grid min-w-0 gap-3 rounded-xl border bg-muted/20 p-4">
            <legend className="px-1 text-sm font-semibold">New API 内核 · 托售配置</legend>
            <div className="flex flex-wrap gap-4">
              {([["auto","直接配置双内核"],["inherit","跟随平台规则"],["off","仅绑定 Sub2API"]] as const).map(([id,title])=>
                <label key={id} className="flex items-center gap-2 text-sm">
                  <input type="radio" name="sale-mode" checked={saleMode===id} onChange={()=>setSaleMode(id)}/>{title}
                </label>)}
            </div>
            {saleMode==="auto"&&<>
              <Label className="grid gap-2">托售模型<Input required value={saleModels} onChange={e=>setSaleModels(e.target.value)} placeholder="多个模型用英文逗号分隔"/></Label>
              <Label className="grid gap-2">New API 基准价倍率<Input required type="number" min="0.01" max="100" step="0.0001" value={saleRate} onChange={e=>setSaleRate(e.target.value)}/></Label>
              <p className="text-xs leading-5 text-muted-foreground">由 Sub2API 生成专属密钥，自动创建 New API 渠道。开启平台自动 CL 准入时无需人工审核渠道；否则需管理员准入。余额和定价检查通过后上架。1 倍为基准价。</p>
            </>}
          </fieldset>
          <div className="grid gap-4 rounded-xl border bg-muted/20 p-4"><div className="border-b pb-3"><strong>账号行为</strong><p className="text-xs text-muted-foreground">提交后同步到 Sub2API 的调度控制</p></div>{[["temporary_unavailable", "临时不可调度", "当错误码与关键词同时匹配时，按规则暂停账号或模型"], ["intercept_warmup", "拦截预热请求", "启用后，标题生成等预热请求将返回 mock 响应，不消耗上游 token"], ["tls_fingerprint", "TLS 指纹模拟", "模拟 Node.js/Claude Code 客户端的 TLS 指纹"], ["session_masking", "会话 ID 伪装", "启用后将在 15 分钟内固定 metadata.user_id 中的 session ID"], ["cache_ttl", "缓存 TTL 强制替换", "将所有缓存创建 token 强制按指定的 TTL 类型计费"]].map(([id, title, desc]) => <label key={id} className="flex items-center justify-between gap-4"><span><strong className="block text-sm">{title}</strong><span className="text-xs text-muted-foreground">{desc}</span></span><Switch name={id} aria-label={title} /></label>)}<div className="mt-1 rounded-lg border bg-background p-3"><strong className="block text-sm">配额控制</strong><span className="text-xs text-muted-foreground">配置费用窗口、会话限制、客户端亲和等调度控制。</span>{[["quota_5h", "5h 窗口费用控制", "限制账号在 5 小时窗口内的费用使用"], ["quota_session", "会话数量控制", "限制同时活跃的会话数量"], ["quota_rpm", "RPM 限制", "限制每分钟请求数量，保护上游账号"], ["quota_user_rate", "用户消息限速", "对用户消息施加发送限制，避免触发上游 RPM 限制"]].map(([id, title, desc]) => <label key={id} className="mt-3 flex items-center justify-between gap-4"><span><strong className="block text-sm">{title}</strong><span className="text-xs text-muted-foreground">{desc}</span></span><Switch name={id} aria-label={title} /></label>)}<div className="mt-3 flex flex-wrap gap-2"><span className="self-center text-xs text-muted-foreground">用户消息限速：</span>{[["off", "关闭"], ["soft", "软性限速"], ["serial", "串行队列"]].map(([id, title]) => <label key={id} className="cursor-pointer"><input className="sr-only peer" type="radio" name="user_rate_mode" value={id} defaultChecked={id === "off"} /><span className="inline-flex rounded-md border px-3 py-1.5 text-xs peer-checked:border-primary peer-checked:bg-primary/10">{title}</span></label>)}</div></div></div>
          <Button type="button" onClick={() => setAdvanced((v) => !v)} variant="outline">{advanced ? "收起高级配置" : "展开高级配置"}</Button>
          <div className={advanced?"grid min-w-0 gap-5 rounded-xl border bg-muted/20 p-4":"hidden"}><ModelRules key={provider+accountType} provider={provider} mode={accountType} protocol={protocol} canSync={authMethod==="apikey"} value={mapping} change={setMapping}/><div className="grid gap-2"><Label>代理</Label><select name="proxy_url" className="h-9 rounded-md border border-input bg-transparent px-3 text-sm"><option value="">无代理</option><option value="custom">自定义代理地址</option></select><Input name="proxy_custom_url" placeholder="自定义代理地址（可选）" /><span className="text-xs text-muted-foreground">正在寻找合适的代理 IP？可在 Sub2API 中配置代理池。</span></div>{provider==="openai"&&<OpenAIOptions value={options} change={setOptions} oauth={authMethod==="oauth"}/>}<div className="grid gap-3 sm:grid-cols-2"><Label className="grid gap-1.5">上游 ID<Input name="upstream_id" placeholder="留空不记录" /></Label><Label className="grid gap-1.5">并发数<Input name="concurrency" type="number" min={1} defaultValue={10} /></Label><Label className="grid gap-1.5">负载因子<Input name="load_factor" type="number" min={1} step={1} placeholder="默认跟随并发数" /></Label><Label className="grid gap-1.5">优先级<Input name="priority" type="number" min={0} defaultValue={1} /><span className="text-xs text-muted-foreground">数值越小越优先使用</span></Label><Label className="grid gap-1.5">账号计费倍率<Input name="billing_multiplier" type="number" min={0} step="0.01" defaultValue={1} /><span className="text-xs text-muted-foreground">0 表示不计费</span></Label><Label className="grid gap-1.5">自定义转发地址<Input name="relay_url" placeholder="可选中继服务地址" /></Label></div><Label className="grid gap-1.5">分组（可填多个 ID，用逗号分隔）<Input name="groups" placeholder="例如 2,3" /></Label><Label className="grid gap-1.5">过期时间<Input name="expires_at" type="datetime-local" /><span className="text-xs text-muted-foreground">留空表示不过期，按浏览器本地时区解释。</span></Label><div className="flex gap-2"><Button type="button" size="sm" variant="outline" onClick={(e) => { const f=(e.currentTarget.form?.elements.namedItem("expires_at") as HTMLInputElement); if(f) f.value=localExpiry(1); }}>1 个月</Button><Button type="button" size="sm" variant="outline" onClick={(e) => { const f=(e.currentTarget.form?.elements.namedItem("expires_at") as HTMLInputElement); if(f) f.value=localExpiry(12); }}>1 年</Button></div><label className="flex items-center justify-between"><span><strong>过期自动暂停调度</strong><span className="block text-xs text-muted-foreground">账号过期后自动暂停</span></span><Switch name="auto_pause" defaultChecked aria-label="过期自动暂停调度" /></label></div>
        </div>{step===2 && <div className="grid gap-5 rounded-xl border border-border bg-card p-5 text-foreground"><div className="flex items-center gap-3"><span className="grid size-12 place-items-center rounded-lg bg-primary text-primary-foreground"><Link2 size={24} /></span><div><h3 className="text-xl font-semibold">{channel} 账户授权</h3><p className="mt-1 text-sm text-muted-foreground">Authorization Method</p></div></div><p className="text-sm text-muted-foreground">请按照以下步骤完成 {channel} 账户的授权：</p><section className="grid gap-4 rounded-lg border border-border bg-muted/20 p-4"><div className="flex items-center gap-3 text-sm font-medium"><span className="grid size-7 place-items-center rounded-full bg-primary text-primary-foreground">1</span>点击下方按钮生成授权链接</div><Button type="button" className="h-10 w-fit px-4" onClick={() => {
            try {
              const Sale=buildSaleChoice(saleMode,saleModels,saleRate);
              oauth.mutate({ Sale, Name: accountName.trim(), Provider: provider, AuthMethod: geminiOAuth&&gemini.data?.automatic?"oauth":method, ProjectID: !gemini.data?.automatic&&method==="code_assist"?project.trim():"" },{onSuccess:v=>setOauthUrl(v.url??"")});
            } catch(error){setCredentialError((error as Error).message)}
          }} disabled={needsClient||waitingForClient||oauthDone||oauthFinish.isPending||oauth.isPending || !accountName}><Link2 size={20} />{oauth.isPending ? "生成中…" : "生成授权链接"}</Button>{oauthUrl && <a className="break-all text-blue-300 underline" href={oauthUrl} target="_blank" rel="noreferrer">在新标签页打开授权链接</a>}</section><section className="grid gap-3 rounded-lg border border-border bg-muted/20 p-4"><div className="flex items-center gap-3 text-sm font-medium"><span className="grid size-7 place-items-center rounded-full bg-primary text-primary-foreground">2</span>在浏览器中打开链接并完成授权</div><p className="text-sm text-muted-foreground">请在新标签页中打开授权链接，登录您的 {channel} 账户并授权。</p><div className="rounded-lg border border-amber-500/40 bg-amber-500/10 p-4 text-sm text-amber-800 dark:text-amber-200">{provider==="anthropic"?"授权后复制 Claude 页面显示的授权码，返回此处填写。":"请复制授权后的完整回调地址。若本地回调页面无法打开，仍可复制浏览器地址栏中的链接。"}</div></section><section className="grid gap-3 rounded-lg border border-border bg-muted/20 p-4"><div className="flex items-center gap-3 text-sm font-medium"><span className="grid size-7 place-items-center rounded-full bg-primary text-primary-foreground">3</span>输入授权链接或 Code</div><p className="text-sm text-muted-foreground">粘贴本次授权返回的完整链接或一次性授权码。</p><Label className="grid gap-2 text-sm"><span className="flex items-center gap-2"><KeyRound size={20} />授权链接或 Code</span><textarea value={oauthCallback} onChange={(e) => setOauthCallback(e.target.value)} rows={4} className="w-full rounded-md border border-input bg-background px-3 py-2 font-mono text-sm text-foreground" placeholder="粘贴完整回调 URL，或直接输入 Code" /></Label></section></div>}
        {credentialError && <Notice title="请检查输入" error>{credentialError}</Notice>}
        {oauth.error && <Notice title="生成授权链接失败" error>{oauth.error.message}</Notice>}
        {oauthFinish.error && <Notice title="授权提交失败" error>{oauthFinish.error.message}</Notice>}
        {start.error && <Notice title="提交失败" error>{start.error.message}</Notice>}
        </div>}
        {submitBusy&&<div className="shrink-0 max-h-[40dvh] overflow-y-auto border-t px-3 py-3 sm:px-6"><SubmissionProgress owner={owner} resourceID={resourceID} submitting/></div>}
        <footer className="flex shrink-0 justify-end gap-3 border-t px-6 py-4">
          <Button type="button" variant="outline" disabled={busy} onClick={()=>{
            if(step===2&&!submitted){resetAuth();setStep(1)}
            else setOpen(false)
          }}>{submitted?"关闭":step===2?"返回":"取消"}</Button>
          {!submitted&&<Button type="submit" disabled={needsClient||waitingForClient||busy||(step===2&&(!oauthUrl||!oauthCallback.trim()||oauth.isPending))}>
            {busy?"提交中…":authMethod==="apikey"?"添加账号":step===1?"下一步":"完成授权"}
          </Button>}
        </footer>
      </form>
    </Panel>
  );
}
export function SupplierCenter({ id, name }: { id: number; name: string }) {
  const [notice, setNotice] = useState("");
  const [section,setSection]=useState("overview");
  const cache=useQueryClient();
  const q = useQuery({
    queryKey: ["center", id],
    queryFn: () => api<Center>("center"),
    refetchInterval: 30000,
    retry: false,
  });
  function refreshCenter(){
    void q.refetch();
    void cache.invalidateQueries({queryKey:["sales",id]});
    void cache.invalidateQueries({queryKey:["sale-connections"]});
  }
  const change = useMutation({
    mutationFn: ({ action, body }: { action: string; body: unknown }) =>
      api("center/" + action, body),
    onSettled: refreshCenter,
    onSuccess: (_, v) =>
      setNotice(
        v.action === "finish" ? "授权成功，请在账号列表和渠道托售中查看当前状态。" : "",
      ),
  });
  useEffect(() => {
    const p = new URLSearchParams(location.search);
    if (!p.has("state") || (!p.has("code") && !p.has("error"))) return;
    history.replaceState(null, "", location.pathname);
    setSection("compute");
    if (p.has("error")) setNotice("未完成授权，可取消等待中的申请。");
    else
      change.mutate({
        action: "finish",
        body: { State: p.get("state"), Code: p.get("code") },
      });
  }, []);
  if (q.isPending) return <LoadingRows label="正在读取供应商中心…" />;
  if (q.isError)
    return <Notice title="无法加载供应商中心" error retry={() => q.refetch()}>{q.error.message}</Notice>;
  const data = q.data;
  return (
    <div className="grid min-w-0 gap-5">
      <Separator />
      <header className="flex items-center justify-between gap-3">
        <div>
          <h2 className="text-xl font-semibold">供应商中心</h2>
          <p className="break-all text-muted-foreground">
            {name} · #{id}
          </p>
        </div>
        <Button
          size="sm"
          variant="outline"
          disabled={q.isFetching}
          onClick={refreshCenter}
        >
          <RefreshCw />
          刷新
        </Button>
      </header>
      {(notice || change.error || change.isPending) && (
        <Notice title={change.isPending ? "正在处理账号操作…" : change.error ? "账号操作未完成" : "授权状态"}
          error={!!change.error && !change.isPending}>
          {!change.isPending && (change.error?.message || notice)}
        </Notice>
      )}
      <Tabs value={section} onValueChange={setSection} className="min-w-0 gap-5">
        <TabsList aria-label="会员中心导航" className="grid h-12! w-full grid-cols-4 justify-start gap-0.5 rounded-xl bg-muted/80 p-1 sm:flex sm:w-fit">
          {[["overview","收益概览"],["sales","托售账号"],["rules","自动托售"],["compute","算力账号"]].map(([value,label])=>
            <TabsTrigger key={value} value={value} className="h-10 min-w-0 rounded-lg px-1.5 text-xs font-medium sm:px-5 sm:text-sm data-[state=active]:border-border/80">{label}</TabsTrigger>
          )}
        </TabsList>
        <TabsContent value="overview" className="min-w-0 space-y-6">
          <Earnings data={data} />
          <section className="space-y-3">
            <h3 className="font-semibold">内核连接</h3>
            <ConnectionStatus />
          </section>
        </TabsContent>
        <TabsContent value="sales" className="min-w-0">
          <Sales owner={id} platforms={platformOptions} section="list" onAccountChanged={refreshCenter} addAccount={<AddSource owner={id} onChanged={refreshCenter} ollamaModels={data.OllamaModels} routes={data.Routes} providers={data.Providers ?? { openai: data.Enabled }} />} />
        </TabsContent>
        <TabsContent value="rules" className="min-w-0">
          <Sales owner={id} platforms={platformOptions} section="rules" onAccountChanged={refreshCenter} />
        </TabsContent>
        <TabsContent value="compute" className="min-w-0">
      <Card className="min-w-0 gap-4">
        <CardHeader className="flex flex-wrap items-center justify-between gap-3">
          <CardTitle>算力账号 · {data.Accounts.length}</CardTitle>
        </CardHeader>
        <CardContent className="grid min-w-0 gap-3">
          <CardDescription>
            供应商开关与平台准入共同控制
            派单。独立渠道通过健康检查后联动启用，暂停不会撤销授权。
          </CardDescription>
          {data.Accounts.length === 0 ? (
            <Empty description="前往托售账号添加账号，选择平台并完成授权。" action={<Button variant="outline" onClick={()=>setSection("sales")}>前往托售账号</Button>}>暂无算力账号</Empty>
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  {["账号", "状态", "分组与渠道", "添加时间", "操作"].map(
                    (t) => (
                      <TableHead key={t}>{t}</TableHead>
                    ),
                  )}
                </TableRow>
              </TableHeader>
              <TableBody>
                {data.Accounts.map((v) => (
                  <TableRow key={v.ID} id={"supplier-resource-"+v.ID} tabIndex={-1}>
                    <TableCell>
                      {v.Name}
                      <p className="text-xs text-muted-foreground">
                        {names[v.Provider] ?? "OpenAI"} · #{v.ID}
                      </p>
                    </TableCell>
                    <TableCell>
                      <Badge
                        tone={
                          v.Status === "active"
                            ? "success"
                            : v.Status === "paused"
                              ? "neutral"
                              : "warning"
                        }
                      >
                        {labels[v.Status]}
                      </Badge>
                    </TableCell>
                    <TableCell>
                      {v.ChannelID ? (
                        <>
                          <div>分组 #{v.GroupID}</div>
                          <span className="text-xs text-muted-foreground">
                            渠道 #{v.ChannelID}
                          </span>
                        </>
                      ) : (
                        <span>
                          {v.Stage === "ready"
                            ? (v.GroupID ? "仅绑定分组" : "未分组")
                            : (stages[v.Stage] ?? "—")}
                        </span>
                      )}
                    </TableCell>
                    <TableCell>
                      {new Date(v.Created).toLocaleString()}
                    </TableCell>
                    <TableCell>
                      {v.Status === "pending" || v.Status === "expired" ? (
                        <Button
                          size="sm"
                          variant="outline"
                          disabled={change.isPending}
                          onClick={() =>
                            change.mutate({
                              action: "cancel",
                              body: { ID: v.ID },
                            })
                          }
                        >
                          取消申请
                        </Button>
                      ) : v.Status==="checking"&&v.Stage==="pause" ? (
                        <Button size="sm" variant="outline" disabled={change.isPending} onClick={()=>change.mutate({action:"retry-pause",body:{ID:v.ID}})}>重试暂停</Button>
                      ) : v.Status === "checking" ? (
                        "联系管理员"
                      ) : (
                        <div className="flex items-center gap-2">
                          <Switch
                            aria-label={v.Name}
                            checked={v.Status === "active"}
                            disabled={change.isPending}
                            onCheckedChange={(on) =>
                              change.mutate({
                                action: on ? "enable" : "pause",
                                body: { ID: v.ID },
                              })
                            }
                          />
                          <Button
                            size="icon-sm"
                            variant="ghost"
                            className="text-destructive hover:bg-destructive/10 hover:text-destructive"
                            aria-label={`删除 ${v.Name}`}
                            disabled={change.isPending}
                            onClick={() => {
                              if (window.confirm(`确定删除算力账号“${v.Name}”吗？此操作会同步删除 Sub2API 账号。`))
                                change.mutate({ action: "delete", body: { ID: v.ID } });
                            }}
                          >
                            <Trash2 size={16} />
                          </Button>
                        </div>
                      )}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </CardContent>
      </Card>
        </TabsContent>
      </Tabs>
    </div>
  );
}
