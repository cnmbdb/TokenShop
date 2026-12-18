import { useState, useEffect } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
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
import { api } from "./identity";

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
type Center = {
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
  { id: "opencode", title: "OpenCode", subtitle: "OpenCode", Icon: TerminalSquare },
  { id: "command", title: "Command Code", subtitle: "Cohere", Icon: Code2 },
  { id: "cline", title: "Cline", subtitle: "Cline", Icon: Code2 },
  { id: "ollama", title: "Ollama", subtitle: "本地模型", Icon: Server },
] as const;
const providerTypes: Record<string, { id: string; title: string; subtitle: string }[]> = {
  anthropic: [
    { id: "claude_oauth", title: "Claude Code", subtitle: "OAuth / Setup Token" },
    { id: "claude_console", title: "Claude Console", subtitle: "API Key" },
    { id: "bedrock", title: "AWS Bedrock", subtitle: "SigV4 / API Key" },
    { id: "vertex", title: "Agent Platform (Vertex)", subtitle: "Service Account" },
  ],
  openai: [{ id: "oauth", title: "OpenAI OAuth", subtitle: "OAuth" }, { id: "api_key", title: "OpenAI API Key", subtitle: "API Key" }],
  gemini: [{ id: "oauth", title: "Gemini OAuth", subtitle: "OAuth" }, { id: "api_key", title: "Gemini API Key", subtitle: "API Key" }],
};
function AddSource({ providers }: { providers: Record<string, boolean> }) {
  const [step, setStep] = useState(1);
  const [accountName, setAccountName] = useState("");
  const [remark, setRemark] = useState("");
  const [oauthUrl, setOauthUrl] = useState("");
  const [oauthCallback, setOauthCallback] = useState("");
  const [oauthMode, setOauthMode] = useState("manual");
  const [oauthDone, setOauthDone] = useState(false);
  const [provider, select] = useState<string>(platformOptions.find((p) => providers[p.id])?.id ?? "openai");
  const [accountType, setAccountType] = useState("oauth");
  const [authMethod, setAuthMethod] = useState("oauth");
  const [advanced, setAdvanced] = useState(false);
  const [credentialError, setCredentialError] = useState("");
  const [modelTab, setModelTab] = useState("allowlist");
  const [selectedModels, setSelectedModels] = useState(["gpt-5.2", "gpt-5.2-chat-latest", "gpt-5.2-pro"]);
  const enabled = true;
  const start = useMutation({
    mutationFn: (input: Record<string, unknown>) => api<{ id: number }>("center/manual", input),
  });
  const oauth = useMutation({ mutationFn: (input: Record<string, unknown>) => api<{ url?: string }>("center/start", input), onSuccess: (v) => setOauthUrl(v.url ?? "") });
  const oauthFinish = useMutation({ mutationFn: (input: Record<string, unknown>) => api("center/finish", input), onMutate: () => { setCredentialError(""); setOauthDone(false); }, onSuccess: () => setOauthDone(true) });
  const types = providerTypes[provider] ?? [{ id: "manual", title: names[provider] ?? provider, subtitle: "凭证" }];
  const pickProvider = (id: string) => { select(id); setAccountType(providerTypes[id]?.[0]?.id ?? "manual"); setAuthMethod("oauth"); start.reset(); };
  return (
    <Panel title="添加算力账号" className="w-[min(95vw,960px)]" trigger={<Button size="sm"><Plus />添加账号</Button>}>
      <form className="grid gap-4" onSubmit={(e) => {
        e.preventDefault(); const d = new FormData(e.currentTarget);
        setCredentialError("");
        if (authMethod === "oauth") {
          let code = oauthCallback.trim(), state = "";
          try { const u = new URL(code); state = u.searchParams.get("state") || ""; code = u.searchParams.get("code") || code; } catch {}
          if (!code || !state) { setCredentialError("请先完成授权，并粘贴带有 code 和 state 的回调链接。"); return; }
          oauthFinish.mutate({ Name: accountName, Provider: provider, Code: code, State: state }); return;
        }
        let credentials: unknown; try { credentials = JSON.parse(String(d.get("credentials") || "{}")); } catch { setCredentialError("请输入有效的 JSON 凭证数据，再提交到 Sub2API。"); return; }
        start.mutate({ Name: accountName, Remark: remark, Provider: provider, AccountType: accountType, AuthMethod: authMethod, Credentials: credentials,
          ProxyURL: String(d.get("proxy_url") === "custom" ? d.get("proxy_custom_url") || "" : d.get("proxy_url") || ""), UpstreamID: String(d.get("upstream_id") || ""), Concurrency: Number(d.get("concurrency") || 10), LoadFactor: Number(d.get("load_factor") || 10), Priority: Number(d.get("priority") || 1), BillingMultiplier: Number(d.get("billing_multiplier") || 1), ExpiresAt: String(d.get("expires_at") || ""), AutoPauseOnExpiry: d.get("auto_pause") === "on", TemporaryUnavailable: d.get("temporary_unavailable") === "on", InterceptWarmup: d.get("intercept_warmup") === "on", TLSFingerprint: d.get("tls_fingerprint") === "on", SessionMasking: d.get("session_masking") === "on", CacheTTLOverride: d.get("cache_ttl") === "on", Quota5h: d.get("quota_5h") === "on", QuotaSession: d.get("quota_session") === "on", QuotaRPM: d.get("quota_rpm") === "on", QuotaUserRate: d.get("quota_user_rate") === "on", UserRateMode: String(d.get("user_rate_mode") || "off"), CustomRelayURL: String(d.get("relay_url") || ""), Groups: String(d.get("groups") || "") });
      }}>
        <div className="flex items-center justify-center gap-3 text-sm"><div className={`flex items-center gap-2 ${step === 1 ? "font-semibold text-primary" : "text-muted-foreground"}`}><span className="grid size-7 place-items-center rounded-full bg-primary text-primary-foreground">1</span>授权方式</div><div className="h-px w-16 bg-border" /><div className={`flex items-center gap-2 ${step === 2 ? "font-semibold text-primary" : "text-muted-foreground"}`}><span className={`grid size-7 place-items-center rounded-full ${step === 2 ? "bg-primary text-primary-foreground" : "bg-muted"}`}>{step === 2 ? <Check size={15} /> : "2"}</span>{names[provider] ?? provider} 账号授权</div></div>
        {step === 1 ? <>
          <div className="grid gap-2"><Label>账号名称</Label><Input name="name" value={accountName} onChange={(e) => setAccountName(e.target.value)} required maxLength={48} placeholder="请输入账号名称" disabled={!enabled} /><span className="text-xs text-muted-foreground">系统会自动加上用户编号前缀。</span></div>
          <Label className="grid gap-2">备注<textarea name="remark" value={remark} onChange={(e) => setRemark(e.target.value)} rows={3} className="w-full rounded-md border border-input bg-transparent px-3 py-2 text-sm outline-none focus-visible:ring-2 focus-visible:ring-ring" placeholder="请输入备注（可选）" disabled={!enabled} /><span className="text-xs text-muted-foreground">备注可选</span></Label>
          <div className="grid gap-2"><Label>平台</Label><div className="grid gap-1 rounded-xl bg-muted/60 p-1">{[platformOptions.slice(0, 6), platformOptions.slice(6, 10), platformOptions.slice(10)].map((row, rowIndex) => <div key={rowIndex} className={`grid gap-1 ${rowIndex === 0 ? "grid-cols-6" : "grid-cols-4"}`}>{row.map(({ id, title, Icon }) => <button type="button" key={id} onClick={() => pickProvider(id)} className={`flex min-h-11 items-center justify-center gap-1 rounded-lg border border-transparent px-2 py-2 text-center text-xs transition ${provider === id ? "border-primary bg-background shadow-sm" : "hover:bg-background/70"}`}><Icon size={15} /><span className="truncate"><strong className="block truncate text-xs">{title}</strong></span>{provider === id && <Check className="text-primary" size={14} />}</button>)}</div>)}</div></div>
          <div className="grid gap-2"><Label>账号类型</Label><div className="grid gap-2 sm:grid-cols-4">{types.map((t) => <button type="button" key={t.id} onClick={() => setAccountType(t.id)} className={`group min-h-20 rounded-xl border p-3 text-left transition ${accountType === t.id ? "border-primary bg-primary/10 shadow-sm ring-1 ring-primary" : "hover:border-primary/50 hover:bg-muted/60"}`}><span className={`mb-2 grid size-7 place-items-center rounded-lg ${accountType === t.id ? "bg-primary text-primary-foreground" : "bg-muted text-muted-foreground"}`}><Sparkles size={14} /></span><strong className="block text-sm">{t.title}</strong><span className="text-xs text-muted-foreground">{t.subtitle}</span></button>)}</div></div>
          <div className="grid gap-2"><Label>添加方式</Label><div className="flex flex-wrap gap-2">{[["oauth", "OAuth"], ["setup_token", "Setup Token（长期有效）"]].map(([id, title]) => <button type="button" key={id} onClick={() => setAuthMethod(id)} className={`rounded-lg border px-4 py-2.5 text-sm transition ${authMethod === id ? "border-primary bg-primary/10 text-primary shadow-sm" : "hover:border-primary/50 hover:bg-muted/60"}`}>{authMethod === id && <Check className="mr-1 inline size-4" />}{title}</button>)}</div></div>
          <div className="grid gap-4 rounded-xl border bg-muted/20 p-4"><div className="border-b pb-3"><strong>账号行为</strong><p className="text-xs text-muted-foreground">提交后同步到 Sub2API 的调度控制</p></div>{[["temporary_unavailable", "临时不可调度", "当错误码与关键词同时匹配时，按规则暂停账号或模型"], ["intercept_warmup", "拦截预热请求", "启用后，标题生成等预热请求将返回 mock 响应，不消耗上游 token"], ["tls_fingerprint", "TLS 指纹模拟", "模拟 Node.js/Claude Code 客户端的 TLS 指纹"], ["session_masking", "会话 ID 伪装", "启用后将在 15 分钟内固定 metadata.user_id 中的 session ID"], ["cache_ttl", "缓存 TTL 强制替换", "将所有缓存创建 token 强制按指定的 TTL 类型计费"]].map(([id, title, desc]) => <label key={id} className="flex items-center justify-between gap-4"><span><strong className="block text-sm">{title}</strong><span className="text-xs text-muted-foreground">{desc}</span></span><Switch name={id} aria-label={title} /></label>)}<div className="mt-1 rounded-lg border bg-background p-3"><strong className="block text-sm">配额控制</strong><span className="text-xs text-muted-foreground">配置费用窗口、会话限制、客户端亲和等调度控制。</span>{[["quota_5h", "5h 窗口费用控制", "限制账号在 5 小时窗口内的费用使用"], ["quota_session", "会话数量控制", "限制同时活跃的会话数量"], ["quota_rpm", "RPM 限制", "限制每分钟请求数量，保护上游账号"], ["quota_user_rate", "用户消息限速", "对用户消息施加发送限制，避免触发上游 RPM 限制"]].map(([id, title, desc]) => <label key={id} className="mt-3 flex items-center justify-between gap-4"><span><strong className="block text-sm">{title}</strong><span className="text-xs text-muted-foreground">{desc}</span></span><Switch name={id} aria-label={title} /></label>)}<div className="mt-3 flex flex-wrap gap-2"><span className="self-center text-xs text-muted-foreground">用户消息限速：</span>{[["off", "关闭"], ["soft", "软性限速"], ["serial", "串行队列"]].map(([id, title]) => <label key={id} className="cursor-pointer"><input className="sr-only peer" type="radio" name="user_rate_mode" value={id} defaultChecked={id === "off"} /><span className="inline-flex rounded-md border px-3 py-1.5 text-xs peer-checked:border-primary peer-checked:bg-primary/10">{title}</span></label>)}</div></div></div>
          <Button type="button" onClick={() => setAdvanced((v) => !v)} variant="outline">{advanced ? "收起高级配置" : "展开高级配置"}</Button>
          {advanced && <div className="grid gap-5 rounded-xl border bg-muted/20 p-4"><section className="grid gap-3"><div><strong className="text-base">模型限制（可选）</strong><p className="text-xs text-muted-foreground">限制此账号可调度的模型，并支持模型映射。</p></div><div className="grid grid-cols-2 gap-1 rounded-lg bg-muted p-1"><button type="button" onClick={() => setModelTab("allowlist")} className={`rounded-md px-3 py-2 text-sm ${modelTab === "allowlist" ? "bg-background text-primary shadow-sm" : "text-muted-foreground"}`}>模型白名单</button><button type="button" onClick={() => setModelTab("mapping")} className={`rounded-md px-3 py-2 text-sm ${modelTab === "mapping" ? "bg-background text-primary shadow-sm" : "text-muted-foreground"}`}>模型映射</button></div>{modelTab === "allowlist" ? <><div className="grid max-h-52 grid-cols-1 gap-2 overflow-y-auto rounded-lg border p-2 sm:grid-cols-2">{["gpt-5.2","gpt-5.2-chat-latest","gpt-5.2-pro","gpt-5.6","gpt-6","gpt-6.3-astra","gpt-5.4-mini","codex-auto-review"].map((m) => <button type="button" key={m} onClick={() => setSelectedModels((v) => v.includes(m) ? v.filter((x) => x !== m) : [...v, m])} className={`flex items-center justify-between rounded-md px-3 py-2 text-left text-sm ${selectedModels.includes(m) ? "bg-primary/10 text-primary" : "bg-muted/60 text-muted-foreground"}`}><span>{m}</span><span>{selectedModels.includes(m) ? "✓" : "＋"}</span></button>)}</div><div className="flex flex-wrap gap-2"><Button type="button" size="sm" variant="outline">同步最新支持模型</Button><Button type="button" size="sm" variant="outline">清除所有模型</Button></div><p className="text-xs text-muted-foreground">已选择 {selectedModels.length} 个模型</p></> : <Label className="grid gap-1.5">自定义模型名称<Input placeholder="输入模型名称后添加映射" /><Button type="button" variant="outline">＋ 添加映射</Button></Label>}</section><div className="grid gap-2"><Label>代理</Label><select name="proxy_url" className="h-9 rounded-md border border-input bg-transparent px-3 text-sm"><option value="">无代理</option><option value="custom">自定义代理地址</option></select><Input name="proxy_custom_url" placeholder="自定义代理地址（可选）" /><span className="text-xs text-muted-foreground">正在寻找合适的代理 IP？可在 Sub2API 中配置代理池。</span></div><div className="grid gap-3 border-t pt-4 sm:grid-cols-2"><Label className="grid gap-1.5">Codex 视频读取桥接<select name="video_read" className="h-10 rounded-md border border-input bg-background px-3 text-sm"><option>跟随渠道 / 全局</option><option>开启</option><option>关闭</option></select></Label><Label className="grid gap-1.5">Codex 指纹收敛<select name="fingerprint" className="h-10 rounded-md border border-input bg-background px-3 text-sm"><option>关闭（透传，默认）</option><option>开启</option></select></Label><Label className="grid gap-1.5">Compact 模式<select name="compact_mode" className="h-10 rounded-md border border-input bg-background px-3 text-sm"><option>自动</option><option>强制开启</option><option>强制关闭</option></select></Label><Label className="grid gap-1.5">生图尺寸档位<select name="image_size" className="h-10 rounded-md border border-input bg-background px-3 text-sm"><option>1K / 2K / 4K</option><option>仅 1K</option><option>仅 2K</option><option>仅 4K</option></select></Label></div><div className="grid gap-3 sm:grid-cols-2"><Label className="grid gap-1.5">上游 ID<Input name="upstream_id" placeholder="留空不记录" /></Label><Label className="grid gap-1.5">并发数<Input name="concurrency" type="number" min={1} defaultValue={10} /></Label><Label className="grid gap-1.5">负载因子<Input name="load_factor" type="number" min={0} step="0.1" defaultValue={10} /></Label><Label className="grid gap-1.5">优先级<Input name="priority" type="number" min={0} defaultValue={1} /><span className="text-xs text-muted-foreground">数值越小越优先使用</span></Label><Label className="grid gap-1.5">账号计费倍率<Input name="billing_multiplier" type="number" min={0} step="0.01" defaultValue={1} /><span className="text-xs text-muted-foreground">0 表示不计费</span></Label><Label className="grid gap-1.5">自定义转发地址<Input name="relay_url" placeholder="可选中继服务地址" /></Label></div><Label className="grid gap-1.5">分组（可填多个 ID，用逗号分隔）<Input name="groups" placeholder="例如 2,3" /></Label><Label className="grid gap-1.5">过期时间<Input name="expires_at" type="datetime-local" /><span className="text-xs text-muted-foreground">留空表示不过期，按浏览器本地时区解释。</span></Label><div className="flex gap-2"><Button type="button" size="sm" variant="outline" onClick={(e) => { const f=(e.currentTarget.form?.elements.namedItem("expires_at") as HTMLInputElement); if(f) f.value=new Date(Date.now()+30*864e5).toISOString().slice(0,16); }}>1 个月</Button><Button type="button" size="sm" variant="outline" onClick={(e) => { const f=(e.currentTarget.form?.elements.namedItem("expires_at") as HTMLInputElement); if(f) f.value=new Date(Date.now()+365*864e5).toISOString().slice(0,16); }}>1 年</Button></div><label className="flex items-center justify-between"><span><strong>过期自动暂停调度</strong><span className="block text-xs text-muted-foreground">账号过期后自动暂停</span></span><Switch name="auto_pause" defaultChecked aria-label="过期自动暂停调度" /></label></div>}
        </> : authMethod === "oauth" ? <div className="grid gap-5 rounded-xl border border-border bg-card p-5 text-foreground"><div className="flex items-center gap-3"><span className="grid size-12 place-items-center rounded-lg bg-primary text-primary-foreground"><Link2 size={24} /></span><div><h3 className="text-xl font-semibold">{names[provider] ?? provider} 账户授权</h3><p className="mt-1 text-sm text-muted-foreground">Authorization Method</p></div></div><div className="flex flex-wrap gap-x-5 gap-y-2 text-sm">{[["manual", "手动授权"], ["rt", "手动输入 RT"], ["mobile_rt", "手动输入 Mobile RT"], ["auth_json", "Codex OAuth auth.json / AT 导入"], ["identity", "Agent Identity auth.json"], ["pat", "Codex Personal Access Token"]].map(([id, title]) => <label key={id} className="flex cursor-pointer items-center gap-2"><input type="radio" name="oauth_mode" value={id} checked={oauthMode === id} onChange={() => setOauthMode(id)} className="size-4 accent-blue-400" />{title}</label>)}</div><p className="text-sm text-muted-foreground">请按照以下步骤完成 {names[provider] ?? provider} 账户的授权：</p><section className="grid gap-4 rounded-lg border border-border bg-muted/20 p-4"><div className="flex items-center gap-3 text-sm font-medium"><span className="grid size-7 place-items-center rounded-full bg-primary text-primary-foreground">1</span>点击下方按钮生成授权链接</div><Button type="button" className="h-10 w-fit px-4" onClick={() => oauth.mutate({ Name: accountName, Provider: provider })} disabled={oauth.isPending || !accountName}><Link2 size={20} />{oauth.isPending ? "生成中…" : "生成授权链接"}</Button>{oauthUrl && <a className="break-all text-blue-300 underline" href={oauthUrl} target="_blank" rel="noreferrer">在新标签页打开授权链接</a>}</section><section className="grid gap-3 rounded-lg border border-border bg-muted/20 p-4"><div className="flex items-center gap-3 text-sm font-medium"><span className="grid size-7 place-items-center rounded-full bg-primary text-primary-foreground">2</span>在浏览器中打开链接并完成授权</div><p className="text-sm text-muted-foreground">请在新标签页中打开授权链接，登录您的 {names[provider] ?? provider} 账户并授权。</p><div className="rounded-lg border border-amber-500/40 bg-amber-500/10 p-4 text-sm text-amber-800 dark:text-amber-200">重要提示：授权后页面可能会加载较长时间，请耐心等待。当浏览器地址栏变为 <code>http://localhost...</code> 开头时，表示授权已完成。</div></section><section className="grid gap-3 rounded-lg border border-border bg-muted/20 p-4"><div className="flex items-center gap-3 text-sm font-medium"><span className="grid size-7 place-items-center rounded-full bg-primary text-primary-foreground">3</span>输入授权链接或 Code</div><p className="text-sm text-muted-foreground">授权完成后，当页面地址变为 <code>http://localhost:xxx/auth/callback?code=...</code> 时：</p><Label className="grid gap-2 text-sm"><span className="flex items-center gap-2"><KeyRound size={20} />授权链接或 Code</span><textarea value={oauthCallback} onChange={(e) => setOauthCallback(e.target.value)} rows={4} className="w-full rounded-md border border-input bg-background px-3 py-2 font-mono text-sm text-foreground" placeholder="粘贴完整回调 URL，或直接输入 Code" /></Label></section></div> : <><div className="rounded-lg bg-muted/50 p-3 text-sm"><strong>{names[provider] ?? provider}</strong><span className="ml-2 text-muted-foreground">请粘贴对应账号类型的凭证数据。</span></div><Label className="grid gap-2">Sub2API 凭证 JSON<textarea name="credentials" required rows={10} spellCheck={false} className="min-h-44 w-full rounded-md border border-input bg-transparent px-3 py-2 font-mono text-xs outline-none focus-visible:ring-2 focus-visible:ring-ring" placeholder={'{"access_token":"…","refresh_token":"…","expires_at":"…"}'} disabled={!enabled} /></Label><p className="text-sm text-muted-foreground">凭证不会保存到 TokenShop，只会通过管理员接口提交到 Sub2API。</p></>}
        {credentialError && <Notice title="授权失败" error>{credentialError}</Notice>}{oauth.error && <Notice title="授权链接失败" error>{oauth.error.message}</Notice>}{oauthFinish.error && !oauthDone && <Notice title="授权提交失败" error>{oauthFinish.error.message}</Notice>}{oauthDone && <Notice title="授权已提交">账号已同步到 Sub2API，当前处于暂停状态，请在审核后启用。</Notice>}{start.error && <Notice title="提交失败" error>{start.error.message}</Notice>}{start.data && <Notice title="已提交到 Sub2API">账号已创建并暂停，等待后台核对后启用。</Notice>}
        <div className="sticky bottom-0 z-20 -mx-5 mt-1 flex min-h-16 shrink-0 justify-end gap-2 border-t bg-card px-5 py-4"><Button type="button" variant="outline" onClick={() => step === 2 ? setStep(1) : document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }))} disabled={start.isPending || oauthFinish.isPending}>{step === 2 ? <><ArrowLeft size={16} />上一步</> : "取消"}</Button>{step === 1 ? <Button type="button" onClick={() => setStep(2)} disabled={!enabled}><ArrowRight size={16} />下一步</Button> : <Button disabled={!enabled || start.isPending || oauthFinish.isPending || oauthDone}>{oauthFinish.isPending || start.isPending ? "提交中…" : oauthDone ? "已提交" : authMethod === "oauth" ? "完成授权" : "提交到 Sub2API"}</Button>}</div>
      </form>
    </Panel>
  );
}
export function SupplierCenter({ id, name }: { id: number; name: string }) {
  const [notice, setNotice] = useState("");
  const q = useQuery({
    queryKey: ["center", id],
    queryFn: () => api<Center>("center"),
    refetchInterval: 30000,
    retry: false,
  });
  const change = useMutation({
    mutationFn: ({ action, body }: { action: string; body: unknown }) =>
      api("center/" + action, body),
    onSettled: () => q.refetch(),
    onSuccess: (_, v) =>
      setNotice(
        v.action === "finish" ? "授权成功，账号已暂停，请核对后启用。" : "",
      ),
  });
  useEffect(() => {
    const p = new URLSearchParams(location.search);
    if (!p.has("state") || (!p.has("code") && !p.has("error"))) return;
    history.replaceState(null, "", location.pathname);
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
    <div className="grid min-w-0 gap-6">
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
          onClick={() => q.refetch()}
        >
          <RefreshCw />
          刷新
        </Button>
      </header>
      <Earnings data={data} />
      <Card className="min-w-0 gap-4">
        <CardHeader className="flex flex-wrap items-center justify-between gap-3">
          <CardTitle>算力账号 · {data.Accounts.length}</CardTitle>
          <AddSource providers={data.Providers ?? { openai: data.Enabled }} />
        </CardHeader>
        <CardContent className="grid min-w-0 gap-3">
          <CardDescription>
            供应商开关与平台准入共同控制
            派单。独立渠道通过健康检查后联动启用，暂停不会撤销授权。
          </CardDescription>
          {(notice || change.error || change.isPending) && (
            <Notice title={change.isPending ? "正在处理授权…" : change.error ? "账号操作未完成" : "授权状态"}
              error={!!change.error && !change.isPending}>
              {!change.isPending && (change.error?.message || notice)}
            </Notice>
          )}
          {data.Accounts.length === 0 ? (
            <Empty description="使用右上方的添加入口，选择可用平台并完成授权。">暂无算力账号</Empty>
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
                  <TableRow key={v.ID}>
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
                            ? "仅绑定分组"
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
    </div>
  );
}
