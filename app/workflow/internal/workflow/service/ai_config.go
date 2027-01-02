package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"

	"strata/pkg/errcode"
)

// AI 节点任务类型取值。 | Allowed AI node task types.
var aiTaskTypes = map[string]struct{}{
	"summary": {}, "classify": {}, "extract": {}, "risk_assess": {}, "draft": {}, "agent": {},
}

// resultVarPattern 是 AI 结果变量名的正则：小写字母开头，后接 1-47 位小写字母/数字/下划线。 | resultVarPattern is the regex of AI result variable names: starts with a lowercase letter followed by 1-47 lowercase letters/digits/underscores.
var resultVarPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{1,47}$`)

// promptPlaceholderPattern 匹配提示词中的任意 {{...}} 片段。 | promptPlaceholderPattern matches any {{...}} fragment in prompts.
var promptPlaceholderPattern = regexp.MustCompile(`\{\{[^{}]*\}\}`)

// validPromptPlaceholderPattern 匹配合法的 {{form.<field>}} 与 {{var.<key>}} 占位符。 | validPromptPlaceholderPattern matches valid {{form.<field>}} and {{var.<key>}} placeholders.
var validPromptPlaceholderPattern = regexp.MustCompile(`^\{\{\s*(form|var)\.[A-Za-z0-9_]+\s*\}\}$`)

// AIConfig 是 AI 节点 ai_config 的解析结构。 | AIConfig is the parsed structure of an AI node's ai_config.
type AIConfig struct {
	TaskType       string          `json:"task_type"`
	Model          string          `json:"model,omitempty"`
	PromptTemplate string          `json:"prompt_template"`
	OutputSchema   json.RawMessage `json:"output_schema,omitempty"`
	ResultVar      string          `json:"result_var,omitempty"`
	Tools          []string        `json:"tools,omitempty"`
	MaxToolSteps   int             `json:"max_tool_steps"`
	TimeoutSeconds int             `json:"timeout_seconds"`
	FailOpen       *bool           `json:"fail_open,omitempty"`
}

// aiConfigView 是补齐默认值后的 AI 配置视图，用于校验返回值与内部接口输出。 | aiConfigView is the AI config view with defaults filled, used as validation result and internal API output.
type aiConfigView struct {
	TaskType       string          `json:"task_type"`
	Model          string          `json:"model,omitempty"`
	PromptTemplate string          `json:"prompt_template"`
	OutputSchema   json.RawMessage `json:"output_schema,omitempty"`
	ResultVar      string          `json:"result_var"`
	Tools          []string        `json:"tools,omitempty"`
	MaxToolSteps   int             `json:"max_tool_steps"`
	TimeoutSeconds int             `json:"timeout_seconds"`
	FailOpen       bool            `json:"fail_open"`
}

// FailOpenEnabled 返回生效的 fail_open 取值（缺省 true）。 | FailOpenEnabled returns the effective fail_open value (default true).
func (c *AIConfig) FailOpenEnabled() bool {
	return c.FailOpen == nil || *c.FailOpen
}

// EffectiveResultVar 返回生效的结果变量名：未配置时默认为 ai_<node_key>。 | EffectiveResultVar returns the effective result variable name: defaults to ai_<node_key> when omitted.
func (c *AIConfig) EffectiveResultVar(nodeKey string) string {
	if v := strings.TrimSpace(c.ResultVar); v != "" {
		return v
	}
	return "ai_" + nodeKey
}

// parseAIConfig 解析节点上的 ai_config JSON。 | parseAIConfig parses the ai_config JSON stored on a node.
func parseAIConfig(raw json.RawMessage) (*AIConfig, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return nil, errors.New("ai_config cannot be empty")
	}
	if trimmed[0] != '{' {
		return nil, errors.New("ai_config must be a JSON object")
	}
	var cfg AIConfig
	if err := json.Unmarshal(trimmed, &cfg); err != nil {
		return nil, fmt.Errorf("failed to parse ai_config: %v", err)
	}
	return &cfg, nil
}

// validateAIConfig 校验 AI 节点配置的全部字段规则，并返回补齐默认值后的视图。 | validateAIConfig validates all field rules of an AI node config and returns the view with defaults filled.
func validateAIConfig(nodeKey string, raw json.RawMessage, allowedModels []string) (*aiConfigView, error) {
	cfg, err := parseAIConfig(raw)
	if err != nil {
		return nil, errcode.Newf(errcode.CodeInvalidArgument, "node %s: %s", nodeKey, err.Error())
	}
	taskType := strings.TrimSpace(cfg.TaskType)
	if _, ok := aiTaskTypes[taskType]; !ok {
		return nil, errcode.Newf(errcode.CodeInvalidArgument,
			"invalid ai_config.task_type for node %s (allowed: summary/classify/extract/risk_assess/draft/agent)", nodeKey)
	}

	modelName := strings.TrimSpace(cfg.Model)
	if len([]rune(modelName)) > 64 {
		return nil, errcode.Newf(errcode.CodeInvalidArgument, "ai_config.model of node %s must not exceed 64 characters", nodeKey)
	}
	if modelName != "" && len(allowedModels) > 0 && !stringInSlice(allowedModels, modelName) {
		return nil, errcode.Newf(errcode.CodeInvalidArgument,
			"node %s: ai_config.model %q is not in the AI_VLLM_ALLOWED_MODELS allowlist", nodeKey, modelName)
	}

	prompt := cfg.PromptTemplate
	if strings.TrimSpace(prompt) == "" {
		return nil, errcode.Newf(errcode.CodeInvalidArgument, "ai_config.prompt_template of node %s cannot be empty", nodeKey)
	}
	if len([]rune(prompt)) > 4000 {
		return nil, errcode.Newf(errcode.CodeInvalidArgument, "ai_config.prompt_template of node %s must not exceed 4000 characters", nodeKey)
	}
	if err := validatePromptTemplate(prompt); err != nil {
		return nil, errcode.Newf(errcode.CodeInvalidArgument, "invalid ai_config.prompt_template for node %s: %v", nodeKey, err)
	}

	outputSchema := bytes.TrimSpace(cfg.OutputSchema)
	if len(outputSchema) == 0 || string(outputSchema) == "null" {
		return nil, errcode.Newf(errcode.CodeInvalidArgument, "ai_config.output_schema of node %s cannot be empty", nodeKey)
	}
	if err := validateRestrictedSchema(outputSchema); err != nil {
		return nil, errcode.Newf(errcode.CodeInvalidArgument, "invalid ai_config.output_schema for node %s: %v", nodeKey, err)
	}

	resultVar := cfg.EffectiveResultVar(nodeKey)
	if !resultVarPattern.MatchString(resultVar) {
		return nil, errcode.Newf(errcode.CodeInvalidArgument,
			"node %s: ai_config.result_var %q is invalid (must match [a-z][a-z0-9_]{1,47})", nodeKey, resultVar)
	}

	tools := make([]string, 0, len(cfg.Tools))
	seenTools := make(map[string]struct{}, len(cfg.Tools))
	for _, rawName := range cfg.Tools {
		name := strings.TrimSpace(rawName)
		if name == "" {
			return nil, errcode.Newf(errcode.CodeInvalidArgument, "ai_config.tools of node %s cannot contain empty tool names", nodeKey)
		}
		if len([]rune(name)) > 64 {
			return nil, errcode.Newf(errcode.CodeInvalidArgument, "node %s: tool name %q must not exceed 64 characters", nodeKey, name)
		}
		if _, dup := seenTools[name]; dup {
			continue
		}
		seenTools[name] = struct{}{}
		tools = append(tools, name)
	}
	if len(tools) > 0 && taskType != "agent" {
		return nil, errcode.Newf(errcode.CodeInvalidArgument, "node %s can only configure ai_config.tools when task_type=agent", nodeKey)
	}

	if cfg.MaxToolSteps < 0 || cfg.MaxToolSteps > 5 {
		return nil, errcode.Newf(errcode.CodeInvalidArgument, "ai_config.max_tool_steps of node %s must be between 0 and 5", nodeKey)
	}
	if len(tools) == 0 && cfg.MaxToolSteps != 0 {
		return nil, errcode.Newf(errcode.CodeInvalidArgument, "max_tool_steps must be 0 when node %s has no ai_config.tools configured", nodeKey)
	}

	timeout := cfg.TimeoutSeconds
	if timeout == 0 {
		timeout = 30
	}
	if timeout < 5 || timeout > 120 {
		return nil, errcode.Newf(errcode.CodeInvalidArgument, "ai_config.timeout_seconds of node %s must be between 5 and 120", nodeKey)
	}

	return &aiConfigView{
		TaskType:       taskType,
		Model:          modelName,
		PromptTemplate: prompt,
		OutputSchema:   json.RawMessage(outputSchema),
		ResultVar:      resultVar,
		Tools:          tools,
		MaxToolSteps:   cfg.MaxToolSteps,
		TimeoutSeconds: timeout,
		FailOpen:       cfg.FailOpenEnabled(),
	}, nil
}

// validatePromptTemplate 校验提示词模板：{{...}} 只能是 {{form.<field>}} 或 {{var.<key>}}，不允许其他表达式。 | validatePromptTemplate checks the prompt template: {{...}} may only be {{form.<field>}} or {{var.<key>}}, no other expressions are allowed.
func validatePromptTemplate(prompt string) error {
	placeholders := promptPlaceholderPattern.FindAllString(prompt, -1)
	for _, placeholder := range placeholders {
		if !validPromptPlaceholderPattern.MatchString(placeholder) {
			return fmt.Errorf("unsupported placeholder %s (only {{form.<field>}} and {{var.<key>}} are supported)", placeholder)
		}
	}
	stripped := promptPlaceholderPattern.ReplaceAllString(prompt, "")
	if strings.Contains(stripped, "{{") || strings.Contains(stripped, "}}") {
		return errors.New("unclosed placeholder or expression found")
	}
	return nil
}

// validateRestrictedSchema 校验输出用的受限 JSON Schema 子集（与 ai 服务的校验器规则一致）。 | validateRestrictedSchema validates the restricted JSON Schema subset for output (consistent with the ai service validator rules).
func validateRestrictedSchema(raw []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return fmt.Errorf("JSON parsing failed: %v", err)
	}
	if decoder.More() {
		return errors.New("JSON document contains trailing content")
	}
	return validateSchemaNode(value, 1)
}

var allowedSchemaKeywords = map[string]struct{}{
	"type": {}, "properties": {}, "required": {}, "enum": {}, "maxLength": {},
	"minimum": {}, "maximum": {}, "items": {}, "maxItems": {}, "format": {},
}

var allowedSchemaTypes = map[string]struct{}{
	"object": {}, "array": {}, "string": {}, "number": {}, "integer": {}, "boolean": {},
}

// validateSchemaNode 递归校验 Schema 节点（深度上限 4）。 | validateSchemaNode recursively validates a schema node (depth limit 4).
func validateSchemaNode(value any, depth int) error {
	if depth > 4 {
		return errors.New("nesting depth exceeds the limit of 4")
	}
	node, ok := value.(map[string]any)
	if !ok {
		return errors.New("node must be a JSON object")
	}
	for key := range node {
		if _, ok := allowedSchemaKeywords[key]; !ok {
			return fmt.Errorf("unsupported keyword %q", key)
		}
	}
	rawType, ok := node["type"]
	if !ok {
		return errors.New("missing type")
	}
	typeName, ok := rawType.(string)
	if !ok {
		return errors.New("type must be a string")
	}
	if _, ok := allowedSchemaTypes[typeName]; !ok {
		return fmt.Errorf("unsupported type %q", typeName)
	}
	if raw, ok := node["maxLength"]; ok {
		n, err := schemaInt(raw)
		if err != nil || n < 0 {
			return errors.New("maxLength must be a non-negative integer")
		}
	}
	if raw, ok := node["maxItems"]; ok {
		n, err := schemaInt(raw)
		if err != nil || n < 0 {
			return errors.New("maxItems must be a non-negative integer")
		}
	}
	var minVal, maxVal float64
	var hasMin, hasMax bool
	if raw, ok := node["minimum"]; ok {
		f, err := schemaFloat(raw)
		if err != nil {
			return errors.New("minimum must be a number")
		}
		minVal, hasMin = f, true
	}
	if raw, ok := node["maximum"]; ok {
		f, err := schemaFloat(raw)
		if err != nil {
			return errors.New("maximum must be a number")
		}
		maxVal, hasMax = f, true
	}
	if hasMin && hasMax && minVal > maxVal {
		return errors.New("minimum cannot be greater than maximum")
	}
	if raw, ok := node["enum"]; ok {
		list, ok := raw.([]any)
		if !ok || len(list) == 0 {
			return errors.New("enum must be a non-empty array")
		}
		for _, item := range list {
			switch item.(type) {
			case string, json.Number, float64, bool:
			default:
				return errors.New("enum elements must be strings, numbers, or booleans")
			}
		}
	}
	if raw, ok := node["format"]; ok {
		format, ok := raw.(string)
		if !ok || (format != "date" && format != "date-time") {
			return errors.New("format only supports date or date-time")
		}
		if typeName != "string" {
			return errors.New("format can only be used with string type")
		}
	}
	if raw, ok := node["properties"]; ok {
		if typeName != "object" {
			return errors.New("properties can only be used with object type")
		}
		props, ok := raw.(map[string]any)
		if !ok {
			return errors.New("properties must be an object")
		}
		for name, prop := range props {
			if err := validateSchemaNode(prop, depth+1); err != nil {
				return fmt.Errorf("invalid definition for property %q: %v", name, err)
			}
		}
	}
	if raw, ok := node["required"]; ok {
		list, ok := raw.([]any)
		if !ok {
			return errors.New("required must be an array of strings")
		}
		props, _ := node["properties"].(map[string]any)
		for _, item := range list {
			name, ok := item.(string)
			if !ok || strings.TrimSpace(name) == "" {
				return errors.New("required elements must be non-empty strings")
			}
			if _, exists := props[name]; !exists {
				return fmt.Errorf("required property %q is not defined in properties", name)
			}
		}
	}
	if raw, ok := node["items"]; ok {
		if typeName != "array" {
			return errors.New("items can only be used with array type")
		}
		if err := validateSchemaNode(raw, depth+1); err != nil {
			return fmt.Errorf("invalid items definition: %v", err)
		}
	}
	if typeName == "array" {
		if _, ok := node["items"]; !ok {
			return errors.New("array type must declare items")
		}
	}
	return nil
}

// schemaInt 把 JSON 数值转为整数。 | schemaInt converts a JSON number into an integer.
func schemaInt(value any) (int, error) {
	f, err := schemaFloat(value)
	if err != nil {
		return 0, err
	}
	if f != math.Trunc(f) {
		return 0, errors.New("not an integer")
	}
	return int(f), nil
}

// schemaFloat 把 JSON 数值转为 float64。 | schemaFloat converts a JSON number into float64.
func schemaFloat(value any) (float64, error) {
	switch v := value.(type) {
	case json.Number:
		return v.Float64()
	case float64:
		return v, nil
	case int:
		return float64(v), nil
	default:
		return 0, errors.New("not a number")
	}
}

// schemaDefault 根据受限 Schema 递归生成缺失结果变量时的零值默认，避免 fail_open 后条件表达式访问缺失字段失败。 | schemaDefault recursively builds a zero-value default from the restricted schema when the result variable is missing, avoiding condition evaluation failures on missing fields after fail_open.
func schemaDefault(raw json.RawMessage) any {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return map[string]any{}
	}
	var node map[string]any
	if err := json.Unmarshal(trimmed, &node); err != nil {
		return map[string]any{}
	}
	return schemaNodeDefault(node, 0)
}

// schemaNodeDefault 递归构造 Schema 节点对应的零值。 | schemaNodeDefault recursively builds the zero value for a schema node.
func schemaNodeDefault(node map[string]any, depth int) any {
	if depth > 4 {
		return nil
	}
	typeName, _ := node["type"].(string)
	switch typeName {
	case "object":
		out := make(map[string]any)
		if props, ok := node["properties"].(map[string]any); ok {
			for name, propRaw := range props {
				if prop, ok := propRaw.(map[string]any); ok {
					out[name] = schemaNodeDefault(prop, depth+1)
				}
			}
		}
		return out
	case "array":
		return []any{}
	case "string":
		return ""
	case "integer", "number":
		return int64(0)
	case "boolean":
		return false
	default:
		return nil
	}
}

// stringInSlice 判断字符串是否在切片中。 | stringInSlice reports whether a string is in a slice.
func stringInSlice(list []string, target string) bool {
	for _, item := range list {
		if strings.TrimSpace(item) == target {
			return true
		}
	}
	return false
}
