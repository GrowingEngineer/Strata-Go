> **中文** | [English](./00_overview_and_architecture.md)

# 企业一体化平台 · 总览与架构

> 版本口径：本文所有端口、库表数、接口数、代码行数均以 2026-12-25 本机实测与代码扫描结果为准，不采用设计阶段预估。
> 项目根目录：`/Users/chenghong/GolandProjects/strata`

## 1. 平台定位

面向集团级内部管理的服务化后端平台，覆盖身份权限、流程审批、基础数据、文件、通知、协同办公、财务、经营、指标分析与数据集成九大领域。

技术栈（`go.mod`，Go 1.26.5）：

| 类别 | 选型 |
| --- | --- |
| 语言/运行时 | Go 1.26.5，单 module `strata` |
| HTTP | 标准库 `net/http`（Go 1.22+ 增强路由）+ 自建 `httpapi` 分层骨架 |
| 关系库 | MySQL 8.0，`go-sql-driver/mysql` v1.10.1 |
| 缓存/会话 | Redis，`redis/go-redis/v9` v9.22.0 |
| 消息 | Kafka（`segmentio/kafka-go` v0.4.51）+ 本地 outbox 投递表 |
| 分析库 | ClickHouse（`ClickHouse/clickhouse-go/v2` v2.53.0） |
| 对象存储 | MinIO（`minio-go/v7` v7.4.1），S3 兼容 |
| 鉴权 | JWT（`golang-jwt/jwt/v5` v5.4.0）+ Redis 会话 |
| 表达式 | `expr-lang/expr` v1.18.2（流程条件分支） |
| 金额 | `shopspring/decimal` v1.6.0（全平台禁用 float 记账） |
| 可观测 | OpenTelemetry v1.48.0 → Tempo/Prometheus/Loki/Grafana |

不使用 Java、不使用 Nacos；服务注册与配置发现由 etcd + 环境变量共同承担。

## 2. 服务拓扑

| 服务 | 目录 | 端口 | 库 | 职责 |
| --- | --- | --- | --- | --- |
| gateway | `app/gateway` | 8080 | `strata_base`（接口调用日志） | 统一入口、路由转发、JWT 验签、Redis 会话校验、限流、trace 透传、接口调用日志采集（`sys_api_log`） |
| iam | `app/iam` | 8081 | `strata_iam` | 登录、会话、组织树、用户、角色、权限、数据权限 |
| workflow | `app/workflow` | 8082 | `strata_wf` | 流程定义/发布、实例、待办、审批、驳回、加签、转办、抄送、表单、条件分支 |
| oa | `app/oa` | 8083 | `biz_oa` | 公文、请假，审批结果回写 |
| finance | `app/finance` | 8084 | `biz_finance` | 科目、期间、凭证、报销、发票、付款、预算 |
| file | `app/file` | 8085 | `strata_file` | 上传下载、SHA256 去重、预签名直传、逻辑删除 |
| notify | `app/notify` | 8086 | `strata_notify` | 模板、站内消息、未读数、事件触发通知 |
| operation | `app/operation` | 8087 | `biz_operation` | 项目、合同、目标、经营数据、回款 |
| bi | `app/bi` | 8088 | `biz_bi` + ClickHouse `bi` | 指标定义、查询、序列/对比/明细、看板渲染、总览 |
| etl | `app/etl` | 8089 | `biz_bi` + ClickHouse `bi` | 内置抽取任务、水位、运行日志、定时调度 |
| basedata | `app/basedata` | 8090 | `strata_base` | 字典、统一取号、审计日志、接口调用日志查询与统计 |
| ai | `app/ai` | 8091 | `strata_ai`（另读写 `strata_wf.wf_ai_task`） | 流程 AI 节点（vLLM 调用与回调）、MCP 工具网关（PAT、工具注册表、委派身份、R1 写操作待确认）、配额与审计 |
| outbox | `app/outbox` | — | 各业务库 `sys_outbox` | 轮询 outbox 表投递 Kafka（`OUTBOX_MODE=kafka`） |

基础设施容器（`deploy/docker-compose.yml`，均绑定 `127.0.0.1`）：

| 组件 | 端口 | 容器名 | 说明 |
| --- | --- | --- | --- |
| MySQL | 3306 | strata-mysql | 10 个业务库 |
| Redis | 6379 | strata-redis | 会话、幂等键 |
| etcd | 2379 | strata-etcd | 配置发现 |
| Kafka | 9092 | strata-kafka | 双 listener：INTERNAL `kafka:9092`（容器内）/ HOST `127.0.0.1:9092`（宿主机） |
| ClickHouse | 8123(HTTP)/9000(native) | strata-clickhouse | `bi` 库 4 表 |
| MinIO | 9005 | strata-minio | `strata-file`、`strata-archive` |
| Prometheus | 9090 | strata-prometheus | 指标 |
| Grafana | 3000 | strata-grafana | 看板 |
| Loki | 3100 | strata-loki | 日志 |
| Tempo | 4317/3200 | strata-tempo | 链路 |

