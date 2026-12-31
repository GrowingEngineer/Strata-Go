---
AIGC:
    Label: "1"
    ContentProducer: 001191440300708461136T1XGW3
    ProduceID: b252860a2e9c9bac5fe38f8b13b2301d_6e3534faf85711f191f5525400f8a581
    ReservedCode1: Ub1FQ3pQVnpXzcVzG7Ra4qtJAEP1MWEXDNhQuIaBfNFoHmAtHqxL4BbNsATF2c+5ACgwNt1yH89mSuxaHEGv4lAfu+Am7C+9Vny2Q+aioEZa5SqxZVDT+PyXPaFwqEHmcwN7WV425X+0d+IwSOYTO8komwyFQBxp1RcpyA3Glt61teIxmaC5FSfPTxU=
    ContentPropagator: 001191440300708461136T1XGW3
    PropagateID: b252860a2e9c9bac5fe38f8b13b2301d_6e3534faf85711f191f5525400f8a581
    ReservedCode2: Ub1FQ3pQVnpXzcVzG7Ra4qtJAEP1MWEXDNhQuIaBfNFoHmAtHqxL4BbNsATF2c+5ACgwNt1yH89mSuxaHEGv4lAfu+Am7C+9Vny2Q+aioEZa5SqxZVDT+PyXPaFwqEHmcwN7WV425X+0d+IwSOYTO8komwyFQBxp1RcpyA3Glt61teIxmaC5FSfPTxU=
---

> **English** | [中文](./development_phase_plan.zh.md)

# Enterprise Integrated Management Platform — Development Phase Plan

> Version v1.0 | 2026-12-15 | Detailed companion to chapter 12 of the System Architecture Design
> Current baseline: MySQL (7 databases, 45 tables, initialized), Redis, etcd, Kafka, ClickHouse, MinIO, Prometheus/Grafana/Loki/Tempo are available locally in Docker; **zero lines of application code**.

## 0. Phase Division Principles

1. **Horizontal first, then vertical**: build everything shared by all services (configuration, logging, IDs, money, messaging, authentication, tracing) as `pkg` first, then fill each business domain. Avoid every service re-inventing the wheel.
2. **Every phase must have a runnable acceptance action**: completion means "a real flow runs end to end", not "the code is written".
3. **Dependencies are strictly sequential**: P1 precedes every business service; P2 precedes OA and Finance; the order cannot be swapped.
4. **No undecided items**: Kafka topic, MinIO bucket and ClickHouse table names are finalized once before the phase that needs them starts, and never renamed midway.

## 1. Four Milestones

| Milestone | Sign of completion | Phases |
|---|---|---|
| **M1 Sign-in works** | Open the sign-in page in a browser → obtain a token → protected APIs pass → unauthorized access rejected → organization data filtered by permission | P0 + P1 |
| **M2 Approval works** | A leave request runs from submission through three approval levels (including reject/transfer), with todos and events correct end to end | P2 + P3 |
| **M3 Bookkeeping works** | Expense approval → budget consumption → automatic GL voucher → locked after period close | P4 |
| **M4 Numbers visible** | Dashboard metrics match the business databases; contracts and vouchers reconcile with zero difference | P5 + P6 |

## 2. Phase Tasks and Acceptance

### P0 Engineering Skeleton (2 weeks)

**Goal**: all 11 services start as containers and pass health checks, with empty business logic.

| Deliverable | Content |
|---|---|
| Repository layout | `go.work`, `api/ app/ pkg/ schema/ deploy/ docs/`, per chapter 13 of the design document |
| `pkg/config` | Environment variables + etcd configuration reading, unified struct loading and validation |
| `pkg/dbx` | ent initialization, sqlx read-only channel, transaction wrapper, pagination |
| `pkg/idgen` | Snowflake IDs (`BIGINT UNSIGNED`, UUID primary keys forbidden) |
| `pkg/decimals` | `shopspring/decimal` wrapper; float64 forbidden in and out |
| `pkg/errcode` | Unified error codes and HTTP/gRPC mapping |
| `pkg/mqx` | Kafka producer/consumer wrappers with an idempotent-consumption skeleton |
| `pkg/outbox` | `sys_outbox` transactional message table + dispatcher (working with `sys_idempotent`) |
| `pkg/authx` | JWT verification middleware skeleton, Casbin loader, data-permission push-down interface (implemented in P1) |
| `pkg/otelx` | Trace/metrics wiring to Tempo + Prometheus |
| `api/` | buf-managed protobuf skeleton with one `v1` package each for `iam/workflow/oa/finance/operation/bi` |
| Service shells | 11 `app/*/main.go`: load config, connect middleware, `/healthz` `/readyz`, etcd registration, graceful shutdown |
| Docker | One Dockerfile per service (multi-stage build, distroless/scratch runtime), wired into compose |

