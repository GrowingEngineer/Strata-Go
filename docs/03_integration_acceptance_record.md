---
AIGC:
    Label: "1"
    ContentProducer: 001191440300708461136T1XGW3
    ProduceID: b252860a2e9c9bac5fe38f8b13b2301d_4c5d2d8b00d811f29b6352540072b1e8
    ReservedCode1: mj+jGkZzjSF8U4MUCz31WftgHKqrNHASHLdJUENyf9rbjcFRMlpXaT8vjwmTxkLMiJrqNdPWNyjeXBPuK9UwFBO8owWSGPs2+TBhipg/bl9KrGhiGqnDNcmclUqEnMFLHEmYkj/1KLPXpNsKzwAFGc0zG2gcImCBsv8rx7R1OA4WbG36rClYygGG3J8=
    ContentPropagator: 001191440300708461136T1XGW3
    PropagateID: b252860a2e9c9bac5fe38f8b13b2301d_4c5d2d8b00d811f29b6352540072b1e8
    ReservedCode2: mj+jGkZzjSF8U4MUCz31WftgHKqrNHASHLdJUENyf9rbjcFRMlpXaT8vjwmTxkLMiJrqNdPWNyjeXBPuK9UwFBO8owWSGPs2+TBhipg/bl9KrGhiGqnDNcmclUqEnMFLHEmYkj/1KLPXpNsKzwAFGc0zG2gcImCBsv8rx7R1OA4WbG36rClYygGG3J8=
---

> **English** | [中文](./03_integration_acceptance_record.zh.md)

# Enterprise Integrated Strata · Integration Acceptance Record

> **Addendum 2027-01-02**: AI Agent V1 (M1-M4) is implemented; the strata now runs 12 HTTP services (8080-8091), 10 MySQL databases with 73 tables and 185 routes. The AI acceptance record is in section 8; sections 1-7 keep the historical 2026-12-24 ~ 12-25 baseline.

> Recorded: 2026-12-24 ~ 2026-12-25. Environment: local macOS + Docker middleware + 11 HTTP services (8080-8090)
> Conclusion: **all 11 services healthy; 0 unexpected failures among the 37 end-to-end steps** (1 script defect fixed and rerun; 1 expected negative case).
> Raw data: `temp/chain4/result.tsv` (status code per step), `temp/chain4/c*.json` (response bodies), `temp/chain_e2e_v4.sh` (script)

## 1. Acceptance Environment

| Item | Value |
| --- | --- |
| Code version | `strata` module, Go 1.26.5 |
| Entry | gateway `http://127.0.0.1:8080` |
| Account | `admin/Admin@2026` (super_admin, tenant 1 / org 1) |
| Databases | MySQL 9 databases / 66 tables; ClickHouse database `bi`, 4 tables |
| Sign-in token | JWT, TTL 2h; after expiry call `POST /api/v1/iam/auth/login` again |
| Health check | `bash scripts/health.sh` → all 11 HTTP services return 200 |

## 2. Static Check Acceptance

| Check | Command | Result |
| --- | --- | --- |
| Formatting | `gofmt -l app pkg` | empty output ✅ |
| Build | `go build ./...` | exit 0 ✅ |
| Static analysis | `go vet ./...` | exit 0, no warnings ✅ |
| Unit tests | `go test ./...` | all packages with tests ok (iam/notify/operation/workflow service, pkg/datascope, pkg/remote) ✅ |

## 3. End-to-End Test Table

