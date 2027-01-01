> **English** | [中文](./README.zh.md)

# platform · Enterprise Integrated Management Platform

A Go back-end integrated management platform for an enterprise of roughly 500 people (peak load around 2,000 documents/day): unified sign-in, unified approval, closed-loop OA / finance / operation business flows, and a read-only operation command center, built around a single-tenant multi-organization model and deployed with Docker Compose.

> This document covers the back end and summarizes the current state of the repository's back end. For design and conventions, the formal documents under `docs/` are authoritative:
> [System Architecture Design](./docs/system_architecture_design.md) · [Development Phase Plan](./docs/development_phase_plan.md) · [Naming and Conventions](./docs/naming_and_conventions.md)
> The front-end project and its own documentation live in `web/README.md`.

## 1. Positioning and Confirmed Decisions

| Decision | Conclusion |
|---|---|
| Language | Go (`go.mod` requires Go 1.26.5, single module `platform`) |
| Primary database | MySQL 8.0, one independent database per service, 9 databases / 66 tables in total (`schema/mysql_schema.sql` 63 tables + `schema/03_notify.sql` 3 incremental tables) |
| Organization model | Single tenant, multiple organizations within the group (organization tree closure table + data-permission isolation) |
| Deployment | Docker Compose (data persisted on a dedicated host data disk) |
| Clients | PC only, no mobile reserved; notifications limited to in-app messages + e-mail |
| Finance | No external ERP integration; full in-house workflow including general ledger |
| Approval | One single process service center for the whole platform; OA / finance / operation all connect to it |

Core requirements: one sign-in to reach all subsystems; one and only one approval engine; operation data flows into finance while finance execution feeds back into operations; metric definitions have a single source of truth and dashboards are strictly read-only.

## 2. System Architecture

```
Access layer   Nginx/Caddy(TLS) → gateway(8080): JWT verification + Redis session, per-IP rate limiting, routing by /api/v1/<domain> prefix, access logs + API call logs
                                    │
Core domain    iam (unified auth / org / permissions)   workflow (the only approval engine)   basedata (dictionaries / serials / audit)
                                    │
Business       oa (documents / leave)   finance (expense / budget / voucher / GL)   operation (contracts / projects / operations)
                                    │
Capability     notify (in-app messages / e-mail)   file (MinIO attachments)   outbox (transactional message dispatcher)
                                    │
Data domain    Kafka + Debezium CDC → etl → ClickHouse (bi_detail / bi_agg) → bi (metric API, read-only)
```

Hard boundaries:

1. **One database per service; no cross-database queries or joins.** Cross-service data reaches read-only replicas via synchronous queries or Kafka events.
2. **The process center stores no business documents, and business services contain no approval-flow logic.** Starting a process only passes `proc_key`, `biz_type`, `business_key`, `biz_title`, `form_data`, `vars` (`StartInstInput`); approval results are written back to business state as events.
3. **iam is the single source of permissions.** Business services do not maintain their own permission tables; `pkg/authx` + `pkg/datascope` push data-scope expressions down into SQL conditions (`SELF` / `DEPT` / `DEPT_AND_SUB` / `ALL` / `CUSTOM`).
4. **Cross-service writes are eventually consistent:** local transaction + `sys_outbox` + asynchronous Kafka delivery + `sys_idempotent` consumer idempotency. No two-phase commit; operations and finance reconcile at 02:00 daily as a safety net.
5. **The data domain is read-only.** Metric definitions live solely in `bi_metric_def`; dashboards never write back to business systems.

Naming conventions (see `docs/naming_and_conventions.md`):

