-- ============================================================
-- 通知中心（platform_notify）业务表增量 DDL | Notify the Center (platform_notify) business table incremental DDL
-- 内容与 deploy/mysql/init/03_notify.sql 保持一致 | Content consistent with deploy/mysql/init/03_notify.sql
-- 幂等：全部使用 CREATE TABLE IF NOT EXISTS，可重复执行 | Idempotency: Always use CREATE TABLE IF NOT EXISTS, can be executed repeatedly
-- 口径：bigint unsigned 雪花主键 + tenant_id + create_time datetime(3)， | Aperture: bigint unsigned snowflake primary key + tenant_id + create_time datetime(3),
--       utf8mb4 / utf8mb4_0900_ai_ci，与 P0 既有 DDL 风格一致 | utf8mb4 / utf8mb4_0900_ai_ci, consistent with P0's existing DDL style
-- ============================================================

USE platform_notify;

-- 通知模板：同一租户下 template_code + channel 唯一。 | Notification template: template_code + channel unique under the same tenant.
CREATE TABLE IF NOT EXISTS `notify_template` (
  `id` bigint unsigned NOT NULL COMMENT '雪花主键',
  `tenant_id` bigint unsigned NOT NULL COMMENT '租户 ID',
  `template_code` varchar(64) NOT NULL COMMENT '模板编码',
  `template_name` varchar(128) NOT NULL COMMENT '模板名称',
  `channel` varchar(16) NOT NULL COMMENT '渠道：INBOX/EMAIL/SMS/WEBHOOK',
  `title_tpl` varchar(255) NOT NULL DEFAULT '' COMMENT '标题模板，占位符 {{.var}}',
  `content_tpl` text NOT NULL COMMENT '正文模板，占位符 {{.var}}',
  `enabled` tinyint NOT NULL DEFAULT '1' COMMENT '是否启用：1 启用 0 停用',
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时间',
  `update_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '更新时间',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_tenant_tpl_channel` (`tenant_id`,`template_code`,`channel`),
  KEY `idx_tenant_time` (`tenant_id`,`create_time`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='通知模板';

-- 通知消息：站内信为主，外部渠道由 send_status 标记投递状态。 | Notification messages: internal messages are primary, external channels marked by send_status for delivery status.
CREATE TABLE IF NOT EXISTS `notify_message` (
  `id` bigint unsigned NOT NULL COMMENT '雪花主键',
  `tenant_id` bigint unsigned NOT NULL COMMENT '租户 ID',
  `template_code` varchar(64) NOT NULL DEFAULT '' COMMENT '模板编码',
  `channel` varchar(16) NOT NULL DEFAULT 'INBOX' COMMENT '渠道：INBOX/EMAIL/SMS/WEBHOOK',
  `receiver_id` bigint unsigned NOT NULL COMMENT '接收人用户 ID',
  `title` varchar(255) NOT NULL DEFAULT '' COMMENT '渲染后的标题',
  `content` text NOT NULL COMMENT '渲染后的正文',
  `biz_type` varchar(32) NOT NULL DEFAULT '' COMMENT '业务类型',
  `biz_id` varchar(64) NOT NULL DEFAULT '' COMMENT '业务主键',
  `status` tinyint NOT NULL DEFAULT '0' COMMENT '阅读状态：0 未读 1 已读',
  `send_status` tinyint NOT NULL DEFAULT '0' COMMENT '投递状态：0 待发 1 成功 2 失败',
  `retry_count` int NOT NULL DEFAULT '0' COMMENT '重试次数',
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时间',
  `read_time` datetime(3) DEFAULT NULL COMMENT '阅读时间',
  `send_time` datetime(3) DEFAULT NULL COMMENT '投递时间',
  PRIMARY KEY (`id`),
  KEY `idx_receiver_status` (`receiver_id`,`status`),
  KEY `idx_tenant_time` (`tenant_id`,`create_time`),
  KEY `idx_biz` (`biz_type`,`biz_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='通知消息';

-- 投递日志：外部渠道每次投递尝试一条记录。 | Delivery Log: Record one attempt for each delivery attempt from external channels.
CREATE TABLE IF NOT EXISTS `notify_send_log` (
  `id` bigint unsigned NOT NULL COMMENT '雪花主键',
  `tenant_id` bigint unsigned NOT NULL COMMENT '租户 ID',
  `message_id` bigint unsigned NOT NULL COMMENT '消息 ID',
  `channel` varchar(16) NOT NULL COMMENT '投递渠道',
  `target` varchar(255) NOT NULL DEFAULT '' COMMENT '投递目标（邮箱/手机号/回调地址）',
  `result` tinyint NOT NULL DEFAULT '0' COMMENT '投递结果：0 未投递 1 成功 2 失败',
  `error_msg` varchar(512) NOT NULL DEFAULT '' COMMENT '失败原因',
  `create_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '创建时间',
  PRIMARY KEY (`id`),
  KEY `idx_message` (`message_id`),
  KEY `idx_tenant_time` (`tenant_id`,`create_time`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='通知投递日志';
