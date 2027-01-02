> **English** | [中文](./00_overview_and_architecture.zh.md)

# Enterprise Integrated Strata · Overview and Architecture

> Version basis: every port, database/table count, API count and code line count in this document reflects the local measurements and code scans of 2026-12-25, not design-phase estimates.
> Project root: `/Users/chenghong/GolandProjects/strata`

## 1. Strata Positioning

A service-oriented back-end strata for group-level internal management, covering nine domains: identity and permissions, process approval, master data, files, notifications, collaborative office, finance, operations, metric analytics and data integration.

Technology stack (`go.mod`, Go 1.26.5):

| Category | Choice |
| --- | --- |
| Language / runtime | Go 1.26.5, single module `strata` |
| HTTP | Standard library `net/http` (Go 1.22+ enhanced routing) + in-house `httpapi` layered skeleton |
| Relational database | MySQL 8.0, `go-sql-driver/mysql` v1.10.1 |
| Cache / session | Redis, `redis/go-redis/v9` v9.22.0 |
| Messaging | Kafka (`segmentio/kafka-go` v0.4.51) + local outbox delivery tables |
| Analytics database | ClickHouse (`ClickHouse/clickhouse-go/v2` v2.53.0) |
| Object storage | MinIO (`minio-go/v7` v7.4.1), S3-compatible |
| Authentication | JWT (`golang-jwt/jwt/v5` v5.4.0) + Redis session |
| Expressions | `expr-lang/expr` v1.18.2 (process conditional branches) |
| Money | `shopspring/decimal` v1.6.0 (floating point forbidden for accounting) |
| Observability | OpenTelemetry v1.48.0 → Tempo/Prometheus/Loki/Grafana |

No Java and no Nacos; service registration and configuration discovery are handled jointly by etcd and environment variables.

## 2. Service Topology

| Service | Directory | Port | Database | Responsibility |
| --- | --- | --- | --- | --- |
| gateway | `app/gateway` | 8080 | `strata_base` (API call logs) | Single entry, route forwarding, JWT verification, Redis session validation, rate limiting, trace propagation, API call log capture (`sys_api_log`) |
| iam | `app/iam` | 8081 | `strata_iam` | Sign-in, sessions, organization tree, users, roles, permissions, data permissions |
| workflow | `app/workflow` | 8082 | `strata_wf` | Process definition/publish, instances, todo, approve, reject, add-sign, transfer, CC, forms, conditional branches |
| oa | `app/oa` | 8083 | `biz_oa` | Official documents and leave requests; approval-result write-back |
| finance | `app/finance` | 8084 | `biz_finance` | Accounts, periods, vouchers, expenses, invoices, payments, budgets |
| file | `app/file` | 8085 | `strata_file` | Upload/download, SHA256 deduplication, presigned direct upload, logical delete |
| notify | `app/notify` | 8086 | `strata_notify` | Templates, in-app messages, unread counts, event-triggered notifications |
| operation | `app/operation` | 8087 | `biz_operation` | Projects, contracts, targets, operational data, receipts |
| bi | `app/bi` | 8088 | `biz_bi` + ClickHouse `bi` | Metric definitions, queries, series/compare/detail, dashboard rendering, overview |
| etl | `app/etl` | 8089 | `biz_bi` + ClickHouse `bi` | Built-in extraction jobs, watermarks, run logs, scheduled execution |
| basedata | `app/basedata` | 8090 | `strata_base` | Dictionaries, unified serial numbers, audit log, API call log query and statistics |
| ai | `app/ai` | 8091 | `strata_ai` (also reads/writes `strata_wf.wf_ai_task`) | Workflow AI nodes (vLLM calls and callbacks), MCP tool gateway (PAT, tool registry, delegated identity, R1 write confirmation), quotas and audit |
| outbox | `app/outbox` | — | `sys_outbox` in every business database | Polls outbox tables and publishes to Kafka (`OUTBOX_MODE=kafka`) |

Infrastructure containers (`deploy/docker-compose.yml`, all bound to `127.0.0.1`):

| Component | Port | Container name | Notes |
| --- | --- | --- | --- |
| MySQL | 3306 | strata-mysql | 10 business databases |
| Redis | 6379 | strata-redis | Sessions, idempotency keys |
| etcd | 2379 | strata-etcd | Configuration discovery |
| Kafka | 9092 | strata-kafka | Dual listeners: INTERNAL `kafka:9092` (inside containers) / HOST `127.0.0.1:9092` (host) |
| ClickHouse | 8123(HTTP)/9000(native) | strata-clickhouse | Database `bi`, 4 tables |
| MinIO | 9005 | strata-minio | `strata-file`, `strata-archive` |
| Prometheus | 9090 | strata-prometheus | Metrics |
| Grafana | 3000 | strata-grafana | Dashboards |
| Loki | 3100 | strata-loki | Logs |
| Tempo | 4317/3200 | strata-tempo | Traces |

