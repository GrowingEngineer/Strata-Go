package repo

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"strata/app/iam/internal/iam/model"
	"strata/pkg/dbx"
)

const userColumns = `id, tenant_id, username, password_hash, real_name, employee_no, phone, email,
	primary_org_id, token_version, status, last_login_time, create_time, update_time, deleted`

// UserFilter 是用户分页查询条件。OrgIDs 非空时按组织子树过滤。 | UserFilter is a user pagination query condition. When OrgIDs is not empty, it filters by the organization subtree.
type UserFilter struct {
	TenantID int64
	OrgIDs   []int64
	Keyword  string
	Status   *int8
	Offset   int
	Limit    int
}

// GetUserByUsername 按租户与用户名查询用户。 | GetUserByUsername queries a user by tenant and username.
func (r *Repo) GetUserByUsername(ctx context.Context, q dbx.Querier, tenantID int64, username string) (*model.User, error) {
	row := r.pick(q).QueryRowContext(ctx,
		"SELECT "+userColumns+" FROM iam_user WHERE tenant_id = ? AND username = ? AND deleted = 0",
		tenantID, username)
	return scanUser(row)
}

// GetUserByID 按主键查询用户。 | GetUserByID queries a user by primary key.
func (r *Repo) GetUserByID(ctx context.Context, q dbx.Querier, tenantID, id int64) (*model.User, error) {
	row := r.pick(q).QueryRowContext(ctx,
		"SELECT "+userColumns+" FROM iam_user WHERE tenant_id = ? AND id = ? AND deleted = 0",
		tenantID, id)
	return scanUser(row)
}

// GetUserByIDGlobal 按主键全局查询用户（不限定租户，供内部 claims 接口使用；主键为全局唯一雪花 ID）。 | GetUserByIDGlobal queries a user globally by primary key (not limited to tenant, used by the internal claims endpoint; the primary key is a globally unique Snowflake ID).
func (r *Repo) GetUserByIDGlobal(ctx context.Context, q dbx.Querier, id int64) (*model.User, error) {
	row := r.pick(q).QueryRowContext(ctx,
		"SELECT "+userColumns+" FROM iam_user WHERE id = ? AND deleted = 0", id)
	return scanUser(row)
}

// ListUsers 分页查询用户，支持组织子树与关键字过滤。 | ListUsers paginates users, supporting organization subtree and keyword filtering.
func (r *Repo) ListUsers(ctx context.Context, q dbx.Querier, filter UserFilter) ([]model.User, int64, error) {
	where := []string{"u.tenant_id = ?", "u.deleted = 0"}
	args := []any{filter.TenantID}
	if len(filter.OrgIDs) > 0 {
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(filter.OrgIDs)), ",")
		where = append(where, fmt.Sprintf(
			"(u.primary_org_id IN (%s) OR EXISTS (SELECT 1 FROM iam_user_org uo WHERE uo.user_id = u.id AND uo.org_id IN (%s)))",
			placeholders, placeholders))
		for _, id := range filter.OrgIDs {
			args = append(args, id)
		}
		for _, id := range filter.OrgIDs {
			args = append(args, id)
		}
	}
	if keyword := strings.TrimSpace(filter.Keyword); keyword != "" {
		where = append(where, "(u.username LIKE ? OR u.real_name LIKE ?)")
		like := "%" + keyword + "%"
		args = append(args, like, like)
	}
	if filter.Status != nil {
		where = append(where, "u.status = ?")
		args = append(args, *filter.Status)
	}
	condition := strings.Join(where, " AND ")

	var total int64
	if err := r.pick(q).QueryRowContext(ctx,
		"SELECT COUNT(*) FROM iam_user u WHERE "+condition, args...).Scan(&total); err != nil {
		return nil, 0, wrapErr(err)
	}

	pageArgs := append(append([]any{}, args...), filter.Limit, filter.Offset)
	rows, err := r.pick(q).QueryContext(ctx,
		"SELECT "+userColumnsPrefix("u.")+" FROM iam_user u WHERE "+condition+" ORDER BY u.id DESC LIMIT ? OFFSET ?",
		pageArgs...)
	if err != nil {
		return nil, 0, wrapErr(err)
	}
	defer rows.Close()

	users := make([]model.User, 0, filter.Limit)
	for rows.Next() {
		user, err := scanUser(rows)
		if err != nil {
			return nil, 0, err
		}
		users = append(users, *user)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, wrapErr(err)
	}
	return users, total, nil
}

