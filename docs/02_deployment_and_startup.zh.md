---
AIGC:
    Label: "1"
    ContentProducer: 001191440300708461136T1XGW3
    ProduceID: b252860a2e9c9bac5fe38f8b13b2301d_4b3f50da00d811f29b6352540072b1e8
    ReservedCode1: UngyjUO5LIrM29xTeeiBDASEpjvFSxsmK0gF2WsOK6yyzAnnOt07uGa81RYaCTsmLcRgZIzaQ6YrPj4ECEHQ8PKz7tpTXjvIA3b91P4tgCtNCcThvMxuAoW7fZhRigyRD+PqXA5eh49N424r4Rfz/jYD+zNhozICvGSUvsAvRVpDjKvJEhjLhdsZI1k=
    ContentPropagator: 001191440300708461136T1XGW3
    PropagateID: b252860a2e9c9bac5fe38f8b13b2301d_4b3f50da00d811f29b6352540072b1e8
    ReservedCode2: UngyjUO5LIrM29xTeeiBDASEpjvFSxsmK0gF2WsOK6yyzAnnOt07uGa81RYaCTsmLcRgZIzaQ6YrPj4ECEHQ8PKz7tpTXjvIA3b91P4tgCtNCcThvMxuAoW7fZhRigyRD+PqXA5eh49N424r4Rfz/jYD+zNhozICvGSUvsAvRVpDjKvJEhjLhdsZI1k=
---

> **中文** | [English](./02_deployment_and_startup.md)

# 企业一体化平台 · 部署与启动手册

> 适用环境：macOS（Apple Silicon / Intel），本地开发与联调。生产部署仅需替换数据源与密钥，进程启动方式一致。
> 项目根目录：`/Users/chenghong/GolandProjects/strata`

## 1. 前置条件

| 项 | 要求 | 校验命令 |
| --- | --- | --- |
| Docker | Docker Desktop 运行中（本机路径 `/Applications/Docker.app/Contents/Resources/bin`，须在 PATH） | `docker ps` |
| Go | 1.26.5 | `go version` |
| 网络代理 | 首次拉依赖建议 `GOPROXY=https://goproxy.cn,direct` | `go env GOPROXY` |
| 端口 | 8080-8091 空闲；3306/6379/2379/9092/8123/9000/9005/9090/3000/3100/4317 未被占用 | `lsof -nP -iTCP:8080 -sTCP:LISTEN` |

## 2. 配置：`deploy/.env`

共 118 个变量（v1.2 新增 29 项：notify 外部通道 24 项 + file 回收 5 项；v1.3 新增 AI 相关变量 11 项），`scripts/start-all.sh` 会整体 source 后注入各进程。分组说明：

### 2.1 运行与密钥

| 变量 | 当前值 | 说明 |
| --- | --- | --- |
| `ENV` / `STRATA_ENV` | dev | 运行环境标识 |
| `LOG_LEVEL` | info | 日志级别 |
| `DATA_ROOT` | `/Users/chenghong/GolandProjects/strata/strata-data` | 容器数据落盘根目录 |
| `JWT_SECRET` | `dev-jwt-secret-please-change-0123456789` | **全平台唯一**，iam 签发、gateway/各服务校验共用；不一致会导致 401 |
| `JWT_ISSUER` | strata | 签发者 |
| `JWT_ACCESS_TTL` | 2h | 访问令牌有效期 |
| `IDGEN_NODE_ID` | — | 雪花 ID 节点号，多实例须唯一 |

### 2.2 数据源

`DB_DRIVER`、`DB_MAX_OPEN_CONNS`、`DB_MAX_IDLE_CONNS`、`DB_CONN_MAX_LIFETIME`，以及 10 条 DSN：

`DB_DSN_IAM`、`DB_DSN_WORKFLOW`、`DB_DSN_OA`、`DB_DSN_FINANCE`、`DB_DSN_OPERATION`、`DB_DSN_BASEDATA`、`DB_DSN_FILE`、`DB_DSN_NOTIFY`、`DB_DSN_BI`、`DB_DSN_ETL`、`DB_DSN_AI`（`strata_ai`）

