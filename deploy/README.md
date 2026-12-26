# TokenShop 单机部署包

适用于新装 Linux 服务器，需 Docker Engine、Compose v2 和 OpenSSL。仓库根目录的默认 Compose 入口与本目录共用同一个 `tokenshop-stack` 项目、环境文件和数据卷；只有根目录的 `compose.dev.yaml` 是独立的源码开发数据库。请保留完整仓库，不能单独复制 compose.yaml。

## 准备

运行 `sh prepare.sh`。它会拉取两个上游官方镜像并将当次摘要和随机口令写入权限 600 的 .env，已有文件时停止。修改 ADMIN_EMAIL。保存 .env 的加密备份，勿提交或分享。此时尚未启动服务。

## 获准部署时

以下命令在 deploy 目录的 Bash 中执行。保持入口仅本机可访问，先创建首位管理员，再开放注册。

```bash
docker compose config --quiet
docker compose build tokenshop
docker compose up -d --wait postgres
read -rs -p '初始密码（至少 12 位）' pass; echo
printf '%s\n' "$pass" | docker compose run --rm -T tokenshop bootstrap owner@example.com
unset pass
```

替换示例邮箱，初始化成功后执行 `docker compose up -d` 并检查 `docker compose ps`。通过 SSH 本地转发访问三个回环端口。

| 系统 | 服务器本机端口 | 数据库及账号 | Redis |
| --- | --- | --- | --- |
| TokenShop | 5173 | tokenshop | 未使用 |
| Sub2API | 18080 | sub2api | redis DB 0 |
| New API | 13000 | newapi | redis DB 1 |

TokenShop 默认访问 http://127.0.0.1:5173 。Sub2API 使用 ADMIN_EMAIL 与 SUB_ADMIN_PASSWORD 登录，生成管理员 API Key。New API 在本机完成初始化后获取管理员 ID 和访问令牌。填入 .env 的 SUB2API_ADMIN_API_KEY、NEW_API_USER_ID、NEW_API_ACCESS_TOKEN。运行 `docker compose up -d --no-deps tokenshop`，在系统集成页逐个测试。测试不代表推理、分润已打通。

公网使用前配置 HTTPS 反代至 127.0.0.1:5173，APP_ORIGIN 改为对应 HTTPS 来源并重建 TokenShop 容器。保持上游入口私有。当前版本只适合联调，正式业务前需完成账号安全与真实来源验收。

## 数据维护

PostgreSQL 18 共用实例，初始化脚本仅在空数据卷执行。不要挂载开发环境的 PostgreSQL 16 数据卷。分别备份三库、角色、上游数据卷和 .env，验证恢复后再升级。更换环境变量不会自动轮换已有数据库密码。使用 docker compose down 停机时保留卷。更新上游时单独替换对应镜像摘要并复测。


### 共享 Redis

Redis 只供上游应用缓存使用。账号绑定、授权、托售、上下架、定价和健康检查均由 TokenShop 进程执行，任务状态存放在 PostgreSQL。两个上游沿用官方镜像，无需安装插件或额外运行同步容器。

旧环境升级请先停两个上游，将原 new-cache 的 DB 0 复制到原 sub-cache 空闲的 DB 1，核对后停止两台旧 Redis，再启动新编排。共享 Redis 复用原 subcache 卷与 SUB_CACHE 密码，保留 sub-cache 网络别名兼容旧配置。旧 newcache 卷可留作回退。两个逻辑库共享权限和内存，勿执行 FLUSHALL。

### Resend 邮件中心

仅 TokenShop 服务需要此配置。在已有部署的 `.env` 或 Railway 变量中补充持久的 `MAIL_ENCRYPTION_KEY`（`openssl rand -hex 32` 生成），保留加密备份；可选 `RESEND_API_KEY`。首次以新镜像启动会自动应用邮件表迁移。管理员在「邮件设置」填写 Resend 已验证域名的发件地址和 API Key，测试发信后再开启。仅使用 HTTPS 443，不需要映射 SMTP 端口，不新增容器。务必在数据库迁移前验证备份恢复能力，详见仓库 README 邮件中心。