| # | Step | Method | Path | Status | Notes |
| --- | --- | --- | --- | --- | --- |
| 1 | iam login | POST | `/api/v1/iam/auth/login` | 200 | Issues JWT |
| 2 | iam current user | GET | `/api/v1/iam/me` | 200 | Returns user/roles/permissions |
| 3 | iam organization tree | GET | `/api/v1/iam/orgs/tree` | 200 | Basis of data permissions |
| 4 | Create leave request | POST | `/api/v1/oa/leaves` | 200 | Serial `OA20261224-000006` |
| 5 | Submit leave for approval | POST | `/api/v1/oa/leaves/{id}/submit` | 200 | Creates process instance |
| 6 | Leave detail | GET | `/api/v1/oa/leaves/{id}` | 200 | Fetches `process_inst_id` |
| 7 | Approve leave task | POST | `/api/v1/workflow/tasks/{taskId}/approve` | 200 | Task matched precisely by inst |
| 8 | Leave status write-back | GET | `/api/v1/oa/leaves/{id}` | 200 | `APPROVED` after waiting 25s |
| 9 | Notification list | GET | `/api/v1/notify/messages?page=1&page_size=3` | 200 | Includes "Process Result Notification" |
| 10 | Create expense claim | POST | `/api/v1/finance/expenses` | 200 | Serial `EX20261224-000005`, 1560.00 |
| 11 | Submit expense for approval | POST | `/api/v1/finance/expenses/{id}/submit` | 200 | — |
| 12 | Expense detail | GET | `/api/v1/finance/expenses/{id}` | 200 | Fetches `process_inst_id` |
| 13 | Approve expense task | POST | `/api/v1/workflow/tasks/{taskId}/approve` | 200 | — |
| 14 | Expense status write-back | GET | `/api/v1/finance/expenses/{id}` | 200 | `APPROVED` after waiting 40s |
| 15 | Generate voucher | POST | `/api/v1/finance/expenses/{id}/voucher` | 200 | Voucher `VO20261224-000005-202612` |
| 16 | Post voucher (script used wrong ID) | POST | `/api/v1/finance/vouchers/{expenseId}/post` | 404 | ❌ Script defect: expense ID used by mistake |
| 16b | Post voucher (corrected ID) | POST | `/api/v1/finance/vouchers/{voucher_id}/post` | 200 | ✅ Uses `expense.voucher_id` |
| 17 | Trial balance | GET | `/api/v1/finance/reports/trial-balance?year=2026&month=12` | 200 | Debit 4832 = credit 4832, `balanced=true` |
| 18 | Duplicate voucher generation (negative) | POST | `/api/v1/finance/expenses/{id}/voucher` | 412 | ✅ Expected: duplicate voucher forbidden |
| 19 | Create project | POST | `/api/v1/operation/projects` | 200 | — |
| 20 | Create contract | POST | `/api/v1/operation/contracts` | 200 | `CO20261224-000007`, 200000.00 |
| 21 | Submit contract for approval | POST | `/api/v1/operation/contracts/{id}/submit` | 200 | Process code `op_contract` |
| 22 | Contract detail | GET | `/api/v1/operation/contracts/{id}` | 200 | Fetches `process_inst_id` |
| 23 | Approve contract task | POST | `/api/v1/workflow/tasks/{taskId}/approve` | 200 | — |
| 24 | Contract status write-back | GET | `/api/v1/operation/contracts/{id}` | 200 | `APPROVED` after waiting 50s |
| 25 | Project profit | GET | `/api/v1/operation/projects/{id}/profit` | 200 | — |
| 26 | Target achievement | GET | `/api/v1/operation/targets/achievement` | 200 | — |
| 27 | ETL job list | GET | `/api/v1/etl/jobs` | 200 | 4 built-in jobs |
| 28 | Trigger ETL manually | POST | `/api/v1/etl/jobs/{id}/run` | 200 | SUCCESS |
| 29 | ETL run records | GET | `/api/v1/etl/jobs/runs?page=1&page_size=3` | 200 | All SUCCESS, watermark advanced |
| 30 | BI metric query | GET | `/api/v1/bi/query?metric_code=REVENUE&start=2026-01-01&end=2026-12-31` | 200 | `total=1198000` |
| 31 | BI overview | GET | `/api/v1/bi/overview` | 200 | — |
| 32 | BI dashboard render | GET | `/api/v1/bi/dashboards/{id}/render` | 200 | `BI_MAIN` four tiles: contracts 1070000 / expenses 3620 / revenue 1198000 / payments 1200 |
| 33 | Gateway route table | GET | `/gateway/routes` | 200 | 10 prefix mappings |
| 34 | File upload | POST | `/api/v1/file/files` | 200 | id `262094804261801984`, stored at `2026/12/25/<id>-e2e_upload.txt` |
| 35 | File metadata + presign | GET | `/api/v1/file/files/{id}` | 200 | Presigned URL points to MinIO `strata-file` |
| 36 | File download | GET | `/api/v1/file/files/{id}/download` | 200 | SHA256 of downloaded content matches upload ✅ |
| 37 | File list | GET | `/api/v1/file/files?page=1&page_size=2` | 200 | total=9 |

