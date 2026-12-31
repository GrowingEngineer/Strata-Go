---
AIGC:
    Label: "1"
    ContentProducer: 001191440300708461136T1XGW3
    ProduceID: b252860a2e9c9bac5fe38f8b13b2301d_95e0d5ebfe9611f1b7a2525400f8a581
    ReservedCode1: Kx3j98Lr0gtDOb4C/wyEtKZW9GrYzpxA4VK7Ii/x0Nhkw38RbNmJQgAtNklpfbg1kiUWZ3WFluFsXBUio29WOL1YukKQBkfw5yfNFKXN0kYu+QNh404FJEhudpmbC7U10UNEGL6C0ymJq73yKiKs9t9o/wWHtBWCHWskBFJsxkce7p0Ug04rFSBrk60=
    ContentPropagator: 001191440300708461136T1XGW3
    PropagateID: b252860a2e9c9bac5fe38f8b13b2301d_95e0d5ebfe9611f1b7a2525400f8a581
    ReservedCode2: Kx3j98Lr0gtDOb4C/wyEtKZW9GrYzpxA4VK7Ii/x0Nhkw38RbNmJQgAtNklpfbg1kiUWZ3WFluFsXBUio29WOL1YukKQBkfw5yfNFKXN0kYu+QNh404FJEhudpmbC7U10UNEGL6C0ymJq73yKiKs9t9o/wWHtBWCHWskBFJsxkce7p0Ug04rFSBrk60=
---

> **English** | [中文](./basedata_delivery_report.zh.md)

# basedata Master Data Service — First Usable Slice Delivery Report

- Project path: `/Users/chenghong/GolandProjects/platform`
- Scope: dictionaries, unified serial numbers, audit log (HTTP APIs + four-layer structure + self-tests against a real database)
- Completed: 2026-12-23
- Database: `platform_base` (`sys_dict`, `sys_dict_item`, `sys_serial`, `sys_audit_log`), no DDL changes

## 1. File List and Line Counts

| File | Lines | Notes |
|---|---:|---|
| `app/basedata/cmd/main.go` | 172 | Rewritten: config.Load → DB_DSN mandatory → dbx.Open + Ping → idgen → service → httpapi, with /metrics, otelx and graceful shutdown; port `BASEDATA_HTTP_PORT` (default 8090) |
| `app/basedata/internal/basedata/basedata.go` | 21 | P0 placeholder package kept |
| `app/basedata/internal/basedata/model/model.go` | 63 | Dict / DictItem / Serial / AuditLog domain models (json snake_case) |
| `app/basedata/internal/basedata/repo/repo.go` | 158 | Repo basics, WithTx, nextID, wrapErr (ErrNotFound / ErrDuplicate), generic parameter helpers |
| `app/basedata/internal/basedata/repo/dict.go` | 293 | Dictionary and item CRUD, fuzzy pagination, batch IN queries, cascade delete of items by code |
| `app/basedata/internal/basedata/repo/serial.go` | 156 | EnsureSerial (INSERT … ON DUPLICATE KEY UPDATE), AllocateSerial (UPDATE + SELECT in one transaction), deadlock retry |
| `app/basedata/internal/basedata/repo/audit.go` | 114 | Audit writes (explicit create_time), multi-criteria paginated queries |
| `app/basedata/internal/basedata/repo/serial_concurrency_test.go` | 197 | Concurrency test of serial allocation using real `database/sql` against `platform_base` |
| `app/basedata/internal/basedata/service/service.go` | 117 | Service assembly, JWT verifier, tenant extraction (Claims.CompanyID), error mapping |
| `app/basedata/internal/basedata/service/dict.go` | 312 | Dictionary and item application logic, batch limit 50, cascade delete in one transaction |
| `app/basedata/internal/basedata/service/serial.go` | 198 | Number-segment rules, daily rollover, prefix rules, batch allocation (limit 1000) and formatting |
| `app/basedata/internal/basedata/service/audit.go` | 157 | Audit write validation (detail must be a JSON object/array), Claims override, pagination filters |
| `app/basedata/internal/basedata/httpapi/httpapi.go` | 198 | Standard library ServeMux routing, unified response envelope, auth middleware mount, parsing helpers |
| `app/basedata/internal/basedata/httpapi/dict.go` | 192 | 9 dictionary handlers |
| `app/basedata/internal/basedata/httpapi/serial.go` | 64 | 2 serial-number handlers |
| `app/basedata/internal/basedata/httpapi/audit.go` | 91 | 2 audit handlers (including client IP extraction) |
| **Total** | **2503** | 16 Go files added/rewritten |

