# TokenShop

AI 算力供应、会员调用与收益对账平台。Sub2API 与 New API 使用独立官方镜像。

main 保存稳定版本，dev 用于日常开发。

## 一组 Docker 容器启动完整项目

在仓库根目录使用 Docker Compose 2.20 或更新版本。首次安装按 [部署说明](deploy/README.md) 准备 `deploy/.env` 并初始化管理员；已有环境直接复用，不要重新生成口令。

```bash
docker compose config --quiet
docker compose up -d --build --wait
docker compose ps
```

Docker Desktop 的 Containers 页面中，展开 **tokenshop-stack** 即可看到 TokenShop、Sub2API、New API、PostgreSQL 和一个共享 Redis，共 5 个容器。仓库根目录和 `deploy/` 的命令指向同一个项目，不会启动第二套服务。不要另加 `-p` 或设置不同的 `COMPOSE_PROJECT_NAME`，否则 Compose 会另建一套。

- TokenShop：http://127.0.0.1:5173
- Sub2API：http://127.0.0.1:18080
- New API：http://127.0.0.1:13000

整组暂停用 `docker compose stop`，恢复用 `docker compose start`。这两个命令不删除数据卷。

## 前端热更新（复用整套 Docker 数据）

先确保完整项目已经启动。以下命令只重新创建 TokenShop 容器，把后端映射到本机 8080，其他服务和数据不变。Vite 在 5173 提供源码热更新，`/api` 仍代理到同一个 Docker 后端：

```bash
docker compose -f deploy/compose.yaml -f compose.dev-web.yaml up -d --no-deps --no-build --pull never tokenshop
cd apps/admin
npm ci
npm run dev -- --host 127.0.0.1 --port 5173 --strictPort
```

恢复纯 Docker 模式时，先退出 Vite，再回仓库根目录运行 `docker compose up -d --no-deps tokenshop`。两种模式共用本机管理员。

## Go / Vite 源码开发（可选）

此模式只用 Docker 启动开发数据库，和完整项目数据隔离。Vite 与完整项目的 TokenShop 默认共用 5173 端口，启动 Vite 前先停止完整项目的前端（`docker compose stop tokenshop`）。

使用 PostgreSQL 16、Go 1.23.12+、Node.js 22.12+。以下 Bash 命令在仓库根目录执行。首次运行时生成本地数据库口令，后续复用已忽略的 .env 文件。已有数据库可直接设置 DATABASE_URL，跳过 Compose。

