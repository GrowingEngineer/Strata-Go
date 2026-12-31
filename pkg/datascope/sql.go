package datascope

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"platform/pkg/dbx"
)

// SQLSource 是 Source 的默认实现：以只读 SQL 访问 platform_iam 库。 | SQLSource is the default implementation of Source: it provides read-only SQL access to the platform_iam database.
//
// 业务服务不落库 IAM 权限配置，因此这里通过跨库只读查询获取： | Business services do not log into the database for IAM permission configuration, so here it is obtained through cross-database read-only queries:
//  1. 角色数据权限：platform_iam.iam_user_role JOIN platform_iam.iam_data_scope； | 1. Role data permission: platform_iam.iam_user_role JOIN platform_iam.iam_data_scope;
//  2. 组织闭包：platform_iam.iam_org_closure 的 descendant_id。 | 2. Organizational Closure: descendant_id of platform_iam.iam_org_closure.
type SQLSource struct {
	q dbx.Querier
}

// NewSQLSource 创建基于 dbx.Querier 的只读数据源。 | NewSQLSource creates a read-only data source based on dbx.Querier.
func NewSQLSource(q dbx.Querier) *SQLSource {
	return &SQLSource{q: q}
}

// NewSQLSourceFromConn 用裸 *sql.DB 构造，便于服务内直接复用连接池。 | NewSQLSourceFromConn is constructed using a raw *sql.DB, which makes it convenient to directly reuse the connection pool within the service.
func NewSQLSourceFromConn(db *sql.DB) *SQLSource {
	return &SQLSource{q: db}
}

// ListDataScopesByUser 查询用户在各角色上配置的数据权限。 | ListDataScopesByUser queries the data permissions configured for the user across roles.
func (s *SQLSource) ListDataScopesByUser(
	ctx context.Context, q dbx.Querier, tenantID, userID int64,
) ([]Scope, error) {
	if tenantID <= 0 || userID <= 0 {
		return nil, nil
	}
	conn := pick(q, s.q)
	if conn == nil {
		return nil, fmt.Errorf("datascope: 未配置数据源")
	}
	const query = `SELECT ds.id, ds.tenant_id, ds.role_id, ds.scope_type, ds.org_ids
FROM platform_iam.iam_user_role ur
JOIN platform_iam.iam_data_scope ds ON ds.role_id = ur.role_id
WHERE ur.tenant_id = ? AND ur.user_id = ?
ORDER BY ds.id`
	rows, err := conn.QueryContext(ctx, query, tenantID, userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []Scope
	for rows.Next() {
		var (
			item   Scope
			orgIDs sql.NullString
		)
		if err := rows.Scan(&item.ID, &item.TenantID, &item.RoleID, &item.ScopeType, &orgIDs); err != nil {
			return nil, err
		}
		if orgIDs.Valid && orgIDs.String != "" {
			ids, err := DecodeInt64JSON(orgIDs.String)
			if err != nil {
				return nil, err
			}
			item.OrgIDs = ids
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// ListSubtreeIDs 返回以 rootID 为根（含自身）的组织子树 ID 集合。 | ListSubtreeIDs returns the set of organization subtree IDs rooted at rootID (including itself).
func (s *SQLSource) ListSubtreeIDs(ctx context.Context, q dbx.Querier, rootID int64) ([]int64, error) {
	if rootID <= 0 {
		return nil, nil
	}
	conn := pick(q, s.q)
	if conn == nil {
		return nil, fmt.Errorf("datascope: 未配置数据源")
	}
	const query = `SELECT descendant_id FROM platform_iam.iam_org_closure
WHERE ancestor_id = ?
ORDER BY depth ASC, descendant_id ASC`
	rows, err := conn.QueryContext(ctx, query, rootID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// DecodeInt64JSON 解析 JSON 数组形式的组织 ID 集合。 | DecodeInt64JSON parses a collection of organization IDs in JSON array format.
func DecodeInt64JSON(raw string) ([]int64, error) {
	var ids []int64
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		return nil, err
	}
	return ids, nil
}

// pick 优先使用调用方显式传入的连接（如事务），否则回退到内建连接。 | pick prefers to use the connection explicitly passed in by the caller (such as a transaction), otherwise it falls back to the built-in connection.
func pick(q dbx.Querier, fallback dbx.Querier) dbx.Querier {
	if q != nil {
		return q
	}
	return fallback
}
