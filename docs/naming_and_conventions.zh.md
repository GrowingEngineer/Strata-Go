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

> **中文** | [English](./naming_and_conventions.md)

# 命名与默认口径（库划分 / Kafka Topic / 存储命名）

版本：v1.0
日期：2026-12-15
状态：三项待定口径已按默认值拍定，可直接执行；后续如需调整，按本文「变更同步清单」逐项改，避免 DDL 与部署配置漂移。

---

## 1. 口径一：库划分（一服务一库，共 10 库）

### 1.1 决定

取消原 `strata_common` 共享库，按「一个服务一个独立库」拆分为 10 个库，字符集统一 `utf8mb4` / `utf8mb4_0900_ai_ci`。

| 序号 | 库名 | 归属服务 | 表数 | 说明 |
|---|---|---|---|---|
| 1 | `strata_iam` | iam | 13 | 库名与表结构保持不变 |
| 2 | `strata_wf` | workflow | 12 | 库名与表结构保持不变（V1 新增 `wf_ai_task`，`wf_process_node` 新增 `ai_config` 列） |
| 3 | `biz_oa` | oa | 4 | 库名与表结构保持不变 |
| 4 | `biz_finance` | finance | 12 | 库名与表结构保持不变 |
| 5 | `biz_operation` | operation | 6 | 库名与表结构保持不变 |
| 6 | `biz_bi` | bi | 5 | 库名与表结构保持不变（`etl_job` 已并入主 schema） |
| 7 | `strata_base` | basedata | 7 | **新建**：迁入 `sys_dict`、`sys_dict_item`、`sys_serial`、`sys_audit_log`，并新增 `sys_api_log` |
| 8 | `strata_file` | file | 3 | **新建**：迁入 `sys_file` |
| 9 | `strata_notify` | notify | 2 | **新建空库**：仅 `sys_outbox`、`sys_idempotent`，业务表待 P5 补充 |
| 10 | `strata_ai` | ai | 6 | **V1 新增**：`ai_tool`、`ai_tool_call`、`ai_pending_action`、`ai_pat` + 2 张事务表 |

合计 10 库、70 张表（另 `schema/03_notify.sql` 为 `strata_notify` 增量 3 张业务表，合计 73 张）；其中 `sys_api_log`（接口调用日志）为新增表，直接归属 `strata_base`。

### 1.2 迁移映射（原 strata_common → 新库）

| 原表 | 原归属 | 新归属 |
|---|---|---|
| `sys_dict` | strata_common | strata_base |
| `sys_dict_item` | strata_common | strata_base |
| `sys_serial` | strata_common | strata_base |
| `sys_audit_log` | strata_common | strata_base |
| `sys_file` | strata_common | strata_file |
| `sys_outbox` | strata_common | 10 个库各一份（共 10 张） |
| `sys_idempotent` | strata_common | 10 个库各一份（共 10 张） |

`strata_common` 建库语句与其表归属已从 DDL 中删除，脚本内不再出现该库。

### 1.3 为什么 sys_outbox / sys_idempotent 每库一份

- **本地事务边界**：outbox 的价值在于「业务写入 + 消息记录」在**同一个本地事务**内提交（Transactional Outbox 模式）。若 outbox 单独放一个公共库，业务写入与消息落库跨库，事务退化为分布式事务，直接违背 §9 红线「不使用两阶段提交」。
- **幂等判重就近**：`sys_idempotent` 按消费者自己的去重键判重，与消费者业务表同库可在同一事务内完成「判重 + 业务写入」，避免并发下判重与写入不一致。
- **故障域隔离**：公共库一旦不可用会同时打挂全部服务的消息投递；分库后单库故障只影响自身服务。
- **代价**：20 张同名表（表名不加库前缀，结构完全一致），由 `pkg/outbox` 通过本服务数据源读写；运维统计需按库汇总。这是刻意接受的冗余。

### 1.4 库内表清单

