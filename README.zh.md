> **中文** | [English](./README.md)

# strata · 企业一体化管理平台

面向约 500 人规模企业（峰值约 2000 单据/日）的 Go 后端一体化管理平台：统一登录、统一审批、OA/财务/经营业务闭环与只读经营大屏，单租户集团内多组织模型，Docker Compose 编排部署。

> 本文为后端文档，是对仓库后端现状的总结。设计与口径以 `docs/` 下的正式文档为准：
> [系统架构设计说明书](docs/system_architecture_design.zh.md) · [开发阶段计划](docs/development_phase_plan.zh.md) · [命名与默认口径](docs/naming_and_conventions.zh.md)
> 前端工程及其独立说明见 `web/README.zh.md`。

## 一、项目定位与已确认决策

| 决策 | 结论 |
|---|---|
| 开发语言 | Go（`go.mod` 要求 Go 1.26.5，单模块 `strata`） |
| 主库 | MySQL 8.0，一服务一独立库，共 10 库 73 表（`schema/mysql_schema.sql` 70 表 + `schema/03_notify.sql` 增量 3 表） |
| 组织模型 | 单租户、集团内多组织（组织树闭包表 + 数据权限隔离） |
| 部署方式 | Docker Compose（数据落宿主独立数据盘） |
| 客户端 | 仅 PC 端，不预留移动端；通知仅站内信 + 邮件 |
| 财务 | 不对接外部 ERP，自建全流程含总账核算 |
| 审批 | 全平台唯一流程服务中心，OA / 财务 / 经营统一接入 |

核心诉求：一次登录访问全部子系统；审批引擎唯一；经营数据流向财务、财务执行反哺经营；指标口径单点定义，大屏只读。

## 二、系统架构

```
接入层    Nginx/Caddy(TLS) → gateway(8080)：JWT 验签 + Redis 会话、按 IP 限流、按 /api/v1/<域> 前缀路由、访问日志与接口调用日志
                                    │
基础域    iam(统一认证/组织/权限)   workflow(唯一审批引擎)   basedata(字典/单号/审计)
                                    │
业务域    oa(公文/请假)   finance(报销/预算/凭证/总账)   operation(合同/项目/经营)
                                    │
能力域    notify(站内信/邮件)   file(MinIO 附件)   outbox(事务消息投递器)   ai(AI 节点 / MCP 工具网关)
                                    │
数据域    Kafka + Debezium CDC → etl → ClickHouse(bi_detail / bi_agg) → bi(指标 API，只读)
```

边界红线：

1. **一服务一库，禁止跨库查询与 join**；跨服务数据通过同步查询或 Kafka 事件同步只读副本。
2. **流程中心不存业务单据，业务服务不写审批流转逻辑**：发起只传 `proc_key`、`biz_type`、`business_key`、`biz_title`、`form_data`、`vars`（`StartInstInput`），审批结果以事件回写业务状态。
3. **权限唯一来源为 iam**，业务服务不自建权限表；`pkg/authx` + `pkg/datascope` 将数据权限表达式下推为 SQL 条件（`SELF` / `DEPT` / `DEPT_AND_SUB` / `ALL` / `CUSTOM`）。
4. **跨服务写操作最终一致**：本地事务 + `sys_outbox` + Kafka 异步投递 + `sys_idempotent` 消费幂等，不使用两阶段提交；经营与财务每日 02:00 对账兜底。
5. **数据域只读**：指标口径统一定义在 `bi_metric_def`，大屏绝不回写业务系统。

统一命名口径（详见 `docs/naming_and_conventions.zh.md`）：

| 对象 | 规则 |
|---|---|
| MySQL | `strata_iam`、`strata_wf`、`strata_base`、`strata_file`、`strata_notify`、`strata_ai`、`biz_oa`、`biz_finance`、`biz_operation`、`biz_bi`；每库各一份 `sys_outbox`、`sys_idempotent` |
| Kafka Topic | `strata.<域>.<事件>.v1`，`<域>` 与 `app/` 目录同名；代码由 `pkg/mqx.TopicFor` 按 `KAFKA_TOPIC_PREFIX`（默认 `strata`）拼装，当前为 `strata.workflow.process.completed.v1`、`strata.workflow.task.created.v1` 与 `strata.ai.workflow.request.v1` |
| MinIO Bucket | `strata-file`（附件）、`strata-archive`（归档与导出） |
| ClickHouse | 库 `bi`，表 `bi_detail`（明细）、`bi_agg`（聚合） |

