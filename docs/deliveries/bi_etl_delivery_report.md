> **English** | [中文](./bi_etl_delivery_report.zh.md)

# Batch 6 Delivery Report: BI Service (8088) + ETL Service (8089)

- Project root: `/Users/chenghong/GolandProjects/platform`
- Go module: `platform`
- Delivery date: 2026-12-24
- Data warehouse: ClickHouse 24.3.18 (container `platform-clickhouse`, 127.0.0.1:9000 native / 127.0.0.1:8123 HTTP, user `default`, no password)
- Metadata database: MySQL 127.0.0.1:3306 (database `biz_bi`)
- Service ports: BI 8088, ETL 8089, exposed through gateway (8080) under `/api/v1/bi` and `/api/v1/etl`

---

## 1. Added / Modified Files and Line Counts

### 1. BI Service (3,084 lines of Go in total)

| File | Lines | Responsibility |
| --- | --- | --- |
| `app/bi/cmd/main.go` | 194 | Process entry: config loading, MySQL/ClickHouse wiring, route registration, graceful exit |
| `app/bi/internal/bi/bi.go` | 21 | Package-level version and metadata |
| `app/bi/internal/bi/model/model.go` | 366 | Metric definition/dashboard/panel models, parameter validation, layout encode/decode, query parameter normalization |
| `app/bi/internal/bi/model/model_test.go` | 132 | Unit tests: code safety checks, metric validation, dashboard validation, layout round-trip |
| `app/bi/internal/bi/repo/repo.go` | 405 | MySQL metadata repository: CRUD for `bi_metric_def`, `bi_dashboard` |
| `app/bi/internal/bi/repo/clickhouse.go` | 369 | ClickHouse queries: detail aggregation, aggregate table queries, series, compare, detail pagination, DSN masking |
| `app/bi/internal/bi/repo/analytics.go` | 75 | MySQL business statistics: project cost, voucher count |
| `app/bi/internal/bi/service/service.go` | 242 | Service wiring, identity parsing, metric allow-list cache, data-permission resolution |
| `app/bi/internal/bi/service/metric.go` | 158 | Metric definition logic (create/update/query/delete, snowflake IDs) |
| `app/bi/internal/bi/service/dashboard.go` | 242 | Dashboard logic and per-panel data fetching for `render` |
| `app/bi/internal/bi/service/query.go` | 327 | Orchestration for query/series/compare/detail/overview |
| `app/bi/internal/bi/httpapi/httpapi.go` | 553 | HTTP layer: response wrapper, JWT middleware, 16 endpoints, strict parameter validation |

### 2. ETL Service (2,110 lines of Go in total)

| File | Lines | Responsibility |
| --- | --- | --- |
| `app/etl/cmd/main.go` | 206 | Process entry: port 8089, `ETL_INTERVAL_SECONDS`, built-in job bootstrap, scheduled dispatch |
| `app/etl/internal/etl/etl.go` | 21 | Package-level version and metadata |
| `app/etl/internal/etl/model/model.go` | 311 | Job definition model, source table allow-list, column name regex, 4 built-in job definitions, amount normalization |
| `app/etl/internal/etl/model/model_test.go` | 141 | Unit tests: allow-list, job validation, built-in jobs, amount normalization, business date parsing |
| `app/etl/internal/etl/repo/mysql.go` | 366 | MySQL job definition CRUD + read-only extraction (allow-listed tables, backticked column names, incremental conditions) |
| `app/etl/internal/etl/repo/clickhouse.go` | 263 | ClickHouse writes: idempotent deduplication, detail batch insert, aggregate rebuild, run log, watermark |
| `app/etl/internal/etl/service/service.go` | 503 | Extraction orchestration: run log, watermark, incremental extraction, `src_table+src_id` idempotency, DAY/MONTH aggregation, scheduling |
| `app/etl/internal/etl/httpapi/httpapi.go` | 299 | HTTP layer: 8 endpoints, unified responses, JWT middleware |

### 3. DDL and Deployment Scripts

| File | Lines | Notes |
| --- | --- | --- |
| `schema/04_bi_clickhouse.sql` | 86 | ClickHouse database `bi` + 4 table DDL |
| `deploy/clickhouse/init/01_bi.sql` | 86 | Container init script identical to the above (runs automatically on first start) |
| `schema/05_bi_mysql.sql` | 64 | MySQL database `biz_bi` + 3 metadata tables `bi_metric_def`, `bi_dashboard`, `etl_job` |

