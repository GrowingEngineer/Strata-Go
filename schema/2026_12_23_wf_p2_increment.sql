-- ============================================================
-- workflow P2 增量脚本（不改动 mysql_schema.sql 中已有 DDL） | workflow P2 incremental scripts (do not modify existing DDL in mysql_schema.sql)
-- 适用库：platform_wf | Applicable database: platform_wf
-- 内容： | Content:
--   1. wf_process_inst 增加 origin_inst_id，支撑「驳回后重提」关联原实例 | 1. wf_process_inst adds origin_inst_id to support "resubmit after rejection" linking the original instance
--   2. 为条件分支 / 抄送 / outbox 投递补充必要索引（已存在则跳过执行） | 2. Add necessary indexes for conditional branches / CC / outbox delivery (skip if already exists)
-- ============================================================

USE platform_wf;

-- 1. 驳回重提关联字段 | 1. Reject resubmission associated fields
ALTER TABLE wf_process_inst
  ADD COLUMN origin_inst_id BIGINT UNSIGNED NULL COMMENT '驳回重提来源实例ID' AFTER form_data;

-- 2. 条件分支求值：按实例取流程变量（wf_process_var 已有 uk_inst_var） | 2. Conditional branch evaluation: retrieve process variables by instance (wf_process_var already has uk_inst_var)
-- 3. 抄送查询：wf_process_cc 已有 idx_user(tenant_id,user_id,read_flag)，补充实例维度索引 | 3. CC query: wf_process_cc already has idx_user (tenant_id,user_id,read_flag), add instance dimension index
ALTER TABLE wf_process_cc
  ADD INDEX idx_inst (inst_id);

-- 4. outbox 投递：sys_outbox 已有 uk_event、idx_status_retry，补充按事件类型排查索引 | 4. outbox delivery: sys_outbox already has uk_event, idx_status_retry, add indexes for event type scanning.
ALTER TABLE sys_outbox
  ADD INDEX idx_topic (topic, create_time);
