> **English** | [中文](./finance_delivery_report.zh.md)

# platform / app/finance Delivery Report

- Scope: `app/finance` (finance service, port 8084) of `/Users/chenghong/GolandProjects/platform`
- Report date: 2026-12-24
- Acceptance method: full static checks + real end-to-end HTTP testing through the gateway (8080)
- Conclusion: **build, static checks and unit tests all green; nine flows — accounts / periods / vouchers / trial balance / expenses / budgets / invoices / payments — passed real testing, and the return codes of key error branches match the business conventions.**

---

## 1. Scope Completed

The finance service implements the full finance loop "accounts → periods → vouchers → trial balance → expenses/budgets/invoices/payments → reports". This round completed the HTTP layer and process assembly on top of the existing model, repo and service layers:

1. **HTTP layer completed**: added the invoice `invoice.go` and payment `payment.go` handler files and fixed type references and missing imports in `budget.go`, taking the `httpapi` package from compile failure to passing.
2. **Process assembly checked**: `cmd/main.go` fully wires `FINANCE_HTTP_PORT` (default 8084), `DB_DSN`, mandatory `JWT_SECRET`, `GATEWAY_BASE_URL`, process codes `fin_expense` / `fin_payment`, optional `KAFKA_BROKERS` event consumption, the 60-second fallback polling when Kafka is not configured, OTel and graceful shutdown (`ShutdownTimeout`).
3. **Background sync authentication fixed**: service tokens are not iam sessions and fail the gateway's Redis session check (40101), so the fallback polling now prefers `WORKFLOW_DIRECT_URL` to call workflow directly and falls back to the gateway only when not injected.
4. **Additional unit tests**: added tests for `httpapi` helper functions and for the service polling status mapping, which together with the existing model tests cover voucher balance, the four budget states, amount equality, pagination and time-parameter parsing.
5. **End-to-end acceptance**: started an 8084 instance locally and ran the full chain through the 8080 gateway, including 7 error branches.

---

## 2. File List and Line Counts

### 2.1 HTTP Layer (`app/finance/internal/finance/httpapi/`)

| File | Lines | Notes |
|---|---|---|
| `httpapi.go` | 235 | Route registration (38 endpoints), JWT middleware, unified envelope and shared helpers |
| `account.go` | 95 | Account tree query, create/update account |
| `period.go` | 113 | Period list, initialize, close, reopen |
| `voucher.go` | 182 | Voucher create/update/post/void/detail/list |
| `report.go` | 39 | Trial balance report (with `with_opening` opening balance option) |
| `expense.go` | 210 | Expense create/update/submit/withdraw/detail/list/generate voucher |
| `budget.go` | 179 | Budget list/create/update/execution details/release/consume |
| `invoice.go` | 87 | New: invoice registration, paginated query, verification |
| `payment.go` | 86 | New: payment create, paginated query, submit for approval, complete payment |
| `helpers_test.go` | 91 | New: unit tests for `pageReq` / `timeRange` / `queryInt` / `bearerToken` |

### 2.2 Service and Assembly Layer

| File | Lines | Notes |
|---|---|---|
| `cmd/main.go` | 225 | Port/DSN/JWT/Gateway/process codes/optional Kafka assembly, `SetWorkflowDirect` injection, graceful shutdown |
| `service/service.go` | 216 | Option constants, `DefaultWorkflowDirectURL`, identity parsing |
| `service/consumer.go` | 353 | Event consumption + 60-second fallback polling; `syncOne` prefers direct workflow calls |
| `service/consumer_test.go` | 46 | New: workflow status mapping, missing token, invalid instance skipped |
| `service/{account,period,voucher,expense,budget,invoice,payment,report,deps}.go` | 2342 | Business logic (not rewritten this round; wired by exported signatures) |
| `model/model.go` + `model_test.go` | 529 | Domain models and existing unit tests |
| `repo/*.go` (9 files) | 1715 | Data access layer |

finance module total: 6,985 lines.

---

## 3. API Inventory

Prefix `/api/v1/finance`; everything except `/healthz` requires `Authorization: Bearer <JWT>`; amount fields are always JSON **strings** (`decimals.Amount`).

