---
AIGC:
    Label: "1"
    ContentProducer: 001191440300708461136T1XGW3
    ProduceID: b252860a2e9c9bac5fe38f8b13b2301d_49989c4400d811f2b7a2525400f8a581
    ReservedCode1: nXJBShEgj+gwW2EJpNdI1u9JFz9KWy6dmPXCkh6AujpBJpgTQWJ9t5+Z9fPIBpHuI9iR6s6YjkzU+BpHZgznQCohzGnmZlesQ9UIZ3M0LqLlyumzfS6XCt7rQtG3mwI6t1/3BPaFsev9BZ4o2VMHz2+/xPO+IucwSEqICa+M0mdGcOg1APAM/MLoFeI=
    ContentPropagator: 001191440300708461136T1XGW3
    PropagateID: b252860a2e9c9bac5fe38f8b13b2301d_49989c4400d811f2b7a2525400f8a581
    ReservedCode2: nXJBShEgj+gwW2EJpNdI1u9JFz9KWy6dmPXCkh6AujpBJpgTQWJ9t5+Z9fPIBpHuI9iR6s6YjkzU+BpHZgznQCohzGnmZlesQ9UIZ3M0LqLlyumzfS6XCt7rQtG3mwI6t1/3BPaFsev9BZ4o2VMHz2+/xPO+IucwSEqICa+M0mdGcOg1APAM/MLoFeI=
---

> **English** | [中文](./system_architecture_design.zh.md)

# Enterprise Integrated Management Strata — System Architecture Design

Version: v1.2
Date: 2026-12-26 (v1.1: 2026-12-15)
Scope: five business domains — OA, Process Center, Finance, Operations, Data Big Screen
Stack: full Go stack, MySQL 8.0, Docker Compose orchestration

> **v1.2 revision notes**: chapter 10 (technology stack) was rewritten based on the measured `go.mod` / `web/package.json`, distinguishing three states — "actually implemented / generated but not used / planned but not delivered" — so the document no longer diverges from the code. Chapter 11 adds the actual data-volume path and the effective Kafka dual-listener setup.

---

## 1. Design Goals and Confirmed Decisions

### 1.1 Confirmed Decisions

| ID | Decision | Conclusion |
|---|---|---|
| D1 | Language | Go (no Java) |
| D2 | Primary database | MySQL 8.0 |
| D3 | User scale | 500 users, peak about 2,000 documents/day |
| D4 | Organization model | **Multi-organization architecture** (single tenant, multiple organizations in the group, organization tree + data-permission isolation) |
| D5 | Deployment | Docker (Compose orchestration) |
| D6 | Mobile | **Not reserved**; PC only; notifications limited to in-app messages + e-mail |
| D7 | Finance integration | **No external ERP**; finance is built in-house end to end, including general ledger |

### 1.2 Core Design Requirements

1. One system, one sign-in: a user signs in once and reaches every subsystem.
2. Every business system is an independent service with its own database, independently deployable and scalable.
3. There is exactly one approval engine: OA approvals and finance approvals both go through the same process service center.
4. Operations data flows into finance and finance execution data feeds back into operations, forming a closed loop.
5. Data completed by finance flows into big-screen dashboards, with a single strata-wide definition of every metric.

---

## 2. Overall Architecture

```
┌──────────────────────────── Access Layer ────────────────────────────┐
│  Nginx/Caddy (TLS termination) → Gateway (verify / route / limit / audit) │
└──────────────────────────────────────────────────────────────────────┘
        │                     │                     │
┌───────▼─────────┐  ┌─────────▼─────────┐  ┌────────▼──────────┐
│  IAM Auth Center│  │ Workflow Center   │  │ Business Services │
│  SSO / Org Tree │  │ Engine / Forms /  │  │  OA               │
│  Roles / Perms  │  │ Todo / Records /  │  │  Finance          │
│  Data Scope     │  │ Monitoring        │  │  Operation        │
└─────────────────┘  └───────────────────┘  └────────┬──────────┘
        │                     │                     │
┌───────▼─────────────────────▼─────────────────────▼───────────┐
│ Capability domain: notify (messages) / file (attachments) /   │
│                    basedata (dictionaries · serial numbers)   │
│                    outbox (transactional message outbox)       │
├───────────────────────────────────────────────────────────────┤
│ Data domain: Metric Center (bi) ← etl (CDC + events) ← ClickHouse ← business DBs │
│              Big screen / dashboard APIs (read-only, never write back) │
└───────────────────────────────────────────────────────────────┘
```