```bash
(umask 077; test -f .env || echo "POSTGRES_PASSWORD=$(openssl rand -hex 24)" > .env)
source .env
docker compose -f compose.dev.yaml up -d --wait postgres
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

审核通过的普通会员可查看自己的收益和算力账号。收益按上海时间统计，supplier_earnings 每笔事件使用唯一 event_id，金额单位 USD，最多六位小数。退款使用负数冲减。会员端只读该账本；管理员配置手续费后，后台可将已核实的 New API 原生消费和退款记录入账。

管理员「托售结算」提供三个业务视图：所有供应商（含归档）的成交额、平台手续费、净收益及待结算/已结算余额；按映射渠道查看 New API 消费/退款日志、Token 用量、计费额度；按供应商、日期和状态查看收益流水。日期遵循 Asia/Shanghai，累计余额不受日期影响。读权限为 `settlement.read`，手续费设置为 `settlement.manage`，默认仅 Root 与 New API 管理员，普通会员仅查看本人收益。手续费支持 0–100%、四位小数；首次设置用于未入账历史，后续变更从下一整秒起生效，已入账记录不改写。计算规则为 New API 已扣额度 ÷ 核验的额度单位（USD 等价），手续费 = 成交额 × 比例，供应商净收益 = 成交额 − 手续费；以 PostgreSQL numeric 保留六位小数。退款按原单费率冲减。异步任务差额（补扣/退款）使用原任务的费率、额度单位；仅在原单可唯一核实后入账。无法匹配的异步差额或费率已变更的普通退款列为待核对、暂不入账。

实际订单需现有集成管理令牌具有 `log:read` 和渠道读取权限。只有确认 New API **使用 SQL 日志数据库**（非 ClickHouse 动态显示编号）并设置 `TS_SETTLEMENT_LOG_ID_MODE=sql` 才启用后台自动入账；没有设置手续费的供应商不会被授予默认利润。后台按映射渠道逐窗口读取完整分页、核实日志及渠道归属，记录稳定源 ID 防止重复入账；失败不推进游标，历史已有非本功能账目时从其最后时间之后开始，避免重复计算。同步状态及待核对退款在页面显示。数据超过当前单窗口分页容量时缩小窗口，无法完整读取则停止该资源同步。只保存计费字段、请求编号、异步任务编号的哈希值、费率快照及账本事件，不复制 IP、请求内容、密钥、买家资料或原始元数据。额度折算采用同步时 New API 核验的额度单位；管理员不得随意变更该单位，否则历史未入账的折算需重新核对。账本净收益并非外部实际收款，不代表扣除供应商自身上游成本后的会计利润；不执行结算支付或提现。与 Sub2API 内部服务额度完全分离。

后台菜单精简后默认进入算力资源池等可见业务页面；工作台、来源核对、角色权限、邮件设置及组件库仅隐藏导航入口，原功能、权限、直接路由与数据保留。

### OpenAI OAuth 联调

默认关闭。仅在上游允许该用途且 OAuth 客户端已获准使用 APP_ORIGIN 加根路径 / 作为回调时，配置 HTTPS APP_ORIGIN、SUB2API_URL、管理凭证和 SUB2API_OAUTH_GROUP_ID。凭证需允许生成授权链接和通过 OAuth 创建账号。分组必须是专供入驻的隔离组，禁止向客户开放，不应接入生产路由。不要记录根路径回调查询串。

供应商在原浏览器登录后发起授权。Sub2API 处理 PKCE 和令牌交换。TokenShop 校验供应商、登录会话、分组和十分钟有效的一次性 state。创建的账号在 TokenShop 默认暂停。旧版开关仅修改本地状态。待核对时请按 tokenshop-会员编号-资源编号 在上游核实，避免重复授权。不要将用户令牌写入 TokenShop。

使用 TestIdentity/ResourceOAuth 和专用 PostgreSQL 测试库验证模拟回调。此测试不代表真实服务商接受回调地址。自动配置模式见下文。

## 独立分组与渠道（联调功能，默认关闭）

启用前先在隔离测试环境核验客户端授权范围及使用许可。旧模式仅支持 OpenAI 固定分组。设置 TS_AUTO_PROVISION=true 后，每个新账号使用独立分组，原有资源不迁移。不要在授权中途切换模式。

| 系统 | 服务端配置 |
| --- | --- |
| TokenShop | APP_ORIGIN 使用 HTTPS，OAuth 回调为该来源加 /，代理不得记录回调查询参数 |
| Sub2API | SUB2API_URL、SUB2API_ADMIN_API_KEY 或 SUB2API_ADMIN_JWT，有创建专属组、账号和受限用户的权限。标准模式，需要支持服务用户登录和创建分组密钥 |
| New API | NEW_API_URL、NEW_API_USER_ID、NEW_API_ACCESS_TOKEN，需有渠道写权限。New API 容器必须能访问 SUB2API_URL |
| OpenAI | TS_OPENAI_MODELS，沿用 Sub2API 原生授权 |
| Claude | TS_ANTHROPIC_CLIENT_ID、TS_ANTHROPIC_CLIENT_SECRET、TS_ANTHROPIC_MODELS |
| Gemini | TS_GEMINI_CLIENT_ID、TS_GEMINI_CLIENT_SECRET、TS_GEMINI_MODELS。Compose 将同一客户端传给 Sub2API，使用 AI Studio 模式 |

每个 MODELS 填写该平台获准使用的模型名，多个以英文逗号分隔。不要使用第三方客户端标识代替自有授权。缺少配置时对应入口禁用。Sub2API 0.2.30 内置 Claude、Gemini 流程无法自定义商城回调。这里由 TokenShop 生成 PKCE、验证会话及一次性 state、交换令牌，再将凭证经服务端管理接口交给 Sub2API。TokenShop 不将供应商访问令牌或刷新令牌写入数据库。须使用获准的客户端和回调，确认服务商支持所需权限及刷新方式。未实测真实用户授权、刷新和推理。

系统按顺序创建专属分组、OAuth 账号、仅允许该组的零余额服务用户、分组密钥、独立渠道。New API 使用 ts_会员编号_资源编号 作为独立渠道分组，初始状态禁用。上线前须单独核验服务用户额度、路由和计费。自动配置的独立渠道按下方资源池规则联动。不要将测试渠道直接加入公共组。

跨系统写入不能由单个数据库事务回滚。出现超时或异常时，系统保留阶段和已确认的编号，停止自动创建，不重复使用授权码。管理员在系统集成页按 tokenshop-会员编号-资源编号 核对上游，必要时手动回收未完成资源。暂无自动清理或补偿任务。

## 算力资源池

超级管理员在 `#/pool` 查看自动配置完成的独立资源。新资源默认不准入。平台准入和供应商开关均开启、会员启用、供应商已审核、账号可调度且渠道映射一致时，后台才会启用对应 New API 渠道。请在 TokenShop 控制平台准入，直接在 New API 手动停用的受管渠道可能在下轮检查恢复。上游自动禁用（状态 3）保持隔离。旧版共享组不纳入。

