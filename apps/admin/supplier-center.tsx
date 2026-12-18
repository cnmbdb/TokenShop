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
type Source = {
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
function AddSource({ enabled }: { enabled: boolean }) {
  const start = useMutation({
    mutationFn: (name: string) =>
      api<{ url: string }>("center/start", { Name: name }),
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
        <div className="flex items-center justify-between">
          <strong>OpenAI OAuth</strong>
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
            : "请管理员配置 HTTPS 回调与 Sub2API 隔离分组后再添加。"}
        </p>
        {start.error && <p role="alert">{start.error.message}</p>}
        <Button disabled={!enabled || start.isPending}>前往 OpenAI 授权</Button>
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
          <AddSource enabled={data.Enabled} />
        </CardHeader>
        <CardContent className="grid min-w-0 gap-3">
          <CardDescription>
            开关仅控制 TokenShop 资源状态。暂停不会撤销上游授权。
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
                  {["账号", "状态", "添加时间", "操作"].map((t) => (
                    <TableHead key={t}>{t}</TableHead>
                  ))}
                </TableRow>
              </TableHeader>
              <TableBody>
                {data.Accounts.map((v) => (
                  <TableRow key={v.ID}>
                    <TableCell>
                      {v.Name}
                      <p className="text-xs text-muted-foreground">
                        OpenAI · #{v.ID}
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
