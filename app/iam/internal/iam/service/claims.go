package service

import (
	"context"
	"errors"

	"strata/app/iam/internal/iam/repo"
	"strata/pkg/authx"
	"strata/pkg/errcode"
)

// ActorClaimsResult 是 /internal/iam/claims 返回的用户当前 claims（字段名与 ai 服务 model.ActorClaims 对齐）。 | ActorClaimsResult is the user's current claims returned by /internal/iam/claims (field names align with the ai service model.ActorClaims).
type ActorClaimsResult struct {
	UserID       int64    `json:"user_id"`
	TenantID     int64    `json:"tenant_id"`
	Username     string   `json:"username"`
	RealName     string   `json:"real_name,omitempty"`
	OrgID        int64    `json:"org_id"`
	OrgPath      string   `json:"org_path,omitempty"`
	Roles        []string `json:"roles"`
	Scope        string   `json:"scope"`
	OrgIDs       []int64  `json:"org_ids,omitempty"`
	TokenVersion int      `json:"token_version"`
	Status       int8     `json:"status"`
}

// ActorClaims 返回用户当前的启用状态、角色、组织与数据权限，供 ai 服务做 PAT 校验、工具过滤与委派令牌签发。 | ActorClaims returns the user's current enabled status, roles, organization and data scope for the ai service to verify PATs, filter tools and mint delegated tokens.
func (s *Service) ActorClaims(ctx context.Context, userID int64) (*ActorClaimsResult, error) {
	if userID <= 0 {
		return nil, errcode.New(errcode.CodeInvalidArgument, "invalid user_id")
	}
	user, err := s.repo.GetUserByIDGlobal(ctx, nil, userID)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return nil, errcode.New(errcode.CodeNotFound, "user does not exist")
		}
		return nil, errcode.Newf(errcode.CodeInternal, "failed to query user: %v", err)
	}
	roles, err := s.repo.ListRoleCodesByUser(ctx, nil, user.TenantID, user.ID)
	if err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "failed to query user roles: %v", err)
	}
	orgID := int64(0)
	orgPath := ""
	if user.PrimaryOrgID != nil && *user.PrimaryOrgID > 0 {
		orgID = *user.PrimaryOrgID
		if org, orgErr := s.repo.GetOrg(ctx, nil, user.TenantID, orgID); orgErr == nil && org != nil {
			orgPath = org.Path
		}
	}
	filter, err := s.resolveScope(ctx, &authx.Claims{
		UserID:    user.ID,
		Username:  user.Username,
		CompanyID: user.TenantID,
		OrgID:     orgID,
		OrgPath:   orgPath,
		Roles:     roles,
	})
	if err != nil {
		return nil, err
	}
	return &ActorClaimsResult{
		UserID:       user.ID,
		TenantID:     user.TenantID,
		Username:     user.Username,
		RealName:     user.RealName,
		OrgID:        orgID,
		OrgPath:      orgPath,
		Roles:        roles,
		Scope:        string(filter.Scope),
		OrgIDs:       filter.OrgIDs,
		TokenVersion: user.TokenVersion,
		Status:       user.Status,
	}, nil
}