格式：`strata:Strata@2026@tcp(127.0.0.1:3306)/<db>?charset=utf8mb4&parseTime=true&loc=Local`

另有 `CLICKHOUSE_DSN=clickhouse://default:@127.0.0.1:9000/bi`、`REDIS_ADDR`/`REDIS_PASSWORD`/`REDIS_DB`、`KAFKA_BROKERS=127.0.0.1:9092`（宿主机进程用）。

gateway 额外读取可选的 `DB_DSN`（指向 `strata_base`）：配置且数据库可达时，将接口调用日志异步批量写入 `sys_api_log`，否则仅输出结构化访问日志（compose 已为 gateway 注入该变量）。
`MYSQL_ROOT_PASSWORD`/`MYSQL_USER`/`MYSQL_PASSWORD` 供 compose 初始化使用。

### 2.3 对象存储

`MINIO_ENDPOINT=127.0.0.1:9005`、`MINIO_ACCESS_KEY`、`MINIO_SECRET_KEY`、`MINIO_USE_SSL=false`、`MINIO_BUCKET_FILE=strata-file`、`MINIO_BUCKET_ARCHIVE=strata-archive`。

### 2.4 端口

`GATEWAY_HTTP_PORT=8080`、`IAM_HTTP_PORT=8081`、`WORKFLOW_HTTP_PORT=8082`、`OA_HTTP_PORT=8083`、`FINANCE_HTTP_PORT=8084`、`FILE_HTTP_PORT=8085`、`NOTIFY_HTTP_PORT=8086`、`OPERATION_HTTP_PORT=8087`、`BI_HTTP_PORT=8088`、`ETL_HTTP_PORT=8089`、`BASEDATA_HTTP_PORT=8090`、`AI_HTTP_PORT=8091`。
注意：operation 服务代码内读取的端口变量名沿用 `FINANCE_HTTP_PORT`（`app/operation/cmd/main.go:49`），`scripts/start-all.sh` 会把 `OPERATION_HTTP_PORT` 的值导出为 `FINANCE_HTTP_PORT` 后再启动。单独手工启动 operation 时必须显式设置 `FINANCE_HTTP_PORT=8087`，否则会与 finance 抢占 8084。

### 2.5 服务互联与流程

| 变量 | 值 | 说明 |
| --- | --- | --- |
| `GATEWAY_BASE_URL` | `http://127.0.0.1:8080` | 业务调用统一入口 |
| `WORKFLOW_DIRECT_URL` | `http://127.0.0.1:8082` | **后台轮询专用直连**，绕开 gateway 会话校验 |
| `GATEWAY_RATE_QPS` | — | gateway 限流 QPS |
| `WF_PROCESS_CODE_DOC` / `_LEAVE` / `_EXPENSE` / `_PAYMENT` / `_CONTRACT` | `oa_doc` / `oa_leave` / `fin_expense` / `fin_payment` / `op_contract` | 各业务单对应的流程编码，必须与 workflow 已发布定义一致 |
| `OA_POLL_INTERVAL_SECONDS` / `FINANCE_POLL_INTERVAL_SECONDS` / `OPERATION_POLL_INTERVAL_SECONDS` | 60 / 60 / 60 | Kafka 不可用时的状态兜底轮询间隔 |

### 2.6 事件、集成与可观测

`KAFKA_CLIENT_ID`/`KAFKA_GROUP_ID`/`KAFKA_WRITE_TIMEOUT`、`OUTBOX_MODE=kafka`、`OUTBOX_INTERVAL=2s`、`OUTBOX_BATCH_SIZE=50`、`OUTBOX_ONCE=false`；
`ETL_INTERVAL_SECONDS=60`、`ETL_BOOTSTRAP_TENANT_ID`、`NOTIFY_EVENT_DEFAULT_RECEIVER`、`FINANCE_AUTO_CONSUME`；
`OTEL_ENABLED=false`、`OTEL_ENDPOINT`、`OTEL_SAMPLE_RATIO`、`GRAFANA_PASSWORD`。

