package service

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"platform/app/workflow/internal/workflow/model"
	"platform/pkg/authx"
	"platform/pkg/dbx"
)

// newClaims 构造测试用登录信息。 | newClaims constructs test login information.
func newClaims(companyID, orgID int64, orgPath string) *authx.Claims {
	return &authx.Claims{UserID: 9001, CompanyID: companyID, OrgID: orgID, OrgPath: orgPath}
}

// fakeScopeSource 是 DataScopeResolver 的桩数据源，不依赖真实数据库。 | fakeScopeSource is a stub data source for DataScopeResolver that does not depend on a real database.
type fakeScopeSource struct {
	scopes  []model.DataScope
	tree    map[int64][]int64
	err     error
	treeErr error
}

func (f *fakeScopeSource) ListDataScopesByUser(_ context.Context, _ dbx.Querier, _, _ int64) ([]model.DataScope, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.scopes, nil
}

func (f *fakeScopeSource) ListSubtreeIDs(_ context.Context, _ dbx.Querier, rootID int64) ([]int64, error) {
	if f.treeErr != nil {
		return nil, f.treeErr
	}
	return f.tree[rootID], nil
}

func TestBuildOrgFilter(t *testing.T) {
	subtree := func(root int64) ([]int64, error) {
		tree := map[int64][]int64{
			10: {10, 11, 12},
			30: {30, 31},
		}
		return tree[root], nil
	}

	cases := []struct {
		name      string
		companyID int64
		orgID     int64
		orgPath   string
		scopes    []model.DataScope
		wantScope authx.DataScope
		wantOrgs  []int64
	}{
		{
			name:      "ALL 不追加组织条件",
			companyID: 1,
			orgID:     10,
			orgPath:   "/1/10",
			scopes:    []model.DataScope{{ScopeType: "ALL"}},
			wantScope: authx.ScopeAll,
			wantOrgs:  nil,
		},
		{
			name:      "COMPANY 不追加组织条件",
			companyID: 1,
			orgID:     10,
			scopes:    []model.DataScope{{ScopeType: "COMPANY"}},
			wantScope: authx.ScopeCompany,
			wantOrgs:  nil,
		},
		{
			name:      "DEPT_AND_SUB 展开本部门子树",
			companyID: 1,
			orgID:     10,
			orgPath:   "/1/10",
			scopes:    []model.DataScope{{ScopeType: "DEPT_AND_SUB"}},
			wantScope: authx.ScopeDeptAndSub,
			wantOrgs:  []int64{10, 11, 12},
		},
		{
			name:      "SELF 仅本人不产出组织条件",
			companyID: 1,
			orgID:     10,
			scopes:    []model.DataScope{{ScopeType: "SELF"}},
			wantScope: authx.ScopeSelf,
			wantOrgs:  nil,
		},
		{
			name:      "CUSTOM 展开配置的组织集合",
			companyID: 1,
			orgID:     10,
			scopes:    []model.DataScope{{ScopeType: "CUSTOM", OrgIDs: []int64{10, 30}}},
			wantScope: scopeCustom,
			wantOrgs:  []int64{10, 11, 12, 30, 31},
		},
		{
			name:      "多角色取最宽范围",
			companyID: 1,
			orgID:     10,
			scopes: []model.DataScope{
				{ScopeType: "SELF"},
				{ScopeType: "DEPT_AND_SUB"},
			},
			wantScope: authx.ScopeDeptAndSub,
			wantOrgs:  []int64{10, 11, 12},
		},
		{
			name:      "无权限配置退化为仅本人",
			companyID: 1,
			orgID:     10,
			wantScope: authx.ScopeSelf,
			wantOrgs:  nil,
		},
		{
			name:      "部门范围但用户未归属组织时退化为仅本人",
			companyID: 1,
			orgID:     0,
			scopes:    []model.DataScope{{ScopeType: "DEPT_AND_SUB"}},
			wantScope: authx.ScopeSelf,
			wantOrgs:  nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			filter, err := BuildOrgFilter(tc.companyID, tc.orgID, tc.orgPath, tc.scopes, subtree)
			if err != nil {
				t.Fatalf("BuildOrgFilter 返回错误: %v", err)
			}
			if filter.Scope != tc.wantScope {
				t.Fatalf("Scope 期望 %q，实际 %q", tc.wantScope, filter.Scope)
			}
			if filter.CompanyID != tc.companyID {
				t.Fatalf("CompanyID 期望 %d，实际 %d", tc.companyID, filter.CompanyID)
			}
			if !reflect.DeepEqual(filter.OrgIDs, tc.wantOrgs) {
				t.Fatalf("OrgIDs 期望 %v，实际 %v", tc.wantOrgs, filter.OrgIDs)
			}
		})
	}
}

func TestDataScopeResolverResolve(t *testing.T) {
	src := &fakeScopeSource{
		scopes: []model.DataScope{{ScopeType: "DEPT_AND_SUB"}},
		tree:   map[int64][]int64{10: {10, 11}},
	}
	resolver := NewDataScopeResolver(src)

	filter, err := resolver.Resolve(context.Background(), newClaims(1, 10, "/1/10"))
	if err != nil {
		t.Fatalf("Resolve 返回错误: %v", err)
	}
	if filter.Scope != authx.ScopeDeptAndSub {
		t.Fatalf("Scope 期望 %q，实际 %q", authx.ScopeDeptAndSub, filter.Scope)
	}
	if !reflect.DeepEqual(filter.OrgIDs, []int64{10, 11}) {
		t.Fatalf("OrgIDs 期望 [10 11]，实际 %v", filter.OrgIDs)
	}
}

func TestDataScopeResolverResolveMissingClaims(t *testing.T) {
	resolver := NewDataScopeResolver(&fakeScopeSource{})
	if _, err := resolver.Resolve(context.Background(), nil); err == nil {
		t.Fatal("缺少登录信息时应返回错误")
	}
}

func TestDataScopeResolverResolveQueryError(t *testing.T) {
	resolver := NewDataScopeResolver(&fakeScopeSource{err: errors.New("db down")})
	if _, err := resolver.Resolve(context.Background(), newClaims(1, 10, "/1/10")); err == nil {
		t.Fatal("查询数据权限失败时应返回错误")
	}
}

// TestServiceImplementsScopeResolver 断言 Service 自身满足 authx.ScopeResolver。 | TestServiceImplementsScopeResolver asserts that Service itself satisfies authx. ScopeResolver。
func TestServiceImplementsScopeResolver(t *testing.T) {
	var resolver authx.ScopeResolver = &Service{scope: NewDataScopeResolver(&fakeScopeSource{})}
	filter, err := resolver.Resolve(context.Background(), newClaims(1, 10, "/1/10"))
	if err != nil {
		t.Fatalf("Service.Resolve 返回错误: %v", err)
	}
	if filter.Scope == "" {
		t.Fatal("Service.Resolve 应返回有效的数据权限范围")
	}
}
