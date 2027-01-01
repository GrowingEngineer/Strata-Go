---
AIGC:
    Label: "1"
    ContentProducer: 001191440300708461136T1XGW3
    ProduceID: b252860a2e9c9bac5fe38f8b13b2301d_e07aa935f85b11f1b4df52540072b1e8
    ReservedCode1: ECArVEVVJ7fHxri1k9ugC99h4qYpP3j8CAjpHe26mZVMJ1mdwOGSqcrxWip/UIQLWmdBJVHghcsFmFt3VT6GvNQ2usMqJECcGUDUaj5FPGVuloDhvsq4f25MoI0PS89m6TSBCN09CyxrwzhhZzGR0Wcj2PZvvcLTTvj2jB320fj7rMJoAcnmthv993w=
    ContentPropagator: 001191440300708461136T1XGW3
    PropagateID: b252860a2e9c9bac5fe38f8b13b2301d_e07aa935f85b11f1b4df52540072b1e8
    ReservedCode2: ECArVEVVJ7fHxri1k9ugC99h4qYpP3j8CAjpHe26mZVMJ1mdwOGSqcrxWip/UIQLWmdBJVHghcsFmFt3VT6GvNQ2usMqJECcGUDUaj5FPGVuloDhvsq4f25MoI0PS89m6TSBCN09CyxrwzhhZzGR0Wcj2PZvvcLTTvj2jB320fj7rMJoAcnmthv993w=
---

> **English** | [中文](./naming_and_conventions.zh.md)

# Naming and Conventions (database split / Kafka Topics / storage naming)

Version: v1.0
Date: 2026-12-15
Status: the three open conventions have been settled with default values and can be executed as-is. For future adjustments, walk through the "change synchronization checklist" in this document item by item so DDL and deployment configuration do not drift.

---

## 1. Convention 1: Database Split (one database per service, 9 in total)

### 1.1 Decision

The former shared `platform_common` database is removed and split into 9 databases on the "one service, one independent database" rule, all with charset `utf8mb4` / `utf8mb4_0900_ai_ci`.

| No. | Database | Owning service | Tables | Notes |
|---|---|---|---|---|
| 1 | `platform_iam` | iam | 13 | Name and table structure unchanged |
| 2 | `platform_wf` | workflow | 11 | Name and table structure unchanged |
| 3 | `biz_oa` | oa | 4 | Name and table structure unchanged |
| 4 | `biz_finance` | finance | 12 | Name and table structure unchanged |
| 5 | `biz_operation` | operation | 6 | Name and table structure unchanged |
| 6 | `biz_bi` | bi | 5 | Name and table structure unchanged (`etl_job` merged into the main schema) |
| 7 | `platform_base` | basedata | 7 | **New**: receives `sys_dict`, `sys_dict_item`, `sys_serial`, `sys_audit_log`, plus the new `sys_api_log` |
| 8 | `platform_file` | file | 3 | **New**: receives `sys_file` |
| 9 | `platform_notify` | notify | 2 | **New empty database**: only `sys_outbox` and `sys_idempotent`; business tables to be added in P5 |

Total: 9 databases, 63 tables (`schema/03_notify.sql` adds 3 business tables to `platform_notify`, 66 in total). `sys_api_log` (API call logs) is a newly added table that lives directly in `platform_base`.

### 1.2 Migration Mapping (former platform_common → new databases)

| Former table | Former owner | New owner |
|---|---|---|
| `sys_dict` | platform_common | platform_base |
| `sys_dict_item` | platform_common | platform_base |
| `sys_serial` | platform_common | platform_base |
| `sys_audit_log` | platform_common | platform_base |
| `sys_file` | platform_common | platform_file |
| `sys_outbox` | platform_common | one copy per database (9 tables in total) |
| `sys_idempotent` | platform_common | one copy per database (9 tables in total) |

The `CREATE DATABASE` statement for `platform_common` and its table ownership have been removed from the DDL; the database no longer appears in any script.

### 1.3 Why One Copy of sys_outbox / sys_idempotent per Database

- **Local transaction boundary**: the value of an outbox is that "business write + message record" commit inside **one local transaction** (Transactional Outbox pattern). If the outbox lived in a shared database, the business write and the message insert would span databases, turning the transaction into a distributed one and directly violating the §9 red line "no two-phase commit".
- **Idempotency deduplication stays local**: `sys_idempotent` deduplicates by the consumer's own key; living in the same database as the consumer's business tables lets "deduplicate + business write" happen in one transaction, avoiding inconsistency between dedup and write under concurrency.
- **Fault isolation**: a shared database becoming unavailable would take down message delivery for every service at once; with separate databases a single failure only affects its own service.
- **Cost**: 18 identically named tables (no database prefix in table names, identical structure), read and written by `pkg/outbox` through the owning service's data source; operational statistics must be aggregated per database. This redundancy is deliberately accepted.

