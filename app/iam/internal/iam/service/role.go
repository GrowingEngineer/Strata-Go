package service

import (
	"context"
	"errors"
	"strings"

	"strata/app/iam/internal/iam/model"
	"strata/app/iam/internal/iam/repo"
	"strata/pkg/errcode"
)

// 允许的数据权限取值。 | Allowed data permission values.
var allowedScopeTypes = map[string]bool{
	"ALL":          true,
	"COMPANY":      true,
	"DEPT":         true,
	"DEPT_AND_SUB": true,
	"CUSTOM":       true,
	"SELF":         true,
	"SELF_AND_SUB": true,
}

// ListRoles 查询租户下全部角色。 | ListRoles queries all roles under a tenant.
func (s *Service) ListRoles(ctx context.Context, tenantID int64) ([]model.Role, error) {
	roles, err := s.repo.ListRoles(ctx, nil, tenantID)
	if err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "failed to query roles: %v", err)
	}
	return roles, nil
}

// CreateRoleInput 是创建角色入参。 | CreateRoleInput is the input parameter for creating a role.
type CreateRoleInput struct {
	TenantID      int64
	Code          string
	Name          string
	RoleScope     string
	Remark        *string
	PermissionIDs []int64
}

// CreateRole 创建角色并按需绑定权限。 | CreateRole creates a role and binds permissions as needed.
func (s *Service) CreateRole(ctx context.Context, in CreateRoleInput) (*model.Role, error) {
	if strings.TrimSpace(in.Code) == "" || strings.TrimSpace(in.Name) == "" {
		return nil, errcode.New(errcode.CodeInvalidArgument, "role code and name cannot be empty")
	}
	role := &model.Role{
		TenantID:  in.TenantID,
		Code:      strings.TrimSpace(in.Code),
		Name:      strings.TrimSpace(in.Name),
		RoleScope: in.RoleScope,
		Remark:    in.Remark,
	}
	if role.RoleScope == "" {
		role.RoleScope = "tenant"
	}
	if err := s.repo.CreateRole(ctx, nil, role); err != nil {
		if errors.Is(err, repo.ErrDuplicate) {
			return nil, errcode.New(errcode.CodeConflict, "role code already exists")
		}
		return nil, errcode.Newf(errcode.CodeInternal, "failed to create role: %v", err)
	}
	if len(in.PermissionIDs) > 0 {
		if err := s.repo.ReplaceRolePermissions(ctx, nil, role.ID, in.PermissionIDs); err != nil {
			return nil, errcode.Newf(errcode.CodeInternal, "failed to bind permissions: %v", err)
		}
	}
	return role, nil
}

// UpdateRoleInput 是更新角色入参。 | UpdateRoleInput is the update role input.
type UpdateRoleInput struct {
	TenantID  int64
	RoleID    int64
	Name      *string
	RoleScope *string
	Remark    *string
}

// UpdateRole 更新角色基础信息。 | UpdateRole updates basic role information.
func (s *Service) UpdateRole(ctx context.Context, in UpdateRoleInput) (*model.Role, error) {
	role, err := s.repo.GetRole(ctx, nil, in.TenantID, in.RoleID)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return nil, errcode.New(errcode.CodeNotFound, "role does not exist")
		}
		return nil, errcode.Newf(errcode.CodeInternal, "failed to query roles: %v", err)
	}
	if in.Name != nil {
		role.Name = *in.Name
	}
	if in.RoleScope != nil {
		role.RoleScope = *in.RoleScope
	}
	if in.Remark != nil {
		role.Remark = in.Remark
	}
	if err := s.repo.UpdateRole(ctx, nil, role); err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "failed to update role: %v", err)
	}
	return role, nil
}

// DeleteRole 删除角色并清理其权限、用户绑定与数据权限。 | DeleteRole deletes a role and cleans up its permissions, user bindings, and data permissions.
func (s *Service) DeleteRole(ctx context.Context, tenantID, roleID int64) error {
	if err := s.repo.SoftDeleteRole(ctx, nil, tenantID, roleID); err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return errcode.New(errcode.CodeNotFound, "role does not exist")
		}
		return errcode.Newf(errcode.CodeInternal, "failed to delete role: %v", err)
	}
	return nil
}

// BindPermissions 覆盖式绑定角色权限。 | BindPermissions overrides and binds role permissions.
func (s *Service) BindPermissions(ctx context.Context, tenantID, roleID int64, permissionIDs []int64) error {
	if _, err := s.repo.GetRole(ctx, nil, tenantID, roleID); err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return errcode.New(errcode.CodeNotFound, "role does not exist")
		}
		return errcode.Newf(errcode.CodeInternal, "failed to query roles: %v", err)
	}
	if err := s.repo.ReplaceRolePermissions(ctx, nil, roleID, permissionIDs); err != nil {
		return errcode.Newf(errcode.CodeInternal, "failed to bind permissions: %v", err)
	}
	return nil
}

// RolePermissions 查询角色已绑定的权限 ID。 | RolePermissions queries the permission IDs bound to the role.
func (s *Service) RolePermissions(ctx context.Context, roleID int64) ([]int64, error) {
	ids, err := s.repo.ListPermissionIDsByRole(ctx, nil, roleID)
	if err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "failed to query role permissions: %v", err)
	}
	return ids, nil
}

// ListPermissions 查询租户权限点清单。 | ListPermissions queries the list of tenant permission points.
func (s *Service) ListPermissions(ctx context.Context, tenantID int64) ([]model.Permission, error) {
	items, err := s.repo.ListPermissions(ctx, nil, tenantID)
	if err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "failed to query permission points: %v", err)
	}
	return items, nil
}

// SetDataScope 配置角色数据权限。 | SetDataScope configures role data permissions.
func (s *Service) SetDataScope(ctx context.Context, tenantID, roleID int64, scopeType string, orgIDs []int64) error {
	scopeType = strings.ToUpper(strings.TrimSpace(scopeType))
	if !allowedScopeTypes[scopeType] {
		return errcode.Newf(errcode.CodeInvalidArgument, "unsupported data scope type: %s", scopeType)
	}
	if scopeType == "CUSTOM" && len(orgIDs) == 0 {
		return errcode.New(errcode.CodeInvalidArgument, "CUSTOM type requires an organization scope")
	}
	if _, err := s.repo.GetRole(ctx, nil, tenantID, roleID); err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return errcode.New(errcode.CodeNotFound, "role does not exist")
		}
		return errcode.Newf(errcode.CodeInternal, "failed to query roles: %v", err)
	}
	if err := s.repo.UpsertDataScope(ctx, nil, tenantID, roleID, scopeType, orgIDs); err != nil {
		return errcode.Newf(errcode.CodeInternal, "failed to configure data scope: %v", err)
	}
	return nil
}
