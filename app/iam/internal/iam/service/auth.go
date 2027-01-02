package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"strata/app/iam/internal/iam/model"
	"strata/app/iam/internal/iam/repo"
	"strata/pkg/authx"
	"strata/pkg/errcode"
	"strata/pkg/session"
)

// LoginInput 是登录入参。 | LoginInput is the login input parameter.
type LoginInput struct {
	TenantCode string
	Username   string
	Password   string
}

// OrgInfo 是登录/详情返回中的组织摘要。 | OrgInfo is the organization summary returned in login/details.
type OrgInfo struct {
	OrgID     int64  `json:"org_id"`
	OrgCode   string `json:"org_code"`
	Name      string `json:"name"`
	Path      string `json:"path"`
	Level     int    `json:"level"`
	IsPrimary bool   `json:"is_primary"`
}

// LoginResult 是登录结果。 | LoginResult is the login result.
type LoginResult struct {
	AccessToken string      `json:"access_token"`
	TokenType   string      `json:"token_type"`
	ExpiresIn   int64       `json:"expires_in"`
	User        *model.User `json:"-"`
	UserView    UserView    `json:"user"`
	Roles       []string    `json:"roles"`
	Orgs        []OrgInfo   `json:"orgs"`
	LoginAt     time.Time   `json:"login_at"`
}

// UserView 是用户对外视图，不包含密码哈希。 | UserView is the external view for users and does not include password hashes.
type UserView struct {
	ID           int64      `json:"id"`
	TenantID     int64      `json:"tenant_id"`
	Username     string     `json:"username"`
	RealName     string     `json:"real_name"`
	EmployeeNo   *string    `json:"employee_no,omitempty"`
	Phone        *string    `json:"phone,omitempty"`
	Email        *string    `json:"email,omitempty"`
	PrimaryOrgID *int64     `json:"primary_org_id,omitempty"`
	Status       int8       `json:"status"`
	LastLoginAt  *time.Time `json:"last_login_time,omitempty"`
	CreateTime   time.Time  `json:"create_time"`
}

// NewUserView 构造用户视图。 | NewUserView constructs a user view.
func NewUserView(user *model.User) UserView {
	if user == nil {
		return UserView{}
	}
	return UserView{
		ID:           user.ID,
		TenantID:     user.TenantID,
		Username:     user.Username,
		RealName:     user.RealName,
		EmployeeNo:   user.EmployeeNo,
		Phone:        user.Phone,
		Email:        user.Email,
		PrimaryOrgID: user.PrimaryOrgID,
		Status:       user.Status,
		LastLoginAt:  user.LastLoginTime,
		CreateTime:   user.CreateTime,
	}
}

// MeResult 是当前登录用户的完整信息。 | MeResult is the complete information of the currently logged-in user.
type MeResult struct {
	User        UserView     `json:"user"`
	Roles       []string     `json:"roles"`
	Permissions []string     `json:"permissions"`
	Orgs        []OrgInfo    `json:"orgs"`
	OrgFilter   OrgScopeView `json:"data_scope"`
}

// OrgScopeView 是数据权限的可读视图。 | OrgScopeView is a readable view of data permissions.
type OrgScopeView struct {
	Scope     string  `json:"scope"`
	CompanyID int64   `json:"company_id"`
	OrgIDs    []int64 `json:"org_ids,omitempty"`
	OrgPath   string  `json:"org_path,omitempty"`
}

// Login 校验用户名密码并签发访问令牌，同时写入 Redis 会话。 | Login checks the username and password and issues an access token while writing to the Redis session.
func (s *Service) Login(ctx context.Context, in LoginInput) (*LoginResult, error) {
	username := strings.TrimSpace(in.Username)
	if username == "" || in.Password == "" {
		return nil, errcode.New(errcode.CodeInvalidArgument, "username and password cannot be empty")
	}
	tenantCode := strings.TrimSpace(in.TenantCode)
	if tenantCode == "" {
		tenantCode = s.tenantCode
	}
	tenant, err := s.repo.GetTenantByCode(ctx, nil, tenantCode)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return nil, errcode.Newf(errcode.CodeUnauthenticated, "tenant %s does not exist", tenantCode)
		}
		return nil, errcode.Newf(errcode.CodeInternal, "failed to query tenant: %v", err)
	}

	user, err := s.repo.GetUserByUsername(ctx, nil, tenant.ID, username)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return nil, errcode.New(errcode.CodeUnauthenticated, "invalid username or password")
		}
		return nil, errcode.Newf(errcode.CodeInternal, "failed to query user: %v", err)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(in.Password)); err != nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "invalid username or password")
	}
	if !user.Enabled() {
		return nil, errcode.New(errcode.CodePermissionDenied, "account is disabled; please contact an administrator")
	}

	roles, err := s.repo.ListRoleCodesByUser(ctx, nil, tenant.ID, user.ID)
	if err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "failed to query user roles: %v", err)
	}
	orgs, err := s.buildOrgInfo(ctx, tenant.ID, user)
	if err != nil {
		return nil, err
	}

	orgID := int64(0)
	orgPath := ""
	if user.PrimaryOrgID != nil {
		orgID = *user.PrimaryOrgID
		if org, err := s.repo.GetOrg(ctx, nil, tenant.ID, orgID); err == nil && org != nil {
			orgPath = org.Path
		}
	}

	now := time.Now()
	claims := authx.Claims{
		UserID:       user.ID,
		Username:     user.Username,
		CompanyID:    tenant.ID,
		OrgID:        orgID,
		OrgPath:      orgPath,
		Roles:        roles,
		TokenType:    authx.TokenTypeAccess,
		TokenVersion: user.TokenVersion,
	}
	token, err := s.auth.Sign(claims)
	if err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "failed to issue access token: %v", err)
	}

	if s.sess != nil {
		record := session.Record{
			UserID:       user.ID,
			Username:     user.Username,
			TenantID:     tenant.ID,
			TokenVersion: user.TokenVersion,
			LoginAt:      now,
		}
		if err := s.sess.Save(ctx, record); err != nil {
			return nil, errcode.Newf(errcode.CodeInternal, "failed to write login session: %v", err)
		}
	}
	if err := s.repo.TouchLastLogin(ctx, nil, tenant.ID, user.ID, now); err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "failed to update login time: %v", err)
	}
	lastLogin := now
	user.LastLoginTime = &lastLogin

	return &LoginResult{
		AccessToken: token,
		TokenType:   "Bearer",
		ExpiresIn:   int64(s.ttl.Seconds()),
		User:        user,
		UserView:    NewUserView(user),
		Roles:       roles,
		Orgs:        orgs,
		LoginAt:     now,
	}, nil
}