Layering principles:
- The access layer makes no business decisions, only routing and security.
- The process center stores no business documents; business services hold no flow-transition logic.
- The data domain is read-only; metric definitions have a single source of truth in the metric center.

---

## 3. Service Inventory and Responsibility Boundaries

| Service | Responsibility | Explicitly not responsible for | Own database |
|---|---|---|---|
| `gateway` | Routing, JWT verification, rate limiting and circuit breaking, audit log, API call log capture, canary | Business logic | none (API call logs are written to `strata_base.sys_api_log`) |
| `iam` | SSO authentication, users, organization tree, positions, roles, menu permissions, data permissions, single sign-out | Business data | strata_iam |
| `workflow` | Process definitions, instances, tasks, forms, todos, CC, approval records, process monitoring | Business document data | strata_wf |
| `oa` | Official documents, leave, attendance, meetings, seal requests, notices | Approval-flow logic | biz_oa |
| `finance` | Expenses, payments, invoices, budgets, general ledger, vouchers, period close | Flow transitions | biz_finance |
| `operation` | Contracts, projects, operation targets, business volume, operations analysis | Bookkeeping | biz_operation |
| `bi` | Metric definitions, dashboard aggregation, big-screen data APIs | Read-only, never writes back | biz_bi |
| `etl` | CDC and event cleansing, metric pre-aggregation into ClickHouse | Online business | none (ClickHouse) |
| `notify` | In-app messages, e-mail, todo push (PC) | Todo state management | strata_notify |
| `file` | Attachment upload, preview, watermarking, MinIO storage | — | strata_file |
| `basedata` | Data dictionaries, unified serial numbers, system parameters, API call log query and statistics | — | strata_base |

Boundary red lines:
1. One independent database per service; no cross-database queries or joins.
2. Data needed across services is obtained through gRPC synchronous queries or read-only replicas synchronized by Kafka events.
3. There is only one source of permissions: iam + Casbin; business services must not create their own permission tables.

### 3.1 Database List (10 databases)

The former shared `strata_common` database is gone; on the "one database per service" rule the schema is split into 10 databases, all with charset `utf8mb4` / `utf8mb4_0900_ai_ci`. The single DDL source is `schema/mysql_schema.sql`; `deploy/mysql/init/01_schema.sql` is its synchronized copy.

| No. | Database | Owning service | Tables | Main tables |
|---|---|---|---|---|
| 1 | `strata_iam` | iam | 13 | `iam_tenant`, `iam_org`, `iam_org_closure`, `iam_user`, `iam_user_org`, `iam_role`, `iam_user_role`, `iam_permission`, `iam_role_permission`, `iam_data_scope`, `iam_sso_client` + 2 transactional tables |
| 2 | `strata_wf` | workflow | 12 | `wf_form_def`, `wf_process_def`, `wf_process_node`, `wf_process_edge`, `wf_process_inst`, `wf_process_var`, `wf_process_task`, `wf_process_record`, `wf_process_cc`, `wf_ai_task` + 2 transactional tables |
| 3 | `biz_oa` | oa | 4 | `oa_leave`, `oa_document` + 2 transactional tables |
| 4 | `biz_finance` | finance | 12 | `fin_account`, `fin_period`, `fin_budget`, `fin_budget_exec`, `fin_invoice`, `fin_expense`, `fin_expense_item`, `fin_payment`, `fin_voucher`, `fin_voucher_entry` + 2 transactional tables |
| 5 | `biz_operation` | operation | 6 | `op_contract`, `op_project`, `op_target`, `op_biz_data` + 2 transactional tables |
| 6 | `biz_bi` | bi | 5 | `bi_metric_def`, `bi_dashboard`, `etl_job` + 2 transactional tables |
| 7 | `strata_base` | basedata | 7 | `sys_dict`, `sys_dict_item`, `sys_serial`, `sys_audit_log`, `sys_api_log` + 2 transactional tables |
| 8 | `strata_file` | file | 3 | `sys_file` + 2 transactional tables |
| 9 | `strata_notify` | notify | 2 (+3) | `sys_outbox`, `sys_idempotent`; `notify_template`/`notify_message`/`notify_send_log` live in `schema/03_notify.sql` |

