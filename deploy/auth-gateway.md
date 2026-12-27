# New API 统一身份授权网关（开发验证）

官方 New API 镜像、用户表、登录页面、注册、密码、第三方 OAuth 与 MFA 仍由 New API 自己维护。TokenShop 和 `newapi-auth-gateway` 使用完全相同的 TokenShop 镜像；网关只需启动参数 `auth-gateway`（或 `TOKSHOP_RUN_MODE=auth-gateway`）。网关无需 TokenShop 数据库、New API 管理令牌或 JWT 签名密钥。正常 New API 网页和 API 请求仍透传官方服务；只有固定授权路径由网关处理。

## 流程与边界

1. TokenShop 以 `AUTH_MODE=newapi` 启用客户端后，普通会员无独立注册、密码登录或重置入口；未登入直接进入 New API 原生登录页。
2. 网关在 New API **同一公网域名** 上使用其原生 HttpOnly refresh Cookie 调用官方 `/api/user/auth/refresh`。原生页面管理密码、验证码及第三方 OAuth。网关不会读取浏览器存储中的 JWT，也不传递密码、Cookie、New API API key 或原生 JWT 给 TokenShop。
3. 网关发出仅 60 秒有效、单次使用的随机授权码。TokenShop 服务端用固定回调 URL、客户端认证、S256 PKCE 与浏览器绑定的 state 换取已确认用户 ID；仅保存本地业务身份映射及 TokenShop 自己的会话。
4. New API ID + 授权实例标识是唯一身份来源。用户名、邮箱是目录资料，不能自动合并账号或提升权限。未绑定而邮箱重复时要求先关联原会员。新账号默认为普通会员，不继承 New API 管理员权限。平台准入、托售资源、收益及其他业务表不被替换。
5. New API 用户目录每约 5 分钟同步；停用/移除的已关联 New API 登录会话拒绝继续使用 TokenShop。当前 TokenShop 会话与 New API 原生退出各自独立；不能把此实现宣称为官方 OIDC 提供商或全局登出协议。
6. 网关只在有待完成授权的浏览器请求 HTML 时增加一个同源回跳脚本；该脚本仅读取 New API 非敏感会话存在标记 `new_api_has_session`，不访问原生会话凭据。普通页面/API/模型转发不注入。

## 本机隔离测试

设置 `APP_ORIGIN=http://127.0.0.1:5173`、`AUTH_GATEWAY_CLIENT_SECRET`（随机 32 字符以上），其余常规 Compose 变量按现有部署说明填写。使用：

```sh
docker compose -f deploy/compose.yaml -f compose.auth-gateway.yaml up --build
```

- TokenShop：`http://127.0.0.1:5173`
- New API 授权网关：`http://localhost:13001`
- 原生 New API 开发入口：`http://127.0.0.1:13000`（仅用于 QA，不用于统一登录）

不同主机名是刻意用于跨域验证；不能用端口差异来假装生产跨域测试。New API 系统设置中的站点地址应指向网关公网地址。用户从网关入口登录。若使用 Google/GitHub 等外部登录，必须在其服务商注册对应的回调 URL。首次切换域名时可能需要在新域名重新登录。

## Railway 上线前配置（不要直接替换现有入口）

先部署新网关服务，确认与 TokenShop 使用同一镜像版本。在**网关服务**仅设置：

| 变量 | 说明 |
| --- | --- |
| TOKSHOP_RUN_MODE | `auth-gateway` |
| PORT | `8080` |
| NEW_API_URL | 官方 New API 私网地址，如 `http://new-api.railway.internal:3000` |
| AUTH_GATEWAY_ORIGIN | New API 面向用户的 HTTPS 公网入口（网关域名） |
| AUTH_GATEWAY_CLIENT_ID | `tokenshop` |
| AUTH_GATEWAY_CLIENT_SECRET | 共享随机密钥，设为机密变量 |
| AUTH_GATEWAY_CALLBACK | `https://<TokenShop公网域名>/api/federated/callback` |