Statistics: **200 returned 34 times** (including 16b), **404 once** (script defect, fixed), **412 once** (expected negative case). Business-semantic failures: **0**.

Approval write-back latency (measured with the 60s fallback polling cycle): leave 25s, expense 40s, contract 50s — all completed inside the waiting window in Beijing time, with no stuck documents.

## 4. Per-Domain Acceptance Summary

| Domain | Endpoints | Key verification points | Conclusion |
| --- | --- | --- | --- |
| gateway | 1 | Allow-list, JWT verification, rate limiting, 10 route-prefix forwards, trace propagation | Passed |
| iam | 23 | Sign-in/refresh/sign-out, token_version increment invalidating old tokens, organization tree, user roles and permissions, data permissions | Passed |
| workflow | 21 | Definition publish, conditional branches (`wf_process_edge` + expr), add-sign, transfer, CC, reject, cancel, resubmit, outbox events | Passed |
| basedata | 13 | Dictionary batches, serial-number concurrency (50×20=1000 numbers with no duplicates or gaps; two processes 60/40 all succeeded), audit log | Passed |
| file | 8 | Upload/multi-file/100MB/same-tenant SHA256 deduplication/presigned direct upload/logical delete/streaming download | Passed |
| notify | 9 | Template CRUD, `{{.var}}` rendering, unread count, single read/all read, Kafka event consumption idempotency | Passed |
| oa | 13 | Full official-document flow, leave submit/approve/archive, serial numbers, approval write-back | Passed |
| finance | 34 | Account tree, period close/reopen, voucher posting and trial balance, expense freeze and voucher generation, payments, optimistic budget lock | Passed |
| operation | 23 | Project cost capped at 120% of budget, receipts capped at contract amount, target achievement, biz_data aggregation, contract approval write-back | Passed |
| bi | 16 | Metric definitions, series/compare/detail, dashboard rendering, parameter allow-list | Passed |
| etl | 8 | 4 incremental extraction jobs, watermarks, run logs, rerun without duplicates | Passed |

Key figures from earlier acceptance rounds (recorded 2026-12-23 ~ 12-24):

- **Finance**: 5 parent + 9 leaf accounts, December period OPEN; expense frozen 1200 → APPROVED → voucher → `used=1200 frozen=0`; payment `PA20261224-000001` → PAID and bound to a voucher; trial balance after posting 3272=3272.
- **Operation data permissions**: admin vs deptuser — projects 3/1, targets 3/1, biz-data 5/1, contracts 3/0; achievement admin 3900000/410000/10.51%, deptuser 500000/150000/30%; out-of-scope detail 403/40301.
- **BI**: admin REVENUE=1198000 with 5 detail rows; deptuser REVENUE=150000 with 1 detail row.
- **ETL**: `finance.expense` 1/1, `finance.payment` 1/1, `operation.contract` 2/2, `operation.bizdata` 5/5; `bi_detail` 9 rows, `bi_agg` 16 rows; rerunning produces no duplicates.

## 5. Security and Negative-Case Verification

| Scenario | Expected | Measured |
| --- | --- | --- |
| Business endpoint without token | 401 / 40101 | ✅ |
| Old token after sign-out | 401 / 40101 (token_version incremented) | ✅ |
| Accessing another organization's data | 403 / 40301 | ✅ |
| Posting an unbalanced voucher | 400 / 40001 | ✅ |
| Posting twice | 412 / 41201 | ✅ |
| Creating a voucher after period close | 409 / 40901 | ✅ |
| Budget overrun (optimistic lock) | 409 / 40901 | ✅ |
| BI `metric_code` missing / injection | 400 / 40001 | ✅ |
| BI `end < start`, invalid aggregation, invalid granularity | 400 / 40001 | ✅ |
| BI invalid source table (`mysql.user`), column-name injection | 400 / 40001 | ✅ |
| Triggering a disabled ETL job | 412 / 41201 | ✅ |
| Contract receipts exceeding the contract amount | 400 / 40001 | ✅ |

