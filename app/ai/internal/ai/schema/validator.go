// Package schema 实现受限 JSON Schema 子集的解析与校验，仅使用标准库。 | Package schema implements parsing and validation of a restricted JSON Schema subset using only the standard library.
//
// 支持的关键字：type（object/array/string/number/integer/boolean）、properties、required、enum、 | Supported keywords: type (object/array/string/number/integer/boolean), properties, required, enum,
// maxLength、minimum、maximum、items、maxItems、format（date/date-time）；嵌套深度不超过 4，未知关键字与未知属性一律拒绝。 | maxLength, minimum, maximum, items, maxItems, format (date/date-time); nesting depth at most 4; unknown keywords and unknown properties are rejected.
package schema

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"
)

// MaxDepth 是允许的最大嵌套深度（根节点深度为 1）。 | MaxDepth is the maximum allowed nesting depth (root depth is 1).
const MaxDepth = 4

// format 取值。 | Format values.
const (
	FormatDate     = "date"
	FormatDateTime = "date-time"
)

// Schema 是已解析的受限 JSON Schema 节点。 | Schema is a parsed restricted JSON Schema node.
type Schema struct {
	// Type 是节点类型。 | Type is the node type.
	Type string
	// Properties 是对象属性定义，仅 Type=object 时有效。 | Properties are object property definitions, only valid when Type=object.
	Properties map[string]*Schema
	// Required 是必填属性名列表。 | Required is the list of required property names.
	Required []string
	// Enum 是枚举候选值，HasEnum 区分「未声明」与「空数组」。 | Enum is the enum candidate list; HasEnum distinguishes "undeclared" from "empty array".
	Enum    []any
	HasEnum bool
	// MaxLength 是字符串最大字符数（按 Unicode 码点计）。 | MaxLength is the maximum string length (counted in Unicode code points).
	MaxLength *int
	// Minimum / Maximum 是数值闭区间边界。 | Minimum / Maximum are closed numeric interval bounds.
	Minimum *float64
	Maximum *float64
	// Items 是数组元素定义，MaxItems 是数组最大长度。 | Items is the array element schema, MaxItems the maximum array length.
	Items    *Schema
	MaxItems *int
	// Format 是字符串格式（date / date-time）。 | Format is the string format (date / date-time).
	Format string
}

// 允许的关键字集合。 | Set of allowed keywords.
var allowedKeywords = map[string]struct{}{
	"type": {}, "properties": {}, "required": {}, "enum": {}, "maxLength": {},
	"minimum": {}, "maximum": {}, "items": {}, "maxItems": {}, "format": {},
}

var allowedTypes = map[string]struct{}{
	"object": {}, "array": {}, "string": {}, "number": {}, "integer": {}, "boolean": {},
}

// Parse 解析并校验 Schema 定义本身；任何未知关键字、非法类型或超深嵌套都会报错。 | Parse parses and validates the schema definition itself; any unknown keyword, illegal type, or excessive nesting returns an error.
func Parse(raw []byte) (*Schema, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, errors.New("schema: definition cannot be empty")
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, fmt.Errorf("schema: JSON parsing failed: %v", err)
	}
	if err := ensureEOF(decoder); err != nil {
		return nil, err
	}
	return parseNode(value, 1)
}

// ParseObject 解析 Schema 并要求根节点为 object（工具入参必须为对象）。 | ParseObject parses a schema and requires the root node to be an object (tool inputs must be objects).
func ParseObject(raw []byte) (*Schema, error) {
	s, err := Parse(raw)
	if err != nil {
		return nil, err
	}
	if s.Type != "object" {
		return nil, errors.New("schema: tool input root type must be object")
	}
	return s, nil
}

// ensureEOF 确保 JSON 文档后没有多余内容。 | ensureEOF ensures there is no trailing content after the JSON document.
func ensureEOF(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return errors.New("schema: JSON document contains trailing content")
	}
	return nil
}

