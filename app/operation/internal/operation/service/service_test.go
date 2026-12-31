package service

import (
	"encoding/json"
	"testing"

	"platform/app/operation/internal/operation/model"
	"platform/pkg/authx"
)

// TestMapWorkflowStatus 校验流程终态到合同状态的映射口径。 | TestMapWorkflowStatus Validate the mapping of workflow final states to contract status.
func TestMapWorkflowStatus(t *testing.T) {
	cases := map[string]string{
		"APPROVED":  model.ContractStatusApproved,
		"REJECTED":  model.ContractStatusRejected,
		"CANCELED":  model.ContractStatusCanceled,
		"WITHDRAWN": model.ContractStatusCanceled,
		"RUNNING":   "",
		"":          "",
		"WEIRD":     "",
	}
	for raw, want := range cases {
		if got := mapWorkflowStatus(raw); got != want {
			t.Fatalf("mapWorkflowStatus(%q)=%q, 期望 %q", raw, got, want)
		}
	}
}

// TestValidSource 校验经营数据来源白名单。 | TestValidSource verifies the whitelist of business data sources.
func TestValidSource(t *testing.T) {
	for _, ok := range []string{model.SourceManual, model.SourceImport, model.SourceEvent} {
		if !validSource(ok) {
			t.Fatalf("%s 应为合法来源", ok)
		}
	}
	if validSource("CRAWLER") {
		t.Fatal("未登记来源应被拒绝")
	}
}

// TestNormalizeDim 校验维度 JSON 归一化。 | TestNormalizeDim Validate dimension JSON normalization.
func TestNormalizeDim(t *testing.T) {
	if got := normalizeDim(nil); got != nil {
		t.Fatalf("空维度应返回 nil, 实际 %s", string(got))
	}
	if got := normalizeDim(json.RawMessage("   ")); got != nil {
		t.Fatalf("空白维度应返回 nil, 实际 %s", string(got))
	}
	got := normalizeDim(json.RawMessage(`{"region":"north"}`))
	var decoded map[string]string
	if err := json.Unmarshal(got, &decoded); err != nil {
		t.Fatalf("维度解析失败: %v", err)
	}
	if decoded["region"] != "north" {
		t.Fatalf("维度内容错误: %s", string(got))
	}
	if normalizeDim(json.RawMessage("{bad json")) != nil {
		t.Fatal("非法维度应被丢弃")
	}
}

// TestVisibleOrgOnly 校验数据权限过滤判定。 | TestVisibleOrgOnly checks data permission filtering determination.
func TestVisibleOrgOnly(t *testing.T) {
	if !visibleOrgOnly(authx.OrgFilter{Scope: authx.ScopeAll}, 0) {
		t.Fatal("全租户可见时不应过滤")
	}
	limited := authx.OrgFilter{Scope: authx.ScopeDeptAndSub, OrgIDs: []int64{9}}
	if !visibleOrgOnly(limited, 9) {
		t.Fatal("组织命中时应放行")
	}
	if visibleOrgOnly(limited, 10) {
		t.Fatal("组织不命中时应拦截")
	}
}
