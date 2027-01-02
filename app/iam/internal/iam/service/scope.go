package service

import (
	"context"
	"sort"

	"strata/app/iam/internal/iam/model"
	"strata/pkg/authx"
	"strata/pkg/errcode"
)

// scopeRank 决定数据权限的宽窄优先级，数值越小范围越大。 | scopeRank determines the priority of the breadth of data permissions; the smaller the value, the larger the scope.
func scopeRank(scope authx.DataScope) int {
	switch scope {
	case authx.ScopeAll:
		return 0
	case authx.ScopeCompany:
		return 1
	case authx.ScopeDeptAndSub:
		return 2
	case "CUSTOM":
		return 3
	case authx.ScopeSelfAndSub:
		return 4
	case authx.ScopeSelf:
		return 5
	default:
		return 6
	}
}

// Resolve 实现 authx.ScopeResolver：按角色数据权限配置产出组织过滤条件。 | Resolve implements authx. ScopeResolver: Configure output organization filtering criteria based on role, data, and permissions.
func (s *Service) Resolve(ctx context.Context, claims *authx.Claims) (authx.OrgFilter, error) {
	return s.resolveScope(ctx, claims)
}

func (s *Service) resolveScope(ctx context.Context, claims *authx.Claims) (authx.OrgFilter, error) {
	if claims == nil {
		return authx.OrgFilter{}, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	scopes, err := s.repo.ListDataScopesByUser(ctx, nil, claims.CompanyID, claims.UserID)
	if err != nil {
		return authx.OrgFilter{}, errcode.Newf(errcode.CodeInternal, "failed to query data scope: %v", err)
	}
	return BuildOrgFilter(claims.CompanyID, claims.OrgID, claims.OrgPath, scopes, func(rootID int64) ([]int64, error) {
		return s.repo.ListSubtreeIDs(ctx, nil, rootID)
	})
}

// BuildOrgFilter 依据数据权限配置计算组织过滤条件。 | BuildOrgFilter calculates organization filter conditions based on data permission configuration.
// subtree 用于把某个组织展开为「含自身」的子树 ID 集合，便于单测注入。 | subtree is used to expand an organization into a set of subtree IDs that include itself, making it convenient for unit test injection.
func BuildOrgFilter(
	companyID int64,
	orgID int64,
	orgPath string,
	scopes []model.DataScope,
	subtree func(rootID int64) ([]int64, error),
) (authx.OrgFilter, error) {
	filter := authx.OrgFilter{
		Scope:     authx.ScopeSelf,
		CompanyID: companyID,
		OrgPath:   orgPath,
	}
	if len(scopes) == 0 {
		// 无任何数据权限配置时按最小权限处理：仅本人。 | When no data permission is configured, treat it with the minimum privilege: only oneself.
		return filter, nil
	}

	effective := authx.ScopeSelf
	orgSet := make(map[int64]struct{}, 8)
	needSubtree := false

	expand := func(root int64) error {
		if root <= 0 || subtree == nil {
			return nil
		}
		ids, err := subtree(root)
		if err != nil {
			return err
		}
		for _, id := range ids {
			orgSet[id] = struct{}{}
		}
		return nil
	}

	for _, scope := range scopes {
		current := authx.DataScope(scope.ScopeType)
		if scopeRank(current) < scopeRank(effective) {
			effective = current
		}
		switch current {
		case authx.ScopeAll, authx.ScopeCompany:
			// 全租户/本公司范围不依赖具体组织，交给上层按 tenant 或 company 过滤。 | The scope of the entire tenant/company is not dependent on specific organizations and is passed down to upper management for filtering by tenant or company.
		case authx.ScopeDeptAndSub, authx.ScopeSelfAndSub:
			needSubtree = true
			if err := expand(orgID); err != nil {
				return authx.OrgFilter{}, err
			}
		case "CUSTOM":
			needSubtree = true
			for _, id := range scope.OrgIDs {
				if err := expand(id); err != nil {
					return authx.OrgFilter{}, err
				}
			}
		case authx.ScopeSelf:
			// 仅本人，不产出组织条件。 | Only self, does not produce organization conditions.
		default:
			// 未知取值按最小权限处理。 | Unknown values are handled with minimum privileges.
		}
	}

	if effective == authx.ScopeAll || effective == authx.ScopeCompany {
		filter.Scope = effective
		return filter, nil
	}
	if (effective == authx.ScopeDeptAndSub || effective == authx.ScopeSelfAndSub) && orgID <= 0 {
		// 用户未归属组织时退化为仅本人，避免越权。 | When the user does not belong to an organization, it degrades to only the individual, preventing overreach.
		filter.Scope = authx.ScopeSelf
		return filter, nil
	}
	if needSubtree && len(orgSet) == 0 && effective != authx.ScopeSelf {
		filter.Scope = authx.ScopeSelf
		return filter, nil
	}

	filter.Scope = effective
	filter.OrgIDs = make([]int64, 0, len(orgSet))
	for id := range orgSet {
		filter.OrgIDs = append(filter.OrgIDs, id)
	}
	sort.Slice(filter.OrgIDs, func(i, j int) bool { return filter.OrgIDs[i] < filter.OrgIDs[j] })
	return filter, nil
}

// 保证 Service 满足 authx.ScopeResolver 接口。 | Ensure the Service meets authx. ScopeResolver interface.
var _ authx.ScopeResolver = (*Service)(nil)
