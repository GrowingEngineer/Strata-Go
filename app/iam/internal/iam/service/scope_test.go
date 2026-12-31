package service

import (
	"errors"
	"reflect"
	"testing"

	"platform/app/iam/internal/iam/model"
	"platform/pkg/authx"
)

// fakeSubtree 模拟闭包表子树展开：含自身与直接下级。 | fakeSubtree simulates the closure table subtree expansion: includes itself and direct subordinates.
func fakeSubtree(tree map[int64][]int64) func(int64) ([]int64, error) {
	return func(root int64) ([]int64, error) {
		ids, ok := tree[root]
		if !ok {
			return nil, errors.New("组织不存在")
		}
		return ids, nil
	}
}

// 组织子树场景：DEPT_AND_SUB 应展开为「自身 + 下级」。 | Organizational subtree scenario: DEPT_AND_SUB should expand to 'self   subordinates'.
func TestBuildOrgFilterDeptAndSub(t *testing.T) {
	tree := map[int64][]int64{
		100: {100, 101, 102},
		101: {101},
		102: {102},
	}
	scopes := []model.DataScope{{ID: 1, RoleID: 10, ScopeType: "DEPT_AND_SUB"}}
	filter, err := BuildOrgFilter(1, 100, "/1/", scopes, fakeSubtree(tree))
	if err != nil {
		t.Fatalf("解析数据权限失败: %v", err)
	}
	if filter.Scope != authx.ScopeDeptAndSub {
		t.Fatalf("期望 DEPT_AND_SUB，实际 %s", filter.Scope)
	}
	want := []int64{100, 101, 102}
	if !reflect.DeepEqual(filter.OrgIDs, want) {
		t.Fatalf("期望组织范围 %v，实际 %v", want, filter.OrgIDs)
	}
	if filter.CompanyID != 1 || filter.OrgPath != "/1/" {
		t.Fatalf("公司或路径未正确填充: %+v", filter)
	}
}

// SELF 场景：仅本人，不产出组织范围。 | SELF Scenario: Only oneself, does not produce organizational scope.
func TestBuildOrgFilterSelf(t *testing.T) {
	scopes := []model.DataScope{{ID: 2, RoleID: 11, ScopeType: "SELF"}}
	filter, err := BuildOrgFilter(1, 100, "/1/", scopes, fakeSubtree(map[int64][]int64{100: {100}}))
	if err != nil {
		t.Fatalf("解析数据权限失败: %v", err)
	}
	if filter.Scope != authx.ScopeSelf {
		t.Fatalf("期望 SELF，实际 %s", filter.Scope)
	}
	if len(filter.OrgIDs) != 0 {
		t.Fatalf("SELF 不应产出组织范围，实际 %v", filter.OrgIDs)
	}
}

// 多角色合并：ALL 覆盖其它更窄范围。 | Multi-role merge: ALL covers a narrower area.
func TestBuildOrgFilterAllWins(t *testing.T) {
	scopes := []model.DataScope{
		{ID: 3, RoleID: 12, ScopeType: "SELF"},
		{ID: 4, RoleID: 13, ScopeType: "ALL"},
		{ID: 5, RoleID: 14, ScopeType: "DEPT_AND_SUB"},
	}
	filter, err := BuildOrgFilter(1, 100, "/1/", scopes, fakeSubtree(map[int64][]int64{100: {100}}))
	if err != nil {
		t.Fatalf("解析数据权限失败: %v", err)
	}
	if filter.Scope != authx.ScopeAll {
		t.Fatalf("期望 ALL，实际 %s", filter.Scope)
	}
	if len(filter.OrgIDs) != 0 {
		t.Fatalf("ALL 不应产出组织范围，实际 %v", filter.OrgIDs)
	}
}

// 无权限配置时按最小权限：SELF。 | When there is no permission configuration, default to minimal permission: SELF.
func TestBuildOrgFilterNoScope(t *testing.T) {
	filter, err := BuildOrgFilter(1, 100, "/1/", nil, fakeSubtree(map[int64][]int64{100: {100}}))
	if err != nil {
		t.Fatalf("解析数据权限失败: %v", err)
	}
	if filter.Scope != authx.ScopeSelf {
		t.Fatalf("期望 SELF，实际 %s", filter.Scope)
	}
}

// CUSTOM 场景：按配置的组织各自展开子树后取并集。 | CUSTOM scenario: After expanding each organization’s subtree according to the configuration, take the union.
func TestBuildOrgFilterCustom(t *testing.T) {
	tree := map[int64][]int64{
		200: {200, 201},
		201: {201},
		300: {300},
	}
	scopes := []model.DataScope{{ID: 6, RoleID: 15, ScopeType: "CUSTOM", OrgIDs: []int64{200, 300}}}
	filter, err := BuildOrgFilter(1, 100, "/1/", scopes, fakeSubtree(tree))
	if err != nil {
		t.Fatalf("解析数据权限失败: %v", err)
	}
	want := []int64{200, 201, 300}
	if !reflect.DeepEqual(filter.OrgIDs, want) {
		t.Fatalf("期望组织范围 %v，实际 %v", want, filter.OrgIDs)
	}
}

// 用户无归属组织时，DEPT_AND_SUB 退化为 SELF，避免越权。 | When a user does not belong to any organization, DEPT_AND_SUB degrades to SELF to prevent overreach.
func TestBuildOrgFilterNoOrgFallsBackToSelf(t *testing.T) {
	scopes := []model.DataScope{{ID: 7, RoleID: 16, ScopeType: "DEPT_AND_SUB"}}
	filter, err := BuildOrgFilter(1, 0, "", scopes, fakeSubtree(map[int64][]int64{}))
	if err != nil {
		t.Fatalf("解析数据权限失败: %v", err)
	}
	if filter.Scope != authx.ScopeSelf {
		t.Fatalf("期望 SELF，实际 %s", filter.Scope)
	}
}
