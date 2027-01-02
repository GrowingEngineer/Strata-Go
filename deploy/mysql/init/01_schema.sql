-- ============================================================
-- 企业一体化管理平台 MySQL 8.0 核心表结构 | Enterprise Integrated Management Strata MySQL 8.0 core table structure
-- 字符集：utf8mb4 / utf8mb4_0900_ai_ci | Character set: utf8mb4 / utf8mb4_0900_ai_ci
-- 主键：雪花 ID BIGINT UNSIGNED | Primary key: Snowflake ID BIGINT UNSIGNED
-- 通用字段：tenant_id / created_by / updated_by / create_time / update_time / deleted | Common fields: tenant_id / created_by / updated_by / create_time / update_time / deleted
-- ============================================================
-- 库划分口径：一服务一库，共 10 库，取消 strata_common 共享库 | Database partitioning standards: one service, one database, totaling 10 databases, cancel strata_common shared database
--   1) strata_iam     11 表  （+2 事务消息/幂等 = 13） | 1) strata_iam 11 tables (+2 transactional messages/idempotent = 13)
--   2) strata_wf      10 表 （+2 = 12） | 2) strata_wf 10 tables (+2 = 12)
--   3) biz_oa            2 表  （+2 = 4） | 3) biz_oa 2 table (+2 = 4)
--   4) biz_finance      10 表  （+2 = 12） | 4) biz_finance 10 tables (+2 = 12)
--   5) biz_operation     4 表  （+2 = 6） | 5) biz_operation 4 tables (+2 = 6)
--   6) biz_bi            3 表  （+2 = 5） | 6) biz_bi 3 tables (+2 = 5)
--   7) strata_base     5 表  （sys_dict / sys_dict_item / sys_serial / sys_audit_log / sys_api_log，+2 = 7） | 7) strata_base 5 tables (sys_dict / sys_dict_item / sys_serial / sys_audit_log / sys_api_log, +2 = 7)
--   8) strata_file     1 表  （sys_file，+2 = 3） | 8) strata_file 1 table (sys_file, +2 = 3)
--   9) strata_notify   0 表  （通知服务专用库，表结构待 P5 补充，+2 = 2） | 9) strata_notify 0 tables (notification service dedicated database, table structure to be added in P5, +2 = 2)
--  10) strata_ai       6 表  （ai_tool / ai_tool_call / ai_pending_action / ai_pat / sys_outbox / sys_idempotent） | 10) strata_ai 6 tables (ai_tool / ai_tool_call / ai_pending_action / ai_pat / sys_outbox / sys_idempotent)
-- 表总数：70（业务与基础表 52 + 事务消息 sys_outbox / 幂等 sys_idempotent 各 10 份 = 20） | Total tables: 70 (52 business and basic tables + transaction messages sys_outbox / idempotent sys_idempotent 10 copies each = 20)
-- 另有通知服务 3 张业务表见 schema/03_notify.sql（部署时由 init/03_notify.sql 增量创建，合计 73 表） | Additionally, three business tables for notification services are shown in schema/03_notify.sql (created incrementally by init/03_notify.sql at deployment, totaling 73 tables)
--
-- sys_outbox / sys_idempotent 说明：事务消息与消费幂等要求与业务写在同一个本地事务中， | sys_outbox / sys_idempotent explanation: transactional messages and consumption idempotency requirements are written in the same local transaction as business
-- 跨库无法保证原子性，故 10 个库各建一份，结构完全一致、表名不加库前缀。 | Atomicity across databases cannot be guaranteed, so each of the 10 databases builds a copy, structures completely identical, table names without database prefix.
-- 全脚本幂等：库表均带 IF NOT EXISTS。 | Full script idempotent: Database and table are all labeled IF NOT EXISTS.
-- ============================================================

SET NAMES utf8mb4;
SET FOREIGN_KEY_CHECKS = 0;


-- ============================================================
-- 一、平台库 strata_iam（认证与组织：租户、组织、用户、角色、权限、SSO） | 1. Strata Library strata_iam (Authentication and Organization: Tenants, Organizations, Users, Roles, Permissions, SSO)
-- ============================================================
CREATE DATABASE IF NOT EXISTS `strata_iam` DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
USE `strata_iam`;

CREATE TABLE IF NOT EXISTS `iam_tenant` (
  `id`            BIGINT UNSIGNED NOT NULL COMMENT '租户ID',
  `code`          VARCHAR(64)     NOT NULL COMMENT '租户编码',
  `name`          VARCHAR(128)    NOT NULL COMMENT '租户名称',
  `status`        TINYINT         NOT NULL DEFAULT 1 COMMENT '1启用 0停用',
  `create_time`   DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time`   DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_code` (`code`)
) ENGINE=InnoDB COMMENT='租户';

-- 组织树主表 | Organization tree main table
CREATE TABLE IF NOT EXISTS `iam_org` (
  `id`             BIGINT UNSIGNED NOT NULL,
  `tenant_id`      BIGINT UNSIGNED NOT NULL,
  `parent_id`      BIGINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '父组织，0为根',
  `code`           VARCHAR(64)     NOT NULL COMMENT '组织编码',
  `name`           VARCHAR(128)    NOT NULL COMMENT '组织名称',
  `org_type`       VARCHAR(16)     NOT NULL COMMENT 'GROUP/COMPANY/DEPT/TEAM',
  `path`           VARCHAR(512)    NOT NULL COMMENT '路径快照 /1/12/135/',
  `level`          INT             NOT NULL DEFAULT 1,
  `leader_user_id` BIGINT UNSIGNED          DEFAULT NULL COMMENT '负责人',
  `cost_center`    VARCHAR(64)              DEFAULT NULL COMMENT '成本中心编码',
  `sort_no`        INT             NOT NULL DEFAULT 0,
  `status`         TINYINT         NOT NULL DEFAULT 1 COMMENT '1启用 0停用',
  `created_by`     BIGINT UNSIGNED          DEFAULT NULL,
  `create_time`    DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time`    DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  `deleted`        TINYINT         NOT NULL DEFAULT 0,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_tenant_code` (`tenant_id`, `code`),
  KEY `idx_parent` (`tenant_id`, `parent_id`),
  KEY `idx_path` (`path`(255))
) ENGINE=InnoDB COMMENT='组织';

-- 组织闭包表（子树/上级链查询） | Organization closure table (subtree/superior chain query)
CREATE TABLE IF NOT EXISTS `iam_org_closure` (
  `ancestor_id`   BIGINT UNSIGNED NOT NULL,
  `descendant_id` BIGINT UNSIGNED NOT NULL,
  `depth`         INT             NOT NULL DEFAULT 0 COMMENT '0表示自身',
  PRIMARY KEY (`ancestor_id`, `descendant_id`),
  KEY `idx_descendant` (`descendant_id`)
) ENGINE=InnoDB COMMENT='组织闭包表';

CREATE TABLE IF NOT EXISTS `iam_user` (
  `id`              BIGINT UNSIGNED NOT NULL,
  `tenant_id`       BIGINT UNSIGNED NOT NULL,
  `username`        VARCHAR(64)     NOT NULL,
  `password_hash`   VARCHAR(128)    NOT NULL COMMENT 'bcrypt',
  `real_name`       VARCHAR(64)     NOT NULL,
  `employee_no`     VARCHAR(64)              DEFAULT NULL,
  `phone`           VARCHAR(32)              DEFAULT NULL,
  `email`           VARCHAR(128)             DEFAULT NULL,
  `primary_org_id`  BIGINT UNSIGNED NOT NULL COMMENT '主组织',
  `token_version`   INT             NOT NULL DEFAULT 0 COMMENT '变更后旧token失效',
  `status`          TINYINT         NOT NULL DEFAULT 1 COMMENT '1启用 0停用 2锁定',
  `last_login_time` DATETIME(3)              DEFAULT NULL,
  `create_time`     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time`     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  `deleted`         TINYINT         NOT NULL DEFAULT 0,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_tenant_username` (`tenant_id`, `username`),
  KEY `idx_primary_org` (`primary_org_id`)
) ENGINE=InnoDB COMMENT='用户';

CREATE TABLE IF NOT EXISTS `iam_user_org` (
  `id`            BIGINT UNSIGNED NOT NULL,
  `tenant_id`     BIGINT UNSIGNED NOT NULL,
  `user_id`       BIGINT UNSIGNED NOT NULL,
  `org_id`        BIGINT UNSIGNED NOT NULL,
  `is_primary`    TINYINT         NOT NULL DEFAULT 0,
  `position_name` VARCHAR(64)              DEFAULT NULL COMMENT '岗位',
  `create_time`   DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_user_org` (`user_id`, `org_id`),
  KEY `idx_org` (`org_id`)
) ENGINE=InnoDB COMMENT='用户-组织多归属';

CREATE TABLE IF NOT EXISTS `iam_role` (
  `id`          BIGINT UNSIGNED NOT NULL,
  `tenant_id`   BIGINT UNSIGNED NOT NULL,
  `code`        VARCHAR(64)     NOT NULL,
  `name`        VARCHAR(64)     NOT NULL,
  `role_scope`  VARCHAR(16)     NOT NULL DEFAULT 'ORG' COMMENT 'STRATA全局/ORG组织级',
  `remark`      VARCHAR(255)             DEFAULT NULL,
  `create_time` DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time` DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  `deleted`     TINYINT         NOT NULL DEFAULT 0,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_tenant_code` (`tenant_id`, `code`)
) ENGINE=InnoDB COMMENT='角色';

CREATE TABLE IF NOT EXISTS `iam_user_role` (
  `id`          BIGINT UNSIGNED NOT NULL,
  `tenant_id`   BIGINT UNSIGNED NOT NULL,
  `user_id`     BIGINT UNSIGNED NOT NULL,
  `role_id`     BIGINT UNSIGNED NOT NULL,
  `org_id`      BIGINT UNSIGNED NOT NULL COMMENT '角色授予的组织范围',
  `create_time` DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_user_role_org` (`user_id`, `role_id`, `org_id`),
  KEY `idx_role` (`role_id`)
) ENGINE=InnoDB COMMENT='用户角色（按组织授予）';