// parseNode 递归解析节点，depth 从 1 开始。 | parseNode recursively parses a node, depth starts at 1.
func parseNode(value any, depth int) (*Schema, error) {
	if depth > MaxDepth {
		return nil, fmt.Errorf("schema: nesting depth exceeds the limit of %d", MaxDepth)
	}
	obj, ok := value.(map[string]any)
	if !ok {
		return nil, errors.New("schema: node must be a JSON object")
	}
	for key := range obj {
		if _, ok := allowedKeywords[key]; !ok {
			return nil, fmt.Errorf("schema: unsupported keyword %q", key)
		}
	}
	rawType, ok := obj["type"]
	if !ok {
		return nil, errors.New("schema: missing type")
	}
	typeName, ok := rawType.(string)
	if !ok {
		return nil, errors.New("schema: type must be a string")
	}
	if _, ok := allowedTypes[typeName]; !ok {
		return nil, fmt.Errorf("schema: unsupported type %q", typeName)
	}
	s := &Schema{Type: typeName}

	if raw, ok := obj["maxLength"]; ok {
		n, err := toInt(raw)
		if err != nil || n < 0 {
			return nil, errors.New("schema: maxLength must be a non-negative integer")
		}
		s.MaxLength = &n
	}
	if raw, ok := obj["maxItems"]; ok {
		n, err := toInt(raw)
		if err != nil || n < 0 {
			return nil, errors.New("schema: maxItems must be a non-negative integer")
		}
		s.MaxItems = &n
	}
	if raw, ok := obj["minimum"]; ok {
		f, err := toFloat(raw)
		if err != nil {
			return nil, errors.New("schema: minimum must be a number")
		}
		s.Minimum = &f
	}
	if raw, ok := obj["maximum"]; ok {
		f, err := toFloat(raw)
		if err != nil {
			return nil, errors.New("schema: maximum must be a number")
		}
		s.Maximum = &f
	}
	if s.Minimum != nil && s.Maximum != nil && *s.Minimum > *s.Maximum {
		return nil, errors.New("schema: minimum cannot be greater than maximum")
	}
	if raw, ok := obj["enum"]; ok {
		list, ok := raw.([]any)
		if !ok {
			return nil, errors.New("schema: enum must be an array")
		}
		if len(list) == 0 {
			return nil, errors.New("schema: enum cannot be an empty array")
		}
		for _, item := range list {
			switch item.(type) {
			case string, json.Number, bool:
			default:
				return nil, errors.New("schema: enum elements must be strings, numbers, or booleans")
			}
		}
		s.Enum = list
		s.HasEnum = true
	}
	if raw, ok := obj["format"]; ok {
		format, ok := raw.(string)
		if !ok {
			return nil, errors.New("schema: format must be a string")
		}
		if format != FormatDate && format != FormatDateTime {
			return nil, fmt.Errorf("schema: unsupported format %q", format)
		}
		if typeName != "string" {
			return nil, errors.New("schema: format can only be used with string type")
		}
		s.Format = format
	}
	if raw, ok := obj["required"]; ok {
		list, ok := raw.([]any)
		if !ok {
			return nil, errors.New("schema: required must be an array of strings")
		}
		seen := make(map[string]struct{}, len(list))
		for _, item := range list {
			name, ok := item.(string)
			if !ok || strings.TrimSpace(name) == "" {
				return nil, errors.New("schema: required elements must be non-empty strings")
			}
			if _, dup := seen[name]; dup {
				return nil, fmt.Errorf("schema: duplicate required declaration %q", name)
			}
			seen[name] = struct{}{}
			s.Required = append(s.Required, name)
		}
	}
	if raw, ok := obj["properties"]; ok {
		if typeName != "object" {
			return nil, errors.New("schema: properties can only be used with object type")
		}
		props, ok := raw.(map[string]any)
		if !ok {
			return nil, errors.New("schema: properties must be an object")
		}
		s.Properties = make(map[string]*Schema, len(props))
		for name, propRaw := range props {
			prop, err := parseNode(propRaw, depth+1)
			if err != nil {
				return nil, fmt.Errorf("schema: invalid definition for property %q: %v", name, err)
			}
			s.Properties[name] = prop
		}
	}
	if typeName == "object" {
		for _, name := range s.Required {
			if _, ok := s.Properties[name]; !ok {
				return nil, fmt.Errorf("schema: required property %q is not defined in properties", name)
			}
		}
		if s.Properties == nil {
			s.Properties = map[string]*Schema{}
		}
	}
	if raw, ok := obj["items"]; ok {
		if typeName != "array" {
			return nil, errors.New("schema: items can only be used with array type")
		}
		item, err := parseNode(raw, depth+1)
		if err != nil {
			return nil, fmt.Errorf("schema: invalid items definition: %v", err)
		}
		s.Items = item
	}
	if typeName == "array" && s.Items == nil {
		return nil, errors.New("schema: array type must declare items")
	}
	if (typeName == "string" || typeName == "number" || typeName == "integer" || typeName == "boolean") && s.Properties != nil {
		return nil, errors.New("schema: properties can only be used with object type")
	}
	return s, nil
}

