import { api } from "./identity";
const scenarios = {
  normal: "正常调用",
  "wrong-account": "账号错派",
  "wrong-channel": "渠道错派",
  usage: "用量差异",
  missing: "回执缺失",
};
const labels = {
  Request: "请求编号",
  Model: "模型",
  Account: "来源账号",
  Group: "Sub2API 分组",
  Channel: "New API 渠道",
  Input: "输入 Token",
  Output: "输出 Token",
};
const messages = {
  matched: "核对一致",
  pending: "等待回执，暂停分润",
  mismatch: "存在差异，暂停分润",
  invalid: "派单记录无效",
};
type Trace = Record<keyof typeof labels, string | number>;
type Result = { expected: Trace; actual: Trace; status: keyof typeof messages };
import { useState } from "react";
import { useQueries } from "@tanstack/react-query";
import {
  RefreshCw,
  ArrowUpRight,
  Layers,
  CheckCircle2,
  Clock3,
  AlertTriangle,
} from "lucide-react";
import {
  Button,
  Card,
  SearchField, SelectField, Notice,
  Badge,
  PageTitle,
  Panel,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  Skeleton,
  Empty,
  tones,
} from "./components/ui";
import { cn } from "./utils";
const states = {
  all: ["全部场景", "info", Layers],
  matched: ["核对一致", "success", CheckCircle2],
  mismatch: ["存在差异", "danger", AlertTriangle],
  pending: ["等待回执", "warning", Clock3],
  invalid: ["无效数据", "danger", AlertTriangle],
  error: ["连接失败", "danger", AlertTriangle],
  loading: ["核对中", "neutral", Clock3],
} as const;
type Status = keyof typeof states;
function Details({ data }: { data: Result }) {
  return (
    <>
      <p className="mb-4 font-medium">{messages[data.status]}</p>
      <Table>
        <TableHeader>
          <TableRow>
            {["字段", "派单及计量", "上游回执"].map((x) => (
              <TableHead key={x}>{x}</TableHead>
            ))}
          </TableRow>
        </TableHeader>
        <TableBody>
          {(Object.keys(labels) as (keyof Trace)[]).map((k) => (
            <TableRow key={k}>
              <TableCell>{labels[k]}</TableCell>
              <TableCell>{data.expected[k]}</TableCell>
              <TableCell
                className={
                  data.expected[k] !== data.actual[k]
                    ? "text-destructive font-medium"
                    : ""
                }
              >
                {data.status === "pending" ? "—" : data.actual[k]}
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </>
  );
}
export function Verify({ overview }: { overview: boolean }) {
  const [search, set] = useState("");
  const [filter, choose] = useState<Status>("all");
  const results = useQueries({
    queries: Object.keys(scenarios).map((id) => ({
      queryKey: ["verify", id],
      retry: false,
      staleTime: 30000,
      queryFn: async (): Promise<Result> => {
        return api<Result>("demo/verify?scenario=" + id);
      },
    })),
  });
  const rows = Object.entries(scenarios).map(([id, name], i) => {
    const r = results[i];
    const status: Status = r.isError ? "error" : (r.data?.status ?? "loading");
    return { id, name, status, r };
  });
  const busy = results.some((r) => r.isFetching);
  const filtered = rows.filter(
    (x) =>
      (filter === "all" || x.status === filter) &&
      (x.name + x.id).includes(search.trim().toLowerCase()),
  );
  return (
    <>
      <PageTitle
        title={overview ? "工作台" : "来源核对"}
        description="模拟派单与上游回执核对，不会触发真实扣款或分润。"
        action={
          <Button
            disabled={busy}
            onClick={() => results.forEach((r) => r.refetch())}
          >
            <RefreshCw className={busy ? "animate-spin" : ""} />
            {busy ? "核对中" : "重新核对"}
          </Button>
        }
      />
      {overview && rows.some(({ status }) => status === "error") && (
        <Notice title="有场景暂未完成核对" error retry={() => results.forEach((r) => { if (r.isError) void r.refetch(); })}>
          可重试失败的场景，不影响已经返回的记录。
        </Notice>
      )}
      {overview && (
        <div className="grid grid-cols-2 gap-3 xl:grid-cols-4">
          {(["all", "matched", "mismatch", "pending"] as const).map((id) => {
            const [title, tone, Icon] = states[id];
            return (
              <Card key={id} className="gap-4 p-4 lg:p-5">
                <div className="flex items-center justify-between text-muted-foreground">
                  {title}
                  <span className={cn("rounded-lg p-2", tones[tone])}>
                    <Icon size={18} />
                  </span>
                </div>
                <strong className="text-3xl tabular-nums">
                  {rows.filter((x) => id === "all" || x.status === id).length}
                </strong>
              </Card>
            );
          })}
        </div>
      )}
      <Card className="gap-0 py-0">
        <div className="flex flex-wrap items-center justify-between gap-3 p-5">
          <h2 className="text-base font-semibold">核对场景</h2>
          {overview ? (
            <Button variant="ghost" asChild>
              <a href="#/verify">
                查看全部
                <ArrowUpRight />
              </a>
            </Button>
          ) : (
            <div className="flex flex-wrap gap-2">
              <SearchField aria-label="搜索场景" placeholder="搜索场景" value={search}
                onChange={(e) => set(e.target.value)} onClear={() => set("")} />
              <SelectField label="核对状态" value={filter} onValueChange={(v) => choose(v as Status)}
                items={Object.entries(states).map(([value, [label]]) => ({ value, label }))} />

            </div>
          )}
        </div>
        <Table>
          <TableHeader className="bg-muted/70">
            <TableRow>
              {["测试场景", "预期账号", "预期渠道", "核对状态", "操作"].map(
                (label, i) => (
                  <TableHead
                    key={label}
                    className={cn(
                      "px-3 lg:px-6",
                      i === 1 || i === 2 ? "hidden sm:table-cell" : "",
                      i === 4 && "text-right",
                    )}
                  >
                    {label}
                  </TableHead>
                ),
              )}
            </TableRow>
          </TableHeader>
          <TableBody>
            {filtered.map(({ id, name, status, r }) => (
              <TableRow key={id}>
                <TableCell className="p-3 font-medium lg:px-6">
                  {name}
                  <span className="mt-1 hidden font-mono text-xs text-muted-foreground sm:block">
                    {id}
                  </span>
                </TableCell>
                {[r.data?.expected.Account, r.data?.expected.Channel].map(
                  (v, i) => (
                    <TableCell
                      className="hidden px-3 font-mono sm:table-cell lg:px-6"
                      key={i}
                    >
                      {r.isError || !v ? "—" : "#" + v}
                    </TableCell>
                  ),
                )}
                <TableCell className="px-3 lg:px-6">
                  {status === "loading" ? (
                    <Skeleton className="h-5 w-18" />
                  ) : (
                    <Badge tone={states[status][1]}>{states[status][0]}</Badge>
                  )}
                </TableCell>
                <TableCell className="text-right lg:px-6">
                  {r.isError ? (
                    <Button
                      size="sm"
                      variant="outline"
                      onClick={() => r.refetch()}
                    >
                      重试
                    </Button>
                  ) : (
                    r.data && (
                      <Panel
                        title={name}
                        side="right"
                        trigger={
                          <Button size="sm" variant="outline">
                            详情
                          </Button>
                        }
                      >
                        <Details data={r.data} />
                      </Panel>
                    )
                  )}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
        {!filtered.length && (
          <Empty description="可以更换关键词或核对状态。" action={
            <Button variant="outline" onClick={() => { choose("all"); set(""); }}>清除筛选</Button>
          }>没有符合条件的场景</Empty>
        )}
      </Card>
    </>
  );
}