| Object | Rule |
|---|---|
| MySQL | `platform_iam`, `platform_wf`, `platform_base`, `platform_file`, `platform_notify`, `biz_oa`, `biz_finance`, `biz_operation`, `biz_bi`; every database has its own `sys_outbox` and `sys_idempotent` |
| Kafka Topic | `platform.<domain>.<event>.v1`, where `<domain>` matches the directory name under `app/`. Built in code by `pkg/mqx.TopicFor` from `KAFKA_TOPIC_PREFIX` (default `platform`); currently `platform.workflow.process.completed.v1` and `platform.workflow.task.created.v1` |
| MinIO Bucket | `platform-file` (attachments), `platform-archive` (archive and exports) |
| ClickHouse | Database `bi`; tables `bi_detail` (detail) and `bi_agg` (aggregates) |

Engineering conventions: all amounts use `DECIMAL(18,2)` + Go `shopspring/decimal` (float64 forbidden); primary keys are snowflake IDs stored as `BIGINT UNSIGNED`; business data is logically deleted, and vouchers are only reversed (red-ink), never deleted. Timestamps are currently written with `time.Now()` in each service's container local timezone (compose sets `TZ=Asia/Shanghai`, MySQL `--default-time-zone=+08:00`) into `datetime(3)` and emitted as RFC3339; the architecture document's "UTC storage, Asia/Shanghai at presentation" rule is not yet uniformly implemented.

## 3. Frameworks and Technology Stack (per service)

What is actually implemented is mainly the **Go standard library + environment-variable configuration**; the go-zero / ent / Casbin frameworks envisioned in the architecture document are not used.

| Layer | Actual choice | Location |
|---|---|---|
| HTTP framework | Go standard library `net/http` (`ServeMux` method routing); gateway uses `httputil.ReverseProxy` | `app/*/internal/*/httpapi`, `app/gateway` |
| Data access | `database/sql` + `github.com/go-sql-driver/mysql` (hand-written SQL, no ORM) | `pkg/dbx`, each service's `repo/` |
| Authentication | `golang-jwt/jwt/v5` (HS256 symmetric secret `JWT_SECRET`) + `golang.org/x/crypto/bcrypt` + Redis session | `pkg/authx`, `pkg/session`, `app/iam` |
| Data permissions | In-house scope parsing and SQL condition push-down (`SELF`/`DEPT`/`DEPT_AND_SUB`/`ALL`/`CUSTOM`) | `pkg/datascope` |
| Messaging | `segmentio/kafka-go` + a local-transaction outbox dispatcher | `pkg/mqx`, `pkg/outbox`, `app/outbox` |
| Expression engine | `expr-lang/expr` (process conditional branches) | `app/workflow/internal/workflow/service/expr.go` |
| Money and IDs | `shopspring/decimal`; snowflake IDs | `pkg/decimals`, `pkg/idgen` |
| Object storage | `minio-go/v7` | `app/file` |
| Observability | OpenTelemetry SDK + Prometheus `/metrics` endpoint | `pkg/otelx`, each service's `cmd/main.go` |
| Service contracts | Protobuf + `buf` (defined, not yet wired into the runtime) | `api/`, `gen/go/` |
| Deployment and monitoring | Docker Compose; Prometheus / Grafana / Loki / Tempo | `deploy/` |

**Service × framework/dependency matrix** (based on actual imports):

