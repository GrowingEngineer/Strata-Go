package repo

import (
	"context"
	"database/sql"

	"platform/app/iam/internal/iam/model"
	"platform/pkg/dbx"
)

const permissionColumns = "id, tenant_id, parent_id, perm_type, code, name, path, http_method, sort_no, create_time"

// ListPermissions 查询租户下全部权限点。 | ListPermissions queries all permission points under the tenant.
func (r *Repo) ListPermissions(ctx context.Context, q dbx.Querier, tenantID int64) ([]model.Permission, error) {
	rows, err := r.pick(q).QueryContext(ctx,
		"SELECT "+permissionColumns+" FROM iam_permission WHERE tenant_id = ? ORDER BY sort_no, id", tenantID)
	if err != nil {
		return nil, wrapErr(err)
	}
	defer rows.Close()

	items := make([]model.Permission, 0, 16)
	for rows.Next() {
		var p model.Permission
		var path, method sql.NullString
		if err := rows.Scan(&p.ID, &p.TenantID, &p.ParentID, &p.PermType, &p.Code, &p.Name,
			&path, &method, &p.SortNo, &p.CreateTime); err != nil {
			return nil, wrapErr(err)
		}
		p.Path = strVal(path)
		p.HTTPMethod = strVal(method)
		items = append(items, p)
	}
	return items, wrapErr(rows.Err())
}

// ListPermissionCodesByUser 查询用户通过角色获得的权限码集合。 | ListPermissionCodesByUser queries permission codes obtained by a user through roles.
func (r *Repo) ListPermissionCodesByUser(ctx context.Context, q dbx.Querier, tenantID, userID int64) ([]string, error) {
	rows, err := r.pick(q).QueryContext(ctx,
		`SELECT DISTINCT p.code FROM iam_user_role ur
		 JOIN iam_role_permission rp ON rp.role_id = ur.role_id
		 JOIN iam_permission p ON p.id = rp.permission_id
		 WHERE ur.tenant_id = ? AND ur.user_id = ? ORDER BY p.code`,
		tenantID, userID)
	if err != nil {
		return nil, wrapErr(err)
	}
	defer rows.Close()

	codes := make([]string, 0, 16)
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, wrapErr(err)
		}
		codes = append(codes, code)
	}
	return codes, wrapErr(rows.Err())
}
