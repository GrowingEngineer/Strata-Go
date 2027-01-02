// Package datascope 提供跨业务服务复用的数据权限解析能力。 | The Package datascope provides data permission parsing capabilities for cross-business service reuse.
//
// 该包从 workflow 服务的 DataScopeResolver 原样抽出，行为保持一致： | This package is extracted 그대로 from the DataScopeResolver of the workflow service, keeping the behavior consistent:
// 只读查询 strata_iam 的角色数据权限（iam_user_role + iam_data_scope）， | Read-only query of role data permissions (iam_user_role, iam_data_scope) in strata_iam.
// 结合组织闭包（iam_org_closure）展开子树，最终产出 authx.OrgFilter。 | Expand the subtree by combining the organization closure (iam_org_closure), and ultimately produce authx.OrgFilter.
// 业务服务（oa / finance / operation）直接复用，避免各自重复实现。 | Business services (OA / finance / operation) are directly reused to avoid repeated implementation by each.
package datascope

import (
	"context"
	"sort"

	"strata/pkg/authx"
	"strata/pkg/dbx"
	"strata/pkg/errcode"
)

// ScopeCustom 是 IAM 数据权限中的自定义组织范围，与 iam_data_scope.scope_type 对应。 | ScopeCustom is the custom organization scope in IAM data permissions, corresponding to iam_data_scope.scope_type.
const ScopeCustom authx.DataScope = "CUSTOM"

// Scope 是一条角色数据权限记录，与 iam_data_scope 表字段一一对应。 | Scope is a record of role data permissions and corresponds one-to-one with the fields of the iam_data_scope table.
type Scope struct {
	ID        int64
	TenantID  int64
	RoleID    int64
	ScopeType string
	OrgIDs    []int64
}

// Source 是数据权限解析所需的只读数据来源，由仓储以跨库只读方式实现： | Source is the read-only data source required for data permission parsing, implemented by the warehouse in a cross-database read-only manner:
// 角色数据权限来自 strata_iam.iam_data_scope，子树展开来自 strata_iam.iam_org_closure。 | Role data permissions come from strata_iam.iam_data_scope, and subtree expansion comes from strata_iam.iam_org_closure.
type Source interface {
	// ListDataScopesByUser 返回用户在指定租户下全部角色的数据权限配置。 | ListDataScopesByUser returns all role data permission configurations of a user under a specified tenant.
	ListDataScopesByUser(ctx context.Context, q dbx.Querier, tenantID, userID int64) ([]Scope, error)
	// ListSubtreeIDs 返回以 rootID 为根（含自身）的组织子树 ID 集合。 | ListSubtreeIDs returns the set of organization subtree IDs rooted at rootID (including itself).
	ListSubtreeIDs(ctx context.Context, q dbx.Querier, rootID int64) ([]int64, error)
}

// Resolver 是 authx.ScopeResolver 的默认实现，只读查询 IAM 侧权限配置。 | Resolver is the default implementation of authx.ScopeResolver and only reads IAM-side permission configurations.
type Resolver struct {
	src Source
}

// NewResolver 创建跨库只读数据权限解析器。 | NewResolver creates a cross-database read-only data permission resolver.
func NewResolver(src Source) *Resolver {
	return &Resolver{src: src}
}

// Resolve 按当前登录人的角色数据权限产出组织过滤条件。 | Resolve outputs organizational filter criteria based on the current login's role, data, permissions, and permissions.
func (r *Resolver) Resolve(ctx context.Context, claims *authx.Claims) (authx.OrgFilter, error) {
	if claims == nil {
		return authx.OrgFilter{}, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	if r == nil || r.src == nil {
		return authx.OrgFilter{}, errcode.New(errcode.CodeInternal, "data scope resolver is not configured")
	}
	scopes, err := r.src.ListDataScopesByUser(ctx, nil, claims.CompanyID, claims.UserID)
	if err != nil {
		return authx.OrgFilter{}, errcode.Newf(errcode.CodeInternal, "failed to query data scope: %v", err)
	}
	return BuildFilter(claims.CompanyID, claims.OrgID, claims.OrgPath, scopes,
		func(rootID int64) ([]int64, error) {
			return r.src.ListSubtreeIDs(ctx, nil, rootID)
		})
}

// 保证默认解析器同时满足 authx 的数据权限接口契约。 | Ensure the default resolver simultaneously meets the data permission interface contract of authx.
var _ authx.ScopeResolver = (*Resolver)(nil)

// scopeRank 决定数据权限的宽窄优先级，数值越小范围越大。 | scopeRank determines the priority of the breadth of data permissions; the smaller the value, the larger the scope.
func scopeRank(scope authx.DataScope) int {
	switch scope {
	case authx.ScopeAll:
		return 0
	case authx.ScopeCompany:
		return 1
	case authx.ScopeDeptAndSub:
		return 2
	case ScopeCustom:
		return 3
	case authx.ScopeSelfAndSub:
		return 4
	case authx.ScopeSelf:
		return 5
	default:
		return 6
	}
}

// BuildFilter 依据角色数据权限配置计算组织过滤条件。 | BuildFilter calculates organizational filtering conditions based on role data permission configurations.
// subtree 用于把某个组织展开为「含自身」的子树 ID 集合，便于单测注入桩数据。 | subtree is used to expand an organization into a set of subtree IDs that 'include itself', making it easier to inject stub data for unit tests.
func BuildFilter(
	companyID int64,
	orgID int64,
	orgPath string,
	scopes []Scope,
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
			// 全租户/本公司范围不依赖具体组织，由业务列表按 tenant/company 过滤。 | The scope for all tenants/our company does not depend on a specific organization and is filtered by tenant/company according to the business list.
		case authx.ScopeDeptAndSub, authx.ScopeSelfAndSub:
			needSubtree = true
			if err := expand(orgID); err != nil {
				return authx.OrgFilter{}, errcode.Newf(errcode.CodeInternal, "failed to expand organization subtree: %v", err)
			}
		case ScopeCustom:
			needSubtree = true
			for _, id := range scope.OrgIDs {
				if err := expand(id); err != nil {
					return authx.OrgFilter{}, errcode.Newf(errcode.CodeInternal, "failed to expand organization subtree: %v", err)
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
	if len(orgSet) == 0 {
		// 仅本人等场景不产出组织集合，保持 nil 便于调用方判空。 | Scenarios like 'only self' do not produce organization collections, keeping nil for easier null checks by the caller.
		return filter, nil
	}
	filter.OrgIDs = make([]int64, 0, len(orgSet))
	for id := range orgSet {
		filter.OrgIDs = append(filter.OrgIDs, id)
	}
	sort.Slice(filter.OrgIDs, func(i, j int) bool { return filter.OrgIDs[i] < filter.OrgIDs[j] })
	return filter, nil
}
