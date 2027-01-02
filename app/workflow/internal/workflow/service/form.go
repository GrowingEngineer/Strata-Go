package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"strata/app/workflow/internal/workflow/model"
	"strata/app/workflow/internal/workflow/repo"
	"strata/pkg/authx"
	"strata/pkg/dbx"
	"strata/pkg/errcode"
)

// FormProperty 是表单 schema 中单个字段的约束（JSON Schema 子集）。 | FormProperty is a constraint on a single field in the form schema (a subset of the JSON schema).
type FormProperty struct {
	Type      string          `json:"type"`
	Title     string          `json:"title,omitempty"`
	Enum      []any           `json:"enum,omitempty"`
	Minimum   *float64        `json:"minimum,omitempty"`
	Maximum   *float64        `json:"maximum,omitempty"`
	MinLength *int            `json:"minLength,omitempty"`
	MaxLength *int            `json:"maxLength,omitempty"`
	Pattern   string          `json:"pattern,omitempty"`
	Items     json.RawMessage `json:"items,omitempty"`
}

// FormSchema 是 wf_form_def.schema_json 支持的 JSON Schema 子集。 | FormSchema is a subset of JSON Schema supported by wf_form_def.schema_json.
type FormSchema struct {
	Type       string                  `json:"type"`
	Title      string                  `json:"title,omitempty"`
	Required   []string                `json:"required,omitempty"`
	Properties map[string]FormProperty `json:"properties"`
}

// supportedTypes 是字段类型白名单。 | supportedTypes is a whitelist of field types.
var supportedTypes = map[string]struct{}{
	"string": {}, "number": {}, "integer": {}, "boolean": {}, "array": {}, "object": {},
}

// ParseFormSchema 解析并校验表单 schema 合法性。 | ParseFormSchema parses and validates the legality of a form schema.
func ParseFormSchema(raw json.RawMessage) (*FormSchema, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return nil, errcode.New(errcode.CodeInvalidArgument, "form schema cannot be empty")
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.DisallowUnknownFields()
	schema := &FormSchema{}
	if err := decoder.Decode(schema); err != nil {
		return nil, errcode.Newf(errcode.CodeInvalidArgument, "invalid form schema (only a JSON Schema subset is supported): %v", err)
	}
	if err := validateSchema(schema); err != nil {
		return nil, err
	}
	return schema, nil
}

// validateSchema 校验 schema 结构：根必须是 object，字段类型与必填项必须自洽。 | validateSchema verifies schema structure: the root must be object, and the field type must be consistent with required fields.
func validateSchema(schema *FormSchema) error {
	if strings.ToLower(strings.TrimSpace(schema.Type)) != "object" {
		return errcode.New(errcode.CodeInvalidArgument, "form schema root type must be object")
	}
	if len(schema.Properties) == 0 {
		return errcode.New(errcode.CodeInvalidArgument, "form schema requires at least one field")
	}
	for name, prop := range schema.Properties {
		if strings.TrimSpace(name) == "" {
			return errcode.New(errcode.CodeInvalidArgument, "form field name cannot be empty")
		}
		fieldType := strings.ToLower(strings.TrimSpace(prop.Type))
		if fieldType == "" {
			return errcode.Newf(errcode.CodeInvalidArgument, "form field %s is missing type", name)
		}
		if _, ok := supportedTypes[fieldType]; !ok {
			return errcode.Newf(errcode.CodeInvalidArgument, "form field %s has unsupported type %q", name, prop.Type)
		}
		if prop.Minimum != nil && prop.Maximum != nil && *prop.Minimum > *prop.Maximum {
			return errcode.Newf(errcode.CodeInvalidArgument, "form field %s has minimum greater than maximum", name)
		}
	}
	for _, name := range schema.Required {
		if _, ok := schema.Properties[name]; !ok {
			return errcode.Newf(errcode.CodeInvalidArgument, "required field %s is not defined in properties", name)
		}
	}
	return nil
}

