package service

import "testing"

// TestMapWorkflowStatus 校验 workflow 状态到财务单据状态的映射口径。 | TestMapWorkflowStatus verifies the mapping criteria from workflow status to financial document status.
func TestMapWorkflowStatus(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"审批通过", "APPROVED", "APPROVED"},
		{"小写通过", "approved", "APPROVED"},
		{"带空格通过", "  APPROVED  ", "APPROVED"},
		{"审批驳回", "REJECTED", "REJECTED"},
		{"撤销", "CANCELED", "CANCELED"},
		{"撤回兼容", "WITHDRAWN", "CANCELED"},
		{"进行中不落库", "RUNNING", ""},
		{"空值不落库", "", ""},
		{"未知状态不落库", "SUSPENDED", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := mapWorkflowStatus(tc.in); got != tc.want {
				t.Fatalf("mapWorkflowStatus(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// TestPollerTokenWithoutSecret 校验未配置 JWT 密钥时轮询令牌签发被拒绝，避免静默发出非法请求。 | TestPollerTokenWithoutSecret verifies that the polling token issuance is rejected when the JWT key is not configured, preventing silent issuance of illegal requests.
func TestPollerTokenWithoutSecret(t *testing.T) {
	s := &Service{}
	if _, err := s.pollerToken(1); err == nil {
		t.Fatalf("未配置鉴权器时 pollerToken() 应返回错误")
	}
}

// TestSyncOneSkipNonPositiveInstID 校验无效流程实例 ID 直接跳过，不发起下游调用。 | TestSyncOneSkipNonPositiveInstID directly skips invalid process instance IDs without initiating downstream calls.
func TestSyncOneSkipNonPositiveInstID(t *testing.T) {
	s := &Service{}
	updated, err := s.syncOne(nil, 1, "EXPENSE", "EX0001", 0)
	if err != nil || updated {
		t.Fatalf("syncOne(instID=0) = (%v,%v), want (false,nil)", updated, err)
	}
}
