package schema

import (
	"strings"
	"testing"
)

func TestParseAndValidateObjectSchema(t *testing.T) {
	raw := []byte(`{
		"type": "object",
		"properties": {
			"page": {"type": "integer", "minimum": 1},
			"status": {"type": "string", "enum": ["PENDING", "DONE"], "maxLength": 16},
			"occur_date": {"type": "string", "format": "date"},
			"items": {"type": "array", "maxItems": 2, "items": {"type": "number"}}
		},
		"required": ["page"]
	}`)
	s, err := ParseObject(raw)
	if err != nil {
		t.Fatalf("ParseObject failed: %v", err)
	}
	if _, err := s.ValidateJSON([]byte(`{"page":2,"status":"PENDING","occur_date":"2027-01-10","items":[1.5,2]}`)); err != nil {
		t.Fatalf("valid payload rejected: %v", err)
	}
	bad := []string{
		`{"page":1,"unknown":1}`,
		`{"status":"DONE"}`,
		`{"page":0}`,
		`{"page":1.5}`,
		`{"page":1,"status":"OTHER"}`,
		`{"page":1,"occur_date":"2027/01/10"}`,
		`{"page":1,"items":[1,2,3]}`,
		`{"page":1,"status":123}`,
	}
	for _, payload := range bad {
		if _, err := s.ValidateJSON([]byte(payload)); err == nil {
			t.Errorf("payload should be rejected: %s", payload)
		}
	}
}

func TestParseRejectsUnsupportedSchema(t *testing.T) {
	cases := []string{
		`{"type":"object","additionalProperties":false}`,
		`{"type":"null"}`,
		`{"type":"array"}`,
		`{"type":"string","format":"email"}`,
		`{"type":"string","minLength":1}`,
		`{"type":"object","required":["x"],"properties":{}}`,
		`{"type":"object","properties":{"a":{"type":"object","properties":{"b":{"type":"object","properties":{"c":{"type":"object","properties":{"d":{"type":"string"}}}}}}}}}`,
		`[]`,
		``,
	}
	for _, raw := range cases {
		if _, err := Parse([]byte(raw)); err == nil {
			t.Errorf("schema should be rejected: %s", raw)
		}
	}
}

func TestParseObjectRequiresObjectRoot(t *testing.T) {
	if _, err := ParseObject([]byte(`{"type":"string"}`)); err == nil || !strings.Contains(err.Error(), "object") {
		t.Fatalf("expected root object requirement error, got %v", err)
	}
}