- 检查周期约 30 秒，90 秒没有新鲜结果时停止派单。检查账号状态、过期、限流、过载、临时冷却、分组及渠道绑定，不发送模型请求。配置需支持 Sub2API 账号读取与 New API 渠道读取、状态操作。
- 供应商暂停或会员停用立即阻止新派单。后台异步同步渠道，失败时下轮复查。渠道标识不匹配时不会写入。开关不撤销 OAuth 授权。
- POST /api/pool/dispatch 仅供管理员联调。提交 Model 和唯一 Request（8 到 100 字符），按模型精确匹配，排除本人和忙碌资源，按最近分配时间轮询。每账号一个名额，预留 60 秒。相同编号只返回仍有效的原分配。提交同一 Request 和 Release=true 提前释放。
- 当前只预留资源。推理网关、长请求续约、计费及结算尚未接入。未核验服务账号余额及实际模型可用性。生产前需在真实供应商授权下验收完整请求链路。

## 供应商渠道托售

会员中心的「渠道托售与定价」提供两个入口。自动托售按会员和平台保存规则，只作用于此后完成绑定的新账号。托售账号页可为存量账号单独开启、改价、关闭。默认关闭。托售模型以英文逗号分隔，创建渠道后锁定模型列表。只有已审核供应商可以读写自己的规则。

保留官方 Sub2API 和 New API 镜像。TokenShop 使用 Sub2API 管理密钥或临时管理员 JWT，New API 需要 NEW_API_USER_ID 和 NEW_API_ACCESS_TOKEN，权限须包含渠道读写、启停和系统选项读写。常规供应商托售使用默认模式，保留 TS_AUTO_PROVISION 为空。历史自动开通模式仍有单独的客户端和模型环境变量要求。

