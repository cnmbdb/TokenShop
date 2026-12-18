import { names, stages } from "./supplier-center";
import { useQuery } from "@tanstack/react-query";
import {
  CardHeader,
  CardTitle,
  CardContent,
  Table,
  TableHeader,
  TableRow,
  TableCell,
  TableHead,
  TableBody,
  Empty,
  Skeleton,
} from "./components/ui";
import { useMutation } from "@tanstack/react-query";
import { api } from "./identity";
import { Button, Card, PageTitle, Badge } from "./components/ui";
function Connection({ sub = false }: { sub?: boolean }) {
  const test = useMutation({
    mutationFn: () =>
      api<{ status: string; ms: number }>(
        "integrations/" + (sub ? "sub2api" : "new-api"),
        {},
      ),
  });
  return (
    <Card className="p-6">
      <h2 className="text-lg font-semibold">{sub ? "Sub2API" : "New API"}</h2>
      <p>
        {sub
          ? "读取分组列表，优先使用管理密钥，未设置时使用临时 JWT。"
          : "读取渠道列表首页，验证管理员 ID 和访问令牌。"}
      </p>
      <div className="grid gap-1 text-muted-foreground">
        服务端环境变量
        {(sub
          ? ["SUB2API_URL", "SUB2API_ADMIN_API_KEY", "SUB2API_ADMIN_JWT"]
          : ["NEW_API_URL", "NEW_API_USER_ID", "NEW_API_ACCESS_TOKEN"]
        ).map((key) => (
          <code className="text-xs" key={key}>
            {key}
          </code>
        ))}
      </div>
      <div className="mt-auto flex flex-wrap items-center justify-between gap-3">
        <span aria-live="polite">
          {test.isPending ? (
            "测试中…"
          ) : test.error ? (
            test.error.message
          ) : test.data ? (
            <>
              <Badge
                tone={test.data.status === "已连接" ? "success" : "warning"}
              >
                {test.data.status}
              </Badge>{" "}
              {test.data.ms} ms
            </>
          ) : (
            "尚未测试"
          )}
        </span>
        <Button disabled={test.isPending} onClick={() => test.mutate()}>
          测试连接
        </Button>
      </div>
    </Card>
  );
}
export function Integrations() {
  return (
    <>
      <PageTitle
        title="系统集成"
        description="仅检查管理接口的读取权限，不创建渠道、不调用模型。"
      />
      <div className="grid gap-5 lg:grid-cols-2">
        <Connection sub />
        <Connection />
      </div>
      <Bindings />
    </>
  );
}
type Binding = {
  ID: number;
  Owner: number;
  Group: number;
  Account: number;
  Service: number;
  Key: number;
  Channel: number;
  Provider: string;
  Stage: string;
};
function Bindings() {
  const q = useQuery({
    queryKey: ["provisioning"],
    queryFn: () => api<Binding[]>("provisioning"),
    retry: false,
  });
  return (
    <Card className="min-w-0">
      <CardHeader className="flex justify-between items-center">
        <CardTitle>自动配置记录</CardTitle>
        <Button
          variant="outline"
          size="sm"
          disabled={q.isFetching}
          onClick={() => q.refetch()}
        >
          刷新
        </Button>
      </CardHeader>
      <CardContent className="space-y-3">
        <p className="text-muted-foreground">
          显示最多 100
          条，待核对优先。请按资源名称核对上游记录，确认结果前不要重复建号。
        </p>
        {q.isPending ? (
          <Skeleton className="h-20" />
        ) : q.error ? (
          <Empty>记录加载失败</Empty>
        ) : q.data.length === 0 ? (
          <Empty>暂无自动配置记录</Empty>
        ) : (
          <Table>
            <TableHeader>
              <TableRow>
                {[
                  "资源名称",
                  "平台",
                  "配置阶段",
                  "分组 ID",
                  "账号 ID",
                  "服务用户 ID",
                  "密钥 ID",
                  "渠道 ID",
                ].map((t) => (
                  <TableHead key={t}>{t}</TableHead>
                ))}
              </TableRow>
            </TableHeader>
            <TableBody>
              {q.data.map((v) => (
                <TableRow key={v.ID}>
                  <TableCell>
                    tokenshop-{v.Owner}-{v.ID}
                  </TableCell>
                  <TableCell>{names[v.Provider]}</TableCell>
                  <TableCell>
                    <Badge tone={v.Stage === "ready" ? "success" : "warning"}>
                      {stages[v.Stage] ?? "待核对"}
                    </Badge>
                  </TableCell>
                  {[v.Group, v.Account, v.Service, v.Key, v.Channel].map(
                    (id, i) => (
                      <TableCell key={i}>{id || "—"}</TableCell>
                    ),
                  )}
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </CardContent>
    </Card>
  );
}
