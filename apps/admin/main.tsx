import React, { useState } from "react";
import { createRoot } from "react-dom/client";
import {
  QueryClient,
  QueryClientProvider,
  useQuery,
} from "@tanstack/react-query";
import { Card, CardContent } from "./card";
import "./style.css";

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

function App() {
  const [scenario, set] = useState("normal");
  const { data, isError, refetch } = useQuery<Result>({
    queryKey: ["verify", scenario],
    retry: false,
    queryFn: async () => {
      const res = await fetch("/api/demo/verify?scenario=" + scenario);
      if (!res.ok) throw Error();
      return res.json();
    },
  });
  return (
    <main className="mx-auto max-w-3xl px-4 py-10 text-zinc-900">
      <header className="flex justify-between border-b pb-5">
        <strong>TokenShop / 运营后台</strong>
        <span className="text-sm text-amber-700">模拟环境</span>
      </header>
      <h1 className="mt-10 text-3xl font-semibold">来源核对</h1>
      <p className="my-3 text-sm text-zinc-500">
        切换测试场景，检查派单与回执是否一致。模拟数据不会触发扣款或分润。
      </p>
      <div className="my-6 flex flex-wrap gap-2">
        {Object.entries(scenarios).map(([id, title]) => (
          <button
            key={id}
            onClick={() => set(id)}
            aria-pressed={scenario === id}
            className="cursor-pointer rounded-lg border px-3 py-2 text-sm aria-pressed:bg-zinc-900 aria-pressed:text-white"
          >
            {title}
          </button>
        ))}
      </div>
      <Card>
        <CardContent aria-live="polite">
          {isError ? (
            <button onClick={() => refetch()}>
              无法连接核对服务，点击重试
            </button>
          ) : !data ? (
            "核对中…"
          ) : (
            <>
              <strong
                className={
                  data.status === "matched"
                    ? "text-emerald-700"
                    : "text-amber-700"
                }
              >
                {messages[data.status]}
              </strong>
              <table className="mt-4 w-full text-left text-sm">
                <thead>
                  <tr>
                    <th>字段</th>
                    <th>派单及计量</th>
                    <th>上游回执</th>
                  </tr>
                </thead>
                <tbody>
                  {(Object.keys(labels) as (keyof Trace)[]).map((k) => (
                    <tr key={k} className="border-t">
                      <td className="py-3 text-zinc-500">{labels[k]}</td>
                      <td>{data.expected[k]}</td>
                      <td
                        className={
                          data.actual[k] !== data.expected[k]
                            ? "font-semibold text-rose-700"
                            : ""
                        }
                      >
                        {data.status === "pending" ? "—" : data.actual[k]}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </>
          )}
        </CardContent>
      </Card>
    </main>
  );
}
createRoot(document.getElementById("root")!).render(
  <QueryClientProvider client={new QueryClient()}>
    <App />
  </QueryClientProvider>,
);
