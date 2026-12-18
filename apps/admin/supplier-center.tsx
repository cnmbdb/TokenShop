import { useState, useEffect } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import {
  Plus,
  RefreshCw,
  Wallet,
  CalendarDays,
  Clock,
  ChartNoAxesCombined,
  BadgeCheck,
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
  Skeleton,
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
function AddSource({ providers }: { providers: Record<string, boolean> }) {
  const [provider, select] = useState(
    Object.keys(names).find((p) => providers[p]) ?? "openai",
  );
  const enabled = providers[provider];
  const start = useMutation({
    mutationFn: (name: string) =>
      api<{ url: string }>("center/start", { Name: name, Provider: provider }),
    onSuccess: (value) => location.assign(value.url),
  });
  return (
    <Panel
      title="添加算力账号"
      trigger={
        <Button size="sm">
          <Plus />
          添加账号
        </Button>
      }
    >
      <form
        className="grid gap-5"
        onSubmit={(e) => {
          e.preventDefault();
          start.mutate(String(new FormData(e.currentTarget).get("name")));
        }}
      >
        <Tabs
          value={provider}
          onValueChange={(v) => {
            start.reset();
            select(v);
          }}
        >
          <TabsList className="w-full" aria-label="授权服务商">
            {Object.entries(names).map(([id, title]) => (
              <TabsTrigger disabled={start.isPending} key={id} value={id}>
                {title}
              </TabsTrigger>
            ))}
          </TabsList>
        </Tabs>
        <div className="flex items-center justify-between">
          <strong>{names[provider]} OAuth</strong>
          <Badge tone={enabled ? "success" : "neutral"}>
            {enabled ? "可授权" : "待配置"}
          </Badge>
        </div>
        <Label className="grid gap-2">
          账号别名
          <Input
            name="name"
            required
            maxLength={48}
            placeholder="例如 主账号"
            disabled={!enabled}
          />
        </Label>
        <p className="text-sm text-muted-foreground">
          {enabled
            ? "请在当前浏览器完成授权。Sub2API 管理凭证，新账号默认暂停。"
            : "请管理员检查 HTTPS 回调、授权客户端和自动配置参数。"}
        </p>
        {start.error && <p role="alert">{start.error.message}</p>}
        <Button disabled={!enabled || start.isPending}>
          前往 {names[provider]} 授权
        </Button>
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
  if (q.isPending) return <Skeleton className="h-48" />;
  if (q.isError)
    return (
      <Empty>
        {q.error.message}
        <Button onClick={() => q.refetch()}>重试</Button>
      </Empty>
    );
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
            开关仅控制 TokenShop
            资源状态。新渠道默认禁用，开关不会改变上游渠道状态或撤销授权。
          </CardDescription>
          {(notice || change.error || change.isPending) && (
            <p role="status">
              {change.isPending ? "处理中…" : change.error?.message || notice}
            </p>
          )}
          {data.Accounts.length === 0 ? (
            <Empty>暂无算力账号</Empty>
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