CREATE TABLE IF NOT EXISTS `iam_permission` (
  `id`          BIGINT UNSIGNED NOT NULL,
  `tenant_id`   BIGINT UNSIGNED NOT NULL,
  `parent_id`   BIGINT UNSIGNED NOT NULL DEFAULT 0,
  `perm_type`   VARCHAR(16)     NOT NULL COMMENT 'MENU/BUTTON/API',
  `code`        VARCHAR(128)    NOT NULL COMMENT '系统:模块:操作',
  `name`        VARCHAR(64)     NOT NULL,
  `path`        VARCHAR(255)             DEFAULT NULL COMMENT '前端路由',
  `http_method` VARCHAR(16)              DEFAULT NULL,
  `sort_no`     INT             NOT NULL DEFAULT 0,
  `create_time` DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_code` (`tenant_id`, `code`)
) ENGINE=InnoDB COMMENT='权限项';

CREATE TABLE IF NOT EXISTS `iam_role_permission` (
  `role_id`       BIGINT UNSIGNED NOT NULL,
  `permission_id` BIGINT UNSIGNED NOT NULL,
  PRIMARY KEY (`role_id`, `permission_id`)
) ENGINE=InnoDB COMMENT='角色权限';

CREATE TABLE IF NOT EXISTS `iam_data_scope` (
  `id`          BIGINT UNSIGNED NOT NULL,
  `tenant_id`   BIGINT UNSIGNED NOT NULL,
  `role_id`     BIGINT UNSIGNED NOT NULL,
  `scope_type`  VARCHAR(20)     NOT NULL COMMENT 'SELF/DEPT/DEPT_AND_SUB/ALL/CUSTOM',
  `org_ids`     JSON                     DEFAULT NULL COMMENT 'CUSTOM 时的组织集合',
  `create_time` DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_role` (`role_id`)
) ENGINE=InnoDB COMMENT='数据权限范围';

CREATE TABLE IF NOT EXISTS `iam_sso_client` (
  `id`            BIGINT UNSIGNED NOT NULL,
  `tenant_id`     BIGINT UNSIGNED NOT NULL,
  `client_id`     VARCHAR(64)     NOT NULL COMMENT '各子系统标识，如 oa/finance',
  `client_secret` VARCHAR(128)    NOT NULL,
  `name`          VARCHAR(64)     NOT NULL,
  `redirect_uri`  VARCHAR(255)    NOT NULL,
  `scope`         VARCHAR(255)             DEFAULT NULL,
  `status`        TINYINT         NOT NULL DEFAULT 1,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_client` (`client_id`)
) ENGINE=InnoDB COMMENT='OIDC 客户端（各子系统）';

-- 本库事务消息发件箱与消费幂等表（与 strata_iam 本地事务同库，结构与其他库一致） | This library's transaction message outbox and consumption idempotent table (same as strata_iam local transaction database, structure consistent with other databases)
CREATE TABLE IF NOT EXISTS `sys_outbox` (
  `id`              BIGINT UNSIGNED NOT NULL,
  `tenant_id`       BIGINT UNSIGNED NOT NULL,
  `event_id`        VARCHAR(64)     NOT NULL,
  `topic`           VARCHAR(128)    NOT NULL,
  `event_type`      VARCHAR(64)     NOT NULL,
  `payload`         JSON            NOT NULL,
  `status`          VARCHAR(16)     NOT NULL DEFAULT 'NEW' COMMENT 'NEW/SENT/FAILED',
  `retry_count`     INT             NOT NULL DEFAULT 0,
  `next_retry_time` DATETIME(3)              DEFAULT NULL,
  `create_time`     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time`     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_event` (`event_id`),
  KEY `idx_status_retry` (`status`, `next_retry_time`),
  KEY `idx_topic` (`topic`, `create_time`)
) ENGINE=InnoDB COMMENT='事务消息发件箱';

CREATE TABLE IF NOT EXISTS `sys_idempotent` (
  `id`          BIGINT UNSIGNED NOT NULL,
  `idem_key`    VARCHAR(128)    NOT NULL,
  `biz_type`    VARCHAR(32)     NOT NULL,
  `create_time` DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_idem` (`idem_key`)
) ENGINE=InnoDB COMMENT='消费幂等表';


-- ============================================================
-- 二、流程库 strata_wf（表单、定义、节点、连线、实例、任务、记录、抄送） | 2. Process Library strata_wf (Forms, Definitions, Nodes, Connections, Instances, Tasks, Records, CC)
-- ============================================================
CREATE DATABASE IF NOT EXISTS `strata_wf` DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
USE `strata_wf`;

CREATE TABLE IF NOT EXISTS `wf_form_def` (
  `id`          BIGINT UNSIGNED NOT NULL,
  `tenant_id`   BIGINT UNSIGNED NOT NULL,
  `code`        VARCHAR(64)     NOT NULL,
  `name`        VARCHAR(128)    NOT NULL,
  `schema_json` JSON            NOT NULL COMMENT 'JSON Schema 表单定义',
  `version`     INT             NOT NULL DEFAULT 1,
  `status`      VARCHAR(16)     NOT NULL DEFAULT 'DRAFT',
  `create_time` DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_code_ver` (`tenant_id`, `code`, `version`)
) ENGINE=InnoDB COMMENT='流程表单定义';

CREATE TABLE IF NOT EXISTS `wf_process_def` (
  `id`          BIGINT UNSIGNED NOT NULL,
  `tenant_id`   BIGINT UNSIGNED NOT NULL,
  `proc_key`    VARCHAR(64)     NOT NULL COMMENT '流程标识，如 oa_leave',
  `name`        VARCHAR(128)    NOT NULL,
  `version`     INT             NOT NULL DEFAULT 1,
  `form_code`   VARCHAR(64)              DEFAULT NULL,
  `owner_system` VARCHAR(32)    NOT NULL COMMENT '归属系统 oa/finance',
  `status`      VARCHAR(16)     NOT NULL DEFAULT 'DRAFT' COMMENT 'DRAFT/PUBLISHED/OFFLINE',
  `remark`      VARCHAR(255)             DEFAULT NULL,
  `create_time` DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time` DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_key_ver` (`tenant_id`, `proc_key`, `version`)
) ENGINE=InnoDB COMMENT='流程定义';

CREATE TABLE IF NOT EXISTS `wf_process_node` (
  `id`            BIGINT UNSIGNED NOT NULL,
  `tenant_id`     BIGINT UNSIGNED NOT NULL,
  `def_id`        BIGINT UNSIGNED NOT NULL,
  `node_key`      VARCHAR(64)     NOT NULL,
  `node_name`     VARCHAR(128)    NOT NULL,
  `node_type`     VARCHAR(20)     NOT NULL COMMENT 'START/APPROVAL/CC/CONDITION/PARALLEL/PARALLEL_JOIN/SERVICE/TIMEOUT/AI/END',
  `multi_mode`    VARCHAR(8)               DEFAULT NULL COMMENT 'ANY或签/ALL会签/SEQ依次',
  `assignee_type` VARCHAR(32)              DEFAULT NULL COMMENT 'USER/USER_LIST/ORG_LEADER/UP_LEVEL/ROLE_IN_ORG/ROLE_IN_SCOPE/INITIATOR_LEADER',
  `assignee_value` JSON                   DEFAULT NULL,
  `timeout_hours` INT                      DEFAULT NULL,
  `timeout_action` VARCHAR(20)             DEFAULT NULL COMMENT 'REMIND/AUTO_PASS/AUTO_REJECT',
  `service_topic` VARCHAR(128)             DEFAULT NULL COMMENT 'SERVICE节点事件主题',
  `allow_reject`  TINYINT         NOT NULL DEFAULT 1,
  `sort_no`       INT             NOT NULL DEFAULT 0,
  `position_x`    INT             NOT NULL DEFAULT 0 COMMENT '画布横坐标',
  `position_y`    INT             NOT NULL DEFAULT 0 COMMENT '画布纵坐标',
  `ai_config`     JSON                     DEFAULT NULL COMMENT 'AI 节点配置（仅 node_type=AI）',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_def_node` (`def_id`, `node_key`)
) ENGINE=InnoDB COMMENT='流程节点';

CREATE TABLE IF NOT EXISTS `wf_process_edge` (
  `id`             BIGINT UNSIGNED NOT NULL,
  `def_id`         BIGINT UNSIGNED NOT NULL,
  `source_key`     VARCHAR(64)     NOT NULL,
  `target_key`     VARCHAR(64)     NOT NULL,
  `condition_expr` VARCHAR(512)             DEFAULT NULL COMMENT 'expr 表达式',
  `priority`       INT             NOT NULL DEFAULT 0,
  PRIMARY KEY (`id`),
  KEY `idx_def` (`def_id`)
) ENGINE=InnoDB COMMENT='流程连线';

