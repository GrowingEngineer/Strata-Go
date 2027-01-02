package service

import (
	"encoding/json"
	"strings"
	"testing"

	"strata/app/workflow/internal/workflow/model"
)

const sampleAIConfig = `{
	"task_type": "risk_assess",
	"model": "qwen2.5-32b-instruct",
	"prompt_template": "Assess amount={{form.amount}}, initiator={{var.initiator_id}}",
	"output_schema": {
		"type": "object",
		"properties": {
			"level": {"type": "string", "enum": ["LOW", "MEDIUM", "HIGH"]},
			"summary": {"type": "string", "maxLength": 200}
		},
		"required": ["level", "summary"]
	},
	"result_var": "ai_risk",
	"tools": [],
	"max_tool_steps": 0,
	"timeout_seconds": 30,
	"fail_open": true
}`

func TestValidateAIConfigAcceptsSample(t *testing.T) {
	cfg, err := validateAIConfig("ai_risk", json.RawMessage(sampleAIConfig), []string{"qwen2.5-32b-instruct"})
	if err != nil {
		t.Fatalf("sample config rejected: %v", err)
	}
	if cfg.ResultVar != "ai_risk" || cfg.TimeoutSeconds != 30 || !cfg.FailOpen || cfg.TaskType != "risk_assess" {
		t.Fatalf("unexpected normalized config: %+v", cfg)
	}
}

func TestValidateAIConfigDefaults(t *testing.T) {
	raw := `{"task_type":"summary","prompt_template":"Summarize {{form.title}}","output_schema":{"type":"object","properties":{"summary":{"type":"string"}}}}`
	cfg, err := validateAIConfig("gen_summary", json.RawMessage(raw), nil)
	if err != nil {
		t.Fatalf("minimal config rejected: %v", err)
	}
	if cfg.ResultVar != "ai_gen_summary" || cfg.TimeoutSeconds != 30 || !cfg.FailOpen {
		t.Fatalf("defaults not applied: %+v", cfg)
	}
	failOpenFalse := `{"task_type":"summary","prompt_template":"x","output_schema":{"type":"object","properties":{}},"fail_open":false}`
	cfg, err = validateAIConfig("n1", json.RawMessage(failOpenFalse), nil)
	if err != nil || cfg.FailOpen {
		t.Fatalf("fail_open=false should be preserved: %+v err=%v", cfg, err)
	}
}

func TestValidateAIConfigRejectsInvalid(t *testing.T) {
	cases := map[string]string{
		"bad task_type":        `{"task_type":"chat","prompt_template":"x","output_schema":{"type":"object","properties":{}}}`,
		"model not allowed":    `{"task_type":"summary","model":"other-model","prompt_template":"x","output_schema":{"type":"object","properties":{}}}`,
		"empty prompt":         `{"task_type":"summary","prompt_template":"  ","output_schema":{"type":"object","properties":{}}}`,
		"bad placeholder":      `{"task_type":"summary","prompt_template":"{{form.amount + 1}}","output_schema":{"type":"object","properties":{}}}`,
		"unclosed placeholder": `{"task_type":"summary","prompt_template":"{{form.amount","output_schema":{"type":"object","properties":{}}}`,
		"missing schema":       `{"task_type":"summary","prompt_template":"x"}`,
		"schema unknown kw":    `{"task_type":"summary","prompt_template":"x","output_schema":{"type":"object","additionalProperties":false}}`,
		"schema depth":         `{"task_type":"summary","prompt_template":"x","output_schema":{"type":"object","properties":{"a":{"type":"object","properties":{"b":{"type":"object","properties":{"c":{"type":"object","properties":{"d":{"type":"string"}}}}}}}}}}`,
		"bad result_var":       `{"task_type":"summary","prompt_template":"x","output_schema":{"type":"object","properties":{}},"result_var":"A"} `,
		"tools on non-agent":   `{"task_type":"summary","prompt_template":"x","output_schema":{"type":"object","properties":{}},"tools":["strata_me"],"max_tool_steps":1}`,
		"steps without tools":  `{"task_type":"agent","prompt_template":"x","output_schema":{"type":"object","properties":{}},"max_tool_steps":2}`,
		"steps over limit":     `{"task_type":"agent","prompt_template":"x","output_schema":{"type":"object","properties":{}},"tools":["strata_me"],"max_tool_steps":6}`,
		"timeout too small":    `{"task_type":"summary","prompt_template":"x","output_schema":{"type":"object","properties":{}},"timeout_seconds":2}`,
		"timeout too large":    `{"task_type":"summary","prompt_template":"x","output_schema":{"type":"object","properties":{}},"timeout_seconds":121}`,
	}
	for name, raw := range cases {
		if _, err := validateAIConfig("n1", json.RawMessage(raw), []string{"qwen2.5-32b-instruct"}); err == nil {
			t.Errorf("%s: expected rejection", name)
		}
	}
}

