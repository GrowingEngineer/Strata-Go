-- ------------------------------------------------------------
-- 开发环境种子数据（platform_iam） | Development environment seed data (platform_iam)
-- 幂等：全部使用 INSERT ... ON DUPLICATE KEY UPDATE | Idempotent: All use INSERT ... ON DUPLICATE KEY UPDATE
-- 账号：admin / Admin@2026（bcrypt cost=10） | Account: admin / Admin@2026 (bcrypt cost=10)
-- ------------------------------------------------------------
USE platform_iam;

-- 1) 租户 | 1) Tenant
INSERT INTO iam_tenant (id, code, name, status, create_time, update_time)
VALUES (1, 'platform', '一体化平台', 1, NOW(3), NOW(3))
ON DUPLICATE KEY UPDATE name = VALUES(name), status = VALUES(status), update_time = NOW(3);

-- 2) 组织（根组织 path 为 '/'，子组织 path 为父级 path + 父级 ID，level 自 1 起） | 2) Organization (root organization path is '/', sub-organization path is parent path + parent ID, level starts from 1)
INSERT INTO iam_org (id, tenant_id, parent_id, code, name, org_type, path, level, leader_user_id,
                     cost_center, sort_no, status, created_by, create_time, update_time, deleted)
VALUES (1, 1, 0, 'HQ', '集团总部', 'COMPANY', '/', 1, NULL, 'CC-HQ', 1, 1, NULL, NOW(3), NOW(3), 0)
ON DUPLICATE KEY UPDATE name = VALUES(name), path = VALUES(path), level = VALUES(level),
                        status = VALUES(status), deleted = 0, update_time = NOW(3);

INSERT INTO iam_org (id, tenant_id, parent_id, code, name, org_type, path, level, leader_user_id,
                     cost_center, sort_no, status, created_by, create_time, update_time, deleted)
VALUES (2, 1, 1, 'RD', '研发中心', 'DEPT', '/1', 2, NULL, 'CC-RD', 1, 1, 1, NOW(3), NOW(3), 0)
ON DUPLICATE KEY UPDATE name = VALUES(name), path = VALUES(path), level = VALUES(level),
                        status = VALUES(status), deleted = 0, update_time = NOW(3);

INSERT INTO iam_org (id, tenant_id, parent_id, code, name, org_type, path, level, leader_user_id,
                     cost_center, sort_no, status, created_by, create_time, update_time, deleted)
VALUES (3, 1, 1, 'FIN', '财务部', 'DEPT', '/1', 2, NULL, 'CC-FIN', 2, 1, 1, NOW(3), NOW(3), 0)
ON DUPLICATE KEY UPDATE name = VALUES(name), path = VALUES(path), level = VALUES(level),
                        status = VALUES(status), deleted = 0, update_time = NOW(3);

-- 3) 组织闭包（含自身 depth=0） | 3) Organizational closure (including itself, depth=0)
INSERT INTO iam_org_closure (ancestor_id, descendant_id, depth) VALUES
    (1, 1, 0), (2, 2, 0), (3, 3, 0),
    (1, 2, 1), (1, 3, 1)
ON DUPLICATE KEY UPDATE depth = VALUES(depth);