## 6. Fixes in This Round

| # | Problem | Fix | Files |
| --- | --- | --- | --- |
| 1 | Contract status not written back after approval (process code mismatch) | `WF_PROCESS_CODE_CONTRACT` changed to `op_contract`, matching the published workflow definition | `deploy/.env`, `scripts/start-all.sh` default |
| 2 | FILE_ID parsing failure in the file business document | Fixed the response field path of the upload response | `app/oa/...` (see below) |
| 3 | oa / finance / operation approval write-back relied on Kafka; without Kafka documents stayed RUNNING forever | Added 60s fallback polling to the three services; polling uses `WORKFLOW_DIRECT_URL` to call workflow directly (self-signed tokens are not sign-in sessions and get 401 through the gateway) | `app/oa/internal/oa/service/{service,consumer}.go`, `app/oa/cmd/main.go`, each service's env |
| 4 | Host outbox dispatch reported `lookup kafka: no such host` | compose switched to dual listeners: INTERNAL `kafka:9092` (inside containers) / HOST `127.0.0.1:9092` (host mapping `9092:9094`), with `INTER_BROKER_LISTENER_NAME=INTERNAL` | `deploy/docker-compose.yml` (**needs a Kafka restart to take effect**) |
| 5 | Script posted the voucher with the wrong ID | Step 16 now uses `data.voucher_id` | `temp/chain_e2e_v4.sh` |

## 7. Open Items

> Status update: 2026-12-26 — items 1, 2, 3, 4 and 10 are done. After fix 1, approval write-back measured **1.45 seconds** (down from 25-50 s), and all 17 rows in `strata_wf.sys_outbox` are `SENT`.
> Items 5, 6, 7, 8, 9 and 11 remain open; item 9 (etcd with zero integration) needs a decision between "remove it" and "move dynamic parameters into it" before any action.

