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
  LoadingRows, Notice,
} from "./components/ui";
import { useMutation } from "@tanstack/react-query";
import { api } from "./identity";
import { Button, Card, PageTitle, Badge, Switch } from "./components/ui";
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
            <Badge tone="danger">连接失败</Badge>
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
      {test.error && <Notice title="连接测试未通过" error>{test.error.message}</Notice>}
    </Card>
  );
}
function CLPolicy(){
 const q=useQuery({queryKey:["cl-policy"],queryFn:()=>api<{AutoAdmit:boolean}>("cl-policy"),retry:false});
 const save=useMutation({mutationFn:(AutoAdmit:boolean)=>api("cl-policy",{AutoAdmit}),onSuccess:()=>q.refetch()});
 if(q.isError)return <Notice error title="自动 CL 策略不可用">{q.error.message}</Notice>;
 return <Card className="gap-2 p-5">
  <label className="flex items-center justify-between gap-4 font-semibold">自动 CL · 新增托售账号自动准入
   <Switch checked={q.data?.AutoAdmit??false} disabled={!q.data||save.isPending||q.isFetching} onCheckedChange={v=>save.mutate(v)}/>
  </label>
  <p className="text-sm text-muted-foreground">仅影响已审核供应商首次开启托售的账号。关闭后仍自动建渠道和定价，需在算力池手动准入。已有渠道和官方后台手动添加的账号不受影响。</p>
  {save.error&&<Notice error title="保存失败">{save.error.message}</Notice>}
 </Card>
}
export function Integrations() {
  return (
    <>
      <PageTitle
        title="系统集成"
        description="检查上游连接和配置自动 CL 准入策略。"
      />
      <div className="grid gap-5 lg:grid-cols-2">
        <Connection sub />
        <Connection />
      </div>
      <CLPolicy />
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
          <LoadingRows label="正在读取配置记录…" />
        ) : q.error ? (
          <Notice title="自动配置记录加载失败" error retry={() => q.refetch()} />
        ) : q.data.length === 0 ? (
          <Empty description="有授权账号触发自动配置后，记录会显示在这里。">暂无自动配置记录</Empty>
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
