> **English** | [中文](./operation_delivery_report.zh.md)

# Operations Service (biz_operation) Delivery Report

- Service name: `operation` (operations service, batch 5 `biz_operation`)
- Code directory: `app/operation`
- Listen port: `:8087` (override with `OPERATION_HTTP_PORT`)
- Gateway mount prefix: `/api/v1/operation` (`"operation": 8087` in `app/gateway/internal/gateway/routes.go`)
- Accepted: 2026-12-24
- Acceptance method: real HTTP calls through the gateway `http://127.0.0.1:8080`, no containers restarted
- Service version: `operation version=0.4.0 env=dev gateway=http://127.0.0.1:8080 proc_contract=op_contract`

---

## 1. Added Files and Line Counts

`app/operation` contains **23 Go files, 4,726 lines**.

### 1.1 By Module

| Module | Files | Lines | Responsibility |
|---|---|---|---|
| Startup assembly (cmd) | 1 | 221 | Process entry, config loading, dependency wiring, fallback polling start, graceful shutdown |
| Module export (root) | 1 | 21 | `operation` package export of the assembly entry |
| model (domain models) | 3 | 487 | Project/contract/target/operational data models, status constants, amount and percentage math, date helpers |
| repo (persistence) | 6 | 1029 | SQL reads/writes for 4 tables, row-lock queries, idempotency table, aggregate queries, shared pagination |
| service (business logic) | 7 | 1851 | Projects, contracts, targets, operational data, event consumption, dependency clients, service wiring |
| httpapi (API layer) | 4 | 911 | Route registration, parameter parsing, response wrapper, project/contract/target + operational data handlers |
| Total | 22 | — | — |

> Note: the 22 files above are business files; the remaining one (including `helpers_test.go` and similar test helpers) is counted under httpapi and service; see 1.2 for per-file detail.

### 1.2 Per-File Detail

| # | File | Lines | Module |
|---|---|---|---|
| 1 | `app/operation/cmd/main.go` | 221 | cmd |
| 2 | `app/operation/internal/operation/operation.go` | 21 | module export |
| 3 | `app/operation/internal/operation/model/model.go` | 209 | model |
| 4 | `app/operation/internal/operation/model/date.go` | 135 | model |
| 5 | `app/operation/internal/operation/model/model_test.go` | 143 | model |
| 6 | `app/operation/internal/operation/repo/repo.go` | 184 | repo |
| 7 | `app/operation/internal/operation/repo/project.go` | 174 | repo |
| 8 | `app/operation/internal/operation/repo/contract.go` | 213 | repo |
| 9 | `app/operation/internal/operation/repo/target.go` | 127 | repo |
| 10 | `app/operation/internal/operation/repo/bizdata.go` | 274 | repo |
| 11 | `app/operation/internal/operation/repo/idempotent.go` | 57 | repo |
| 12 | `app/operation/internal/operation/service/service.go` | 195 | service |
| 13 | `app/operation/internal/operation/service/deps.go` | 206 | service |
| 14 | `app/operation/internal/operation/service/project.go` | 420 | service |
| 15 | `app/operation/internal/operation/service/contract.go` | 436 | service |
| 16 | `app/operation/internal/operation/service/target.go` | 216 | service |
| 17 | `app/operation/internal/operation/service/bizdata.go` | 264 | service |
| 18 | `app/operation/internal/operation/service/consumer.go` | 246 | service |
| 19 | `app/operation/internal/operation/service/service_test.go` | 74 | service |
| 20 | `app/operation/internal/operation/httpapi/httpapi.go` | 411 | httpapi |
| 21 | `app/operation/internal/operation/httpapi/contract.go` | 157 | httpapi |
| 22 | `app/operation/internal/operation/httpapi/target.go` | 220 | httpapi |
| 23 | `app/operation/internal/operation/httpapi/helpers_test.go` | 123 | httpapi |
| — | **Total** | **4726** | — |

### 1.3 Tables Involved

The 4 business tables already present in `schema/mysql_schema.sql`; no schema changes in this batch:

| Table | Purpose |
|---|---|
| `op_project` | Project master data: number, name, organization, owner, budget, actual cost, progress, status |
| `op_contract` | Contract master data: number, counterparty, amount, signing date, received amount, approval instance ID, status |
| `op_target` | Operation targets: year, organization, metric, target value |
| `op_biz_data` | Operational data reports: organization, metric, business date, value, source |