Total: 10 databases, 70 tables (73 including the 3 added by `03_notify.sql`).

Ownership of `sys_outbox` and `sys_idempotent` (the two shared tables that used to live in `strata_common`):

- These two tables carry **local transactional messages** (business write and message insert commit in one local transaction) and **consumer idempotency** (deduplication by message key); they must sit in the same transaction scope of the same MySQL instance as the business data they protect — across databases it would degrade into a distributed transaction.
- Hence "one copy per database": each of the 10 databases has its own `sys_outbox` and `sys_idempotent`, 20 tables in total, with identical names (no database prefix) and identical structure, read and written by each service's `pkg/outbox` through its own connection.
- Each outbox dispatcher scans only its own database's pending records, retries failed deliveries with exponential backoff and then dead-letters them; the idempotency table deduplicates by business keys such as `bizId + processInstanceId + result`, each database independently.

### 3.2 Naming Conventions (Kafka / MinIO / ClickHouse)

| Item | Naming rule | Values and examples |
|---|---|---|
| Kafka topic | `strata.<domain>.<event>.v1`, domain identical to the `app/` directory | Domains: `iam` / `workflow` / `oa` / `finance` / `operation` / `bi` / `etl` / `notify` / `file` / `basedata`; example `strata.workflow.process.completed.v1`; env `KAFKA_TOPIC_PREFIX=strata` |
| MinIO buckets | Exactly two buckets, not split per service | `strata-file` (business attachments), `strata-archive` (archive and export) |
| ClickHouse | Database and table names fixed | Database `bi`; detail table `bi_detail`; aggregate table `bi_agg` |

For the full conventions, impact analysis and synchronization checklist see `docs/naming_and_conventions.md`.

---

## 4. Multi-Organization Model

### 4.1 Identifier Model

Every business table carries the organization-related columns:

| Column | Meaning |
|---|---|
| `tenant_id` | Tenant identifier (single tenant today, fixed to 1, kept for long-term evolution) |
| `org_id` | Owning organization (organization tree node ID) |
| `org_path` | Snapshot of the organization path, e.g. `/1/12/135/`, for historical tracing and subtree queries |
| `created_by` | Creator of the record |

Why `org_path` matters: after organization changes (merges, splits, transfers), historical documents can still be counted under the organization they belonged to at the time, unaffected by the current tree.

### 4.2 Organization Tree Structure

The **closure table** approach is used:

- `iam_org`: main organization table; `parent_id` forms the parent-child relation and `path` stores a redundant full path for display.
- `iam_org_closure`: ancestor-descendant relation table with one row `(ancestor_id, descendant_id, depth)` per pair.

Advantages:
- Subtree queries to any depth in a single SQL statement: `WHERE ancestor_id = ?`
- Ancestor chain: `WHERE descendant_id = ? ORDER BY depth`
- No depth limit and no recursive CTE needed (MySQL 8 supports one, but it performs worse than a closure table)

Maintenance: the closure table is updated in the same transaction as organization create/update/delete; a new node inserts combinations of "itself + all ancestors".

### 4.3 Organization Types

| Type | Description | Example |
|---|---|---|
| `GROUP` | Group headquarters | Group |
| `COMPANY` | Legal entity / branch company | East China Branch |
| `DEPT` | Department | Finance Department |
| `TEAM` | Crew / team | Accounting Team 1 |

Optional organization node settings: leader `leader_user_id`, whether documents can be initiated, whether it acts as an accounting entity, cost center code.

### 4.4 Relationship between People and Organizations

- A user can belong to several organizations (`iam_user_org`); one is the **primary organization** used for default data ownership.
- Roles are granted per organization (`iam_user_role` carries `org_id`): the same user may hold different roles in different organizations.
- Approver resolution is based on the **document's organization**, not the user's primary organization.

### 4.5 Data Permissions

Casbin produces permission expressions that the shared library `pkg/authx` turns into SQL conditions pushed down to business queries.

| Scope | Meaning | Implementation |
|---|---|---|
| `SELF` | Only what I created or handled | `created_by = #{uid}` |
| `DEPT` | My organization | `org_id = #{orgId}` |
| `DEPT_AND_SUB` | My organization and below | `org_path LIKE #{orgPath}%` or join closure |
| `ALL` | Whole tenant | No condition |
| `CUSTOM` | Specified set of organizations | `org_id IN (...)`, the set stored in `iam_data_scope` |