### 1.4 Tables per Database

- `platform_iam` (13): `iam_tenant`, `iam_org`, `iam_org_closure`, `iam_user`, `iam_user_org`, `iam_role`, `iam_user_role`, `iam_permission`, `iam_role_permission`, `iam_data_scope`, `iam_sso_client`, `sys_outbox`, `sys_idempotent`
- `platform_wf` (11): `wf_form_def`, `wf_process_def`, `wf_process_node`, `wf_process_edge`, `wf_process_inst`, `wf_process_var`, `wf_process_task`, `wf_process_record`, `wf_process_cc`, `sys_outbox`, `sys_idempotent`
- `biz_oa` (4): `oa_leave`, `oa_document`, `sys_outbox`, `sys_idempotent`
- `biz_finance` (12): `fin_account`, `fin_period`, `fin_budget`, `fin_budget_exec`, `fin_invoice`, `fin_expense`, `fin_expense_item`, `fin_payment`, `fin_voucher`, `fin_voucher_entry`, `sys_outbox`, `sys_idempotent`
- `biz_operation` (6): `op_contract`, `op_project`, `op_target`, `op_biz_data`, `sys_outbox`, `sys_idempotent`
- `biz_bi` (4): `bi_metric_def`, `bi_dashboard`, `sys_outbox`, `sys_idempotent`
- `platform_base` (7): `sys_dict`, `sys_dict_item`, `sys_serial`, `sys_audit_log`, `sys_api_log`, `sys_outbox`, `sys_idempotent`
- `platform_file` (3): `sys_file`, `sys_outbox`, `sys_idempotent`
- `platform_notify` (2): `sys_outbox`, `sys_idempotent`

---

## 2. Convention 2: Kafka Topic Naming

### 2.1 Decision

Uniform format: `platform.<domain>.<event>.v1`

- Fixed prefix `platform`, matching the `KAFKA_TOPIC_PREFIX` environment variable.
- `<domain>` takes the same name as the directory under `app/`, exactly these 10: `iam`, `workflow`, `oa`, `finance`, `operation`, `bi`, `etl`, `notify`, `file`, `basedata`.
- `<event>` is a dot-separated lowercase past-tense phrase describing a fact that has already happened (e.g. `process.completed`, `voucher.posted`).
- The version suffix `.v1` is mandatory; a structurally incompatible change bumps `.v2` and runs both versions in parallel before retiring the old one.

### 2.2 Examples

| Scenario | Topic |
|---|---|
| Process approval completed | `platform.workflow.process.completed.v1` |
| Process task created (todo) | `platform.workflow.task.created.v1` |
| Voucher posted | `platform.finance.voucher.posted.v1` |
| Contract signed | `platform.operation.contract.signed.v1` |
| Project approved | `platform.operation.project.approved.v1` |
| Attachment upload completed | `platform.file.uploaded.v1` |
| In-app/e-mail notification dispatched | `platform.notify.message.dispatch.v1` |
| CDC change event (etl ingestion) | `platform.etl.cdc.changed.v1` |
| Dictionary change broadcast | `platform.basedata.dict.changed.v1` |

### 2.3 Constraints

- Cross-domain shared topics (such as `common.*`, `platform_common.*`) are forbidden; shared semantics are split into the respective domains or carried by topics with explicit ownership such as `platform.notify` / `platform.basedata`.
- Any `_` in a topic name is considered non-compliant (Kafka metric names would clash with consumer groups); always use `.`.
- The prefix may be overridden through `KAFKA_TOPIC_PREFIX` for multi-environment isolation, but the `<domain>.<event>.v1` structure must not change.

---

## 3. Convention 3: MinIO and ClickHouse Naming

### 3.1 MinIO buckets (exactly two)

| Bucket | Purpose | Used by |
|---|---|---|
| `platform-file` | Business attachments: document attachments, invoice images, official document bodies, preview thumbnails | file service (`MINIO_BUCKET`) |
| `platform-archive` | Archive and export: historical attachment archive, report export packages, cold data dumps | file service (`MINIO_BUCKET_ARCHIVE`), bi export |

Buckets are not split per service or per tenant; tenant/business isolation is achieved through object key prefixes, e.g. `t1/oa/2026/12/{fileId}`.