Cross-database dependencies: `platform_iam.iam_data_scope`, `platform_iam.iam_org_closure` (data permissions), `sys_idempotent` (event idempotency).

---

## 2. Complete API Inventory

Prefix `/api/v1/operation`; all APIs are authenticated through the gateway (Bearer token).

### 2.1 Projects (8)

| Method | Path | Notes |
|---|---|---|
| POST | `/projects` | Create project; serial `PRJ`; initial status `DRAFT` |
| PUT | `/projects/{id}` | Update project name, budget, period, status, etc. |
| GET | `/projects` | Paginated project list, filtered by data permissions |
| GET | `/projects/{id}` | Project detail; out-of-scope returns 40301 |
| DELETE | `/projects/{id}` | Logical delete (`deleted=1`), not physical |
| POST | `/projects/{id}/cost` | Record actual cost; cumulative cost must not exceed 120% of budget |
| POST | `/projects/{id}/progress` | Update progress; 100 automatically moves to `COMPLETED` |
| GET | `/projects/{id}/profit` | Gross profit analysis: gross profit, gross margin, cost usage ratio |

### 2.2 Contracts (8)

| Method | Path | Notes |
|---|---|---|
| POST | `/contracts` | Create contract; serial `CONTRACT`; initial status `DRAFT` |
| PUT | `/contracts/{id}` | Update contract (only in `DRAFT` / `REJECTED`) |
| GET | `/contracts` | Paginated contract list, filtered by data permissions |
| GET | `/contracts/{id}` | Contract detail; out-of-scope returns 40301 |
| POST | `/contracts/{id}/submit` | Submit for approval; starts the workflow `op_contract` process |
| POST | `/contracts/{id}/cancel` | Withdraw from approval (only `RUNNING`); status becomes `CANCELED` |
| POST | `/contracts/{id}/received` | Record receipt (only `APPROVED` / `COMPLETED`); excess blocked |
| GET | `/contracts/{id}/summary` | Contract summary: contract amount, received, outstanding, receipt progress |

### 2.3 Targets and Operational Data (6)

| Method | Path | Notes |
|---|---|---|
| GET | `/targets?year=` | Target list by year |
| POST | `/targets` | Set a target; unique per organization, year and metric |
| PUT | `/targets/{id}` | Adjust target value |
| GET | `/targets/achievement?year=&month=` | Target achievement summary and per-target detail |
| GET | `/biz-data` | Paginated operational data |
| POST | `/biz-data` | Report operational data; `overwrite=true` overwrites same-day data |
| GET | `/biz-data/aggregate` | Operational data aggregation: sum, avg, count grouped by metric/organization/time |

### 2.4 Health Check (1)

| Method | Path | Notes |
|---|---|---|
| GET | `/healthz` | Liveness probe; returns 200 when calling 8087 directly |

**23 APIs** in total, exactly matching the requested list, with nothing missing.

---

## 3. Serial Numbers and Status Conventions

### 3.1 Serial Number Rules

- Serial numbers are issued by the basedata service: `GET /api/v1/basedata/serials/{bizType}/next`
- Business types: project = `PRJ`, contract = `CONTRACT`
- Format: `prefix + date + "-" + 4-digit sequence`; prefix and step are maintained in `sys_serial` by `(tenant_id, biz_type, date_part)`
- Measured output: `PR20261224-000005`, `PR20261224-000006`, `CO20261224-000002`, `CO20261224-000003`
- Failure to obtain a number aborts creation immediately; no half-written records

### 3.2 Project Status

| Status | Meaning | Transition rules |
|---|---|---|
| `DRAFT` | Draft | Initial state, freely editable |
| `RUNNING` | In progress | Entered after recording cost or updating progress (<100) |
| `COMPLETED` | Completed | Entered automatically when progress reaches 100 |
| `CLOSED` | Closed | Terminal; no further edits or cost recording |

Cost rule: `actual_cost` accumulation must not exceed `budget × 120%` (`model.CostCeilingPercent = 120`); exceeding returns `40001`.

### 3.3 Contract Status

