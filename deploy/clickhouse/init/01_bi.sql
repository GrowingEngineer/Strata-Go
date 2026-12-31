-- =============================================================================
-- 04_bi_clickhouse.sql —— BI / ETL 的 ClickHouse 库表定义（第六批） | 04_bi_clickhouse.sql — BI/ETL ClickHouse Library Table Definitions (Sixth Batch)
--
-- 目标库：bi | Target library: bi
-- 目标实例：platform-clickhouse 24.3（127.0.0.1:9000 native / 127.0.0.1:8123 HTTP） | Target instance: platform-clickhouse 24.3 (127.0.0.1:9000 native / 127.0.0.1:8123 HTTP)
--
-- 表职责： | Table responsibilities:
--   1) bi_detail      明细事实表：ETL 抽取落地的逐条明细（按 src_table + src_id 幂等） | 1) bi_detail Detailed Fact Sheet: ETL extracts the item-by-item details (by src_table + src_id powers)
--   2) bi_agg         聚合指标表：由明细汇总出的 DAY / MONTH 粒度聚合（ReplacingMergeTree 幂等覆盖） | 2) bi_agg Aggregated Metrics Table: DAY / MONTH granularity aggregation aggregated from details (ReplacingMergeTree idempotent overlay)
--   3) etl_watermark  抽取水位表：每个任务记录上一次抽取的最大值（id 或时间） | 3) etl_watermark: extraction watermark table: each task records the maximum value of the last extraction (id or time)
--   4) etl_run_log    运行日志表：每次抽取的起止时间、状态、读写行数、错误信息 | 4) etl_run_log Run log table: start and end time of each extraction, status, read/write rows, error information
--
-- 说明：BI 的元数据（指标定义、看板配置）留在 MySQL biz_bi 库， | Note: BI metadata (metric definitions, Kanban configurations) remains in the MySQL biz_bi repository,
--       ClickHouse 只承担时序事实与聚合数据的存储与查询。 | ClickHouse only handles the storage and query of time-series facts and aggregated data.
-- =============================================================================

CREATE DATABASE IF NOT EXISTS bi;

-- -----------------------------------------------------------------------------
-- 1) 明细事实表：ETL 每条业务单据落一行，src_table + src_id 保证重跑不重复 | 1) Detailed fact table: ETL records each business document as one row, src_table + src_id ensure no duplication on rerun
-- -----------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS bi.bi_detail
(
    tenant_id   UInt64,
    org_id      UInt64,
    domain      LowCardinality(String),
    metric_code String,
    biz_date    Date,
    value       Decimal(18, 4),
    dim_json    String,
    src_table   LowCardinality(String),
    src_id      String,
    etl_time    DateTime
)
ENGINE = MergeTree
PARTITION BY toYYYYMM(biz_date)
ORDER BY (tenant_id, metric_code, biz_date);

-- -----------------------------------------------------------------------------
-- 2) 聚合指标表：按 DAY / MONTH 粒度汇总，ReplacingMergeTree 以 update_time 去重 | 2) Aggregated metrics table: summarized by DAY / MONTH, ReplacingMergeTree deduplicates by update_time
--    granularity：DAY / MONTH
--    agg_type   ：SUM / AVG / COUNT / MAX
-- -----------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS bi.bi_agg
(
    tenant_id   UInt64,
    org_id      UInt64,
    domain      LowCardinality(String),
    metric_code String,
    granularity LowCardinality(String),
    stat_date   Date,
    agg_type    LowCardinality(String),
    value       Decimal(18, 4),
    update_time DateTime
)
ENGINE = ReplacingMergeTree(update_time)
PARTITION BY toYYYYMM(stat_date)
ORDER BY (tenant_id, metric_code, granularity, stat_date, org_id);

-- -----------------------------------------------------------------------------
-- 3) 抽取水位表：每个任务一条，last_value 为字符串以兼容 id 与时间两种水位 | 3) Extract water level table: one for each task, last_value as a string to match both id and time water levels
-- -----------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS bi.etl_watermark
(
    job_code    String,
    last_value  String,
    update_time DateTime
)
ENGINE = ReplacingMergeTree(update_time)
ORDER BY job_code;

-- -----------------------------------------------------------------------------
-- 4) 运行日志表：每次抽取一行，用于运行记录查询与排障 | 4) Run Log Table: Extract one row at a time for running record queries and troubleshooting
-- -----------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS bi.etl_run_log
(
    job_code     String,
    run_id       String,
    start_time   DateTime,
    end_time     DateTime,
    status       LowCardinality(String),
    rows_read    UInt64,
    rows_written UInt64,
    err_msg      String
)
ENGINE = MergeTree
ORDER BY (job_code, start_time);