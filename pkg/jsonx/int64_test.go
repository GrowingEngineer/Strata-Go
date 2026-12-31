package jsonx_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"platform/pkg/jsonx"
)

// TestInt64Unmarshal 覆盖数字、字符串、null、空串、非法值五种形式。 | TestInt64Unmarshal covers five forms: numbers, strings, null, empty strings, and invalid values.
func TestInt64Unmarshal(t *testing.T) {
	cases := []struct {
		name    string
		input   string
		want    int64
		wantErr bool
	}{
		{name: "字符串数字", input: `"123"`, want: 123},
		{name: "字符串数字带空白", input: `" 456 "`, want: 456},
		{name: "数字", input: `123`, want: 123},
		{name: "负数字符串", input: `"-7"`, want: -7},
		{name: "null", input: `null`, want: 0},
		{name: "空串", input: `""`, want: 0},
		{name: "纯空白串", input: `"   "`, want: 0},
		{name: "雪花ID字符串", input: `"262476251669762048"`, want: 262476251669762048},
		{name: "非法字符串", input: `"abc"`, wantErr: true},
		{name: "小数字符串", input: `"1.5"`, wantErr: true},
		{name: "布尔值", input: `true`, wantErr: true},
		{name: "对象", input: `{"v":1}`, wantErr: true},
		{name: "溢出", input: `99999999999999999999`, wantErr: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var v jsonx.Int64
			err := json.Unmarshal([]byte(c.input), &v)
			if c.wantErr {
				if err == nil {
					t.Fatalf("输入 %s 期望报错，实际得到 %d", c.input, int64(v))
				}
				if !strings.Contains(err.Error(), "jsonx: 整数") {
					t.Fatalf("错误信息应包含 jsonx 前缀，实际: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("输入 %s 期望成功，实际报错: %v", c.input, err)
			}
			if v.Int64() != c.want {
				t.Fatalf("输入 %s 期望 %d，实际 %d", c.input, c.want, v.Int64())
			}
		})
	}
}

// TestInt64Marshal 验证编码统一输出字符串，且与解码往返一致。 | TestInt64Marshal verifies encoding consistently outputs strings and matches decoding round-trip.
func TestInt64Marshal(t *testing.T) {
	b, err := json.Marshal(jsonx.Int64(262476251669762048))
	if err != nil {
		t.Fatalf("编码失败: %v", err)
	}
	if string(b) != `"262476251669762048"` {
		t.Fatalf("期望输出字符串，实际 %s", b)
	}

	var round jsonx.Int64
	if err := json.Unmarshal(b, &round); err != nil {
		t.Fatalf("往返解码失败: %v", err)
	}
	if round.Int64() != 262476251669762048 {
		t.Fatalf("往返不一致: %d", round.Int64())
	}

	// 零值编码为 "0" | Zero is encoded as "0"
	b0, err := json.Marshal(jsonx.Int64(0))
	if err != nil {
		t.Fatalf("零值编码失败: %v", err)
	}
	if string(b0) != `"0"` {
		t.Fatalf("零值期望 \"0\"，实际 %s", b0)
	}
}

// TestInt64Struct 验证结构体字段（值/指针）两种写法的解码行为。 | TestInt64Struct verifies the decoding behavior of struct fields (value/pointer) in both forms.
func TestInt64Struct(t *testing.T) {
	type dto struct {
		ApplicantID jsonx.Int64  `json:"applicant_id"`
		BudgetID    *jsonx.Int64 `json:"budget_id"`
		InvoiceID   *jsonx.Int64 `json:"invoice_id"`
	}

	var d dto
	body := `{"applicant_id":"1","budget_id":"2","invoice_id":3}`
	if err := json.Unmarshal([]byte(body), &d); err != nil {
		t.Fatalf("解码失败: %v", err)
	}
	if d.ApplicantID.Int64() != 1 {
		t.Fatalf("applicant_id 期望 1，实际 %d", d.ApplicantID.Int64())
	}
	if d.BudgetID == nil || d.BudgetID.Int64() != 2 {
		t.Fatalf("budget_id 期望 2，实际 %v", d.BudgetID)
	}
	if d.InvoiceID == nil || d.InvoiceID.Int64() != 3 {
		t.Fatalf("invoice_id 期望 3，实际 %v", d.InvoiceID)
	}

	// 指针字段 JSON null 时标准库置 nil，不调用 UnmarshalJSON | When the pointer field is JSON null, the standard library sets it to nil and does not call UnmarshalJSON
	var nullDTO dto
	if err := json.Unmarshal([]byte(`{"applicant_id":null,"budget_id":null}`), &nullDTO); err != nil {
		t.Fatalf("null 解码失败: %v", err)
	}
	if nullDTO.ApplicantID.Int64() != 0 {
		t.Fatalf("applicant_id null 期望 0，实际 %d", nullDTO.ApplicantID.Int64())
	}
	if nullDTO.BudgetID != nil {
		t.Fatalf("budget_id null 期望 nil，实际 %v", nullDTO.BudgetID)
	}

	// 指针字段未出现在 JSON 中同样保持 nil（未指定语义） | Pointer fields not appearing in JSON remain nil (unspecified semantics).
	var absent dto
	if err := json.Unmarshal([]byte(`{"applicant_id":"9"}`), &absent); err != nil {
		t.Fatalf("缺省解码失败: %v", err)
	}
	if absent.BudgetID != nil || absent.InvoiceID != nil {
		t.Fatalf("未提供的可选字段期望 nil")
	}

	// 非法值在结构体字段上同样报错 | Illegal values also cause errors on struct fields
	var bad dto
	if err := json.Unmarshal([]byte(`{"applicant_id":"abc"}`), &bad); err == nil {
		t.Fatal("非法 applicant_id 期望报错")
	}
}

// TestValue 验证 *Int64 -> *int64 转换。 | TestValue verifies *Int64 -> *int64 conversion.
func TestValue(t *testing.T) {
	if jsonx.Value(nil) != nil {
		t.Fatal("nil 期望转为 nil")
	}
	p := jsonx.Ptr(42)
	v := jsonx.Value(p)
	if v == nil || *v != 42 {
		t.Fatalf("期望 42，实际 %v", v)
	}
	// 返回的是副本，修改不影响原值 | What is returned is a copy; modifying it does not affect the original value.
	*v = 7
	if p.Int64() != 42 {
		t.Fatalf("修改副本影响了原值: %d", p.Int64())
	}
}

// TestParseIntErrorIsNotSilent 明确断言非法输入不会被静默吞掉。 | TestParseIntErrorIsNotSilent explicitly asserts illegal input is not silently swallowed.
func TestParseIntErrorIsNotSilent(t *testing.T) {
	var v jsonx.Int64
	err := json.Unmarshal([]byte(`"abc"`), &v)
	if err == nil {
		t.Fatal("期望返回错误")
	}
	if errors.Is(err, nil) {
		t.Fatal("错误不可为 nil")
	}
	if v.Int64() != 0 {
		t.Fatalf("出错时应保持零值，实际 %d", v.Int64())
	}
}