CREATE TABLE IF NOT EXISTS `wf_process_inst` (
  `id`                 BIGINT UNSIGNED NOT NULL,
  `tenant_id`          BIGINT UNSIGNED NOT NULL,
  `org_id`             BIGINT UNSIGNED NOT NULL,
  `org_path`           VARCHAR(512)    NOT NULL,
  `proc_key`           VARCHAR(64)     NOT NULL,
  `def_id`             BIGINT UNSIGNED NOT NULL,
  `def_version`        INT             NOT NULL,
  `biz_type`           VARCHAR(32)     NOT NULL COMMENT 'OA_LEAVE/FIN_EXPENSE',
  `business_key`       VARCHAR(64)     NOT NULL COMMENT '业务单号',
  `biz_title`          VARCHAR(255)             DEFAULT NULL,
  `initiator_id`       BIGINT UNSIGNED NOT NULL,
  `initiator_org_path` VARCHAR(512)             DEFAULT NULL,
  `status`             VARCHAR(16)     NOT NULL DEFAULT 'RUNNING' COMMENT 'RUNNING/APPROVED/REJECTED/TERMINATED/WITHDRAWN',
  `current_node_key`   VARCHAR(64)              DEFAULT NULL,
  `form_data`          JSON                     DEFAULT NULL COMMENT '表单快照',
  `origin_inst_id`     BIGINT UNSIGNED          DEFAULT NULL COMMENT '驳回重提来源实例ID',
  `start_time`         DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `end_time`           DATETIME(3)              DEFAULT NULL,
  `update_time`        DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_biz` (`tenant_id`, `biz_type`, `business_key`),
  KEY `idx_initiator` (`tenant_id`, `initiator_id`, `status`),
  KEY `idx_status` (`status`, `start_time`)
) ENGINE=InnoDB COMMENT='流程实例';

CREATE TABLE IF NOT EXISTS `wf_process_var` (
  `id`        BIGINT UNSIGNED NOT NULL,
  `inst_id`   BIGINT UNSIGNED NOT NULL,
  `var_key`   VARCHAR(64)     NOT NULL,
  `var_value` JSON            NOT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_inst_var` (`inst_id`, `var_key`)
) ENGINE=InnoDB COMMENT='流程变量';

CREATE TABLE IF NOT EXISTS `wf_process_task` (
  `id`               BIGINT UNSIGNED NOT NULL,
  `tenant_id`        BIGINT UNSIGNED NOT NULL,
  `inst_id`          BIGINT UNSIGNED NOT NULL,
  `node_key`         VARCHAR(64)     NOT NULL,
  `node_name`        VARCHAR(128)    NOT NULL,
  `assignee_id`      BIGINT UNSIGNED NOT NULL,
  `assignee_org_id`  BIGINT UNSIGNED          DEFAULT NULL,
  `status`           VARCHAR(16)     NOT NULL DEFAULT 'PENDING' COMMENT 'PENDING/DONE/CANCELED/TRANSFERRED',
  `multi_mode`       VARCHAR(8)               DEFAULT NULL,
  `action`           VARCHAR(20)              DEFAULT NULL COMMENT 'APPROVE/REJECT/TRANSFER/ADD_SIGN',
  `opinion`          VARCHAR(1000)            DEFAULT NULL,
  `attachments`      JSON                     DEFAULT NULL,
  `deadline`         DATETIME(3)              DEFAULT NULL COMMENT '超时时间',
  `create_time`      DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `finish_time`      DATETIME(3)              DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_assignee_pending` (`tenant_id`, `assignee_id`, `status`),
  KEY `idx_inst` (`inst_id`),
  KEY `idx_deadline` (`status`, `deadline`)
) ENGINE=InnoDB COMMENT='流程任务/待办';

-- 审批记录：按月 RANGE 分区（分区键须在主键中） | Approval records: partitioned by month RANGE (partition key must be in the primary key)
CREATE TABLE IF NOT EXISTS `wf_process_record` (
  `id`          BIGINT UNSIGNED NOT NULL,
  `tenant_id`   BIGINT UNSIGNED NOT NULL,
  `inst_id`     BIGINT UNSIGNED NOT NULL,
  `node_key`    VARCHAR(64)     NOT NULL,
  `node_name`   VARCHAR(128)    NOT NULL,
  `task_id`     BIGINT UNSIGNED          DEFAULT NULL,
  `operator_id` BIGINT UNSIGNED          DEFAULT NULL,
  `action`      VARCHAR(20)     NOT NULL,
  `opinion`     VARCHAR(1000)            DEFAULT NULL,
  `attachments` JSON                     DEFAULT NULL,
  `create_time` DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`, `create_time`),
  KEY `idx_inst` (`inst_id`)
) ENGINE=InnoDB COMMENT='审批记录'
PARTITION BY RANGE (TO_DAYS(`create_time`)) (
  PARTITION p202612 VALUES LESS THAN (TO_DAYS('2027-01-01')),
  PARTITION p202701 VALUES LESS THAN (TO_DAYS('2027-02-01')),
  PARTITION p202702 VALUES LESS THAN (TO_DAYS('2027-03-01')),
  PARTITION pmax    VALUES LESS THAN MAXVALUE
);

CREATE TABLE IF NOT EXISTS `wf_process_cc` (
  `id`          BIGINT UNSIGNED NOT NULL,
  `tenant_id`   BIGINT UNSIGNED NOT NULL,
  `inst_id`     BIGINT UNSIGNED NOT NULL,
  `user_id`     BIGINT UNSIGNED NOT NULL,
  `read_flag`   TINYINT         NOT NULL DEFAULT 0,
  `create_time` DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  KEY `idx_user` (`tenant_id`, `user_id`, `read_flag`),
  KEY `idx_inst` (`inst_id`)
) ENGINE=InnoDB COMMENT='抄送';

-- AI 节点任务：工作流进入 AI 节点时写入 PENDING 任务，ai 服务消费事件后回调结果 | AI node task: written as PENDING when the workflow enters an AI node; the ai service consumes the event and calls back with the result
CREATE TABLE IF NOT EXISTS `wf_ai_task` (
  `id`                 BIGINT UNSIGNED NOT NULL,
  `tenant_id`          BIGINT UNSIGNED NOT NULL,
  `inst_id`            BIGINT UNSIGNED NOT NULL,
  `node_key`           VARCHAR(64)     NOT NULL,
  `attempt`            INT             NOT NULL DEFAULT 1,
  `status`             VARCHAR(16)     NOT NULL DEFAULT 'PENDING' COMMENT 'PENDING/DONE/FAILED/CANCELED',
  `fail_open`          TINYINT(1)      NOT NULL DEFAULT 1,
  `timeout_seconds`    INT             NOT NULL DEFAULT 30,
  `model`              VARCHAR(64)              DEFAULT NULL,
  `prompt_tokens`      INT             NOT NULL DEFAULT 0,
  `completion_tokens`  INT             NOT NULL DEFAULT 0,
  `duration_ms`        INT             NOT NULL DEFAULT 0,
  `result`             JSON                     DEFAULT NULL,
  `error_msg`          VARCHAR(512)             DEFAULT NULL,
  `create_time`        DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time`        DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_ai_task` (`inst_id`, `node_key`, `attempt`),
  KEY `idx_ai_task_status` (`status`, `update_time`)
) ENGINE=InnoDB COMMENT='流程 AI 节点任务';

-- 本库事务消息发件箱与消费幂等表（与 strata_wf 本地事务同库，结构与其他库一致） | Local transactional message outbox and consumption idempotency table (same database as strata_wf local transactions, structure consistent with other databases)
CREATE TABLE IF NOT EXISTS `sys_outbox` (
  `id`              BIGINT UNSIGNED NOT NULL,
  `tenant_id`       BIGINT UNSIGNED NOT NULL,
  `event_id`        VARCHAR(64)     NOT NULL,
  `topic`           VARCHAR(128)    NOT NULL,
  `event_type`      VARCHAR(64)     NOT NULL,
  `payload`         JSON            NOT NULL,
  `status`          VARCHAR(16)     NOT NULL DEFAULT 'NEW' COMMENT 'NEW/SENT/FAILED',
  `retry_count`     INT             NOT NULL DEFAULT 0,
  `next_retry_time` DATETIME(3)              DEFAULT NULL,
  `create_time`     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time`     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_event` (`event_id`),
  KEY `idx_status_retry` (`status`, `next_retry_time`),
  KEY `idx_topic` (`topic`, `create_time`)
) ENGINE=InnoDB COMMENT='事务消息发件箱';

