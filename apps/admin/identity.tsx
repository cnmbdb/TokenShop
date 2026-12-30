import { Suppliers } from "./suppliers";
import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import { useQuery, useQueryClient, useMutation } from "@tanstack/react-query";
import { UserRound, Plus, LogOut, ExternalLink, RefreshCw, Link2, Trash2 } from "lucide-react";
import { BrandMark } from "./components/brand-mark";
import {
  Badge,
  Button,
  Card,
  Empty,
  Input, Textarea,
  Avatar, AvatarFallback,
  DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel,
  DropdownMenuSeparator, DropdownMenuTrigger,
  LoadingRows, Notice, SearchField, SelectField,
  PageTitle,
  Panel,
  Switch,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "./components/ui";

export type User = {
  ID: number;
  Email: string;
  RoleID: number;
  Role: string;
  Enabled: boolean;
  Permissions: string[];
  LastLogin: string | null;
  EmailVerified: boolean;
  IdentityLabel?: string;
  NewAPIID?: number;
  UpstreamEmail?: string;
};
type Role = {
  ID: number;
  Name: string;
  Builtin: boolean;
  Permissions: string[];
};
type Entry = { Email: string; Action: string; Detail: string; At: string };
const grants: Record<string, string> = {
  "verify.read": "工作台与来源核对",
  "users.read": "查看账号",
  "audit.read": "查看审计日志",
  "settlement.read": "查看托售结算",
  "settlement.manage": "管理供应商手续费",
  "users.manage": "管理账号",
  "roles.manage": "管理角色",
  "integrations.manage": "系统集成",
  "pool.manage": "管理算力资源池",
  "suppliers.review": "供应商审核",
  "mail.manage": "邮件设置",
  "extensions.manage": "插件管理",
};
export class AccountReviewRequired extends Error {}

export async function api<T>(path: string, body?: unknown): Promise<T> {
  const response = await fetch(
    "/api/" + path,
    body === undefined
      ? {}
      : {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(body),
        },
  );
  if (response.status === 401 && path === "me") return null as T;
  if (!response.ok) {
    if (response.status === 401 && path !== "login" && path !== "federated/admin-login")
      window.dispatchEvent(new Event("session-ended"));
    const message = (await response.text()).slice(0, 150) || "请求失败";
    if (response.headers.get("X-Account-Submission") === "review")
      throw new AccountReviewRequired(message);
    throw Error(message);
  }
  return response.status === 204 || response.status === 201
    ? (undefined as T)
    : response.json();
}
function errorText(e: Error | null) {
  return (
    e && <Notice title="操作未完成" error>{e.message}</Notice>
  );
}
function field(e: FormEvent<HTMLFormElement>) {
  e.preventDefault();
  return Object.fromEntries(new FormData(e.currentTarget));
}
function Password({
  current = false,
  label = "密码",
}: {
  current?: boolean;
  label?: string;
}) {
  return (
    <label className="grid gap-2">
      {label}
      <Input
        type="password"
        required
        minLength={12}
        name={current ? "Current" : "Password"}
        autoComplete={current ? "current-password" : "new-password"}
        placeholder="至少 12 位"
      />
    </label>
  );
}
function Email() {
  return (
    <label className="grid gap-2">
      邮箱
      <Input
        name="Email"
        autoComplete="username"
        required
        type="email"
        placeholder="name@example.com"
      />
    </label>
  );
}
function sessionChanged() {
  localStorage.removeItem("ts:sso-signed-out");
  const params=new URLSearchParams(location.search);
  const next=params.get("sso_return");
  if(next?.startsWith("/api/sso/authorize?")){
    location.replace(next);
    return;
  }
  localStorage.setItem("ts:session-event", String(Date.now()));
  location.reload();
}
type SSOConfig={Enabled:boolean;SharedBrowser:boolean};
function useSSOConfig(){return useQuery({queryKey:["sso-config"],queryFn:()=>api<SSOConfig>("sso/config"),retry:false,staleTime:60000});}
async function browserSSO(mode:"login"|"open"|"link"){
  const response=await fetch("/api/user/auth/tokenshop",{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify({Mode:mode})});
  if(!response.ok)throw Object.assign(new Error((await response.text()).trim()||"New API 会话验证失败"),{status:response.status});
  return response.status===204?null:await response.json() as {URL:string};
}
async function sharedLogin(){
  if(navigator.locks) return navigator.locks.request("tokenshop-newapi-sso",()=>browserSSO("login"));
  return browserSSO("login");
}
async function jumpNewAPI(config:SSOConfig){
  if(config.SharedBrowser){
    try{const result=await browserSSO("open");if(result){location.assign(result.URL);return;}}catch(e){if((e as {status:number}).status!==401)throw e;}
  }
  const result=await api<{URL:string}>("sso/open",{});
  location.assign(result.URL);
}
type MailConfig={Enabled:boolean;RequireRegistration:boolean};
function useMailConfig(){return useQuery({queryKey:["mail-config"],queryFn:()=>api<MailConfig>("mail/config"),retry:false,staleTime:15000});}
function MailCode({send,disabled}:{send:()=>void;disabled:boolean}){
 const [until,setUntil]=useState(0);
 const [remaining,setRemaining]=useState(0);
 useEffect(()=>{const tick=()=>setRemaining(Math.max(0,Math.ceil((until-Date.now())/1000)));tick();const id=setInterval(tick,1000);return()=>clearInterval(id)},[until]);
 return <label className="grid gap-2">邮箱验证码<div className="flex gap-2"><Input name="Code" required inputMode="numeric" pattern="[0-9]{6}" maxLength={6} autoComplete="one-time-code" placeholder="6 位验证码"/><Button className="shrink-0" variant="outline" type="button" disabled={disabled||remaining>0} onClick={()=>{setUntil(Date.now()+60000);send();}}>{remaining>0?`${remaining}s`:"获取验证码"}</Button></div></label>
}
type FederationConfig={Enabled:boolean;Ready:boolean;AdminFallback:boolean;NewAPIOrigin:string};
function useFederation(){return useQuery({queryKey:["federation"],queryFn:()=>api<FederationConfig>("federated/config"),retry:false,staleTime:60000});}
function FederatedAuth({config}:{config:FederationConfig}){
 const params=new URLSearchParams(location.search);
 const error=params.get("auth_error");const emergency=params.get("admin")==="1"&&config.AdminFallback;
 const login=useMutation({mutationFn:(v:unknown)=>api("federated/admin-login",v),onSuccess:()=>{localStorage.removeItem("ts:sso-signed-out");location.replace("/");}});
 useEffect(()=>{if(config.Ready&&!emergency&&!error&&!localStorage.getItem("ts:sso-signed-out"))location.replace("/api/federated/start");},[config.Ready,emergency,error]);
 return <main className="grid min-h-dvh place-items-center p-5"><Card className="w-full max-w-sm p-7">
  <div className="flex items-center gap-2 text-lg font-bold"><BrandMark/>TokenShop</div>
  <h1 className="text-2xl font-semibold">{emergency?"管理员应急登录":"登录账号"}</h1>
  {error&&<Notice error title="登录未完成">{error.replace(/New API\s*/gi, "")}</Notice>}
  {emergency?<><form className="grid gap-5" onSubmit={e=>{const v=field(e);v.Password=v.Current;delete v.Current;login.mutate(v);}}><Email/><Password current/>{errorText(login.error)}<Button disabled={login.isPending}>管理员登录</Button></form><a className="text-center text-sm text-primary" href="/">返回登录</a></>:<>
   {!config.Ready?<Notice error title="暂时无法登录">请稍后重试或联系管理员。</Notice>:<div className="grid gap-3"><Button onClick={()=>{localStorage.removeItem("ts:sso-signed-out");location.assign("/api/federated/start")}}>登录</Button><Button variant="outline" onClick={()=>{localStorage.removeItem("ts:sso-signed-out");location.assign("/api/federated/start?action=register")}}>注册账号</Button><a className="py-1 text-center text-sm text-primary" href="/api/federated/start">忘记密码？</a></div>}
  </>}
 </Card></main>
}
function Auth(){const config=useFederation();if(config.isPending)return <main className="mx-auto max-w-lg p-5"><LoadingRows label="正在读取登录方式…"/></main>;if(config.isError)return <main className="mx-auto max-w-lg p-5"><Notice error title="无法读取登录方式" retry={()=>config.refetch()}/></main>;return config.data?.Enabled?<FederatedAuth config={config.data}/>:<LegacyAuth/>;}
function LegacyAuth() {
 const [mode,setMode]=useState<"login"|"register"|"reset">("login");
 const register=mode==="register";
 const reset=mode==="reset";
 const [notice,msg]=useState("");
 const [email,setEmail]=useState("");
 const config=useSSOConfig();
 const mail=useMailConfig();
 const [automatic,setAutomatic]=useState(false);
 const [autoPending,setAutoPending]=useState(false);
 const external=useMutation({mutationFn:sharedLogin,onSuccess:sessionChanged});
 const code=useMutation({mutationFn:()=>api("mail/code",{Email:email,Purpose:reset?"reset":"register"})});
 useEffect(()=>{
  if(config.data?.SharedBrowser&&!automatic&&mode==="login"&&!localStorage.getItem("ts:sso-signed-out")&&document.cookie.split("; ").includes("new_api_has_session=1")){
   setAutomatic(true);setAutoPending(true);
   void sharedLogin().then(sessionChanged).catch(()=>{}).finally(()=>setAutoPending(false));
  }
 },[config.data?.SharedBrowser,automatic,mode]);
 const login=useMutation({mutationFn:(v:unknown)=>api(reset?"mail/reset":register?"register":"login",v),onSuccess:()=>{
  if(register||reset){setMode("login");msg(reset?"密码重置成功，请重新登录。":"注册成功，请登录。新账号默认为普通会员。");code.reset();}
  else sessionChanged();
 }});
 function switchMode(next:typeof mode){msg("");login.reset();code.reset();setMode(next);}
 const codeRequired=reset||(register&&mail.data?.RequireRegistration);
 return <main className="grid min-h-dvh place-items-center p-5"><Card className="w-full max-w-sm p-7">
  <div className="flex items-center gap-2 text-lg font-bold"><BrandMark/>TokenShop</div>
  <h1 className="text-2xl font-semibold">{reset?"找回密码":register?"注册会员":"登录账号"}</h1>
  {notice&&<Notice title="操作成功">{notice}</Notice>}
  <form key={mode} className="grid gap-5" onSubmit={e=>{const v=field(e);if(mode==="login"){v.Password=v.Current;delete v.Current;}login.mutate(v);}}>
   <label className="grid gap-2">邮箱<Input name="Email" value={email} onChange={e=>setEmail(e.target.value)} autoComplete="username" required type="email" placeholder="name@example.com"/></label>
   {codeRequired&&<MailCode key={email+"-"+mode} disabled={!mail.data?.Enabled||!email.includes("@")||code.isPending} send={()=>code.mutate()}/>}
   {code.isSuccess&&<Notice title="验证码已请求">如果邮箱符合条件，请检查收件箱（含垃圾邮件）。</Notice>}
   {errorText(code.error)}
   <Password current={mode==="login"} label={reset?"设置新密码":"密码"}/>
   {errorText(login.error)}
   {register&&mail.data?.RequireRegistration&&!mail.data.Enabled&&<Notice error title="邮件验证暂时不可用">请联系管理员。</Notice>}
   <Button disabled={login.isPending||autoPending||external.isPending||(register&&(mail.isPending||Boolean(mail.data?.RequireRegistration&&!mail.data.Enabled)))}>{autoPending?"正在检查登录状态…":reset?"重置密码":register?"注册":"登录"}</Button>
  </form>
  {mode==="login"&&mail.data?.Enabled&&<Button variant="link" type="button" onClick={()=>switchMode("reset")}>忘记密码？</Button>}
  {config.data?.SharedBrowser&&mode==="login"&&<Button variant="outline" type="button" disabled={external.isPending||login.isPending||autoPending} onClick={()=>external.mutate()}><Link2/>{external.isPending?"正在验证登录状态…":"使用已登录账号"}</Button>}
  {errorText(external.error)}
  <Button variant="link" disabled={login.isPending} onClick={()=>switchMode(mode==="login"?"register":"login")}>{mode==="login"?"注册普通会员":"返回登录"}</Button>
 </Card></main>;
}
function useLogout() {
  return useMutation({
    mutationFn: () => api("logout", {}),
    onSuccess: () => { localStorage.setItem("ts:sso-signed-out","1"); localStorage.setItem("ts:session-event",String(Date.now())); location.replace("/"); },
  });
}

export function LogoutButton() {
  const logout = useLogout();
  return (
    <div className="relative">
      <Button type="button" variant="outline" size="sm" aria-label="退出登录"
        disabled={logout.isPending} onClick={() => logout.mutate()}>
        <LogOut /><span className="hidden sm:inline">{logout.isPending ? "正在退出…" : "退出登录"}</span>
      </Button>
      {logout.error && (
        <div className="absolute right-0 top-full z-50 mt-2 w-64">
          <Notice title="退出失败" error retry={() => logout.mutate()}>{logout.error.message}</Notice>
        </div>
      )}
    </div>
  );
}

export function Account({ user }: { user: User }) {
  const [passwordOpen, setPasswordOpen] = useState(false);
  const [verifyOpen,setVerifyOpen]=useState(false);
  const [current,setCurrent]=useState("");
  const mail=useMailConfig();
  const client=useQueryClient();
  const requestVerify=useMutation({mutationFn:()=>api("mail/verify",{Current:current,Code:""})});
  const verify=useMutation({mutationFn:(Code:string)=>api("mail/verify",{Current:current,Code}),onSuccess:()=>{setCurrent("");setVerifyOpen(false);client.invalidateQueries({queryKey:["me"]});}});
  const logout = useLogout();
  const config=useSSOConfig();
  const federation=useFederation();const unified=Boolean(federation.data?.Enabled);const unifiedMember=unified&&(user.RoleID===1||Boolean(user.NewAPIID));
  const jump=useMutation({mutationFn:()=>jumpNewAPI(config.data!)});
  const federatedLink=useMutation({mutationFn:()=>api<{URL:string}>("federated/link",{}),onSuccess:v=>location.assign(v.URL)});
  const link=useMutation({mutationFn:()=>browserSSO("link")});
  const change = useMutation({
    mutationFn: (v: unknown) => api("password", v),
    onSuccess: () => { localStorage.setItem("ts:sso-signed-out","1"); localStorage.setItem("ts:session-event",String(Date.now()));location.replace("/"); },
  });
  return (
    <>
      <DropdownMenu modal={false}>
        <DropdownMenuTrigger asChild>
          <Button size="icon" aria-label="我的账号" variant="ghost" title="我的账号">
            <Avatar size="sm"><AvatarFallback className="bg-accent text-accent-foreground"><UserRound size={14} /></AvatarFallback></Avatar>
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" sideOffset={8} className="w-60">
          <DropdownMenuLabel className="grid gap-1">
            <span className="truncate" title={user.IdentityLabel||user.Email}>{user.IdentityLabel||user.Email}</span>
            <span className="text-xs font-normal text-muted-foreground">{user.Role}</span>
          </DropdownMenuLabel>
          <DropdownMenuSeparator />
          {unified&&federation.data?.Ready&&<DropdownMenuItem onSelect={()=>location.assign(federation.data!.NewAPIOrigin+"/dashboard")}><ExternalLink/>前往 New API 账号中心</DropdownMenuItem>}
          {unified&&!user.NewAPIID&&<DropdownMenuItem disabled={federatedLink.isPending} onSelect={e=>{e.preventDefault();federatedLink.mutate();}}><Link2/>关联当前 TokenShop 账号</DropdownMenuItem>}
          {federatedLink.error&&<DropdownMenuLabel className="text-xs text-destructive">{federatedLink.error.message}</DropdownMenuLabel>}
          {!unified&&config.data?.Enabled&&<DropdownMenuItem disabled={jump.isPending} onSelect={(event)=>{event.preventDefault();jump.mutate();}}><ExternalLink/>{jump.isPending?"正在打开…":"前往 New API"}</DropdownMenuItem>}
          {!unified&&config.data?.SharedBrowser&&user.RoleID===1&&<DropdownMenuItem disabled={link.isPending} onSelect={(event)=>{event.preventDefault();link.mutate();}}><Link2/>关联当前 New API 账号</DropdownMenuItem>}
          {jump.error&&<DropdownMenuLabel className="text-xs text-destructive whitespace-normal">{jump.error.message}</DropdownMenuLabel>}
          {link.error&&<DropdownMenuLabel className="text-xs text-destructive whitespace-normal">{link.error.message}</DropdownMenuLabel>}
          {link.isSuccess&&<DropdownMenuLabel className="text-xs">已关联当前 New API 账号。首次关联后，请在 New API 的账号安全设置中绑定 TokenShop，以便 New API 会话过期后也能免登录。</DropdownMenuLabel>}
          <DropdownMenuSeparator />
          {!unifiedMember&&mail.data?.Enabled&&<DropdownMenuItem disabled={user.EmailVerified} onSelect={()=>{setCurrent("");requestVerify.reset();verify.reset();setVerifyOpen(true);}}>{user.EmailVerified?"邮箱已验证":"验证邮箱"}</DropdownMenuItem>}
          {!unifiedMember&&<DropdownMenuItem onSelect={() => { change.reset(); setPasswordOpen(true); }}>
            <UserRound />修改密码
          </DropdownMenuItem>}
          <DropdownMenuItem disabled={logout.isPending} onSelect={() => logout.mutate()}>
            <LogOut />{logout.isPending ? "正在退出…" : "退出登录"}
          </DropdownMenuItem>
          {logout.error && <DropdownMenuLabel className="text-xs text-destructive">退出失败，请重试</DropdownMenuLabel>}
        </DropdownMenuContent>
      </DropdownMenu>
      {logout.error && <span className="sr-only" role="alert">退出失败，请重试</span>}
      <Panel title="验证邮箱" open={verifyOpen} onOpenChange={v=>{setVerifyOpen(v);if(!v)setCurrent("");}} trigger={null}>
       <form className="grid gap-4" onSubmit={e=>{const v=field(e);verify.mutate(String(v.Code));}}>
        <p className="text-sm text-muted-foreground">{user.Email} · 验证后普通会员可通过邮箱找回密码。</p>
        <label className="grid gap-2">当前密码<Input value={current} type="password" onChange={e=>setCurrent(e.target.value)} autoComplete="current-password" minLength={12} required/></label>
        <MailCode disabled={current.length<12||requestVerify.isPending} send={()=>requestVerify.mutate()}/>
        {requestVerify.isSuccess&&<Notice title="验证码已请求">请检查收件箱。</Notice>}
        {errorText(requestVerify.error)}{errorText(verify.error)}
        <Button disabled={verify.isPending}>确认验证</Button>
       </form>
      </Panel>
      <Panel title="修改密码" open={passwordOpen} onOpenChange={setPasswordOpen} trigger={null}>
        <form className="grid gap-4" onSubmit={(e) => change.mutate(field(e))}>
          <Password label="当前密码" current />
          <Password label="新密码" />
          {errorText(change.error)}
          <Button disabled={change.isPending}>修改密码并退出所有设备</Button>
        </form>
      </Panel>
    </>
  );
}
export function Session({ children }: { children: (u: User) => ReactNode }) {
  const q = useQuery({
    queryKey: ["me"],
    queryFn: () => api<User | null>("me"),
    retry: false,
    refetchInterval: 30000,
  });
  useEffect(() => {
    const end = () => location.reload();
    window.addEventListener("session-ended", end);
    const storage = (event: StorageEvent) => {
      if (event.key === "ts:session-event") end();
    };
    window.addEventListener("storage", storage);
    return () => {
      window.removeEventListener("session-ended", end);
      window.removeEventListener("storage", storage);
    };
  }, []);
  useEffect(()=>{
    if(q.data){
      const next=new URLSearchParams(location.search).get("sso_return");
      if(next?.startsWith("/api/sso/authorize?"))location.replace(next);
    }
  },[q.data]);
  if (q.isError)
    return (
      <main className="mx-auto max-w-lg p-5"><Notice title="无法连接账号服务" error retry={() => q.refetch()} /></main>
    );
  if (q.isPending) return <main className="mx-auto max-w-lg p-5"><LoadingRows label="正在检查登录状态…" /></main>;
  if (!q.data) return <Auth />;
 const migrationError=new URLSearchParams(location.search).get("auth_error");
 const migrationNotice=migrationError&&<div className="mx-auto max-w-6xl p-4"><Notice title="账号关联未完成" error>{migrationError.slice(0,160)} <Button variant="link" onClick={()=>location.replace("/")}>关闭</Button></Notice></div>;
  if (!q.data.Permissions.length)
    return (
      <main className="mx-auto max-w-6xl p-4 sm:p-6">
        {migrationNotice}<Card className="min-w-0 gap-4 p-4 sm:p-6">
          <header className="flex flex-wrap items-start justify-between gap-4">
            <h1 className="flex items-center gap-2 text-xl font-bold"><BrandMark />TokenShop · 会员中心</h1>
            <div className="ml-auto flex min-w-0 flex-wrap items-center justify-end gap-2 text-sm">
              <span className="min-w-0 break-all text-muted-foreground">{q.data.IdentityLabel||q.data.Email}</span>
              <Account user={q.data} />
              <LogoutButton />
            </div>
          </header>
          <Suppliers user={q.data} />
        </Card>
      </main>
    );
  return <>{migrationNotice}{children(q.data)}</>;
}
function useSave(path: string) {
  const [open, show] = useState(false);
  const cache = useQueryClient();
  const save = useMutation({
    mutationFn: (v: unknown) => api(path, v),
    onSuccess: () => {
      show(false);
      for (const id of ["users", "roles", "audit", "suppliers", "newapi-directory"])
        cache.invalidateQueries({ queryKey: [id] });
    },
  });
  return {
    save,
    panel: {
      open,
      onOpenChange: (v: boolean) => {
        if (!save.isPending) {
          save.reset();
          show(v);
        }
      },
    },
  };
}
function NativeMemberCreate() {
  const {panel,save}=useSave("users/native-create");
  return <Panel {...panel} title="新建用户" trigger={<Button><Plus/>新建用户</Button>}>
    <form className="grid gap-4" onSubmit={e=>save.mutate(field(e))}>
      <label className="grid gap-2">用户名<Input name="Username" required maxLength={20} pattern={"[A-Za-z0-9][A-Za-z0-9_.\\-]{0,19}"} autoComplete="off" placeholder="登录使用的用户名"/></label>
      <label className="grid gap-2">显示名称（选填）<Input name="DisplayName" maxLength={20}/></label>
      <label className="grid gap-2">初始密码<Input name="Password" type="password" minLength={12} maxLength={128} required autoComplete="new-password"/></label>
      <label className="grid gap-2">账号角色<Input readOnly value="普通会员"/></label>
      <p className="text-xs text-muted-foreground">创建后可使用同一账号登录两个站点，邮箱由用户自行绑定。</p>
      {errorText(save.error)}<Button disabled={save.isPending}>{save.isPending?"正在创建…":"确认创建"}</Button>
    </form>
  </Panel>
}
function NativeMemberDelete({id,username}:{id:number;username:string}) {
  const [open,setOpen]=useState(false);
  const [pending,setPending]=useState(false);
  const [failure,setFailure]=useState<Error|null>(null);
  const cache=useQueryClient();
  const panel={open,onOpenChange:(value:boolean)=>{if(!pending){setFailure(null);setOpen(value);}}};
  async function submit(e:FormEvent<HTMLFormElement>){
    const values=field(e);
    const form=e.currentTarget;
    setPending(true);setFailure(null);
    try {
      await api("users/native-delete",{...values,NewAPIID:id,Username:username,Method:method});
      setOpen(false);
      for(const key of ["users","suppliers","audit","newapi-directory"])void cache.invalidateQueries({queryKey:[key]});
    }catch(error){setFailure(error instanceof Error?error:new Error("删除未确认"));}
    finally{
      for(const name of ["Password","Code"]){const input=form.elements.namedItem(name);if(input instanceof HTMLInputElement)input.value="";}
      setPending(false);
    }
  }
  const federation=useFederation();
  const [method,setMethod]=useState("");
  const [confirmName,setConfirmName]=useState("");
  const methods=useQuery({queryKey:["native-delete-methods"],queryFn:()=>api<{Methods:string[]}>("users/native-delete-methods"),enabled:panel.open,retry:false,staleTime:0});
  useEffect(()=>{if(!panel.open){setConfirmName("");setMethod("");}else if(methods.data?.Methods.length&&!methods.data.Methods.includes(method)){setMethod(methods.data.Methods[0]);}},[panel.open,methods.data,method]);
  return <Panel {...panel} title="删除用户" trigger={<Button variant="outline" size="sm" className="text-destructive hover:text-destructive"><Trash2/>删除</Button>}>
    <form className="grid gap-4" onSubmit={submit}>
      <Notice error title="确认删除普通会员"><strong className="break-all">{username} · New API #{id}</strong><p>同时归档两个平台的账号并撤销登录会话，保留托售、收益与审计历史。仍有运行或待处理的托售账号时不能删除。</p></Notice>
      {methods.isPending?<LoadingRows label="正在读取安全验证方式…"/>:methods.isError?<Notice error title="无法读取安全验证方式" retry={()=>methods.refetch()}>{methods.error.message}</Notice>:methods.data?.Methods.length?<>
        <label className="grid gap-2">输入完整用户名确认<Input name="Confirm" required value={confirmName} onChange={e=>setConfirmName(e.target.value)} autoComplete="off" placeholder={username}/></label>
        {methods.data.Methods.length>1&&<label className="grid gap-2">验证方式<SelectField label="验证方式" value={method} onValueChange={setMethod} items={methods.data.Methods.map(value=>({value,label:value==="password"?"管理员密码":"两步验证"}))}/></label>}
        {method==="password"&&<label className="grid gap-2">管理员密码<Input name="Password" type="password" autoComplete="current-password" required maxLength={512}/></label>}
        {method==="2fa"&&<label className="grid gap-2">管理员两步验证码<Input name="Code" required autoComplete="one-time-code" maxLength={64}/></label>}
        <p className="text-xs text-muted-foreground">由 New API 原生接口验证管理员身份，不保存验证信息。</p>
        {errorText(failure)}
        <Button variant="destructive" disabled={pending||!method||confirmName!==username}>{pending?"正在删除…":"确认删除用户"}</Button>
      </>:<Notice title="请使用原生安全验证">当前认证方式需在主站完成。{federation.data?.NewAPIOrigin&&<a className="text-primary underline" href={federation.data.NewAPIOrigin+"/users"}>前往用户管理</a>}</Notice>}
    </form>
  </Panel>;
}
type SupplierReview={ID:number;Revision:number;Name:string;Description:string;Status:"pending"|"approved"|"rejected"|"suspended";Reason:string};
const reviewNames={pending:"待审核",approved:"已通过",rejected:"已驳回",suspended:"已暂停"};
function ReviewBadge({review}:{review?:SupplierReview}) {
 return <Badge tone={review?.Status==="approved"?"success":review?.Status==="pending"?"warning":review?"danger":"neutral"}>{review?reviewNames[review.Status]:"未申请"}</Badge>
}
function AccountReviewEdit({account,review}:{account:User;review?:SupplierReview}) {
 const {panel,save}=useSave("suppliers");
 const [status,setStatus]=useState("approved");
 const options=review?.Status==="pending"?["approved","rejected"]:review?.Status==="approved"?["suspended"]:["approved"];
 useEffect(()=>{if(!panel.open)setStatus(options[0])},[panel.open,review?.Status]);
 return <Panel {...panel} title="编辑供应商审核" trigger={<Button variant="outline" size="sm">编辑审核</Button>}>
  <form className="grid gap-4" onSubmit={e=>save.mutate({...field(e),ID:account.ID,Revision:review?.Revision??0,Status:status})}>
   <strong className="break-all">{account.IdentityLabel||account.Email}</strong>
   <div className="flex items-center justify-between">当前审核状态<ReviewBadge review={review}/></div>
   {!review&&<><label className="grid gap-2">供应商名称<Input name="Name" required maxLength={48} defaultValue={account.IdentityLabel||account.Email}/></label><label className="grid gap-2">供应说明<Textarea name="Description" required maxLength={500} placeholder="如：管理员已核实供应商资格"/></label></>}
   {review&&<p className="text-sm text-muted-foreground break-words">{review.Name} · {review.Description}</p>}
   <label className="grid gap-2">新的审核状态<SelectField label="新的审核状态" name="Status" value={status} onValueChange={setStatus} items={options.map(value=>({value,label:reviewNames[value as keyof typeof reviewNames]}))}/></label>
   <label className="grid gap-2">审核反馈{status==="approved"?"（选填）":"（必填）"}<Textarea name="Reason" maxLength={300} required={status!=="approved"}/></label>
   <p className="text-xs text-muted-foreground">审核通过后会员可进入托售中心；操作保留审核历史。</p>
   {errorText(save.error)}<Button disabled={save.isPending}>保存审核状态</Button>
  </form>
 </Panel>
}
function UserEdit({ user, roles }: { user?: User; roles: Role[] }) {
  const { panel, save } = useSave("users");
  const [enabled, toggle] = useState(user?.Enabled ?? true);
  useEffect(() => {
    if (!panel.open) toggle(user?.Enabled ?? true);
  }, [panel.open, user?.Enabled]);
  const title = user ? "编辑账号" : "创建账号";
  const linked = Boolean(user?.NewAPIID);
  return (
    <Panel
      {...panel}
      title={title}
      trigger={
        user ? (
          <Button variant="outline" size="sm">
            编辑
          </Button>
        ) : (
          <Button>
            <Plus />
            {title}
          </Button>
        )
      }
    >
      <form
        className="grid gap-5"
        onSubmit={(e) => {
          const v = field(e);
          if (
            Number(v.RoleID) === 2 &&
            user?.RoleID !== 2 &&
            !confirm(
              "确认已核验 " +
                (user?.Email ?? v.Email) +
                " 的身份，并授予包括账号与角色管理在内的全部权限？",
            )
          )
            return;
          save.mutate({
            ...v,
            ID: user?.ID,
            RoleID: Number(v.RoleID),
            Enabled: enabled,
          });
        }}
      >
        {user ? (
          <>
            <strong className="break-all">{user.Email}</strong>
            <label className="flex justify-between">
              启用账号
              <Switch checked={enabled} onCheckedChange={toggle} />
            </label>
          </>
        ) : (
          <>
            <Email />
            <Password />
          </>
        )}
        <label className="grid gap-2">
          账号角色
          {linked ? <>
            <Input value={user?.Role ?? ""} readOnly aria-label="账号角色" />
            <input type="hidden" name="RoleID" value={user?.RoleID} />
            <span className="text-xs text-muted-foreground">角色由 New API 同步，请在 New API 修改。</span>
          </> : <SelectField
            label="账号角色"
            name="RoleID"
            required
            defaultValue={String(user?.RoleID ?? 1)}
            className="w-full"
            items={roles.filter(r=>r.Name!=="New API 管理员").map((r) => ({ value: String(r.ID), label: r.Name }))}
          />}
        </label>
        <p className="text-xs text-muted-foreground">
          授予后台权限前请独立核实账号归属。保存修改将注销该账号的全部会话。
        </p>
        {errorText(save.error)}
        <Button disabled={save.isPending}>保存账号</Button>
        {user && (
          <Button
            type="button"
            variant="outline"
            disabled={save.isPending}
            onClick={() => save.mutate({ ID: user.ID, Revoke: true })}
          >
            仅撤销全部会话
          </Button>
        )}
      </form>
    </Panel>
  );
}
function RoleEdit({ role }: { role?: Role }) {
  const { panel, save } = useSave("roles");
  return (
    <Panel
      {...panel}
      title={role ? "编辑角色" : "新增角色"}
      trigger={
        role ? (
          <Button variant="outline" size="sm">
            编辑
          </Button>
        ) : (
          <Button>
            <Plus />
            新增角色
          </Button>
        )
      }
    >
      <form
        className="grid gap-4"
        onSubmit={(e) => {
          e.preventDefault();
          const v = new FormData(e.currentTarget);
          save.mutate({
            ID: role?.ID,
            Name: v.get("name"),
            Permissions: v.getAll("permissions"),
          });
        }}
      >
        <label>
          角色名称
          <Input
            required
            name="name"
            maxLength={32}
            defaultValue={role?.Name}
          />
        </label>
        {Object.keys(grants)
          .filter((p) => p.endsWith(".read"))
          .map((p) => (
            <label key={p} className="flex gap-3">
              <input
                type="checkbox"
                name="permissions"
                defaultChecked={role?.Permissions.includes(p)}
                value={p}
              />
              {grants[p]}
            </label>
          ))}
        <p className="text-xs text-muted-foreground">
          修改角色将使该角色下的所有账号重新登录。管理权限仅限超级管理员。
        </p>
        {errorText(save.error)}
        <Button disabled={save.isPending}>保存角色</Button>
        {role && (
          <Button
            type="button"
            variant="destructive"
            disabled={save.isPending}
            onClick={() => {
              if (confirm("确定删除该角色？"))
                save.mutate({ ID: role.ID, Delete: true });
            }}
          >
            删除角色
          </Button>
        )}
      </form>
    </Panel>
  );
}
function useList<T>(id: string, enabled = true) {
  return useQuery({
    queryKey: [id],
    queryFn: () => api<T[]>(id),
    refetchInterval: id === "users" ? 30000 : false,
    retry: false,
    enabled,
  });
}
type DirectoryRow={ID:number;Username:string;Email:string;Status:number;Role:number;LinkedUserID:number|null};
type DirectorySnapshot={Users:DirectoryRow[];LastSuccess:string|null;LastAttempt:string|null;Error:string};
function NewAPIDirectory({canSync,canDelete}:{canSync:boolean;canDelete:boolean}){
 const [term,search]=useState("");const federation=useFederation();const cache=useQueryClient();
 const [linkTarget,setLinkTarget]=useState<number|null>(null);const [localID,setLocalID]=useState("");
 const link=useMutation({mutationFn:()=>api("newapi-directory/link",{NewAPIID:linkTarget,UserID:Number(localID)}),onSuccess:()=>{setLinkTarget(null);setLocalID("");q.refetch();}});
 const importing=useMutation({mutationFn:(id:number)=>api("users/native-import",{NewAPIID:id}),onSuccess:()=>{void cache.invalidateQueries({queryKey:["users"]});void cache.invalidateQueries({queryKey:["suppliers"]});q.refetch();}});
 const q=useQuery({queryKey:["newapi-directory"],queryFn:()=>api<DirectorySnapshot>("newapi-directory"),retry:false,refetchInterval:60000});
 const sync=useMutation({mutationFn:()=>api("newapi-directory",{}),onSuccess:()=>{void cache.invalidateQueries({queryKey:["users"]});void cache.invalidateQueries({queryKey:["suppliers"]});},onSettled:()=>q.refetch()});
 const rows=(q.data?.Users||[]).filter(v=>[v.ID,v.Username,v.Email].join(" ").toLowerCase().includes(term.trim().toLowerCase()));
 return <Card className="gap-3 p-4">
  <div className="flex flex-wrap items-center justify-between gap-3"><div><h2 className="font-semibold">New API 用户目录</h2><p className="text-sm text-muted-foreground">每 5 分钟同步账号状态与角色；已删除账号自动归档，历史账目保留。</p></div>
   <div className="flex flex-wrap items-center gap-2"><Badge tone={q.data?.Error?"warning":q.data?.LastSuccess?"success":"neutral"}>{q.data?.Error?"同步异常":q.data?.LastSuccess?"已同步":"尚未同步"}</Badge>{canSync&&<Button variant="outline" size="sm" disabled={sync.isPending} onClick={()=>sync.mutate()}><RefreshCw className={sync.isPending?"animate-spin":""}/>{sync.isPending?"正在同步…":"立即同步"}</Button>}</div>
  </div>
  {q.data?.LastSuccess&&<p className="text-xs text-muted-foreground">最近成功：{new Date(q.data.LastSuccess).toLocaleString()}</p>}
  {q.data?.Error&&<Notice title="同步未完成">{q.data.Error}</Notice>}
  {errorText(sync.error)}{errorText(importing.error)}
  {q.isPending?<LoadingRows label="正在读取 New API 用户目录…"/>:q.isError?<Notice title="目录加载失败" error retry={()=>q.refetch()}/>:<>
   <div className="flex flex-wrap items-center justify-between gap-2"><SearchField aria-label="搜索 New API 用户" placeholder="搜索 ID、用户名或邮箱" value={term} onChange={(e)=>search(e.target.value)} onClear={()=>search("")}/><Badge>{rows.length} 条</Badge></div>
   <Table><TableHeader><TableRow>{["New API ID","用户名","邮箱","角色","状态","TokenShop 关联"].map(h=><TableHead key={h}>{h}</TableHead>)}</TableRow></TableHeader><TableBody>{rows.map(v=><TableRow key={v.ID}><TableCell>#{v.ID}</TableCell><TableCell>{v.Username}</TableCell><TableCell>{v.Email||"未填写"}</TableCell><TableCell><Badge>{v.Role===100?"超级管理员":v.Role===10?"管理员":v.Role===1?"普通会员":"未确认"}</Badge></TableCell><TableCell><Badge tone={v.Status===1?"success":"danger"}>{v.Status===1?"正常":"停用"}</Badge></TableCell><TableCell>{v.LinkedUserID?<Badge tone="success">已关联 #{v.LinkedUserID}</Badge>:<div className="flex flex-wrap items-center gap-2"><Badge>未关联</Badge>{canSync&&federation.data?.Enabled&&v.Status===1&&v.Role===1&&<Button variant="outline" size="sm" disabled={importing.isPending} onClick={()=>importing.mutate(v.ID)}>同步为会员</Button>}{canSync&&federation.data?.Enabled&&v.Status===1&&<Button variant="outline" size="sm" onClick={()=>{link.reset();setLocalID("");setLinkTarget(v.ID);}}>关联原会员</Button>}{canDelete&&federation.data?.Enabled&&v.Role===1&&<NativeMemberDelete id={v.ID} username={v.Username}/>}</div>}</TableCell></TableRow>)}</TableBody></Table>
   <Panel title="关联原 TokenShop 会员" trigger={null} open={linkTarget!==null} onOpenChange={v=>{if(!v)setLinkTarget(null)}}><form className="grid gap-4" onSubmit={e=>{e.preventDefault();link.mutate()}}><Notice title="请核实账号归属">仅将已确认同一人的 New API #{linkTarget} 与原 TokenShop 会员 ID 关联，不按邮箱自动合并，不改托售与收益。</Notice><label className="grid gap-2">原 TokenShop 会员 ID<Input type="number" min={1} value={localID} required onChange={e=>setLocalID(e.target.value)}/></label>{errorText(link.error)}<Button disabled={link.isPending}>确认关联</Button></form></Panel>
   {!rows.length&&<Empty>{term?"没有匹配的 New API 用户":"暂无已同步用户"}</Empty>}
  </>}
 </Card>
}
export function Management({ page, user }: { page: string; user: User }) {
  const [term, search] = useState("");
  const federation=useFederation();
  const manage = user.Permissions.includes("roles.manage");
  const canDelete=Boolean(user.RoleID===2&&user.NewAPIID&&user.Permissions.includes("users.manage")&&federation.data?.Enabled);
  const canReview = user.Permissions.includes("suppliers.review");
  const supplierReviews=useQuery({queryKey:["suppliers","account-management"],queryFn:()=>api<SupplierReview[]>("suppliers"),enabled:page==="users"&&canReview,retry:false,refetchInterval:30000});
  const users = useList<User>("users", page === "users");
  const roles = useList<Role>("roles", manage && page !== "audit");
  const audit = useList<Entry>("audit", page === "audit");
  const source = page === "users" ? users : page === "roles" ? roles : audit;
  const blocked = manage && page === "users" && roles.isError;
  const refresh = () => { void source.refetch(); if (manage && page === "users") void roles.refetch(); if(page==="users"&&canReview)void supplierReviews.refetch(); };
  const rows = users.data?.filter((v) =>
    (v.Email + " " + (v.IdentityLabel||"") + " " + (v.UpstreamEmail||"") + " " + v.Role).toLowerCase().includes(term.trim().toLowerCase()),
  );
  const headers =
    page === "users"
      ? ["账号", "角色", "状态", ...(canReview?["供应商审核"]:[]), "最近登录", "操作"]
      : page === "roles"
        ? ["角色", "权限范围", "操作"]
        : ["时间", "操作人", "操作", "详情"];
  return (
    <>
      <PageTitle
        title={
          page === "users"
            ? "账号管理"
            : page === "roles"
              ? "角色权限"
              : "审计日志"
        }
        description={
          page === "users"
            ? "管理会员和后台人员的访问权限。"
            : page === "roles"
              ? "内置角色受保护，自定义角色可组合查看权限。"
              : "最近 100 条登录、改密和管理记录。"
        }
        action={
          page === "roles" ? (
            <RoleEdit />
          ) : page === "users" && roles.data && manage && federation.isSuccess ? (
            federation.data?.Enabled?<NativeMemberCreate/>:<UserEdit roles={roles.data} />
          ) : null
        }
      />
      {(source.isError || blocked) ? (
        <Notice title="加载失败" error retry={refresh}>请重试，当前数据没有被修改。</Notice>
      ) : source.isPending ? (
        <LoadingRows label="正在读取后台记录…" />
      ) : (
      <Card className="gap-3 p-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          {page === "users" && (
            <SearchField
              aria-label="搜索账号"
              value={term}
              onChange={(e) => search(e.target.value)}
              onClear={() => search("")}
              placeholder="搜索用户名、邮箱或角色"
            />
          )}
          <div className="ml-auto flex items-center gap-2">
            <Badge>{page === "users" ? rows?.length ?? 0 : source.data?.length ?? 0} 条</Badge>
            <Button type="button" variant="outline" size="sm" disabled={source.isFetching} onClick={refresh}>刷新</Button>
          </div>
        </div>
        {page==="users"&&<div className="grid gap-3 md:hidden">{rows?.map(v=>{
          const review=supplierReviews.data?.find(r=>r.ID===v.ID);
          return <Card key={v.ID} className="p-3 gap-2">
            <div className="flex flex-wrap items-start justify-between gap-2"><strong className="min-w-0 break-all">{v.IdentityLabel||v.Email}</strong><Badge tone={v.Enabled?"success":"danger"}>{v.Enabled?"正常":"停用"}</Badge></div>
            {v.NewAPIID&&<span className="text-xs break-all text-muted-foreground">#{v.NewAPIID} · {v.UpstreamEmail||"未绑定邮箱"}</span>}
            <div className="flex flex-wrap gap-2 items-center"><Badge>{v.Role}</Badge>{canReview&&v.RoleID===1&&(supplierReviews.isSuccess?<ReviewBadge review={review}/>:<Badge>{supplierReviews.isError?"审核读取失败":"审核加载中"}</Badge>)}</div>
            <div className="flex flex-wrap gap-2">{v.ID===user.ID?"当前账号":<>{manage&&roles.data&&<UserEdit user={v} roles={roles.data}/>}{canReview&&supplierReviews.isSuccess&&v.RoleID===1&&v.Enabled&&federation.isSuccess&&(!federation.data?.Enabled||v.NewAPIID)&&<AccountReviewEdit account={v} review={review}/>}{canDelete&&v.RoleID===1&&v.NewAPIID&&v.IdentityLabel&&<NativeMemberDelete id={v.NewAPIID} username={v.IdentityLabel}/>}</>}</div>
          </Card>
        })}</div>}
        <div className={page==="users"?"hidden md:block":""}><Table>
          <TableHeader>
            <TableRow>
              {headers.map((h) => (
                <TableHead key={h}>{h}</TableHead>
              ))}
            </TableRow>
          </TableHeader>
          <TableBody>
            {page === "users" &&
              rows?.map((v) => (
                <TableRow key={v.ID}>
                  <TableCell><div className="grid gap-1"><span className="break-all">{v.IdentityLabel||v.Email}</span>{v.NewAPIID?<span className="text-xs text-muted-foreground break-all">#{v.NewAPIID} · {v.UpstreamEmail||"未绑定邮箱"}</span>:<span className="w-fit"><Badge tone={v.EmailVerified?"success":"neutral"}>{v.EmailVerified?"邮箱已验证":"邮箱未验证"}</Badge></span>}</div></TableCell>
                  <TableCell>{v.Role}</TableCell>
                  <TableCell>
                    <Badge tone={v.Enabled ? "success" : "danger"}>
                      {v.Enabled ? "正常" : "停用"}
                    </Badge>
                  </TableCell>
                  {canReview&&<TableCell>{v.RoleID!==1?"—":supplierReviews.isSuccess?<ReviewBadge review={supplierReviews.data?.find(r=>r.ID===v.ID)}/>:supplierReviews.isError?"读取失败":"加载中"}</TableCell>}
                  <TableCell>
                    {v.LastLogin
                      ? new Date(v.LastLogin).toLocaleString()
                      : "未登录"}
                  </TableCell>
                  <TableCell><div className="flex flex-wrap gap-2">
                    {v.ID === user.ID ? (
                      "当前账号"
                    ) : manage && roles.data ? (
                      <UserEdit
                        key={v.RoleID + String(v.Enabled)}
                        user={v}
                        roles={roles.data}
                      />
                    ) : (
                      "只读"
                    )}
                    {v.ID!==user.ID&&canReview&&supplierReviews.isSuccess&&v.RoleID===1&&v.Enabled&&federation.isSuccess&&(!federation.data?.Enabled||v.NewAPIID)&&<AccountReviewEdit account={v} review={supplierReviews.data?.find(r=>r.ID===v.ID)}/>}
                    {v.ID!==user.ID&&canDelete&&v.RoleID===1&&v.NewAPIID&&v.IdentityLabel&&<NativeMemberDelete id={v.NewAPIID} username={v.IdentityLabel}/>}
                  </div></TableCell>
                </TableRow>
              ))}
            {page === "roles" &&
              roles.data?.map((v) => (
                <TableRow key={v.ID}>
                  <TableCell>{v.Name}</TableCell>
                  <TableCell className="whitespace-normal">
                    {v.Permissions.map((p) => grants[p]).join("、") ||
                      "无后台权限"}
                  </TableCell>
                  <TableCell>
                    {v.Builtin ? "内置" : <RoleEdit role={v} />}
                  </TableCell>
                </TableRow>
              ))}
            {page === "audit" &&
              audit.data?.map((v, i) => (
                <TableRow key={i}>
                  <TableCell>{new Date(v.At).toLocaleString()}</TableCell>
                  <TableCell>{v.Email}</TableCell>
                  <TableCell>{v.Action}</TableCell>
                  <TableCell className="whitespace-normal break-all">
                    {v.Detail}
                  </TableCell>
                </TableRow>
              ))}
          </TableBody>
        </Table></div>
        {page === "users" && !rows?.length && <Empty description={term ? "试试其他邮箱或角色。" : "当前没有账号。"} action={term && <Button variant="outline" onClick={() => search("")}>清除搜索</Button>}>没有符合条件的账号</Empty>}
        {page === "roles" && !roles.data?.length && <Empty>暂无角色</Empty>}
        {page === "audit" && !audit.data?.length && <Empty>暂无审计日志</Empty>}
      </Card>
      )}
      {page==="users"&&<NewAPIDirectory canSync={user.Permissions.includes("users.manage")} canDelete={canDelete}/>}
    </>
  );
}
