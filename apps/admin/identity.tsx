import { Suppliers } from "./suppliers";
import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import { useQuery, useQueryClient, useMutation } from "@tanstack/react-query";
import { Layers, UserRound, Plus, LogOut } from "lucide-react";
import {
  Badge,
  Button,
  Card,
  Empty,
  Input,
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
  "users.manage": "管理账号",
  "roles.manage": "管理角色",
  "integrations.manage": "系统集成",
  "pool.manage": "管理算力资源池",
  "suppliers.review": "供应商审核",
};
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
    if (response.status === 401 && path !== "login")
      window.dispatchEvent(new Event("session-ended"));
    throw Error((await response.text()).slice(0, 150) || "请求失败");
  }
  return response.status === 204 || response.status === 201
    ? (undefined as T)
    : response.json();
}
function errorText(e: Error | null) {
  return (
    e && (
      <p role="alert" className="text-sm text-destructive">
        {e.message}
      </p>
    )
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
  localStorage.setItem("ts:session-event", String(Date.now()));
  location.reload();
}
function Auth() {
  const [register, set] = useState(false);
  const [notice, msg] = useState("");
  const login = useMutation({
    mutationFn: (v: unknown) => api(register ? "register" : "login", v),
    onSuccess: () => {
      if (register) {
        set(false);
        msg("注册成功，请登录。新账号默认为普通会员。");
      } else sessionChanged();
    },
  });
  return (
    <main className="grid min-h-dvh place-items-center p-5">
      <Card className="w-full max-w-sm p-7">
        <div className="flex items-center gap-2 text-lg font-bold">
          <Layers className="text-primary" />
          TokenShop
        </div>
        <h1 className="text-2xl font-semibold">
          {register ? "注册会员" : "登录账号"}
        </h1>
        {notice && <p role="status">{notice}</p>}
        <form
          key={String(register)}
          className="grid gap-5"
          onSubmit={(e) => {
            const v = field(e);
            if (!register) {
              v.Password = v.Current;
              delete v.Current;
            }
            login.mutate(v);
          }}
        >
          <Email />
          <Password current={!register} />
          {errorText(login.error)}
          <Button disabled={login.isPending}>
            {register ? "注册" : "登录"}
          </Button>
        </form>
        <Button
          variant="link"
          disabled={login.isPending}
          onClick={() => {
            msg("");
            login.reset();
            set(!register);
          }}
        >
          {register ? "已有账号，返回登录" : "注册普通会员"}
        </Button>
      </Card>
    </main>
  );
}
export function Account({ user }: { user: User }) {
  const action = useMutation({
    mutationFn: (v: unknown) => (v ? api("password", v) : api("logout", {})),
    onSuccess: sessionChanged,
  });
  return (
    <Panel
      title="我的账号"
      trigger={
        <Button size="icon" aria-label="我的账号" variant="ghost">
          <UserRound />
        </Button>
      }
    >
      <div className="mb-5 space-y-2">
        <p className="break-all">{user.Email}</p>
        <Badge tone="info">{user.Role}</Badge>
      </div>
      <form className="grid gap-4" onSubmit={(e) => action.mutate(field(e))}>
        <Password label="当前密码" current />
        <Password label="新密码" />
        {errorText(action.error)}
        <Button disabled={action.isPending}>修改密码并退出所有设备</Button>
        <Button
          type="button"
          disabled={action.isPending}
          variant="outline"
          onClick={() => action.mutate(null)}
        >
          <LogOut />
          退出登录
        </Button>
      </form>
    </Panel>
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
  if (q.isError)
    return (
      <Empty>
        无法连接账号服务<Button onClick={() => q.refetch()}>重试</Button>
      </Empty>
    );
  if (q.isPending) return <Empty>正在检查登录状态…</Empty>;
  if (!q.data) return <Auth />;
  if (!q.data.Permissions.length)
    return (
      <main className="mx-auto max-w-6xl p-4 sm:p-6">
        <Card className="p-6">
          <h1 className="text-xl font-bold">TokenShop · 会员中心</h1>
          <p className="break-all">{q.data.Email}</p>

          <div className="flex items-center gap-2">
            <Account user={q.data} />
            账号设置与退出
          </div>
          <Suppliers user={q.data} />
        </Card>
      </main>
    );
  return children(q.data);
}
function useSave(path: string) {
  const [open, show] = useState(false);
  const cache = useQueryClient();
  const save = useMutation({
    mutationFn: (v: unknown) => api(path, v),
    onSuccess: () => {
      show(false);
      for (const id of ["users", "roles", "audit"])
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
function UserEdit({ user, roles }: { user?: User; roles: Role[] }) {
  const { panel, save } = useSave("users");
  const [enabled, toggle] = useState(user?.Enabled ?? true);
  useEffect(() => {
    if (!panel.open) toggle(user?.Enabled ?? true);
  }, [panel.open, user?.Enabled]);
  const title = user ? "编辑账号" : "创建账号";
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
          <select
            required
            className="rounded-md border bg-card p-2"
            name="RoleID"
            defaultValue={user?.RoleID ?? 1}
          >
            {roles.map((r) => (
              <option key={r.ID} value={r.ID}>
                {r.Name}
              </option>
            ))}
          </select>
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
    retry: false,
    enabled,
  });
}
export function Management({ page, user }: { page: string; user: User }) {
  const [term, search] = useState("");
  const manage = user.Permissions.includes("roles.manage");
  const users = useList<User>("users", page === "users");
  const roles = useList<Role>("roles", manage && page !== "audit");
  const audit = useList<Entry>("audit", page === "audit");
  const source = page === "users" ? users : page === "roles" ? roles : audit;
  if (source.isError || (manage && page === "users" && roles.isError))
    return (
      <Empty>
        加载失败<Button onClick={() => location.reload()}>重试</Button>
      </Empty>
    );
  if (source.isPending) return <Empty>正在读取…</Empty>;
  const rows = users.data?.filter((v) =>
    (v.Email + v.Role).toLowerCase().includes(term.trim().toLowerCase()),
  );
  const headers =
    page === "users"
      ? ["邮箱", "角色", "状态", "最近登录", "操作"]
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
          ) : page === "users" && roles.data && manage ? (
            <UserEdit roles={roles.data} />
          ) : null
        }
      />
      <Card className="gap-3 p-4">
        {page === "users" && (
          <Input
            aria-label="搜索账号"
            className="max-w-xs"
            value={term}
            onChange={(e) => search(e.target.value)}
            placeholder="搜索邮箱或角色"
          />
        )}
        <Table>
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
                  <TableCell>{v.Email}</TableCell>
                  <TableCell>{v.Role}</TableCell>
                  <TableCell>
                    <Badge tone={v.Enabled ? "success" : "danger"}>
                      {v.Enabled ? "正常" : "停用"}
                    </Badge>
                  </TableCell>
                  <TableCell>
                    {v.LastLogin
                      ? new Date(v.LastLogin).toLocaleString()
                      : "未登录"}
                  </TableCell>
                  <TableCell>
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
                  </TableCell>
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
        </Table>
        {page === "users" && !rows?.length && <Empty>没有符合条件的账号</Empty>}
      </Card>
    </>
  );
}