CREATE TABLE IF NOT EXISTS `sys_idempotent` (
  `id`          BIGINT UNSIGNED NOT NULL,
  `idem_key`    VARCHAR(128)    NOT NULL,
  `biz_type`    VARCHAR(32)     NOT NULL,
  `create_time` DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_idem` (`idem_key`)
) ENGINE=InnoDB COMMENT='消费幂等表';


-- ============================================================
-- 三、OA 库 biz_oa（请假单、公文） | 3. OA Library biz_oa (Leave Requests, Official Documents)
-- ============================================================
CREATE DATABASE IF NOT EXISTS `biz_oa` DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
USE `biz_oa`;

CREATE TABLE IF NOT EXISTS `oa_leave` (
  `id`                BIGINT UNSIGNED NOT NULL,
  `tenant_id`         BIGINT UNSIGNED NOT NULL,
  `org_id`            BIGINT UNSIGNED NOT NULL,
  `org_path`          VARCHAR(512)    NOT NULL,
  `bill_no`           VARCHAR(64)     NOT NULL,
  `applicant_id`      BIGINT UNSIGNED NOT NULL,
  `leave_type`        VARCHAR(32)     NOT NULL COMMENT '事假/年假/病假/调休',
  `start_time`        DATETIME(3)     NOT NULL,
  `end_time`          DATETIME(3)     NOT NULL,
  `days`              DECIMAL(6,2)    NOT NULL,
  `reason`            VARCHAR(500)             DEFAULT NULL,
  `status`            VARCHAR(20)     NOT NULL DEFAULT 'DRAFT' COMMENT 'DRAFT/RUNNING/APPROVED/REJECTED/WITHDRAWN',
  `process_inst_id`   BIGINT UNSIGNED          DEFAULT NULL,
  `approve_time`      DATETIME(3)              DEFAULT NULL,
  `created_by`        BIGINT UNSIGNED NOT NULL,
  `create_time`       DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time`       DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  `deleted`           TINYINT         NOT NULL DEFAULT 0,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_bill_no` (`tenant_id`, `bill_no`),
  KEY `idx_applicant` (`tenant_id`, `applicant_id`, `status`),
  KEY `idx_org` (`org_path`(255))
) ENGINE=InnoDB COMMENT='请假单';

CREATE TABLE IF NOT EXISTS `oa_document` (
  `id`              BIGINT UNSIGNED NOT NULL,
  `tenant_id`       BIGINT UNSIGNED NOT NULL,
  `org_id`          BIGINT UNSIGNED NOT NULL,
  `org_path`        VARCHAR(512)    NOT NULL,
  `doc_no`          VARCHAR(64)     NOT NULL,
  `doc_type`        VARCHAR(20)     NOT NULL COMMENT 'IN收文/OUT发文/REPORT签报',
  `title`           VARCHAR(255)    NOT NULL,
  `content`         MEDIUMTEXT               DEFAULT NULL,
  `urgency`         VARCHAR(16)     NOT NULL DEFAULT 'NORMAL',
  `status`          VARCHAR(20)     NOT NULL DEFAULT 'DRAFT',
  `process_inst_id` BIGINT UNSIGNED          DEFAULT NULL,
  `created_by`      BIGINT UNSIGNED NOT NULL,
  `create_time`     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time`     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  `deleted`         TINYINT         NOT NULL DEFAULT 0,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_doc_no` (`tenant_id`, `doc_no`),
  KEY `idx_org` (`org_path`(255))
) ENGINE=InnoDB COMMENT='公文';

-- 本库事务消息发件箱与消费幂等表（与 biz_oa 本地事务同库，结构与其他库一致） | This database's transaction message outbox and consumption idempotent table (same library as biz_oa local transactions, structure consistent with other databases)
CREATE TABLE IF NOT EXISTS `sys_outbox` (
  `id`              BIGINT UNSIGNED NOT NULL,
  `tenant_id`       BIGINT UNSIGNED NOT NULL,
  `event_id`        VARCHAR(64)     NOT NULL,
  `topic`           VARCHAR(128)    NOT NULL,
  `event_type`      VARCHAR(64)     NOT NULL,
  `payload`         JSON            NOT NULL,
  `status`          VARCHAR(16)     NOT NULL DEFAULT 'NEW' COMMENT 'NEW/SENT/FAILED',
  `retry_count`     INT             NOT NULL DEFAULT 0,
  `next_retry_time` DATETIME(3)              DEFAULT NULL,
  `create_time`     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time`     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_event` (`event_id`),
  KEY `idx_status_retry` (`status`, `next_retry_time`),
  KEY `idx_topic` (`topic`, `create_time`)
) ENGINE=InnoDB COMMENT='事务消息发件箱';

CREATE TABLE IF NOT EXISTS `sys_idempotent` (
  `id`          BIGINT UNSIGNED NOT NULL,
  `idem_key`    VARCHAR(128)    NOT NULL,
  `biz_type`    VARCHAR(32)     NOT NULL,
  `create_time` DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_idem` (`idem_key`)
) ENGINE=InnoDB COMMENT='消费幂等表';


-- ============================================================
-- 四、财务库 biz_finance（科目、期间、预算、发票、报销、付款、凭证） | IV. Financial Database biz_finance (subject, period, budget, invoice, reimbursement, payment, voucher)
-- ============================================================
CREATE DATABASE IF NOT EXISTS `biz_finance` DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
USE `biz_finance`;

-- 会计科目 | Accounting Subject
CREATE TABLE IF NOT EXISTS `fin_account` (
  `id`          BIGINT UNSIGNED NOT NULL,
  `tenant_id`   BIGINT UNSIGNED NOT NULL,
  `code`        VARCHAR(32)     NOT NULL COMMENT '科目编码',
  `name`        VARCHAR(128)    NOT NULL,
  `parent_id`   BIGINT UNSIGNED NOT NULL DEFAULT 0,
  `level`       INT             NOT NULL DEFAULT 1,
  `direction`   VARCHAR(8)      NOT NULL COMMENT 'DEBIT借/CREDIT贷',
  `is_leaf`     TINYINT         NOT NULL DEFAULT 1 COMMENT '仅叶子可记账',
  `status`      TINYINT         NOT NULL DEFAULT 1,
  `create_time` DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_code` (`tenant_id`, `code`)
) ENGINE=InnoDB COMMENT='会计科目';

-- 会计期间 | Accounting period
CREATE TABLE IF NOT EXISTS `fin_period` (
  `id`          BIGINT UNSIGNED NOT NULL,
  `tenant_id`   BIGINT UNSIGNED NOT NULL,
  `year`        SMALLINT        NOT NULL,
  `month`       TINYINT         NOT NULL,
  `status`      VARCHAR(16)     NOT NULL DEFAULT 'OPEN' COMMENT 'OPEN/CLOSED',
  `close_time`  DATETIME(3)              DEFAULT NULL,
  `close_by`    BIGINT UNSIGNED          DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_period` (`tenant_id`, `year`, `month`)
) ENGINE=InnoDB COMMENT='会计期间';

-- 预算 | Budget
CREATE TABLE IF NOT EXISTS `fin_budget` (
  `id`            BIGINT UNSIGNED NOT NULL,
  `tenant_id`     BIGINT UNSIGNED NOT NULL,
  `org_id`        BIGINT UNSIGNED NOT NULL,
  `org_path`      VARCHAR(512)    NOT NULL,
  `year`          SMALLINT        NOT NULL,
  `subject_code`  VARCHAR(32)     NOT NULL COMMENT '预算科目/费用类型',
  `total_amount`  DECIMAL(18,2)   NOT NULL DEFAULT 0,
  `used_amount`   DECIMAL(18,2)   NOT NULL DEFAULT 0,
  `frozen_amount` DECIMAL(18,2)   NOT NULL DEFAULT 0,
  `version`       INT             NOT NULL DEFAULT 0 COMMENT '乐观锁',
  `create_time`   DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time`   DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_budget` (`tenant_id`, `org_id`, `year`, `subject_code`)
) ENGINE=InnoDB COMMENT='年度预算';

CREATE TABLE IF NOT EXISTS `fin_budget_exec` (
  `id`          BIGINT UNSIGNED NOT NULL,
  `tenant_id`   BIGINT UNSIGNED NOT NULL,
  `budget_id`   BIGINT UNSIGNED NOT NULL,
  `biz_type`    VARCHAR(32)     NOT NULL,
  `biz_id`      VARCHAR(64)     NOT NULL,
  `amount`      DECIMAL(18,2)   NOT NULL,
  `exec_type`   VARCHAR(16)     NOT NULL COMMENT 'OCCUPY占用/RELEASE释放/ACTUAL实际',
  `exec_time`   DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  KEY `idx_budget` (`budget_id`),
  UNIQUE KEY `uk_biz_exec` (`biz_type`, `biz_id`, `exec_type`)
) ENGINE=InnoDB COMMENT='预算执行流水';

-- 发票 | Invoice
CREATE TABLE IF NOT EXISTS `fin_invoice` (
  `id`            BIGINT UNSIGNED NOT NULL,
  `tenant_id`     BIGINT UNSIGNED NOT NULL,
  `org_id`        BIGINT UNSIGNED NOT NULL,
  `invoice_type`  VARCHAR(16)     NOT NULL COMMENT 'VAT_SPECIAL/VAT_NORMAL/ELECTRONIC',
  `invoice_code`  VARCHAR(32)              DEFAULT NULL,
  `invoice_no`    VARCHAR(64)     NOT NULL,
  `amount`        DECIMAL(18,2)   NOT NULL COMMENT '价税合计',
  `tax_amount`    DECIMAL(18,2)   NOT NULL DEFAULT 0,
  `issue_date`    DATE            NOT NULL,
  `seller_name`   VARCHAR(255)             DEFAULT NULL,
  `file_id`       BIGINT UNSIGNED          DEFAULT NULL,
  `verify_status` VARCHAR(16)     NOT NULL DEFAULT 'NONE' COMMENT 'NONE/PASSED/FAILED',
  `create_time`   DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_invoice_no` (`tenant_id`, `invoice_no`)
) ENGINE=InnoDB COMMENT='发票';

-- 报销单 | Reimbursement form
CREATE TABLE IF NOT EXISTS `fin_expense` (
  `id`              BIGINT UNSIGNED NOT NULL,
  `tenant_id`       BIGINT UNSIGNED NOT NULL,
  `org_id`          BIGINT UNSIGNED NOT NULL,
  `org_path`        VARCHAR(512)    NOT NULL,
  `bill_no`         VARCHAR(64)     NOT NULL,
  `applicant_id`    BIGINT UNSIGNED NOT NULL,
  `expense_type`    VARCHAR(32)     NOT NULL COMMENT 'TRAVEL/DAILY/PURCHASE/ENTERTAIN',
  `total_amount`    DECIMAL(18,2)   NOT NULL DEFAULT 0,
  `currency`        VARCHAR(8)      NOT NULL DEFAULT 'CNY',
  `status`          VARCHAR(20)     NOT NULL DEFAULT 'DRAFT'
                    COMMENT 'DRAFT/RUNNING/APPROVED/REJECTED/PAID/ARCHIVED',
  `process_inst_id` BIGINT UNSIGNED          DEFAULT NULL,
  `budget_id`       BIGINT UNSIGNED          DEFAULT NULL,
  `voucher_id`      BIGINT UNSIGNED          DEFAULT NULL,
  `approve_time`    DATETIME(3)              DEFAULT NULL,
  `created_by`      BIGINT UNSIGNED NOT NULL,
  `create_time`     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time`     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  `deleted`         TINYINT         NOT NULL DEFAULT 0,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_bill_no` (`tenant_id`, `bill_no`),
  KEY `idx_applicant` (`tenant_id`, `applicant_id`, `status`),
  KEY `idx_org` (`org_path`(255))
) ENGINE=InnoDB COMMENT='报销单';

CREATE TABLE IF NOT EXISTS `fin_expense_item` (
  `id`          BIGINT UNSIGNED NOT NULL,
  `tenant_id`   BIGINT UNSIGNED NOT NULL,
  `expense_id`  BIGINT UNSIGNED NOT NULL,
  `fee_type`    VARCHAR(32)     NOT NULL COMMENT '费用类型，映射科目',
  `amount`      DECIMAL(18,2)   NOT NULL,
  `tax_rate`    DECIMAL(6,4)    NOT NULL DEFAULT 0,
  `tax_amount`  DECIMAL(18,2)   NOT NULL DEFAULT 0,
  `invoice_id`  BIGINT UNSIGNED          DEFAULT NULL,
  `occur_date`  DATE                     DEFAULT NULL,
  `remark`      VARCHAR(255)             DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_expense` (`expense_id`)
) ENGINE=InnoDB COMMENT='报销明细';