Configuration: default scope is set per role; user-level overrides are supported for special cases.

### 4.6 Cross-Organization Approval

Approver resolution rules (workflow calls iam):

| Rule | Description |
|---|---|
| `ORG_LEADER` | Leader of the document's organization |
| `UP_LEVEL(n)` | Leader of the n-th organization upward in the tree |
| `ROLE_IN_ORG` | Members of a role inside a given organization |
| `ROLE_IN_SCOPE` | All members of the role within the data-permission scope (countersign scenarios) |
| `INITIATOR_LEADER` | Leader of the initiator's primary organization |
| `USER` / `USER_LIST` | Designated people |

Cross-organization joint approval is implemented with `ROLE_IN_SCOPE` + a countersign node.

---

## 5. Unified Sign-In and Permissions

### 5.1 Authentication Flow

1. A user visits any subsystem front end → if not signed in, redirect to the iam unified sign-in page.
2. iam verifies the account and password (stored with bcrypt), runs **OIDC authorization code + PKCE**, and calls back the target system with a `code`.
3. The target system exchanges `code` + `client_secret` for `access_token` (JWT, 2 hours) and `refresh_token` (7 days).
4. JWT payload: `userId`, `tenantId`, `primaryOrgId`, `orgIds`, `roles`, `scope` (accessible systems), `jti`.
5. The gateway verifies locally and checks the Redis session (including `token_version` comparison) without calling iam on every request; the actual implementation is `pkg/authx` HS256 symmetric key (`JWT_SECRET`), and business services trust the identity headers passed by the gateway and reuse the same verifier at their entry. RS256 public-key verification (`deploy/certs`) is reserved for the future and not enabled in current code.

### 5.2 Cross-System Single Sign-On

When a signed-in user opens another subsystem:
- The front end sends the current `access_token` to iam to obtain a one-time `sso_ticket` (kept in Redis for 60 seconds, single use).
- The target system exchanges the ticket for a local session, giving a seamless jump.

### 5.3 Sign-Out and Session Control

- Explicit sign-out: iam writes the `jti` to a Redis deny-list and broadcasts a `UserLogout` event; each service clears its local session.
- Forced sign-out: administrators use the same path.
- Password change or role change: a version mechanism (`token_version`) invalidates old tokens automatically.

### 5.4 Permission Model

- **Functional permissions**: menus + buttons + APIs, three-level code `system:module:action`, stored in `iam_permission`.
- **Data permissions**: see 4.5.
- Enforcement: Casbin RBAC with domains (domain = system code), policies hot-reloaded.

---

## 6. Process Service Center Design

### 6.1 Positioning

The process center is the **single approval engine**; OA and finance connect to it as tenants. Core principle:

> The process engine stores no business data; business services contain no flow-transition logic.

Starting a process passes only `businessKey` (business document number) + `formData` (form snapshot) + the process definition key. The engine only ever holds references and never reads or writes business tables.

### 6.2 Node Types

| Type | Description |
|---|---|
| `START` | Start node |
| `APPROVAL` | Approval node, supporting or-sign / countersign / sequential approval |
| `CC` | Carbon-copy node (does not block the flow) |
| `CONDITION` | Conditional branch, evaluated with `expr` |
| `PARALLEL` / `PARALLEL_JOIN` | Parallel split and join |
| `SERVICE` | Automatic service node: fires an event for the business side to execute and continues after the result is written back |
| `TIMEOUT` | Timeout handling: remind / auto-approve / auto-reject |
| `END` | End node |

### 6.3 Approval Actions

Approve, reject (back to a specified node or to the initiator), add-sign (before/after), transfer, delegate, withdraw, terminate, urge, CC for information.

### 6.4 Approver Resolution

Described by `assignee_type` + `assignee_value(JSON)`, resolved to concrete user lists at runtime by calling iam. The resolved result and an organization snapshot are stored in `process_task`, so later organization changes do not affect in-flight tasks.

### 6.5 Conditional Expressions

Uniformly `expr-lang/expr`, with access to form fields and process variables:

```
amount > 10000 && deptType == "COMPANY"
```

The same expression engine is reused for process branch conditions, form validation rules and metric formulas, avoiding multiple expression systems.

