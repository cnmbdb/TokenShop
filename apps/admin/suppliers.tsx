import { SupplierCenter } from "./supplier-center";
import { useQuery, useMutation } from "@tanstack/react-query";
import { useState } from "react";
import { api, type User } from "./identity";
import {
  Tabs,
  TabsList,
  TabsTrigger,
  Label,
  AlertDialog,
  AlertDialogTrigger,
  AlertDialogContent,
  AlertDialogHeader,
  AlertDialogFooter,
  AlertDialogTitle,
  AlertDialogDescription,
  AlertDialogAction,
  AlertDialogCancel,
  Separator,
  Badge,
  Button,
  Input,
  Textarea,
  Empty, LoadingRows, Notice,
  Card,
} from "./components/ui";
const states = {
  pending: "待审核",
  approved: "已通过",
  rejected: "已驳回",
  suspended: "已暂停",
};
type Entry = {
  ID: number;
  Name: string;
  Email: string;
  Description: string;
  Reason: string;
  Revision: number;
  Updated: string;
  Status: keyof typeof states;
};
export function Suppliers({
  user,
  review = false,
}: {
  user: User;
  review?: boolean;
}) {
  const path = review ? "suppliers" : "supplier";
  const [filter, set] = useState("");
  const list = useQuery({
    queryKey: [path, user.ID],
    queryFn: () => api<Entry[]>(path),
    refetchInterval: 30000,
    retry: false,
  });
  const submit = useMutation({
    mutationFn: (data: unknown) => api(path, data),
    onSuccess: async () => {
      await list.refetch();
    },
  });
  const mine = list.data?.[0];
  if (!review && mine?.Status === "approved" && !list.isError)
    return <SupplierCenter id={user.ID} name={mine.Name} />;
  const visible = list.data?.filter(
    (item) => !filter || item.Status === filter,
  );
  return (
    <section className="space-y-4">
      <div className="flex items-center justify-between gap-3">
        <h2 className="text-lg font-semibold">
          {review ? "供应商审核" : mine ? "供应商中心" : "供应商入驻"}
        </h2>
        <Button
          variant="outline"
          size="sm"
          disabled={list.isFetching}
          onClick={() => {
            submit.reset();
            list.refetch();
          }}
        >
          刷新
        </Button>
      </div>
      {review && (
        <Tabs
          value={filter || "all"}
          onValueChange={(v) => set(v === "all" ? "" : v)}
        >
          <TabsList
            aria-label="审核状态"
            className="h-auto max-w-full flex-wrap justify-start bg-card p-1 shadow-sm"
          >
            {Object.entries({ all: "全部", ...states }).map(([id, name]) => (
              <TabsTrigger
                className="flex-none gap-2 px-3 py-2 data-[state=active]:bg-accent"
                key={id}
                value={id}
              >
                {name}
                <span className="text-xs tabular-nums">
                  {list.data?.filter((v) => id === "all" || v.Status === id)
                    .length ?? 0}
                </span>
              </TabsTrigger>
            ))}
          </TabsList>
        </Tabs>
      )}
      {submit.error && <Notice title="供应商操作未完成" error>{submit.error.message}</Notice>}
      {list.isPending ? (
        <LoadingRows label="正在读取供应商申请…" />
      ) : list.isError ? (
        <Notice title="无法读取供应商申请" error retry={() => list.refetch()} />
      ) : (
        <>
          {visible?.map((v) => (
            <Card key={v.ID + ":" + v.Revision} className="gap-3 p-4 break-all">
              <div className="flex items-center justify-between gap-2">
                <strong>{v.Name}</strong>
                <Badge
                  tone={
                    v.Status === "approved"
                      ? "success"
                      : v.Status === "pending"
                        ? "warning"
                        : "danger"
                  }
                >
                  {states[v.Status]}
                </Badge>
              </div>
              <p className="text-xs text-muted-foreground">
                #{v.ID} · {v.Email} · {new Date(v.Updated).toLocaleString()}
              </p>
              <p className="whitespace-pre-wrap">{v.Description}</p>
              {v.Reason && <p>审核反馈：{v.Reason}</p>}
              {review && v.ID !== user.ID && v.Status !== "rejected" && (
                <Review v={v} busy={submit.isPending} save={submit.mutate} />
              )}
            </Card>
          ))}
          {review && !visible?.length && <Empty description="新的供应商申请会显示在这里。" action={filter && <Button variant="outline" onClick={() => set("")}>查看全部</Button>}>暂无符合条件的申请</Empty>}
          {!review && (!mine || mine.Status === "rejected") && (
            <form
              key={mine?.Revision ?? 0}
              className="grid gap-4"
              onSubmit={(e) => {
                e.preventDefault();
                submit.mutate({
                  ...Object.fromEntries(new FormData(e.currentTarget)),
                  Revision: mine?.Revision ?? 0,
                });
              }}
            >
              <Label className="grid gap-2">
                供应商名称
                <Input
                  name="Name"
                  required
                  maxLength={48}
                  defaultValue={mine?.Name}
                />
              </Label>
              <Label className="grid gap-2">
                供应说明
                <Textarea
                  name="Description"
                  required
                  maxLength={500}
                  defaultValue={mine?.Description}
                  placeholder="可提供的模型、授权范围及可用容量"
                />
              </Label>
              <p className="text-xs text-muted-foreground">
                请勿填写密码、Cookie 或访问密钥。
              </p>
              <Button disabled={submit.isPending}>
                {mine ? "重新提交" : "提交入驻申请"}
              </Button>
            </form>
          )}
        </>
      )}
    </section>
  );
}

function Review({
  v,
  busy,
  save,
}: {
  v: Entry;
  busy: boolean;
  save: (data: unknown) => void;
}) {
  const [reason, set] = useState("");
  const actions =
    v.Status === "pending"
      ? ["approved", "rejected"]
      : v.Status === "approved"
        ? ["suspended"]
        : ["approved"];
  return (
    <>
      <Separator />
      <div className="flex flex-wrap justify-end gap-2">
        {actions.map((status) => {
          const negative = status !== "approved";
          const label =
            status === "approved"
              ? v.Status === "pending"
                ? "通过"
                : "恢复"
              : status === "rejected"
                ? "驳回"
                : "暂停";
          return (
            <AlertDialog key={status} onOpenChange={() => set("")}>
              <AlertDialogTrigger asChild>
                <Button
                  disabled={busy}
                  variant={negative ? "outline" : "default"}
                >
                  {label}
                </Button>
              </AlertDialogTrigger>
              <AlertDialogContent>
                <AlertDialogHeader>
                  <AlertDialogTitle>{label}供应商申请</AlertDialogTitle>
                  <AlertDialogDescription className="break-all">
                    {v.Name} · {v.Email}。审核反馈将对会员可见。
                  </AlertDialogDescription>
                </AlertDialogHeader>
                <Label className="grid gap-2">
                  审核反馈{negative ? "（必填）" : "（选填）"}
                  <Textarea
                    value={reason}
                    maxLength={300}
                    onChange={(e) => set(e.target.value)}
                  />
                </Label>
                <AlertDialogFooter>
                  <AlertDialogCancel>取消</AlertDialogCancel>
                  <AlertDialogAction
                    disabled={busy || (negative && !reason.trim())}
                    onClick={() =>
                      save({
                        ID: v.ID,
                        Revision: v.Revision,
                        Status: status,
                        Reason: reason.trim(),
                      })
                    }
                  >
                    确认{label}
                  </AlertDialogAction>
                </AlertDialogFooter>
              </AlertDialogContent>
            </AlertDialog>
          );
        })}
      </div>
    </>
  );
}
