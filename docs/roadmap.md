# 路线图与当前状态

本文件是项目进度的**唯一入口**：做到哪、下一步做什么、做的时候注意什么。
设计依据见 `docs/product-architecture-v1.md`（含现状勘误）；历次迭代的详细执行清单已归档到 `docs/archive/`。

约定：`[x]` 已完成并验证，`[~]` 进行中或待外部验收，`[ ]` 未开始。完成一项就更新勾选。

---

## 1. 当前状态快照（2026-12-06，第二轮后）

**产品形态**

- 主链路始终 Flow-only：Source → Flow → Queue → Sink。旧 Rule 引擎、`rules` 表与 `flow_engine.mode` 已下线。
- 两条独立旁路：**AI 整理**（定时批处理，独立投递 origin）与**聊天归档**（历史拉取、检索、导出，不进 Flow、不写 `messages`）。三者只共享过滤能力，禁止合并编排模型。
- Source：Telegram 用户账号（gotd/td，每账号一个 runner）、RSS、Webhook。Sink：企业微信群机器人/应用消息、钉钉、飞书、Bark、ntfy、Gotify、SMTP、通用 Webhook。
- 过滤体系（2026-10）：统一编译与求值、版本快照、决策记录、只读预演。运维说明见 `docs/filter-operations.md`。

**模块现状**

| 模块 | 状态 |
|---|---|
| Flow 引擎、过滤/处理器、模板渲染 | ✅ 已实现 + 单测 |
| 投递队列与 worker（租约、重试、优雅关闭、消息补处理） | ✅ 已实现 + 单测；SQL 语义由 CI 的 PostgreSQL 集成测试覆盖 |
| Telegram Source（gotd/td v0.177；实时、历史补拉、编辑补发、媒体下载、HTTP/SOCKS 代理、异常自动重启） | ✅ 已实现；真实账号联调为主要验证方式 |
| 9 个 Sink 插件 + 媒体能力矩阵 | ✅ 已实现 + 单测；真实渠道联调待做 |
| AI 整理、聊天归档 | ✅ 已实现 + 单测；真实 AI 供应商联调待做 |
| 管理后台（Vue 3 + Naive UI；HttpOnly Cookie 会话、CSP） | ✅ 已实现，构建与前端单测通过 |
| 可观测（`/healthz`、`/readyz`、`/api/v1/metrics`） | ✅ 已实现 + 单测 |
| CI（格式、vet、race、PostgreSQL 集成测试、漏洞扫描、多架构镜像） | ✅ 已运行通过并发布镜像 |

---

## 2. 第一轮：加固冲刺（2026-12，已完成）

范围由 2026-12-06 的项目审查确定：暂缓新功能，先补安全边界、投递可靠性、测试基建与文档。

**安全**

- [x] 外部输入的媒体字段只保留 URL 与元信息；ingest 与 worker 只读取媒体目录、Source 临时目录内的文件。
- [x] `/media` 端点按扩展名白名单内联展示，其余强制下载，并补充 `nosniff` 与沙箱 CSP。
- [x] 首次初始化管理员需要一次性初始化码（启动日志输出，或 `TMF_SECURITY_SETUP_CODE` 预置）；初始密码与改密使用同一强度规则。
- [x] 登录与初始化按来源 IP 失败锁定（指数退避，最长 15 分钟），限制 bcrypt 并发，消除用户名时序差；新增 `server.trusted_proxies`。

**可靠性**

- [x] worker 逐条领取，单任务执行期限小于可见性超时；状态与进度写回校验租约（`locked_by`）。
- [x] 超时回收计一次尝试，达到上限置 dead；投递 panic 记为失败尝试。
- [x] 优雅关闭：停止领取，执行中任务最多再运行 8 秒，中断的任务放回队列且不计次数；启动后立即回收上次遗留任务。
- [x] 先取单实例锁再执行迁移；锁连接定期确认，丢锁时重新获取，失败则停止服务。
- [x] ingest 对瞬时失败（Flow 读取、入队事务）做有限重试。
- [x] Telegram 账号 runner 异常退出后保留错误状态，界面显示「异常停止」。
- [x] AI 整理取消任务不再写入 `max_attempts=0`，手动重试至少给予 3 次机会。

**测试、CI 与部署**