### 6.6 Versioning

Publishing a process definition creates a new version (`proc_key + version` unique). In-flight instances lock the version active at start; editing the definition does not affect running documents.

### 6.7 State Machine

```
DRAFT → RUNNING → APPROVED
                → REJECTED
                → TERMINATED
                → WITHDRAWN
```

Business-side state machines are decoupled from process state: business documents simply consume the `ProcessCompleted` event and update their own status field.

### 6.8 Process Forms

`form_def` stores JSON Schema (field definitions, validation rules, visibility conditions); the front end renders it dynamically. Form data is stored as JSON in `process_var`, and a structured copy can be kept in business databases for querying and statistics.

---

## 7. Business Domain Design

### 7.1 OA

Modules: official documents (receipt/issuance/memo), leave and business trips, attendance, meeting management, seal requests, notices, todo workbench.

All approval is delegated to the process center; OA only does:
- Document CRUD and status display
- Start processes (passing businessKey)
- Consume approval result events and update status
- Aggregated todo display (subscribing to workflow todo events + the global todo center)

### 7.2 Finance (in-house end to end, including general ledger)

Module breakdown:

| Module | Content |
|---|---|
| Expense reimbursement | Claims, line items, invoice links, expense types, payables after approval |
| Payment management | Payment requests, payment execution, bank statement registration |
| Invoice management | Invoice registration, verification (optional tax-strata integration), invoice-document links |
| Budget management | Annual/monthly budgeting, budget consume and release, execution rate |
| General ledger | Chart of accounts, voucher generation, voucher review, period close, balance sheet |
| Reports | Account balance sheet, expense detail sheet, simplified cash-flow statement |

Key flows:
1. Expense claim submitted → process center approval
2. Approval passed → budget consumed (over-budget goes through a special-approval branch)
3. Voucher generated (accounts mapped by expense type)
4. Payment executed → voucher posted
5. Period closed → current month's vouchers locked

Accounting rules:
- The chart of accounts is a tree in `fin_account` (parent_id + level); only leaf accounts can be posted to.
- Vouchers must balance debits and credits: validated on generation; once saved they are immutable except for red-ink reversal.
- After a period (`fin_period`) closes, no voucher may be added or modified.
- All amounts are `DECIMAL(18,2)`, with `shopspring/decimal` on the Go side.

### 7.3 Operations

Modules: contract management, project management, operation targets and metrics, business volume ledger, operations analysis.

External interactions:
- Contract signed → sends a `ContractSigned` event to finance to create a receivable plan
- Project approved → sends a `ProjectApproved` event to finance to set up project cost collection
- Receives receipt, payment and actual-cost events from finance → updates contract execution rate and project cost

### 7.4 Big Screen and Metric Center

- **Metric center**: `bi_metric_def` defines metric code, name, domain, aggregation method, formula (expr), unit, definition notes and available dimensions. Every metric on the strata comes from here only.
- **Calculation pipeline**: business events + Debezium CDC → etl cleansing → ClickHouse detail/aggregate tables → bi API queries.
- **Freshness tiers**:
  - Todos and approval states: T+0 seconds (events pushed straight to Redis)
  - Amount metrics: T+0 minutes (incremental aggregation consuming Kafka)
  - Operations analysis: T+1 (aggregation jobs in the early morning)
- **The big screen is read-only**, with dashboard-level and row-level data permissions.
- **Caching**: aggregate results are cached in Redis for 30 seconds so dashboard polling does not overwhelm ClickHouse.

---

## 8. Interaction Matrix

| Caller → Callee | Mode | Content | Consistency guarantee |
|---|---|---|---|
| Front end → gateway → each service | HTTP/JSON | All business requests | JWT verification |
| Service ↔ service | gRPC | Synchronous queries (organizations, people, document summaries) | Context propagates timeout and traceId |
| OA / Finance → Workflow | gRPC | `Start` / `Withdraw` / `Urge` / `Query` | `businessKey` idempotency |
| Workflow → OA / Finance | **Kafka events + gRPC compensating queries** | Approval result events | outbox + consumer idempotency |
| Workflow → IAM | gRPC + local cache | Organization tree, people, roles, approver resolution | Organization change events refresh the cache |
| Each service → Notify | Kafka | Todo creation, urging, result notifications | Message deduplication |
| Each service → File / Basedata | gRPC | Attachments, serial numbers, dictionaries | Number segment cache |
| Operation → Finance | Kafka | Contract signed, project approved, cost incurred | Events + T+1 reconciliation |
| Finance → Operation | Kafka | Receipts, payments, budget execution, actual cost | Events + T+1 reconciliation |
| Finance / OA / Operation → ETL | Kafka + CDC | Fact data, document states | Idempotent writes |
| ETL → ClickHouse → BI | Batch + near real time | Metric aggregation | Idempotent upsert |
| BI → front-end big screen | HTTP | Read-only aggregate results | Redis cache |