### 3.2 ClickHouse

| Object | Name | Notes |
|---|---|---|
| Database | `bi` | Database used by the bi service (`CLICKHOUSE_DB=bi`) |
| Detail table | `bi_detail` | Fact details after etl cleansing, partitioned by event/business type |
| Aggregate table | `bi_agg` | Pre-aggregated metric results for dashboards and large screens |

Only these two tables are exposed as external query entry points; temporary and staging tables are prefixed `tmp_` / `stg_`, limited to etl internal use and never exposed.

---

## 4. Change Synchronization Checklist (files that must change together)

| Change | Must be updated together | Verification |
|---|---|---|
| Database name / new database / table ownership | ① `schema/mysql_schema.sql` (`CREATE DATABASE IF NOT EXISTS`, `USE`, table ownership, header comment) ② `deploy/mysql/init/01_schema.sql` (copied from ①) ③ `DB_NAME` of the matching service in `deploy/docker-compose.yml` ④ `docs/system_architecture_design.md` §3.1 database list and the "Database" column of the §3 service list ⑤ tables 1.1 / 1.4 in this document | Import into MySQL succeeds; `grep DB_NAME docker-compose.yml` matches actual database names one to one |
| Whether outbox / idempotent is one copy per database | ① table creation blocks per database in `schema/mysql_schema.sql` ② `deploy/mysql/init/01_schema.sql` ③ section 1.3 here ④ architecture design §3.1 | Each database has exactly one `sys_outbox` and one `sys_idempotent` |
| Kafka topic prefix / domain / version | ① `KAFKA_TOPIC_PREFIX` in `deploy/docker-compose.yml` (shared anchor `x-app-common`'s `&app-env`) ② topic constants in each service (built from the prefix per `pkg/mqx`) ③ architecture design §3.2 and the note below the §8 interaction matrix ④ chapter 2 here | `docker compose config` succeeds; `grep KAFKA_TOPIC_PREFIX` shows it in every service |
| New Kafka domain (new service) | ① `app/<new-service>/` directory ② new service environment variables in `deploy/docker-compose.yml` ③ the domain list in 2.1 here ④ architecture design §3.1 / §3.2 | Topic domain and app directory name must be identical |
| MinIO bucket name or new bucket | ① `MINIO_BUCKET` / `MINIO_BUCKET_ARCHIVE` of the file service in `deploy/docker-compose.yml` ② file service configuration ③ 3.1 here ④ architecture design §3.2 | Bucket names must not contain uppercase letters or underscores (S3 compatibility) |
| ClickHouse database/table rename | ① `CLICKHOUSE_DB` of the bi service in `deploy/docker-compose.yml` ② `deploy/clickhouse/init/01_bi.sql` (same content as `schema/04_bi_clickhouse.sql`) ③ target table names written by etl ④ 3.2 here ⑤ architecture design §3.2 | Database `bi` and tables `bi_detail` / `bi_agg` consistent in all places |

---

## 5. Current Implementation Status

- DDL: `schema/mysql_schema.sql` holds 9 databases / 63 tables (including `sys_api_log`, `biz_bi.etl_job`, the `sys_file` direct-upload/soft-delete columns, `wf_process_inst.origin_inst_id`, `wf_process_node` coordinate columns and `sys_outbox.idx_topic` in every database). All statements use `IF NOT EXISTS` and are rerunnable; `deploy/mysql/init/01_schema.sql` is an identical copy (same SHA1), and `03_notify.sql` adds 3 tables for 66 in total.
- Deployment: `deploy/docker-compose.yml` now maps notify→`platform_notify`, file→`platform_file`, basedata→`platform_base`, adds `MINIO_BUCKET_ARCHIVE` for file, `KAFKA_TOPIC_PREFIX` to the shared anchor and `CLICKHOUSE_DB` for bi; `docker compose config` validates.
- Kafka: peer topics are assembled by `pkg/mqx.TopicFor` as `<KAFKA_TOPIC_PREFIX>.<domain>.<event>.v1`; `workflow` publishes `platform.workflow.process.completed.v1` and `platform.workflow.task.created.v1`, and oa/finance/operation/notify subscribe to the same names, consistent with chapter 2.
- In place: `platform_notify` business tables (`03_notify.sql`), `platform-archive` bucket initialization (ensured by the file service at startup) and the ClickHouse `bi` DDL (`schema/04_bi_clickhouse.sql` = `deploy/clickhouse/init/01_bi.sql`).
*Content generated by AI, for reference only.*
