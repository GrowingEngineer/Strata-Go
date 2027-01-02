---
AIGC:
    Label: "1"
    ContentProducer: 001191440300708461136T1XGW3
    ProduceID: b252860a2e9c9bac5fe38f8b13b2301d_4b3f50da00d811f29b6352540072b1e8
    ReservedCode1: UngyjUO5LIrM29xTeeiBDASEpjvFSxsmK0gF2WsOK6yyzAnnOt07uGa81RYaCTsmLcRgZIzaQ6YrPj4ECEHQ8PKz7tpTXjvIA3b91P4tgCtNCcThvMxuAoW7fZhRigyRD+PqXA5eh49N424r4Rfz/jYD+zNhozICvGSUvsAvRVpDjKvJEhjLhdsZI1k=
    ContentPropagator: 001191440300708461136T1XGW3
    PropagateID: b252860a2e9c9bac5fe38f8b13b2301d_4b3f50da00d811f29b6352540072b1e8
    ReservedCode2: UngyjUO5LIrM29xTeeiBDASEpjvFSxsmK0gF2WsOK6yyzAnnOt07uGa81RYaCTsmLcRgZIzaQ6YrPj4ECEHQ8PKz7tpTXjvIA3b91P4tgCtNCcThvMxuAoW7fZhRigyRD+PqXA5eh49N424r4Rfz/jYD+zNhozICvGSUvsAvRVpDjKvJEhjLhdsZI1k=
---

> **English** | [中文](./02_deployment_and_startup.zh.md)

# Enterprise Integrated Strata · Deployment and Startup Guide

> Target environment: macOS (Apple Silicon / Intel), local development and integration. Production deployment only needs different data sources and secrets; processes start the same way.
> Project root: `/Users/chenghong/GolandProjects/strata`

## 1. Prerequisites

| Item | Requirement | Check command |
| --- | --- | --- |
| Docker | Docker Desktop running (local path `/Applications/Docker.app/Contents/Resources/bin`, must be on PATH) | `docker ps` |
| Go | 1.26.5 | `go version` |
| Network proxy | `GOPROXY=https://goproxy.cn,direct` is recommended for the first dependency download | `go env GOPROXY` |
| Ports | 8080-8091 free; 3306/6379/2379/9092/8123/9000/9005/9090/3000/3100/4317 unused | `lsof -nP -iTCP:8080 -sTCP:LISTEN` |

## 2. Configuration: `deploy/.env`

118 variables in total (v1.2 added 29: 24 notify external channels + 5 file reaper settings; v1.3 added 11 AI-related variables). `scripts/start-all.sh` sources the file and injects it into each process. Groups:

### 2.1 Runtime and Secrets

| Variable | Current value | Notes |
| --- | --- | --- |
| `ENV` / `STRATA_ENV` | dev | Runtime environment identifier |
| `LOG_LEVEL` | info | Log level |
| `DATA_ROOT` | `/Users/chenghong/GolandProjects/strata/strata-data` | Root directory for container data |
| `JWT_SECRET` | `dev-jwt-secret-please-change-0123456789` | **One secret for the whole strata**: issued by iam and verified by gateway and every service; a mismatch causes 401 |
| `JWT_ISSUER` | strata | Token issuer |
| `JWT_ACCESS_TTL` | 2h | Access token lifetime |
| `IDGEN_NODE_ID` | — | Snowflake node ID, must be unique per instance |

### 2.2 Data Sources

`DB_DRIVER`, `DB_MAX_OPEN_CONNS`, `DB_MAX_IDLE_CONNS`, `DB_CONN_MAX_LIFETIME`, plus 10 DSNs:

`DB_DSN_IAM`, `DB_DSN_WORKFLOW`, `DB_DSN_OA`, `DB_DSN_FINANCE`, `DB_DSN_OPERATION`, `DB_DSN_BASEDATA`, `DB_DSN_FILE`, `DB_DSN_NOTIFY`, `DB_DSN_BI`, `DB_DSN_ETL`, `DB_DSN_AI` (`strata_ai`)

Format: `strata:Strata@2026@tcp(127.0.0.1:3306)/<db>?charset=utf8mb4&parseTime=true&loc=Local`

Also `CLICKHOUSE_DSN=clickhouse://default:@127.0.0.1:9000/bi`, `REDIS_ADDR`/`REDIS_PASSWORD`/`REDIS_DB`, `KAFKA_BROKERS=127.0.0.1:9092` (for host processes).