工程约定：金额统一 `DECIMAL(18,2)` + Go `shopspring/decimal`（禁 float64）；主键雪花 ID `BIGINT UNSIGNED`；业务数据逻辑删除，凭证只红冲不删除。时间目前由各服务按容器本地时区（compose 设置 `TZ=Asia/Shanghai`、MySQL `--default-time-zone=+08:00`）用 `time.Now()` 写入 `datetime(3)`，接口输出 RFC3339；架构设计文档要求的「UTC 存储、展示层转 Asia/Shanghai」尚未统一落地。

## 三、框架与技术栈（服务对应）

当前实际落地以 **Go 标准库 + 环境变量配置** 为主，并未使用架构说明书中规划的 go-zero / ent / Casbin 等框架。

| 层次 | 实际选型 | 落地位置 |
|---|---|---|
| HTTP 服务框架 | Go 标准库 `net/http`（`ServeMux` 方法路由）；网关用 `httputil.ReverseProxy` | 各 `app/*/internal/*/httpapi`、`app/gateway` |
| 数据访问 | `database/sql` + `github.com/go-sql-driver/mysql`（手写 SQL，非 ORM） | `pkg/dbx`、各服务 `repo/` |
| 认证与鉴权 | `golang-jwt/jwt/v5`（HS256 对称密钥 `JWT_SECRET`）+ `golang.org/x/crypto/bcrypt` + Redis 会话 | `pkg/authx`、`pkg/session`、`app/iam` |
| 数据权限 | 自研范围解析与 SQL 条件下推（`SELF`/`DEPT`/`DEPT_AND_SUB`/`ALL`/`CUSTOM`） | `pkg/datascope` |
| 消息队列 | `segmentio/kafka-go` + 本地事务 outbox 投递器 | `pkg/mqx`、`pkg/outbox`、`app/outbox` |
| 表达式引擎 | `expr-lang/expr`（流程条件分支） | `app/workflow/internal/workflow/service/expr.go` |
| 金额与主键 | `shopspring/decimal`；雪花 ID | `pkg/decimals`、`pkg/idgen` |
| 对象存储 | `minio-go/v7` | `app/file` |
| 可观测 | OpenTelemetry SDK + Prometheus `/metrics` 暴露 | `pkg/otelx`、各服务 `cmd/main.go` |
| 服务契约 | Protobuf + `buf`（已定义，尚未接入运行时） | `api/`、`gen/go/` |
| 部署与监控 | Docker Compose；Prometheus / Grafana / Loki / Tempo | `deploy/` |

**服务 × 框架/依赖对应表**（依据实际 import）：

| 服务 | HTTP 框架 | 主要公共库与第三方依赖 | 外部组件 |
|---|---|---|---|
| `gateway` | `net/http` + `ReverseProxy` | `authx`、`config`、`dbx`、`errcode`、`otelx`、`session` | Redis、MySQL（`strata_base`）、`JWT_SECRET`（HS256，代码未使用 `deploy/certs`） |
| `iam` | `net/http` | `authx`、`config`、`dbx`、`errcode`、`idgen`、`otelx`、`session`、`bcrypt` | MySQL、Redis |
| `workflow` | `net/http` | `authx`、`config`、`datascope`、`dbx`、`errcode`、`idgen`、`otelx`、`expr` | MySQL |
| `oa` | `net/http` | `authx`、`config`、`datascope`、`dbx`、`errcode`、`idgen`、`mqx`、`otelx`、`remote` | MySQL、Kafka、workflow/gateway HTTP 同步调用 |
| `finance` | `net/http` | `authx`、`config`、`datascope`、`dbx`、`decimals`、`errcode`、`idgen`、`mqx`、`otelx`、`remote` | MySQL、Kafka |
| `basedata` | `net/http` | `authx`、`config`、`dbx`、`errcode`、`idgen`、`otelx` | MySQL |
| `file` | `net/http` | `authx`、`config`、`dbx`、`errcode`、`idgen`、`otelx`、`minio-go/v7` | MySQL、MinIO |
| `notify` | `net/http` | `authx`、`config`、`dbx`、`errcode`、`idgen`、`mqx`、`otelx` | MySQL、Kafka、SMTP（待接） |
| `outbox` | 无（后台投递器） | `kafka-go`、`go-sql-driver/mysql` | MySQL、Kafka |
| `operation` | `net/http` | `authx`、`config`、`datascope`、`dbx`、`decimals`、`errcode`、`idgen`、`mqx`、`otelx`、`remote` | MySQL、Kafka、workflow/finance 同步调用 |
| `bi` | `net/http` | `authx`、`config`、`datascope`、`dbx`、`decimals`、`errcode`、`idgen`、`otelx`、`clickhouse-go/v2` | MySQL、ClickHouse |
| `etl` | `net/http` | `authx`、`config`、`dbx`、`errcode`、`idgen`、`otelx`、`clickhouse-go/v2` | MySQL、ClickHouse |
| `ai` | `net/http` | `authx`、`config`、`dbx`、`errcode`、`idgen`、`mqx`、`otelx`、`remote` | MySQL、Redis、Kafka、vLLM（OpenAI 兼容）、IAM/workflow 内部接口 |