// ValidateJSON 把 JSON 文本解析为带 json.Number 的 Go 值并按 Schema 校验，返回解析后的值。 | ValidateJSON parses JSON text into Go values with json.Number, validates it against the schema, and returns the parsed value.
func (s *Schema) ValidateJSON(raw []byte) (any, error) {
	if s == nil {
		return nil, errors.New("schema: validator is empty")
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, errors.New("schema: JSON to validate cannot be empty")
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, fmt.Errorf("schema: JSON parsing failed: %v", err)
	}
	if err := ensureEOF(decoder); err != nil {
		return nil, err
	}
	if err := s.Validate(value); err != nil {
		return nil, err
	}
	return value, nil
}

// Validate 按 Schema 递归校验一个已解析的 Go 值。 | Validate recursively validates a parsed Go value against the schema.
func (s *Schema) Validate(value any) error {
	return s.validateAt(value, "$")
}

// validateAt 带路径前缀的校验实现，便于报告出错字段。 | validateAt implements validation with a path prefix for reporting the failing field.
func (s *Schema) validateAt(value any, path string) error {
	if s == nil {
		return nil
	}
	switch s.Type {
	case "object":
		obj, ok := value.(map[string]any)
		if !ok {
			return fmt.Errorf("field %s must be an object", path)
		}
		for key, item := range obj {
			prop, ok := s.Properties[key]
			if !ok {
				return fmt.Errorf("field %s contains unknown property %q", path, key)
			}
			if err := prop.validateAt(item, path+"."+key); err != nil {
				return err
			}
		}
		for _, name := range s.Required {
			if _, ok := obj[name]; !ok {
				return fmt.Errorf("field %s is missing required property %q", path, name)
			}
		}
	case "array":
		arr, ok := value.([]any)
		if !ok {
			return fmt.Errorf("field %s must be an array", path)
		}
		if s.MaxItems != nil && len(arr) > *s.MaxItems {
			return fmt.Errorf("field %s must not contain more than %d elements", path, *s.MaxItems)
		}
		for i, item := range arr {
			if err := s.Items.validateAt(item, fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
	case "string":
		str, ok := value.(string)
		if !ok {
			return fmt.Errorf("field %s must be a string", path)
		}
		if s.MaxLength != nil && utf8.RuneCountInString(str) > *s.MaxLength {
			return fmt.Errorf("field %s length must not exceed %d", path, *s.MaxLength)
		}
		if err := validateFormat(s.Format, str); err != nil {
			return fmt.Errorf("field %s %v", path, err)
		}
	case "integer":
		num, err := toNumber(value)
		if err != nil || num != float64(int64(num)) && !isIntegralNumber(num) {
			return fmt.Errorf("field %s must be an integer", path)
		}
		if err := checkRange(s, num, path); err != nil {
			return err
		}
	case "number":
		num, err := toNumber(value)
		if err != nil {
			return fmt.Errorf("field %s must be a number", path)
		}
		if err := checkRange(s, num, path); err != nil {
			return err
		}
	case "boolean":
		if _, ok := value.(bool); !ok {
			return fmt.Errorf("field %s must be a boolean", path)
		}
	default:
		return fmt.Errorf("field %s has unsupported type %q", path, s.Type)
	}
	if s.HasEnum && !inEnum(s.Enum, value) {
		return fmt.Errorf("field %s value is not in the enum range", path)
	}
	return nil
}

// checkRange 校验数值的闭区间约束。 | checkRange validates closed interval constraints for numbers.
func checkRange(s *Schema, num float64, path string) error {
	if s.Minimum != nil && num < *s.Minimum {
		return fmt.Errorf("field %s cannot be less than %v", path, *s.Minimum)
	}
	if s.Maximum != nil && num > *s.Maximum {
		return fmt.Errorf("field %s cannot be greater than %v", path, *s.Maximum)
	}
	return nil
}

// validateFormat 校验 date / date-time 格式。 | validateFormat validates date / date-time formats.
func validateFormat(format, value string) error {
	switch format {
	case "":
		return nil
	case FormatDate:
		if _, err := time.Parse("2006-01-02", value); err != nil {
			return errors.New("date must be in YYYY-MM-DD format")
		}
		return nil
	case FormatDateTime:
		if _, err := time.Parse(time.RFC3339, value); err != nil {
			return errors.New("time must be in RFC3339 format")
		}
		return nil
	default:
		return fmt.Errorf("unsupported format %q", format)
	}
}

// inEnum 判断值是否命中枚举集合。 | inEnum reports whether the value matches the enum set.
func inEnum(enum []any, value any) bool {
	for _, candidate := range enum {
		if scalarEqual(candidate, value) {
			return true
		}
	}
	return false
}

// scalarEqual 比较枚举候选值与实际值，数值统一按 float64 比较。 | scalarEqual compares an enum candidate with the actual value, numbers are compared as float64.
func scalarEqual(candidate, value any) bool {
	if cn, ok := numericValue(candidate); ok {
		vn, ok := numericValue(value)
		return ok && cn == vn
	}
	return reflect.DeepEqual(candidate, value)
}

// numericValue 把任意数值表示转换为 float64。 | numericValue converts any numeric representation to float64.
func numericValue(value any) (float64, bool) {
	switch v := value.(type) {
	case json.Number:
		f, err := v.Float64()
		return f, err == nil
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case int32:
		return float64(v), true
	default:
		return 0, false
	}
}

// toNumber 把校验值转换为 float64，非数值报错。 | toNumber converts a value to float64, returning an error for non-numbers.
func toNumber(value any) (float64, error) {
	if f, ok := numericValue(value); ok {
		return f, nil
	}
	return 0, errors.New("not a number")
}

// isIntegralNumber 判断浮点数值是否没有小数部分。 | isIntegralNumber reports whether the float value has no fractional part.
func isIntegralNumber(f float64) bool { return f == float64(int64(f)) }

// toInt 解析关键字中的整数。 | toInt parses integers in keywords.
func toInt(value any) (int, error) {
	switch v := value.(type) {
	case json.Number:
		i, err := v.Int64()
		if err != nil {
			return 0, err
		}
		return int(i), nil
	case float64:
		if v != float64(int64(v)) {
			return 0, errors.New("not an integer")
		}
		return int(v), nil
	case int:
		return v, nil
	default:
		return 0, errors.New("not an integer")
	}
}

// toFloat 解析关键字中的数值。 | toFloat parses numbers in keywords.
func toFloat(value any) (float64, error) {
	return toNumber(value)
}