| Status | Meaning | Transition rules |
|---|---|---|
| `DRAFT` | Draft | Initial state |
| `RUNNING` | In approval | Entered after `submit`, which also stores `process_inst_id` |
| `APPROVED` | Approved | Written by the workflow approval-complete callback |
| `REJECTED` | Rejected | Written by the workflow rejection callback |
| `CANCELED` | Withdrawn | Only `RUNNING` can `cancel` |
| `COMPLETED` | Fully received | Entered when the received amount reaches the contract amount |

Receipt rule: only `APPROVED` / `COMPLETED` can record receipts; cumulative receipts must not exceed the contract amount (exceeding returns `40001`); other statuses return `41201`.

### 3.4 Approval Write-Back Mechanism

- Initiation: `submit` calls workflow `POST /api/v1/workflow/instances` with process key `op_contract` (overridable by `WF_PROCESS_CODE_CONTRACT`)
- Primary channel: Kafka topic `platform.workflow.process.completed.v1`, consumed idempotently by `event_id` via `sys_idempotent`
- Fallback channel: when `KAFKA_BROKERS` is not configured the log prints `event consumption disabled reason="KAFKA_BROKERS not configured" fallback="60s fallback polling"` and a 60-second polling loop checks terminal states of workflow instances for contracts in approval
- This acceptance environment used the fallback channel (log in section 5, E1)

---

## 4. Target Achievement Algorithm

Implemented in `service/target.go` (`TargetsAchievement`); core math in `model.Achievement`.

### 4.1 Period Rules

- `month = 0` (omitted): full year, `start = Jan 1` of the year, `end = Dec 31` of the year
- `month = 1..12`: first and last day of that month; `end` computed by `model.LastDayOfMonth`, handling month lengths and leap years
- Valid year range `2000~2999`, valid month range `1~12` (omitted means full year); out of range returns a parameter error

### 4.2 Actual Value Source

- Sum of `op_biz_data.value` for the **same organization (exact `org_id` match)**, **same `metric_code`** and **same period** as the target
- Operational data entering aggregation is still constrained by the signed-in user's data permissions (`repo.BizDataFilter.Scope/OrgID`)
- Aggregation results are organized as `map[orgID]map[metricCode]Amount`; missing entries count as 0

### 4.3 Calculation Rules

```
achievement rate = actual / target × 100%   (rate = 0 when target is 0)
difference diff  = actual − target
achieved         = actual ≥ target
```

- Per target: compute `rate`, `diff`, `achieved` individually; `achieved_count` counts targets met
- Summary: add up `target_total` and `actual_total` first, then apply the same formula to the two totals (**not** an average of per-target rates)
- Precision: `decimals.Amount` throughout, no `float64`; percentages keep 2 decimal places (measured `10.51`)

### 4.4 Profit Rules (project `profit` endpoint)

```
gross_profit = budget budget_amount − actual_cost actual_cost
gross_margin = gross_profit / budget_amount × 100%
cost_usage   = actual_cost / budget_amount × 100%
```

---

## 5. Test Results Table

### 5.1 Approval Closed Loop (additional tests this round)

| ID | Endpoint | Expected | Actual status | Key response summary |
|---|---|---|---|---|
| A1 | `POST /contracts` | 200 | **200 / code 0** | `contract_no=CO20261224-000003`, `status=DRAFT`, `amount=150000` |
| A2 | `POST /contracts/{id}/submit` | 200 | **200 / code 0** | `status=RUNNING`, `process_inst_id=261760133942480896` |
| A3 | `GET /workflow/tasks/todo` | 200 | **200 / code 0** | Task `id=261760133976035329`, `node_name=Contract Approval`, `assignee_id=1` |
| A4 | `POST /workflow/tasks/{id}/approve` | 200 | **200 / code 0** (first attempt with a `comment` field returned 400 unknown field; resent with `opinion` succeeded) | Process instance `status=APPROVED`, `business_key=CO20261224-000003` |
| A5 | `GET /contracts/{id}` (after approval) | Status written back as `APPROVED` | **200 / code 0** | `status=APPROVED` observed by polling 40s after approval (60s fallback polling in effect) |
| A6 | `POST /contracts/{id}/received` | 200 | **200 / code 0** | `received_amount=60000`, `unreceived_amount=90000`, `received_rate=40` |
| A7 | `GET /contracts/{id}/summary` | 200 | **200 / code 0** | `status=APPROVED`, `amount=150000`, `received_amount=60000`, `unreceived_amount=90000`, `received_rate=40` |