- [x] 数据库集成测试统一使用 `internal/storage/pgtest`：只连本机库、每个测试独立 schema，不再读取 `configs/config.yaml`。
- [x] CI：gofmt、`go vet`、`go test -race`（挂 PostgreSQL 服务）、前端单测、govulncheck、dependabot。
- [x] docker-compose 以命名卷持久化 `/app/data`，`stop_grace_period: 20s`；镜像预建 nonroot 可写的 `/app/data`。
- [x] 前端流式同步与归档下载统一 401 处理；页面专用依赖不再进入首屏预加载。

**升级注意（行为变化）**

- 全新部署创建首个管理员需要初始化码（启动日志中的 `setup_code`）；已有管理员的实例不受影响。
- 经反向代理访问时需配置 `server.trusted_proxies`，否则登录失败锁定把所有访问者视为同一来源。
- 修改媒体目录设置后，旧消息记录的本地路径不在新目录内会被投递忽略，改为按存储键从存储层恢复。
- 服务崩溃重启时，当时处于 processing 的任务会被计一次尝试后重新排队。
- docker-compose 新增命名卷 `tmf-data`；此前未挂载数据目录的部署，旧容器内的本地媒体不会自动迁移。

**验证情况**

- [x] 新增 SQL 与历史集成测试已在 CI 的 PostgreSQL 服务上运行通过（首次运行发现并修复了一处空队列查询问题）。
- [x] Dockerfile 预建数据目录的多架构镜像已由 CI 构建并发布。
- [~] 前端改动做了构建、单测、产物静态检查与浏览器冒烟（见第 3 节），尚未连真实后端逐页回归。

---

## 3. 第二轮：可观测、升级与前端整理（2026-12，已完成）