## 3. Code Structure

Single module, laid out flat per service; every service uses the same four layers:

```
app/<service>/
├── cmd/main.go            # startup: read env → build dependencies → register routes → graceful shutdown
└── internal/<service>/
    ├── model/             # table structs + DTOs
    ├── repo/              # SQL / ClickHouse / MinIO access
    ├── service/           # business rules, transactions, events, polling
    └── httpapi/           # route registration + parameter binding + unified response
pkg/                       # 12 shared packages reused across services
schema/                    # DDL (MySQL / ClickHouse incremental scripts)
deploy/                    # compose, .env, initialization SQL
scripts/                   # start-all / stop-all / health
docs/                      # this documentation set
```

Shared packages (`pkg/`):

| Package | Responsibility |
| --- | --- |
| `authx` | JWT claims, verification middleware, DataScope injection |
| `session` | Redis session read/write, token_version validation |
| `datascope` | Data-permission parsing and SQL fragment assembly (with unit tests) |
| `remote` | Lightweight inter-service HTTP client: JWT propagation, timeouts, error code and trace propagation |
| `idgen` | Snowflake IDs (`IDGEN_NODE_ID`) |
| `outbox` | Event writing and dispatcher |
| `mqx` | Kafka producer/consumer wrappers |
| `dbx` | Connection pool, pagination |
| `decimals` | Money parsing and arithmetic constraints |
| `errcode` | Unified error codes |
| `config` | Environment-variable reading and defaults |
| `otelx` | OTel initialization |

Code size (excluding test files):

| Service | Lines | Service | Lines |
| --- | --- | --- | --- |
| finance | 6686 | operation | 4386 |
| workflow | 4735 | iam | 3565 |
| oa | 3044 | bi | 2952 |
| basedata | 2306 | etl | 1969 |
| notify | 1753 | file | 1616 |
| gateway | 820 | outbox | 441 |
| pkg | 2887 | Total | 37160 |

## 4. Data Model Overview

MySQL: 10 databases, 73 tables in total (measured via `information_schema`):

| Database | Tables | Main tables |
| --- | --- | --- |
| `strata_iam` | 13 | `iam_tenant`, `iam_org`, `iam_org_closure`, `iam_user`, `iam_user_org`, `iam_role`, `iam_user_role`, `iam_permission`, `iam_role_permission`, `iam_data_scope`, `iam_sso_client`, `sys_outbox`, `sys_idempotent` |
| `strata_base` | 7 | `sys_dict`, `sys_dict_item`, `sys_serial`, `sys_audit_log`, `sys_api_log`, `sys_outbox`, `sys_idempotent` |
| `strata_wf` | 12 | `wf_form_def`, `wf_process_def`, `wf_process_node`, `wf_process_edge`, `wf_process_inst`, `wf_process_var`, `wf_process_task`, `wf_process_record`, `wf_process_cc`, `wf_ai_task`, `sys_outbox`, `sys_idempotent` |
| `strata_file` | 3 | `sys_file`, `sys_outbox`, `sys_idempotent` |
| `strata_notify` | 5 | `notify_template`, `notify_message`, `notify_send_log`, `sys_outbox`, `sys_idempotent` |
| `biz_oa` | 4 | `oa_leave`, `oa_document`, `sys_outbox`, `sys_idempotent` |
| `biz_finance` | 12 | `fin_account`, `fin_period`, `fin_budget`, `fin_budget_exec`, `fin_invoice`, `fin_expense`, `fin_expense_item`, `fin_payment`, `fin_voucher`, `fin_voucher_entry`, `sys_outbox`, `sys_idempotent` |
| `biz_operation` | 6 | `op_contract`, `op_project`, `op_target`, `op_biz_data`, `sys_outbox`, `sys_idempotent` |
| `biz_bi` | 5 | `bi_metric_def`, `bi_dashboard`, `etl_job`, `sys_outbox`, `sys_idempotent` |
| `strata_ai` | 6 | `ai_tool`, `ai_tool_call`, `ai_pending_action`, `ai_pat`, `sys_outbox`, `sys_idempotent` |

ClickHouse database `bi`, 4 tables: `bi_detail` (detail), `bi_agg` (pre-aggregates), `etl_watermark` (watermarks), `etl_run_log` (run logs).

Cross-database conventions: every database carries its own `sys_outbox` (events) and `sys_idempotent` (consumer idempotency); business serial numbers are always obtained from basedata (`OA_DOC`, `OA_LEAVE`, `EX`, `PA`, `PRJ`, `CONTRACT`).