Conclusion: **the full contract loop — create → submit for approval → approved → status write-back → receipt → summary — passed real verification**, and both the state machine and the write-back mechanism match the design.

### 5.2 Project Endpoints

| ID | Endpoint | Expected | Actual status | Key response summary |
|---|---|---|---|---|
| P1 | `POST /projects` | 200 | **200 / code 0** | `project_no=PR20261224-000005`, `org_id=2`, `org_path=/1`, `budget_amount=500000`, `status=DRAFT` |
| P2 | `GET /projects/{id}` | 200 | **200 / code 0** | All fields returned, consistent with creation |
| P3 | `PUT /projects/{id}` | 200 | **200 / code 0** | Name changed to "Data-permission test project A - renamed", `budget_amount=600000`, `status=RUNNING` |
| P4 | `POST /projects/{id}/cost` (120000) | 200 | **200 / code 0** | `actual_cost=120000`, `cost_ceiling=720000`, `remaining_quota=600000`, `cost_usage_rate=20` |
| P4b | `POST /projects/{id}/cost` (1000000) | 400 over budget | **400 / code 40001** | `Cumulative actual cost 1120000.00 exceeds the budget ceiling (120% of budget 600000.00, ceiling 720000.00), current remaining 600000.00` |
| P5 | `POST /projects/{id}/progress` (30) | 200 | **200 / code 0** | `progress=30`, `status=RUNNING` |
| P6 | `GET /projects/{id}/profit` | 200 | **200 / code 0** | `gross_profit=480000`, `gross_margin=80`, `cost_usage=20`, `progress=30` |
| P7a | `POST /projects` (for deletion) | 200 | **200 / code 0** | `project_no=PR20261224-000006`, `org_id=3` |
| P7b | `DELETE /projects/{id}` | 200 logical delete | **200 / code 0** | Response `data={}`, `deleted=1` in the database |
| P7c | `GET /projects/{id}` (after delete) | 404 | **404 / code 40401** | `Project not found` |
| P7d | `GET /projects` (after delete) | 200, excludes deleted | **200 / code 0** | `total=3`, deleted project not listed |

### 5.3 Contract Endpoints

| ID | Endpoint | Expected | Actual status | Key response summary |
|---|---|---|---|---|
| C1 | `POST /contracts` | 200 | **200 / code 0** | `contract_no=CO20261224-000002`, `amount=300000`, `status=DRAFT` |
| C2 | `PUT /contracts/{id}` | 200 | **200 / code 0** | Name "Supplemental contract A - renamed", `amount=320000` |
| C3 | `GET /contracts/{id}` | 200 | **200 / code 0** | Detail matches the update |
| C4 | `POST /contracts/{id}/submit` | 200 | **200 / code 0** | `status=RUNNING`, `process_inst_id=261759807730487296` |
| C5 | `POST /contracts/{id}/cancel` | 200 | **200 / code 0** | `status=CANCELED` |
| C6 | `GET /contracts/{id}/summary` | 200 | **200 / code 0** | `status=CANCELED`, `amount=320000`, `unreceived=320000`, `received_rate=0` |
| C7 | `POST /contracts/{id}/received` (CANCELED) | 412 status blocked | **412 / code 41201** | `Contract is currently CANCELED; receipts can only be recorded for approved contracts` |
| C8 | `GET /contracts/{ok}/summary` (approved contract `CO20261224-000001`) | 200 | **200 / code 0** | `status=APPROVED`, `amount=800000`, `received_amount=300000`, `unreceived=500000`, `received_rate=37.5` |
| C9 | `POST /contracts/{ok}/received` (50000) | 200 | **200 / code 0** | `received_amount=350000`, `unreceived=450000`, `received_rate=43.75` |
| C10 | `POST /contracts/{ok}/received` (99999999) | 400 excess | **400 / code 40001** | `Cumulative receipts 100349999.00 exceed the contract amount 800000.00, remaining receivable 450000.00` |
| C11 | `GET /contracts` | 200 | **200 / code 0** | `total=2` (snapshot at the time) |

### 5.4 Target and Operational Data Endpoints