- [x] `/readyz` 就绪检查（数据库、单实例锁）与 `/api/v1/metrics` Prometheus 指标（队列积压、dead 数、最早待处理等待时长、监听源状态）。
- [x] Telegram 账号监听异常退出后按指数退避自动重启（1 分钟起，最长 30 分钟）。
- [x] 消息补处理：每 5 分钟重新处理 12 小时内落库后没有处理决策、或最近一次因瞬时原因失败的消息，单条最多 3 次。
- [x] 依赖升级：gotd/td v0.154 → v0.177（适配新的社区会话类型）、pgx、goose、minio-go、golang.org/x/*、quic-go；Go 提升到 1.26.11；前端小版本升级。漏洞扫描清零。
- [x] 浏览器会话改为 HttpOnly + SameSite=Strict Cookie，写操作需携带 `X-TMF-Request` 头防 CSRF；管理后台统一设置 CSP、`X-Frame-Options` 等安全头。
- [x] FlowPage 拆分（`useFlowDraft`、`useFlowRuleToggle`、`utils/flowLabels`），运行时间格式化去重。
- [x] Naive UI 改为按需自动引入，首屏预加载 JS 由约 1.2 MB 降到约 0.58 MB，不再有超过 600 KB 的 chunk。
- [x] GitHub Actions 统一升级到当前主版本（checkout v7、setup-go/node v7、upload v7/download v8、buildx v4、build-push v7、login v4），CI 与镜像发布通过。
- [x] 账号监听自动重启区分授权失效（标记「需重新登录」、不重启），重启后需连续运行 10 分钟才重置退避；补处理跳过已停用来源，界面标注「补处理判断」。

**升级注意**：浏览器会话改为 Cookie 后，升级后需要重新登录一次；脚本调用管理 API 请使用 API Token。

**浏览器冒烟（已做）**：在启用同等 CSP 的构建产物上、用模拟接口数据验证了登录页、整体布局与侧栏、Flow 编排页概览，以及新建 Flow 的草稿骨架、连线计数、新增节点后「保存」变为可用；控制台无报错、无 CSP 拦截。

**仍需连真实后端回归的点**（本机无法启动带数据库的完整服务）：登录、退出、改密后跳转；Flow 编排页的新建/选择/模板创建、连线增删、拖动位置、未保存修改提示与开关切换；各页面 Naive UI 组件显示是否正常；浏览器控制台是否有 CSP 拦截报错。

### 零配置部署（2026-12-06）

- [x] 去掉 compose 里的一次性 `config-init` 服务，只保留 `app`，唯一需要改的是端口映射。
- [x] 找不到可用数据库配置时进入安装模式（同端口）：网页输入初始化码与 PostgreSQL 连接串 → 测试连通 → 自动生成加密密钥 → 写入数据卷 `data/config.yaml`（0600）→ 切换到正式服务。
- [x] 环境变量 `TMF_DATABASE_DSN` / `TMF_SECURITY_ENCRYPTION_KEY` 优先于配置文件；向导识别「由环境变量指定」并跳过填写，写文件时不重复写入环境变量提供的项。纯环境变量（无配置文件）也可启动。
- [x] 库中已有密文时必须填写原 `encryption_key`，向导抽样解密校验，避免误生成新密钥导致数据无法解密；已建表但没有密文时允许生成新密钥。
- [x] 启动失败（数据库不可用、旧实例仍持有运行锁）不再让容器崩溃重启：保留状态页并每 15 秒重试；`Build` 失败时关闭连接池。
- [x] 初始化码进程级生成，同一个码用于「连接数据库」与「创建管理员」两步；向导提交有按来源失败锁定。
- [x] 管理员用户名不再默认 `admin`：首次创建时随机生成（可换一个、可自定义），后端要求必填；设置页改用户名支持随机生成。
- [x] `database.auto_migrate` 默认改为 true。
- [x] 在 Oracle（arm64）上用临时 PostgreSQL 做了端到端验证：向导提交、切换正式服务、创建管理员、换机时密钥校验（不填/填错/原密钥）、单实例锁冲突后自动接管；生产已按此方式从腾讯云迁到 Oracle。

### 管理后台性能（2026-12-06）

- [x] `delivery_tasks(created_at) INCLUDE (status, sink_id)` 索引（迁移 00036）：概览与渠道成功率按时间窗统计原本全表扫描（约 19 万行 / 354 MB），概览 6～13 秒 → 0.2 秒，渠道列表 6～12 秒 → 0.03 秒。
- [x] 投递记录列表消除 N+1：投递尝试批量查询，来源/渠道/Flow/模板在请求内缓存；2～4 秒 → 0.15 秒左右。
- [x] 会话最近使用时间每分钟最多写一次，每个管理 API 请求少一次数据库往返。
- [x] 前端 `assets/` 带哈希的文件 `Cache-Control: immutable` 一年，`index.html` 为 `no-cache`。
- 托管 PostgreSQL 每次往返约 20～30 ms，接口仍以「查询次数 × 往返」为主要成本，新代码注意避免逐条查询。
- 经 Cloudflare 访问的耗时主要取决于客户端到 Cloudflare 节点的线路：东京出口经域名访问约 50 ms，经美国出口约 1～2 秒。

### 管理后台易用性改版（2026-12-06）

- [x] 概览改为「问题优先」：账号登录失效（运行时状态，库里仍是 active 也能发现）、监听异常、近 24 小时投递失败在顶部告警并可一键跳转处理；检查清单只在必需项未完成时出现。
- [x] 概览指标全部可点击，直达按状态筛选的投递记录；新增逐小时投递趋势（后端 `HourlyTrendSince`，补齐空小时）与最近消息；队列压缩为一行，AI 整理与失败排行无数据时不显示。
- [x] 菜单从 13 项合并为 9 项：投递记录并入消息中心、过滤器与模板并入转发编排、Telegram App/代理并入账号，均为标签页（`?tab=`），旧地址与按名称跳转保持可用。
- [x] 页面名统一显示在顶栏，页内 `PageHeader` 只保留说明与操作；去掉标题彩色图标块。
- [x] 顶栏：主题改为图标按钮并记住选择（未选择时跟随系统），「已登录」标签换成用户菜单（账户与安全、退出登录）。
- [x] 界面用词统一为中文：Flow → 转发规则，Source → 来源，Sink → 渠道；账号状态、消息类型、投递状态（dead → 最终失败）显示中文。
- [x] 投递错误说明：企业微信 60020（IP 不在企业可信IP）给出处理步骤与被拒 IP；修正长串数字中含 401 被误判为鉴权失败。
- [x] 转发编排新增分步向导：选来源 → 关键词（可跳过）→ 渠道与模板 → 命名确认，生成「来源 →（过滤）→ 渠道」结构；画布新建保留为「在画布上新建」。

---

## 4. 下一步候选（按推荐顺序）

1. **浏览器回归与真实环境验收**：上面列出的前端回归点；真实渠道、真实 AI 供应商、Telegram 断线追平与历史补拉（见 `docs/archive/roadmap-chat-archive.md` 第 13 节验证清单）。
2. **前端主版本升级**（由 dependabot 提出）：Vite 8、@vitejs/plugin-vue 6、Pinia 4、vue-router 5、TypeScript 7，需逐个评估破坏性变更。
3. **镜像版本标签**：发布 `latest` / 语义化版本别名，compose 默认固定版本而非 `nightly`。
4. **新能力**：Telegram 音视频下载与企业微信 voice/video、飞书应用消息、Flow 有状态节点（去重、汇聚）。
5. **前端规范工具**：eslint/prettier（会产生大面积格式改动，宜单独一轮）。

---

## 5. 已知限制与技术债

- 投递语义为 at-least-once：消息与投递任务幂等，但外部渠道可能收到重复消息（例如回收后的重试），且可能乱序。
- Telegram updates 状态只在内存：停机窗口内的实时更新依赖启动补漏（历史补拉开关）追平。
- 登录失败锁定在反向代理后面需要配置 `server.trusted_proxies`，否则所有访问者共用一个来源。
- 库内没有「密钥校验值」：正式服务启动时不会主动发现配置文件里的 `encryption_key` 被换错，只有在解密时才报错（安装向导提交时会抽样校验）。
- 镜像标签只有 `nightly` 与 `v*`；compose 默认跟随 `nightly`，生产环境建议固定版本标签。

---

## 6. 关键约束速查（改代码前必读）

- **依赖方向**：domain 不依赖 api/storage/plugin/infra；api 不碰 GORM；plugin/sink 不查库；plugin/source 不跑过滤；dispatch 不解析 Telegram 原始消息。
- **gotd/td** 只在 `infra/telegram` 与 `plugin/source/telegram`；**GORM** 只在 `internal/storage`，repository 返回 domain。
- **schema 变更**只新增 `migrations/` 下的 goose SQL，不修改已执行的 migration，不用 AutoMigrate。
- **敏感字段**（session、secret、代理密码、app_hash）经 `infra/crypto` 加密落库；Telegram session、验证码、2FA、主密钥不回显、不进日志；渠道配置类凭证按约定可回显编辑。
- **插件注册**用编译期 `init()` + `Register()`。
- **AI 整理与 Flow 是两条独立产品线**，只共享过滤能力。
- 改 Go 代码后 `go build ./...` 与 `go test ./...`；改前端后 `cd web && npm run build && npm test`。
- 数据库集成测试：设置 `TMF_TEST_DSN` 为本机 PostgreSQL（如 `postgres://postgres:postgres@127.0.0.1:5432/tmf_test?sslmode=disable`），测试自动建独立 schema；切勿指向生产库。

---

## 7. 环境与运维备忘

- 托管 PostgreSQL（如 Supabase）请使用 session 模式连接（端口 5432），不要用事务池（6543）：会触发预处理语句冲突 `42P05`，且 session 级 advisory lock（单实例锁）在事务池下无效。仍偶发 `42P05` 时在 DSN 末尾加 `default_query_exec_mode=simple_protocol`。
- 自定义 schema 通过数据库角色的默认 `search_path` 生效。
- 本地真实配置 `configs/config.yaml` 已被 `.gitignore` 忽略，含明文凭据，切勿 `git add -f`。
- 常用命令：

```bash
go run ./cmd/migrate -config ./configs/config.yaml up|status|down
go run ./cmd/server  -config ./configs/config.yaml
curl http://localhost:8080/healthz
```

---

## 8. 归档文档

| 文件 | 内容 |
|---|---|
| `docs/archive/roadmap-v1.md` | v1 里程碑 M1–M5（主链路、Telegram、企业微信、管理 API、Web UI） |
| `docs/archive/roadmap-v2.md` | v2 体验改造 |
| `docs/archive/roadmap-v3.md` | v3 媒体、规则、插件与观测增强 |
| `docs/archive/roadmap-v4.md` | v4 AI 整理与 Flow 图引擎（第 18 章） |
| `docs/archive/roadmap-next-sprint.md` | 可靠与体验闭环冲刺（历史补拉、Dashboard、Flow 模板、HTTP 代理） |
| `docs/archive/roadmap-chat-archive.md` | 聊天归档执行清单与真实验收项 |
| `docs/archive/filter-refactor-plan.md` | 过滤体系重构执行与验收记录 |

归档文档保留当时的表述，其中的「待办」「技术债」可能已经过时，以本文件为准。
