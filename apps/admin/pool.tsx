import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { RefreshCw, Server, Activity, Clock3, ShieldAlert } from "lucide-react";
import { api } from "./identity";
import { names } from "./supplier-center";
import {
  Card,
  CardTitle,
  CardHeader,
  CardContent,
  CardDescription,
  PageTitle,
  Badge,
  Button,
  Input,
  Switch,
  Label,
  Table,
  TableHeader,
  TableBody,
  TableHead,
  TableRow,
  TableCell,
  Panel,
  Empty,
  LoadingRows, Notice, SearchField,
  Tabs,
  TabsList,
  TabsTrigger,
} from "./components/ui";
type Node = {
  ID: number;
  Name: string;
  Owner: number;
  OwnerName: string;
  OwnerUsername: string;
  Account: number;
  Group: number;
  Channel: number;
  Provider: string;
  Health: string;
  Status: number;
  Approved: boolean;
  Active: boolean;
  Enabled: boolean;
  Eligible: boolean;
  Busy: boolean;
  Models: string[];
  Checked: string | null;
};
type Order = {
  Resource: number;
  Channel: number;
  Request: string;
  Expires: string;
  Model: string;
};
const kinds = {
  all: "全部资源",
  ready: "可派单",
  busy: "占用中",
  blocked: "未就绪",
};
function state(n: Node) {
  return !n.Eligible ? "blocked" : n.Busy ? "busy" : "ready";
}
function reason(n: Node) {
  return !n.Approved
    ? "供应商不可用"
    : !n.Active
      ? "供应商暂停"
      : !n.Enabled
        ? "平台未准入"
        : n.Health !== "正常"
          ? n.Health
          : n.Status !== 1
            ? "渠道未启用"
            : !n.Eligible
              ? "检查已过期"
              : kinds[state(n)];
}
export function Pool() {
  const [search, setSearch] = useState(""),
    [filter, setFilter] = useState("all"),
    [model, setModel] = useState("");
  const [order, setOrder] = useState<Order | null>(null);
  const list = useQuery({
    queryKey: ["pool"],
    queryFn: () => api<Node[]>("pool"),
    refetchInterval: 10000,
    retry: false,
  });
  const sync = useMutation({
    mutationFn: (v: { ID: number; Enabled?: boolean }) => api("pool", v),
    onSettled: () => list.refetch(),
  });
  const dispatch = useMutation({
    mutationFn: (release: boolean) =>
      api<Order>("pool/dispatch", {
        Request: release ? order?.Request : crypto.randomUUID(),
        Model: model,
        Release: release,
      }),
    onSuccess: (o) => setOrder(o ?? null),
    onSettled: () => list.refetch(),
  });
  const rows = list.data ?? [];
  const visible = rows.filter(
    (n) =>
      (filter === "all" || state(n) === filter) &&
      [n.Name, n.OwnerName, n.OwnerUsername, n.Owner, n.Channel, n.Account, names[n.Provider], ...n.Models]
        .join(" ")
        .toLowerCase()
        .includes(search.trim().toLowerCase()),
  );
  const icons = [Server, Activity, Clock3, ShieldAlert];
  return (
    <>
      <PageTitle
        title="算力资源池"
        description="独立渠道每约 30 秒复查。健康记录超过 90 秒自动停止派单。"
        action={
          <Button disabled={list.isFetching} onClick={() => list.refetch()}>
            <RefreshCw />
            刷新
          </Button>
        }
      />
      <div className="grid grid-cols-2 gap-3 xl:grid-cols-4">
        {Object.entries(kinds).map(([id, title], i) => {
          const Icon = icons[i];
          return (
            <Card className="gap-3 py-4" key={id}>
              <CardHeader className="flex items-center justify-between px-4">
                <CardDescription>{title}</CardDescription>
                <Icon size={18} />
              </CardHeader>
              <CardContent className="px-4 text-3xl font-semibold">
                {list.isPending
                  ? "—"
                  : rows.filter((n) => id === "all" || state(n) === id).length}
              </CardContent>
            </Card>
          );
        })}
      </div>
      <Card className="gap-4">
        <CardHeader>
          <CardTitle>轮询调度</CardTitle>
          <CardDescription>
            按模型选择最久未派单的空闲账号，排除本人资源。测试会占用真实名额 60
            秒，不发送模型请求。
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-3">
          <form
            className="flex flex-wrap gap-2"
            onSubmit={(e) => {
              e.preventDefault();
              dispatch.mutate(false);
            }}
          >
            <Input
              list="models"
              aria-label="模型名称"
              className="max-w-xs"
              placeholder="输入完整模型名"
              value={model}
              onChange={(e) => setModel(e.target.value)}
            />
            <datalist id="models">
              {[...new Set(rows.flatMap((n) => n.Models))].map((m) => (
                <option key={m} value={m} />
              ))}
            </datalist>
            <Button disabled={!model.trim() || dispatch.isPending || !!order}>
              预留资源
            </Button>
          </form>
          {order && (
            <div className="flex flex-wrap items-center gap-3">
              资源 #{order.Resource} · 渠道 #{order.Channel} ·{" "}
              {new Date(order.Expires).toLocaleTimeString()} 到期
              <Button
                size="sm"
                variant="outline"
                disabled={dispatch.isPending}
                onClick={() => dispatch.mutate(true)}
              >
                释放并清除
              </Button>
            </div>
          )}
          {dispatch.error && <Notice title="调度操作未完成" error>{dispatch.error.message}</Notice>}
        </CardContent>
      </Card>
      <Card className="gap-3 p-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <Tabs value={filter} onValueChange={setFilter}>
            <TabsList className="h-auto flex-wrap">
              {Object.entries(kinds).map(([id, t]) => (
                <TabsTrigger value={id} key={id}>
                  {t}
                </TabsTrigger>
              ))}
            </TabsList>
          </Tabs>
          <SearchField placeholder="搜索账号、供应商、模型或渠道" aria-label="搜索资源"
            value={search} onChange={(e) => setSearch(e.target.value)} onClear={() => setSearch("")} />
        </div>
        {sync.error && <Notice title="资源更新失败" error>{sync.error.message}</Notice>}
        {list.isError ? (
          <Notice title="无法读取算力资源" error retry={() => list.refetch()} />
        ) : list.isPending ? (
          <LoadingRows label="正在读取算力资源…" />
        ) : !visible.length ? (
          <Empty description={rows.length ? "试试清除搜索或选择全部状态。" : "供应商授权并完成渠道配置后，资源会出现在这里。"}
            action={rows.length > 0 && <Button variant="outline" onClick={() => { setSearch(""); setFilter("all"); }}>清除筛选</Button>}>
            暂无匹配的独立渠道资源
          </Empty>
        ) : (
          <Table>
            <TableHeader>
              <TableRow>
                {[
                  "算力账号",
                  "调度状态",
                  "健康检查",
                  "渠道",
                  "平台准入",
                  "操作",
                ].map((h) => (
                  <TableHead key={h}>{h}</TableHead>
                ))}
              </TableRow>
            </TableHeader>
            <TableBody>
              {visible.map((n) => (
                <TableRow key={n.ID}>
                  <TableCell>
                    {n.Name}
                    <p className="text-xs text-muted-foreground">
                      {names[n.Provider]} · 供应商 {n.OwnerName || n.OwnerUsername || "未设置名称"}
                    </p>
                  </TableCell>
                  <TableCell>
                    <Badge
                      tone={
                        n.Eligible ? (n.Busy ? "info" : "success") : "neutral"
                      }
                    >
                      {reason(n)}
                    </Badge>
                  </TableCell>
                  <TableCell>
                    {n.Health}
                    <p className="text-xs text-muted-foreground">
                      {n.Checked
                        ? new Date(n.Checked).toLocaleString()
                        : "尚未检查"}
                    </p>
                  </TableCell>
                  <TableCell>
                    #{n.Channel} ·{" "}
                    {["未知", "启用", "停用", "自动禁用"][n.Status] ?? "异常"}
                  </TableCell>
                  <TableCell>
                    <Label>
                      <Switch
                        aria-label={n.Name + " 平台准入"}
                        checked={n.Enabled}
                        disabled={sync.isPending}
                        onCheckedChange={(Enabled) =>
                          sync.mutate({ ID: n.ID, Enabled })
                        }
                      />
                    </Label>
                  </TableCell>
                  <TableCell>
                    <Button
                      variant="outline"
                      size="sm"
                      disabled={sync.isPending}
                      onClick={() => sync.mutate({ ID: n.ID })}
                    >
                      检查
                    </Button>
                    <Panel
                      side="right"
                      title="资源详情"
                      trigger={
                        <Button size="sm" variant="ghost">
                          详情
                        </Button>
                      }
                    >
                      <div className="grid gap-4">
                        <strong>{n.Name}</strong>
                        <p>
                          资源 #{n.ID} · 分组 #{n.Group} · 上游账号 #{n.Account}
                        </p>
                        <p>供应商开关 · {n.Active ? "开启" : "关闭"}</p>
                        <p>渠道模型</p>
                        <div className="flex flex-wrap gap-2">
                          {n.Models.map((m) => (
                            <Badge key={m}>{m}</Badge>
                          ))}
                        </div>
                      </div>
                    </Panel>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </Card>
    </>
  );
}
