-- Table bi.bi_agg
CREATE TABLE bi.bi_agg
(
    `tenant_id` UInt64,
    `org_id` UInt64,
    `domain` LowCardinality(String),
    `metric_code` String,
    `granularity` LowCardinality(String),
    `stat_date` Date,
    `agg_type` LowCardinality(String),
    `value` Decimal(18, 4),
    `update_time` DateTime
)
ENGINE = ReplacingMergeTree(update_time)
PARTITION BY toYYYYMM(stat_date)
ORDER BY (tenant_id, metric_code, granularity, stat_date, org_id)
SETTINGS index_granularity = 8192
;

-- Table bi.bi_detail
CREATE TABLE bi.bi_detail
(
    `tenant_id` UInt64,
    `org_id` UInt64,
    `domain` LowCardinality(String),
    `metric_code` String,
    `biz_date` Date,
    `value` Decimal(18, 4),
    `dim_json` String,
    `src_table` LowCardinality(String),
    `src_id` String,
    `etl_time` DateTime
)
ENGINE = MergeTree
PARTITION BY toYYYYMM(biz_date)
ORDER BY (tenant_id, metric_code, biz_date)
SETTINGS index_granularity = 8192
;

-- Table bi.etl_run_log
CREATE TABLE bi.etl_run_log
(
    `job_code` String,
    `run_id` String,
    `start_time` DateTime,
    `end_time` DateTime,
    `status` LowCardinality(String),
    `rows_read` UInt64,
    `rows_written` UInt64,
    `err_msg` String
)
ENGINE = MergeTree
ORDER BY (job_code, start_time)
SETTINGS index_granularity = 8192
;

-- Table bi.etl_watermark
CREATE TABLE bi.etl_watermark
(
    `job_code` String,
    `last_value` String,
    `update_time` DateTime
)
ENGINE = ReplacingMergeTree(update_time)
ORDER BY job_code
SETTINGS index_granularity = 8192
;