The gateway additionally reads an optional `DB_DSN` pointing at `strata_base`; when set and reachable, it persists API call logs into `sys_api_log` asynchronously in batches, otherwise it only emits structured access logs (compose injects this variable for the gateway).
`MYSQL_ROOT_PASSWORD`/`MYSQL_USER`/`MYSQL_PASSWORD` are used by compose initialization.

### 2.3 Object Storage

`MINIO_ENDPOINT=127.0.0.1:9005`, `MINIO_ACCESS_KEY`, `MINIO_SECRET_KEY`, `MINIO_USE_SSL=false`, `MINIO_BUCKET_FILE=strata-file`, `MINIO_BUCKET_ARCHIVE=strata-archive`.

### 2.4 Ports

`GATEWAY_HTTP_PORT=8080`, `IAM_HTTP_PORT=8081`, `WORKFLOW_HTTP_PORT=8082`, `OA_HTTP_PORT=8083`, `FINANCE_HTTP_PORT=8084`, `FILE_HTTP_PORT=8085`, `NOTIFY_HTTP_PORT=8086`, `OPERATION_HTTP_PORT=8087`, `BI_HTTP_PORT=8088`, `ETL_HTTP_PORT=8089`, `BASEDATA_HTTP_PORT=8090`.
Note: the operation service code still reads the port variable named `FINANCE_HTTP_PORT` (`app/operation/cmd/main.go:49`); `scripts/start-all.sh` exports the value of `OPERATION_HTTP_PORT` as `FINANCE_HTTP_PORT` before starting it. When starting operation manually on its own, you must set `FINANCE_HTTP_PORT=8087` explicitly, otherwise it will compete with finance for 8084.

### 2.5 Service Interconnect and Processes

| Variable | Value | Notes |
| --- | --- | --- |
| `GATEWAY_BASE_URL` | `http://127.0.0.1:8080` | Unified entry for business calls |
| `WORKFLOW_DIRECT_URL` | `http://127.0.0.1:8082` | **Direct connection for background polling only**, bypassing gateway session checks |
| `GATEWAY_RATE_QPS` | — | Gateway rate limit in QPS |
| `WF_PROCESS_CODE_DOC` / `_LEAVE` / `_EXPENSE` / `_PAYMENT` / `_CONTRACT` | `oa_doc` / `oa_leave` / `fin_expense` / `fin_payment` / `op_contract` | Process code for each business document; must match a published workflow definition |
| `OA_POLL_INTERVAL_SECONDS` / `FINANCE_POLL_INTERVAL_SECONDS` / `OPERATION_POLL_INTERVAL_SECONDS` | 60 / 60 / 60 | Fallback status polling interval when Kafka is unavailable |

### 2.6 Events, Integration and Observability

`KAFKA_CLIENT_ID`/`KAFKA_GROUP_ID`/`KAFKA_WRITE_TIMEOUT`, `OUTBOX_MODE=kafka`, `OUTBOX_INTERVAL=2s`, `OUTBOX_BATCH_SIZE=50`, `OUTBOX_ONCE=false`;
`ETL_INTERVAL_SECONDS=60`, `ETL_BOOTSTRAP_TENANT_ID`, `NOTIFY_EVENT_DEFAULT_RECEIVER`, `FINANCE_AUTO_CONSUME`;
`OTEL_ENABLED=false`, `OTEL_ENDPOINT`, `OTEL_SAMPLE_RATIO`, `GRAFANA_PASSWORD`.

### 2.6.1 AI Agent (new in v1.3, 11 items)

| Variable | Default | Notes |
|---|---|---|
| `INTERNAL_API_TOKEN` | empty | Token for service-to-service `/internal/*` endpoints (`X-Internal-Token`), shared by ai / iam / workflow; when empty, all internal endpoints return 401 |
| `AI_VLLM_BASE_URL` | empty | Intranet vLLM endpoint (OpenAI-compatible `/v1/chat/completions`); when empty, AI node tasks fail with a not-configured error |
| `AI_VLLM_MODEL` | empty | Default model name |
| `AI_VLLM_API_KEY` | empty | Optional vLLM API key |
| `AI_VLLM_ALLOWED_MODELS` | empty | Model allowlist (comma-separated, empty means unrestricted); workflow validates `ai_config.model`, the ai consumer rejects models outside the list |
| `AI_VLLM_TIMEOUT_MS` | 30000 | Per-request LLM timeout (ms) |
| `AI_MAX_TOKENS` | 1024 | Max generated tokens per request |
| `AI_TOOL_RESULT_MAX_BYTES` | 32768 | Max bytes of a tool result fed back to the model (truncated beyond) |
| `AI_WEB_BASE_URL` | `http://localhost:5173` | Web base URL used to build `confirm_url` for pending actions (`#/strata/ai-actions`) |