### 2.6.1 AI Agent（v1.3 新增，共 11 项）

| 变量 | 默认 | 说明 |
|---|---|---|
| `INTERNAL_API_TOKEN` | 空 | 服务间 `/internal/*` 接口令牌（`X-Internal-Token`），ai / iam / workflow 共用；留空时内部接口一律 401 |
| `AI_VLLM_BASE_URL` | 空 | 内网 vLLM（OpenAI 兼容 `/v1/chat/completions`）地址；留空时 AI 节点任务失败并提示未配置 |
| `AI_VLLM_MODEL` | 空 | 默认模型名 |
| `AI_VLLM_API_KEY` | 空 | vLLM 鉴权（可选） |
| `AI_VLLM_ALLOWED_MODELS` | 空 | 允许的模型白名单（逗号分隔，留空不限制）；workflow 校验 `ai_config.model`，ai 消费者按白名单拒绝 |
| `AI_VLLM_TIMEOUT_MS` | 30000 | 单次 LLM 请求超时（毫秒） |
| `AI_MAX_TOKENS` | 1024 | 单次生成的最大 token 数 |
| `AI_TOOL_RESULT_MAX_BYTES` | 32768 | 工具结果回传模型前的最大字节数（超出截断） |
| `AI_WEB_BASE_URL` | `http://localhost:5173` | 待确认动作 `confirm_url` 的 Web 基址（`#/strata/ai-actions`） |

其余 2 项为 2.2 的 `DB_DSN_AI` 与 2.4 的 `AI_HTTP_PORT`。`ai` 容器另由 compose 注入 `KAFKA_GROUP_ID=ai-workflow-request`、`GATEWAY_BASE_URL`、`IAM_BASE_URL`、`WORKFLOW_BASE_URL`；`workflow` 与 `iam` 也注入同一 `INTERNAL_API_TOKEN`。

### 2.7 notify 外部通道（新增，共 24 项）

外部通道**默认全关**，只有 `INBOX`（站内信）默认可达。未开启的通道收到消息时保持 `send_status=0` 且不累加重试次数，不会伪造成发送成功。开启一项即生效，无需改代码。

| 分组 | 变量 | 默认 | 说明 |
|---|---|---|---|
| 发送任务 | `NOTIFY_DISPATCH_ENABLED` | true | 待发消息扫描任务总开关 |
| | `NOTIFY_DISPATCH_INTERVAL_SECONDS` | 30 | 扫描间隔 |
| | `NOTIFY_DISPATCH_BATCH_SIZE` | 50 | 单批条数 |
| | `NOTIFY_DISPATCH_MAX_RETRY` | 3 | 达上限置 `send_status=2`（失败终态） |
| 邮件 | `NOTIFY_EMAIL_ENABLED` | false | 开启前须填全 HOST/PORT/FROM |
| | `NOTIFY_EMAIL_HOST` / `NOTIFY_EMAIL_PORT` | 空 / 587 | SMTP 地址与端口 |
| | `NOTIFY_EMAIL_USERNAME` / `NOTIFY_EMAIL_PASSWORD` | 空 / 空 | SMTP 凭据，留空即不鉴权 |
| | `NOTIFY_EMAIL_FROM` / `NOTIFY_EMAIL_DEFAULT_TO` | 空 / 空 | 发件人 / 兜底收件人 |
| | `NOTIFY_EMAIL_SECURITY` | starttls | `starttls` / `tls` / `plain` |
| | `NOTIFY_EMAIL_TIMEOUT_SECONDS` | 10 | 发送超时 |
| 短信 | `NOTIFY_SMS_ENABLED` | false | 供应商 HTTP 接口 |
| | `NOTIFY_SMS_ENDPOINT` / `NOTIFY_SMS_TOKEN` | 空 / 空 | 接口地址 / Bearer Token |
| | `NOTIFY_SMS_SIGN` / `NOTIFY_SMS_TEMPLATE_CODE` | 空 / 空 | 签名 / 模板编码 |
| | `NOTIFY_SMS_DEFAULT_TO` / `NOTIFY_SMS_TIMEOUT_SECONDS` | 空 / 10 | 兜底手机号 / 超时 |
| Webhook | `NOTIFY_WEBHOOK_ENABLED` | false | POST JSON，2xx 判成功 |
| | `NOTIFY_WEBHOOK_DEFAULT_URL` / `NOTIFY_WEBHOOK_TOKEN` | 空 / 空 | 回调地址 / Bearer Token |
| | `NOTIFY_WEBHOOK_TIMEOUT_SECONDS` | 10 | 超时 |