1. Sub2API 账号创建并暂停后，数据库在同一事务中为匹配规则的账号排队。后台创建专属组、受限服务用户、分组密钥和禁用的 New API 渠道。旧账号开启托售会将其 Sub2API 分组替换为专属组。
2. New API 以 ts_会员编号_资源编号 为独立渠道组，按 GroupRatio 计价。跟随基准价使用 1 倍，自定义范围 0.01 至 100。改价会短暂下架并回读验证。TokenShop 用数据库锁串行更新整个选项，其他系统请避免同时修改该选项。健康检查通过且已准入时，把该账号的独立分组加入 New API 的 UserUsableGroups，关闭托售、撤销准入或异常下架时移除。不会改动其他组和模型基价。买家需在 New API 选择该分组创建令牌。
3. 管理员在算力池准入后，由健康检查联动上架。账号可调度状态检查不等于实际推理通过。使用前需核实服务用户余额、模型定价和买家路由权限。未配置价格的模型不会自动获得基价。关闭托售保留渠道及分组，以便恢复。
4. 同步报错可重新保存。若显示待核对，先在系统集成页按编号核对已创建的对象，避免重复创建。服务用户和密钥只供系统间路由使用，不向供应商返回。

测试使用独立 PostgreSQL 设置 TEST_DATABASE_URL。TestLocalSale 为可选集成测试，要求全新空白测试库、隔离 New API 容器 ts-sale-qa、独立测试用 Sub2API 和测试管理凭据。仅在设置 TS_SALE_QA 时执行，会创建测试账号、渠道和价格。不要使用生产环境。

托售健康检查会核对 Sub2API 服务用户的专属组、启用状态和正余额，并检查 New API 渠道模型、独立分组实际倍率。如果倍率缺失或与已保存的值不符，系统会尝试停用渠道，需要供应商重新保存以同步定价。上游不可访问时无法保证远端立即停用，请管理员核对远端状态。

普通会员通过供应商审核后，在 TokenShop 会员中心的「托售配置中心」即可添加托售账号，选择 Sub2API 授权方式，并直接设置 New API 托售模型与价格倍率。每个账号的两套内核卡片显示真实同步阶段；绑定后可在同一配置面板修改自身账号并发数、负载因子、优先级、备注、过期设置、启停，以及 New API 托售开关和倍率。系统自动分配专属分组、服务账号、密钥及渠道，会员不能修改其归属、内部额度或平台准入权限。平台开启自动 CL 时，首次开启托售且从未创建渠道/托售记录的账号自动进入准入流程，已有托售记录仍尊重管理员原有准入决定。已创建渠道的模型列表锁定以保证定价映射一致；同步中、待人工核对时禁止重复配置。

新建专属服务用户的初始内部余额由管理员通过 `TS_SERVICE_INITIAL_BALANCE` 设置，默认 900 USD 内部额度（不是支付或会员钱包充值）。默认 `TS_SERVICE_AUTO_REFILL=true`：仅已审核、启用、健康且价格同步的 TokenShop 专属资源，在其服务用户余额不超过初始值 10% 时，通过 Sub2API 原生余额接口补足到初始值，核实到账后继续上架；不会累加 900 或改变其他用户、密钥、计费及收益记录。设 `TS_SERVICE_AUTO_REFILL=false` 停止自动补额；设初始额度 0 则回到手动维护。请根据真实上游成本设置额度并限制开通数量。

### 本机托售回归测试

在开发机运行 `sh deploy/qa/relay.sh`。要求使用本项目的本机 Docker 网络、专用开发 Sub2API、有效的本机管理员 JWT、Python 3 和 Docker。脚本使用临时 PostgreSQL、官方 New API 镜像和模拟模型服务，经过 TokenShop 的真实 HTTP 处理器、队列、Sub2API 与 New API。仅模型响应是固定测试数据。开发 Sub2API 会产生测试用量与审计记录，测试结束后清理临时账号、服务用户和专属分组。不要在生产网络运行。

检查项包括零余额拦截、平台准入、买家分组可见性、两档价格的实际扣额、改价异常下架、暂停恢复与删除。当前扣额断言以镜像默认 gpt-4o 基价为准，升级镜像后如官方定价变化，需要先核对基价。

### 自动 CL

在「系统集成」开启「自动 CL · 新增托售账号自动准入」需要算力池管理权限。默认关闭，不改变已有账号。仅已审核的供应商可在添加账号时选择：

