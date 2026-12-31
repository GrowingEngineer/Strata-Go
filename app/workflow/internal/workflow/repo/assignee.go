package repo

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"platform/app/workflow/internal/workflow/model"
	"platform/pkg/dbx"
)

// 说明：以下查询以只读方式跨库访问 platform_iam，用于解析审批人指派与数据权限范围。 | Description: The following query accesses platform_iam across databases in read-only mode, used to resolve approver assignments and data permission scopes.

// ListUserIDsByOrg 查询某组织下的用户（含兼任该组织的用户）。 | ListUserIDsByOrg Query users in an organization (including users with concurrent roles in that organization).
func (r *Repo) ListUserIDsByOrg(ctx context.Context, q dbx.Querier, tenantID, orgID int64) ([]int64, error) {
	rows, err := r.pick(q).QueryContext(ctx,
		`SELECT DISTINCT user_id FROM platform_iam.iam_user_org
		 WHERE tenant_id = ? AND org_id = ? ORDER BY user_id`, tenantID, orgID)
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

// ListUserIDsByRole 查询拥有某角色的用户。role 支持角色主键或角色编码两种写法。 | ListUserIDsByRole queries users who have a certain role. The role supports two notations: role primary key or role code.
func (r *Repo) ListUserIDsByRole(ctx context.Context, q dbx.Querier, tenantID int64, role string) ([]int64, error) {
	role = strings.TrimSpace(role)
	if role == "" {
		return nil, nil
	}
	const base = `SELECT DISTINCT ur.user_id
		FROM platform_iam.iam_user_role ur
		JOIN platform_iam.iam_role ro ON ro.id = ur.role_id AND ro.deleted = 0
		WHERE ur.tenant_id = ? AND %s
		ORDER BY ur.user_id`

	query := ""
	args := make([]any, 0, 2)
	if roleID, err := strconv.ParseInt(role, 10, 64); err == nil && roleID > 0 {
		query = strings.Replace(base, "%s", "ur.role_id = ?", 1)
		args = append(args, tenantID, roleID)
	} else {
		query = strings.Replace(base, "%s", "ro.code = ?", 1)
		args = append(args, tenantID, role)
	}

	rows, err := r.pick(q).QueryContext(ctx, query, args...)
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

// ListDataScopesByUser 查询用户通过角色获得的数据权限配置。 | ListDataScopesByUser queries the data permission configurations that a user obtains through roles.
func (r *Repo) ListDataScopesByUser(ctx context.Context, q dbx.Querier, tenantID, userID int64) ([]model.DataScope, error) {
	rows, err := r.pick(q).QueryContext(ctx,
		`SELECT ds.id, ds.tenant_id, ds.role_id, ds.scope_type, ds.org_ids
		 FROM platform_iam.iam_user_role ur
		 JOIN platform_iam.iam_data_scope ds ON ds.role_id = ur.role_id
		 WHERE ur.tenant_id = ? AND ur.user_id = ? ORDER BY ds.id`, tenantID, userID)
	if err != nil {
		return nil, wrapErr(err)
	}
	defer rows.Close()

	items := make([]model.DataScope, 0, 4)
	for rows.Next() {
		var scope model.DataScope
		var orgIDs []byte
		if err := rows.Scan(&scope.ID, &scope.TenantID, &scope.RoleID, &scope.ScopeType, &orgIDs); err != nil {
			return nil, wrapErr(err)
		}
		scope.OrgIDs = decodeInt64JSON(orgIDs)
		items = append(items, scope)
	}
	return items, wrapErr(rows.Err())
}

// ListSubtreeIDs 查询组织子树（含自身），用于把部门范围展开为组织 ID 集合。 | ListSubtreeIDs Query the organization's subtree (including itself), used to expand department scope into a set of organization IDs.
func (r *Repo) ListSubtreeIDs(ctx context.Context, q dbx.Querier, rootID int64) ([]int64, error) {
	rows, err := r.pick(q).QueryContext(ctx,
		`SELECT descendant_id FROM platform_iam.iam_org_closure
		 WHERE ancestor_id = ? ORDER BY depth ASC, descendant_id ASC`, rootID)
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

// decodeInt64JSON 解析 JSON 数组形式的组织 ID 集合。 | decodeInt64JSON parses a collection of organization IDs in JSON array form.
func decodeInt64JSON(raw []byte) []int64 {
	if len(raw) == 0 {
		return nil
	}
	ids := make([]int64, 0, 4)
	if err := json.Unmarshal(raw, &ids); err != nil {
		return nil
	}
	return ids
}