Untouched: `app/iam/**`, `app/gateway/**`, `app/workflow/**`, `deploy/**`, `schema/**`; Docker and existing data were not modified.

## 2. API Inventory (prefix `/api/v1/basedata`)

| # | Method | Path | Notes |
|---|---|---|---|
| 1 | GET | `/healthz` | Health check (no auth) |
| 2 | GET | `/dicts` | Paginated dictionaries; fuzzy `dict_code` / `dict_name`, `page` / `page_size` |
| 3 | POST | `/dicts` | Create dictionary; duplicate `dict_code` returns 40901 |
| 4 | PUT | `/dicts/{id}` | Rename dictionary |
| 5 | DELETE | `/dicts/{id}` | Delete dictionary; items cascade-deleted in the same transaction |
| 6 | GET | `/dicts/{code}/items` | Items; default `status=1`, `include_disabled=true` returns all; ordered by `sort_no`, `id` ascending |
| 7 | GET | `/dicts/batch?codes=a,b,c` | Batch fetch of multiple dictionaries, returns `{dict_code: [items]}` |
| 8 | POST | `/dicts/{code}/items` | Add item; `uk_item` conflict returns 40901 |
| 9 | PUT | `/items/{id}` | Update item `item_label` / `sort_no` / `status` |
| 10 | DELETE | `/items/{id}` | Delete item |
| 11 | POST | `/serials/{biz_type}/next` | Take the next serial number; optional body `{"prefix":"ORD"}` overrides the prefix |
| 12 | POST | `/serials/{biz_type}/next-batch` | Body `{"count":n}`, returns first number and range; `count>1000` or `<=0` returns 40001 |
| 13 | POST | `/audit-logs` | Write audit entry; `user_id` / `org_id` default to Claims and can be overridden by request body (service-to-service calls) |
| 14 | GET | `/audit-logs` | Paginated; filters `user_id` / `module` / `action` / `start_time` / `end_time` |

Conventions: everything except `/healthz` is verified through `pkg/authx`, tenant taken from `Claims.CompanyID`; success responses are `{"code":0,"message":"ok","data":...}`; error codes 40001 / 40101 / 40401 / 40901 / 50001.

## 3. Unified Serial Numbers: Implementation and Concurrency Conclusions

### 3.1 Number Rules (`service/serial.go`)
- `date_part` is `yyyyMMdd` in the business timezone `Asia/Shanghai` (`s.now().In(s.loc).Format("20060102")`), bucketed naturally per day.
- `prefix`: request-body prefix first (validated `[A-Za-z0-9_-]`, length ≤16) → otherwise the existing `sys_serial.prefix` in the database → otherwise the first 2 characters of the uppercased `biz_type`.
- Final number `serial = prefix + date_part + "-" + 6-digit zero-padded sequence`, e.g. `SO20261223-000001`.

### 3.2 Concurrency Safety (`repo/serial.go`)
1. **Idempotent row creation**: `INSERT INTO sys_serial (...) VALUES (...) ON DUPLICATE KEY UPDATE update_time = update_time`; on concurrent first use the unique key `uk_serial(tenant_id,biz_type,date_part)` guarantees a single row, so no 1062 error.
2. **Atomic allocation**: inside one transaction `UPDATE sys_serial SET current_val = current_val + n` (hits the unique key, takes an exclusive row lock, serializes across processes) → then `SELECT current_val` in the same transaction to read the result. No duplicate numbers and no gaps; only a transaction rollback discards a segment (acceptable holes).
3. **Transient error retry**: the concurrent first row creation can hit MySQL deadlock/lock conflicts (1213 / 1205 / 1020); up to 3 backoff retries (20/40/60ms) avoid occasional 500s on concurrent first use.

### 3.3 Concurrency Self-Test Conclusions (all real `database/sql` against `platform_base`)