- `strata_iam`（13）：`iam_tenant`、`iam_org`、`iam_org_closure`、`iam_user`、`iam_user_org`、`iam_role`、`iam_user_role`、`iam_permission`、`iam_role_permission`、`iam_data_scope`、`iam_sso_client`、`sys_outbox`、`sys_idempotent`
- `strata_wf`（12）：`wf_form_def`、`wf_process_def`、`wf_process_node`、`wf_process_edge`、`wf_process_inst`、`wf_process_var`、`wf_process_task`、`wf_process_record`、`wf_process_cc`、`wf_ai_task`、`sys_outbox`、`sys_idempotent`
- `biz_oa`（4）：`oa_leave`、`oa_document`、`sys_outbox`、`sys_idempotent`
- `biz_finance`（12）：`fin_account`、`fin_period`、`fin_budget`、`fin_budget_exec`、`fin_invoice`、`fin_expense`、`fin_expense_item`、`fin_payment`、`fin_voucher`、`fin_voucher_entry`、`sys_outbox`、`sys_idempotent`
- `biz_operation`（6）：`op_contract`、`op_project`、`op_target`、`op_biz_data`、`sys_outbox`、`sys_idempotent`
- `biz_bi`（5）：`bi_metric_def`、`bi_dashboard`、`etl_job`、`sys_outbox`、`sys_idempotent`
- `strata_base`（7）：`sys_dict`、`sys_dict_item`、`sys_serial`、`sys_audit_log`、`sys_api_log`、`sys_outbox`、`sys_idempotent`
- `strata_file`（3）：`sys_file`、`sys_outbox`、`sys_idempotent`
- `strata_notify`（2）：`sys_outbox`、`sys_idempotent`
- `strata_ai`（6）：`ai_tool`、`ai_tool_call`、`ai_pending_action`、`ai_pat`、`sys_outbox`、`sys_idempotent`

---

## 2. 口径二：Kafka Topic 命名

### 2.1 决定

统一格式：`strata.<域>.<事件>.v1`

- 固定前缀 `strata`，与 `KAFKA_TOPIC_PREFIX` 环境变量一致。
- `<域>` 取值与 `app/` 目录同名，仅此 11 个：`iam`、`workflow`、`oa`、`finance`、`operation`、`bi`、`etl`、`notify`、`file`、`basedata`、`ai`。
- `<事件>` 用点分小写过去时短语，描述已发生的事实（如 `process.completed`、`voucher.posted`）。
- 版本后缀 `.v1` 必带；结构不兼容变更时升 `.v2`，新旧并行一段时间后下线旧版本。

### 2.2 示例

| 场景 | Topic |
|---|---|
| 流程审批完成 | `strata.workflow.process.completed.v1` |
| 流程任务创建（待办） | `strata.workflow.task.created.v1` |
| 凭证记账完成 | `strata.finance.voucher.posted.v1` |
| 合同签订 | `strata.operation.contract.signed.v1` |
| 项目立项通过 | `strata.operation.project.approved.v1` |
| 附件上传完成 | `strata.file.uploaded.v1` |
| 站内信/邮件通知投递 | `strata.notify.message.dispatch.v1` |
| CDC 变更事件（etl 入湖） | `strata.etl.cdc.changed.v1` |
| 字典变更广播 | `strata.basedata.dict.changed.v1` |
| 流程 AI 节点任务请求 | `strata.ai.workflow.request.v1` |

### 2.3 约束

- 禁止跨域共享主题（如 `common.*`、`strata_common.*`）；共享语义拆到各自的域，或由 `strata.notify` / `strata.basedata` 承担明确职责的主题。
- 主题名中出现 `_` 一律视为不合规（Kafka 指标名会与消费者组混淆），统一用 `.`。
- 允许通过 `KAFKA_TOPIC_PREFIX` 覆盖前缀用于多环境隔离，但不得改变 `<域>.<事件>.v1` 结构。

---

## 3. 口径三：MinIO 与 ClickHouse 命名

### 3.1 MinIO bucket（固定两个）

| bucket | 用途 | 使用者 |
|---|---|---|
| `strata-file` | 业务附件：单据附件、发票影像、公文正文、预览缩略图 | file 服务（`MINIO_BUCKET`） |
| `strata-archive` | 归档与导出：历史附件归档、报表导出包、冷数据转储 | file 服务（`MINIO_BUCKET_ARCHIVE`）、bi 导出 |

不按服务或按租户分桶；租户/业务隔离通过对象 key 前缀实现，例如 `t1/oa/2026/12/{fileId}`。

### 3.2 ClickHouse

| 对象 | 命名 | 说明 |
|---|---|---|
| 库 | `bi` | bi 服务连接库（`CLICKHOUSE_DB=bi`） |
| 明细表 | `bi_detail` | etl 清洗后的事实明细，按事件/业务类型分区 |
| 聚合表 | `bi_agg` | 指标预聚合结果，供大屏与看板查询 |

只允许这两个表作为对外查询入口，临时表与中间表以 `tmp_` / `stg_` 前缀限定在 etl 内部使用，不对外暴露。

---

## 4. 变更同步清单（改口径时必须同步修改的文件）