The remaining 2 items are `DB_DSN_AI` in 2.2 and `AI_HTTP_PORT` in 2.4. Compose additionally injects `KAFKA_GROUP_ID=ai-workflow-request`, `GATEWAY_BASE_URL`, `IAM_BASE_URL` and `WORKFLOW_BASE_URL` into `ai`; `workflow` and `iam` receive the same `INTERNAL_API_TOKEN`.

### 2.7 notify External Channels (new, 24 items)

External channels are **all disabled by default**; only `INBOX` (in-app messages) is reachable by default. A disabled channel keeps `send_status=0` and does not increment retry counts when a message arrives — nothing is faked as sent. Enabling a channel takes effect immediately, no code changes needed.

| Group | Variable | Default | Notes |
|---|---|---|---|
| Dispatch job | `NOTIFY_DISPATCH_ENABLED` | true | Master switch of the pending-message scan job |
| | `NOTIFY_DISPATCH_INTERVAL_SECONDS` | 30 | Scan interval |
| | `NOTIFY_DISPATCH_BATCH_SIZE` | 50 | Rows per batch |
| | `NOTIFY_DISPATCH_MAX_RETRY` | 3 | Beyond the limit sets `send_status=2` (terminal failure) |
| E-mail | `NOTIFY_EMAIL_ENABLED` | false | HOST/PORT/FROM must all be filled before enabling |
| | `NOTIFY_EMAIL_HOST` / `NOTIFY_EMAIL_PORT` | empty / 587 | SMTP host and port |
| | `NOTIFY_EMAIL_USERNAME` / `NOTIFY_EMAIL_PASSWORD` | empty / empty | SMTP credentials; leave empty to skip authentication |
| | `NOTIFY_EMAIL_FROM` / `NOTIFY_EMAIL_DEFAULT_TO` | empty / empty | Sender / fallback recipient |
| | `NOTIFY_EMAIL_SECURITY` | starttls | `starttls` / `tls` / `plain` |
| | `NOTIFY_EMAIL_TIMEOUT_SECONDS` | 10 | Send timeout |
| SMS | `NOTIFY_SMS_ENABLED` | false | Provider HTTP API |
| | `NOTIFY_SMS_ENDPOINT` / `NOTIFY_SMS_TOKEN` | empty / empty | Endpoint URL / Bearer token |
| | `NOTIFY_SMS_SIGN` / `NOTIFY_SMS_TEMPLATE_CODE` | empty / empty | Signature / template code |
| | `NOTIFY_SMS_DEFAULT_TO` / `NOTIFY_SMS_TIMEOUT_SECONDS` | empty / 10 | Fallback phone number / timeout |
| Webhook | `NOTIFY_WEBHOOK_ENABLED` | false | POST JSON, 2xx counts as success |
| | `NOTIFY_WEBHOOK_DEFAULT_URL` / `NOTIFY_WEBHOOK_TOKEN` | empty / empty | Callback URL / Bearer token |
| | `NOTIFY_WEBHOOK_TIMEOUT_SECONDS` | 10 | Timeout |

`GET /healthz` (notify) returns a `channels` array listing `enabled` and the reason a channel is off, for on-site troubleshooting.
There is currently no user e-mail/phone profile table, so delivery targets fall back to each channel's `DEFAULT_TO`; once user profiles exist, only the adapter's `ResolveTarget` needs to change.

### 2.8 file Incomplete Direct-Upload Reaper (new, 5 items)

| Variable | Default | Notes |
|---|---|---|
| `FILE_REAPER_ENABLED` | true | Reaper job switch |
| `FILE_REAPER_INTERVAL_SECONDS` | 86400 | Scan interval (24h) |
| `FILE_PENDING_UPLOAD_TTL_SECONDS` | 86400 | Expiry threshold for incomplete direct uploads (24h) |
| `FILE_REAPER_BATCH_SIZE` | 200 | Rows per batch |
| `FILE_REAPER_DRY_RUN` | false | When true only counts, deletes no objects and writes nothing — for pre-release rehearsal |

Reaper semantics: `upload_status=0` and expired → check whether the MinIO object exists → delete the object → write back `upload_status=2`, `deleted=1` (condition `deleted=0 AND upload_status=0` guarantees idempotency).
**The record is written back only if the object was deleted successfully or did not exist at all**; if deletion fails the record stays unchanged until the next round, so "record reaped but object still there" cannot happen.
`sys_file.upload_status` values: `0=Upload Pending`, `1=Completed`, `2=Reaped`.