-- 付款单 | Payment slip
CREATE TABLE IF NOT EXISTS `fin_payment` (
  `id`              BIGINT UNSIGNED NOT NULL,
  `tenant_id`       BIGINT UNSIGNED NOT NULL,
  `org_id`          BIGINT UNSIGNED NOT NULL,
  `pay_no`          VARCHAR(64)     NOT NULL,
  `biz_type`        VARCHAR(32)     NOT NULL COMMENT 'EXPENSE/CONTRACT/OTHER',
  `biz_id`          VARCHAR(64)     NOT NULL,
  `payee_name`      VARCHAR(255)    NOT NULL,
  `payee_account`   VARCHAR(64)              DEFAULT NULL,
  `amount`          DECIMAL(18,2)   NOT NULL,
  `status`          VARCHAR(20)     NOT NULL DEFAULT 'DRAFT' COMMENT 'DRAFT/APPROVED/PAID/FAILED',
  `pay_date`        DATE                     DEFAULT NULL,
  `process_inst_id` BIGINT UNSIGNED          DEFAULT NULL,
  `voucher_id`      BIGINT UNSIGNED          DEFAULT NULL,
  `create_time`     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time`     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_pay_no` (`tenant_id`, `pay_no`),
  KEY `idx_biz` (`biz_type`, `biz_id`)
) ENGINE=InnoDB COMMENT='付款单';

-- 凭证 | Voucher
CREATE TABLE IF NOT EXISTS `fin_voucher` (
  `id`            BIGINT UNSIGNED NOT NULL,
  `tenant_id`     BIGINT UNSIGNED NOT NULL,
  `org_id`        BIGINT UNSIGNED NOT NULL,
  `year`          SMALLINT        NOT NULL,
  `month`         TINYINT         NOT NULL,
  `voucher_no`    VARCHAR(32)     NOT NULL COMMENT '期间内顺序号',
  `biz_type`      VARCHAR(32)     NOT NULL COMMENT 'EXPENSE/PAYMENT/MANUAL',
  `biz_id`        VARCHAR(64)              DEFAULT NULL,
  `summary`       VARCHAR(255)             DEFAULT NULL,
  `total_debit`   DECIMAL(18,2)   NOT NULL,
  `total_credit`  DECIMAL(18,2)   NOT NULL,
  `status`        VARCHAR(16)     NOT NULL DEFAULT 'DRAFT' COMMENT 'DRAFT/POSTED/REVERSED',
  `post_time`     DATETIME(3)              DEFAULT NULL,
  `create_time`   DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_voucher_no` (`tenant_id`, `year`, `month`, `voucher_no`),
  KEY `idx_biz` (`biz_type`, `biz_id`),
  KEY `idx_period` (`tenant_id`, `year`, `month`)
) ENGINE=InnoDB COMMENT='记账凭证';

CREATE TABLE IF NOT EXISTS `fin_voucher_entry` (
  `id`            BIGINT UNSIGNED NOT NULL,
  `tenant_id`     BIGINT UNSIGNED NOT NULL,
  `voucher_id`    BIGINT UNSIGNED NOT NULL,
  `line_no`       INT             NOT NULL,
  `account_code`  VARCHAR(32)     NOT NULL,
  `summary`       VARCHAR(255)             DEFAULT NULL,
  `debit_amount`  DECIMAL(18,2)   NOT NULL DEFAULT 0,
  `credit_amount` DECIMAL(18,2)   NOT NULL DEFAULT 0,
  `aux_json`      JSON                     DEFAULT NULL COMMENT '辅助核算（部门/项目/人员）',
  PRIMARY KEY (`id`),
  KEY `idx_voucher` (`voucher_id`),
  KEY `idx_account` (`tenant_id`, `account_code`)
) ENGINE=InnoDB COMMENT='凭证分录';

-- 本库事务消息发件箱与消费幂等表（与 biz_finance 本地事务同库，结构与其他库一致） | This library's transaction message outbox and consumption idempotent table (same library as biz_finance local transactions, with the same structure as other libraries)
CREATE TABLE IF NOT EXISTS `sys_outbox` (
  `id`              BIGINT UNSIGNED NOT NULL,
  `tenant_id`       BIGINT UNSIGNED NOT NULL,
  `event_id`        VARCHAR(64)     NOT NULL,
  `topic`           VARCHAR(128)    NOT NULL,
  `event_type`      VARCHAR(64)     NOT NULL,
  `payload`         JSON            NOT NULL,
  `status`          VARCHAR(16)     NOT NULL DEFAULT 'NEW' COMMENT 'NEW/SENT/FAILED',
  `retry_count`     INT             NOT NULL DEFAULT 0,
  `next_retry_time` DATETIME(3)              DEFAULT NULL,
  `create_time`     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time`     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_event` (`event_id`),
  KEY `idx_status_retry` (`status`, `next_retry_time`),
  KEY `idx_topic` (`topic`, `create_time`)
) ENGINE=InnoDB COMMENT='事务消息发件箱';

CREATE TABLE IF NOT EXISTS `sys_idempotent` (
  `id`          BIGINT UNSIGNED NOT NULL,
  `idem_key`    VARCHAR(128)    NOT NULL,
  `biz_type`    VARCHAR(32)     NOT NULL,
  `create_time` DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_idem` (`idem_key`)
) ENGINE=InnoDB COMMENT='消费幂等表';


-- ============================================================
-- 五、经营库 biz_operation（合同、项目、目标、业务量台账） | V. Operation Database biz_operation (contracts, projects, targets, business volume ledger)
-- ============================================================
CREATE DATABASE IF NOT EXISTS `biz_operation` DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
USE `biz_operation`;

CREATE TABLE IF NOT EXISTS `op_contract` (
  `id`                BIGINT UNSIGNED NOT NULL,
  `tenant_id`         BIGINT UNSIGNED NOT NULL,
  `org_id`            BIGINT UNSIGNED NOT NULL,
  `org_path`          VARCHAR(512)    NOT NULL,
  `contract_no`       VARCHAR(64)     NOT NULL,
  `name`              VARCHAR(255)    NOT NULL,
  `contract_type`     VARCHAR(20)     NOT NULL COMMENT 'SALE销售/PURCHASE采购/SERVICE服务',
  `party_name`        VARCHAR(255)    NOT NULL COMMENT '对方单位',
  `amount`            DECIMAL(18,2)   NOT NULL,
  `sign_date`         DATE                     DEFAULT NULL,
  `owner_id`          BIGINT UNSIGNED          DEFAULT NULL COMMENT '负责人',
  `status`            VARCHAR(20)     NOT NULL DEFAULT 'DRAFT'
                      COMMENT 'DRAFT/RUNNING/ACTIVE/COMPLETED/TERMINATED',
  `process_inst_id`   BIGINT UNSIGNED          DEFAULT NULL,
  `received_amount`   DECIMAL(18,2)   NOT NULL DEFAULT 0 COMMENT '已回款',
  `finance_sync_flag` TINYINT         NOT NULL DEFAULT 0 COMMENT '0未同步 1已同步 2同步失败',
  `create_time`       DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time`       DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  `deleted`           TINYINT         NOT NULL DEFAULT 0,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_contract_no` (`tenant_id`, `contract_no`),
  KEY `idx_org` (`org_path`(255))
) ENGINE=InnoDB COMMENT='合同';

CREATE TABLE IF NOT EXISTS `op_project` (
  `id`                BIGINT UNSIGNED NOT NULL,
  `tenant_id`         BIGINT UNSIGNED NOT NULL,
  `org_id`            BIGINT UNSIGNED NOT NULL,
  `org_path`          VARCHAR(512)    NOT NULL,
  `project_no`        VARCHAR(64)     NOT NULL,
  `name`              VARCHAR(255)    NOT NULL,
  `manager_id`        BIGINT UNSIGNED          DEFAULT NULL,
  `budget_amount`     DECIMAL(18,2)   NOT NULL DEFAULT 0,
  `actual_cost`       DECIMAL(18,2)   NOT NULL DEFAULT 0,
  `progress`          DECIMAL(5,2)    NOT NULL DEFAULT 0,
  `start_date`        DATE                     DEFAULT NULL,
  `end_date`          DATE                     DEFAULT NULL,
  `status`            VARCHAR(20)     NOT NULL DEFAULT 'DRAFT',
  `finance_sync_flag` TINYINT         NOT NULL DEFAULT 0,
  `create_time`       DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time`       DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  `deleted`           TINYINT         NOT NULL DEFAULT 0,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_project_no` (`tenant_id`, `project_no`),
  KEY `idx_org` (`org_path`(255))
) ENGINE=InnoDB COMMENT='项目';

