# 系统架构与目录

## 开通路径

以供应商托售一个账号为例，自动 CL 按以下顺序处理。

1. **TokenShop** 记录账号和匹配的托售规则，或接收已有账号的托售配置。
2. **Sub2API** 接收账号并隔离到专属分组。TokenShop 为该组创建受限服务用户并取得分组密钥。
3. **New API** 新建初始禁用的渠道。渠道使用该密钥访问 Sub2API，渠道组名为 `ts_会员编号_资源编号`。
4. **定价与上架** 开发版将倍率写入 New API 的 `GroupRatio`，回读确认。管理员准入、供应商开启供应且健康检查通过后才启用渠道。

例如会员 12 的资源 34 对应 `ts_12_34`。排查时按这个名称查 New API，再从 TokenShop 的系统集成页核对 Sub2API 对象编号。

## 请求路径

```text
买家 → New API → 第三方 API                 手动接入上游
买家 → New API → Sub2API → 供应账号         自有账号或自动托售
买家 → Sub2API → 自有账号                   管理员开放直连
```

TokenShop 负责开通和状态管理。模型请求走所选接口，管理后台的派单测试只预留资源。直连 Sub2API 的请求不经过 New API 的分组计价。

## 仓库与运行服务

| 路径 | 职责 |
| --- | --- |
| `apps/admin/` | React 与 Vite 前端，包含管理后台和供应商操作页面 |
| `server/` | Go 服务，处理登录、权限、账号接入、渠道开通和健康检查 |
| `server/migrations/` | PostgreSQL 数据库迁移 |
| `deploy/` | 单机部署脚本、环境配置和 Compose 服务定义 |
| `docs/` | VitePress 文档，独立发布到 GitHub Pages |

完整部署运行六个容器，包括 TokenShop、官方 Sub2API 和 New API、一个 PostgreSQL 和两个 Redis。两个上游系统各自维护后台和凭证。文档站独立于这六个容器。