## 3. Starting Middleware

```bash
cd /Users/chenghong/GolandProjects/strata/deploy
docker compose --env-file .env up -d
docker ps            # expect 10 containers Up: mysql redis etcd kafka clickhouse minio prometheus grafana loki tempo
```

On first start MySQL automatically runs `deploy/mysql/init/`:

| File | Purpose |
| --- | --- |
| `01_schema.sql` (1262 lines) | Full DDL for 10 databases / 70 tables (same SHA1 as `schema/mysql_schema.sql`) |
| `02_grants.sql` (19 lines) | Grants the `strata` account access to all 10 databases (with `_` escaped) |
| `03_notify.sql` (64 lines) | Incremental notify tables (73 tables together with 01) |
| `04_ai_seed.sql` (113 lines) | Seed for the 17 built-in tools in `strata_ai.ai_tool` (idempotent, same content as `schema/ai_seed.sql`) |

ClickHouse runs `deploy/clickhouse/init/01_bi.sql` on first start (86 lines, creates database `bi` and 4 tables).

> ⚠️ **Data directory status**: `DATA_ROOT` in `deploy/.env` already points to the new directory `strata-data`, but running containers are still mounted on the old path `/Users/chenghong/workSpace/strata-data` (check with `docker inspect strata-mysql`). Switching requires `docker compose down` and recreating containers with the new `DATA_ROOT`; this is a data migration, so back up `strata-data/mysql` first.

All incremental scripts under `schema/` have been merged into the baseline `schema/mysql_schema.sql` (`sys_file` direct-upload/soft-delete columns, `wf_process_inst.origin_inst_id`, `wf_process_cc.idx_inst`, `sys_outbox.idx_topic`, `wf_process_node` coordinate columns, `biz_bi.etl_job`): a new database only needs `init/01_schema.sql` + `03_notify.sql` + `04_ai_seed.sql` to get the full 73 tables and 17 AI tool seeds (existing databases also need `ALTER TABLE strata_wf.wf_process_node ADD COLUMN ai_config JSON ...`, because `CREATE TABLE IF NOT EXISTS` does not add columns), and existing databases can rerun the baseline to add missing columns/indexes (all use `IF NOT EXISTS`).

```
schema/mysql_schema.sql               # baseline (same as init/01_schema.sql, rerunnable)
schema/03_notify.sql                  # notify tables increment (idempotent)
schema/ai_seed.sql                    # AI tool seeds (same as deploy/mysql/init/04_ai_seed.sql)
schema/04_bi_clickhouse.sql           # ClickHouse database bi, 4 tables (same as deploy/clickhouse/init/01_bi.sql)
schema/seed_dev.sql                   # development seed data (admin account, base dictionaries)
# The following are historical incremental scripts, already merged into the baseline, kept for auditing old database upgrades:
schema/2026_12_23_wf_p2_increment.sql # process P2 increment (ALTER not idempotent; do not rerun on databases already patched)
schema/2026_12_23_file_increment.sql  # file increment (checks information_schema per column, idempotent)
schema/05_bi_mysql.sql                # biz_bi metadata tables (including etl_job, merged into the baseline)
```

## 4. Starting Services (containerized, current default)

All Go services are packaged into one image `strata-go:local` and orchestrated by compose together with the middleware,
**22 containers** in total: 6 middleware + 12 HTTP services + 4 outboxd dispatchers.

```bash
cd /Users/chenghong/GolandProjects/strata

# 1. Cross-compile 13 linux/arm64 static binaries into go/bin/ (12 HTTP services + outbox, a few seconds)
bash go/build.sh

# 2. Build the runtime image (once only, shared by all 13 binaries)
cd deploy
docker compose --env-file .env build

# 3. Start everything (middleware + 12 services + 4 outboxd)
docker compose --env-file .env up -d

# 4. Restart a single service
docker compose --env-file .env up -d --no-deps --force-recreate oa
```

Each service's startup parameters are injected by the compose `environment` section; key conventions:

| Convention | Notes |
|---|---|
| Shared image + `command` | All 13 binaries live under `/app/bin/` in the same image; each service uses `command` to pick which one to start |
| Service-name addressing | Inside containers always use service names (`mysql:3306`, `workflow:8082`), never `127.0.0.1` |
| `IDGEN_NODE_ID` | Unique per service (gateway=1 … basedata=11, ai=12) to avoid snowflake ID collisions across containers |
| `CLICKHOUSE_DSN` | Must be the full DSN `clickhouse://default:@clickhouse:9000/bi` |
| `MINIO_ENDPOINT` | `minio:9000` inside containers (mapped to 9005 on the host) |
| `outboxd` | One container per database, each pointed at its own database via `OUTBOX_DB_DSN` |
| `gateway` — `DB_DSN` | Points at `strata_base` so the gateway can persist API call logs into `sys_api_log`; optional (leave unset to keep access logs only) |