配置健康检查 `/_tokenshop-auth/health`。授权状态和短期授权码保存在网关进程内存；当前只部署一个副本，重启导致进行中的授权需重新发起，不影响已有账号。普通网页/API 转发保留 upstream 流式响应；生产切换之前应验证原生 API、WebSocket、流式请求、MFA、OAuth、注册、密码找回与不同浏览器。不要关闭 New API 原生安全校验，不要配置宽泛跨域。

**在 TokenShop 服务**先验证连接，再设置：

| 变量 | 说明 |
| --- | --- |
| AUTH_MODE | `newapi`（不配置则原身份系统维持现状） |
| AUTH_GATEWAY_ORIGIN | 与网关一致 |
| AUTH_GATEWAY_INTERNAL_URL | 网关私网 URL，如 `http://newapi-auth-gateway.railway.internal:8080` |
| AUTH_GATEWAY_CLIENT_ID | 与网关一致 |
| AUTH_GATEWAY_CLIENT_SECRET | 与网关一致 |
| AUTH_LOCAL_ADMIN | `1` 启用本地管理员应急入口，不允许会员使用；正式迁移前保留管理员访问；管理员完成双端绑定后可设为 `0`（启动时要求至少一个启用的 Root 映射） |

迁移同一个 New API 实例的公网域名时，可在 TokenShop 设置 `AUTH_GATEWAY_IDENTITY_ORIGIN` 为原网关的精确 HTTPS origin，以保留已有关联；实际授权域名仍由 `AUTH_GATEWAY_ORIGIN` 严格校验。仅在确认仍是同一个官方 New API 实例且不会改变账号归属后使用。不要将其他实例关联到旧身份命名空间。

原 `NEW_API_URL`、Sub2API、数据库和管理令牌保持不变。不要把 Root 令牌复制给网关。有已有同实例官方 OAuth 关联时，仅在核实发行者完全一致后可显式设置 `AUTH_MIGRATE_LEGACY_ISSUER` 为原发行者标识。

## 现有数据迁移

在启用统一登录前先处理存有托售与收益的既有用户。原账号已有有效 TokenShop 会话时可以选择「关联当前 TokenShop 账号」完成双端身份验证。先让原 TokenShop Root 使用应急入口登录，再关联已登录 New API Root（必须是真实上游 Root）；不会自动继承 New API Root 权限。绑定验证成功后方可禁用本地管理员登录。管理员可在用户目录中选择已核实的 New API 用户与原 TokenShop ID，显式建立唯一映射，必须核实是同一人；不能根据邮箱自动合并。未关联的新账号会获得新的业务 ID，不会自动接管原财产、收益或账号。切换后废除普通会员原有密码登录接口，业务管理权限仍由 TokenShop 角色控制。

## 回退

保留原 New API 官方容器和内部域名。出现登录异常时取消 TokenShop `AUTH_MODE=newapi` 并重新部署原身份入口；可暂时恢复 New API 原公网路由。不要删除数据库、既有用户或托售记录。若采用新的域名，检查第三方 OAuth 回调与域名配置；不得未经确认移动生产域名。

### 自定义域名迁移兼容

切换同一套实例的两个公网 origin 时，保留此前配置的 `AUTH_GATEWAY_IDENTITY_ORIGIN`，同步修改 `AUTH_GATEWAY_ORIGIN`、`AUTH_GATEWAY_CALLBACK`、`APP_ORIGIN` 及 `NEW_API_SCRIPT_ORIGIN`。可在认证网关设置 `AUTH_GATEWAY_LEGACY_ORIGIN` 为原 HTTPS 公网地址，旧地址只代理原生 New API 请求，浏览器文档重定向至新地址，不接受旧地址的统一授权请求。在 TokenShop 设置 `APP_LEGACY_ORIGIN` 为旧 HTTPS 公网地址，使旧网页链接与静态资源通过 GET/HEAD 跳转到新的 TokenShop，旧登录 POST 与旧授权回调拒绝并要求重新登录。两个别名必须是确切 HTTPS origin，不使用通配符；所有账号仍使用原身份命名空间。