## 3. 代码结构

单 module、按服务平铺，每服务内部统一四层：

```
app/<service>/
├── cmd/main.go            # 启动：读环境变量 → 建依赖 → 注册路由 → 优雅退出
└── internal/<service>/
    ├── model/             # 表结构体 + DTO
    ├── repo/              # SQL / ClickHouse / MinIO 访问
    ├── service/           # 业务规则、事务、事件、轮询
    └── httpapi/           # 路由注册 + 参数绑定 + 统一响应
pkg/                       # 12 个公共包，跨服务复用
schema/                    # DDL（MySQL / ClickHouse 增量脚本）
deploy/                    # compose、.env、初始化 SQL
scripts/                   # start-all / stop-all / health
docs/                      # 本文档集
```

公共包（`pkg/`）：

| 包 | 职责 |
| --- | --- |
| `authx` | JWT Claims、验签中间件、DataScope 注入 |
| `session` | Redis 会话读写、token_version 校验 |
| `datascope` | 数据权限解析与 SQL 片段拼接（含单元测试） |
| `remote` | 服务间轻量 HTTP 客户端：JWT 透传、超时、错误码与 trace 透传 |
| `idgen` | 雪花 ID（`IDGEN_NODE_ID`） |
| `outbox` | 事件写入与投递器 |
| `mqx` | Kafka 生产者/消费者封装 |
| `dbx` | 连接池、分页 |
| `decimals` | 金额解析与运算约束 |
| `errcode` | 统一错误码 |
| `config` | 环境变量读取与默认值 |
| `otelx` | OTel 初始化 |

代码规模（去测试文件行数）：

| 服务 | 行数 | 服务 | 行数 |
| --- | --- | --- | --- |
| finance | 6686 | operation | 4386 |
| workflow | 4735 | iam | 3565 |
| oa | 3044 | bi | 2952 |
| basedata | 2306 | etl | 1969 |
| notify | 1753 | file | 1616 |
| gateway | 820 | outbox | 441 |
| pkg | 2887 | 合计 | 37160 |

## 4. 数据模型总览

MySQL 10 库共 73 张表（实测 `information_schema`）：

| 库 | 表数 | 主要表 |
| --- | --- | --- |
| `strata_iam` | 13 | `iam_tenant`、`iam_org`、`iam_org_closure`、`iam_user`、`iam_user_org`、`iam_role`、`iam_user_role`、`iam_permission`、`iam_role_permission`、`iam_data_scope`、`iam_sso_client`、`sys_outbox`、`sys_idempotent` |
| `strata_base` | 7 | `sys_dict`、`sys_dict_item`、`sys_serial`、`sys_audit_log`、`sys_api_log`、`sys_outbox`、`sys_idempotent` |
| `strata_wf` | 12 | `wf_form_def`、`wf_process_def`、`wf_process_node`、`wf_process_edge`、`wf_process_inst`、`wf_process_var`、`wf_process_task`、`wf_process_record`、`wf_process_cc`、`wf_ai_task`、`sys_outbox`、`sys_idempotent` |
| `strata_file` | 3 | `sys_file`、`sys_outbox`、`sys_idempotent` |
| `strata_notify` | 5 | `notify_template`、`notify_message`、`notify_send_log`、`sys_outbox`、`sys_idempotent` |
| `biz_oa` | 4 | `oa_leave`、`oa_document`、`sys_outbox`、`sys_idempotent` |
| `biz_finance` | 12 | `fin_account`、`fin_period`、`fin_budget`、`fin_budget_exec`、`fin_invoice`、`fin_expense`、`fin_expense_item`、`fin_payment`、`fin_voucher`、`fin_voucher_entry`、`sys_outbox`、`sys_idempotent` |
| `biz_operation` | 6 | `op_contract`、`op_project`、`op_target`、`op_biz_data`、`sys_outbox`、`sys_idempotent` |
| `biz_bi` | 5 | `bi_metric_def`、`bi_dashboard`、`etl_job`、`sys_outbox`、`sys_idempotent` |
| `strata_ai` | 6 | `ai_tool`、`ai_tool_call`、`ai_pending_action`、`ai_pat`、`sys_outbox`、`sys_idempotent` |

ClickHouse `bi` 库 4 表：`bi_detail`（明细）、`bi_agg`（预聚合）、`etl_watermark`（水位）、`etl_run_log`（运行日志）。

跨库约定：每库自带 `sys_outbox`（事件）、`sys_idempotent`（消费幂等）；业务单号统一向 basedata 取（`OA_DOC`、`OA_LEAVE`、`EX`、`PA`、`PRJ`、`CONTRACT`）。