`GET /healthz`（notify）返回 `channels` 数组，逐通道给出 `enabled` 与未开启原因，便于现场排障。
当前无用户邮箱/手机号档案表，投递目标取各通道 `DEFAULT_TO`；接入用户档案后只需替换适配器的 `ResolveTarget`。

### 2.8 file 直传未完成回收（新增，共 5 项）

| 变量 | 默认 | 说明 |
|---|---|---|
| `FILE_REAPER_ENABLED` | true | 回收任务开关 |
| `FILE_REAPER_INTERVAL_SECONDS` | 86400 | 扫描间隔（24h） |
| `FILE_PENDING_UPLOAD_TTL_SECONDS` | 86400 | 直传未完成超期阈值（24h） |
| `FILE_REAPER_BATCH_SIZE` | 200 | 单批条数 |
| `FILE_REAPER_DRY_RUN` | false | true 时只统计不删对象、不写库，用于上线前演练 |

回收语义：`upload_status=0` 且超期 → 判断 MinIO 对象是否存在 → 删除对象 → 回写 `upload_status=2`、`deleted=1`（条件 `deleted=0 AND upload_status=0` 保证幂等）。
**只有对象删除成功或对象本就不存在才回写记录**；删除失败时记录保持原状等下一轮，不会出现「记录已回收但对象仍在」。
`sys_file.upload_status` 取值：`0=待上传`、`1=已完成`、`2=已回收`。

## 3. 启动中间件

```bash
cd /Users/chenghong/GolandProjects/strata/deploy
docker compose --env-file .env up -d
docker ps            # 期望 10 个容器 Up：mysql redis etcd kafka clickhouse minio prometheus grafana loki tempo
```

首次启动 MySQL 会自动执行 `deploy/mysql/init/`：

| 文件 | 作用 |
| --- | --- |
| `01_schema.sql`（1262 行） | 10 库 70 表全量 DDL（与 `schema/mysql_schema.sql` 同 SHA1） |
| `02_grants.sql`（19 行） | `strata` 账号对 10 库授权（含 `_` 转义） |
| `03_notify.sql`（64 行） | notify 三表增量（与 01 合计 73 表） |
| `04_ai_seed.sql`（113 行） | `strata_ai.ai_tool` 17 个内置工具种子（幂等，与 `schema/ai_seed.sql` 同内容） |

ClickHouse 首次启动执行 `deploy/clickhouse/init/01_bi.sql`（86 行，建 `bi` 库及 4 表）。

> ⚠️ **数据目录现状**：`deploy/.env` 的 `DATA_ROOT` 已指向新目录 `strata-data`，但当前运行中的容器仍挂在旧路径 `/Users/chenghong/workSpace/strata-data`（`docker inspect strata-mysql` 可查）。切换需 `docker compose down` 后用新 `DATA_ROOT` 重建容器，属于数据迁移动作，须先备份 `strata-data/mysql` 再执行。

