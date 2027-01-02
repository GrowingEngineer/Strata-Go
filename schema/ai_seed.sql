-- ============================================================
-- AI 工具注册表种子数据（strata_ai.ai_tool，V1 共 17 个工具） | AI tool registry seed data (strata_ai.ai_tool, 17 tools in V1)
-- 来源：docs/04_ai_agent_design.md 5.3 工具清单，与 docs/01_api_inventory.md 对齐 | Source: docs/04_ai_agent_design.md 5.3 tool catalog, aligned with docs/01_api_inventory.md
-- 说明： | Notes:
--   1. 脚本幂等：按 name 唯一键 UPSERT，重复执行不会产生重复工具；不覆盖 enabled（管理员启停结果保留）。 | 1. Script is idempotent: UPSERT by unique name, no duplicate tools on re-run; enabled is not overwritten (admin toggles are preserved).
--   2. risk_level：R0 只读立即执行；R1 写操作需 Web 端本人确认（PAT 需 tools:write）；R2 敏感写 V1 一律拒绝。 | 2. risk_level: R0 read-only executes immediately; R1 writes require same-user confirmation in Web UI (PAT needs tools:write); R2 sensitive writes are always rejected in V1.
--   3. scopes 表示调用该工具所需 PAT scope：R0=tools:read，R1=tools:write；mcp:tools 为 MCP 请求的公共前置条件。 | 3. scopes lists the PAT scope required to call the tool: R0=tools:read, R1=tools:write; mcp:tools is the common prerequisite for MCP requests.
--   4. required_roles 为角色编码白名单（JSON 数组，空表示不限制）；strata_api_logs / strata_api_log_stats 仅管理员可用。 | 4. required_roles is a role code allowlist (JSON array, empty means unrestricted); strata_api_logs / strata_api_log_stats are admin-only.
--   5. strata_action_status 为本地工具（method=LOCAL），不访问下游 HTTP 服务。 | 5. strata_action_status is a local tool (method=LOCAL) and does not call a downstream HTTP service.
--   6. 部署方式：初始化容器按文件名顺序执行 deploy/mysql/init 下脚本，可将本文件复制为 deploy/mysql/init/04_ai_seed.sql； | 6. Deployment: the init container runs scripts in deploy/mysql/init in filename order; copy this file to deploy/mysql/init/04_ai_seed.sql,
--      已初始化的运行库可手工执行：mysql ... < schema/ai_seed.sql。 | for an already initialized runtime database execute manually: mysql ... < schema/ai_seed.sql.
-- ============================================================

USE `strata_ai`;

INSERT INTO `ai_tool`
  (`id`, `name`, `title`, `description`, `method`, `path`, `input_schema`, `risk_level`, `required_roles`, `scopes`, `idempotent`, `enabled`, `sort_no`)