// CreateUser 创建用户并写入主组织隶属关系。 | CreateUser creates a user and writes the primary organization affiliation.
func (r *Repo) CreateUser(ctx context.Context, q dbx.Querier, user *model.User) error {
	id, err := nextID()
	if err != nil {
		return err
	}
	user.ID = id
	if user.TokenVersion == 0 {
		user.TokenVersion = 1
	}
	if _, err := r.pick(q).ExecContext(ctx,
		`INSERT INTO iam_user (id, tenant_id, username, password_hash, real_name, employee_no, phone, email,
			primary_org_id, token_version, status)
		 VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		user.ID, user.TenantID, user.Username, user.PasswordHash, user.RealName,
		argOrNilStr(user.EmployeeNo), argOrNilStr(user.Phone), argOrNilStr(user.Email),
		argOrZero(user.PrimaryOrgID), user.TokenVersion, user.Status); err != nil {
		return wrapErr(err)
	}
	if user.PrimaryOrgID != nil {
		if err := r.AttachUserOrg(ctx, q, user.TenantID, user.ID, *user.PrimaryOrgID, 1); err != nil {
			return err
		}
	}
	return nil
}

// AttachUserOrg 写入用户组织隶属关系（幂等）。 | AttachUserOrg writes the user's organizational affiliation (idempotent).
func (r *Repo) AttachUserOrg(ctx context.Context, q dbx.Querier, tenantID, userID, orgID int64, isPrimary int8) error {
	id, err := nextID()
	if err != nil {
		return err
	}
	if _, err := r.pick(q).ExecContext(ctx,
		`INSERT INTO iam_user_org (id, tenant_id, user_id, org_id, is_primary)
		 VALUES (?,?,?,?,?) ON DUPLICATE KEY UPDATE is_primary = VALUES(is_primary)`,
		id, tenantID, userID, orgID, isPrimary); err != nil {
		return wrapErr(err)
	}
	return nil
}

// UpdateUserStatus 启用或停用用户；停用时同时递增令牌版本，使已签发令牌立即失效。 | UpdateUserStatus enables or disables a user; when disabling, it also increments the token version to immediately invalidate issued tokens.
func (r *Repo) UpdateUserStatus(ctx context.Context, q dbx.Querier, tenantID, userID int64, status int8) error {
	result, err := r.pick(q).ExecContext(ctx,
		`UPDATE iam_user SET status = ?,
			token_version = IF(? = 0, token_version + 1, token_version)
		 WHERE tenant_id = ? AND id = ? AND deleted = 0`,
		status, status, tenantID, userID)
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

// IncrementTokenVersion 递增令牌版本并返回新版本号，用于登出与踢下线。 | IncrementTokenVersion increments the token version and returns the new version number, used for logout and kicking offline.
func (r *Repo) IncrementTokenVersion(ctx context.Context, q dbx.Querier, tenantID, userID int64) (int, error) {
	if _, err := r.pick(q).ExecContext(ctx,
		"UPDATE iam_user SET token_version = token_version + 1 WHERE tenant_id = ? AND id = ? AND deleted = 0",
		tenantID, userID); err != nil {
		return 0, wrapErr(err)
	}
	var version int
	if err := r.pick(q).QueryRowContext(ctx,
		"SELECT token_version FROM iam_user WHERE tenant_id = ? AND id = ?", tenantID, userID).Scan(&version); err != nil {
		return 0, wrapErr(err)
	}
	return version, nil
}

// TouchLastLogin 更新最后登录时间。 | TouchLastLogin updates the last login time.
func (r *Repo) TouchLastLogin(ctx context.Context, q dbx.Querier, tenantID, userID int64, at time.Time) error {
	if _, err := r.pick(q).ExecContext(ctx,
		"UPDATE iam_user SET last_login_time = ? WHERE tenant_id = ? AND id = ?", at, tenantID, userID); err != nil {
		return wrapErr(err)
	}
	return nil
}

// ListUserOrgs 查询用户所属组织。 | ListUserOrgs queries the organizations a user belongs to.
func (r *Repo) ListUserOrgs(ctx context.Context, q dbx.Querier, tenantID, userID int64) ([]model.UserOrg, error) {
	rows, err := r.pick(q).QueryContext(ctx,
		`SELECT id, tenant_id, user_id, org_id, is_primary, position_name, create_time
		 FROM iam_user_org WHERE tenant_id = ? AND user_id = ? ORDER BY is_primary DESC, id`,
		tenantID, userID)
	if err != nil {
		return nil, wrapErr(err)
	}
	defer rows.Close()

	items := make([]model.UserOrg, 0, 4)
	for rows.Next() {
		var uo model.UserOrg
		var position sql.NullString
		if err := rows.Scan(&uo.ID, &uo.TenantID, &uo.UserID, &uo.OrgID, &uo.IsPrimary, &position, &uo.CreateTime); err != nil {
			return nil, wrapErr(err)
		}
		uo.PositionName = nullStr(position)
		items = append(items, uo)
	}
	return items, wrapErr(rows.Err())
}

// ListUserRoles 查询用户的角色分配。 | ListUserRoles queries the user's role assignments.
func (r *Repo) ListUserRoles(ctx context.Context, q dbx.Querier, tenantID, userID int64) ([]model.UserRole, error) {
	rows, err := r.pick(q).QueryContext(ctx,
		`SELECT id, tenant_id, user_id, role_id, org_id
		 FROM iam_user_role WHERE tenant_id = ? AND user_id = ? ORDER BY role_id`,
		tenantID, userID)
	if err != nil {
		return nil, wrapErr(err)
	}
	defer rows.Close()

	items := make([]model.UserRole, 0, 4)
	for rows.Next() {
		var ur model.UserRole
		if err := rows.Scan(&ur.ID, &ur.TenantID, &ur.UserID, &ur.RoleID, &ur.OrgID); err != nil {
			return nil, wrapErr(err)
		}
		items = append(items, ur)
	}
	return items, wrapErr(rows.Err())
}

// ListRoleCodesByUser 查询用户拥有的角色编码。 | ListRoleCodesByUser queries the role codes that a user possesses.
func (r *Repo) ListRoleCodesByUser(ctx context.Context, q dbx.Querier, tenantID, userID int64) ([]string, error) {
	rows, err := r.pick(q).QueryContext(ctx,
		`SELECT r.code FROM iam_user_role ur
		 JOIN iam_role r ON r.id = ur.role_id AND r.deleted = 0
		 WHERE ur.tenant_id = ? AND ur.user_id = ? ORDER BY r.code`,
		tenantID, userID)
	if err != nil {
		return nil, wrapErr(err)
	}
	defer rows.Close()

	codes := make([]string, 0, 4)
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, wrapErr(err)
		}
		codes = append(codes, code)
	}
	return codes, wrapErr(rows.Err())
}

// ReplaceUserRoles 覆盖式写入用户角色分配，带 org_id 维度。 | ReplaceUserRoles override write user role assignments with org_id dimensions.
func (r *Repo) ReplaceUserRoles(ctx context.Context, q dbx.Querier, tenantID, userID int64, roleIDs []int64, orgID int64) error {
	querier := r.pick(q)
	if _, err := querier.ExecContext(ctx,
		"DELETE FROM iam_user_role WHERE tenant_id = ? AND user_id = ?", tenantID, userID); err != nil {
		return wrapErr(err)
	}
	for _, roleID := range roleIDs {
		id, err := nextID()
		if err != nil {
			return err
		}
		if _, err := querier.ExecContext(ctx,
			`INSERT INTO iam_user_role (id, tenant_id, user_id, role_id, org_id)
			 VALUES (?,?,?,?,?) ON DUPLICATE KEY UPDATE org_id = VALUES(org_id)`,
			id, tenantID, userID, roleID, orgID); err != nil {
			return wrapErr(err)
		}
	}
	return nil
}

// userColumnsPrefix 给列名加上表别名前缀。 | userColumnsPrefix adds a table alias prefix to column names.
func userColumnsPrefix(prefix string) string {
	parts := strings.Split(userColumns, ",")
	for i, part := range parts {
		parts[i] = prefix + strings.TrimSpace(part)
	}
	return strings.Join(parts, ", ")
}

func scanUser(row rowScanner) (*model.User, error) {
	u := &model.User{}
	var employeeNo, phone, email sql.NullString
	var primaryOrgID sql.NullInt64
	var lastLogin sql.NullTime
	if err := row.Scan(&u.ID, &u.TenantID, &u.Username, &u.PasswordHash, &u.RealName,
		&employeeNo, &phone, &email, &primaryOrgID, &u.TokenVersion, &u.Status,
		&lastLogin, &u.CreateTime, &u.UpdateTime, &u.Deleted); err != nil {
		return nil, wrapErr(err)
	}
	u.EmployeeNo = nullStr(employeeNo)
	u.Phone = nullStr(phone)
	u.Email = nullStr(email)
	u.PrimaryOrgID = nullInt(primaryOrgID)
	u.LastLoginTime = nullTime(lastLogin)
	return u, nil
}
