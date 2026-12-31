package repo

import (
	"context"
	"database/sql"
	"strings"

	"platform/app/iam/internal/iam/model"
	"platform/pkg/dbx"
)

const roleColumns = "id, tenant_id, code, name, role_scope, remark, create_time, update_time, deleted"

// ListRoles 查询租户下全部角色。 | ListRoles queries all roles under a tenant.
func (r *Repo) ListRoles(ctx context.Context, q dbx.Querier, tenantID int64) ([]model.Role, error) {
	rows, err := r.pick(q).QueryContext(ctx,
		"SELECT "+roleColumns+" FROM iam_role WHERE tenant_id = ? AND deleted = 0 ORDER BY id", tenantID)
	if err != nil {
		return nil, wrapErr(err)
	}
	defer rows.Close()

	roles := make([]model.Role, 0, 8)
	for rows.Next() {
		role, err := scanRole(rows)
		if err != nil {
			return nil, err
		}
		roles = append(roles, *role)
	}
	return roles, wrapErr(rows.Err())
}

// GetRole 按主键查询角色。 | GetRole queries a role by primary key.
func (r *Repo) GetRole(ctx context.Context, q dbx.Querier, tenantID, id int64) (*model.Role, error) {
	row := r.pick(q).QueryRowContext(ctx,
		"SELECT "+roleColumns+" FROM iam_role WHERE tenant_id = ? AND id = ? AND deleted = 0", tenantID, id)
	return scanRole(row)
}

// GetRoleByCode 按编码查询角色。 | GetRoleByCode queries a role by code.
func (r *Repo) GetRoleByCode(ctx context.Context, q dbx.Querier, tenantID int64, code string) (*model.Role, error) {
	row := r.pick(q).QueryRowContext(ctx,
		"SELECT "+roleColumns+" FROM iam_role WHERE tenant_id = ? AND code = ? AND deleted = 0", tenantID, code)
	return scanRole(row)
}

// CreateRole 创建角色。 | CreateRole Create role.
func (r *Repo) CreateRole(ctx context.Context, q dbx.Querier, role *model.Role) error {
	id, err := nextID()
	if err != nil {
		return err
	}
	role.ID = id
	if _, err := r.pick(q).ExecContext(ctx,
		`INSERT INTO iam_role (id, tenant_id, code, name, role_scope, remark) VALUES (?,?,?,?,?,?)`,
		role.ID, role.TenantID, role.Code, role.Name, role.RoleScope, argOrNilStr(role.Remark)); err != nil {
		return wrapErr(err)
	}
	return nil
}

// UpdateRole 更新角色名称与备注。 | UpdateRole updates role name and remarks.
func (r *Repo) UpdateRole(ctx context.Context, q dbx.Querier, role *model.Role) error {
	result, err := r.pick(q).ExecContext(ctx,
		"UPDATE iam_role SET name = ?, role_scope = ?, remark = ? WHERE tenant_id = ? AND id = ? AND deleted = 0",
		role.Name, role.RoleScope, argOrNilStr(role.Remark), role.TenantID, role.ID)
	if err != nil {
		return wrapErr(err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return wrapErr(err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// SoftDeleteRole 逻辑删除角色，并清理角色权限与用户分配关系。 | SoftDeleteRole logically deletes a role and clears the role's permissions and user assignment relationships.
func (r *Repo) SoftDeleteRole(ctx context.Context, q dbx.Querier, tenantID, id int64) error {
	querier := r.pick(q)
	if _, err := querier.ExecContext(ctx,
		"UPDATE iam_role SET deleted = 1 WHERE tenant_id = ? AND id = ? AND deleted = 0", tenantID, id); err != nil {
		return wrapErr(err)
	}
	if _, err := querier.ExecContext(ctx, "DELETE FROM iam_role_permission WHERE role_id = ?", id); err != nil {
		return wrapErr(err)
	}
	if _, err := querier.ExecContext(ctx, "DELETE FROM iam_user_role WHERE role_id = ?", id); err != nil {
		return wrapErr(err)
	}
	if _, err := querier.ExecContext(ctx, "DELETE FROM iam_data_scope WHERE role_id = ?", id); err != nil {
		return wrapErr(err)
	}
	return nil
}

// ListPermissionIDsByRole 查询角色已绑定的权限点 ID。 | ListPermissionIDsByRole queries the permission point IDs bound to a role.
func (r *Repo) ListPermissionIDsByRole(ctx context.Context, q dbx.Querier, roleID int64) ([]int64, error) {
	rows, err := r.pick(q).QueryContext(ctx,
		"SELECT permission_id FROM iam_role_permission WHERE role_id = ? ORDER BY permission_id", roleID)
	if err != nil {
		return nil, wrapErr(err)
	}
	defer rows.Close()

	ids := make([]int64, 0, 8)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, wrapErr(err)
		}
		ids = append(ids, id)
	}
	return ids, wrapErr(rows.Err())
}

// ReplaceRolePermissions 覆盖式绑定角色权限。 | ReplaceRolePermissions overrides and binds role permissions.
func (r *Repo) ReplaceRolePermissions(ctx context.Context, q dbx.Querier, roleID int64, permissionIDs []int64) error {
	querier := r.pick(q)
	if _, err := querier.ExecContext(ctx, "DELETE FROM iam_role_permission WHERE role_id = ?", roleID); err != nil {
		return wrapErr(err)
	}
	if len(permissionIDs) == 0 {
		return nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("(?,?),", len(permissionIDs)), ",")
	args := make([]any, 0, len(permissionIDs)*2)
	for _, pid := range permissionIDs {
		args = append(args, roleID, pid)
	}
	if _, err := querier.ExecContext(ctx,
		"INSERT INTO iam_role_permission (role_id, permission_id) VALUES "+placeholders+
			" ON DUPLICATE KEY UPDATE role_id = VALUES(role_id)", args...); err != nil {
		return wrapErr(err)
	}
	return nil
}

// GetRoleIDsByCodes 把角色编码翻译为角色 ID，忽略不存在的编码。 | GetRoleIDsByCodes translates role codes to role IDs, ignoring non-existent codes.
func (r *Repo) GetRoleIDsByCodes(ctx context.Context, q dbx.Querier, tenantID int64, codes []string) ([]int64, error) {
	if len(codes) == 0 {
		return nil, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(codes)), ",")
	args := make([]any, 0, len(codes)+1)
	args = append(args, tenantID)
	for _, code := range codes {
		args = append(args, code)
	}
	rows, err := r.pick(q).QueryContext(ctx,
		"SELECT id FROM iam_role WHERE tenant_id = ? AND deleted = 0 AND code IN ("+placeholders+")", args...)
	if err != nil {
		return nil, wrapErr(err)
	}
	defer rows.Close()

	ids := make([]int64, 0, len(codes))
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, wrapErr(err)
		}
		ids = append(ids, id)
	}
	return ids, wrapErr(rows.Err())
}

func scanRole(row rowScanner) (*model.Role, error) {
	role := &model.Role{}
	var remark sql.NullString
	if err := row.Scan(&role.ID, &role.TenantID, &role.Code, &role.Name, &role.RoleScope,
		&remark, &role.CreateTime, &role.UpdateTime, &role.Deleted); err != nil {
		return nil, wrapErr(err)
	}
	role.Remark = nullStr(remark)
	return role, nil
}