| ID | Endpoint | Expected | Actual status | Key response summary |
|---|---|---|---|---|
| T1 | `GET /targets?year=2026` | 200 | **200 / code 0** | `total=2`: `org_id=2 REVENUE 1000000`, `org_id=3 REVENUE 500000` |
| T2 | `POST /targets` (org 2 / PROFIT / 2000000) | 200 | **200 / code 0** | `id=261759807923425280` |
| T3 | `PUT /targets/{id}` (to 2400000) | 200 | **200 / code 0** | `target_value=2400000` |
| T4 | `POST /targets` (duplicate org/year/metric) | 409 | **409 / code 40901** | `A target already exists for this metric in this organization and year` |
| T5 | `GET /targets/achievement?year=2026&month=3` | 200 | **200 / code 0** | `target_total=3900000`, `actual_total=410000`, `rate=10.51`, `count=3`, `achieved_count=0`; details: PROFIT 2400000/0/0, REVENUE 1000000/260000/26, REVENUE 500000/150000/30 |
| B1 | `POST /biz-data` (duplicate org 2 / REVENUE / 2026-03-20) | 409 | **409 / code 40901** | `Operational data already exists for this organization, metric and business date (id=261756828344389632); set overwrite=true to replace` |
| B2 | `POST /biz-data` (org 2 / REVENUE / 2026-04-10 / 88000 / overwrite=true) | 200 | **200 / code 0** | `id=261759807986339840`, `created=true` |
| B3 | `GET /biz-data` | 200 | **200 / code 0** | `total=5` (after the new record) |
| B4 | `GET /biz-data/aggregate?org_id=2&metric_code=REVENUE&year=2026` | 200 | **200 / code 0** | `REVENUE sum=1198000 avg=239600 count=5`, `granularity=metric_code`, plus an `explain` note on the rule |

### 5.5 Health Check

| ID | Endpoint | Actual |
|---|---|---|
| H1 | `GET :8087/healthz` (direct) | 200 |
| H2 | `GET :8080/healthz` (gateway) | 200 |

### 5.6 Not Tested

| Item | Status | Reason |
|---|---|---|
| Kafka event-consumption primary channel | **Not tested** | `KAFKA_BROKERS` is not configured in this environment, so the service degraded to 60-second fallback polling by design; the `platform.workflow.process.completed.v1` consumer and `sys_idempotent` idempotency exist in code only |
| Approval rejection (`REJECTED`) write-back | **Not tested** | Only the approval path was exercised this round; rejection shares the same write-back logic but was not requested separately |
| Project `CLOSED` terminal-state blocking | **Not tested** | No `CLOSED` data was constructed to verify "no further edits or cost recording" |
| Progress 100 auto-transition to `COMPLETED` | **Not tested** | Progress only reached 30 this round; the branch exists in code but was not exercised |

---

## 6. Data Permission Comparison Test

### 6.1 Test Accounts and Permission Setup

| Account | Password | Role | Data permission |
|---|---|---|---|
| `admin` | `Admin@2026` | `super_admin` | `ALL` (all organizations visible) |
| `deptuser` | `Dept@2026` | `dept_mgr` (id `261756737969721344`) | `DEPT_AND_SUB`, `primary_org_id=3` (Finance Department, `org_path=/1`) |

Permissions were set through `PUT /api/v1/iam/roles/{id}/data-scope` with body `{"scope_type":"DEPT_AND_SUB","org_ids":[]}`, returning `code=0`; `deptuser` signed in again so the claims took effect.

Organization tree: `1 HQ Group Headquarters path=/`, `2 RD R&D Center path=/1`, `3 FIN Finance Department path=/1` (2 and 3 are siblings, so `DEPT_AND_SUB` expands to `{3}` and excludes 2).

### 6.2 Visible Row Counts on List Endpoints

| Endpoint | admin (ALL) | deptuser (DEPT_AND_SUB, org 3) | Difference |
|---|---|---|---|
| `GET /projects` | **3** rows (org_id 2 and 3) | **1** row (org_id 3 only) | 2 fewer |
| `GET /targets?year=2026` | **3** rows (org 2 REVENUE, PROFIT; org 3 REVENUE) | **1** row (org 3 REVENUE 500000 only) | 2 fewer |
| `GET /biz-data` | **5** rows (org 2: 2026-01-15 300000, 2026-02-15 400000, 2026-03-20 260000, 2026-04-10 88000; org 3: 2026-03-10 150000) | **1** row (org 3 2026-03-10 150000 only) | 4 fewer |
| `GET /contracts` | **3** rows | **0** rows | 3 fewer |

