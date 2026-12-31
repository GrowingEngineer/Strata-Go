package repo

import (
	"context"
	"encoding/json"
	"strings"

	"platform/app/iam/internal/iam/model"
	"platform/pkg/dbx"
)

// GetDataScopeByRole 查询单个角色的数据权限配置。 | GetDataScopeByRole queries the data permission configuration of a single role.
func (r *Repo) GetDataScopeByRole(ctx context.Context, q dbx.Querier, roleID int64) (*model.DataScope, error) {
	row := r.pick(q).QueryRowContext(ctx,
		"SELECT id, tenant_id, role_id, scope_type, org_ids, create_time FROM iam_data_scope WHERE role_id = ?",
		roleID)
	scope := &model.DataScope{}
	var orgIDs []byte
	if err := row.Scan(&scope.ID, &scope.TenantID, &scope.RoleID, &scope.ScopeType, &orgIDs, &scope.CreateTime); err != nil {
		return nil, wrapErr(err)
	}
	scope.OrgIDs = decodeOrgIDs(orgIDs)
	return scope, nil
}

// ListDataScopesByRoles 批量查询多个角色的数据权限配置。 | ListDataScopesByRoles batch queries data permission configurations for multiple roles.
func (r *Repo) ListDataScopesByRoles(ctx context.Context, q dbx.Querier, roleIDs []int64) ([]model.DataScope, error) {
	if len(roleIDs) == 0 {
		return nil, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(roleIDs)), ",")
	args := make([]any, 0, len(roleIDs))
	for _, id := range roleIDs {
		args = append(args, id)
	}
	rows, err := r.pick(q).QueryContext(ctx,
		"SELECT id, tenant_id, role_id, scope_type, org_ids, create_time FROM iam_data_scope WHERE role_id IN ("+
			placeholders+")", args...)
	if err != nil {
		return nil, wrapErr(err)
	}
	defer rows.Close()

	items := make([]model.DataScope, 0, len(roleIDs))
	for rows.Next() {
		var scope model.DataScope
		var orgIDs []byte
		if err := rows.Scan(&scope.ID, &scope.TenantID, &scope.RoleID, &scope.ScopeType, &orgIDs, &scope.CreateTime); err != nil {
			return nil, wrapErr(err)
		}
		scope.OrgIDs = decodeOrgIDs(orgIDs)
		items = append(items, scope)
	}
	return items, wrapErr(rows.Err())
}

// ListDataScopesByUser 查询用户通过角色获得的数据权限配置。 | ListDataScopesByUser queries the data permission configurations that a user obtains through roles.
func (r *Repo) ListDataScopesByUser(ctx context.Context, q dbx.Querier, tenantID, userID int64) ([]model.DataScope, error) {
	rows, err := r.pick(q).QueryContext(ctx,
		`SELECT ds.id, ds.tenant_id, ds.role_id, ds.scope_type, ds.org_ids, ds.create_time
		 FROM iam_user_role ur
		 JOIN iam_data_scope ds ON ds.role_id = ur.role_id
		 WHERE ur.tenant_id = ? AND ur.user_id = ? ORDER BY ds.id`,
		tenantID, userID)
	if err != nil {
		return nil, wrapErr(err)
	}
	defer rows.Close()

	items := make([]model.DataScope, 0, 4)
	for rows.Next() {
		var scope model.DataScope
		var orgIDs []byte
		if err := rows.Scan(&scope.ID, &scope.TenantID, &scope.RoleID, &scope.ScopeType, &orgIDs, &scope.CreateTime); err != nil {
			return nil, wrapErr(err)
		}
		scope.OrgIDs = decodeOrgIDs(orgIDs)
		items = append(items, scope)
	}
	return items, wrapErr(rows.Err())
}

// UpsertDataScope 写入或更新角色数据权限。 | UpsertDataScope writes or updates role data permissions.
func (r *Repo) UpsertDataScope(ctx context.Context, q dbx.Querier, tenantID, roleID int64, scopeType string, orgIDs []int64) error {
	payload, err := json.Marshal(orgIDs)
	if err != nil {
		return err
	}
	id, err := nextID()
	if err != nil {
		return err
	}
	if _, err := r.pick(q).ExecContext(ctx,
		`INSERT INTO iam_data_scope (id, tenant_id, role_id, scope_type, org_ids) VALUES (?,?,?,?,?)
		 ON DUPLICATE KEY UPDATE scope_type = VALUES(scope_type), org_ids = VALUES(org_ids)`,
		id, tenantID, roleID, scopeType, string(payload)); err != nil {
		return wrapErr(err)
	}
	return nil
}

func decodeOrgIDs(raw []byte) []int64 {
	if len(raw) == 0 {
		return nil
	}
	ids := make([]int64, 0, 4)
	if err := json.Unmarshal(raw, &ids); err != nil {
		return nil
	}
	return ids
}
