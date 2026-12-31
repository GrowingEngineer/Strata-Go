// Package model 定义 IAM 服务的领域模型，字段与 platform_iam 库表一一对应。 | The model package defines the domain model of the IAM service; fields correspond one-to-one with the platform_iam database table.
package model

import "time"

// Tenant 是租户。 | Tenant is a tenant.
type Tenant struct {
	ID         int64     `json:"id"`
	Code       string    `json:"code"`
	Name       string    `json:"name"`
	Status     int8      `json:"status"`
	CreateTime time.Time `json:"create_time"`
	UpdateTime time.Time `json:"update_time"`
}

// Org 是组织节点（组织树主表）。 | Org is the organization node (main table of the organizational tree).
type Org struct {
	ID           int64     `json:"id"`
	TenantID     int64     `json:"tenant_id"`
	ParentID     int64     `json:"parent_id"`
	Code         string    `json:"code"`
	Name         string    `json:"name"`
	OrgType      string    `json:"org_type"`
	Path         string    `json:"path"`
	Level        int       `json:"level"`
	LeaderUserID *int64    `json:"leader_user_id"`
	CostCenter   *string   `json:"cost_center"`
	SortNo       int       `json:"sort_no"`
	Status       int8      `json:"status"`
	CreatedBy    *int64    `json:"created_by"`
	CreateTime   time.Time `json:"create_time"`
	UpdateTime   time.Time `json:"update_time"`
	Deleted      int8      `json:"-"`
}

// Node 是组织树的嵌套节点，供接口直接返回。 | Node is a nested node of the organizational tree, provided for direct return by the interface.
type Node struct {
	*Org
	Children []*Node `json:"children,omitempty"`
}

// Closure 是组织闭包表的一行。 | Closure is a row in the organization closure table.
type Closure struct {
	AncestorID   int64 `json:"ancestor_id"`
	DescendantID int64 `json:"descendant_id"`
	Depth        int   `json:"depth"`
}

// User 是用户主体。 | User is the user entity.
type User struct {
	ID            int64      `json:"id"`
	TenantID      int64      `json:"tenant_id"`
	Username      string     `json:"username"`
	PasswordHash  string     `json:"-"`
	RealName      string     `json:"real_name"`
	EmployeeNo    *string    `json:"employee_no"`
	Phone         *string    `json:"phone"`
	Email         *string    `json:"email"`
	PrimaryOrgID  *int64     `json:"primary_org_id"`
	TokenVersion  int        `json:"token_version"`
	Status        int8       `json:"status"`
	LastLoginTime *time.Time `json:"last_login_time"`
	CreateTime    time.Time  `json:"create_time"`
	UpdateTime    time.Time  `json:"update_time"`
	Deleted       int8       `json:"-"`
}

// Enabled 判断用户是否启用。 | Enabled determines whether a user is enabled.
func (u *User) Enabled() bool { return u.Status == 1 }

// UserOrg 是用户与组织的隶属关系。 | UserOrg is the affiliation between a user and an organization.
type UserOrg struct {
	ID           int64     `json:"id"`
	TenantID     int64     `json:"tenant_id"`
	UserID       int64     `json:"user_id"`
	OrgID        int64     `json:"org_id"`
	IsPrimary    int8      `json:"is_primary"`
	PositionName *string   `json:"position_name"`
	CreateTime   time.Time `json:"create_time"`
}

// Role 是角色。 | Role is a role.
type Role struct {
	ID         int64     `json:"id"`
	TenantID   int64     `json:"tenant_id"`
	Code       string    `json:"code"`
	Name       string    `json:"name"`
	RoleScope  string    `json:"role_scope"`
	Remark     *string   `json:"remark"`
	CreateTime time.Time `json:"create_time"`
	UpdateTime time.Time `json:"update_time"`
	Deleted    int8      `json:"-"`
}

// UserRole 是用户角色分配，org_id 为数据归属组织（0 表示租户级）。 | UserRole is the user role assignment, and org_id is the organization to which the data belongs (0 indicates tenant-level).
type UserRole struct {
	ID       int64 `json:"id"`
	TenantID int64 `json:"tenant_id"`
	UserID   int64 `json:"user_id"`
	RoleID   int64 `json:"role_id"`
	OrgID    int64 `json:"org_id"`
}

// Permission 是权限点。 | Permission represents a permission point.
type Permission struct {
	ID         int64     `json:"id"`
	TenantID   int64     `json:"tenant_id"`
	ParentID   int64     `json:"parent_id"`
	PermType   string    `json:"perm_type"`
	Code       string    `json:"code"`
	Name       string    `json:"name"`
	Path       string    `json:"path"`
	HTTPMethod string    `json:"http_method"`
	SortNo     int       `json:"sort_no"`
	CreateTime time.Time `json:"create_time"`
}

// DataScope 是角色的数据权限配置。 | DataScope is the role's data permission configuration.
type DataScope struct {
	ID         int64     `json:"id"`
	TenantID   int64     `json:"tenant_id"`
	RoleID     int64     `json:"role_id"`
	ScopeType  string    `json:"scope_type"`
	OrgIDs     []int64   `json:"org_ids"`
	CreateTime time.Time `json:"create_time"`
}

// SSOClient 是单点登录客户端。 | SSOClient is a single sign-on client.
type SSOClient struct {
	ID           int64  `json:"id"`
	TenantID     int64  `json:"tenant_id"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"-"`
	Name         string `json:"name"`
	RedirectURI  string `json:"redirect_uri"`
	Scope        string `json:"scope"`
	Status       int8   `json:"status"`
}