- 跟随平台规则。采用绑定完成时该供应商为该平台保存的默认托售规则。
- 自动 CL 托售。填写模型和倍率，仅本账号生效，覆盖平台规则。
- 仅绑定账号。即使平台已开启自动托售，本次也不创建渠道。

在默认模式（TS_AUTO_PROVISION 留空）使用此功能。管理员须配置两个上游的管理凭据，并为专属服务用户设置合理的初始内部额度或手动分配。零余额不会上架。手动管理仍使用两个上游各自的官方后台。请勿将测试凭据复制到生产环境。

用 `TS_DIRECT_CL=1 sh deploy/qa/relay.sh` 验证自动准入分支。该测试在一次性测试数据库开启策略，并给新建测试服务用户分配 0.05 内部额度。默认的 `sh deploy/qa/relay.sh` 验证手动准入和零余额拦截。两者均使用普通会员提交申请，由独立管理员审核。

前端托售表单回归：在 Node.js 22+ 环境运行 `cd apps/admin && npm ci && npm test`，覆盖继承规则、仅绑定、独立定价以及无效模型和倍率，避免错误配置进入授权和创建渠道流程。
## New API 用户目录与单点登录（本机 dev）

统一登录模式下，超级管理员可直接在账号管理页新建普通会员：用户名、初始密码和可选显示名称通过 New API 原生管理接口创建，角色固定为普通用户；TokenShop 立即按来源和不可变 ID 建立关联，不同步密码或自动按邮箱合并旧账号。已存在但尚未登录 TokenShop 的普通用户可在用户目录中“同步为会员”。若上游创建成功而本地同步未确认，应先同步目录核对，避免重复建号。管理账号仍使用 New API 原生的权限管理。

拥有供应商审核权限的管理员可在账号管理中直接编辑审核状态；未申请的正常普通会员可由管理员填写供应商名称、说明并开通，已申请的会员可通过、驳回、暂停或恢复。保留审核版本与审计历史，拒绝自审、越权和陈旧版本提交。手机端提供可见的卡片式操作入口。测试可使用隔离环境脚本 `bash deploy/qa/admin_member.sh`（须具备 Docker、Python、Chrome 和 Playwright；标准本机 QA 端口 5173/13001 必须空闲）。


账号管理中显示 New API 用户 ID、用户名、邮箱、状态、TokenShop 关联 ID。配置 `NEW_API_URL`、`NEW_API_USER_ID`、`NEW_API_ACCESS_TOKEN` 后每五分钟自动同步，也可由账号管理员手动触发。分页不完整或授权失败时保留上一次完整快照，并显示失败原因。不会同步密码、余额或管理令牌。统一登录模式下会核验 New API 官方角色，具体映射见下文。

在 `AUTH_MODE=newapi`（独立授权网关）模式，New API 原生会话验证成功后，TokenShop 按可信的 New API 用户 ID 和角色自动进入对应后台：普通会员 (1) 进入会员中心，管理员 (10) 进入业务管理后台（算力、供应商、系统集成、邮件、插件、账号查看及审计），Root (100) 进入完整超级管理员后台。Root 专属账号及角色管理不授予普通管理员。角色变更后旧会话失效，目录同步每五分钟复查角色与账号状态；管理身份快照超过十分钟未能核验时要求重新登录。已关联账号禁止使用 TokenShop 本地密码登录或修改同步角色；未关联的应急管理员入口保持独立。不会按相同邮箱自动合并已有业务账号。New API 列表包含软删除记录时，按 DeletedAt 识别并归档；完整同步确认删除后禁用关联账户、撤销全部会话、从活跃账号及供应商审核列表移除，保留托售、收益和审计历史。分页失败或不完整不得归档。真实浏览器角色回归可运行 `QA_ROLE_ONLY=1 bash deploy/qa/auth_gateway.sh`。


### 单点登录配置