// ValidateFormData 按 schema 校验表单数据：必填、类型、枚举与取值范围。 | ValidateFormData validates form data schema-based as required, type, enumerate, and value range.
func ValidateFormData(schema *FormSchema, raw json.RawMessage) error {
	if schema == nil {
		return nil
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		trimmed = []byte("{}")
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()
	var data map[string]any
	if err := decoder.Decode(&data); err != nil {
		return errcode.Newf(errcode.CodeInvalidArgument, "form_data must be a JSON object: %v", err)
	}

	for _, name := range schema.Required {
		value, ok := data[name]
		if !ok || value == nil {
			return errcode.Newf(errcode.CodeInvalidArgument, "form field %s is required", name)
		}
		if text, isText := value.(string); isText && strings.TrimSpace(text) == "" {
			return errcode.Newf(errcode.CodeInvalidArgument, "form field %s is required and cannot be an empty string", name)
		}
	}

	for name, value := range data {
		prop, ok := schema.Properties[name]
		if !ok || value == nil {
			continue
		}
		if err := checkProperty(name, prop, value); err != nil {
			return err
		}
	}
	return nil
}

// checkProperty 校验单个字段的类型与约束。 | checkProperty validates the type and constraints of a single field.
func checkProperty(name string, prop FormProperty, value any) error {
	fieldType := strings.ToLower(strings.TrimSpace(prop.Type))
	switch fieldType {
	case "string":
		text, ok := value.(string)
		if !ok {
			return errcode.Newf(errcode.CodeInvalidArgument, "form field %s must be a string", name)
		}
		if prop.MinLength != nil && len(text) < *prop.MinLength {
			return errcode.Newf(errcode.CodeInvalidArgument, "form field %s length must not be less than %d", name, *prop.MinLength)
		}
		if prop.MaxLength != nil && len(text) > *prop.MaxLength {
			return errcode.Newf(errcode.CodeInvalidArgument, "form field %s length must not be greater than %d", name, *prop.MaxLength)
		}
	case "number", "integer":
		number, err := toFloat(value)
		if err != nil {
			return errcode.Newf(errcode.CodeInvalidArgument, "form field %s must be a number", name)
		}
		if fieldType == "integer" && number != float64(int64(number)) {
			return errcode.Newf(errcode.CodeInvalidArgument, "form field %s must be an integer", name)
		}
		if prop.Minimum != nil && number < *prop.Minimum {
			return errcode.Newf(errcode.CodeInvalidArgument, "form field %s cannot be less than %v", name, *prop.Minimum)
		}
		if prop.Maximum != nil && number > *prop.Maximum {
			return errcode.Newf(errcode.CodeInvalidArgument, "form field %s cannot be greater than %v", name, *prop.Maximum)
		}
	case "boolean":
		if _, ok := value.(bool); !ok {
			return errcode.Newf(errcode.CodeInvalidArgument, "form field %s must be a boolean", name)
		}
	case "array":
		if _, ok := value.([]any); !ok {
			return errcode.Newf(errcode.CodeInvalidArgument, "form field %s must be an array", name)
		}
	case "object":
		if _, ok := value.(map[string]any); !ok {
			return errcode.Newf(errcode.CodeInvalidArgument, "form field %s must be an object", name)
		}
	}
	if len(prop.Enum) > 0 && !enumContains(prop.Enum, value) {
		return errcode.Newf(errcode.CodeInvalidArgument, "form field %s value is not in the enum range", name)
	}
	return nil
}

// enumContains 判断取值是否在枚举内（数值按浮点比较）。 | enumContains checks whether a value is within an enumeration (numerical values compared as floats).
func enumContains(enum []any, value any) bool {
	for _, candidate := range enum {
		if fmt.Sprint(candidate) == fmt.Sprint(value) {
			return true
		}
		if candidateNumber, err := toFloat(candidate); err == nil {
			if number, err := toFloat(value); err == nil && candidateNumber == number {
				return true
			}
		}
	}
	return false
}

// toFloat 把 JSON 数值转为 float64。 | toFloat converts the JSON value to float64.
func toFloat(value any) (float64, error) {
	switch v := value.(type) {
	case json.Number:
		return v.Float64()
	case float64:
		return v, nil
	case float32:
		return float64(v), nil
	case int:
		return float64(v), nil
	case int64:
		return float64(v), nil
	default:
		return 0, fmt.Errorf("not a numeric type: %T", value)
	}
}

// resolveFormSchema 按 form_code 取最新表单定义；未绑定表单返回 (nil, nil, nil)。 | resolveFormSchema retrieves the latest form definition by form_code; Unbound form returns (nil, nil, nil).
func (s *Service) resolveFormSchema(ctx context.Context, q dbx.Querier, tenantID int64,
	formCode *string) (*FormSchema, *model.FormDef, error) {
	if formCode == nil || strings.TrimSpace(*formCode) == "" {
		return nil, nil, nil
	}
	form, err := s.repo.GetLatestFormDef(ctx, q, tenantID, *formCode)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return nil, nil, errcode.Newf(errcode.CodeFailedPrecondition,
				"form %s bound to the process does not exist", strings.TrimSpace(*formCode))
		}
		return nil, nil, translateRepoErr(err, "failed to query form definitions")
	}
	schema, err := ParseFormSchema(form.SchemaJSON)
	if err != nil {
		return nil, nil, err
	}
	return schema, form, nil
}