| 变更项 | 必须同步修改 | 同步校验 |
|---|---|---|
| 库名 / 新增库 / 一库一表归属 | ① `schema/mysql_schema.sql`（`CREATE DATABASE IF NOT EXISTS`、`USE`、表归属、头部目录注释）② `deploy/mysql/init/01_schema.sql`（由 ① 同步覆盖）③ `deploy/docker-compose.yml` 对应服务的 `DB_NAME` ④ `docs/system_architecture_design.zh.md` §3.1 库清单与 §3 服务清单「独立库」列 ⑤ 本文 1.1 / 1.4 表 | 导入 MySQL 校验通过；`grep DB_NAME docker-compose.yml` 与实际库名一一对应 |
| outbox / idempotent 是否每库一份 | ① `schema/mysql_schema.sql` 各库建表块 ② `deploy/mysql/init/01_schema.sql` ③ 本文 1.3 ④ 架构说明书 §3.1 | 每库 `sys_outbox`、`sys_idempotent` 各 1 张 |
| Kafka topic 前缀 / 域 / 版本 | ① `deploy/docker-compose.yml` 中 `KAFKA_TOPIC_PREFIX`（公共锚点 `x-app-common` 的 `&app-env`）② 各服务代码中主题常量（`pkg/mqx` 约定按前缀拼装）③ 架构说明书 §3.2、§8 交互矩阵下方说明 ④ 本文第 2 章 | `docker compose config` 通过；`grep KAFKA_TOPIC_PREFIX` 可见于所有服务 |
| 新增 Kafka 域（新增服务） | ① `app/<新服务>/` 目录 ② `deploy/docker-compose.yml` 新服务环境变量 ③ 本文 2.1 域清单 ④ 架构说明书 §3.1 / §3.2 | topic 域与 app 目录名严格同名 |
| MinIO bucket 名称或新增桶 | ① `deploy/docker-compose.yml` file 服务 `MINIO_BUCKET` / `MINIO_BUCKET_ARCHIVE` ② file 服务配置 ③ 本文 3.1 ④ 架构说明书 §3.2 | 桶名不得含大写字母与下划线（S3 兼容要求） |
| ClickHouse 库表改名 | ① `deploy/docker-compose.yml` bi 服务 `CLICKHOUSE_DB` ② `deploy/clickhouse/init/01_bi.sql`（与 `schema/04_bi_clickhouse.sql` 同内容） ③ etl 写入目标表名 ④ 本文 3.2 ⑤ 架构说明书 §3.2 | 库名 `bi`、表名 `bi_detail` / `bi_agg` 三处一致 |

---

## 5. 当前落地状态

- DDL：`schema/mysql_schema.sql` 为 10 库 70 表（含 `sys_api_log`、`biz_bi.etl_job`、`sys_file` 直传/软删字段、`wf_process_inst.origin_inst_id`、`wf_process_node` 坐标列与 `ai_config`、`wf_ai_task`、`strata_ai` 6 表与各库 `sys_outbox.idx_topic`），全部建表语句带 `IF NOT EXISTS`，可重复执行；`deploy/mysql/init/01_schema.sql` 为同内容副本（同 SHA1），`03_notify.sql` 增量 3 表后合计 73 表；`04_ai_seed.sql`（同内容副本 `schema/ai_seed.sql`）写入 17 个内置 AI 工具种子。
- 部署：`deploy/docker-compose.yml` 已改 notify→`strata_notify`、file→`strata_file`、basedata→`strata_base`，file 增 `MINIO_BUCKET_ARCHIVE`，公共锚点增 `KAFKA_TOPIC_PREFIX`，bi 增 `CLICKHOUSE_DB`；`docker compose config` 校验通过。
- Kafka：对端主题由 `pkg/mqx.TopicFor` 按 `<KAFKA_TOPIC_PREFIX>.<域>.<事件>.v1` 拼装，`workflow` 服务发布 `strata.workflow.process.completed.v1`、`strata.workflow.task.created.v1` 与 `strata.ai.workflow.request.v1`（AI 节点任务请求），ai 订阅后者，oa/finance/operation/notify 订阅同名主题，与第 2 章口径一致。
- 已落地：`strata_notify` 业务表（`03_notify.sql`）、`strata-archive` 桶初始化（file 服务启动时确保）与 ClickHouse `bi` 库 DDL（`schema/04_bi_clickhouse.sql` = `deploy/clickhouse/init/01_bi.sql`）。
*（内容由AI生成，仅供参考）*