| # | Open item | Status | Impact | Recommendation |
| --- | --- | --- | --- | --- |
| 1 | Kafka dual-listener config changed but containers not restarted | ✅ Resolved (2026-12-26) | Before: host outbox dispatch `lookup kafka: no such host`, approval write-back relied on 60s polling (25-50s); now: all 17 rows in `strata_wf.sys_outbox` are `SENT`, outboxd logs contain 0 `no such host` | Containers restarted, `KAFKA_LISTENERS=INTERNAL://:9092,CONTROLLER://:9093,HOST://:9094` in effect, host 9092 reachable |
| 2 | Container data volumes still mounted on old path `/Users/chenghong/workSpace/strata-data` | ✅ Resolved (2026-12-26) | Before: two directories coexisted, a restart switched databases; now: containers mount `/Users/chenghong/GolandProjects/strata/strata-data/*`, 9 databases / 65 tables verified | Logical full backup with `mysqldump` taken before migration (65 tables / 48 INSERTs, `temp/backup-20261226-1031/full_backup.sql`); the 12-15 old snapshot kept at `/Users/chenghong/GolandProjects/strata-data-snapshot-20261215` |
| 3 | Tempo port 3200 unreachable | ✅ Resolved (2026-12-26) | Now `127.0.0.1:3200` reachable, `/status` returns tempo 2.5.0; `OTEL_ENABLED=false` still disables collection, set true when needed | compose added mapping `127.0.0.1:3200:3200` and recreated the container; TCP probe in `scripts/health.sh` now passes |
| 4 | operation service port variable still named `FINANCE_HTTP_PORT` | ✅ Resolved (2026-12-26) | Read priority is now `OPERATION_HTTP_PORT` → `FINANCE_HTTP_PORT` → `HTTP_PORT` → default 8087; manual single start no longer grabs 8084 | `app/operation/cmd/main.go:49` and `scripts/start-all.sh` unified; old variable kept for compatibility |
| 5 | `deploy/.env` contains 6 plaintext dev secrets (`JWT_SECRET`, MySQL/MinIO passwords, etc.) | ⬜ Open | Not directly usable in production | Inject from a secret manager and rotate in production; the dev environment stays usable per the earlier decision |
| 6 | Integration script `temp/chain_e2e_v4.sh` depends on sample data and a single-account session | ⬜ Kept | Parameters need adjusting when data changes | Kept as acceptance evidence, not moved into `scripts/` |
| 7 | notify external channels (EMAIL/SMS/WEBHOOK) not integrated | ⬜ Open | Only in-app messages are actually delivered; external channels only get placeholder rows in `notify_send_log` with `send_status` pending | Once a provider is connected, the dispatch job consumes pending messages and writes back status; code at `app/notify/internal/notify/service/message.go:102` |
| 8 | file 24h reaper for incomplete direct uploads not implemented | ⬜ Open | Expired incomplete direct-upload objects are never cleaned up and occupy MinIO space | `app/file/internal/file/service/file.go:261` and `repo.go:158` already provide the query; only the scheduled job is missing |
| 9 | etcd container deployed but zero code integration | ⬜ Open | Container runs idle (`strata-etcd` healthy, no keys); `ETCD_HOSTS` is only defined on line 27 of compose, no Go code reads it, `go.mod` has no etcd dependency | Choose one: remove etcd and its service dependency, or move dynamic parameters into etcd; `.env` must keep bootstrap parameters and secrets |
| 10 | Architecture document's technology stack differs from the implementation | ✅ Resolved (2026-12-26) | Before: the document listed go-zero / ent / Casbin / franz-go / asynq / gRPC / etcd, none of which were actually used | `system_architecture_design.md` upgraded to v1.2; chapter 10 rewritten based on measurements and split into "implemented / generated but unused / planned but not delivered" |
| 11 | `web/node_modules` still tracked in Git | ⬜ Open | 12073 files, about 158 MB — bloated clones | After confirmation run `git rm -r --cached web/node_modules` and commit; `.gitignore` rules are already in place |
*Content generated by AI, for reference only.*

## 8. Addendum: AI Agent V1 Acceptance (2027-01-02)

### 8.1 Environment

| Item | Value |
| --- | --- |
| Services | 12 HTTP services (8080-8091, adding `ai` on 8091); 22 containers (6 middleware + 12 services + 4 outboxd) |
| Databases | MySQL 10 databases / 73 tables (adding 6 `strata_ai` tables and `strata_wf.wf_ai_task`); `strata_wf.wf_process_node.ai_config` column |
| Routes | 185 (174 + 1 workflow retry + 10 ai; `/internal/*` excluded) |
| Model | Local mock vLLM (OpenAI-compatible `/v1/chat/completions`; `deploy/.env` pointed to `http://host.docker.internal:18080`, model `mock-llm` during E2E only; replace with intranet vLLM URL and model before going live) |
| Static checks | `gofmt -l app pkg` empty; `go build ./app/... ./pkg/...`, `go vet ./app/... ./pkg/...`, `go test ./app/... ./pkg/...` pass; `vue-tsc --noEmit`, `npm run build` pass; `schema/mysql_schema.sql` and `deploy/mysql/init/01_schema.sql` share SHA1 (`ed32f75d...`) |

### 8.2 API E2E (M1-M3, 48/48 passed)