- `SSO_CLIENT_ID`：例如 tokenshop-local；`SSO_CLIENT_SECRET`：至少 32 字符随机密钥，仅保存在服务端。
- `SSO_REDIRECT_URI`：New API 的精确公开回调，如 `http://127.0.0.1:13000/oauth/tokenshop`。
- 在官方 New API 根管理员后台创建自定义 OAuth 提供商，Slug 为 tokenshop，ServerAddress 与回调的 origin 一致；授权地址为浏览器可达的 TokenShop `/api/sso/authorize`，令牌地址和用户信息地址分别为容器内 TokenShop `/api/sso/token`、`/api/sso/userinfo`。用户 ID 字段 id，邮箱 email，用户名 username。客户端密钥保存在服务端。
- TokenShop 账号菜单的「前往 New API」直接开始官方授权码流程。首次 OAuth 登录可由 New API 按其注册政策创建会员；已有 New API 账号要先通过官方安全设置绑定 TokenShop，避免按邮箱误合并或重复建号。
- 同一可信主机名（本机 127.0.0.1，不同端口）可显式设置 `SSO_SHARED_BROWSER=1`。New API 已登录时打开 TokenShop 会自动经官方刷新接口验证会话并安全关联普通会员；也可手动选择 New API 登录。仅转发本浏览器的 New API HttpOnly 刷新 Cookie，不跨站复制凭据，不导入管理员权限。无现有关联的 New API 账号使用独立占位邮箱建普通会员；已有 TokenShop 会员可主动关联。管理员仍使用 TokenShop 原有登录流程。退出 TokenShop 后不会自动重新登录，须明确选择登录。独立域名无法共享宿主 Cookie，因此反向自动登录仅在同主机名配置启用；不同域名通过统一 OAuth 登录入口，生产需独立安全设计。
- 本机允许回环 HTTP，生产必须使用 HTTPS。固定 New API 实例、客户端 ID 与回调地址；改变实例或回调时不要复用旧的身份关联。正式部署前先备份并验证迁移。

### 本机真实镜像联调

运行 `bash deploy/qa/sso.sh`（Mac Docker Desktop、Python 3）。脚本使用现有官方 New API 镜像，创建独立临时网络、PostgreSQL 和 New API 实例及测试账号，检查两方向的真实会话、同一身份、原生回跳、目录同步、未登录和跨站拦截；测试完成自动清理临时容器，不启动生产服务。需要本机 5173 和 13001 端口空闲。

可选真实 Chrome UI 验证：使用本机已安装的 Chrome 和 playwright-core，设置 `SSO_BROWSER_QA=1`（如需指定模块路径使用 PLAYWRIGHT_CORE），再运行上述脚本。

### 邮件中心（Resend）

TokenShop 自带 Go 邮件驱动与 PostgreSQL 发信队列，直接调用 Resend 的 HTTPS API（443），无需 SMTP、npm 运行时、插件容器或 Redis。邮件默认关闭，升级不会要求已有账号重新验证，也不会自动发送邮件。

1. 在 Resend 验证专用发件域名（配置 SPF / DKIM，建议使用独立发件子域），创建仅限该域发送权限的 API Key。
2. 给 TokenShop 服务设置持久的 `MAIL_ENCRYPTION_KEY`（32 字节十六进制，命令 `openssl rand -hex 32`）。新单机部署的 `deploy/prepare.sh` 会生成此密钥。已有部署需自行补入服务环境；勿将密钥提交到 Git，也不要在容器重建时重新生成。
3. 管理后台 → 邮件设置 → Resend，填入发件名称、发件邮箱、API Key 并保存。也可在服务环境变量中使用 `RESEND_API_KEY`；后台存储的加密密钥优先，清空后使用环境变量。密钥只写不回显。
4. 先发送测试邮件并查看实际收件箱，再启用邮件服务与注册验证。发送记录的「Resend 已受理」仅代表 Resend 返回消息 ID，并不保证实际投递。真实送达、退信等由 Resend 后台查看。