CREATE TABLE IF NOT EXISTS `op_target` (
  `id`           BIGINT UNSIGNED NOT NULL,
  `tenant_id`    BIGINT UNSIGNED NOT NULL,
  `org_id`       BIGINT UNSIGNED NOT NULL,
  `year`         SMALLINT        NOT NULL,
  `metric_code`  VARCHAR(64)     NOT NULL COMMENT '关联 bi_metric_def',
  `target_value` DECIMAL(18,4)   NOT NULL,
  `create_time`  DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_target` (`tenant_id`, `org_id`, `year`, `metric_code`)
) ENGINE=InnoDB COMMENT='经营目标';

CREATE TABLE IF NOT EXISTS `op_biz_data` (
  `id`          BIGINT UNSIGNED NOT NULL,
  `tenant_id`   BIGINT UNSIGNED NOT NULL,
  `org_id`      BIGINT UNSIGNED NOT NULL,
  `metric_code` VARCHAR(64)     NOT NULL,
  `biz_date`    DATE            NOT NULL,
  `value`       DECIMAL(18,4)   NOT NULL,
  `source`      VARCHAR(32)     NOT NULL COMMENT 'MANUAL/IMPORT/EVENT',
  `dim_json`    JSON                     DEFAULT NULL,
  `create_time` DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  KEY `idx_metric_date` (`tenant_id`, `metric_code`, `biz_date`)
) ENGINE=InnoDB COMMENT='业务量台账';

-- 本库事务消息发件箱与消费幂等表（与 biz_operation 本地事务同库，结构与其他库一致） | Local transactional message outbox and consumption idempotency table (same database as biz_operation local transactions, structure consistent with other databases)
CREATE TABLE IF NOT EXISTS `sys_outbox` (
  `id`              BIGINT UNSIGNED NOT NULL,
  `tenant_id`       BIGINT UNSIGNED NOT NULL,
  `event_id`        VARCHAR(64)     NOT NULL,
  `topic`           VARCHAR(128)    NOT NULL,
  `event_type`      VARCHAR(64)     NOT NULL,
  `payload`         JSON            NOT NULL,
  `status`          VARCHAR(16)     NOT NULL DEFAULT 'NEW' COMMENT 'NEW/SENT/FAILED',
  `retry_count`     INT             NOT NULL DEFAULT 0,
  `next_retry_time` DATETIME(3)              DEFAULT NULL,
  `create_time`     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time`     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_event` (`event_id`),
  KEY `idx_status_retry` (`status`, `next_retry_time`),
  KEY `idx_topic` (`topic`, `create_time`)
) ENGINE=InnoDB COMMENT='事务消息发件箱';

CREATE TABLE IF NOT EXISTS `sys_idempotent` (
  `id`          BIGINT UNSIGNED NOT NULL,
  `idem_key`    VARCHAR(128)    NOT NULL,
  `biz_type`    VARCHAR(32)     NOT NULL,
  `create_time` DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_idem` (`idem_key`)
) ENGINE=InnoDB COMMENT='消费幂等表';


-- ============================================================
-- 六、指标库 biz_bi（指标定义、看板配置） | 6. Indicator Library biz_bi (Indicator Definition, Kanban Configuration)
-- ============================================================
CREATE DATABASE IF NOT EXISTS `biz_bi` DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
USE `biz_bi`;

CREATE TABLE IF NOT EXISTS `bi_metric_def` (
  `id`           BIGINT UNSIGNED NOT NULL,
  `tenant_id`    BIGINT UNSIGNED NOT NULL,
  `metric_code`  VARCHAR(64)     NOT NULL,
  `name`         VARCHAR(128)    NOT NULL,
  `domain`       VARCHAR(16)     NOT NULL COMMENT 'OA/FIN/OP',
  `agg_type`     VARCHAR(16)     NOT NULL COMMENT 'SUM/COUNT/AVG/RATE/EXPR',
  `formula`      VARCHAR(512)             DEFAULT NULL COMMENT 'expr 计算公式',
  `unit`         VARCHAR(16)              DEFAULT NULL,
  `caliber_desc` VARCHAR(500)             DEFAULT NULL COMMENT '口径说明（业务确认）',
  `dims`         JSON                     DEFAULT NULL COMMENT '可用维度',
  `status`       TINYINT         NOT NULL DEFAULT 1,
  `create_time`  DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_metric` (`tenant_id`, `metric_code`)
) ENGINE=InnoDB COMMENT='指标定义（全平台唯一口径来源）';

CREATE TABLE IF NOT EXISTS `bi_dashboard` (
  `id`          BIGINT UNSIGNED NOT NULL,
  `tenant_id`   BIGINT UNSIGNED NOT NULL,
  `code`        VARCHAR(64)     NOT NULL,
  `name`        VARCHAR(128)    NOT NULL,
  `board_type`  VARCHAR(16)     NOT NULL COMMENT 'SCREEN大屏/DASH看板',
  `layout_json` JSON            NOT NULL COMMENT '组件与图表配置',
  `data_scope`  VARCHAR(20)     NOT NULL DEFAULT 'DEPT_AND_SUB',
  `status`      TINYINT         NOT NULL DEFAULT 1,
  `create_time` DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_code` (`tenant_id`, `code`)
) ENGINE=InnoDB COMMENT='看板/大屏配置';

-- 抽取任务定义：源表与列名以结构化字段保存，服务端按白名单校验后拼装只读 SQL。 | Extraction task definition: source table and column names are saved as structured fields, and the server whitelists and assembles the read-only SQL.
CREATE TABLE IF NOT EXISTS `etl_job` (
  `id`             BIGINT UNSIGNED NOT NULL,
  `tenant_id`      BIGINT UNSIGNED NOT NULL,
  `job_code`       VARCHAR(64)     NOT NULL COMMENT '任务编码，内置任务固定：finance.expense 等',
  `name`           VARCHAR(128)    NOT NULL COMMENT '任务名称',
  `source_table`   VARCHAR(64)     NOT NULL COMMENT '源表（库.表，需在内置白名单内）',
  `id_column`      VARCHAR(32)     NOT NULL DEFAULT 'id' COMMENT '增量水位列',
  `value_column`   VARCHAR(32)     NOT NULL COMMENT '金额/数值列',
  `date_column`    VARCHAR(32)     NOT NULL COMMENT '业务日期列',
  `org_column`     VARCHAR(32)     NOT NULL DEFAULT 'org_id' COMMENT '组织列',
  `status_column`  VARCHAR(32)              DEFAULT NULL COMMENT '状态过滤列，空表示不过滤',
  `status_value`   VARCHAR(32)              DEFAULT NULL COMMENT '状态过滤取值',
  `deleted_column` VARCHAR(32)              DEFAULT NULL COMMENT '软删列，非空时附加 =0 条件',
  `dim_column`     VARCHAR(32)              DEFAULT NULL COMMENT '维度列（透传为 dim_json）',
  `metric_column`  VARCHAR(32)              DEFAULT NULL COMMENT '指标编码列',
  `metric_code`    VARCHAR(64)              DEFAULT NULL COMMENT '固定指标编码',
  `domain`         VARCHAR(16)     NOT NULL DEFAULT 'OP' COMMENT '业务域：OA/FIN/OP',
  `batch_size`     INT             NOT NULL DEFAULT 1000 COMMENT '单批读取行数',
  `enabled`        TINYINT         NOT NULL DEFAULT 1 COMMENT '1=启用 0=停用',
  `create_time`    DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时间',
  `update_time`    DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '更新时间',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_job` (`tenant_id`, `job_code`),
  KEY `idx_enabled` (`tenant_id`, `enabled`)
) ENGINE=InnoDB COMMENT='ETL 抽取任务定义';

-- 本库事务消息发件箱与消费幂等表（与 biz_bi 本地事务同库，结构与其他库一致） | Local transactional message outbox & consumption idempotent table (same database as biz_bi local transaction, structure consistent with other databases)
CREATE TABLE IF NOT EXISTS `sys_outbox` (
  `id`              BIGINT UNSIGNED NOT NULL,
  `tenant_id`       BIGINT UNSIGNED NOT NULL,
  `event_id`        VARCHAR(64)     NOT NULL,
  `topic`           VARCHAR(128)    NOT NULL,
  `event_type`      VARCHAR(64)     NOT NULL,
  `payload`         JSON            NOT NULL,
  `status`          VARCHAR(16)     NOT NULL DEFAULT 'NEW' COMMENT 'NEW/SENT/FAILED',
  `retry_count`     INT             NOT NULL DEFAULT 0,
  `next_retry_time` DATETIME(3)              DEFAULT NULL,
  `create_time`     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time`     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_event` (`event_id`),
  KEY `idx_status_retry` (`status`, `next_retry_time`),
  KEY `idx_topic` (`topic`, `create_time`)
) ENGINE=InnoDB COMMENT='事务消息发件箱';

CREATE TABLE IF NOT EXISTS `sys_idempotent` (
  `id`          BIGINT UNSIGNED NOT NULL,
  `idem_key`    VARCHAR(128)    NOT NULL,
  `biz_type`    VARCHAR(32)     NOT NULL,
  `create_time` DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_idem` (`idem_key`)
) ENGINE=InnoDB COMMENT='消费幂等表';


-- ============================================================
-- 七、基础数据库 strata_base（字典、字典项、单号序列、审计日志、接口调用日志） | 7. Basic database strata_base (dictionary, dictionary items, serial numbers, audit logs, API call logs)
-- ============================================================
CREATE DATABASE IF NOT EXISTS `strata_base` DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
USE `strata_base`;