## 5. Key Flows

### 5.1 Authentication and Authorization

```
Client → gateway(8080)
  ├─ Allow-list: /healthz, /metrics, /gateway/routes, /api/v1/iam/auth/login|refresh|publickey
  └─ Everything else: JWT verification → Redis session existence + token_version comparison
       ├─ Pass → forward by prefix to the target service (propagating Authorization / X-Request-Id / traceparent)
       └─ Fail → 401 / 40101 "Session expired, please sign in again"
```

Key point: **a self-signed polling token from a service is not a sign-in session** and is not stored in Redis, so background polling must connect directly to the target service (`WORKFLOW_DIRECT_URL=http://127.0.0.1:8082`) rather than through the gateway. oa, finance and operation all implement it this way.

### 5.2 Approval Loop

```
Business service (oa/finance/operation)
  1. Create document (serial number from basedata) → 2. submit: call workflow to create an instance, store process_inst_id
  3. Approver approves/rejects in the workflow todo list (matched by inst_id)
  4. On terminal state write sys_outbox → outbox publishes to strata.workflow.process.completed.v1
  5. Business service consumes that topic (sys_idempotent deduplicates by event_id) and writes back business status
     Fallback: when Kafka is unavailable, poll the workflow instance state every 60s (OA/FINANCE/OPERATION_POLL_INTERVAL_SECONDS)
```

Event payload: `bizId`, `processInstanceId`, `result`, `endTime`.

### 5.3 Data Permissions

`pkg/datascope` builds `org_id IN (...)` or `created_by = ?` from the role's data_scope (ALL / ORG_AND_CHILD / ORG / SELF), applied at the repo layer; accessing a detail record beyond one's scope returns 403/40301.

### 5.4 Analytics Pipeline

```
Business DB (biz_finance/biz_operation) --etl job--> ClickHouse bi_detail --aggregate--> bi_agg
                                                    ↑
                                       etl_watermark / etl_run_log
bi service reads bi_agg / bi_detail → /query, /query/series, /query/compare, /query/detail, /overview, /dashboards/{id}/render
```

Metric and dashboard definitions live in MySQL `biz_bi`; all queries pass parameter allow-list validation (metric code, aggregation, granularity, source table, column names), and invalid input uniformly returns 400/40001.

### 5.5 AI Nodes and MCP Tool Flow

```
workflow definition with an AI node (ai_config) -> approval advances into the AI node
  1. workflow writes wf_ai_task(PENDING) + sys_outbox (strata.ai.workflow.request.v1, task_id only) in one transaction
  2. ai consumes -> fetches context via workflow internal endpoint -> calls intranet vLLM (OpenAI-compatible) for schema-constrained output
  3. ai calls back /internal/workflow/ai-tasks/{id}/result -> workflow CAS-writes result, wf_process_var and an AI_SUGGEST record
  4. routing follows edge conditions (e.g. ai_risk.level == "HIGH"); the 30s sweeper applies fail_open fallback on timeout

External agent / MCP client -> POST /api/v1/ai/mcp (Authorization: Bearer plat_pat_xxx)
  -> gateway validates the PAT prefix and forwards (only /api/v1/ai/mcp is allowed) -> ai verifies hash, expiry and scopes
  -> ai calls IAM /internal/iam/claims for fresh roles and data scope -> tools/list / tools/call
  -> R0 tools execute immediately via a 60s ai_actor JWT (audited in ai_tool_call and gateway sys_api_log)
  -> R1 tools create ai_pending_action(PENDING_CONFIRM); the user confirms in web #/strata/ai-actions before any business write
```

## 6. Shared Conventions

Response envelope: `{"code":0,"message":"ok","data":{...}}`; pagination uniformly uses `{list,total,page,page_size,total_page}`.

Error codes (`pkg/errcode`):

| code | HTTP | Meaning |
| --- | --- | --- |
| 0 | 200 | Success |
| 40001 | 400 | Invalid parameters |
| 40101 | 401 | Not authenticated / session expired |
| 40102 | 401 | Token expired |
| 40301 | 403 | No permission |
| 40401 | 404 | Resource not found |
| 40901 | 409 | Conflict (duplicate, state not allowed) |
| 41201 | 412 | Precondition not met (e.g. duplicate posting, duplicate voucher generation, job disabled) |
| 41001 | 410 | Resource expired (e.g. pending action expired) |
| 42901 | 429 | Rate limited |
| 50001 | 500 | Internal error |

All amounts are `decimal` strings (e.g. `"1560.00"`); posting is allowed only when debits and credits balance.