Kafka topics uniformly use `strata.<domain>.<event>.v1`, with the domain identical to the `app/` directory name (iam / workflow / oa / finance / operation / bi / etl / notify / file / basedata), e.g. `strata.workflow.process.completed.v1`, `strata.finance.voucher.posted.v1`. New events pick the domain first and then the event name; cross-domain shared topics such as `strata_common` or `common.*` are forbidden.

### 8.1 Approval Result Event Contract

```json
{
  "eventId": "uuid-v4",
  "eventType": "ProcessCompleted",
  "tenantId": 1,
  "bizType": "OA_LEAVE | FIN_EXPENSE | OP_CONTRACT",
  "bizId": "document number",
  "processInstanceId": "pi_20261204_0001",
  "processDefKey": "oa_leave",
  "nodeId": "n_dept_manager",
  "result": "PASS | REJECT | TERMINATE | WITHDRAW",
  "operator": "10086",
  "occurTime": "2026-12-04T10:00:00Z",
  "formDataSnapshot": { "days": 3, "reason": "personal leave" },
  "approvalSnapshot": [
    { "node": "Department Manager", "user": "u001", "action": "APPROVE", "opinion": "agreed", "time": "2026-12-04T09:30:00Z" }
  ]
}
```

Business-side idempotency key: `bizId + processInstanceId + result`, stored in `sys_idempotent`; duplicate deliveries are dropped.

Write-back failure handling: workflow retries 3 times (exponential backoff) → dead letter → alert → a business-side scheduled job queries workflow by `processInstanceId` to reconcile.

---

## 9. Data Consistency and Governance Red Lines

1. **Eventual consistency**: every cross-service write goes through "local transaction + outbox table + asynchronous delivery + consumer idempotency"; no two-phase commit.
2. **Reconciliation safety net**: operations and finance reconcile differences daily at 02:00; differences go to an exception list for manual handling.
3. **Money**: `decimal.Decimal` along the whole chain, `DECIMAL(18,2)` in databases, no float64.
4. **Time**: store in UTC, transmit ISO8601 in APIs, convert to Asia/Shanghai at the presentation layer.
5. **Primary keys**: snowflake IDs, `BIGINT UNSIGNED`, UUID primary keys forbidden.
6. **Deletion**: business data is logically deleted with a `deleted` flag; finance vouchers are only reversed, never deleted.
7. **Dictionaries and enums**: status enums are defined as Go constants; display text comes from the `basedata` dictionary.
8. **Audit**: create, modify and approve actions on every document are written to `sys_audit_log`, partitioned monthly. API call logs are captured by the gateway into `strata_base.sys_api_log` (also partitioned monthly): endpoint, API function, user, access time, success/failure, duration, sanitized and truncated request parameters and response body, with no tenant isolation (operations data). Statistics by function and by user are queried through the basedata API.

---

## 10. Technology Stack

### 10.1 Actually Implemented (per `go.mod` / `web/package.json`, checked 2026-12-26)