首次启用时可选要求新会员邮箱验证码；验证码 6 位、10 分钟有效、60 秒重发间隔、5 次错误尝试上限。已有会员可在「我的账号」提供当前密码后验证现有邮箱。仅已验证的普通会员允许邮件重置密码，重置后注销全部 TokenShop 会话。管理员账号、未验证邮箱、New API 自动关联的合成邮箱不允许通过此流程重置。可选密码登录安全通知对同一邮箱 30 分钟内去重。New API 本身的独立邮箱功能不受此模块接管。

队列使用 AES-GCM 加密临时内容，发送后清除内容，验证码校验仅保存 HMAC。瞬时错误最多尝试 3 次，通过 Resend Idempotency-Key 防重复；邮件日志保留 30 天。保留数据库备份与对应的服务加密密钥，避免恢复后无法解密。关闭邮件不影响已有密码登录。

本地测试：`npm test` / `npm run build`（apps/admin），Go 测试使用独立 PostgreSQL `TEST_DATABASE_URL`；`PLAYWRIGHT_CORE=/path/to/playwright-core bash deploy/qa/mail.sh` 使用临时 PostgreSQL、真实 Chrome 和仅在 Go 测试二进制存在的模拟 Resend HTTP 服务测试注册、找回密码、管理员设置及发信记录。不会发送真实邮件或修改正式容器。

## New API 导航扩展（TokenShop 内置插件）

TokenShop 管理后台 → 插件管理 → New API 导航扩展：默认关闭，可配置最多 12 个菜单（名称、URL、单项启停、排序、新窗口及登录后显示），初始建议项为「加入托售 Token」，地址使用当前 TokenShop 的 `APP_ORIGIN`。启用后在 New API 的原生顶部导航中显示；Root 用户从「系统设置 → 站点与品牌 → 顶部导航」也可编辑同一菜单配置。关闭后脚本停止渲染导航、配置区与样式，原有配置保留。使用同一份数据库配置及版本控制，跨后台保存冲突不会覆盖；普通会员无法编辑。登录后显示仅为界面提示，不能作为访问控制。

### 推荐：官方外部脚本加载（无需代理）

New API v1.0.0-rc.53 的官方 Umami 分析脚本加载器支持外部 JS URL。TokenShop 使用这一机制，而不是修改官方镜像或新增代理域名；这不是官方承诺的通用插件 API，升级 New API 后需重新验证。

1. TokenShop 容器设置 `NEW_API_SCRIPT_ORIGIN=https://你的-New-API-现有域名`（精确 origin，无尾斜杠、路径、查询或通配符；本机使用 `http://127.0.0.1:13000`），保留原有 `APP_ORIGIN` 和内部 `NEW_API_URL`。
2. New API 官方容器设置 `UMAMI_WEBSITE_ID=tokenshop-navigation` 及 `UMAMI_SCRIPT_URL=https://你的-TokenShop-现有域名/api/extensions/newapi-navigation/script/index.js`（后台提供实际值）。这两项需要 New API 重启一次；已使用 Umami 统计的部署应保留原配置或选择备用代理。
3. 在原有 TokenShop 后台启用扩展；原有 New API 网站、API 域名、端口保持不变。关闭扩展无需重启；若需完全移除脚本，删除两项 Umami 环境变量并重启 New API。
4. 外部脚本由浏览器从 TokenShop 现有 HTTPS 地址加载，需要该地址可访问。外部配置接口只允许已配置的确切 New API origin，不允许跨域 Cookie，也不会提供 TokenShop 管理密钥。仅在 Root 点击保存时，使用 New API 刚签发的短期浏览器访问 JWT，交由 TokenShop 固定的内网 New API 服务验证当前用户、会话与 Root 身份；不保存 JWT、不传送刷新 Cookie、不允许 PAT。公开导航配置不包含凭证。不同公网域名的单点登录仍是独立功能。