| Group | Key verification points | Result |
| --- | --- | --- |
| Gateway and PAT | `/api/v1/ai` routing; PAT creation returns `plat_pat_` prefix + 43-char secret (plaintext shown once only); list hides plaintext; invalid/expired/revoked PAT and JWT on MCP return 401; PAT on non-MCP endpoints returns 401 `MCP_REQUIRES_PAT` | ✅ |
| MCP JSON-RPC | `initialize`, `notifications/initialized` (202), `ping`, `tools/list`, `tools/call` (`strata_me` returns `structuredContent.user.username`); unknown method `-32601`; `ai_tool_call` row SUCCESS; delegated call in `sys_api_log` recorded as `admin` | ✅ |
| Tool visibility | Employee PAT sees 13 tools (no admin-only, no R1); administrator 17; PAT with `tools:write` 15 (including R1); role allowlist and disable switch affect `tools/list`; administrators bypass the allowlist | ✅ |
| Data scope | Admin R0 query returns 2 rows, employee 0 (`datascope` enforced); admin-only tool denied and audited as DENIED | ✅ |
| R1 write confirmation | `strata_create_leave_draft` returns `PENDING_CONFIRM` + `confirm_url`; no business document before confirmation; another user confirming gets 403; the owner confirms to EXECUTED and exactly one `oa_leave` is created; `strata_create_expense_draft` confirms successfully (`EX20270102-...`); repeated confirm is idempotent; reject writes a REJECTED audit row and a later confirm returns 409; expired confirm/reject returns 410 `EXPIRED` | ✅ |
| Tool admin and quota | `GET /ai/tools` returns 17 for admin and 403 for non-admin; role allowlist and enable/disable take effect; Redis quota of 30 tool calls per minute triggers on the 30th call | ✅ |

### 8.3 Workflow AI node E2E (M2, 37/37 passed)

| Group | Key verification points | Result |
| --- | --- | --- |
| Definition validation | Definition with only AI nodes and no APPROVAL is rejected; `ai_config` on a non-AI node is rejected; AI node `ai_config` is persisted and returned | ✅ |
| Kafka + vLLM callback | Approval enters the AI node → `wf_ai_task` PENDING → ai consumes and calls mock vLLM → callback DONE; `node_name`/`task_type`/`model`/`prompt_tokens`=120/`completion_tokens`=24 recorded; structured result `{level:"HIGH",summary}` stored in `wf_process_var`; `AI_SUGGEST` record; routed by `ai_risk.level == "HIGH"` to the finance director node | ✅ |
| Idempotency and security | Duplicate callback returns `applied=false` without re-advancing or overwriting; late callback for an old attempt is ignored; missing/wrong `X-Internal-Token` returns 401 | ✅ |
| Rejection and resubmission | Finance director rejection rolls back to the previous approval node (skipping the AI node); approval again creates `attempt=2` and recomputes routing; `AI_SUGGEST` records accumulate per attempt | ✅ |
| Timeout fail_open | After moving `wf_ai_task.update_time` back, the 30s sweeper marks FAILED (`timeout`), writes a fallback record and continues via the default branch to the normal approval node | ✅ |
| Failure and retry | `fail_open=false` + upstream 500 → FAILED, instance stays at the AI node with no pending task; non-admin retry 403; admin retry creates `attempt=2` PENDING → completes and advances to the approval node | ✅ |
| Agent node | `tools:["strata_me"]` + `max_tool_steps:3` completes DONE; `ai_tool_call` records `source=WORKFLOW`, `source_ref=task_id`, actor=initiator; delegated call visible in `sys_api_log` (`admin`/200); result written to `wf_process_var` | ✅ |

### 8.4 Front end and documentation

- New `#/strata/ai-actions` page (Pending Actions / PATs / Tools tabs) and top-bar pending badge; AI suggestion card with admin retry in the approval detail; AI node panel in the process designer (`ai_config` validation, output schema, tools, timeout and fail_open).
- Documentation synchronized: 12 services, 10 databases / 73 tables, 185 routes, 22 containers; `docs/04_ai_agent_design*.md` marked implemented; `schema/ai_seed.sql` and `deploy/mysql/init/04_ai_seed.sql` identical.

### 8.5 Open items and notes

- Implemented in the `strata` repository only; `Strata-Go` / `Strata-Web` were not synchronized (per decision).
- `AI_VLLM_BASE_URL` / `AI_VLLM_MODEL` in `deploy/.env` point to the local mock vLLM for E2E; production must use the intranet vLLM endpoint, model and key.
- The `ai` Kafka consumer processes workflow tasks sequentially; scale by running more `ai` instances in the same consumer group if higher throughput is needed.
- Retention policy for `ai_tool_call` / `wf_ai_task` (proposed 180 days), model allowlist and token quota defaults are pending operations confirmation.