CREATE TABLE IF NOT EXISTS `sys_dict` (
  `id`          BIGINT UNSIGNED NOT NULL,
  `tenant_id`   BIGINT UNSIGNED NOT NULL,
  `dict_code`   VARCHAR(64)     NOT NULL,
  `dict_name`   VARCHAR(64)     NOT NULL,
  `create_time` DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_dict` (`tenant_id`, `dict_code`)
) ENGINE=InnoDB COMMENT='数据字典';

CREATE TABLE IF NOT EXISTS `sys_dict_item` (
  `id`          BIGINT UNSIGNED NOT NULL,
  `tenant_id`   BIGINT UNSIGNED NOT NULL,
  `dict_code`   VARCHAR(64)     NOT NULL,
  `item_value`  VARCHAR(64)     NOT NULL,
  `item_label`  VARCHAR(128)    NOT NULL,
  `sort_no`     INT             NOT NULL DEFAULT 0,
  `status`      TINYINT         NOT NULL DEFAULT 1,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_item` (`tenant_id`, `dict_code`, `item_value`)
) ENGINE=InnoDB COMMENT='字典项';

CREATE TABLE IF NOT EXISTS `sys_serial` (
  `id`           BIGINT UNSIGNED NOT NULL,
  `tenant_id`    BIGINT UNSIGNED NOT NULL,
  `biz_type`     VARCHAR(32)     NOT NULL,
  `prefix`       VARCHAR(16)     NOT NULL,
  `date_part`    VARCHAR(16)     NOT NULL COMMENT '如 20261204',
  `current_val`  BIGINT          NOT NULL DEFAULT 0,
  `step`         INT             NOT NULL DEFAULT 100,
  `update_time`  DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_serial` (`tenant_id`, `biz_type`, `date_part`)
) ENGINE=InnoDB COMMENT='单号序列';

-- 审计日志：按月分区 | Audit logs: Quartered by month
CREATE TABLE IF NOT EXISTS `sys_audit_log` (
  `id`          BIGINT UNSIGNED NOT NULL,
  `tenant_id`   BIGINT UNSIGNED NOT NULL,
  `org_id`      BIGINT UNSIGNED          DEFAULT NULL,
  `user_id`     BIGINT UNSIGNED          DEFAULT NULL,
  `module`      VARCHAR(32)     NOT NULL,
  `action`      VARCHAR(64)     NOT NULL,
  `biz_type`    VARCHAR(32)              DEFAULT NULL,
  `biz_id`      VARCHAR(64)              DEFAULT NULL,
  `detail`      JSON                     DEFAULT NULL,
  `ip`          VARCHAR(64)              DEFAULT NULL,
  `create_time` DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`, `create_time`),
  KEY `idx_user_time` (`user_id`, `create_time`)
) ENGINE=InnoDB COMMENT='审计日志'
PARTITION BY RANGE (TO_DAYS(`create_time`)) (
  PARTITION p202612 VALUES LESS THAN (TO_DAYS('2027-01-01')),
  PARTITION p202701 VALUES LESS THAN (TO_DAYS('2027-02-01')),
  PARTITION p202702 VALUES LESS THAN (TO_DAYS('2027-03-01')),
  PARTITION pmax    VALUES LESS THAN MAXVALUE
);

-- 接口调用日志：由网关异步批量写入，用于接口调用明细与按功能/用户统计；运维级数据不区分租户 | API call logs: written asynchronously in batches by the gateway for call details and per-function / per-user statistics; operational data not partitioned by tenant
CREATE TABLE IF NOT EXISTS `sys_api_log` (
  `id`            BIGINT UNSIGNED NOT NULL,
  `user_id`       BIGINT UNSIGNED          DEFAULT NULL,
  `username`      VARCHAR(64)              DEFAULT NULL,
  `client_ip`     VARCHAR(64)              DEFAULT NULL,
  `method`        VARCHAR(8)      NOT NULL,
  `path`          VARCHAR(255)    NOT NULL,
  `api_key`       VARCHAR(191)    NOT NULL,
  `module`        VARCHAR(32)     NOT NULL,
  `func_name`     VARCHAR(128)    NOT NULL,
  `status_code`   INT             NOT NULL,
  `success`       TINYINT(1)      NOT NULL DEFAULT 1,
  `duration_ms`   INT             NOT NULL DEFAULT 0,
  `request_param` MEDIUMTEXT,
  `response_body` MEDIUMTEXT,
  `error_msg`     VARCHAR(512)             DEFAULT NULL,
  `trace_id`      VARCHAR(64)              DEFAULT NULL,
  `user_agent`    VARCHAR(255)             DEFAULT NULL,
  `create_time`   DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`, `create_time`),
  KEY `idx_api_time` (`api_key`, `create_time`),
  KEY `idx_user_time` (`user_id`, `create_time`),
  KEY `idx_success_time` (`success`, `create_time`),
  KEY `idx_module_time` (`module`, `create_time`)
) ENGINE=InnoDB COMMENT='接口调用日志'
PARTITION BY RANGE (TO_DAYS(`create_time`)) (
  PARTITION p202612 VALUES LESS THAN (TO_DAYS('2027-01-01')),
  PARTITION p202701 VALUES LESS THAN (TO_DAYS('2027-02-01')),
  PARTITION p202702 VALUES LESS THAN (TO_DAYS('2027-03-01')),
  PARTITION pmax    VALUES LESS THAN MAXVALUE
);

-- 本库事务消息发件箱与消费幂等表（与 strata_base 本地事务同库，结构与其他库一致） | This library's transaction message outbox and consumption idempotent table (same as strata_base local transactions, same structure as other databases)
CREATE TABLE IF NOT EXISTS `sys_outbox` (
  `id`              BIGINT UNSIGNED NOT NULL,
  `tenant_id`       BIGINT UNSIGNED NOT NULL,
  `event_id`        VARCHAR(64)     NOT NULL,
  `topic`           VARCHAR(128)    NOT NULL,
  `event_type`      VARCHAR(64)     NOT NULL,
  `payload`         JSON            NOT NULL,
  `status`          VARCHAR(16)     NOT NULL DEFAULT 'NEW' COMMENT 'NEW/SENT/FAILED',
  `retry_count`     INT             NOT NULL DEFAULT 0,
  `next_retry_time` DATETIME(3)              DEFAULT NULL,
  `create_time`     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time`     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_event` (`event_id`),
  KEY `idx_status_retry` (`status`, `next_retry_time`),
  KEY `idx_topic` (`topic`, `create_time`)
) ENGINE=InnoDB COMMENT='事务消息发件箱';

CREATE TABLE IF NOT EXISTS `sys_idempotent` (
  `id`          BIGINT UNSIGNED NOT NULL,
  `idem_key`    VARCHAR(128)    NOT NULL,
  `biz_type`    VARCHAR(32)     NOT NULL,
  `create_time` DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_idem` (`idem_key`)
) ENGINE=InnoDB COMMENT='消费幂等表';


-- ============================================================
-- 八、文件服务库 strata_file（文件元数据） | VIII. File Service Database strata_file (file metadata)
-- ============================================================
CREATE DATABASE IF NOT EXISTS `strata_file` DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
USE `strata_file`;

CREATE TABLE IF NOT EXISTS `sys_file` (
  `id`            BIGINT UNSIGNED NOT NULL,
  `tenant_id`     BIGINT UNSIGNED NOT NULL,
  `file_name`     VARCHAR(255)    NOT NULL,
  `object_key`    VARCHAR(255)    NOT NULL COMMENT 'MinIO 对象键',
  `file_size`     BIGINT          NOT NULL DEFAULT 0,
  `content_type`  VARCHAR(128)             DEFAULT NULL,
  `md5`           VARCHAR(32)              DEFAULT NULL,
  `sha256`        CHAR(64)                 DEFAULT NULL COMMENT '同租户同内容去重依据',
  `biz_type`      VARCHAR(32)              DEFAULT NULL,
  `biz_id`        VARCHAR(64)              DEFAULT NULL,
  `created_by`    BIGINT UNSIGNED          DEFAULT NULL,
  `upload_status` TINYINT         NOT NULL DEFAULT 1 COMMENT '0 直传申请未完成 / 1 对象已就位 / 2 超期回收',
  `deleted`       TINYINT         NOT NULL DEFAULT 0 COMMENT '逻辑删除标记',
  `create_time`   DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time`   DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  KEY `idx_biz` (`biz_type`, `biz_id`),
  KEY `idx_tenant_sha256` (`tenant_id`, `sha256`),
  KEY `idx_tenant_time` (`tenant_id`, `create_time`)
) ENGINE=InnoDB COMMENT='文件元数据';

-- 本库事务消息发件箱与消费幂等表（与 strata_file 本地事务同库，结构与其他库一致） | Local transactional message outbox and consumption idempotency table (same database as strata_file local transactions, structure consistent with other databases)
CREATE TABLE IF NOT EXISTS `sys_outbox` (
  `id`              BIGINT UNSIGNED NOT NULL,
  `tenant_id`       BIGINT UNSIGNED NOT NULL,
  `event_id`        VARCHAR(64)     NOT NULL,
  `topic`           VARCHAR(128)    NOT NULL,
  `event_type`      VARCHAR(64)     NOT NULL,
  `payload`         JSON            NOT NULL,
  `status`          VARCHAR(16)     NOT NULL DEFAULT 'NEW' COMMENT 'NEW/SENT/FAILED',
  `retry_count`     INT             NOT NULL DEFAULT 0,
  `next_retry_time` DATETIME(3)              DEFAULT NULL,
  `create_time`     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time`     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_event` (`event_id`),
  KEY `idx_status_retry` (`status`, `next_retry_time`),
  KEY `idx_topic` (`topic`, `create_time`)
) ENGINE=InnoDB COMMENT='事务消息发件箱';

CREATE TABLE IF NOT EXISTS `sys_idempotent` (
  `id`          BIGINT UNSIGNED NOT NULL,
  `idem_key`    VARCHAR(128)    NOT NULL,
  `biz_type`    VARCHAR(32)     NOT NULL,
  `create_time` DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_idem` (`idem_key`)
) ENGINE=InnoDB COMMENT='消费幂等表';


