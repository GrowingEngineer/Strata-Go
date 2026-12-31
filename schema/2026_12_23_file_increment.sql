-- ============================================================
-- 文件服务（platform_file）增量 DDL | File Service (platform_file) Incremental DDL
-- 背景：sys_file 已存在于 P0 基础表，缺少 sha256 去重、逻辑删除、 | Background: sys_file already exists in P0 base table, missing sha256 deduplication and logical deletion,
--       直传状态与更新时间字段，本脚本按需补齐。 | Direct transmission status and update time fields; this script fills in as needed.
-- 幂等：逐列检查 information_schema，已存在则跳过（MySQL 无 ADD COLUMN IF NOT EXISTS） | Idempotent: checks information_schema column by column, skips if already exists (MySQL has no ADD COLUMN IF NOT EXISTS).
-- ============================================================

USE platform_file;

-- 1) sha256：同租户同内容去重的唯一依据（md5 已过时，仅保留兼容） | 1) sha256: The only basis for deduplication of the same content within the same tenant (md5 is outdated and only kept for compatibility)
SET @ddl = IF((SELECT COUNT(*) FROM information_schema.COLUMNS
                WHERE TABLE_SCHEMA = 'platform_file' AND TABLE_NAME = 'sys_file' AND COLUMN_NAME = 'sha256') = 0,
              'ALTER TABLE `sys_file` ADD COLUMN `sha256` char(64) DEFAULT NULL AFTER `md5`',
              'SELECT 1');
PREPARE s FROM @ddl; EXECUTE s; DEALLOCATE PREPARE s;

-- 2) upload_status：0 直传申请未完成 / 1 对象已就位（供 24 小时清理任务扫描） | 2) upload_status: 0 direct upload application incomplete / 1 object in place (for 24-hour cleanup task scan)
SET @ddl = IF((SELECT COUNT(*) FROM information_schema.COLUMNS
                WHERE TABLE_SCHEMA = 'platform_file' AND TABLE_NAME = 'sys_file' AND COLUMN_NAME = 'upload_status') = 0,
              'ALTER TABLE `sys_file` ADD COLUMN `upload_status` tinyint NOT NULL DEFAULT 1 AFTER `created_by`',
              'SELECT 1');
PREPARE s FROM @ddl; EXECUTE s; DEALLOCATE PREPARE s;

-- 3) deleted：逻辑删除标记，删除时不动 MinIO 对象 | 3) deleted: logical deletion flag, do not touch MinIO objects when deleting.
SET @ddl = IF((SELECT COUNT(*) FROM information_schema.COLUMNS
                WHERE TABLE_SCHEMA = 'platform_file' AND TABLE_NAME = 'sys_file' AND COLUMN_NAME = 'deleted') = 0,
              'ALTER TABLE `sys_file` ADD COLUMN `deleted` tinyint NOT NULL DEFAULT 0 AFTER `upload_status`',
              'SELECT 1');
PREPARE s FROM @ddl; EXECUTE s; DEALLOCATE PREPARE s;

-- 4) update_time：记录最后一次状态变更时间 | 4) update_time: records the last status change time
SET @ddl = IF((SELECT COUNT(*) FROM information_schema.COLUMNS
                WHERE TABLE_SCHEMA = 'platform_file' AND TABLE_NAME = 'sys_file' AND COLUMN_NAME = 'update_time') = 0,
              'ALTER TABLE `sys_file` ADD COLUMN `update_time` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) AFTER `create_time`',
              'SELECT 1');
PREPARE s FROM @ddl; EXECUTE s; DEALLOCATE PREPARE s;

-- 5) 去重检索索引：(tenant_id, sha256) | 5) Deduplication search index: (tenant_id, sha256)
SET @ddl = IF((SELECT COUNT(*) FROM information_schema.STATISTICS
                WHERE TABLE_SCHEMA = 'platform_file' AND TABLE_NAME = 'sys_file' AND INDEX_NAME = 'idx_tenant_sha256') = 0,
              'ALTER TABLE `sys_file` ADD KEY `idx_tenant_sha256` (`tenant_id`,`sha256`)',
              'SELECT 1');
PREPARE s FROM @ddl; EXECUTE s; DEALLOCATE PREPARE s;

-- 6) 分页检索索引：(tenant_id, create_time) | 6) Pagination index: (tenant_id, create_time)
SET @ddl = IF((SELECT COUNT(*) FROM information_schema.STATISTICS
                WHERE TABLE_SCHEMA = 'platform_file' AND TABLE_NAME = 'sys_file' AND INDEX_NAME = 'idx_tenant_time') = 0,
              'ALTER TABLE `sys_file` ADD KEY `idx_tenant_time` (`tenant_id`,`create_time`)',
              'SELECT 1');
PREPARE s FROM @ddl; EXECUTE s; DEALLOCATE PREPARE s;