| Service | HTTP framework | Main shared libraries and third-party dependencies | External components |
|---|---|---|---|
| `gateway` | `net/http` + `ReverseProxy` | `authx`, `config`, `dbx`, `errcode`, `otelx`, `session` | Redis, MySQL (`platform_base`), `JWT_SECRET` (HS256; `deploy/certs` is not used by code) |
| `iam` | `net/http` | `authx`, `config`, `dbx`, `errcode`, `idgen`, `otelx`, `session`, `bcrypt` | MySQL, Redis |
| `workflow` | `net/http` | `authx`, `config`, `datascope`, `dbx`, `errcode`, `idgen`, `otelx`, `expr` | MySQL |
| `oa` | `net/http` | `authx`, `config`, `datascope`, `dbx`, `errcode`, `idgen`, `mqx`, `otelx`, `remote` | MySQL, Kafka, synchronous HTTP calls to workflow/gateway |
| `finance` | `net/http` | `authx`, `config`, `datascope`, `dbx`, `decimals`, `errcode`, `idgen`, `mqx`, `otelx`, `remote` | MySQL, Kafka |
| `basedata` | `net/http` | `authx`, `config`, `dbx`, `errcode`, `idgen`, `otelx` | MySQL |
| `file` | `net/http` | `authx`, `config`, `dbx`, `errcode`, `idgen`, `otelx`, `minio-go/v7` | MySQL, MinIO |
| `notify` | `net/http` | `authx`, `config`, `dbx`, `errcode`, `idgen`, `mqx`, `otelx` | MySQL, Kafka, SMTP (pending integration) |
| `outbox` | none (background dispatcher) | `kafka-go`, `go-sql-driver/mysql` | MySQL, Kafka |
| `operation` | `net/http` | `authx`, `config`, `datascope`, `dbx`, `decimals`, `errcode`, `idgen`, `mqx`, `otelx`, `remote` | MySQL, Kafka, synchronous calls to workflow/finance |
| `bi` | `net/http` | `authx`, `config`, `datascope`, `dbx`, `decimals`, `errcode`, `idgen`, `otelx`, `clickhouse-go/v2` | MySQL, ClickHouse |
| `etl` | `net/http` | `authx`, `config`, `dbx`, `errcode`, `idgen`, `otelx`, `clickhouse-go/v2` | MySQL, ClickHouse |

**Gap versus the architecture document**: chapter 10 of `docs/system_architecture_design.md` plans go-zero, ent, Casbin, franz-go and asynq, none of which is in place (the actual stack is the lightweight Go standard library); etcd-based configuration and service registration in `pkg/config` is likewise unimplemented — the etcd container runs but no service calls it.

## 4. Service Inventory and Current Implementation Status

The table below reflects the actual repository code (not the planning documents). Ports are the defaults when each service runs standalone; override with `<SVC>_HTTP_PORT` or `HTTP_PORT`.

| Service | Database | Default port | Status | Implemented |
|---|---|---|---|---|
| `gateway` | `platform_base` (API call logs) | 8080 | Implemented | Prefix reverse proxy, JWT + Redis session validation, per-IP token-bucket rate limiting, structured access logs, API call log capture into `sys_api_log` (sanitized parameters/response, batched async writes), `GET /gateway/routes` |
| `iam` | `platform_iam` | 8081 | Implemented | Sign-in/sign-out/`me`, organization closure-tree maintenance, user/role/permission/data-scope management |
| `workflow` | `platform_wf` | 8082 | Implemented | Process definitions and forms, publish/offline, instance state machine, todo/done/CC, approve/reject/add-sign/transfer/resubmit, `expr` conditions, outbox events |
| `oa` | `biz_oa` | 8083 | Implemented | Official documents and leave requests CRUD/submit/withdraw/archive, approval-result event consumption with idempotent write-back |
| `finance` | `biz_finance` | 8084 | Implemented | Account tree, accounting period open/close, voucher entry/posting/reversal, expenses, payments, invoices, budget consume and release, trial balance, event consumption |
| `basedata` | `platform_base` | 8090 | Implemented | Data dictionaries and items, unified serial-number generation (including batches and concurrency control), audit log, API call log query and statistics (by function / by user) |
| `file` | `platform_file` | 8085 | Implemented | Attachment upload/presign/download/delete/complete, two MinIO buckets |
| `notify` | `platform_notify` | 8086 | Implemented | Message templates, in-app message send/query/read, process-event consumption (SMTP settings left empty, pending integration) |
| `outbox` | — | — | Implemented | Standalone transactional message dispatcher (works with `pkg/outbox`: scans each database for pending events, retries) |
| `operation` | `biz_operation` | 8085 | Implemented | Contract management and receipts, projects and costs, operation targets and achievement rate, business-volume ledger and aggregates, operation overview (`/overview`) and status summary (`/summary`), bidirectional events with finance |
| `bi` | `biz_bi` | 8086 | Implemented | Metric definitions, dashboard definitions and rendering, metric query/trends/compare/detail, home overview (ClickHouse + MySQL) |
| `etl` | none (ClickHouse) | 8087 | Implemented | Sync job definitions, execution and run logs, watermark management, summary queries; writes ClickHouse `bi_detail` / `bi_agg` |