### 4. Gateway and Dependency Changes

| File | Change |
| --- | --- |
| `app/gateway/internal/gateway/routes_config.go` | +11 lines: new `defaultRouteConfigs()` explicitly declaring `bi→8088`, `etl→8089` |
| `app/gateway/internal/gateway/gateway.go` | +9/-2 lines: `buildRoutes()` merges defaults first, then `GATEWAY_ROUTES` env overrides |
| `go.mod` / `go.sum` / `go.work.sum` | Added `github.com/ClickHouse/clickhouse-go/v2 v2.53.0` (19 lines of transitive dependency changes) |

---

## 2. ClickHouse DDL Summary

Database `bi`; all 4 tables were actually created through `docker exec platform-clickhouse clickhouse-client`.

| Table | Engine / partition / sort key | Key columns | Purpose |
| --- | --- | --- | --- |
| `bi_detail` | `MergeTree`, `PARTITION BY toYYYYMM(biz_date)`, `ORDER BY (tenant_id, metric_code, biz_date)` | `tenant_id UInt64`, `org_id UInt64`, `domain LowCardinality(String)`, `metric_code String`, `biz_date Date`, `value Decimal(18,4)`, `dim_json String`, `src_table LowCardinality(String)`, `src_id String`, `etl_time DateTime` | Detail fact table, one row per source document, `src_table+src_id` idempotent |
| `bi_agg` | `ReplacingMergeTree(update_time)`, `PARTITION BY toYYYYMM(stat_date)`, `ORDER BY (tenant_id, metric_code, granularity, stat_date, org_id)` | The above dimensions + `granularity LowCardinality(String)` (DAY/MONTH), `stat_date Date`, `agg_type LowCardinality(String)` (SUM/AVG/COUNT/MAX), `value Decimal(18,4)`, `update_time DateTime` | Pre-aggregate table, recomputed after every ETL extraction |
| `etl_watermark` | `ReplacingMergeTree(update_time)`, `ORDER BY job_code` | `job_code String`, `last_value String`, `update_time DateTime` | Incremental watermark (stores the source table's max id as a string) |
| `etl_run_log` | `MergeTree`, `ORDER BY (job_code, start_time)` | `job_code String`, `run_id String`, `start_time DateTime`, `end_time DateTime`, `status LowCardinality(String)`, `rows_read UInt64`, `rows_written UInt64`, `err_msg String` | Run records |

DDL verification: `SHOW DATABASES` includes `bi`; `SHOW TABLES FROM bi` returns `bi_agg`, `bi_detail`, `etl_run_log`, `etl_watermark` (4 tables). No container restarted.

MySQL metadata verification: `SHOW TABLES FROM biz_bi` returns `bi_dashboard`, `bi_metric_def`, `etl_job` (plus the historical `sys_idempotent`, `sys_outbox`).

---

## 3. API Inventory

### 1. BI Service (prefix `/api/v1/bi`, 16 endpoints + healthz)

| Method | Path | Notes |
| --- | --- | --- |
| GET | `/healthz` | Health check (no auth), returns the `clickhouse` database name |
| POST | `/metrics` | Create metric definition |
| GET | `/metrics` | Metric list (paginated; `domain`, `keyword` filters) |
| GET | `/metrics/{id}` | Metric detail |
| PUT | `/metrics/{id}` | Update metric definition |
| DELETE | `/metrics/{id}` | Delete metric definition (soft delete `status=0`) |
| POST | `/dashboards` | Create dashboard |
| GET | `/dashboards` | Dashboard list |
| GET | `/dashboards/{id}` | Dashboard detail (including parsed layout) |
| PUT | `/dashboards/{id}` | Update dashboard |
| DELETE | `/dashboards/{id}` | Delete dashboard |
| GET | `/dashboards/{id}/render` | Fetch data panel by panel per `layout_json`, returning metric/definition/value for each |
| GET | `/query` | Metric aggregate query (`metric_code`, `start`, `end`, `granularity=day\|month`, `agg=sum\|avg\|count\|max`, `org_id`) |
| GET | `/query/series` | Time-series array (same data as above) |
| GET | `/query/compare` | Period-over-period comparison (`periods=N` equal-length shifted windows) |
| GET | `/query/detail` | Paginated detail (cap 500 rows, ClickHouse query timeout 5 seconds) |
| GET | `/overview` | Home overview: contract amount, project cost, expense amount, payment amount, operating revenue, voucher count |

### 2. ETL Service (prefix `/api/v1/etl`, 8 endpoints + healthz)

| Method | Path | Notes |
| --- | --- | --- |
| GET | `/healthz` | Health check |
| POST | `/jobs` | Create extraction job (allow-listed table + column name validation) |
| GET | `/jobs` | Job list (paginated) |
| GET | `/jobs/{id}` | Job detail |
| PUT | `/jobs/{id}` | Update job |
| POST | `/jobs/{id}/run` | Trigger extraction manually; returns run_id / rows_read / rows_written / watermark |
| GET | `/jobs/runs` | Run records (paginated; `job_code`, `status` filters) |
| GET | `/jobs/{id}/watermark` | Current watermark (`job_code`, `last_value`, `update_time`) |
| GET | `/summary` | Operations summary (job count, detail rows, aggregate rows, latest runs) |

---

## 4. Metric Definitions and ETL Job Definitions

### 1. Metric Definitions

| metric_code | Name | domain | agg | Unit | Definition |
| --- | --- | --- | --- | --- | --- |
| `operation_contract_amount` | Contract Amount | OP | SUM | CNY | Sum of `amount` for non-deleted contracts with `status=APPROVED` in `biz_operation.op_contract` |
| `finance_expense_amount` | Expense Amount | FIN | SUM | CNY | Sum of `total_amount` for non-deleted expense claims with `status=APPROVED` in `biz_finance.fin_expense` |
| `finance_payment_amount` | Payment Amount | FIN | SUM | CNY | Sum of `amount` for payments with `status=PAID` in `biz_finance.fin_payment` |
| `operation_contract_received` | Contract Receipts | OP | SUM | CNY | Sum of `received_amount` for contracts with `status=APPROVED` in `op_contract` (for verifying custom jobs added in batch 6) |
| `REVENUE` | Operating Revenue | OP | SUM | CNY | Sum of `value` for `metric_code=REVENUE` in `biz_operation.op_biz_data`, business date from that table's `biz_date` |

Query definition notes (also disclosed in the API's `caliber` field):
- When `granularity=day|month` and the aggregation dimension combination hits `bi_agg` (`granularity='DAY'|'MONTH'` and `agg_type='SUM'`), the pre-aggregate table is read directly with `FINAL` deduplication;
- Other `agg` values (avg/count/max) or cross-granularity recalculation fall back to real-time aggregation over `bi_detail`;
- Every query forces a `tenant_id` filter; the org dimension is limited to the `orgSet` expanded by `pkg/datascope` (`ALL`/`COMPANY` pass, others by dataset).

### 2. Built-in ETL Jobs (written idempotently to `biz_bi.etl_job` at startup for listing)

| job_code | Source table | Value column | Date column | Status filter | Target metric_code | domain |
| --- | --- | --- | --- | --- | --- | --- |
| `finance.expense` | `biz_finance.fin_expense` | `total_amount` | `create_time` | `status=APPROVED` + `deleted=0` | `finance_expense_amount` | FIN |
| `finance.payment` | `biz_finance.fin_payment` | `amount` | `create_time` | `status=PAID` | `finance_payment_amount` | FIN |
| `operation.contract` | `biz_operation.op_contract` | `amount` | `create_time` | `status=APPROVED` + `deleted=0` | `operation_contract_amount` | OP |
| `operation.bizdata` | `biz_operation.op_biz_data` | `value` | `biz_date` | Full scan, incremental by id | Pass through source `metric_code` (`metric_column`) | OP |

Extraction rules:
- Incremental condition `id > watermark.last_value`; fetched rows are written in ascending id order and the watermark advances to the batch's max id;
- Idempotency: before writing, query the existing `src_table+src_id` set in `bi_detail` and skip duplicates (the same source table and document never enters twice on reruns);
- Every run writes one `etl_run_log` row (`status`, `rows_read`, `rows_written`, `err_msg`), including failures;
- After each extraction, `bi_agg` DAY and MONTH aggregates with `agg_type=SUM` are recomputed for the affected `(tenant_id, metric_code)`; `ReplacingMergeTree(update_time)` keeps eventual consistency;
- Schedule: `ETL_INTERVAL_SECONDS` defaults to 60; one round runs at startup and then all enabled jobs run at that interval;
- Extraction SQL is read-only: `SELECT` only; table names go through the allow-list map, column names match `^[a-z][a-z0-9_]{0,30}$` and are backtick-wrapped; MySQL is never written.

---

## 5. Static Checks and Build Verification

| Check | Command | Result |
| --- | --- | --- |
| Whole-project build | `go build ./...` | Passed (no output, exit 0) |
| Static analysis | `go vet ./...` | Passed (exit 0, no warnings) |
| Format | `gofmt -l app pkg` | Empty output |
| Unit tests | `go test ./...` | Exit 0, 15 packages `ok`, 0 `FAIL` |

New unit test coverage:
- `app/bi/internal/bi/model`: `IsSafeCode` rejects injection-style and overlong codes; `MetricInput.Validate` (invalid agg/domain/empty name); `DashboardInput.Validate` (invalid data_scope, empty layout, non-allow-listed panel metric, non-allow-listed granularity); layout encode/decode round-trip and null/invalid JSON handling;
- `app/etl/internal/etl/model`: `IsAllowedTable` positive and negative cases (including `mysql.user` and concatenated injection strings); `JobInput.Validate` (invalid source table, invalid column name, invalid metric_code, invalid domain, `metric_code`/`metric_column` mutual exclusion); validity of the 4 `BuiltinJobs`; `NormalizeAmount` thousands separators and empty values; `ParseBizDate`.

---

## 6. ETL Test Results (real status codes and row counts)

Environment: `admin/Admin@2026` signed in through the gateway, token valid; ClickHouse initially `bi_detail=0`, `bi_agg=0`, `etl_run_log=0`, `etl_watermark=0`.

### 1. First Manual Trigger of the 4 Built-in Jobs

| Job | Endpoint | HTTP | code | rows_read | rows_written | Watermark advance |
| --- | --- | --- | --- | --- | --- | --- |
| `finance.expense` | `POST /api/v1/etl/jobs/261775058760896512/run` | 200 | 0 SUCCESS | 1 | 1 | empty → `261737973630898176` |
| `finance.payment` | `POST /api/v1/etl/jobs/261775058773479424/run` | 200 | 0 SUCCESS | 1 | 1 | empty → `261741353904377856` |
| `operation.contract` | `POST /api/v1/etl/jobs/261775058781868032/run` | 200 | 0 SUCCESS | 2 | 2 | empty → `261760133904732160` |
| `operation.bizdata` | `POST /api/v1/etl/jobs/261775058794450944/run` | 200 | 0 SUCCESS | 5 | 5 | empty → `261759807986339840` |

### 2. Stored Data Verification (actual ClickHouse SQL)

`bi_detail` grouped by dimension:

| tenant_id | org_id | domain | metric_code | Rows | Amount total |
| --- | --- | --- | --- | --- | --- |
| 1 | 1 | FIN | `finance_expense_amount` | 1 | 1200.0000 |
| 1 | 1 | FIN | `finance_payment_amount` | 1 | 1200.0000 |
| 1 | 2 | OP | `operation_contract_amount` | 2 | 950000.0000 |
| 1 | 2 | OP | `REVENUE` | 4 | 1048000.0000 |
| 1 | 3 | OP | `REVENUE` | 1 | 150000.0000 |

Matches MySQL source data: `fin_expense` 1 APPROVED row at 1200.00, `fin_payment` 1 PAID row at 1200.00, `op_contract` 2 APPROVED rows (800000 + 150000), `op_biz_data` 5 REVENUE rows (org2 total 1048000, org3 150000).

`bi_agg` (`granularity='MONTH'`, `agg_type='SUM'`) measured:

| metric_code | stat_date | value |
| --- | --- | --- |
| REVENUE | 2026-01-01 | 300000 |
| REVENUE | 2026-02-01 | 400000 |
| REVENUE | 2026-03-01 | 410000 |
| REVENUE | 2026-04-01 | 88000 |
| finance_expense_amount | 2026-12-01 | 1200 |
| finance_payment_amount | 2026-12-01 | 1200 |
| operation_contract_amount | 2026-12-01 | 950000 |

### 3. Idempotent Rerun Verification

| Check | Before rerun | After rerun | Conclusion |
| --- | --- | --- | --- |
| Status codes of 4 `POST /run` calls | — | all 200 SUCCESS | Passed |
| Total rows in `bi.bi_detail` | 9 | 9 | No duplicate inserts |
| `SELECT src_table, src_id, count() c FROM bi.bi_detail GROUP BY src_table, src_id HAVING c>1` | — | 0 rows | No duplicates |

### 4. Custom Job and Validation

| Scenario | Endpoint | HTTP | code | Conclusion |
| --- | --- | --- | --- | --- |
| Create job `op.contract_received` (`received_amount`, APPROVED) | `POST /api/v1/etl/jobs` | 200 | 0 | Returns id `261779517180219392`, `batch_size` defaults to 1000 |
| Update job (`enabled=false`) | `PUT /api/v1/etl/jobs/261779517180219392` | 200 | 0 | Update applied |
| Trigger disabled job | `POST /api/v1/etl/jobs/261779517180219392/run` | 412 | 41201 | "Job disabled: op.contract_received" |
| Trigger after re-enabling | `POST /api/v1/etl/jobs/261779517180219392/run` | 200 | 0 | rows_read=2, rows_written=0 (same source rows already written by `operation.contract`, skipped idempotently) |
| Non-allow-listed source table `mysql.user` | `POST /api/v1/etl/jobs` | 400 | 40001 | "source_table not in allow-list: mysql.user" |
| Column name injection `amount) FROM x; DROP TABLE y; --` | `POST /api/v1/etl/jobs` | 400 | 40001 | "value_column is not a valid column name" |
| Invalid metric_code | `POST /api/v1/etl/jobs` | 400 | 40001 | "metric_code allows only letters, digits, underscores, dots and hyphens" |
| Job list | `GET /api/v1/etl/jobs?page=1&page_size=20` | 200 | 0 | Initially total=4 built-in jobs |
| Run records | `GET /api/v1/etl/jobs/runs?page=1&page_size=5` | 200 | 0 | All SUCCESS |
| Watermark query | `GET /api/v1/etl/jobs/261775058760896512/watermark` | 200 | 0 | `last_value=261737973630898176` |

### 5. Runtime Statistics (scheduled dispatch running continuously)

| Table | Rows |
| --- | --- |
| `bi.bi_detail` | 9 |
| `bi.bi_agg` | 16 |
| `bi.etl_run_log` | 82 (manual + many scheduled rounds, all SUCCESS, cumulative rows_read=11 / rows_written=9) |
| `bi.etl_watermark` | 5 (4 built-in + 1 custom) |

`etl_run_log` entries are all SUCCESS with no failures; the scheduler runs every 60 seconds and, with no new data, incremental runs report `rows_read=0`, `rows_written=0`, confirming watermarks work and no dirty data is produced.

---

## 7. BI Test Results (real status codes and row counts)

Metric definitions and the dashboard were all created through the APIs (snowflake IDs):

| Object | ID | Key attributes |
| --- | --- | --- |
| Metric `operation_contract_amount` | 261776139523985408 | Contract amount, OP, SUM, CNY |
| Metric `finance_expense_amount` | 261776139578511360 | Expense amount, FIN, SUM, CNY |
| Metric `finance_payment_amount` | 261776139633037312 | Payment amount, FIN, SUM, CNY |
| Metric `REVENUE` | 261776139683368960 | Operating revenue, OP, SUM, CNY |
| Dashboard `BI_MAIN` | 261776204904796160 | Operations overview dashboard, DASH, `data_scope=COMPANY`, 4 panels |

### 1. Dashboard Render (`GET /api/v1/bi/dashboards/261776204904796160/render`, HTTP 200 / code 0)

| Panel | Metric | Definition | Value | Data rows |
| --- | --- | --- | --- | --- |
| k1 | Contract amount | month / SUM | 950000 CNY | 1 |
| k2 | Expense amount | month / SUM | 1200 CNY | 1 |
| k3 | Revenue trend | month / SUM | 1198000 CNY | 4 |
| k4 | Payment amount | month / SUM | 1200 CNY | 1 |

### 2. Data Query Endpoints

| Endpoint | Parameters | HTTP | code | Result |
| --- | --- | --- | --- | --- |
| `GET /bi/query` | `metric_code=REVENUE&start=2026-01-01&end=2026-12-31&granularity=month&agg=sum` | 200 | 0 | total=1198000, 4 series points: 2026-01=300000, 2026-02=400000, 2026-03=410000, 2026-04=88000 |
| `GET /bi/query/series` | `metric_code=operation_contract_amount&start=2026-01-01&end=2026-12-31&granularity=day` | 200 | 0 | series_count=1 (2026-12-24=950000) |
| `GET /bi/query/compare` | `metric_code=REVENUE&start=2026-04-01&end=2026-04-30&periods=3` | 200 | 0 | current=88000, previous=88000, diff=0, change_rate=0.00% |
| `GET /bi/query/detail` | `metric_code=REVENUE&start=2026-01-01&end=2026-12-31&page=1&page_size=10` | 200 | 0 | total=5, 5 detail rows returned (org_id, biz_date, value, src_table, src_id, etl_time) |
| `GET /bi/overview` | — | 200 | 0 | 6 key metrics (table below) |

`/overview` returns:

| key | Name | Value | Source |
| --- | --- | --- | --- |
| `operation_contract_amount` | Contract amount | 950000 CNY | `clickhouse.bi_detail` |
| `finance_expense_amount` | Expense amount | 1200 CNY | `clickhouse.bi_detail` |
| `finance_payment_amount` | Payment amount | 1200 CNY | `clickhouse.bi_detail` |
| `REVENUE` | Operating revenue | 1198000 CNY | `clickhouse.bi_detail` |
| `project_cost` | Project cost | 370000 CNY | `mysql.biz_operation.op_project` (3 active projects, sum of `actual_cost`) |
| `voucher_count` | Voucher count | 4 | `mysql.biz_finance.fin_voucher` |

### 3. Error Codes and Security Verification

| Scenario | Request | HTTP | code | Message |
| --- | --- | --- | --- | --- |
| Nonexistent metric_code | `GET /bi/query?metric_code=not_exist_metric&...` | 400 | 40001 | metric_code does not exist or is not defined |
| end < start | `GET /bi/query?metric_code=REVENUE&start=2026-12-31&end=2026-01-01` | 400 | 40001 | end must not be earlier than start |
| No token | `GET /bi/query?...` without Authorization | 401 | 40101 | Missing access token |
| metric_code injection | `metric_code=REVENUE'; DROP TABLE bi.bi_detail; --` | 400 | 40001 | metric_code contains invalid characters |
| org_id injection | `org_id=1 UNION SELECT 1` | 400 | 40001 | Parameter must be an integer: 1 UNION SELECT 1 |
| org_id injection (other form) | `org_id=1 OR 1=1` | 400 | 40001 | Parameter must be an integer: 1 OR 1=1 |
| Non-allow-listed agg | `agg=sum,id` | 400 | 40001 | agg must be sum / avg / count / max |
| granularity injection | `granularity=day;drop` | 400 | 40001 | granularity must be day or month |

Security implementation notes:
- The `metric_code` allow-list comes from MySQL `bi_metric_def`; existence is validated before querying and unvalidated strings are never concatenated;
- Numeric parameters (`org_id`, `page`, `page_size`) use strict integer parsing (`queryIntStrict`); invalid values return 400 instead of silently falling back to defaults;
- All ClickHouse queries use `?` placeholders; table and column names are code constants; `orgSet` is bound via `IN (?)`;
- Detail queries enforce a `page_size` cap of 500 and a 5-second query context timeout.

### 4. Data Permission Isolation Test

Compared accounts: `admin` (tenant=1, org=1, scope=ALL) and `deptuser` (tenant=1, org=3, scope=DEPT_AND_SUB, role `dept_mgr`), both signed in through the gateway (HTTP 200).

| Query | admin (org1 / ALL) | deptuser (org3 / DEPT_AND_SUB) | Difference |
| --- | --- | --- | --- |
| `GET /bi/query?metric_code=REVENUE&granularity=month` (200/0) | total=1198000, 4 data points | total=150000, 1 data point | Only org3 data returned (150000); org2's 1048000 filtered out |
| `GET /bi/query/detail?metric_code=REVENUE` (200/0) | total=5, 5 detail rows | total=1, 1 detail row | Only org3's single row returned |
| `GET /bi/query?metric_code=operation_contract_amount` (200/0) | total=950000 | total=0 | Contracts belong to org2, invisible to org3 |
| `GET /bi/query?metric_code=finance_expense_amount` (200/0) | total=1200 | total=0 | Expenses belong to org1, invisible to org3 |
| `GET /bi/overview` (200/0) | 6 metrics including contracts 950000, expenses 1200, payments 1200, revenue 1198000 | Same structure, values narrowed to org3 | Same structure, values narrowed by permission |

Conclusion: the mandatory `tenant_id` filter plus `pkg/datascope` org restrictions produced clearly different results for the two real accounts — data permissions are effective.

### 5. Gateway Routing Test

`GET http://127.0.0.1:8080/api/v1/bi/metrics` → HTTP 200 / code 0, returning the metric list (4 rows), proving `/api/v1/bi` is forwarded by the gateway to 8088. `/api/v1/etl/*` also returns 200 through the gateway. Health checks: `GET :8088/healthz` → 200 (`{"clickhouse":"bi","service":"bi","status":"up"}`), `GET :8089/healthz` → 200 (`{"status":"ok"}`).

---

## 8. Constraint Compliance

| Constraint | Compliance |
| --- | --- |
| Only modify `app/bi/**`, `app/etl/**`, `pkg/**`, gateway routes, `schema/`, `deploy/clickhouse/init/` | Complied: changes limited to the above; `pkg/**` unchanged in this batch (reusing existing `decimals`/`errcode`/`datascope`/`remote`/`idgen`/`dbx`/`authx`) |
| Do not modify other business packages | Complied: zero changes to `app/iam`, `app/finance`, `app/operation`, `app/workflow`, etc. |
| Do not touch containers | Complied: no container restarted or rebuilt; only `docker exec` for DDL and queries |
| Do not modify docs | Complied: `docs/` unchanged at the time |
| Extraction uses read-only SQL only | Complied: ETL only issues `SELECT` against MySQL; all writes go to ClickHouse |
| No float for money | Complied: ClickHouse columns `Decimal(18,4)`, carried as strings in Go, returned as JSON strings |

---

## 9. Open Items and Recommendations

1. **Detail idempotency key is `src_table + src_id`**: when a different job extracts the same source table and document, the later job skips it (measured `op.contract_received` rows_written=0). If one source document must produce several metrics later, extend the key to `src_table + src_id + metric_code` — a schema change, not done in this batch.
2. **`bi_agg` pre-aggregates only `SUM`**: `avg`/`count`/`max` aggregate over detail in real time (disclosed in the API's `caliber`); as data grows, add pre-aggregation for more agg types.
3. **Comparison semantics are "equal-length shifted windows"**: `previous` in `/query/compare` is the immediately preceding equal-length window (not the same period last year); year-over-year requires an explicit future parameter (the API has no YoY label today).
4. **BI metadata cache**: the metric allow-list refreshes at startup and on writes; multi-instance deployments need invalidation broadcasts (single-instance today refreshes on write without cross-instance synchronization).
5. **Scheduling is in-process**: the `ETL_INTERVAL_SECONDS` timer runs inside the process; multiple replicas need a distributed lock to avoid duplicate extraction (idempotency keeps data correct but wastes resources).
6. **ClickHouse has no password (default user)**: local development only; production needs a dedicated account and TLS. `CLICKHOUSE_DSN` already supports a full DSN and logs mask it.
7. **No automated integration tests**: unit tests cover the model validation layer; repo/service layers depend on real MySQL and ClickHouse and were covered by manual testing (sections 6 and 7 of this document). CI integration tests are not in place.

---

## 10. Runtime Notes

Current background processes (local development environment, all running as real binaries):

| Service | Port | Status |
| --- | --- | --- |
| gateway | 8080 | Running, `/api/v1/bi` and `/api/v1/etl` mounted |
| iam | 8081 | Running |
| finance | 8084 | Running |
| operation | 8087 | Running |
| BI | 8088 | Running, `CLICKHOUSE_DSN=clickhouse://default:@127.0.0.1:9000/bi` |
| ETL | 8089 | Running, `ETL_INTERVAL_SECONDS=60`, scheduler started |

Log highlights: ETL startup logs `built-in job definitions ready tenant_id=1`, `scheduler started interval=1m0s`, `service started service=etl version=0.6.0 addr=:8089`; the ClickHouse DSN is masked in logs.
