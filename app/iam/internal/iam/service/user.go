package service

import (
	"context"
	"errors"
	"strings"

	"golang.org/x/crypto/bcrypt"

	"platform/app/iam/internal/iam/model"
	"platform/app/iam/internal/iam/repo"
	"platform/pkg/errcode"
)

// ListUsersInput 是用户分页查询入参。 | ListUsersInput is the input parameter for user pagination query.
type ListUsersInput struct {
	TenantID   int64
	Keyword    string
	OrgID      int64
	IncludeSub bool
	Status     *int8
	Page       int
	PageSize   int
}

// UserPage 是用户分页结果。 | UserPage is the result of the user paging.
type UserPage struct {
	Items    []UserView `json:"items"`
	Total    int64      `json:"total"`
	Page     int        `json:"page"`
	PageSize int        `json:"page_size"`
}

// ListUsers 分页查询用户，支持按组织子树过滤。 | ListUsers queries users with pagination and supports filtering by organization subtree.
func (s *Service) ListUsers(ctx context.Context, in ListUsersInput) (*UserPage, error) {
	page, size := normalizePage(in.Page, in.PageSize)
	var orgIDs []int64
	if in.OrgID > 0 {
		if in.IncludeSub {
			ids, err := s.tree.SubtreeIDs(ctx, in.OrgID)
			if err != nil {
				return nil, errcode.Newf(errcode.CodeInternal, "查询组织子树失败: %v", err)
			}
			orgIDs = ids
		} else {
			orgIDs = []int64{in.OrgID}
		}
	}
	users, total, err := s.repo.ListUsers(ctx, nil, repo.UserFilter{
		TenantID: in.TenantID,
		OrgIDs:   orgIDs,
		Keyword:  strings.TrimSpace(in.Keyword),
		Status:   in.Status,
		Offset:   (page - 1) * size,
		Limit:    size,
	})
	if err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "查询用户失败: %v", err)
	}
	items := make([]UserView, 0, len(users))
	for i := range users {
		items = append(items, NewUserView(&users[i]))
	}
	return &UserPage{Items: items, Total: total, Page: page, PageSize: size}, nil
}

// CreateUserInput 是创建用户入参。 | CreateUserInput is the input parameter for creating a user.
type CreateUserInput struct {
	TenantID   int64
	Username   string
	Password   string
	RealName   string
	EmployeeNo *string
	Phone      *string
	Email      *string
	OrgID      int64
	RoleIDs    []int64
	Status     int8
}

// CreateUser 创建用户，同时写主组织关系与角色。 | CreateUser creates a user, while also writing the main organizational relationships and roles.
func (s *Service) CreateUser(ctx context.Context, in CreateUserInput) (*model.User, error) {
	if strings.TrimSpace(in.Username) == "" || len(in.Password) < 8 {
		return nil, errcode.New(errcode.CodeInvalidArgument, "用户名不能为空且密码长度不少于 8 位")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "密码加密失败: %v", err)
	}
	if in.OrgID > 0 {
		if _, err := s.repo.GetOrg(ctx, nil, in.TenantID, in.OrgID); err != nil {
			return nil, errcode.New(errcode.CodeNotFound, "主组织不存在")
		}
	}
	user := &model.User{
		TenantID:     in.TenantID,
		Username:     strings.TrimSpace(in.Username),
		PasswordHash: string(hash),
		RealName:     in.RealName,
		EmployeeNo:   in.EmployeeNo,
		Phone:        in.Phone,
		Email:        in.Email,
		Status:       in.Status,
	}
	if in.OrgID > 0 {
		orgID := in.OrgID
		user.PrimaryOrgID = &orgID
	}
	if user.Status == 0 {
		user.Status = 1
	}
	if err := s.repo.CreateUser(ctx, nil, user); err != nil {
		if errors.Is(err, repo.ErrDuplicate) {
			return nil, errcode.New(errcode.CodeConflict, "用户名已存在")
		}
		return nil, errcode.Newf(errcode.CodeInternal, "创建用户失败: %v", err)
	}
	if len(in.RoleIDs) > 0 {
		if err := s.repo.ReplaceUserRoles(ctx, nil, in.TenantID, user.ID, in.RoleIDs, in.OrgID); err != nil {
			return nil, errcode.Newf(errcode.CodeInternal, "分配角色失败: %v", err)
		}
	}
	return user, nil
}

// SetUserStatus 启用或停用用户，停用时递增令牌版本使其现有令牌失效。 | SetUserStatus enables or deactivates users; when disabled, increments token versions to invalidate existing tokens.
func (s *Service) SetUserStatus(ctx context.Context, tenantID, userID int64, status int8) error {
	if status != 0 && status != 1 {
		return errcode.New(errcode.CodeInvalidArgument, "状态值只能为 0 或 1")
	}
	if err := s.repo.UpdateUserStatus(ctx, nil, tenantID, userID, status); err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return errcode.New(errcode.CodeNotFound, "用户不存在")
		}
		return errcode.Newf(errcode.CodeInternal, "更新用户状态失败: %v", err)
	}
	return nil
}

// AssignRoles 覆盖式给用户分配角色（带 org_id 维度）。 | AssignRoles assigns roles to users in an overriding manner (with org_id dimension).
func (s *Service) AssignRoles(ctx context.Context, tenantID, userID int64, roleIDs []int64, orgID int64) error {
	if _, err := s.repo.GetUserByID(ctx, nil, tenantID, userID); err != nil {
		return errcode.New(errcode.CodeNotFound, "用户不存在")
	}
	if err := s.repo.ReplaceUserRoles(ctx, nil, tenantID, userID, roleIDs, orgID); err != nil {
		return errcode.Newf(errcode.CodeInternal, "分配角色失败: %v", err)
	}
	if _, err := s.repo.IncrementTokenVersion(ctx, nil, tenantID, userID); err != nil && !errors.Is(err, repo.ErrNotFound) {
		return errcode.Newf(errcode.CodeInternal, "刷新用户令牌版本失败: %v", err)
	}
	return nil
}

// UserRoles 查询用户角色明细。 | UserRoles query user role details.
func (s *Service) UserRoles(ctx context.Context, tenantID, userID int64) ([]model.UserRole, error) {
	items, err := s.repo.ListUserRoles(ctx, nil, tenantID, userID)
	if err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "查询用户角色失败: %v", err)
	}
	return items, nil
}

func normalizePage(page, size int) (int, int) {
	if page <= 0 {
		page = 1
	}
	if size <= 0 {
		size = 20
	}
	if size > 100 {
		size = 100
	}
	return page, size
}