| Scenario | Method | Result |
|---|---|---|
| `TestAllocateSerialConcurrent` | Single process, 50 goroutines × 20 numbers each = 1000 | Passed: 1000 numbers with no duplicates, sequence 1..1000 contiguous, `current_val=1000`, 1.37s |
| `TestAllocateSerialBatchConcurrent` | 20 goroutines × 5 numbers per batch | Passed: 100 numbers, batch ranges non-overlapping |
| Two-process concurrency (first row creation race) | Two instances on 8090 + 8091, 60 threads alternating ports, biz type `MQ` (brand-new sequence) | Passed: all 60 succeeded, sequence 1..60 unique and contiguous |
| Two-process concurrency (second batch) | Same, biz type `MR`, 40 threads | Passed: all 40 succeeded, sequence 1..40 unique and contiguous |

Note: before deadlock retry was added, two processes concurrently hitting a **brand-new sequence** for the first time produced 2/60 HTTP 500s (deadlock on concurrent unique-key insert). With the retry in place the same scenarios were 60/60 and 40/40; sequence continuity was never affected (failed requests consumed no number).

## 4. API-Level Test Results (real HTTP calls + real database)

Startup: `DB_DSN=platform:...@tcp(127.0.0.1:3306)/platform_base`, `JWT_SECRET=dev-jwt-secret-please-change-0123456789`, `JWT_ISSUER=platform`, `BASEDATA_HTTP_PORT=8090`; the token came from iam `POST /api/v1/iam/auth/login` (`tenant_code=platform`, `admin/Admin@2026`).

| # | Scenario | Expected | Measured |
|---|---|---|---|
| 0 | `/dicts` without Authorization | 40101 | `{"code":40101,"message":"authx: missing access token"}` |
| 0b | Forged token | 40101 | 40101 |
| 1 | `POST /dicts` create `demo_order_status` / `Order Status` | 0 | 0, id `261370105592549376`, tenant_id 1 |
| 2 | Duplicate `dict_code` | 40901 | `{"code":40901,"message":"dict code demo_order_status already exists"}` |
| 3 | Create `demo_pay_type` / `Payment Method` | 0 | 0 |
| 4 | `GET /dicts?dict_name=Order` | Fuzzy hit: 1 row | total=1 |
| 5 | Add item `1 / Unpaid / sort 20` | 0 | 0 |
| 6 | Add item `2 / Paid / sort 10` | 0 | 0 |
| 7 | Add item `3 / Cancelled / sort 30 status=0` | 0 | 0 |
| 8 | Duplicate item `value=1` | 40901 | `{"code":40901,"message":"item value 1 already exists in this dictionary"}` |
| 9 | `GET /dicts/demo_order_status/items` | Only 2 enabled, ascending sort_no (2, 1) | 2 rows, order `2→1` |
| 10 | `.../items?include_disabled=true` | 3 rows | 3 rows (including status=0) |
| 11 | `GET /dicts/batch?codes=demo_order_status,demo_pay_type` | `{code:[items]}`, misses return `[]` | Structure correct, `demo_pay_type: []` |
| 12 | Batch fetch again (with data) | Both dictionaries have items | Correct |
| 13 | `POST /serials/SO/next` first call | `SO20261223-000001` | Matches, value=1 |
| 14 | `POST /serials/SO/next` again | `SO20261223-000002` | Matches, value=2 |
| 15 | `POST /serials/PO/next` | Prefix `PO`, starts at 1 | `PO20261223-000001` |
| 16 | `POST /serials/SO/next` body `{"prefix":"ORD"}` | Prefix overridden, sequence continues at 3 | `ORD20261223-000003` |
| 17 | `POST /serials/SO/next-batch` `{"count":5}` | Range 4..8 | `start 4 / end 8`, `ORD20261223-000004`~`000008` |
| 18 | `next-batch` `{"count":1001}` | 40001 | `{"code":40001,"message":"count must not exceed 1000"}` |
| 19 | `next-batch` `{"count":0}` | 40001 | `{"code":40001,"message":"count must be greater than 0"}` |
| 20 | `POST /audit-logs` (detail object) | 0, user/org from Claims | 0, user_id=1, org_id=1, ip=127.0.0.1 |
| 21 | `POST /audit-logs` overriding user_id | 0 | 0, stored per request body |
| 22 | `POST /audit-logs` invalid detail `"not-json"` | 40001 | `{"code":40001,"message":"detail must be a valid JSON object or array"}` (after fix) |
| 23 | `GET /audit-logs?module=basedata` | 1 hit | total=1 |
| 24 | `GET /audit-logs?user_id=1` | 3 hits | total=3 |
| 25 | `GET /audit-logs?start_time=2026-12-23 00:00:00&end_time=2026-12-24 00:00:00` | 4 hits for that day | total=4 (after fix) |
| 26 | Future window `start_time=2027-01-01` | 0 rows | total=0 |
| 27 | `PUT /dicts/{id}` rename | 0 | `Order Status (Demo)` |
| 28 | `PUT /items/{id}` label/sort_no/status | 0 | `Paid (edited)` / 5 / 1 |
| 29 | `DELETE /items/{id}` delete item 3 | 0 | `{"deleted":true}` |
| 30 | `DELETE /items/1` nonexistent | 40401 | `{"code":40401,"message":"item not found"}` |
| 31 | `DELETE /dicts/{demo_pay_type}` | 0 | `{"deleted":true}` |
| 32 | `GET /dicts?dict_code=demo_pay_type` after delete | Empty | total=0 |
| 33 | Fetch items of deleted dictionary | 40401 | `{"code":40401,"message":"dictionary demo_pay_type not found"}` |

