package service

import (
	"context"
	"errors"

	"strata/app/iam/internal/iam/model"
	"strata/app/iam/internal/iam/orgtree"
	"strata/app/iam/internal/iam/repo"
	"strata/pkg/errcode"
)

// CreateOrgInput 是创建组织入参。 | CreateOrgInput is the parameter for creating the organization.
type CreateOrgInput struct {
	TenantID     int64
	ParentID     int64
	Code         string
	Name         string
	OrgType      string
	LeaderUserID *int64
	CostCenter   *string
	SortNo       int
	Status       int8
	OperatorID   *int64
}

// UpdateOrgInput 是更新组织入参。 | UpdateOrgInput is the input parameter for updating the organization.
type UpdateOrgInput struct {
	TenantID     int64
	OrgID        int64
	Name         *string
	OrgType      *string
	LeaderUserID *int64
	CostCenter   *string
	SortNo       *int
	Status       *int8
}

// OrgTree 返回完整组织树。 | OrgTree returns the complete organizational tree.
func (s *Service) OrgTree(ctx context.Context, tenantID int64) ([]*model.Node, error) {
	nodes, err := s.tree.Build(ctx, tenantID)
	if err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "failed to query organization tree: %v", err)
	}
	return nodes, nil
}

// CreateOrg 创建组织，同步维护闭包与路径。 | CreateOrg creates an organization and synchronously maintains closures and paths.
func (s *Service) CreateOrg(ctx context.Context, in CreateOrgInput) (*model.Org, error) {
	if in.Code == "" || in.Name == "" {
		return nil, errcode.New(errcode.CodeInvalidArgument, "organization code and name cannot be empty")
	}
	org, err := s.tree.Create(ctx, orgtree.CreateInput{
		TenantID:     in.TenantID,
		ParentID:     in.ParentID,
		Code:         in.Code,
		Name:         in.Name,
		OrgType:      in.OrgType,
		LeaderUserID: in.LeaderUserID,
		CostCenter:   in.CostCenter,
		SortNo:       in.SortNo,
		Status:       in.Status,
		CreatedBy:    in.OperatorID,
	})
	if err != nil {
		return nil, s.translateOrgErr(err)
	}
	return org, nil
}

// UpdateOrg 更新组织基础信息。 | UpdateOrg updates the organization's basic information.
func (s *Service) UpdateOrg(ctx context.Context, in UpdateOrgInput) (*model.Org, error) {
	org, err := s.repo.GetOrg(ctx, nil, in.TenantID, in.OrgID)
	if err != nil {
		return nil, s.translateOrgErr(err)
	}
	if in.Name != nil {
		org.Name = *in.Name
	}
	if in.OrgType != nil {
		org.OrgType = *in.OrgType
	}
	if in.LeaderUserID != nil {
		org.LeaderUserID = in.LeaderUserID
	}
	if in.CostCenter != nil {
		org.CostCenter = in.CostCenter
	}
	if in.SortNo != nil {
		org.SortNo = *in.SortNo
	}
	if in.Status != nil {
		org.Status = *in.Status
	}
	if err := s.tree.Update(ctx, org); err != nil {
		return nil, s.translateOrgErr(err)
	}
	return org, nil
}

// MoveOrg 调整组织上级，重建闭包并重写子树路径。 | MoveOrg adjusts the organization's parent, rebuilds the closure, and rewrites the subtree paths.
func (s *Service) MoveOrg(ctx context.Context, tenantID, orgID, newParentID int64) error {
	if err := s.tree.Move(ctx, tenantID, orgID, newParentID); err != nil {
		return s.translateOrgErr(err)
	}
	return nil
}

// DeleteOrg 删除叶子组织。 | DeleteOrg deletes leaf organizations.
func (s *Service) DeleteOrg(ctx context.Context, tenantID, orgID int64) error {
	if err := s.tree.Delete(ctx, tenantID, orgID); err != nil {
		return s.translateOrgErr(err)
	}
	return nil
}

// OrgDescendants 返回组织子树（含自身）。 | OrgDescendants returns the organizational subtree (including itself).
func (s *Service) OrgDescendants(ctx context.Context, tenantID, orgID int64) ([]orgtree.Descendant, error) {
	if _, err := s.repo.GetOrg(ctx, nil, tenantID, orgID); err != nil {
		return nil, s.translateOrgErr(err)
	}
	items, err := s.tree.Descendants(ctx, tenantID, orgID)
	if err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "failed to query organization subtree: %v", err)
	}
	return items, nil
}

// GetOrg 查询单个组织。 | GetOrg queries individual organizations.
func (s *Service) GetOrg(ctx context.Context, tenantID, orgID int64) (*model.Org, error) {
	org, err := s.repo.GetOrg(ctx, nil, tenantID, orgID)
	if err != nil {
		return nil, s.translateOrgErr(err)
	}
	return org, nil
}

func (s *Service) translateOrgErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, repo.ErrNotFound), errors.Is(err, orgtree.ErrOrgNotFound), errors.Is(err, orgtree.ErrParentNotFound):
		return errcode.New(errcode.CodeNotFound, "organization does not exist")
	case errors.Is(err, repo.ErrDuplicate):
		return errcode.New(errcode.CodeConflict, "organization code already exists")
	case errors.Is(err, orgtree.ErrHasChildren):
		return errcode.New(errcode.CodeFailedPrecondition, "cannot delete an organization that has child organizations")
	case errors.Is(err, orgtree.ErrMoveIntoSubtree):
		return errcode.New(errcode.CodeInvalidArgument, "cannot move an organization to itself or one of its descendants")
	case errors.Is(err, orgtree.ErrRootOrgImmutable), errors.Is(err, orgtree.ErrInvalidParent):
		return errcode.New(errcode.CodeInvalidArgument, "root organization cannot be moved or deleted")
	default:
		return errcode.Newf(errcode.CodeInternal, "organization operation failed: %v", err)
	}
}