| Group | Method and path | Notes |
|---|---|---|
| Health | `GET /healthz` | Public liveness probe |
| Accounts | `GET /accounts/tree`, `POST /accounts`, `PUT /accounts/{id}` | Account tree, create, update |
| Periods | `GET /periods`, `POST /periods`, `POST /periods/{year}/{month}/close`, `POST /periods/{year}/{month}/reopen` | Period query, initialize, close, reopen |
| Vouchers | `POST /vouchers`, `GET /vouchers`, `GET /vouchers/{id}`, `PUT /vouchers/{id}`, `POST /vouchers/{id}/post`, `POST /vouchers/{id}/void` | Create, list, detail, update, post, void |
| Reports | `GET /reports/trial-balance` | Trial balance (`with_opening=true` includes opening balances) |
| Expenses | `POST /expenses`, `GET /expenses`, `GET /expenses/{id}`, `PUT /expenses/{id}`, `POST /expenses/{id}/submit`, `POST /expenses/{id}/cancel`, `POST /expenses/{id}/voucher` | Create, list, detail, update, submit, withdraw, generate voucher |
| Budgets | `GET /budgets`, `POST /budgets`, `PUT /budgets/{id}`, `GET /budgets/{id}/execs`, `POST /budgets/{id}/release`, `POST /budgets/{id}/consume` | Budget CRUD, execution details, release, consume |
| Invoices | `POST /invoices`, `GET /invoices`, `POST /invoices/{id}/verify` | Register, query, verify |
| Payments | `POST /payments`, `GET /payments`, `POST /payments/{id}/submit`, `POST /payments/{id}/pay` | Create, query, submit for approval, complete payment |

---

## 4. Test Results

### 4.1 Static Acceptance

| Check | Command | Result |
|---|---|---|
| Whole-repo build | `go build ./...` | Passed (`BUILD_OK`) |
| Static analysis | `go vet ./...` | No warnings |
| Format | `gofmt -l app pkg` | Empty output |
| Unit tests | `go test ./...` | All 10 packages with tests `ok` (finance httpapi / model / service all passed) |

### 4.2 Basic Accounting Flow

| No. | Scenario | Request | Result summary |
|---|---|---|---|
| A1 | Create parent accounts | `POST /accounts` ×5 (1001/2241/2221/6602/1403) | 200 / code=0 |
| A2 | Create leaf accounts | `POST /accounts` ×9 (100201, 224101, 222101, 660201~660204, 660299, 140301) | 200 / code=0 |
| A3 | Account tree | `GET /accounts/tree` | 200 / code=0, 5 parents + 9 leaves |
| A4 | Initialize periods | `POST /periods` (2026) | 200 / code=0, all 12 months `OPEN` |
| B1 | Create voucher V1 | `POST /vouchers` | 200 / code=0, `VO20261224-000001-202612`, debit 872 / credit 872, `DRAFT` |
| B2 | Create voucher V2 | `POST /vouchers` | 200 / code=0, `VO20261224-000002-202612`, debit 500 / credit 500, `DRAFT` |
| B3 | Post V1, V2 | `POST /vouchers/{id}/post` | 200 / code=0, status `POSTED` |
| B4 | Trial balance | `GET /reports/trial-balance?year=2026&month=12` | 200 / code=0, debit 872 = credit 872, `balanced=true` |
| B5 | Void V2 | `POST /vouchers/{id}/void` | 200 / code=0, status `VOID`; balance still 872/872 |

### 4.3 Error Branches

| No. | Scenario | Expected | Actual |
|---|---|---|---|
| C1 | Unbalanced (debit 100 / credit 99) | 400 / 40001 | **400 / 40001** "Debit and credit do not balance: debit total 100.00, credit total 99.00" |
| C2 | Post an already POSTED voucher | 412 / 41201 | **412 / 41201** "Voucher already posted; duplicate posting forbidden" |
| C3 | Create a voucher after closing 2026-10 | Rejected | Close 200 / code=0 → create voucher **409 / 40901** "Accounting period closed; adding or modifying vouchers forbidden" |
| C4 | Reopen without `reason` | 400 / 40001 | **400 / 40001**; with reason supplied, reopen 200 / code=0 |
| C5 | Post to a non-leaf account | 400 / 40001 | **400 / 40001** |

### 4.4 Expense / Budget Flow

