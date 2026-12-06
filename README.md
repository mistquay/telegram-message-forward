# Telegram Message Forward

把 Telegram 频道/群组/私聊消息（以及 RSS、Webhook 输入）经 Flow 编排转发到企业微信、钉钉、飞书、Bark、ntfy、Gotify、邮件、Webhook 等下游渠道的自托管消息转发服务。

单二进制部署：Go 后端内嵌 Vue 管理后台，除 PostgreSQL 外无其他依赖。

**主链路（始终 Flow-only）**：Source → Flow → Queue → Sink。旧 Rule 引擎与 `flow_engine.mode` 切换已下线。  
**AI 整理**是独立旁路产品线（定时批处理、独立投递 origin），不进入 Flow 节点，也不与实时转发共用编排模型。  
**聊天归档**是第三条独立旁路（会话历史拉取、检索与导出），不进入 Flow，也不写 `messages` 表。

## 功能特性

- **监听源（Source）**
  - Telegram 用户账号监听（基于 [gotd/td](https://github.com/gotd/td) MTProto，非 Bot API，可监听任意已加入的频道/群组/私聊；同账号多源复用一条连接）
  - RSS / Atom 订阅轮询
  - Webhook 被动接收（每源独立 token 鉴权）
- **Flow 图引擎**：在画布中把来源、过滤器、处理器和目标渠道连成实时转发链路，一条消息可分发到多个渠道（主路径，始终启用）
- **AI 整理（旁路）**：独立配置与调度的消息整理/摘要，与 Flow 实时转发分离
- **聊天归档（旁路）**：把 Telegram 会话历史按时间或消息 ID 范围拉取到本地库，支持中文关键词检索（pg_trgm）、断点续传，以及 JSONL / CSV / Markdown / 带媒体 ZIP 导出。归档不进 Flow、不产生投递，媒体默认只记录元信息
- **模板渲染**：自定义转发文本，支持 Text / Markdown / HTML，管理后台可实时预览
- **目标渠道（Sink）**：企业微信群机器人、企业微信应用消息、钉钉自定义机器人、飞书自定义机器人、Bark、ntfy、Gotify、SMTP 邮件、通用 Webhook；每个渠道声明媒体能力矩阵，不支持的媒体自动降级为可读文本
- **图片/媒体转发**：Telegram 图片自动下载并统一存储，支持本地目录（带 HMAC 签名 URL 端点）和 S3 兼容对象存储（AWS S3 / Cloudflare R2 / MinIO / OSS / COS），按保留期自动清理
- **投递保障**：数据库队列 + 多 worker、失败退避重试、死信批量重试、投递记录与渠道成功率观测
- **管理后台**：Vue 3 + Naive UI。账号登录（验证码/扫码）、源/渠道/Flow/模板管理、转发编排画布、AI 整理、投递记录、系统设置（媒体存储等设置页面保存后热生效）
- **安全**：Bearer Token 鉴权、敏感字段（session、secret、密码）AES 加密落库；渠道类配置凭证可在管理端回显编辑，Telegram session / 验证码 / 2FA / 主密钥等不回显

## 快速开始

### Docker Compose（推荐）

零配置启动：只需一个 PostgreSQL（自建或 Supabase 等托管均可），其余都在网页上完成。

```yaml
services:
  app:
    image: ghcr.io/mistquay/telegram-message-forward:nightly
    pull_policy: always
    restart: unless-stopped
    stop_grace_period: 20s
    ports:
      - "8080:8080"           # 唯一需要改的地方：左侧是对外端口
    volumes:
      - tmf-data:/app/data    # 配置文件（安装向导生成）与媒体文件

volumes:
  tmf-data:
```

镜像同时提供 `linux/amd64` 与 `linux/arm64`，ARM 服务器（如 Oracle Ampere）可直接使用。

```bash
docker compose up -d
docker compose logs app | grep setup_code   # 找到「首次初始化码」
```

打开 `http://服务器:8080`，安装向导分两步：

1. **连接数据库**：输入初始化码和 PostgreSQL 连接串，点「测试连接并保存」。服务会自动生成加密密钥，把配置写入数据卷里的 `/app/data/config.yaml`，然后切换到正式服务（自动建表）。
   - 如果用环境变量 `TMF_DATABASE_DSN` 指定了数据库（环境变量优先于配置文件），向导会识别并跳过填写。
   - 连接的是**已有数据**的数据库（迁移服务器）时，必须勾选「迁移已有数据库」并填写原来的 `encryption_key`，向导会抽样解密校验，不匹配会拒绝保存。
2. **创建管理员**：用户名默认随机生成，可以点「换一个」或改成自己的；密码至少 16 个字符。之后可在 **设置 → 账户安全**（或右上角用户菜单 →「账户与安全」） 随时修改用户名和密码。

> ⚠️ 配置文件里的 `encryption_key` 用于加密 Telegram session 与渠道密钥，丢失后已保存的敏感数据无法解密。请备份：
> `docker compose cp app:/app/data/config.yaml ./config.backup.yaml`

更新版本时先停止旧实例，再启动新实例，避免 Telegram session 被并行使用：

```bash
docker compose pull
docker compose stop app
docker compose up -d app
```

同一 PostgreSQL 数据库只允许一个服务实例运行：另一个实例仍在使用时，新实例会显示「启动失败，正在自动重试」，旧实例停止后自动接管。

**从旧版（带 `config-init` 服务）升级**：旧的 `./configs/config.yaml` 仍然有效（优先于数据卷中的配置）。可以保留 `./configs:/app/configs:ro` 挂载并删除 `config-init` 服务；或把文件放进数据卷后去掉该挂载。

### 源码运行

依赖：Go 1.26+、Node.js 20+、PostgreSQL。

```bash
# 前端构建并内嵌到二进制
cd web && npm install && npm run build:embed && cd ..

# 生成并编辑配置
go run ./cmd/server -init-config ./configs/config.yaml
vim configs/config.yaml       # 填写 database.dsn

# 启动（auto_migrate: true 时自动执行数据库迁移）
go run ./cmd/server
```

前端开发时可以 `cd web && npm run dev` 起 Vite 开发服务器，代理到后端 8080。

## 首次使用流程

1. 打开管理后台，按安装向导连接数据库并创建管理员账号：需要输入服务启动日志中的「首次初始化码」（`docker compose logs app` 中查找 `setup_code`），也可以通过 `TMF_SECURITY_SETUP_CODE` 预先指定。初始化码只在尚无管理员时有效，管理员用户名默认随机生成（可自定义），密码至少 16 个字符
2. **Telegram 账号 → App 与代理** 标签录入 App ID / App Hash（从 [my.telegram.org](https://my.telegram.org) 申请），如需代理一并配置
3. **Telegram 账号** 页添加账号，页面上完成验证码或扫码登录
4. **监听源** 页添加要监听的频道/群组（或 RSS、Webhook 源）
5. **目标渠道** 页添加下游渠道并测试连通性
6. **转发编排** 页点「新建转发规则」，按向导选择来源、关键词、目标渠道和消息格式即可；需要处理器、多分支等复杂结构时用「在画布上新建」。过滤器和消息模板在同页的标签中维护
7. （可选）**AI 整理** 页配置旁路批处理整理（与转发规则独立，非必须）
8. （可选）**设置** 页配置媒体存储的公网访问地址或 S3，让钉钉/Bark/Gotify 等只认公网 URL 的渠道也能收到图片

日常使用看 **概览**：账号登录失效、监听异常、投递失败会在顶部提示并可一键跳转处理；各项数字可点击直达对应的投递记录。**消息中心** 包含收到的消息和投递记录两个标签。

管理员登录后，可在 **设置 → 账户安全** 修改用户名或登录密码，两种操作都需要验证当前密码。新用户名为 3～64 个字符，不能包含空白或控制字符，也不能与已有账号重名；新密码需要输入两次确认（至少 16 个字符、最多 72 字节；建议使用密码管理器生成 24～32 位随机密码）。修改成功会使该账号的全部浏览器会话失效，需要用新凭证重新登录；仅修改用户名时，密码保持原值。浏览器登录会话保存在 HttpOnly Cookie 中（页面脚本无法读取），有效期 30 天；脚本或 CI 调用管理 API 请使用 API Token（`Authorization: Bearer`）。同一来源 IP 连续登录失败 5 次会被暂时锁定（指数退避，最长 15 分钟）；经反向代理访问时请配置 `server.trusted_proxies`，否则所有访问者会被视为同一来源。API Token 独立有效，如怀疑账号被入侵，请同时在设置页吊销不明 Token，并更换已泄露的外部服务凭证。

## 配置说明

Docker 部署时配置文件由安装向导生成，一般无需手动编辑。配置文件按 `configs/config.yaml` → `config.yaml` → `data/config.yaml` 的顺序查找（也可用 `-config` 指定），只承担「连上数据库之前」的引导配置，其余配置尽量放在管理后台页面（页面保存的设置存数据库、优先于配置文件、保存后热生效）：

```yaml
server:
  addr: ":8080"
  # 经 Nginx/Caddy 等反向代理访问时填写代理地址，登录防护才能识别真实客户端 IP
  # trusted_proxies: ["127.0.0.1", "172.16.0.0/12"]

database:
  dsn: "postgres://user:pass@host:5432/telegram_forward?sslmode=require"
  auto_migrate: true

security:
  encryption_key: "安装向导或 -init-config 自动生成的 32 字节密钥"   # 存入账号 session/密钥后不可更改
  auth_enabled: true

dispatch:
  worker_count: 2

# media 段仅作为「设置」页未保存时的默认值，可整段省略
```

所有配置项都可用环境变量覆盖（优先于配置文件），前缀 `TMF_`，嵌套用下划线：如 `TMF_DATABASE_DSN`、`TMF_SECURITY_ENCRYPTION_KEY`。两者都由环境变量提供时无需任何配置文件。

> ⚠️ `security.encryption_key` 用于加密 Telegram session 和各渠道密钥，丢失或更改后已保存的敏感数据将无法解密。

## 健康检查与指标

- `GET /healthz`：存活检查，进程可响应即返回 200。
- `GET /readyz`：就绪检查，数据库可用且持有单实例锁时返回 200，否则 503。
- `GET /api/v1/metrics`：Prometheus 文本格式指标（需 API Token），包括数据库与单实例锁状态、各状态投递任务数、最早待处理任务的等待时长、各状态监听源数量。

## CLI 工具

管理后台可以完成全部日常操作，CLI 作为补充：

```bash
go run ./cmd/migrate -config ./configs/config.yaml up      # 手动执行数据库迁移（up/down/status/version）
go run ./cmd/token   -config ./configs/config.yaml create -name ci-token   # 生成/吊销管理 API token
go run ./cmd/login   -config ./configs/config.yaml -account-id 1           # 命令行方式登录 Telegram 账号
```

## 目标渠道媒体能力

| 渠道 | 文本 | 图片 | 说明 |
| --- | --- | --- | --- |
| 企业微信群机器人 | Text/Markdown | ✅ base64 直传 | 文本与图片分两条发送 |
| 企业微信应用消息 | Text/Markdown | ✅ 素材上传 | 支持图片/文件/音视频 |
| 钉钉自定义机器人 | Text/Markdown | ✅ 公网 URL | 需配置媒体公网地址或 S3 |
| 飞书自定义机器人 | Text/Post | 降级文本 | 自定义机器人无图片上传能力 |
| Bark / Gotify | Text/Markdown | ✅ 公网 URL | 需配置媒体公网地址或 S3 |
| ntfy | Text/Markdown | ✅ URL 或二进制直传 | |
| SMTP 邮件 | Text/HTML | ✅ MIME 附件 | |
| 通用 Webhook | JSON | 元数据/URL | 不外发二进制 |

完整矩阵与降级策略见 [docs/media-capability-matrix.md](docs/media-capability-matrix.md)。

## 项目结构

```
cmd/                 server / migrate / login / token 入口
internal/
  api/               HTTP 路由、handler、DTO
  app/               应用服务（账号、源、渠道、Flow、设置…）
  domain/            领域模型与仓储接口
  dispatch/          投递队列与 worker
  flowengine/        Flow 图编译与执行（实时转发主路径）
  ruleengine/        过滤器与处理器（供 Flow 节点复用）
  template/          模板渲染
  plugin/source/     telegram / rss / webhook 源插件
  plugin/sink/       九个内置渠道插件
  infra/             加密、媒体存储、HTTP client 等基础设施
  storage/           GORM 模型与仓储实现（PostgreSQL）
  webui/             内嵌的前端构建产物
migrations/          goose SQL 迁移
web/                 Vue 3 + TypeScript + Naive UI 前端
docs/                产品架构、路线图、媒体能力矩阵
```

## 开发

```bash
go test ./...        # 后端测试
go build ./...       # 后端编译
cd web && npm run build   # 前端构建（类型检查 + 打包）
```

协作规范见 [AGENTS.md](AGENTS.md)，架构设计见 [docs/product-architecture-v1.md](docs/product-architecture-v1.md)，开发进度见 [docs/roadmap.md](docs/roadmap.md)。