Port mapping: `gateway` is exposed as `8080:8080`; all other services use `127.0.0.1:<port>:<port>`, for host debugging only.

### 4.1 Host-Process Mode (kept for debugging without Docker)

```bash
make build                    # compile into temp/bin
make run-all                  # start 12 services + outbox dispatcher in the background
bash scripts/start-all.sh iam finance   # start only the given services
```

In this mode artifacts go to `temp/bin/`, `temp/logs/`, `temp/run/`.
**Note**: the two modes conflict on ports, so stop the other one before switching.

## 5. Health Checks and Shutdown

```bash
# Container mode
docker compose --env-file .env ps          # container status (expect 22 Up, business services healthy)
docker compose --env-file .env stop        # stop
docker compose --env-file .env down        # stop and remove containers (volumes untouched)

# Common (works in both modes, via host ports)
make health
bash scripts/health.sh
```

Expected output: all 12 services return 200, and MySQL/Redis/Kafka/ClickHouse/MinIO/etcd/Tempo are all reachable.
Tempo now exposes `127.0.0.1:3200` (`/status` returns the version).

## 6. Makefile Targets

| Target | Purpose |
| --- | --- |
| `help` | List all targets |
| `build` / `vet` / `fmt` / `fmt-check` / `test` / `tidy` | Build, static checks, format, format check (`gofmt -l app pkg` must be empty), tests, dependency tidy |
| `gen-proto` | Generate protobuf code into `gen/go` |
| `run` / `list` | Start a single service in the foreground / list services |
| `run-all` / `stop-all` | Start all in the background / stop all |
| `health` | Health summary |
| `clean` | Remove build artifacts |

## 7. Troubleshooting

| Symptom | Cause | Resolution |
| --- | --- | --- |
| Every endpoint except login returns 401 / 40101 | `JWT_SECRET` mismatch, or a stale local process on 8080/8081 using another secret | Check `deploy/.env` against the process's actual env; find and kill the occupant with `lsof -nP -iTCP:8080 -sTCP:LISTEN` |
| outbox logs `dial tcp: lookup kafka: no such host` | Kafka `advertised.listeners` only had `kafka:9092`, unresolvable from the host | **Resolved (2026-12-26)**: compose uses dual listeners (INTERNAL `kafka:9092` / HOST `127.0.0.1:9092`, host mapping `9092:9094`); containers restarted; approval write-back measured at 1-1.5 s |
| Business document stays RUNNING after approval | Kafka event not delivered, or polling rejected by gateway session check | Confirm `WORKFLOW_DIRECT_URL` is effective; check `temp/logs/<svc>.log` for `40101 Session expired` (meaning it went through the gateway); fallback polling takes at most about 60-70 s |
| Generating a voucher for an expense returns 412 | A voucher was already generated for this expense | Check `fin_expense.voucher_id`; a genuine duplicate is expected protection |
| Posting a voucher returns 404 | An expense ID was passed while the voucher ID lives in `expense.voucher_id` | Call `/api/v1/finance/vouchers/{id}/post` with `voucher_id` |
| Contract process code mismatch after submit | `WF_PROCESS_CODE_CONTRACT` differs from the published definition code | Fixed to `op_contract`; keep env in sync when the definition changes |
| `make health` reports Tempo 3200 | Tempo does not expose a health endpoint | Ignore, or probe the OTLP port 4317 |
| MySQL connection refused | `strata` account not granted or wrong DSN password | Rerun `deploy/mysql/init/02_grants.sql` |
| AI node task stays PENDING / FAILED | `AI_VLLM_BASE_URL`/`AI_VLLM_MODEL` missing, `ai` container cannot reach vLLM, or `INTERNAL_API_TOKEN` mismatch | Check `docker logs strata-ai`; `GET /healthz` on each service includes `ai`; on 401 for internal endpoints check `INTERNAL_API_TOKEN` |
| MCP call returns 401 `MCP_REQUIRES_PAT` | JWT used on `/api/v1/ai/mcp`, or PAT invalid/expired/revoked | Use a `plat_pat_` PAT; the plaintext is shown only once at creation |
*Content generated by AI, for reference only.*