**Acceptance**: after `docker compose up -d`, all 11 application containers + 10 middleware containers are Up, every `/readyz` returns 200, Prometheus scrapes metrics, and Tempo shows the service startup traces.

---

### P1 Authentication, Organization and Permissions (3.5 weeks)

**Goal**: a closed unified sign-in loop, with permissions coming from a single source.

| Deliverable | Content |
|---|---|
| iam data model | `iam_tenant`, `iam_org`, `iam_org_closure`, `iam_user`, `iam_user_org`, `iam_role`, `iam_user_role`, `iam_permission`, `iam_role_permission`, `iam_data_scope`, `iam_sso_client` (CRUD for 11 tables) |
| Organization tree | Closure-table maintenance (create/move/disable cascade), materialized `org_path`, tree queries |
| Authentication | OIDC authorization code + PKCE, JWT issue/refresh/revoke, Redis session and deny-list, single sign-out |
| Permissions | Casbin model (RBAC + data permissions), menu/API permissions, `org_path` prefix-matching push-down |
| gateway | Routing table, JWT verification, rate limiting and circuit breaking, audit log to `platform_common.sys_audit_log` |
| basedata | `sys_dict`, `sys_dict_item`, `sys_serial` (unified serial-number generation, daily rollover, segment numbers) |
| Front-end integration | Static prototypes `login.html` / `oa-workbench.html` wired to real APIs (optional) |

**Acceptance**: sign in and obtain a token → protected API returns 200 → a role without permission gets 403 → users from different organizations see only their own organization's data → the token is invalid immediately after sign-out.

---

### P2 Process Engine (4 weeks)

**Goal**: the in-house approval engine runs its full state machine — the main technical challenge of the platform.

| Deliverable | Content |
|---|---|
| Data model | `wf_form_def`, `wf_process_def`, `wf_process_node`, `wf_process_edge`, `wf_process_inst`, `wf_process_var`, `wf_process_task`, `wf_process_record`, `wf_process_cc` (9 tables) |
| Definitions and versions | Process definition CRUD, DAG validation (cycles/orphan nodes/mandatory approvers), version publishing and version isolation for in-flight instances |
| Form engine | Form definition JSON Schema, field validation, mapping to process variables |
| Runtime | Instance state machine (draft/in approval/approved/rejected/cancelled/terminated), node advancement, parallel/countersign, add-sign/transfer/return |
| Approver resolution | Organization leader, specified role, submitter's superiors (N levels), form-field designated person, cross-organization approval |
| Conditional branches | `expr-lang/expr` evaluation, whitelisted functions, timeout circuit breaking |
| Todos | Todo/done/CC queries, todo counts |
| Events | Result events such as `ProcessCompleted` flow outbox → Kafka, with `bizId + processInstanceId + result` as idempotency key |

**Acceptance**: configure a form with 3 approval levels → submit → approve level by level → the event is correctly consumed downstream; reject + resubmit, add-sign, transfer and withdraw each behave correctly; expression branches take the right path for given variables.

---

### P3 OA Business Integration (3 weeks)

| Deliverable | Content |
|---|---|
| Data model | `oa_leave`, `oa_document` |
| Leave | Submit/draft/withdraw, integration with workflow, approval results written back to document status |
| Official documents | Basic issuance/receipt flow |
| Unified todo | Aggregates workflow todos + OA's own todos behind one entry point |
| notify | In-app messages and todo push (consuming process events), `sys_file` attachment integration |

**Acceptance**: M2 achieved — the leave request runs end to end, todos appear on the OA workbench, and result events drive document status changes.

---

### P4 In-House Finance End to End (5 weeks)

| Deliverable | Content |
|---|---|
| Data model | `fin_account`, `fin_period`, `fin_budget`, `fin_budget_exec`, `fin_invoice`, `fin_expense`, `fin_expense_item`, `fin_payment`, `fin_voucher`, `fin_voucher_entry` (10 tables) |
| Expenses | Documents and line items, invoice linking with verification placeholder, approval integration |
| Budgets | Budget preparation, consume/release/execution progress, over-budget blocking |
| Payments | Payment requests, payment execution, reconciliation with expenses |
| General ledger | Chart of accounts, debit/credit balance validation, automatic voucher generation (by business event rules) |
| Periods | Period open/close, no posting after period close, permission control for reopening |

