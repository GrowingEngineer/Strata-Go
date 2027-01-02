---
AIGC:
    Label: "1"
    ContentProducer: 001191440300708461136T1XGW3
    ProduceID: b252860a2e9c9bac5fe38f8b13b2301d_d99bd352002711f29b6352540072b1e8
    ReservedCode1: kuaCFD3fiX4+/zuYzWpaxIe2OOroimLUNuHL6SYygAwGNqTsNN6nYer2zxvtOFZIAJYx1SPpIvBIP8/TEnlbGK9a2ElDESon0F8NWc1c8jE8USERMPT1VmAZ/owpQfFCBsXmCytB2V/VV78HHeVAPDM3InArA1THpVpL8szNM+KaVA1BZ0LBO90vj28=
    ContentPropagator: 001191440300708461136T1XGW3
    PropagateID: b252860a2e9c9bac5fe38f8b13b2301d_d99bd352002711f29b6352540072b1e8
    ReservedCode2: kuaCFD3fiX4+/zuYzWpaxIe2OOroimLUNuHL6SYygAwGNqTsNN6nYer2zxvtOFZIAJYx1SPpIvBIP8/TEnlbGK9a2ElDESon0F8NWc1c8jE8USERMPT1VmAZ/owpQfFCBsXmCytB2V/VV78HHeVAPDM3InArA1THpVpL8szNM+KaVA1BZ0LBO90vj28=
---

> **English** | [中文](./README.zh.md)

# Enterprise Integrated Strata · Documentation Index

This directory is the single documentation entry point for the `strata` project. Project root: `/Users/chenghong/GolandProjects/strata`.

The strata serves group-level internal management and covers identity and permissions, process approval, master data, files, notifications, collaborative office, finance, operations, metric analytics and data integration. It comprises 12 runnable services (ports 8080–8091, gateway 8080), and every service exposes a `GET /healthz` health check. The authoritative reference for service topology, API scale and the data model is [00_overview_and_architecture.md](./00_overview_and_architecture.md).

---

## 1. Documentation Navigation

| Category | Document | Purpose | When to read |
|---|---|---|---|
| Main document | [00_overview_and_architecture.md](./00_overview_and_architecture.md) | Strata positioning, service topology, code structure, data model overview, key flows, shared conventions | First time on the project — start here |
| Main document | [01_api_inventory.md](./01_api_inventory.md) | Complete HTTP API inventory grouped by service (method / path / description) | Integration, front-end work, writing test cases |
| Main document | [02_deployment_and_startup.md](./02_deployment_and_startup.md) | Prerequisites, `deploy/.env` settings, starting/stopping middleware and services, health checks, Makefile targets, troubleshooting | Bringing up an environment, moving machines, debugging startup failures |
| Main document | [03_integration_acceptance_record.md](./03_integration_acceptance_record.md) | Acceptance environment, static checks, end-to-end test table, per-domain acceptance summary, security and negative-case verification, fixes and open items | Confirming "what actually works" |
| Design baseline | [system_architecture_design.md](./system_architecture_design.md) | Design goals and confirmed decisions, overall architecture, service responsibility boundaries, multi-organization model, unified sign-in and permissions, process center, business-domain design, interaction matrix, data-consistency red lines, technology stack, deployment plan, implementation plan | Tracing "why it was designed this way" |
| Design proposal | [04_ai_agent_design.md](./04_ai_agent_design.md) | AI Agent capability V1 (implemented): workflow AI nodes + MCP tool gateway (shared tool registry), PAT and delegated identity, pending write confirmation, schema impact, milestones and acceptance | Understanding AI capability boundaries and security constraints; maintaining AI nodes / MCP tools |
| Plan | [development_phase_plan.md](./development_phase_plan.md) | Four milestones, phase tasks and acceptance criteria, dependencies and parallelism, items to finalize before starting | Scheduling, claiming tasks, judging phase completion |
| Conventions | [naming_and_conventions.md](./naming_and_conventions.md) | Database split (one database per service, 10 in total), Kafka Topic naming, MinIO and ClickHouse naming, change synchronization checklist, current implementation status | Read before adding a table / Topic / Bucket to avoid naming drift |
| Batch deliveries | [deliveries/](./deliveries) | Real delivery and test records per batch (see section 4) | Reviewing a batch's file list, APIs, test results and open items |
| Static prototype | [prototype/index.html](./prototype/index.html) | HTML prototype entry that opens without a back end | Reviewing interaction drafts, external demos |