-- 4) 权限点（perm_type：MENU / BUTTON / API） | 4) Permission points (perm_type: MENU / BUTTON / API)
INSERT INTO iam_permission (id, tenant_id, parent_id, perm_type, code, name, path, http_method, sort_no, create_time) VALUES
    (1001, 1, 0, 'MENU',   'iam:user:list',              '用户列表',   '/api/v1/iam/users',            'GET',    10, NOW(3)),
    (1002, 1, 1001, 'API', 'iam:user:create',            '创建用户',   '/api/v1/iam/users',            'POST',   11, NOW(3)),
    (1003, 1, 1001, 'API', 'iam:user:update',            '修改用户',   '/api/v1/iam/users/{id}',       'PUT',    12, NOW(3)),
    (1004, 1, 1001, 'API', 'iam:user:status',            '启停用户',   '/api/v1/iam/users/{id}/status','POST',   13, NOW(3)),
    (1005, 1, 1001, 'API', 'iam:user:role:assign',       '分配用户角色','/api/v1/iam/users/{id}/roles','PUT',    14, NOW(3)),
    (1006, 1, 0, 'MENU',   'iam:org:list',               '组织列表',   '/api/v1/iam/orgs/tree',        'GET',    20, NOW(3)),
    (1007, 1, 1006, 'API', 'iam:org:create',             '创建组织',   '/api/v1/iam/orgs',             'POST',   21, NOW(3)),
    (1008, 1, 1006, 'API', 'iam:org:update',             '修改组织',   '/api/v1/iam/orgs/{id}',        'PUT',    22, NOW(3)),
    (1009, 1, 1006, 'API', 'iam:org:delete',             '删除组织',   '/api/v1/iam/orgs/{id}',        'DELETE', 23, NOW(3)),
    (1010, 1, 1006, 'API', 'iam:org:move',               '移动组织',   '/api/v1/iam/orgs/{id}/move',   'POST',   24, NOW(3)),
    (1011, 1, 0, 'MENU',   'iam:role:list',              '角色列表',   '/api/v1/iam/roles',            'GET',    30, NOW(3)),
    (1012, 1, 1011, 'API', 'iam:role:create',            '创建角色',   '/api/v1/iam/roles',            'POST',   31, NOW(3)),
    (1013, 1, 1011, 'API', 'iam:role:update',            '修改角色',   '/api/v1/iam/roles/{id}',       'PUT',    32, NOW(3)),
    (1014, 1, 1011, 'API', 'iam:role:delete',            '删除角色',   '/api/v1/iam/roles/{id}',       'DELETE', 33, NOW(3)),
    (1015, 1, 1011, 'API', 'iam:role:permission:bind',   '绑定角色权限','/api/v1/iam/roles/{id}/permissions','PUT', 34, NOW(3)),
    (1016, 1, 1011, 'API', 'iam:role:datascope:set',     '配置数据权限','/api/v1/iam/roles/{id}/data-scope','PUT', 35, NOW(3)),
    (1017, 1, 0, 'MENU',   'iam:permission:list',        '权限点列表', '/api/v1/iam/permissions',      'GET',    40, NOW(3)),
    (1018, 1, 0, 'API',    'iam:me:read',                '查看当前用户','/api/v1/iam/me',              'GET',    41, NOW(3)),
    (1101, 1, 0, 'MENU',   'workflow:process:list',      '流程列表',   '/api/v1/workflow/processes',   'GET',    50, NOW(3)),
    (1102, 1, 0, 'MENU',   'oa:doc:list',                '公文列表',   '/api/v1/oa/docs',              'GET',    60, NOW(3)),
    (1103, 1, 0, 'MENU',   'finance:voucher:list',       '凭证列表',   '/api/v1/finance/vouchers',     'GET',    70, NOW(3)),
    (1104, 1, 0, 'MENU',   'operation:contract:list',    '合同列表',   '/api/v1/operation/contracts',  'GET',    80, NOW(3)),
    (1105, 1, 0, 'MENU',   'bi:report:view',             '报表查看',   '/api/v1/bi/reports',           'GET',    90, NOW(3)),
    (1106, 1, 0, 'MENU',   'etl:job:list',               '任务列表',   '/api/v1/etl/jobs',             'GET',   100, NOW(3)),
    (1107, 1, 0, 'MENU',   'notify:message:list',        '消息列表',   '/api/v1/notify/messages',      'GET',   110, NOW(3)),
    (1108, 1, 0, 'MENU',   'file:object:list',           '文件列表',   '/api/v1/file/objects',         'GET',   120, NOW(3)),
    (1109, 1, 0, 'MENU',   'basedata:dict:list',         '字典列表',   '/api/v1/basedata/dicts',       'GET',   130, NOW(3))
ON DUPLICATE KEY UPDATE name = VALUES(name), parent_id = VALUES(parent_id), perm_type = VALUES(perm_type),
                        path = VALUES(path), http_method = VALUES(http_method), sort_no = VALUES(sort_no);

-- 5) 角色（超级管理员） | 5) Role (Super Administrator)
INSERT INTO iam_role (id, tenant_id, code, name, role_scope, remark, create_time, update_time, deleted)
VALUES (1, 1, 'super_admin', '超级管理员', 'tenant', '内置超管角色，拥有全部权限码', NOW(3), NOW(3), 0)
ON DUPLICATE KEY UPDATE name = VALUES(name), role_scope = VALUES(role_scope),
                        remark = VALUES(remark), deleted = 0, update_time = NOW(3);

-- 6) 角色-权限（超管绑定全部权限码） | 6) Role-permission (super admin binds all permission codes)
INSERT INTO iam_role_permission (role_id, permission_id)
SELECT 1, p.id FROM iam_permission p WHERE p.tenant_id = 1
ON DUPLICATE KEY UPDATE permission_id = VALUES(permission_id);

-- 7) 用户（admin / Admin@2026） | 7) User (admin / Admin@2026)
INSERT INTO iam_user (id, tenant_id, username, password_hash, real_name, employee_no, phone, email,
                      primary_org_id, token_version, status, last_login_time, create_time, update_time, deleted)
VALUES (1, 1, 'admin', '$2a$10$TIhIdT.zT6TL/LTXVvRWGeFnBxp/YuNzeOGURDfhbmGwHodhB0TIm', '超级管理员', 'E0001',
        NULL, 'admin@example.com', 1, 1, 1, NULL, NOW(3), NOW(3), 0)
ON DUPLICATE KEY UPDATE real_name = VALUES(real_name), password_hash = VALUES(password_hash),
                        primary_org_id = VALUES(primary_org_id), status = VALUES(status),
                        deleted = 0, update_time = NOW(3);

-- 8) 用户-组织 | 8) User-organization
INSERT INTO iam_user_org (id, tenant_id, user_id, org_id, is_primary, position_name, create_time)
VALUES (1, 1, 1, 1, 1, '平台管理员', NOW(3))
ON DUPLICATE KEY UPDATE is_primary = VALUES(is_primary), position_name = VALUES(position_name);

-- 9) 用户-角色（org_id=0 表示租户级） | 9) User-Role (org_id=0 indicates tenant level)
INSERT INTO iam_user_role (id, tenant_id, user_id, role_id, org_id, create_time)
VALUES (1, 1, 1, 1, 0, NOW(3))
ON DUPLICATE KEY UPDATE tenant_id = VALUES(tenant_id);

-- 10) 数据权限（超管：全部数据） | 10) Data permission (super admin: all data)
INSERT INTO iam_data_scope (id, tenant_id, role_id, scope_type, org_ids, create_time)
VALUES (1, 1, 1, 'ALL', NULL, NOW(3))
ON DUPLICATE KEY UPDATE scope_type = VALUES(scope_type), org_ids = VALUES(org_ids);
