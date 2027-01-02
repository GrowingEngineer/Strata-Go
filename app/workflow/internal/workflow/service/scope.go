package service

import (
	"context"

	"strata/app/workflow/internal/workflow/model"
	"strata/pkg/authx"
	"strata/pkg/datascope"
	"strata/pkg/dbx"
	"strata/pkg/errcode"
)

// scopeCustom 是自定义组织范围常量，保留以兼容既有调用方与测试。 | scopeCustom is a custom organization-wide constant reserved to accommodate existing callers and tests.
const scopeCustom authx.DataScope = datascope.ScopeCustom

// ScopeSource 是数据权限解析所需的只读数据源契约。 | ScopeSource is a read-only data source contract required for data permission resolution.
// 具体实现位于 repo 层，只读访问 strata_iam 的角色数据权限与组织闭包。 | The specific implementation resides in the repo layer, accessing role and organization data permissions of strata_iam in read-only mode.
type ScopeSource interface {
	ListDataScopesByUser(ctx context.Context, q dbx.Querier, tenantID, userID int64) ([]model.DataScope, error)
	ListSubtreeIDs(ctx context.Context, q dbx.Querier, rootID int64) ([]int64, error)
}

// DataScopeResolver 是流程中心的数据权限解析器。 | DataScopeResolver is the data permission resolver for the process center.
//
// 自第三批起，通用能力已抽取到 pkg/datascope，本类型只做「model.DataScope → datascope.Scope」适配， | From the third batch onward, general capabilities have been extracted from pkg/datascope; this type only performs "model. DataScope → datascope. Scope" adaptation,
// 具体解析（ALL/COMPANY/DEPT_AND_SUB/SELF_AND_SUB/SELF/CUSTOM 与组织闭包展开）全部复用公共实现， | Specific parses (ALL/COMPANY/DEPT_AND_SUB/SELF_AND_SUB/SELF/CUSTOM and organizational closure expansion) fully reuse public implementations,
// 以保证 oa / finance / operation 等业务服务与流程中心口径完全一致。 | This ensures alignment of business services such as oa/finance/operation with the process center.
type DataScopeResolver struct {
	src ScopeSource
}

// NewDataScopeResolver 创建数据权限解析器。 | NewDataScopeResolver creates a data permission resolver.
func NewDataScopeResolver(src ScopeSource) *DataScopeResolver {
	return &DataScopeResolver{src: src}
}

// Resolve 按当前登录人的角色数据权限产出组织过滤条件。 | Resolve outputs organizational filter criteria based on the current login's role, data, permissions, and permissions.
func (r *DataScopeResolver) Resolve(ctx context.Context, claims *authx.Claims) (authx.OrgFilter, error) {
	if claims == nil {
		return authx.OrgFilter{}, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	if r == nil || r.src == nil {
		return authx.OrgFilter{}, errcode.New(errcode.CodeInternal, "data scope resolver is not configured")
	}
	scopes, err := r.src.ListDataScopesByUser(ctx, nil, claims.CompanyID, claims.UserID)
	if err != nil {
		return authx.OrgFilter{}, errcode.Newf(errcode.CodeInternal, "failed to query data scope: %v", err.Error())
	}
	return BuildOrgFilter(claims.CompanyID, claims.OrgID, claims.OrgPath, scopes,
		func(rootID int64) ([]int64, error) {
			return r.src.ListSubtreeIDs(ctx, nil, rootID)
		})
}

// BuildOrgFilter 依据角色数据权限配置计算组织过滤条件，行为与 pkg/datascope.BuildFilter 完全一致。 | BuildOrgFilter calculates organizational filter conditions based on role data permission configuration, and behaves exactly the same as pkg/datascope. BuildFilter.
func BuildOrgFilter(
	companyID int64,
	orgID int64,
	orgPath string,
	scopes []model.DataScope,
	subtree func(rootID int64) ([]int64, error),
) (authx.OrgFilter, error) {
	converted := make([]datascope.Scope, 0, len(scopes))
	for _, item := range scopes {
		converted = append(converted, datascope.Scope{
			ID:        item.ID,
			TenantID:  item.TenantID,
			RoleID:    item.RoleID,
			ScopeType: item.ScopeType,
			OrgIDs:    item.OrgIDs,
		})
	}
	return datascope.BuildFilter(companyID, orgID, orgPath, converted, subtree)
}