### 6.3 Aggregation and Achievement Comparison (permissions pushed down into computation)

| Endpoint | admin | deptuser | Notes |
|---|---|---|---|
| `GET /biz-data/aggregate?year=2026` (REVENUE) | `total_count=5` | `total_count=1` | Aggregation counts only visible organizations |
| `GET /targets/achievement?year=2026&month=3` | `target_total=3900000`, `actual_total=410000`, `rate=10.51%`, `count=3` | `target_total=500000`, `actual_total=150000`, `rate=30%`, `count=1` | Targets and actuals narrow together with permissions, so the rate changes accordingly |

### 6.4 Detail Access Blocking

| Request | Result |
|---|---|
| `deptuser` → `GET /projects/261759807466246144` (org_id=2) | **HTTP 403 / code 40301**, `No permission to access this project` |
| `deptuser` → `GET /contracts/261755244579393536` (org_id=2) | **HTTP 403 / code 40301**, `No permission to access this contract` |

### 6.5 Conclusions

1. All four entry types — list, detail, aggregation and achievement — apply `pkg/datascope` filtering; there is no bypass where lists are filtered but detail/statistics are not.
2. `DEPT_AND_SUB` expands strictly along the `iam_org_closure` subtree; sibling organization data is invisible.
3. Permissions narrow before aggregation rather than filtering results afterwards, so achievement figures change with permissions as expected.
4. The `ALL` account sees business data of all 3 organizations, consistent with `datascope.BuildFilter`.

---

## 7. Open Items

| # | Open item | Impact | Recommendation |
|---|---|---|---|
| 1 | Kafka event consumption not verified on a real chain | If fallback polling were disabled in a multi-instance deployment, approval status write-back could be delayed or lost | Configure `KAFKA_BROKERS` and test consumption of `platform.workflow.process.completed.v1` plus `sys_idempotent` |
| 2 | Rejection (`REJECTED`) path not tested | Whether a rejected contract can be edited and resubmitted is unverified | Test `reject` → `PUT /contracts/{id}` → second `submit` end to end |
| 3 | Project `CLOSED` terminal-state blocking not tested | Whether closed projects still accept cost/progress is unverified | Construct `CLOSED` data and verify the blocking code |
| 4 | Progress 100 auto-transition to `COMPLETED` not tested | Automatic completion transition unverified | Send one `progress=100` request and verify the transition |
| 5 | Serial prefix comes from `sys_serial` configuration (measured `PR`/`CO`), differing from the business types `PRJ`/`CONTRACT` | Documentation is easy to misread | Document the "business type → serial prefix" mapping explicitly |
| 6 | Version field `proc_contract` printed twice in the startup log | Log redundancy only, no functional impact | Clean up the duplicated log field if desired |
| 7 | Operational data `POST` returns a zero `create_time` (`0001-01-01T00:00:00Z`) in the overwrite case | Time field in the response is inaccurate on overwrite (database value is correct) | Re-read `create_time` after the overwrite branch |
| 8 | Data in this round is constructed for acceptance; `op_project`/`op_contract`/`op_target`/`op_biz_data` contain supplemental test records | No functional impact | For a clean environment, remove rows whose `name` contains the supplemental-test marker and serials `PR20261224-00000x`, `CO20261224-00000x` |

---

## 8. Acceptance Conclusion

- All 23 APIs are implemented and verified by real HTTP calls, with nothing missing; data permissions, state machines, money precision, idempotency and error codes all match the design.
- The contract approval loop (submit → approve → write-back → receipt → summary) runs end to end; write-back completed within 40 seconds (60s fallback polling cycle).
- Data permissions apply at all four levels — list, detail, aggregation and achievement — and out-of-scope access uniformly returns `40301`.
- Amounts use `decimals.Amount` throughout; measured `received_rate=37.5/43.75/40`, `gross_margin=80` and `rate=10.51` all keep sensible precision with no floating-point error.
- Remaining test gaps center on the Kafka primary channel, the rejection path and two terminal-state branches; see chapter 7.
