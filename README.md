# TokenShop

AI 算力供应、会员调用与收益对账平台。Sub2API 与 New API 使用独立官方镜像。

main 保存稳定版本，dev 用于日常开发。

## 开发环境

使用 PostgreSQL 16、Go 1.23.12+、Node.js 22.12+。以下 Bash 命令在仓库根目录执行。首次运行时生成本地数据库口令，后续复用已忽略的 .env 文件。已有数据库可直接设置 DATABASE_URL，跳过 Compose。

```bash
(umask 077; test -f .env || echo "POSTGRES_PASSWORD=$(openssl rand -hex 24)" > .env)
source .env
docker compose up -d --wait postgres
export DATABASE_URL="postgres://tokenshop:${POSTGRES_PASSWORD}@127.0.0.1:5432/tokenshop?sslmode=disable"
export APP_ORIGIN=http://127.0.0.1:5173
cd server
go test ./...
```

首次启动前，在同一终端初始化超级管理员。替换下面的邮箱，使用至少 12 个字符、最多 256 字节的独立密码。初始化仅在尚无超级管理员时允许，不会升级已有会员。密码从标准输入读取。数据库版本迁移在初始化和启动时自动运行。

```bash
read -rs -p 'Admin password: ' ADMIN_PASSWORD; echo
printf '%s\n' "$ADMIN_PASSWORD" | go run . bootstrap owner@example.com
unset ADMIN_PASSWORD
```

确认初始化成功后，在 server 目录执行 `go run .`。另开终端从仓库根目录运行前端。

```bash
cd apps/admin && npm ci && npm run dev -- --host 127.0.0.1 --strictPort
```

访问 http://127.0.0.1:5173 。前端构建使用 `npm run build`。数据库集成测试需另设 TEST_DATABASE_URL，使用专用测试库的 lib/pq 键值格式连接串，并允许创建测试 schema。执行 `go test -count=1 -v ./...`。未设置时会跳过集成测试。

## 账号与权限

公开注册默认仅创建普通会员，可登录、改密和退出。注册邮箱目前仅作登录标识，尚未验证邮箱归属。授予管理权限前必须独立核实身份。内置运营专员可查看工作台及来源核对。超级管理员可创建账号、编辑其他账号、停用、撤销会话、分配角色。禁止修改自己的角色和状态。每人一个角色，自定义角色可组合来源核对、查看账号、查看审计日志三项权限。修改角色或账号会撤销受影响用户的全部会话。

- `#/users` 账号管理，支持搜索邮箱和角色。
- `#/roles` 角色权限，内置角色只读，分配中的角色不能删除。
- `#/audit` 最近 100 条成功登录、改密和管理操作。
- Argon2id 密码哈希，随机会话凭证仅保存摘要，12 小时到期。写请求检查 Origin 和 JSON 类型。非本地部署需 HTTPS 同源反代 /api，APP_ORIGIN 填精确来源，不带尾部斜杠。
- 开发默认按直接连接 IP 限制登录与注册合计每 10 分钟 100 次，同一邮箱每种操作 10 次。反代后会共享代理地址额度，正式上线前需配置可信代理和入口限流。上线前另需完成邮箱验证、找回密码及管理员多因素认证。

当前仅比较模拟的派单计量记录和回执。真实接入前需验证跨系统请求编号、渠道限制、实际来源和用量口径。未接入钱包或分润，禁止用于真实结算。

## 后台界面

- `#/overview` 工作台汇总五个模拟场景。统计只反映当前模拟结果。
- `#/verify` 按场景和状态筛选，打开详情核对派单与回执。
- `#/components` 交互预览。主题、侧栏折叠偏好按浏览器保存。

新增页面时在 apps/admin/main.tsx 的 menus 中登记导航，并在主内容区挂载页面。通用组件统一从 components/ui 导入。Button、Card、Table、Input、Textarea、Skeleton、Separator 基于 shadcn/ui New York；Panel 通过 side 属性切换对话框与左右抽屉。Switch 统一使用绿色启用态。主题变量集中在 style.css。页面优先使用语义色和 PageTitle，表格窄屏保留主要字段与详情入口。

## 系统集成

超级管理员登录后打开 `#/integrations`。将以下变量注入 Go 服务环境并重启。地址使用服务根地址，不带 /api。使用 HTTPS 或隔离的内部网络。不要将管理凭证写入前端或提交至仓库。

| 服务 | 地址 | 鉴权 |
| --- | --- | --- |
| Sub2API | SUB2API_URL | SUB2API_ADMIN_API_KEY |
| New API | NEW_API_URL | NEW_API_USER_ID 和 NEW_API_ACCESS_TOKEN（不带 Bearer 前缀） |

点击测试连接会记录审计事件，分别读取分组或渠道。超时 5 秒，不跟随重定向。成功仅代表对应读取接口通过检查，实际派单和用量归属仍需独立验证。

服务器单机部署见 [部署包说明](deploy/README.md)。

### 真实上游联调

Sub2API 0.2.30 可在未设置 SUB2API_ADMIN_API_KEY 时通过 SUB2API_ADMIN_JWT 传入临时管理员访问令牌（不含 Bearer 前缀）。登录令牌到期后需要更新。旧版密钥停止新建时，请使用官方权限管理密钥并核验分组读取范围。若出现合规确认提示，由实例管理员阅读并自行决定是否接受。程序不会自动确认。

在隔离的测试环境设置 TEST_DATABASE_URL、两组服务端连接变量和 TEST_LIVE_UPSTREAMS=1 后，在 server 运行 `go test -count=1 -v -run TestIdentity`。检查登录、角色限制、真实分组和渠道读取。该测试不发送推理请求，不验证付费结算。不要使用生产数据库和生产凭证。

## 供应商入驻

普通会员登录后填写供应说明，超级管理员在 #/suppliers 审核。驳回可修改重提，通过后可暂停或恢复。每次变更保留快照，旧版本提交返回 409。供应商状态独立于后台角色。使用 TestIdentity 验证入驻和权限隔离。

## 供应商中心

审核通过的普通会员可查看自己的收益和算力账号。收益按上海时间统计，supplier_earnings 每笔事件使用唯一 event_id，金额单位 USD，最多六位小数。退款使用负数冲减。此模块只读账本，尚无生产分润写入器。

### OpenAI OAuth 联调

默认关闭。仅在上游允许该用途且 OAuth 客户端已获准使用 APP_ORIGIN 加根路径 / 作为回调时，配置 HTTPS APP_ORIGIN、SUB2API_URL、管理凭证和 SUB2API_OAUTH_GROUP_ID。凭证需允许生成授权链接和通过 OAuth 创建账号。分组必须是专供入驻的隔离组，禁止向客户开放，不应接入生产路由。不要记录根路径回调查询串。

供应商在原浏览器登录后发起授权。Sub2API 处理 PKCE 和令牌交换。TokenShop 校验供应商、登录会话、分组和十分钟有效的一次性 state。创建的账号在 TokenShop 默认暂停。开关只改变本地状态，不控制上游调度或撤销授权。待核对时请按 tokenshop-会员编号-资源编号 在上游核实，避免重复授权。不要将用户令牌写入 TokenShop。

使用 TestIdentity/ResourceOAuth 和专用 PostgreSQL 测试库验证模拟回调。此测试不代表真实服务商接受回调地址。Claude 和 Gemini 尚未开放。