验证：`server/newapi_navigation_script_test.go` 覆盖域名限制、CORS、短期浏览器 JWT、Root 与普通用户权限、伪造凭证、并发配置版本与禁用；`deploy/qa/newapi_navigation_script_browser.cjs` 可在隔离的正式 New API 镜像或同版本官方发行二进制上验证桌面、手机及两个后台，配置脚本入口后用 `QA_SHOP_ORIGIN`、`QA_NEW_ORIGIN`、测试密码、`PLAYWRIGHT_CORE` 和 `CHROME_PATH` 启动回归测试。

### 备用：网页代理

- **不新增容器，不修改 New API 源码、内置静态资源、数据库或镜像。** TokenShop 可选启动第二个端口 `8081`，使用现有 `NEW_API_URL` 作为固定上游。只向成功的 HTML 文档响应插入同源 CSS/JS，JSON、API 请求和 SSE 不注入；不会放宽上游 CSP。浏览器中采用原生导航 DOM 结构适配，官方大版本改版后需重跑 QA，未知结构不强行改写。
- **本机开发：** `docker compose --env-file deploy/.env -f deploy/compose.yaml -f compose.dev-web.yaml -f compose.newapi-nav.yaml up -d --build`。TokenShop 仍在 5173（Vite），New API 浏览器入口仍在 13000，转发到 TokenShop 的 8081；New API 原容器只在 Docker 内网监听 3000。撤销 overlay 并重新应用原 compose 即可恢复原端口。既有数据库、镜像和卷保留。
- **Railway 默认不改变现有路由。** 要上线此功能需单独配置 `NEW_API_WEB_ORIGIN` 为 New API 浏览器的固定 HTTPS origin，设置新网页入口到 TokenShop 8081（不与普通 TokenShop 8080 混用），同时验证原生 New API 安全 Cookie（HTTPS 环境须安全 Cookie）、限流、WebSocket/SSE、站点域名及认证回跳。建议独立网页域名验证后再迁移旧入口；已有 New API 客户端 API 地址可继续直接走官方服务。**不要因为镜像升级就自动迁移公网域名。** 回滚可关闭插件或恢复原网页入口。
- 认证：New API 编辑区块通过原生 HttpOnly 刷新会话及 Root 角色校验，不把 TokenShop 管理密钥公开到浏览器；修改必须来自固定同源，两个后台均做 URL 校验与配置版本检查。页面链接不跨域传送 Token 或 Cookie；不同域名之间的免登录仍按单独的 OAuth 安全设计处理。
- 验证：`server/newapi_navigation_test.go` 覆盖开关、HTML/SSE、Cookie 隔离、版本冲突、普通用户拒绝和管理员保存。提供 `deploy/qa/newapi_navigation_browser.cjs`，在隔离联调环境中启动官方 New API、TokenShop 和代理后，设置 `QA_SHOP_ORIGIN`、`QA_NEW_ORIGIN`、已初始化的测试 Root 密码 `QA_SHOP_ADMIN_PASSWORD`/`QA_NEW_ROOT_PASSWORD` 与 `PLAYWRIGHT_CORE`、`CHROME_PATH` 运行；使用独立测试账号及数据库。

- [New API 统一身份授权网关（可选 dev 方案）](deploy/auth-gateway.md)

**统一账号删除（账号管理）**：仅与配置的 `NEW_API_USER_ID` 对应的 New API Root 统一登录后可以删除普通用户，令牌须包含 `user:read`、`user:write`。输入完整用户名确认，并使用原生 `admin.user.delete` 验证（密码或两步验证）；仅调用官方软删除接口 `POST /api/user/manage`，不调用永久删除接口。启用密码加密时使用 New API 的公开加密密钥；若仅支持 Passkey，则前往 New API 原生用户管理。删除前检查仍在运营或处理中托售资源，须先下架并完成请求。核实软删除后禁用 TokenShop 会员并注销全部会话、立即从活跃目录移除，历史账目不删除。