**与架构文档的差距**：`docs/system_architecture_design.zh.md` 第 10 章规划的 go-zero、ent、Casbin、franz-go、asynq 尚未落地（实际为 Go 标准库轻量栈）；`pkg/config` 的 etcd 配置读取与服务注册同样未实现，etcd 容器已启动但未被任何服务调用。

## 四、服务清单与当前实现状态

下表依据仓库实际代码统计（而非规划文档），端口为各服务独立运行时的默认值，可通过 `<SVC>_HTTP_PORT` 或 `HTTP_PORT` 覆盖。

| 服务 | 独立库 | 默认端口 | 状态 | 已实现内容 |
|---|---|---|---|---|
| `gateway` | `strata_base`（接口调用日志） | 8080 | 已实现 | 前缀反向代理、JWT + Redis 会话校验、IP 令牌桶限流、结构化访问日志、接口调用日志采集并写入 `sys_api_log`（参数/响应脱敏后异步批量落库）、`GET /gateway/routes` |
| `iam` | `strata_iam` | 8081 | 已实现 | 登录/登出/`me`、组织闭包树维护、用户/角色/权限/数据范围管理 |
| `workflow` | `strata_wf` | 8082 | 已实现 | 流程定义与表单、发布/下线、实例状态机、待办/已办/抄送、通过/驳回/加签/转办/重提、`expr` 条件、outbox 事件 |
| `oa` | `biz_oa` | 8083 | 已实现 | 公文与请假单据 CRUD/提交/撤回/归档、审批结果事件消费与幂等回写 |
| `finance` | `biz_finance` | 8084 | 已实现 | 科目树、会计期间开闭、凭证录入/过账/红冲、报销、付款、发票、预算占用与释放、试算平衡表、事件消费 |
| `basedata` | `strata_base` | 8090 | 已实现 | 数据字典与字典项、统一单号生成（含批量与并发控制）、审计日志、接口调用日志查询与统计（按功能 / 按用户） |
| `file` | `strata_file` | 8085 | 已实现 | 附件上传/预签名/下载/删除/上传完成，MinIO 双桶 |
| `notify` | `strata_notify` | 8086 | 已实现 | 消息模板、站内信发送/查询/已读、流程事件消费（SMTP 邮件配置留空待接） |
| `outbox` | 无 | — | 已实现 | 独立事务消息投递器（与 `pkg/outbox` 配合，按库扫描待发事件、重试） |
| `operation` | `biz_operation` | 8087 | 已实现 | 合同管理与收款、项目与成本、经营目标与达成率、业务量台账与聚合、经营总览（`/overview`）与状态汇总（`/summary`）、与财务双向事件 |
| `bi` | `biz_bi` | 8088 | 已实现 | 指标口径定义、看板定义与渲染、指标取数/趋势/对比/明细、首页总览（ClickHouse + MySQL） |
| `etl` | 无（ClickHouse） | 8089 | 已实现 | 同步任务定义、任务执行与运行日志、水位管理、汇总查询，写入 ClickHouse `bi_detail`/`bi_agg` |
| `ai` | `strata_ai` | 8091 | 已实现 | 流程 AI 节点（Kafka 消费、vLLM 调用、结构化校验、回调、超时兜底）、MCP 工具网关（PAT、工具注册表、委派身份、R1 写操作待确认）、配额与审计 |