-- ============================================================
-- 九、通知服务库 strata_notify（P5 前无业务表，仅事务消息与幂等表） | 9. Notification Service Library strata_notify (no business table before P5, only transaction messages and idempotence table)
-- ============================================================
-- 通知服务专用库，表结构待 P5 补充 | Notify the service-dedicated library; table structure to be supplemented by P5
-- 注：MySQL 8.0 的 CREATE DATABASE 不支持库级 COMMENT，故以本注释作为库说明 | Note: MySQL 8.0 CREATE DATABASE does not support database-level COMMENT, so this note serves as database description
CREATE DATABASE IF NOT EXISTS `strata_notify` DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
USE `strata_notify`;

-- 本库事务消息发件箱与消费幂等表（与 strata_notify 本地事务同库，结构与其他库一致） | Local transactional message outbox and consumption idempotency table (same database as strata_notify local transactions, structure consistent with other databases)
CREATE TABLE IF NOT EXISTS `sys_outbox` (
  `id`              BIGINT UNSIGNED NOT NULL,
  `tenant_id`       BIGINT UNSIGNED NOT NULL,
  `event_id`        VARCHAR(64)     NOT NULL,
  `topic`           VARCHAR(128)    NOT NULL,
  `event_type`      VARCHAR(64)     NOT NULL,
  `payload`         JSON            NOT NULL,
  `status`          VARCHAR(16)     NOT NULL DEFAULT 'NEW' COMMENT 'NEW/SENT/FAILED',
  `retry_count`     INT             NOT NULL DEFAULT 0,
  `next_retry_time` DATETIME(3)              DEFAULT NULL,
  `create_time`     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time`     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_event` (`event_id`),
  KEY `idx_status_retry` (`status`, `next_retry_time`),
  KEY `idx_topic` (`topic`, `create_time`)
) ENGINE=InnoDB COMMENT='事务消息发件箱';

CREATE TABLE IF NOT EXISTS `sys_idempotent` (
  `id`          BIGINT UNSIGNED NOT NULL,
  `idem_key`    VARCHAR(128)    NOT NULL,
  `biz_type`    VARCHAR(32)     NOT NULL,
  `create_time` DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_idem` (`idem_key`)
) ENGINE=InnoDB COMMENT='消费幂等表';


-- ============================================================
-- 十、AI 服务库 strata_ai（工具注册表、工具调用、待确认动作、PAT） | 10. AI Service Library strata_ai (tool registry, tool calls, pending actions, PAT)
-- ============================================================
-- 注：MySQL 8.0 的 CREATE DATABASE 不支持库级 COMMENT，故以本注释作为库说明 | Note: MySQL 8.0 CREATE DATABASE does not support database-level COMMENT, so this note serves as database description
CREATE DATABASE IF NOT EXISTS `strata_ai` DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
USE `strata_ai`;

CREATE TABLE IF NOT EXISTS `ai_tool` (
  `id`             BIGINT UNSIGNED NOT NULL,
  `name`           VARCHAR(64)     NOT NULL,
  `title`          VARCHAR(128)    NOT NULL,
  `description`    VARCHAR(512)    NOT NULL,
  `method`         VARCHAR(8)      NOT NULL,
  `path`           VARCHAR(255)    NOT NULL,
  `input_schema`   JSON            NOT NULL,
  `risk_level`     VARCHAR(8)      NOT NULL DEFAULT 'R0' COMMENT 'R0/R1/R2',
  `required_roles` JSON                     DEFAULT NULL,
  `scopes`         JSON                     DEFAULT NULL,
  `idempotent`     TINYINT(1)      NOT NULL DEFAULT 0,
  `enabled`        TINYINT(1)      NOT NULL DEFAULT 1,
  `sort_no`        INT             NOT NULL DEFAULT 0,
  `create_time`    DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time`    DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_ai_tool_name` (`name`)
) ENGINE=InnoDB COMMENT='AI 工具注册表';

CREATE TABLE IF NOT EXISTS `ai_tool_call` (
  `id`             BIGINT UNSIGNED NOT NULL,
  `tool_name`      VARCHAR(64)     NOT NULL,
  `actor_user_id`  BIGINT UNSIGNED NOT NULL,
  `actor_username` VARCHAR(64)              DEFAULT NULL,
  `source`         VARCHAR(16)     NOT NULL COMMENT 'MCP/WORKFLOW',
  `source_ref`     VARCHAR(64)              DEFAULT NULL,
  `args_summary`   TEXT                     DEFAULT NULL,
  `result_summary` TEXT                     DEFAULT NULL,
  `status`         VARCHAR(16)     NOT NULL COMMENT 'SUCCESS/FAILED/PENDING_CONFIRM/DENIED/REJECTED',
  `http_status`    INT             NOT NULL DEFAULT 0,
  `duration_ms`    INT             NOT NULL DEFAULT 0,
  `error_msg`      VARCHAR(512)             DEFAULT NULL,
  `trace_id`       VARCHAR(64)              DEFAULT NULL,
  `create_time`    DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  KEY `idx_ai_call_tool_time` (`tool_name`, `create_time`),
  KEY `idx_ai_call_actor_time` (`actor_user_id`, `create_time`)
) ENGINE=InnoDB COMMENT='AI 工具调用记录';

CREATE TABLE IF NOT EXISTS `ai_pending_action` (
  `id`              BIGINT UNSIGNED NOT NULL,
  `actor_user_id`   BIGINT UNSIGNED NOT NULL,
  `actor_username`  VARCHAR(64)              DEFAULT NULL,
  `tool_name`       VARCHAR(64)     NOT NULL,
  `args`            JSON            NOT NULL,
  `summary`         VARCHAR(512)    NOT NULL,
  `status`          VARCHAR(16)     NOT NULL DEFAULT 'PENDING' COMMENT 'PENDING/CONFIRMED/EXECUTED/FAILED/REJECTED/EXPIRED',
  `source`          VARCHAR(16)     NOT NULL DEFAULT 'MCP',
  `source_ref`      VARCHAR(64)              DEFAULT NULL,
  `idempotency_key` VARCHAR(64)              DEFAULT NULL,
  `result_summary`  TEXT                     DEFAULT NULL,
  `error_msg`       VARCHAR(512)             DEFAULT NULL,
  `expires_at`      DATETIME(3)     NOT NULL,
  `confirmed_at`    DATETIME(3)              DEFAULT NULL,
  `executed_at`     DATETIME(3)              DEFAULT NULL,
  `create_time`     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time`     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_ai_action_idem` (`idempotency_key`),
  KEY `idx_ai_action_actor` (`actor_user_id`, `status`, `create_time`)
) ENGINE=InnoDB COMMENT='AI 待确认动作';

CREATE TABLE IF NOT EXISTS `ai_pat` (
  `id`            BIGINT UNSIGNED NOT NULL,
  `user_id`       BIGINT UNSIGNED NOT NULL,
  `company_id`    BIGINT UNSIGNED NOT NULL DEFAULT 0,
  `name`          VARCHAR(64)     NOT NULL,
  `token_prefix`  VARCHAR(16)     NOT NULL,
  `token_hash`    CHAR(64)        NOT NULL,
  `scopes`        JSON            NOT NULL,
  `status`        VARCHAR(16)     NOT NULL DEFAULT 'ACTIVE' COMMENT 'ACTIVE/REVOKED',
  `expires_at`    DATETIME(3)     NOT NULL,
  `last_used_at`  DATETIME(3)              DEFAULT NULL,
  `last_used_ip`  VARCHAR(64)              DEFAULT NULL,
  `revoked_at`    DATETIME(3)              DEFAULT NULL,
  `create_time`   DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_ai_pat_prefix` (`token_prefix`),
  KEY `idx_ai_pat_user` (`user_id`, `status`)
) ENGINE=InnoDB COMMENT='AI 个人访问令牌';

-- 本库事务消息发件箱与消费幂等表（与 strata_ai 本地事务同库，结构与其他库一致） | Local transactional message outbox and consumption idempotency table (same database as strata_ai local transactions, structure consistent with other databases)
CREATE TABLE IF NOT EXISTS `sys_outbox` (
  `id`              BIGINT UNSIGNED NOT NULL,
  `tenant_id`       BIGINT UNSIGNED NOT NULL,
  `event_id`        VARCHAR(64)     NOT NULL,
  `topic`           VARCHAR(128)    NOT NULL,
  `event_type`      VARCHAR(64)     NOT NULL,
  `payload`         JSON            NOT NULL,
  `status`          VARCHAR(16)     NOT NULL DEFAULT 'NEW' COMMENT 'NEW/SENT/FAILED',
  `retry_count`     INT             NOT NULL DEFAULT 0,
  `next_retry_time` DATETIME(3)              DEFAULT NULL,
  `create_time`     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `update_time`     DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_event` (`event_id`),
  KEY `idx_status_retry` (`status`, `next_retry_time`),
  KEY `idx_topic` (`topic`, `create_time`)
) ENGINE=InnoDB COMMENT='事务消息发件箱';

CREATE TABLE IF NOT EXISTS `sys_idempotent` (
  `id`          BIGINT UNSIGNED NOT NULL,
  `idem_key`    VARCHAR(128)    NOT NULL,
  `biz_type`    VARCHAR(32)     NOT NULL,
  `create_time` DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_idem` (`idem_key`)
) ENGINE=InnoDB COMMENT='消费幂等表';

SET FOREIGN_KEY_CHECKS = 1;