`schema/` 下的增量脚本已全部并入基线 `schema/mysql_schema.sql`（`sys_file` 直传/软删字段、`wf_process_inst.origin_inst_id`、`wf_process_cc.idx_inst`、`sys_outbox.idx_topic`、`wf_process_node` 坐标列、`biz_bi.etl_job`）：新建库执行 `init/01_schema.sql` + `03_notify.sql` + `04_ai_seed.sql` 即可得到完整 73 表与 17 个 AI 工具种子（存量库还需执行 `ALTER TABLE strata_wf.wf_process_node ADD COLUMN ai_config JSON ...`，因 `CREATE TABLE IF NOT EXISTS` 不会补列），旧库可重复执行基线补齐缺失列/索引（均带 `IF NOT EXISTS`）。

```
schema/mysql_schema.sql               # 基线（等同 init/01_schema.sql，可重复执行）
schema/03_notify.sql                  # notify 三表增量（幂等）
schema/ai_seed.sql                    # AI 工具种子（等同 deploy/mysql/init/04_ai_seed.sql）
schema/04_bi_clickhouse.sql           # ClickHouse bi 库 4 表（等同 deploy/clickhouse/init/01_bi.sql）
schema/seed_dev.sql                   # 开发种子数据（admin 账号、基础字典）
# 以下为历史增量脚本，内容已并入基线，仅供核对旧库升级记录：
schema/2026_12_23_wf_p2_increment.sql # 流程 P2 增量（ALTER 非幂等，已补过的库勿重复执行）
schema/2026_12_23_file_increment.sql  # 文件增量（逐列检查 information_schema，幂等）
schema/05_bi_mysql.sql                # biz_bi 元数据表（含 etl_job，已并入基线）
```

## 4. 启动服务（容器化，当前默认方式）

全部 Go 服务已打包进统一镜像 `strata-go:local`，与中间件一起由 compose 编排，
共 **22 个容器**：6 个中间件 + 12 个 HTTP 服务 + 4 个 outboxd 投递器。

```bash
cd /Users/chenghong/GolandProjects/strata

# 1. 交叉编译 13 个 linux/arm64 静态二进制到 go/bin/（12 个 HTTP 服务 + outbox，秒级）
bash go/build.sh

# 2. 构建运行镜像（只构建一次，13 个二进制共用同一镜像）
cd deploy
docker compose --env-file .env build

# 3. 启动全部（中间件 + 12 服务 + 4 outboxd）
docker compose --env-file .env up -d

# 4. 单服务重启
docker compose --env-file .env up -d --no-deps --force-recreate oa
```

各服务启动参数由 compose 的 `environment` 段注入，关键约定：

| 约定 | 说明 |
|---|---|
| 统一镜像 + `command` | 13 个二进制在同一镜像 `/app/bin/` 下，各服务用 `command` 指定启动哪一个 |
| 服务名寻址 | 容器内一律用服务名（`mysql:3306`、`workflow:8082`），禁用 `127.0.0.1` |
| `IDGEN_NODE_ID` | 逐服务唯一（gateway=1 … basedata=11、ai=12），避免雪花 ID 跨容器撞号 |
| `CLICKHOUSE_DSN` | 须写完整 DSN `clickhouse://default:@clickhouse:9000/bi` |
| `MINIO_ENDPOINT` | 容器内 `minio:9000`（宿主机映射的是 9005） |
| `outboxd` | 一库一容器，用 `OUTBOX_DB_DSN` 指向各自库 |
| `gateway` — `DB_DSN` | 指向 `strata_base`，用于将接口调用日志写入 `sys_api_log`；可选，未配置时仅输出访问日志 |

端口映射：`gateway` 为 `8080:8080` 对外；其余服务为 `127.0.0.1:<port>:<port>`，仅供宿主机调试。

### 4.1 宿主机进程模式（保留，用于无 Docker 调试）

```bash
make build                    # 编译到 temp/bin
make run-all                  # 后台启动 12 服务 + outbox 投递器
bash scripts/start-all.sh iam finance   # 只启动指定服务
```

该模式下产物落在 `temp/bin/`、`temp/logs/`、`temp/run/`。
**注意**：两种模式端口冲突，切换前须先停掉另一种。