## 5. 关键链路

### 5.1 认证与鉴权

```
客户端 → gateway(8080)
  ├─ 白名单：/healthz、/metrics、/gateway/routes、/api/v1/iam/auth/login|refresh|publickey
  └─ 其余：JWT 验签 → Redis 会话存在性 + token_version 比对
       ├─ 通过 → 按 prefix 转发到目标服务（透传 Authorization / X-Request-Id / traceparent）
       └─ 失败 → 401 / 40101「登录状态已失效，请重新登录」
```

要点：**服务自签的轮询令牌不是登录会话**，不写 Redis，因此后台轮询必须直连目标服务（`WORKFLOW_DIRECT_URL=http://127.0.0.1:8082`），不能经 gateway。oa、finance、operation 均已按此实现。

### 5.2 审批闭环

```
业务服务（oa/finance/operation）
  1. 建单（取号 basedata）→ 2. submit：调 workflow 建实例，写 process_inst_id
  3. 审批人在 workflow 待办 approve/reject（按 inst_id 匹配）
  4. 终态写 sys_outbox → outbox 投递 strata.workflow.process.completed.v1
  5. 业务服务消费该 topic（sys_idempotent 按 event_id 去重）回写业务状态
     兜底：Kafka 不可用时，每 60s 轮询 workflow 实例状态回写（OA/FINANCE/OPERATION_POLL_INTERVAL_SECONDS）
```

事件 payload：`bizId`、`processInstanceId`、`result`、`endTime`。

### 5.3 数据权限

`pkg/datascope` 依据角色 data_scope（ALL / ORG_AND_CHILD / ORG / SELF）拼接 `org_id IN (...)` 或 `created_by = ?`，在 repo 层生效；越权访问详情返回 403/40301。

### 5.4 分析链路

```
业务库(biz_finance/biz_operation) --etl 任务--> ClickHouse bi_detail --聚合--> bi_agg
                                                    ↑
                                       etl_watermark / etl_run_log
bi 服务读 bi_agg / bi_detail → /query、/query/series、/query/compare、/query/detail、/overview、/dashboards/{id}/render
```

指标、看板定义存 MySQL `biz_bi`；查询全部走参数白名单校验（指标码、聚合方式、粒度、源表、列名），非法输入统一 400/40001。

### 5.5 AI 节点与 MCP 工具链路

```
workflow 定义含 AI 节点（ai_config）→ 审批推进进入 AI 节点
  1. workflow 事务内写 wf_ai_task(PENDING) + sys_outbox（strata.ai.workflow.request.v1，仅 task_id）
  2. ai 服务消费 → 调 workflow 内部接口取上下文 → 调内网 vLLM（OpenAI 兼容）按 output_schema 产出结构化结果
  3. ai 回调 /internal/workflow/ai-tasks/{id}/result → workflow 按 CAS 落 result、写 wf_process_var 与 AI_SUGGEST 记录
  4. 按流程连线条件（如 ai_risk.level == "HIGH"）路由到后续审批节点；超时 30s 扫描按 fail_open 兜底

外部 Agent / MCP 客户端 → POST /api/v1/ai/mcp（Authorization: Bearer plat_pat_xxx）
  → 网关校验 PAT 前缀并原样转发（仅 /api/v1/ai/mcp 放行）→ ai 服务校验 PAT 哈希、有效期、scope
  → 调 IAM /internal/iam/claims 取最新角色与数据范围 → tools/list / tools/call
  → R0 工具直接以 60s ai_actor JWT 委派调用下游（写 ai_tool_call 与网关 sys_api_log）
  → R1 工具落 ai_pending_action(PENDING_CONFIRM)，用户在 Web #/strata/ai-actions 确认后才真正写业务单据
```

## 6. 统一约定

响应体：`{"code":0,"message":"ok","data":{...}}`；分页统一 `{list,total,page,page_size,total_page}`。

错误码（`pkg/errcode`）：

| code | HTTP | 含义 |
| --- | --- | --- |
| 0 | 200 | 成功 |
| 40001 | 400 | 参数非法 |
| 40101 | 401 | 未认证/会话失效 |
| 40102 | 401 | Token 过期 |
| 40301 | 403 | 无权限 |
| 40401 | 404 | 资源不存在 |
| 40901 | 409 | 冲突（重复、状态不允许） |
| 41201 | 412 | 前置条件不满足（如重复过账、重复生成凭证、任务已停用） |
| 41001 | 410 | 资源已过期（如待确认动作过期） |
| 42901 | 429 | 触发限流 |
| 50001 | 500 | 内部错误 |

金额一律 `decimal` 字符串（如 `"1560.00"`），借贷必须平衡后才允许过账。
