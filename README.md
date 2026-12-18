# TokenShop

AI 算力供应、会员调用与收益对账平台。Sub2API 与 New API 使用独立官方镜像。

main 保存稳定版本，dev 用于日常开发。

## 本地运行来源核对演示

使用 Go 1.23+ 和 Node.js 22.12+，分别在两个终端执行以下命令。

```sh
cd server && go test ./... && go run .
```

```sh
cd apps/admin && npm ci && npm run dev
```

打开 Vite 输出的本地地址。管理端使用 React、TanStack Query 和 shadcn/ui Card。运行 npm run build 可检查类型并构建。

当前仅比较模拟的派单计量记录和回执。真实接入前需验证跨系统请求编号、渠道限制、实际来源和用量口径。未接入钱包或分润，禁止用于真实结算。

## 后台界面

- `#/overview` 工作台汇总五个模拟场景。统计只反映当前模拟结果。
- `#/verify` 按场景和状态筛选，打开详情核对派单与回执。
- `#/components` 交互预览。主题、侧栏折叠偏好按浏览器保存。

新增页面时在 apps/admin/main.tsx 的 routes 中登记导航，并在主内容区挂载页面。通用组件统一从 components/ui 导入。Button、Card、Table、Input、Textarea、Skeleton、Separator 基于 shadcn/ui New York；Panel 通过 side 属性切换对话框与左右抽屉。Switch 统一使用绿色启用态。主题变量集中在 style.css。页面优先使用语义色和 PageTitle，表格窄屏保留主要字段与详情入口。