| Layer | Actual choice | Version | Location |
|---|---|---|---|
| Language | Go | go.mod declares 1.26.5 (local toolchain 1.27.5) | Single module `strata` |
| HTTP services | Standard library `net/http` + `ServeMux` enhanced routing | — | `pkg/` + each `app/*/httpapi` |
| Service framework | **No third-party framework** (no go-zero) | — | — |
| Gateway | In-house `app/gateway` (verification, routing table, rate limiting, audit) | — | `app/gateway` |
| Primary database | MySQL 8.0 | `go-sql-driver/mysql` v1.10.1 | `pkg/dbx`, hand-written SQL |
| Data access | `database/sql` + in-house `pkg/dbx` (pagination, transactions, IN clauses) | — | No ent / sqlx |
| Cache | Redis 7 | `redis/go-redis/v9` v9.22.0 | `pkg/` |
| Event bus | Kafka (KRaft single node, dual listener) | `segmentio/kafka-go` v0.4.51 | `pkg/mqx` |
| Process engine | In-house state machine + expression whitelist | `expr-lang/expr` v1.18.2 | `app/workflow` |
| Authentication | JWT | `golang-jwt/jwt/v5` v5.4.0 | `pkg/authx`, `app/iam` |
| Permissions | **In-house** RBAC + data-permission push-down (no Casbin) | — | `app/iam`, `pkg/authx/scope.go`, `pkg/datascope` |
| Money | `decimal.Decimal` | `shopspring/decimal` v1.6.0 | `pkg/decimals` |
| Password hashing | argon2 / bcrypt | `golang.org/x/crypto` v0.59.0 | `app/iam` |
| Metric database | ClickHouse (database `bi`, 4 tables) | HTTP interface | `app/bi`, `app/etl` |
| Object storage | MinIO | `minio-go/v7` v7.4.1 | `app/file` |
| Observability | OpenTelemetry SDK (currently `OTEL_ENABLED=false`) | otel v1.48.0 | `pkg/otelx` |
| Deployment | Docker Compose (10 middleware + Go processes on the host) | — | `deploy/` |
| Front end | Vue 3 + Vue Router + Element Plus + Vite + TS | — | `web/` |

### 10.2 Contracts Generated but Not Used for Communication

The 6 protos under `api/` have been generated into `gen/` via buf (12 `.pb.go` files), but **all inter-service calls currently use HTTP** and no gRPC server is registered. `google.golang.org/grpc` v1.86.0 is only a dependency of generated code.

### 10.3 Planned but Not Delivered

| Item | Status | Notes |
|---|---|---|
| go-zero | Not adopted | Standard library used instead to reduce framework coupling |
| ent ORM | Not adopted | Hand-written SQL for complex reports and execution-plan control |
| Casbin | Not adopted | In-house RBAC; permission tables in `strata_iam` |
| asynq delayed jobs | Not adopted | Urging/timeouts/reconciliation are currently done by polling inside each service |
| etcd config center | **Container deployed, zero code integration** | No etcd dependency in `go.mod`, no `etcdctl put` scripts, `ETCD_HOSTS` is only defined on line 27 of compose and read by no code; the only configuration source today is `deploy/.env` → process environment → `pkg/config` |
| gRPC internal communication | Not enabled | See 10.2 |
| Mobile | Not reserved per decision D6 | Notifications limited to in-app messages + e-mail |

### 10.4 Configuration Source (important)

```
deploy/.env  →  source  →  process environment  →  pkg/config reads and validates
```

`.env` does two things a config center cannot replace, so it will not disappear when etcd/Nacos is introduced:

1. **Bootstrap parameters**: compose needs `${DATA_ROOT}`, `${JWT_SECRET:?...}` interpolation before containers start;
2. **Secrets**: database passwords, JWT secrets and the like are safer in environment variables than as plaintext in a config center.

If etcd is integrated later, it will only carry dynamic business parameters and hot-reloaded configuration, not these two categories.

---

## 11. Deployment Plan

### 11.1 Topology

| Node | Spec | Hosts |
|---|---|---|
| app-01 | 8C16G | gateway, iam, workflow, oa, finance, operation, bi, etl, notify, file, basedata |
| data-01 | 8C32G + 500G SSD | MySQL primary, Redis, Kafka, ClickHouse, MinIO, etcd |

Initially they can be merged onto a single machine and split when needed.

### 11.2 MySQL Container Requirements

- Mount the data directory on a dedicated host data disk; do not store business data in docker volumes.
- `innodb_buffer_pool_size` = 50% of physical memory.
- `max_connections = 500`, with total application connection pools ≤ 300.
- `binlog_format = ROW`, `binlog_row_image = FULL` (required by Debezium).
- Slow query log enabled, `long_query_time = 1`.
- Charset `utf8mb4`, collation `utf8mb4_0900_ai_ci`.

### 11.3 Backup

- Daily at 02:30 a full `xtrabackup` plus binlog increments, uploaded to MinIO.
- Keep for 30 days, run a restore drill weekly.

### 11.4 Monitoring