> Note: `bi` and `notify` share the default port 8086, and `file` and `operation` share 8085. Inside Docker Compose each service runs in its own container so there is no conflict; when starting several services locally with `make run`, set `<SVC>_HTTP_PORT` explicitly to avoid clashes.

## 5. Directory Structure

```
platform/
├── Makefile                 # build / test / fmt / vet / tidy / run SVC=xxx / gen-proto / list / clean
├── go.mod / go.work         # Go 1.26.5 single-module workspace
├── api/                     # protobuf contracts managed by buf (iam/workflow/oa/finance/operation/bi v1)
├── gen/go/                  # generated pb code
├── app/<service>/           # 12 services: cmd entry + internal (httpapi/service/repo/model)
├── pkg/                     # shared libraries: authx, datascope, config, dbx, decimals, errcode,
│                            #         idgen, mqx, otelx, outbox, remote, session
├── schema/                  # mysql_schema.sql (single DDL source for 9 databases / 63 tables), increments, seed_dev.sql
├── deploy/                  # docker-compose.yml, .env, mysql/init, clickhouse, monitoring, certs
├── docs/                    # architecture design, phase plan, naming conventions, prototype
├── backup/                  # business-data snapshots (see backup/README.md)
├── web/                     # front-end project (see web/README.md)
└── platform-data/           # local Docker middleware data directory (runtime data, do not commit)
```

## 6. Installation and Startup

**Requirements**: Go 1.26.5, Docker and Docker Compose; `buf` if regenerating protobufs.

1. Configure environment variables: edit `deploy/.env`. The following are mandatory — missing values make compose or the services fail immediately (there are no built-in default secrets in code):
   `JWT_SECRET`, `MYSQL_ROOT_PASSWORD`, `MYSQL_PASSWORD`, `REDIS_PASSWORD`, `MINIO_PASSWORD`;
   `DATA_ROOT` points to a dedicated host data disk (locally defaults to `platform-data/` in the repository). All development passwords must be replaced in production.
2. Start middleware and application services:

   ```bash
   cd deploy
   docker compose --env-file .env up -d --build
   ```

   On first start MySQL runs the scripts under `deploy/mysql/init/` in order: `01_schema.sql` (same SHA1 as `schema/mysql_schema.sql`, creates 9 databases / 63 tables), `02_grants.sql` (grants the `platform` account access to the remaining 8 databases, avoiding ERROR 1142), `03_notify.sql` (same SHA1 as `schema/03_notify.sql`, adds the 3 business tables of `platform_notify`, 66 tables in total).
3. Optionally start observability components (Prometheus / Grafana / Loki / Tempo):

   ```bash
   docker compose --env-file .env --profile monitoring up -d
   ```
4. Import development seed data (super-admin account plus organization/permission initialization; idempotent, safe to rerun):

   ```bash
   mysql -h 127.0.0.1 -P 3306 -u root -p < schema/seed_dev.sql
   ```

   Development sign-in account: `admin` / `Admin@2026` (local development only, see `schema/seed_dev.sql`).
5. Common development commands:

   ```bash
   make build              # build all modules
   make test               # run all tests
   make vet && make fmt    # static checks and formatting
   make run SVC=iam        # start a single service locally
   make gen-proto          # generate protobuf into gen/go with buf
   make list               # list the 11 services managed by the Makefile (excluding outbox)
   ```

6. Health checks: `GET http://localhost:8080/healthz`; effective gateway routes: `GET http://localhost:8080/gateway/routes`; every business service exposes `GET /healthz`, and most expose `/metrics`.

### Known deviations from the documented conventions