**Acceptance**: M3 achieved — expense approval → budget consumption → automatically generated balanced voucher → vouchers of that period are immutable after close.

---

### P5 Operations Domain (3 weeks)

| Deliverable | Content |
|---|---|
| Data model | `op_contract`, `op_project`, `op_target`, `op_biz_data` |
| Business | Contracts (with receipt schedules), projects, operation targets, business-volume entry |
| Integration | Bidirectional events with finance: contract receipts → vouchers; vouchers written back to contract execution |
| Reconciliation | Contract amount vs voucher amount difference check and alerting |

**Acceptance**: after a contract receipt generates a voucher, contract execution matches the general ledger with zero reconciliation difference.

---

### P6 Metric Center and etl/Big Screen (3 weeks)

| Deliverable | Content |
|---|---|
| Data model | `bi_metric_def`, `bi_dashboard`; ClickHouse detail/aggregate tables (names finalized in this phase) |
| etl | CDC (binlog) + business event consumption → cleansing → pre-aggregation into ClickHouse, with watermarks and rerun mechanics |
| bi | Metric definitions, dashboard aggregation APIs, big-screen data APIs (read-only, never write back) |
| Big screen | Static prototype `bigscreen.html` wired to real data |

**Acceptance**: M4 achieved — key big-screen metrics match manual counts from business databases and definitions are traceable.

---

### P7 Integration, Load Testing and Launch (2 weeks)

| Deliverable | Content |
|---|---|
| Load testing | Test core flows at 500-user scale with peaks of 80–200 QPS; produce a bottleneck list |
| Stability | Slow-query governance (`long_query_time=1`), connection-pool tuning, cache hit ratio |
| Observability | Grafana dashboards (business + middleware), Loki logs, alert rules |
| Operations | Backup/restore drills (MySQL/MinIO), canary and rollback scripts, on-call handbook |

**Acceptance**: load targets met, backups restorable, canary rollback works.

## 3. Dependencies and Parallelism

```
P0 ──▶ P1 ──▶ P2 ──▶ P3 ──▶ P4 ──▶ P5 ──▶ P6 ──▶ P7
               │                │
               └── base(data) ──┴── file/notify can run in parallel earlier (depend on P0+P1)
```

- One person: about 25.5 weeks in total. Two people in parallel (one on iam/gateway/finance, one on workflow/OA) can compress it to 15–17 weeks.
- `file`, `notify` and `basedata` can be developed in parallel with P2 once P1 is done, without blocking the main path.

## 4. Three Items to Finalize Before Starting

| # | Open item | Impact | Recommendation |
|---|---|---|---|
| 1 | **Inconsistent database-split convention** | Chapter 3 of the design document lists `notify=platform_notify`, `file=platform_file`, `basedata=platform_base` as three separate databases, but `mysql_schema.sql` only created `platform_common` (holding `sys_dict/sys_serial/sys_file/sys_audit_log/sys_outbox/sys_idempotent`). This contradicts the "one database per service, no cross-database access" red line | Choose one: ① split into three databases and change the DDL (recommended, consistent with the red line); ② declare `platform_common` a shared base database and document `basedata/file/notify` as a shared exception |
| 2 | **Kafka topic naming convention** | Event contracts, idempotent consumption and etl subscriptions all depend on it | Recommended: `platform prefix.domain.event-type.version`, e.g. `platform.workflow.process.completed.v1`; finalize before P2 starts |
| 3 | **MinIO bucket and ClickHouse table names** | file service, etl/bi depend on them | Recommended: buckets split by domain: `platform-file`, `platform-archive`; ClickHouse uses `bi_detail` / `bi_agg` |

Once these three are settled P0 can start immediately; if not, the skeleton can still be written, but item 1 must be fixed before P1.

## 5. Correspondence with Chapter 12 of the Design Document

Phases P0–P7 map one-to-one to chapters of the design document, with the difference that each phase's **deliverables are detailed down to concrete tables, APIs and `pkg` modules**, and the acceptance criterion changes from "period completed" to **"a runnable flow passes acceptance"**. For future adjustments to phase content, this document takes precedence and chapter 12 of the design document must be updated accordingly.

---
*Content generated by AI, for reference only.*
