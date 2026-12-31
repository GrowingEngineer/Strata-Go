package authx

import "context"

// OrgFilter 是数据权限下推产出的组织过滤条件。 | OrgFilter is an organizational filter condition that pushes data permissions down to the output.
// 仓储层据此拼接 o.id IN (...) 或 o.path LIKE '...' 条件。 | The storage layer concatenates o.id IN (...) or o.path LIKE '...' condition.
type OrgFilter struct {
	Scope     DataScope
	CompanyID int64
	OrgIDs    []int64
	OrgPath   string
}

// IsAll 判断是否全租户可见，无需附加组织条件。 | IsAll determines if visible to all tenants without additional organization conditions.
func (f OrgFilter) IsAll() bool { return f.Scope == ScopeAll }

// ScopeResolver 是数据权限解析器骨架。P1 由 IAM 按闭包表实现： | ScopeResolver is the skeleton for data permission resolver. P1 implemented by IAM based on closure table:
// 组织负责人取 SELF_AND_SUB，部门成员取 DEPT_AND_SUB，普通员工取 SELF。 | The head of the organization takes SELF_AND_SUB, department members take DEPT_AND_SUB, and ordinary employees take SELF.
type ScopeResolver interface {
	Resolve(ctx context.Context, claims *Claims) (OrgFilter, error)
}

// ScopeResolverFunc 便于以函数适配接口。 | ScopeResolverFunc facilitates functional adaptation of interfaces.
type ScopeResolverFunc func(ctx context.Context, claims *Claims) (OrgFilter, error)

// Resolve 实现 ScopeResolver。 | Resolve implements ScopeResolver.
func (f ScopeResolverFunc) Resolve(ctx context.Context, claims *Claims) (OrgFilter, error) {
	return f(ctx, claims)
}
