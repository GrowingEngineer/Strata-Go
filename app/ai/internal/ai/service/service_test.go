package service

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"strata/app/ai/internal/ai/model"
)

func newTestService() *Service {
	return &Service{opts: withDefaults(Options{}), now: time.Now, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func TestPATTokenPatternAndScopes(t *testing.T) {
	token := PATPrefix + "a1b2c3d4_" + strings.Repeat("A", 43)
	match := patTokenPattern.FindStringSubmatch(token)
	if match == nil || match[1] != "a1b2c3d4" {
		t.Fatalf("valid token not matched: %v", match)
	}
	for _, bad := range []string{
		"plat_pat_short",
		PATPrefix + "A1B2C3D4_" + strings.Repeat("A", 43),
		PATPrefix + "a1b2c3d4_" + strings.Repeat("A", 42),
		PATPrefix + "a1b2c3d4_" + strings.Repeat("A", 42) + "+",
	} {
		if patTokenPattern.MatchString(bad) {
			t.Errorf("invalid token accepted: %s", bad)
		}
	}
	scopes, err := normalizePATScopes(nil)
	if err != nil || len(scopes) != 2 || scopes[0] != model.ScopeMCPTools || scopes[1] != model.ScopeToolsRead {
		t.Fatalf("default scopes = %v, err=%v", scopes, err)
	}
	scopes, err = normalizePATScopes([]string{"tools:write", "mcp:tools", "tools:write"})
	if err != nil || len(scopes) != 2 || scopes[0] != model.ScopeMCPTools || scopes[1] != model.ScopeToolsWrite {
		t.Fatalf("custom scopes = %v, err=%v", scopes, err)
	}
	if _, err := normalizePATScopes([]string{"tools:admin"}); err == nil {
		t.Fatal("unknown scope should be rejected")
	}
}

func TestPATCanUseToolAndToolAllowed(t *testing.T) {
	patRead := &model.PAT{Scopes: []string{model.ScopeMCPTools, model.ScopeToolsRead}}
	patWrite := &model.PAT{Scopes: []string{model.ScopeMCPTools, model.ScopeToolsRead, model.ScopeToolsWrite}}
	r0 := &model.Tool{Name: "strata_me", RiskLevel: model.RiskR0}
	r1 := &model.Tool{Name: "strata_create_leave_draft", RiskLevel: model.RiskR1}
	r2 := &model.Tool{Name: "strata_delete_user", RiskLevel: model.RiskR2}
	if !PATCanUseTool(patRead, r0) || PATCanUseTool(patRead, r1) || PATCanUseTool(patWrite, r2) {
		t.Fatal("PAT scope/risk matrix mismatch")
	}
	if !PATCanUseTool(patWrite, r1) {
		t.Fatal("tools:write PAT should use R1 tool")
	}
	adminOnly := &model.Tool{Name: "strata_api_logs", RiskLevel: model.RiskR0, RequiredRoles: []string{"super_admin"}}
	employee := &model.ActorClaims{UserID: 2, Roles: []string{"employee"}}
	admin := &model.ActorClaims{UserID: 1, Roles: []string{"super_admin"}}
	if ToolAllowed(adminOnly, employee) {
		t.Fatal("employee should not see admin-only tool")
	}
	if !ToolAllowed(adminOnly, admin) {
		t.Fatal("admin should see admin-only tool")
	}
}

func TestParseToolArgs(t *testing.T) {
	tool := &model.Tool{Name: "demo", InputSchema: json.RawMessage(`{"type":"object","properties":{"page":{"type":"integer","minimum":1}},"required":["page"]}`)}
	parsed, err := ParseToolArgs(tool, json.RawMessage(`{"page":2}`))
	if err != nil || parsed.Args["page"].(json.Number).String() != "2" {
		t.Fatalf("valid args rejected: %v", err)
	}
	if _, err := ParseToolArgs(tool, json.RawMessage(`{"page":0}`)); err == nil {
		t.Fatal("out-of-range args should be rejected")
	}
	if _, err := ParseToolArgs(tool, json.RawMessage(`{"page":1,"extra":true}`)); err == nil {
		t.Fatal("unknown property should be rejected")
	}
}

func TestRedactAndLimitOutcome(t *testing.T) {
	svc := newTestService()
	svc.opts.ToolResultMaxBytes = 128
	value := map[string]any{
		"user":    map[string]any{"password": "pw", "accessToken": "tok", "name": "alice"},
		"id_card": "110101199001011234",
		"items":   []any{map[string]any{"secret_key": "s3", "ok": "visible"}},
		"big":     strings.Repeat("x", 500),
	}
	structured, text := svc.limitOutcome(value)
	if strings.Contains(text, "pw") || strings.Contains(text, "tok") || strings.Contains(text, "110101199001011234") || strings.Contains(text, "s3") {
		t.Fatalf("sensitive values leaked: %s", text)
	}
	if structured["truncated"] != true {
		t.Fatalf("oversized result should be truncated: %v", structured)
	}
	if !strings.Contains(text, "truncated") {
		t.Fatalf("truncated text should contain marker: %s", text)
	}
	small, text := svc.limitOutcome(map[string]any{"balance": "100.00"})
	if _, ok := small["balance"]; !ok || structured == nil {
		t.Fatalf("small object should pass through: %s", text)
	}
	// 数组/标量结果包装为 {"data": ...} 以满足 structuredContent 必须为对象。 | Array/scalar results are wrapped as {"data": ...} because structuredContent must be an object.
	arr, _ := svc.limitOutcome([]any{1, 2})
	if _, ok := arr["data"]; !ok {
		t.Fatalf("array should be wrapped: %v", arr)
	}
}

func TestRenderPromptAndSummarize(t *testing.T) {
	rendered, err := renderPrompt("Dept={{form.dept}}, Amount={{form.amount}}, Boss={{ var.initiator_id }}, Missing={{form.none}}",
		map[string]any{"dept": "R&D", "amount": 1200.5},
		map[string]any{"initiator_id": int64(7)})
	if err != nil {
		t.Fatalf("renderPrompt failed: %v", err)
	}
	want := "Dept=R&D, Amount=1200.5, Boss=7, Missing="
	if rendered != want {
		t.Fatalf("rendered = %q, want %q", rendered, want)
	}
	if _, err := renderPrompt(strings.Repeat("a", 4001), nil, nil); err == nil {
		t.Fatal("overlong template should be rejected")
	}
	summary := summarizeAction(&model.Tool{Name: "strata_create_leave_draft"}, map[string]any{"start_time": "2027-01-10T09:00:00+08:00", "end_time": "2027-01-12T18:00:00+08:00"})
	if summary != "Create leave draft 2027-01-10T09:00:00+08:00 to 2027-01-12T18:00:00+08:00" {
		t.Fatalf("unexpected summary: %s", summary)
	}
}

func TestMCPProtocolBasics(t *testing.T) {
	svc := newTestService()
	principal := &PATPrincipal{
		PAT:    &model.PAT{ID: 1, Scopes: []string{model.ScopeMCPTools, model.ScopeToolsRead}},
		Claims: &model.ActorClaims{UserID: 1, Username: "admin", Roles: []string{"super_admin"}, Status: 1},
	}

	status, body := svc.HandleMCP(context.Background(), principal, []byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`), "")
	if status != 200 || !strings.Contains(string(body), `"protocolVersion":"2025-06-18"`) {
		t.Fatalf("initialize response = %d %s", status, body)
	}
	// 客户端版本不受支持时回落到服务端默认版本。 | Unsupported client version falls back to the server default.
	_, body = svc.HandleMCP(context.Background(), principal, []byte(`{"jsonrpc":"2.0","id":"a","method":"initialize","params":{"protocolVersion":"1999-01-01"}}`), "")
	if !strings.Contains(string(body), `"protocolVersion":"2025-06-18"`) || !strings.Contains(string(body), `"id":"a"`) {
		t.Fatalf("initialize fallback response = %s", body)
	}
	status, body = svc.HandleMCP(context.Background(), principal, []byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}`), "")
	if status != 202 || len(body) != 0 {
		t.Fatalf("notification should return 202 without body, got %d %s", status, body)
	}
	_, body = svc.HandleMCP(context.Background(), principal, []byte(`{"jsonrpc":"2.0","id":2,"method":"ping"}`), "")
	if !strings.Contains(string(body), `"result":{}`) {
		t.Fatalf("ping response = %s", body)
	}
	_, body = svc.HandleMCP(context.Background(), principal, []byte(`{"jsonrpc":"2.0","id":3,"method":"unknown/method"}`), "")
	if !strings.Contains(string(body), `-32601`) {
		t.Fatalf("unknown method response = %s", body)
	}
	_, body = svc.HandleMCP(context.Background(), principal, []byte(`{bad json`), "")
	if !strings.Contains(string(body), `-32700`) {
		t.Fatalf("parse error response = %s", body)
	}
	_, body = svc.HandleMCP(context.Background(), principal, []byte(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{}}`), "")
	if !strings.Contains(string(body), `-32602`) {
		t.Fatalf("invalid params response = %s", body)
	}
}