> 注意：各服务默认端口已按 `deploy/.env` 实际口径错开（8080–8091）；Docker Compose 中各服务在独立容器内，端口互不冲突。

## 五、目录结构

```
strata/
├── Makefile                 # build / test / fmt / vet / tidy / run SVC=xxx / gen-proto / list / clean
├── go.mod / go.work         # Go 1.26.5 单模块工作区
├── api/                     # buf 管理的 protobuf 契约（iam/workflow/oa/finance/operation/bi 各 v1）
├── gen/go/                  # 生成的 pb 代码
├── app/<service>/           # 13 个服务（12 个 HTTP 服务 + outbox 投递器）：cmd 入口 + internal（httpapi/service/repo/model）
├── pkg/                     # 公共库：authx、datascope、config、dbx、decimals、errcode、
│                            #         idgen、mqx、otelx、outbox、remote、session
├── schema/                  # mysql_schema.sql（10 库 70 表唯一 DDL 来源）、ai_seed.sql（AI 工具种子）、增量脚本、seed_dev.sql
├── deploy/                  # docker-compose.yml、.env、mysql/init、clickhouse、monitoring、certs
├── docs/                    # 架构说明书、阶段计划、命名口径、prototype 静态原型
├── backup/                  # 业务数据备份快照（说明见 backup/README.zh.md）
├── web/                     # 前端工程（独立文档见 web/README.zh.md）
└── strata-data/           # 本机 Docker 中间件数据目录（属运行时数据，勿提交）
```

## 六、安装与启动

**环境要求**：Go 1.26.5、Docker 与 Docker Compose；重新生成 protobuf 时还需要 `buf`。

1. 配置环境变量：编辑 `deploy/.env`。以下为必填项，缺失时 compose 或服务启动会直接报错（代码内无默认密钥）：
   `JWT_SECRET`、`MYSQL_ROOT_PASSWORD`、`MYSQL_PASSWORD`、`REDIS_PASSWORD`、`MINIO_PASSWORD`；
   `DATA_ROOT` 指向宿主独立数据盘（本地默认在仓库 `strata-data/`），生产环境必须替换全部开发密码。
2. 启动中间件与应用服务：

   ```bash
   cd deploy
   docker compose --env-file .env up -d --build
   ```

   首次启动 MySQL 会按序执行 `deploy/mysql/init/` 下的脚本：`01_schema.sql`（与 `schema/mysql_schema.sql` 同 SHA1，建 10 库 70 表）、`02_grants.sql`（为 `strata` 账号补授其余 9 个库的权限，避免 ERROR 1142）、`03_notify.sql`（与 `schema/03_notify.sql` 同 SHA1，增量补建 `strata_notify` 的 3 张业务表，合计 73 表）、`04_ai_seed.sql`（与 `schema/ai_seed.sql` 同内容，写入 17 个内置 AI 工具种子）。
3. 可选启动可观测组件（Prometheus / Grafana / Loki / Tempo）：

   ```bash
   docker compose --env-file .env --profile monitoring up -d
   ```
4. 导入开发种子数据（含超管账号与组织/权限初始化，幂等可重复执行）：

   ```bash
   mysql -h 127.0.0.1 -P 3306 -u root -p < schema/seed_dev.sql
   ```

   开发环境登录账号：`admin` / `Admin@2026`（仅用于本地开发，见 `schema/seed_dev.sql`）。
5. 常用开发命令：

   ```bash
   make build              # 编译全部模块
   make test               # 运行全部测试
   make vet && make fmt    # 静态检查与格式化
   make run SVC=iam        # 本地直起单个服务
   make gen-proto          # buf 生成 protobuf 到 gen/go
   make list               # 列出 Makefile 管理的 12 个服务（不含 outbox）
   ```

6. 健康检查：`GET http://localhost:8080/healthz`；查看网关生效路由：`GET http://localhost:8080/gateway/routes`；各业务服务均提供 `GET /healthz`，大部分提供 `/metrics`。

### 已知口径偏差

1. **JWT 签名算法与证书目录**：`pkg/authx` 使用 HS256 对称密钥（`JWT_SECRET`）在网关与各业务服务本地验签，非架构说明书规划的 RS256 公钥验签；`deploy/certs` 为空目录，compose 虽挂载但代码未读取（架构说明书 §5 与 §10 已注明实际实现）。
2. **时间存储口径**：各服务按容器本地时区（`Asia/Shanghai`）写入 `datetime(3)`，未按架构说明书要求的「UTC 存储、展示层转换」统一落地。