1. **JWT signing algorithm and certificate directory**: `pkg/authx` uses an HS256 symmetric secret (`JWT_SECRET`) verified locally in the gateway and each service, not the RS256 public-key verification planned in the architecture document; `deploy/certs` is an empty directory that compose mounts but no code reads (noted in architecture document §5 and §10).
2. **Timestamp storage**: each service writes `datetime(3)` in its container local timezone (`Asia/Shanghai`); the architecture document's "UTC storage, convert at presentation" rule is not yet uniformly implemented.

> Database DSN variables are unified: while keeping `MYSQL_DSN`/`DB_NAME`, `deploy/docker-compose.yml` explicitly injects `DB_DSN` for every database-backed service, including the gateway (which writes API call logs to `platform_base`), matching `pkg/config` and each service's code. When changing a Topic or database name, update every item in chapter 4 of `docs/naming_and_conventions.md`.

## 7. Usage (typical flows)

All business requests go through the gateway `http://localhost:8080` with paths `/api/v1/<domain>/...`. Except for sign-in and health checks, requests must carry `Authorization: Bearer <access_token>`.

1. **Unified sign-in**: `POST /api/v1/iam/auth/login` with body `{"tenant_code":"platform","username":"admin","password":"..."}`; then `GET /api/v1/iam/me` for identity and permissions, and `POST /api/v1/iam/auth/logout` to sign out and invalidate the session.
2. **Organizations and permissions**: `GET /api/v1/iam/orgs/tree` returns the organization closure tree; administrators configure roles, permission points and data scopes via `/api/v1/iam/users` and `/api/v1/iam/roles`.
3. **Starting an approval**: after defining and publishing processes and forms in `workflow`, OA leave goes `POST /api/v1/oa/leaves` → `POST /api/v1/oa/leaves/{id}/submit`; approvers fetch tasks via `GET /api/v1/workflow/tasks/todo` and call `POST /api/v1/workflow/tasks/{id}/approve` or `/reject`. The completion event flows outbox → Kafka back to the OA document status and triggers an in-app notification.
4. **Finance closed loop**: `POST /api/v1/finance/expenses` creates an expense claim and submits it for approval → budget consumed → `POST /api/v1/finance/expenses/{id}/voucher` generates a balanced voucher → `POST /api/v1/finance/vouchers/{id}/post` posts it → `POST /api/v1/finance/periods/{year}/{month}/close` closes and locks the period; `GET /api/v1/finance/reports/trial-balance` returns the trial balance.
5. **Shared capabilities**: dictionaries and serials via `/api/v1/basedata/dicts` and `/api/v1/basedata/serials/{biz_type}/next`; attachments via `/api/v1/file/files`; in-app messages via `/api/v1/notify/messages`.
6. **Front end**: `web/` is the Vue 3 + Vite + TypeScript + Element Plus implementation, documented in `web/README.md`; `docs/prototype/index.html` is the static prototype overview for reviewing interactions and API plans.

## 8. Roadmap and Acceptance Milestones

See `docs/development_phase_plan.md`; the four milestones are:

- **M1 Sign-in works** (P0+P1): unified sign-in closed loop, unauthorized access rejected, organization data filtered by permission.
- **M2 Approval works** (P2+P3): multi-level leave approval, reject/transfer, todo and events correct end to end.
- **M3 Bookkeeping works** (P4): expense approval → budget consumption → automatic voucher → period close lock.
- **M4 Numbers visible** (P5+P6): dashboard metrics match business databases; zero discrepancy between contracts and vouchers.

The current code covers the main P0–P6 implementations (including the capability domains file/notify/basedata/outbox and the operation/data domains operation/bi/etl); remaining work centers on P7 integration testing, load testing and canary release.

## 9. Contributing

1. Fork this repository and create a `Feat_xxx` branch from `dev`.
2. Follow "one database per service", the naming conventions, and the shared-library rules under `pkg/`; when changing database names, Topics, Buckets or ClickHouse tables, update every item in chapter 4 of `docs/naming_and_conventions.md`.
3. Before submitting, run `make fmt && make vet && make test`.
4. Commit and open a Pull Request.