## 5. 健康检查与停止

```bash
# 容器模式
docker compose --env-file .env ps          # 容器状态（期望 22 个 Up，业务服务 healthy）
docker compose --env-file .env stop        # 停止
docker compose --env-file .env down        # 停止并删除容器（不动数据卷）

# 通用（两种模式都可用，走宿主机端口）
make health
bash scripts/health.sh
```

期望输出：12 个服务全部 200，基础设施 MySQL/Redis/Kafka/ClickHouse/MinIO/etcd/Tempo 全部可达。
Tempo 已暴露 `127.0.0.1:3200`（`/status` 可查版本）。

## 6. Makefile 目标

| 目标 | 作用 |
| --- | --- |
| `help` | 列出全部目标 |
| `build` / `vet` / `fmt` / `fmt-check` / `test` / `tidy` | 构建、静态检查、格式化、格式校验（`gofmt -l app pkg` 须为空）、测试、依赖整理 |
| `gen-proto` | 生成 protobuf 代码到 `gen/go` |
| `run` / `list` | 单服务前台启动 / 列出服务 |
| `run-all` / `stop-all` | 全量后台启动 / 停止 |
| `health` | 健康汇总 |
| `clean` | 清理构建产物 |

## 7. 故障排查

| 现象 | 原因 | 处理 |
| --- | --- | --- |
| 除 login 外所有接口 401 / 40101 | `JWT_SECRET` 不一致，或本机有旧进程占用 8080/8081 用另一套密钥 | 核对 `deploy/.env` 与进程实际 env；`lsof -nP -iTCP:8080 -sTCP:LISTEN` 查占用并清理 |
| outbox 日志 `dial tcp: lookup kafka: no such host` | Kafka `advertised.listeners` 仅 `kafka:9092`，宿主机不可解析 | **已解决（2026-12-26）**：compose 为双 listener（INTERNAL `kafka:9092` / HOST `127.0.0.1:9092`，宿主机映射 `9092:9094`），容器已重启生效，审批回写实测 1-1.5 秒 |
| 审批通过后业务单一直 RUNNING | Kafka 事件未到位，或轮询被 gateway 会话校验拒绝 | 确认 `WORKFLOW_DIRECT_URL` 生效；查 `temp/logs/<svc>.log` 是否出现 `40101 登录状态已失效`（说明走了 gateway）；兜底轮询最长等待约 60-70 秒 |
| 报销生成凭证 412 | 该报销已生成过凭证 | 查 `fin_expense.voucher_id`；确为重复操作属预期保护 |
| 凭证过账 404 | 传的是报销单 ID 而凭证 ID 在 `expense.voucher_id` | 使用 `voucher_id` 调 `/api/v1/finance/vouchers/{id}/post` |
| 合同提交后流程码不匹配 | `WF_PROCESS_CODE_CONTRACT` 与已发布定义 code 不一致 | 已修为 `op_contract`，改定义时同步 env |
| `make health` 报 Tempo 3200 | Tempo 未暴露健康端点 | 忽略，或用 4317 探测 OTLP 端口 |
| MySQL 连接被拒 | `strata` 账号未授权或 DSN 密码错 | 重跑 `deploy/mysql/init/02_grants.sql` |
| AI 节点任务长时间 PENDING / FAILED | 未配置 `AI_VLLM_BASE_URL`/`AI_VLLM_MODEL`，或 `ai` 容器无法访问 vLLM、`INTERNAL_API_TOKEN` 不一致 | 查 `docker logs strata-ai`；`GET /healthz` 各服务均含 `ai`；待确认动作接口 401 先核对 `INTERNAL_API_TOKEN` |
| MCP 调用返回 401 `MCP_REQUIRES_PAT` | 用 JWT 调 `/api/v1/ai/mcp`，或 PAT 非法/过期/已吊销 | 用 `plat_pat_` 开头的 PAT；PAT 仅在创建时显示一次明文 |
*（内容由AI生成，仅供参考）*