VALUES
  (900001, 'strata_me', 'Current user profile', 'Get the profile, roles, organizations and data scope of the current user.',
   'GET', '/api/v1/iam/me',
   '{"type":"object","properties":{}}',
   'R0', NULL, '["tools:read"]', 1, 1, 10),

  (900002, 'strata_list_my_todo', 'List my to-do tasks', 'List pending approval tasks assigned to the current user.',
   'GET', '/api/v1/workflow/tasks/todo',
   '{"type":"object","properties":{"page":{"type":"integer","minimum":1},"page_size":{"type":"integer","minimum":1,"maximum":100}}}',
   'R0', NULL, '["tools:read"]', 1, 1, 20),

  (900003, 'strata_list_instances', 'List process instances', 'List process instances visible to the current user under data scope.',
   'GET', '/api/v1/workflow/instances',
   '{"type":"object","properties":{"status":{"type":"string","enum":["RUNNING","APPROVED","REJECTED","CANCELED"]},"proc_key":{"type":"string","maxLength":64},"page":{"type":"integer","minimum":1},"page_size":{"type":"integer","minimum":1,"maximum":100}}}',
   'R0', NULL, '["tools:read"]', 1, 1, 30),

  (900004, 'strata_get_instance', 'Get process instance detail', 'Get the detail of a process instance, including tasks and approval records.',
   'GET', '/api/v1/workflow/instances/{id}',
   '{"type":"object","properties":{"id":{"type":"integer","minimum":1}},"required":["id"]}',
   'R0', NULL, '["tools:read"]', 1, 1, 40),

  (900005, 'strata_dict_items', 'List dictionary items', 'List the enabled items of a data dictionary by code.',
   'GET', '/api/v1/basedata/dicts/{code}/items',
   '{"type":"object","properties":{"code":{"type":"string","maxLength":64}},"required":["code"]}',
   'R0', NULL, '["tools:read"]', 1, 1, 50),

  (900006, 'strata_list_leaves', 'List leave requests', 'List leave requests visible to the current user under data scope.',
   'GET', '/api/v1/oa/leaves',
   '{"type":"object","properties":{"leave_type":{"type":"string","maxLength":32},"bill_no":{"type":"string","maxLength":64},"status":{"type":"string","enum":["DRAFT","RUNNING","APPROVED","REJECTED","CANCELED"]},"start_time":{"type":"string","format":"date-time"},"end_time":{"type":"string","format":"date-time"},"page":{"type":"integer","minimum":1},"page_size":{"type":"integer","minimum":1,"maximum":100}}}',
   'R0', NULL, '["tools:read"]', 1, 1, 60),

  (900007, 'strata_get_leave', 'Get leave request detail', 'Get the detail of a leave request by id.',
   'GET', '/api/v1/oa/leaves/{id}',
   '{"type":"object","properties":{"id":{"type":"integer","minimum":1}},"required":["id"]}',
   'R0', NULL, '["tools:read"]', 1, 1, 70),

  (900008, 'strata_list_expenses', 'List expense claims', 'List expense claims visible to the current user under data scope.',
   'GET', '/api/v1/finance/expenses',
   '{"type":"object","properties":{"bill_no":{"type":"string","maxLength":64},"status":{"type":"string","enum":["DRAFT","RUNNING","APPROVED","REJECTED","CANCELED"]},"start_time":{"type":"string","format":"date-time"},"end_time":{"type":"string","format":"date-time"},"page":{"type":"integer","minimum":1},"page_size":{"type":"integer","minimum":1,"maximum":100}}}',
   'R0', NULL, '["tools:read"]', 1, 1, 80),

  (900009, 'strata_get_expense', 'Get expense claim detail', 'Get the detail of an expense claim by id.',
   'GET', '/api/v1/finance/expenses/{id}',
   '{"type":"object","properties":{"id":{"type":"integer","minimum":1}},"required":["id"]}',
   'R0', NULL, '["tools:read"]', 1, 1, 90),

  (900010, 'strata_operation_overview', 'Get operations overview', 'Get the business operations overview summary.',
   'GET', '/api/v1/operation/overview',
   '{"type":"object","properties":{}}',
   'R0', NULL, '["tools:read"]', 1, 1, 100),

  (900011, 'strata_bi_overview', 'Get BI metrics overview', 'Get the business intelligence metrics overview.',
   'GET', '/api/v1/bi/overview',
   '{"type":"object","properties":{}}',
   'R0', NULL, '["tools:read"]', 1, 1, 110),

  (900012, 'strata_bi_query', 'Query BI metric data', 'Query aggregated metric data by metric code and time range.',
   'GET', '/api/v1/bi/query',
   '{"type":"object","properties":{"metric_code":{"type":"string","maxLength":64},"start":{"type":"string","format":"date"},"end":{"type":"string","format":"date"},"granularity":{"type":"string","enum":["day","week","month","quarter","year"]},"agg":{"type":"string","enum":["sum","avg","max","min","count"]},"org_id":{"type":"integer","minimum":1}},"required":["metric_code"]}',
   'R0', NULL, '["tools:read"]', 1, 1, 120),

  (900013, 'strata_api_logs', 'List API call logs', 'Administrator only. List captured gateway API call logs with filters.',
   'GET', '/api/v1/basedata/api-logs',
   '{"type":"object","properties":{"keyword":{"type":"string","maxLength":128},"module":{"type":"string","maxLength":64},"method":{"type":"string","enum":["GET","POST","PUT","DELETE","PATCH"]},"success":{"type":"string","enum":["true","false"]},"user_id":{"type":"integer","minimum":1},"start_time":{"type":"string","format":"date-time"},"end_time":{"type":"string","format":"date-time"},"page":{"type":"integer","minimum":1},"page_size":{"type":"integer","minimum":1,"maximum":100}}}',
   'R0', '["super_admin"]', '["tools:read"]', 1, 1, 130),

  (900014, 'strata_api_log_stats', 'Get API call statistics', 'Administrator only. Get API call statistics grouped by function or user.',
   'GET', '/api/v1/basedata/api-logs/stats',
   '{"type":"object","properties":{"keyword":{"type":"string","maxLength":128},"module":{"type":"string","maxLength":64},"method":{"type":"string","enum":["GET","POST","PUT","DELETE","PATCH"]},"success":{"type":"string","enum":["true","false"]},"user_id":{"type":"integer","minimum":1},"start_time":{"type":"string","format":"date-time"},"end_time":{"type":"string","format":"date-time"}}}',
   'R0', '["super_admin"]', '["tools:read"]', 1, 1, 140),

  (900015, 'strata_action_status', 'Get pending action status', 'Read one of the caller''s own AI pending actions by id.',
   'LOCAL', 'action_status',
   '{"type":"object","properties":{"id":{"type":"integer","minimum":1}},"required":["id"]}',
   'R0', NULL, '["tools:read"]', 1, 1, 150),

  (900016, 'strata_create_leave_draft', 'Create leave draft', 'Create a DRAFT leave request for the current user. Requires web confirmation before execution.',
   'POST', '/api/v1/oa/leaves',
   '{"type":"object","properties":{"leave_type":{"type":"string","maxLength":32},"start_time":{"type":"string","format":"date-time"},"end_time":{"type":"string","format":"date-time"},"reason":{"type":"string","maxLength":500}},"required":["leave_type","start_time","end_time"]}',
   'R1', NULL, '["tools:write"]', 0, 1, 160),

  (900017, 'strata_create_expense_draft', 'Create expense draft', 'Create a DRAFT expense claim for the current user. Requires web confirmation before execution.',
   'POST', '/api/v1/finance/expenses',
   '{"type":"object","properties":{"expense_type":{"type":"string","maxLength":32},"total_amount":{"type":"string","maxLength":32},"currency":{"type":"string","enum":["CNY","USD","EUR","HKD"]},"budget_id":{"type":"integer","minimum":1},"items":{"type":"array","maxItems":20,"items":{"type":"object","properties":{"fee_type":{"type":"string","maxLength":32},"amount":{"type":"string","maxLength":32},"tax_rate":{"type":"string","maxLength":16},"tax_amount":{"type":"string","maxLength":32},"occur_date":{"type":"string","format":"date"},"remark":{"type":"string","maxLength":200}},"required":["fee_type","amount"]}}},"required":["expense_type","items"]}',
   'R1', NULL, '["tools:write"]', 0, 1, 170)
ON DUPLICATE KEY UPDATE
  `title`          = VALUES(`title`),
  `description`    = VALUES(`description`),
  `method`         = VALUES(`method`),
  `path`           = VALUES(`path`),
  `input_schema`   = VALUES(`input_schema`),
  `risk_level`     = VALUES(`risk_level`),
  `required_roles` = VALUES(`required_roles`),
  `scopes`         = VALUES(`scopes`),
  `idempotent`     = VALUES(`idempotent`),
  `sort_no`        = VALUES(`sort_no`);