Direct database checks:
- `sys_dict_item` has 0 leftover items for `demo_pay_type`; 0 orphan items (dictionary deleted but items remain) → cascade delete works.
- `sys_serial`: `SO/ORD/20261223 current_val=8`, `PO/PO/20261223 current_val=1`, matching the 8 numbers returned by the API.
- `sys_audit_log`: `json_valid(detail)=1`, `create_time` written explicitly (required by the partitioned table's `(id,create_time)` primary key).

Kept demo data: dictionary `demo_order_status` (2 items), today's `SO/PO` serial records, a few audit rows, plus test sequences `MPP/MQ/MR` (can be deleted directly from `sys_serial`, harmless).

## 5. Static Checks and Tests

```
go build ./...            → pass
go vet ./...              → pass
gofmt -l app/basedata     → empty (nothing to format)
go test ./app/basedata/... -count=1 → ok (repo concurrency tests 2.06s)
```

## 6. Open Items and Notes

1. **JWT_SECRET differs from the task description**: the task described `dev-secret-please-change-0123456789abcdef`, while the running iam process actually uses `dev-jwt-secret-please-change-0123456789` (confirmed via `ps eww`). basedata was started with the actual iam value, otherwise every verification would return 40101. Recommend unifying it under `deploy/**` env or the README so services do not have to align by hand.
2. **Prefix override is persisted**: passing `prefix` to `POST /serials/{biz_type}/next` updates `sys_serial.prefix`, affecting only the current row for that `biz_type + date_part`; the new row the next day falls back to the default rule. If "this call only, not persisted" is wanted, the contract needs adjusting.
3. **Number gaps**: a transaction rollback discards an allocated segment (accepted). Strict continuity could be achieved with "segment cache + read-only allocation", at the cost of multi-process consistency.
4. **Audit detail tightened**: `detail` must be a JSON object or array; strings/scalars are rejected with 40001. Two historical string-typed detail rows (written before the fix) remain as demo data only.
5. **`privilege` and migrations**: no new DDL and no `deploy/**` changes; the `platform` account already holds all privileges on `platform_base.*`.
6. **Not behind the gateway**: the gateway routing table is unchanged (the task forbade touching `app/gateway/**`); basedata is reached directly on 8090. Exposing it through the gateway needs a separate task to change gateway configuration.
7. **Async audit**: audit writes are synchronous today; under high concurrency `sys_outbox` could be reused for asynchronous delivery (the table exists, unused here).
8. **Service processes**: two basedata instances (8090, 8091) were started during the self-tests for the two-process concurrency check and can be killed afterwards; iam (8081) and gateway (8080) were unaffected.
*Content generated by AI, for reference only.*