> 数据库连接串变量已统一：`deploy/docker-compose.yml` 在保留 `MYSQL_DSN`/`DB_NAME` 的同时，为所有使用数据库的服务显式注入 `DB_DSN`（含 gateway，用于将接口调用日志写入 `strata_base`），与 `pkg/config` 及各服务代码读取口径一致。修改 Topic 或库名时按 `docs/naming_and_conventions.zh.md` 第 4 章同步清单逐项更新。

## 七、使用说明（典型链路）

所有业务请求经网关 `http://localhost:8080` 转发，路径为 `/api/v1/<域>/...`。除登录与健康检查外，需携带 `Authorization: Bearer <access_token>`。

1. **统一登录**：`POST /api/v1/iam/auth/login`，请求体 `{"tenant_code":"strata","username":"admin","password":"..."}`；随后 `GET /api/v1/iam/me` 查看身份与权限，`POST /api/v1/iam/auth/logout` 登出并使会话失效。
2. **组织与权限**：`GET /api/v1/iam/orgs/tree` 查看组织闭包树；管理员通过 `/api/v1/iam/users`、`/api/v1/iam/roles` 配置角色、权限点与数据范围。
3. **发起审批**：在 `workflow` 定义并发布流程与表单后，OA 请假 `POST /api/v1/oa/leaves` → `POST /api/v1/oa/leaves/{id}/submit`；审批人在 `GET /api/v1/workflow/tasks/todo` 领取待办，调用 `POST /api/v1/workflow/tasks/{id}/approve` 或 `/reject`。审批完成事件经 outbox → Kafka 回写 OA 单据状态，并触发站内信通知。
4. **财务闭环**：`POST /api/v1/finance/expenses` 创建报销单并提交审批 → 预算占用 → `POST /api/v1/finance/expenses/{id}/voucher` 生成借贷平衡凭证 → `POST /api/v1/finance/vouchers/{id}/post` 过账 → `POST /api/v1/finance/periods/{year}/{month}/close` 期间结账锁定；`GET /api/v1/finance/reports/trial-balance` 查看试算平衡表。
5. **基础能力**：字典与单号走 `/api/v1/basedata/dicts`、`/api/v1/basedata/serials/{biz_type}/next`；附件走 `/api/v1/file/files`；站内信走 `/api/v1/notify/messages`。
6. **AI 能力**：流程设计器可添加 `AI` 节点并配置 `ai_config`（模型、提示词模板、输出 JSON Schema、工具、超时与 `fail_open`）；外部 Agent 使用 PAT 访问 `POST /api/v1/ai/mcp`；R1 写操作在 Web 页面 `#/strata/ai-actions` 由本人确认；详见 `docs/04_ai_agent_design.zh.md`。
6. **前端工程**：`web/` 为 Vue 3 + Vite + TypeScript + Element Plus 前端实现，独立说明见 `web/README.zh.md`；`docs/prototype/index.html` 为静态原型总览，可用于核对交互与接口规划。

## 八、实施路线与验收里程碑

阶段计划见 `docs/development_phase_plan.zh.md`，四个里程碑：

- **M1 能登录**（P0+P1）：统一登录闭环、越权被拒、组织数据按权限过滤。
- **M2 能审批**（P2+P3）：请假单多级审批、驳回/转办、待办与事件全链路正确。
- **M3 能记账**（P4）：报销审批 → 预算占用 → 自动生成凭证 → 期间结账锁定。
- **M4 能看数**（P5+P6）：大屏指标与业务库一致，合同与凭证对账零差异。

当前代码已覆盖 P0–P6 的主要实现（含 file/notify/basedata/outbox 能力域，以及 operation/bi/etl 经营与数据域），剩余工作集中在 P7 联调、压测与灰度上线。

## 九、参与贡献

1. Fork 本仓库，基于 `dev` 分支新建 `Feat_xxx` 分支。
2. 遵循「一服务一库」「统一命名口径」及 `pkg/` 公共库约定；涉及库名、Topic、Bucket、ClickHouse 表变更时，按 `docs/naming_and_conventions.zh.md` 第 4 章的同步清单逐项修改。
3. 提交前执行 `make fmt && make vet && make test`。
4. 提交代码并新建 Pull Request。