func TestValidatePromptTemplateAndRestrictedSchema(t *testing.T) {
	if err := validatePromptTemplate("Hello {{form.name}} {{ var.key }}"); err != nil {
		t.Fatalf("valid template rejected: %v", err)
	}
	for _, bad := range []string{"{{form.x}} {{form.x + 1}}", "{{var}}", "{{ x }}", "a }} b"} {
		if err := validatePromptTemplate(bad); err == nil {
			t.Errorf("template should be rejected: %s", bad)
		}
	}
	if err := validateRestrictedSchema([]byte(`{"type":"array","items":{"type":"string","format":"date"},"maxItems":3}`)); err != nil {
		t.Fatalf("valid schema rejected: %v", err)
	}
}

func TestValidateConditionSupportsNestedAIFields(t *testing.T) {
	allowed := map[string]struct{}{"ai_risk": {}}
	if err := ValidateCondition(`ai_risk.level == "HIGH"`, allowed); err != nil {
		t.Fatalf("nested member access should be allowed: %v", err)
	}
	if err := ValidateCondition(`unknown.level == "HIGH"`, allowed); err == nil {
		t.Fatal("unknown root variable should still be rejected")
	}
	if err := ValidateCondition(`len(ai_risk.summary) > 0`, allowed); err != nil {
		t.Fatalf("function call with nested member should be allowed: %v", err)
	}
}

func TestAIDefaultsKeepConditionsEvaluableAfterFailOpen(t *testing.T) {
	raw := json.RawMessage(sampleAIConfig)
	g := &flowGraph{nodes: []model.ProcessNode{{
		NodeKey:  "ai_risk",
		NodeType: model.NodeTypeAI,
		AIConfig: raw,
	}}}
	env := map[string]any{}
	applyAIDefaults(g, env)
	v, ok := env["ai_risk"].(map[string]any)
	if !ok {
		t.Fatalf("ai_risk default should be an object, got %T", env["ai_risk"])
	}
	if v["level"] != "" || v["summary"] != "" {
		t.Fatalf("unexpected defaults: %v", v)
	}
	matched, err := EvalCondition(t.Context(), `ai_risk.level == "HIGH"`, env)
	if err != nil || matched {
		t.Fatalf("condition with default var should evaluate false, matched=%v err=%v", matched, err)
	}
	// 已有结果时不覆盖默认值。 | Do not overwrite existing results.
	env["ai_risk"] = map[string]any{"level": "HIGH"}
	applyAIDefaults(g, env)
	matched, err = EvalCondition(t.Context(), `ai_risk.level == "HIGH"`, env)
	if err != nil || !matched {
		t.Fatalf("condition with real result should match, matched=%v err=%v", matched, err)
	}
}

func TestSchemaDefaultNested(t *testing.T) {
	def := schemaDefault(json.RawMessage(`{"type":"object","properties":{"details":{"type":"object","properties":{"score":{"type":"number"}}},"tags":{"type":"array","items":{"type":"string"}}}}`))
	m := def.(map[string]any)
	details := m["details"].(map[string]any)
	if details["score"] != int64(0) {
		t.Fatalf("nested number default = %v", details["score"])
	}
	if _, ok := m["tags"].([]any); !ok {
		t.Fatalf("array default should be []any, got %T", m["tags"])
	}
}

func TestAdvancePayloadModelTopics(t *testing.T) {
	if !strings.HasSuffix(model.TopicAIWorkflowRequest, ".ai.workflow.request.v1") {
		t.Fatalf("unexpected AI topic: %s", model.TopicAIWorkflowRequest)
	}
}