// Logout 使当前会话失效：递增令牌版本并删除旧会话键。 | Logout invalidates the current session: increment the token version and delete the old session key.
func (s *Service) Logout(ctx context.Context, claims *authx.Claims) (int, error) {
	if claims == nil {
		return 0, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	version, err := s.repo.IncrementTokenVersion(ctx, nil, claims.CompanyID, claims.UserID)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return 0, errcode.New(errcode.CodeUnauthenticated, "user does not exist")
		}
		return 0, errcode.Newf(errcode.CodeInternal, "logout failed: %v", err)
	}
	if s.sess != nil {
		if err := s.sess.Delete(ctx, claims.UserID, claims.TokenVersion); err != nil {
			return version, errcode.Newf(errcode.CodeInternal, "failed to clear session: %v", err)
		}
	}
	return version, nil
}

// Me 返回当前登录用户、组织、角色与权限码。 | Me returns the currently logged-in user, organization, role, and permission codes.
func (s *Service) Me(ctx context.Context, claims *authx.Claims) (*MeResult, error) {
	if claims == nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	user, err := s.repo.GetUserByID(ctx, nil, claims.CompanyID, claims.UserID)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return nil, errcode.New(errcode.CodeNotFound, "user does not exist")
		}
		return nil, errcode.Newf(errcode.CodeInternal, "failed to query user: %v", err)
	}
	roles, err := s.repo.ListRoleCodesByUser(ctx, nil, claims.CompanyID, user.ID)
	if err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "failed to query roles: %v", err)
	}
	permissions, err := s.repo.ListPermissionCodesByUser(ctx, nil, claims.CompanyID, user.ID)
	if err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "failed to query permissions: %v", err)
	}
	orgs, err := s.buildOrgInfo(ctx, claims.CompanyID, user)
	if err != nil {
		return nil, err
	}
	filter, err := s.resolveScope(ctx, claims)
	if err != nil {
		return nil, err
	}
	return &MeResult{
		User:        NewUserView(user),
		Roles:       roles,
		Permissions: permissions,
		Orgs:        orgs,
		OrgFilter: OrgScopeView{
			Scope:     string(filter.Scope),
			CompanyID: filter.CompanyID,
			OrgIDs:    filter.OrgIDs,
			OrgPath:   filter.OrgPath,
		},
	}, nil
}

func (s *Service) buildOrgInfo(ctx context.Context, tenantID int64, user *model.User) ([]OrgInfo, error) {
	links, err := s.repo.ListUserOrgs(ctx, nil, tenantID, user.ID)
	if err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "failed to query user organizations: %v", err)
	}
	seen := make(map[int64]bool, len(links)+1)
	orgs := make([]OrgInfo, 0, len(links)+1)
	for _, link := range links {
		if seen[link.OrgID] {
			continue
		}
		seen[link.OrgID] = true
		info := OrgInfo{OrgID: link.OrgID, IsPrimary: link.IsPrimary == 1}
		if org, err := s.repo.GetOrg(ctx, nil, tenantID, link.OrgID); err == nil && org != nil {
			info.OrgCode = org.Code
			info.Name = org.Name
			info.Path = org.Path
			info.Level = org.Level
		}
		orgs = append(orgs, info)
	}
	if user.PrimaryOrgID != nil && !seen[*user.PrimaryOrgID] {
		info := OrgInfo{OrgID: *user.PrimaryOrgID, IsPrimary: true}
		if org, err := s.repo.GetOrg(ctx, nil, tenantID, *user.PrimaryOrgID); err == nil && org != nil {
			info.OrgCode = org.Code
			info.Name = org.Name
			info.Path = org.Path
			info.Level = org.Level
		}
		orgs = append(orgs, info)
	}
	return orgs, nil
}