### Suggested reading order

1. `00_overview_and_architecture.md` → build the global picture (services, ports, databases, flows).
2. `naming_and_conventions.md` → confirm database / Topic / storage naming to avoid rework.
3. `02_deployment_and_startup.md` → bring up the environment.
4. `01_api_inventory.md` + `deliveries/` → review APIs and real acceptance results per domain.
5. `03_integration_acceptance_record.md` → confirm acceptance conclusions and open items.
6. Read `system_architecture_design.md` and `development_phase_plan.md` when tracing design rationale.

---

## 2. Main Documents

### 00_overview_and_architecture.md

Strata positioning and technology stack, service topology (port / API count / route prefix), code directory structure, data model overview, key flows (sign-in, approval, cross-domain calls), shared conventions (response envelope, error codes, auth headers, pagination, time and amount types). It is the index document for the whole repository.

### 01_api_inventory.md

A summary first, then one chapter per service: gateway (8080), identity and permissions (8081), process engine (8082), master data (8090), files (8085), notifications (8086), collaborative office (8083), finance (8084), operations (8087), metric analytics (8088), data integration (8089), AI service (8091). Every entry includes method and path and can be used directly for integration and test-case writing.

### 02_deployment_and_startup.md

The zero-to-running handbook: prerequisites → meaning of each variable in `deploy/.env` → starting MySQL / Redis / Kafka / ClickHouse / MinIO → starting the 12 services → health checks and shutdown → Makefile targets (`build` / `vet` / `fmt` / `fmt-check` / `test` / `run-all` / `stop-all` / `health`) → common troubleshooting.

### 03_integration_acceptance_record.md

Organized as "acceptance environment → static checks → end-to-end test table → per-domain acceptance summary → security and negative-case verification → fixes in this round → open items". All measurements are based on real HTTP calls and real databases, so the conclusions can serve directly as delivery evidence.

---

## 3. Baseline Documents

| Document | Role | Core content |
|---|---|---|
| [system_architecture_design.md](./system_architecture_design.md) | Design baseline (longest) | Design goals and confirmed decisions, overall architecture, responsibility boundaries of the 12 services, multi-organization model, unified sign-in and permissions, process service center, business-domain design, inter-service interaction matrix, data consistency and governance red lines, technology stack selection, deployment plan, implementation plan, engineering directory structure |
| [development_phase_plan.md](./development_phase_plan.md) | Execution plan | Phase-division principles, four milestones, tasks and acceptance criteria per phase, task dependencies and parallelizable items, three items to finalize before starting; aligns with the implementation-plan chapter of the design document |
| [naming_and_conventions.md](./naming_and_conventions.md) | Mandatory conventions | Division into 10 databases (one per service), Kafka Topic naming rules, MinIO Bucket and ClickHouse database/table naming, the list of files that must change together when conventions change, current implementation status |
| [04_ai_agent_design.md](./04_ai_agent_design.md) | Design proposal (V1, implemented) | Workflow AI nodes (`AI` node type, async event-driven execution, fail-open fallback), MCP tool gateway (PAT, shared tool registry, delegated identity, R1 write confirmation), `strata_ai` tables and `wf_ai_task`, security and governance, milestones and acceptance scenarios |

> When adding to or adjusting any convention, besides changing code you must update `naming_and_conventions.md` and check the related files listed in its "change synchronization checklist".

---

## 4. Batch Delivery Reports (deliveries/)

`deliveries/` keeps real delivery records per batch. Each report contains the added / modified file list with line counts, API inventory, key implementation notes, real HTTP test results, acceptance conclusions and open items.

