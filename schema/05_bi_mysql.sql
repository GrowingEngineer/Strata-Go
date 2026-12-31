-- BI / ETL 服务的 MySQL 元数据表（库 biz_bi）。 | BI/ETL service MySQL metadata tables (database biz_bi).
-- 说明：只新增 BI 自身的配置表，不改动任何既有业务库表。 | Note: Only add BI's own configuration tables, without altering any existing business database tables.
CREATE DATABASE IF NOT EXISTS biz_bi DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_general_ci;

-- 指标定义：metric_code 是 BI 查询与 ETL 落地的唯一口径标识，同时充当查询白名单。 | Metric definition: metric_code is the unique reference for BI queries and ETL landing, and also acts as a query whitelist.
CREATE TABLE IF NOT EXISTS biz_bi.bi_metric_def (
    id           BIGINT       NOT NULL COMMENT '雪花主键',
    tenant_id    BIGINT       NOT NULL COMMENT '租户ID',
    metric_code  VARCHAR(64)  NOT NULL COMMENT '指标编码（查询白名单键）',
    name         VARCHAR(128) NOT NULL COMMENT '指标名称',
    domain       VARCHAR(16)  NOT NULL COMMENT '业务域：OA/FIN/OP',
    agg_type     VARCHAR(16)  NOT NULL DEFAULT 'SUM' COMMENT '默认聚合方式：SUM/AVG/COUNT/MAX',
    formula      VARCHAR(255)          DEFAULT NULL COMMENT '口径说明公式',
    unit         VARCHAR(16)           DEFAULT NULL COMMENT '单位',
    caliber_desc VARCHAR(512)          DEFAULT NULL COMMENT '统计口径描述',
    dims         VARCHAR(512)          DEFAULT NULL COMMENT '维度集合（JSON 数组字符串）',
    status       TINYINT      NOT NULL DEFAULT 1 COMMENT '1=启用 0=停用',
    create_time  DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT '创建时间',
    PRIMARY KEY (id),
    UNIQUE KEY uk_metric (tenant_id, metric_code),
    KEY idx_status (tenant_id, status)
) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4 COMMENT ='BI 指标定义';

-- 看板：layout_json 描述每块图表的取数条件，render 接口按块逐项取数。 | Dashboard: layout_json describes the data fetching conditions for each chart block, and the render interface fetches data block by block.
CREATE TABLE IF NOT EXISTS biz_bi.bi_dashboard (
    id          BIGINT       NOT NULL COMMENT '雪花主键',
    tenant_id   BIGINT       NOT NULL COMMENT '租户ID',
    code        VARCHAR(64)  NOT NULL COMMENT '看板编码',
    name        VARCHAR(128) NOT NULL COMMENT '看板名称',
    board_type  VARCHAR(16)  NOT NULL DEFAULT 'DASH' COMMENT 'SCREEN=大屏 DASH=看板',
    layout_json TEXT COMMENT '布局与取数块定义（JSON）',
    data_scope  VARCHAR(32)  NOT NULL DEFAULT 'DEPT_AND_SUB' COMMENT '数据范围：ALL/COMPANY/DEPT_AND_SUB/SELF_AND_SUB/CUSTOM',
    status      TINYINT      NOT NULL DEFAULT 1 COMMENT '1=启用 0=停用',
    create_time DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT '创建时间',
    PRIMARY KEY (id),
    UNIQUE KEY uk_board (tenant_id, code),
    KEY idx_status (tenant_id, status)
) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4 COMMENT ='BI 看板定义';

-- 抽取任务定义：源表与列名均以结构化字段保存，服务端按白名单校验后再拼装只读 SQL，避免任意 SQL 注入。 | Extraction task definition: source tables and column names are stored as structured fields; the server assembles read-only SQL after whitelist verification to avoid arbitrary SQL injection.
CREATE TABLE IF NOT EXISTS biz_bi.etl_job (
    id            BIGINT       NOT NULL COMMENT '雪花主键',
    tenant_id     BIGINT       NOT NULL COMMENT '租户ID',
    job_code      VARCHAR(64)  NOT NULL COMMENT '任务编码，内置任务固定：finance.expense 等',
    name          VARCHAR(128) NOT NULL COMMENT '任务名称',
    source_table  VARCHAR(64)  NOT NULL COMMENT '源表（库.表，需在内置白名单内）',
    id_column     VARCHAR(32)  NOT NULL DEFAULT 'id' COMMENT '增量水位列（自增主键）',
    value_column  VARCHAR(32)  NOT NULL COMMENT '金额/数值列',
    date_column   VARCHAR(32)  NOT NULL COMMENT '业务日期列（落 biz_date）',
    org_column    VARCHAR(32)  NOT NULL DEFAULT 'org_id' COMMENT '组织列（落 org_id）',
    status_column VARCHAR(32)           DEFAULT NULL COMMENT '状态过滤列，空表示不过滤',
    status_value  VARCHAR(32)           DEFAULT NULL COMMENT '状态过滤取值',
    deleted_column VARCHAR(32)          DEFAULT NULL COMMENT '软删列，非空时附加 =0 条件',
    dim_column    VARCHAR(32)           DEFAULT NULL COMMENT '维度列（透传为 dim_json），空则写 {}',
    metric_column VARCHAR(32)           DEFAULT NULL COMMENT '指标编码列（非空时透传源表 metric_code）',
    metric_code   VARCHAR(64)           DEFAULT NULL COMMENT '固定指标编码',
    domain        VARCHAR(16)  NOT NULL DEFAULT 'OP' COMMENT '业务域：OA/FIN/OP',
    batch_size    INT          NOT NULL DEFAULT 1000 COMMENT '单批读取行数',
    enabled       TINYINT      NOT NULL DEFAULT 1 COMMENT '1=启用 0=停用',
    create_time   DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT '创建时间',
    update_time   DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP COMMENT '更新时间',
    PRIMARY KEY (id),
    UNIQUE KEY uk_job (tenant_id, job_code),
    KEY idx_enabled (tenant_id, enabled)
) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4 COMMENT ='ETL 抽取任务定义';