- node_exporter + cAdvisor collect host and container metrics.
- Business metrics: API QPS/latency/error rate, todo backlog, outbox backlog, event consumption lag.
- Alerts: approval callback failures, Kafka consumer lag, MySQL slow queries, disk usage.

---

### 11.5 Container Orchestration Implementation (in place 2026-12-26)

All Go services are containerized and orchestrated together with the middleware by `deploy/docker-compose.yml`, **22 containers** in total:
6 middleware (mysql / redis / etcd / kafka / clickhouse / minio) + 12 HTTP services + 4 outboxd dispatchers.

| Design point | Implementation |
|---|---|
| Image strategy | One image `strata-go:local` (about 373 MB) containing all 12 static binaries; each service picks one via `command`, avoiding 12 compilations |
| Build method | Host cross-compile (`bash go/build.sh`, `CGO_ENABLED=0` → linux/arm64) + `alpine:3.20` runtime; measured 3.5 s; no Go module download inside containers |
| Service discovery | compose service-name DNS: `mysql:3306`, `workflow:8082`, `minio:9000`, `clickhouse:9000`; never `127.0.0.1` inside containers |
| Gateway routing | Overrides code defaults explicitly via `<SVC>_BASE_URL` (the default `http://127.0.0.1:<port>` points at the container itself); all 11 routes (including `ai`) target service names |
| Snowflake IDs | `IDGEN_NODE_ID` unique per service (gateway=1 … basedata=11, ai=12), preventing collisions from the default node 1 |
| Port exposure | `gateway` exposes `8080:8080`; the rest map `127.0.0.1:<port>:<port>` for host debugging only |
| Health checks | Each service's `healthcheck` uses `wget --spider /healthz`, 15s interval, 5 retries, 20s start grace |
| Runtime identity | Runs as non-root user `app` inside the image |
| Build context | `.dockerignore` excludes `app/ pkg/ web/ strata-data/ temp/`, avoiding packaging nearly 1 GB per build (only `go/bin/` is kept) |

Measured result (2026-12-26 baseline; after adding `ai` and `strata_ai` on 2027-01-02: 22 containers, 12 HTTP services, 11 gateway routes, all 200): all 21 containers Up, all 11 HTTP services return 200, all infrastructure reachable,
all `strata_wf.sys_outbox` rows `SENT`, and a newly created leave request is written back **1.0 second** after approval.

## 12. Implementation Plan

| Phase | Content | Duration |
|---|---|---|
| P0 | Repository skeleton (go.work), CI, Docker orchestration, shared libraries (outbox / authx / errcode / decimals) | 2 weeks |
| P1 | gateway + iam + SSO + basedata + organization tree + data permissions | 3.5 weeks |
| P2 | workflow engine + forms + unified todo | 4 weeks |
| P3 | OA business integration | 3 weeks |
| P4 | finance business + budget + GL vouchers + period close | 5 weeks |
| P5 | operation business + bidirectional events + reconciliation | 3 weeks |
| P6 | metric center + etl + ClickHouse + big screen | 3 weeks |
| P7 | integration, load testing, canary launch | 2 weeks |

Total about 25.5 weeks for one person. Two people on the critical path can compress it to 15-17 weeks.

Dependencies: P1 precedes every service; P2 precedes OA and Finance; P5 and P6 can only be fully connected after P4 completes.

---

## 13. Engineering Directory Structure

```
strata/
├── go.work
├── api/                         # protobuf contracts
│   ├── iam/v1/ workflow/v1/ oa/v1/ finance/v1/ operation/v1/ bi/v1/
├── app/
│   ├── gateway/  iam/  workflow/  oa/  finance/  operation/
│   ├── bi/  etl/  notify/  file/  basedata/
├── pkg/
│   ├── authx/        JWT middleware + Casbin + data-permission push-down
│   ├── outbox/       transactional message table + dispatcher
│   ├── decimals/     money type
│   ├── idgen/        snowflake IDs
│   ├── mqx/          Kafka producer/consumer wrappers
│   ├── dbx/          ent initialization, pagination, transactions
│   ├── errcode/      unified error codes
│   └── otelx/        traces and metrics
├── schema/           SQL DDL and migration scripts
├── deploy/           docker-compose and configuration
└── docs/             this documentation
```
*Content generated by AI, for reference only.*