| No. | Scenario | Result summary |
|---|---|---|
| D1 | Create budget (2026 / 660201 / 5000) | 200 / code=0, `total=5000 used=0 frozen=0 version=1` |
| D2 | Manual consume with no frozen amount | **412 / 41201** "Insufficient frozen budget; cannot convert to used" |
| D3 | Manual release with no frozen amount | **412 / 41201** "Insufficient frozen budget; release failed" |
| D4 | Budget optimistic lock | Updating total with stale `version=1` → **409 / 40901** "Budget was modified by someone else; refresh and retry" |
| D5 | Create expense (items 800+400) | 200 / code=0, `EX20261224-000001`, `total_amount=1200`, `DRAFT`, budget frozen 1200 |
| D6 | Item total mismatch (total 1000 / items 900) | **400 / 40001** "Expense total does not match item sum: total 1000.00, items 900.00" |
| D7 | Insufficient available budget | **400 / 40001** "Insufficient available budget: budget … available 100.00, requested 500.00" |
| D8 | Submit expense | 200 / code=0, `RUNNING`, `process_inst_id=261737973723172864` |
| D9 | Approval todo | Todo `node_key=n1` "Finance Approval", `status=PENDING`; `POST /workflow/tasks/{id}/approve` → 200 / code=0 |
| D10 | Status write-back | Fallback polling log `scanned=1 updated=1`, expense status `APPROVED` |
| D11 | Generate expense voucher | 200 / code=0, `VO20261224-000003-202612`, debit 1200 / credit 1200, `DRAFT` |
| D12 | Generate voucher again | **412 / 41201** "A voucher was already generated for this expense; duplicates forbidden" |
| D13 | Frozen budget converted to used | Budget `total=8000 used=1200 frozen=0 version=4` (whole frozen amount moved to used) |

### 4.5 Invoice and Payment Flow

| No. | Scenario | Result summary |
|---|---|---|
| E1 | Register invoice | 200 / code=0, `INV20261224001`, amount 800, tax 72, `UNVERIFIED` |
| E2 | Query invoices | 200 / code=0, 1 row, amount string `800` |
| E3 | Verify invoice | 200 / code=0, `verify_status=PASSED` |
| E4 | Duplicate invoice number | **409 / 40901** "Invoice number already exists: INV20261224001" |
| F1 | Create payment | 200 / code=0, `PA20261224-000001`, amount 1200, `DRAFT` |
| F2 | Submit payment | 200 / code=0, `RUNNING`, `process_inst_id=261741353958903808` |
| F3 | Approve | 200 / code=0 (`fin_payment` single-level approval) |
| F4 | Status write-back | `APPROVED` after polling write-back |
| F5 | Complete payment | 200 / code=0, `status=PAID`, `voucher_id=261741647950254080` |

### 4.6 Summary Recalculation

| No. | Scenario | Result |
|---|---|---|
| G1 | Post expense voucher (1200) and payment voucher (1200) | Both 200 / code=0 → `POSTED` |
| G2 | Trial balance after posting | 200 / code=0, debit **3272** = credit **3272**, `balanced=true` |
| G3 | Balances per account | 100201 credit 2072; 222101 debit 72; 224101 debit 1200 / credit 1200; 660201 debit 1600; 660202 debit 400 |

Account balances match the expected entry structure "expense hits expense and input tax; payment clears other payables and credits bank deposit", self-balancing in both directions.

---

## 5. Open Items and Notes

1. **Invoices and payments lack detail endpoints**: only list and action endpoints exist, and the service layer has no `GetInvoice` / `GetPayment`. If the front end needs single-record detail, add `GET /invoices/{id}`, `GET /payments/{id}` and the matching service methods (not extended this round per the task list).
2. **Vouchers generated by expenses/payments are `DRAFT`**: they do not enter the trial balance automatically and must be posted via `POST /vouchers/{id}/post`; this round verified balance after posting with that endpoint. Whether to auto-post is a product decision and was not changed unilaterally.
3. **Background sync goes direct**: fallback polling and event consumption use service-token signatures, not iam sessions, and cannot pass the gateway's Redis session check (measured 40101 "Session expired"). They now prefer `WORKFLOW_DIRECT_URL` (default `http://127.0.0.1:8082`) to call workflow directly; that address must be reachable in deployment.
4. **Degraded path without Kafka**: when `KAFKA_BROKERS` is not configured the service logs "event consumption disabled" and enables 60-second polling (`FINANCE_POLL_INTERVAL_SECONDS` tunable); this acceptance round ran in that mode.
5. **Process definitions are acceptance scaffolding**: `fin_expense` (id 261737671401934848) and `fin_payment` (id 261737671485820928) are single-level approval definitions created and published through the workflow API during this round; production should rebuild them with real approval nodes.
6. **Data environment**: acceptance data was written to the local `biz_finance` database (December 2026 period, 10 accounts, 3 valid vouchers, 1 expense, 1 payment, 1 invoice, 2 budgets) and left in place for review; no containers were restarted or rebuilt.