// FormDetail 是流程表单的返回结构。 | FormDetail is the return structure of a process form.
type FormDetail struct {
	Form   model.FormDef   `json:"form"`
	Schema json.RawMessage `json:"schema"`
}

// GetDefForm 返回流程定义绑定的表单定义与 schema。 | GetDefForm returns the form definition and schema bound to a process definition.
func (s *Service) GetDefForm(ctx context.Context, claims *authx.Claims, defID int64) (*FormDetail, error) {
	if claims == nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	def, err := s.repo.GetDefByID(ctx, nil, claims.CompanyID, defID)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return nil, errcode.New(errcode.CodeNotFound, "process definition does not exist")
		}
		return nil, translateRepoErr(err, "failed to query process definitions")
	}
	if def.FormCode == nil || strings.TrimSpace(*def.FormCode) == "" {
		return nil, errcode.New(errcode.CodeNotFound, "this process definition is not bound to a form")
	}
	form, err := s.repo.GetLatestFormDef(ctx, nil, claims.CompanyID, *def.FormCode)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return nil, errcode.Newf(errcode.CodeNotFound, "form %s does not exist", *def.FormCode)
		}
		return nil, translateRepoErr(err, "failed to query form definitions")
	}
	return &FormDetail{Form: *form, Schema: form.SchemaJSON}, nil
}

// CreateFormInput 是新建表单定义的入参。 | CreateFormInput is the input parameter for creating a new form definition.
type CreateFormInput struct {
	Code       string          `json:"code"`
	Name       string          `json:"name"`
	SchemaJSON json.RawMessage `json:"schema_json"`
}

// CreateForm 新建表单定义并做 schema 合法性校验。 | CreateForm creates a new form definition and performs schema validation.
func (s *Service) CreateForm(ctx context.Context, claims *authx.Claims, in CreateFormInput) (*model.FormDef, error) {
	if claims == nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	code := strings.TrimSpace(in.Code)
	if code == "" {
		return nil, errcode.New(errcode.CodeInvalidArgument, "code cannot be empty")
	}
	schemaJSON, err := normalizeSchemaJSON(in.SchemaJSON)
	if err != nil {
		return nil, err
	}
	if _, err := ParseFormSchema(schemaJSON); err != nil {
		return nil, err
	}
	form := &model.FormDef{
		TenantID:   claims.CompanyID,
		Code:       code,
		Name:       strings.TrimSpace(in.Name),
		SchemaJSON: schemaJSON,
		Status:     model.FormStatusPublished,
	}
	if err := s.repo.CreateFormDef(ctx, nil, form); err != nil {
		return nil, translateRepoErr(err, "failed to create form definition")
	}
	return form, nil
}

// ListForms 分页查询表单定义。 | ListForms paginates and queries form definitions.
func (s *Service) ListForms(ctx context.Context, claims *authx.Claims, code string, offset, limit int) ([]model.FormDef, error) {
	if claims == nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	items, err := s.repo.ListFormDefs(ctx, nil, claims.CompanyID, code, offset, limit)
	if err != nil {
		return nil, translateRepoErr(err, "failed to query form definitions")
	}
	return items, nil
}

// normalizeSchemaJSON 兼容 schema_json 直接传对象或传 JSON 字符串两种写法。 | normalizeSchemaJSON is compatible with schema_json passed either as an object or as a JSON string.
func normalizeSchemaJSON(raw json.RawMessage) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return nil, errcode.New(errcode.CodeInvalidArgument, "schema_json cannot be empty")
	}
	if trimmed[0] == '"' {
		var text string
		if err := json.Unmarshal(trimmed, &text); err != nil {
			return nil, errcode.Newf(errcode.CodeInvalidArgument, "schema_json is not a valid JSON string: %v", err)
		}
		trimmed = bytes.TrimSpace([]byte(text))
		if len(trimmed) == 0 {
			return nil, errcode.New(errcode.CodeInvalidArgument, "schema_json cannot be empty")
		}
	}
	if trimmed[0] != '{' {
		return nil, errcode.New(errcode.CodeInvalidArgument, "schema_json must be a JSON Schema object")
	}
	return trimmed, nil
}