| Batch | Report | Scope | Main content |
|---|---|---|---|
| Batch 1 | [basedata_delivery_report.md](./deliveries/basedata_delivery_report.md) | Master data service (8090, prefix `/api/v1/basedata`) | File list, API inventory, unified serial-number implementation and concurrency conclusions, API-level test results, static checks and tests, open items |
| Batch 2 | [file_notify_delivery_report.md](./deliveries/file_notify_delivery_report.md) | File service (8085) + notification center (8086) | Added file list, DDL and database, API inventory, key implementation notes, test results through gateway 8080, acceptance results, open items |
| Batch 3 | [finance_delivery_report.md](./deliveries/finance_delivery_report.md) | Finance service (8084, `app/finance`) | Scope completed, file list and line counts, API inventory, test results, open items and notes |
| Batch 4 | [operation_delivery_report.md](./deliveries/operation_delivery_report.md) | Operations service (8087, `biz_operation`) | File list, complete API inventory, serial-number and status conventions, target-achievement calculation, test result table, data-permission comparison, open items, acceptance conclusion |
| Batch 6 | [bi_etl_delivery_report.md](./deliveries/bi_etl_delivery_report.md) | Metric analytics (8088) + data integration (8089) | File list, ClickHouse table DDL summary, API inventory, metric definitions and ETL job definitions, build verification, ETL and BI test results (real status codes and row counts), constraint compliance, open items and recommendations |

Note: batch numbers follow the historical delivery order; batch 5 has no separate report under `deliveries/`. For the mapping between batches and phases see [development_phase_plan.md](./development_phase_plan.md).

---

## 5. Static Prototype (prototype/)

Pure static HTML with a single stylesheet, no back end or dependency installation required. Open `prototype/index.html` in a browser to browse all prototype pages.

| Group | Pages |
|---|---|
| Entry | [index.html](./prototype/index.html) |
| Sign-in and permissions | [login.html](./prototype/login.html), [approval-detail.html](./prototype/approval-detail.html) |
| Process | [workflow-list.html](./prototype/workflow-list.html), [workflow-designer.html](./prototype/workflow-designer.html), [workflow-form-design.html](./prototype/workflow-form-design.html), [workflow-monitor.html](./prototype/workflow-monitor.html) |
| Collaborative office | [oa-workbench.html](./prototype/oa-workbench.html), [oa-leave-form.html](./prototype/oa-leave-form.html) |
| Finance | [finance-expense.html](./prototype/finance-expense.html), [finance-budget.html](./prototype/finance-budget.html), [finance-voucher.html](./prototype/finance-voucher.html) |
| Operations | [operation-dashboard.html](./prototype/operation-dashboard.html), [bigscreen.html](./prototype/bigscreen.html) |
| Styles | [style.css](./prototype/style.css) (shared by all pages) |

The prototype is for interaction and visual review only and does not represent back-end capabilities; for APIs actually available see [01_api_inventory.md](./01_api_inventory.md).

---

## 6. Maintenance Conventions

- After adding a service or API, update `01_api_inventory.md` and the service topology in `00_overview_and_architecture.md`.
- Before adding a database / table / Topic / Bucket, check `naming_and_conventions.md`; after changing a convention, walk through the synchronization checklist in that document item by item.
- After each batch completes, put the delivery report under `deliveries/` and register it in section 4 of this file so the index stays consistent with the actual files.
- All links in the index are relative; adjust them when moving directories.
- Every English document has a Chinese counterpart with the same base name and a `.zh.md` suffix (e.g. `00_overview_and_architecture.md` ↔ `00_overview_and_architecture.zh.md`); the two versions cross-link at the top. Keep both in sync when editing.
- Code comments are bilingual: Chinese original followed by an English translation separated by ` | ` (e.g. `// 中文说明 | English explanation`). This applies to Go, SQL, config/scripts, proto and front-end sources; keep both sides in sync when editing.
*Content generated by AI, for reference only.*
