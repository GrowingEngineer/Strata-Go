// Package jsonx 提供 JSON 编解码的兼容辅助类型。 | Package jsonx provides compatible helper types for JSON encoding and decoding.
//
// 平台内的业务主键是 19 位雪花 ID，超出 JavaScript Number.MAX_SAFE_INTEGER | The business primary key within the platform is a 19-digit Snowflake ID, exceeding JavaScript's Number.MAX_SAFE_INTEGER.
// （9007199254740991），前端必须以字符串形式传输才能保证精度。为了让后端 | (9007199254740991), the frontend must transmit as a string to ensure precision. For the backend:
// 同时接受「规范的数字」「前端为防精度丢失而提交的字符串」两种写法， | At the same time, it accepts both 'standard numbers' and 'strings submitted by the frontend to prevent precision loss'.
// 这里提供 Int64 类型：解码时兼容两种形式，编码时统一输出字符串。 | Int64 type is provided here: compatible with both forms when decoding, and outputs as a string when encoding.
package jsonx

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Int64 是可以从 JSON 数字或 JSON 字符串解码的 int64。 | Int64 is an int64 that can be decoded from a JSON number or a JSON string.
// 零值等价于 0；JSON null 与空字符串同样按 0 处理。 | Zero value is equivalent to 0; JSON null and empty strings are also treated as 0.
type Int64 int64

// Int64 返回标准库 int64 值，用于向 service/repo 层传参。 | Int64 returns the standard library int64 value, used for passing parameters to the service/repo layer.
func (i Int64) Int64() int64 { return int64(i) }

// UnmarshalJSON 实现 json.Unmarshaler。 | UnmarshalJSON implements json.Unmarshaler.
//
// 兼容规则： | Compatibility rules:
//   - 123      数字，按整数解析； | -123 numeric, parsed as integer;
//   - "123"    字符串，先做首尾空白裁剪再解析； | - The string "123", first trim the leading and trailing whitespace before parsing;
//   - null     视为 0； | - null     Considered as 0;
//   - ""       空串（含纯空白）视为 0； | - An empty string (including only whitespace) is considered 0;
//   - 其它（"abc"、"12.5"、true、数组等）返回错误，不做静默兜底， | - Others ("abc", "12.5", true, arrays, etc.) return errors, no silent fallback.
//     避免调用方把非法输入误当 0 写库。 | Avoid callers mistaking illegal input as 0 in the library.
func (i *Int64) UnmarshalJSON(data []byte) error {
	s := bytes.TrimSpace(data)
	if len(s) == 0 || string(s) == "null" {
		*i = 0
		return nil
	}
	if s[0] == '"' {
		var str string
		if err := json.Unmarshal(s, &str); err != nil {
			return fmt.Errorf("jsonx: 整数 %s 不是合法字符串: %w", s, err)
		}
		str = strings.TrimSpace(str)
		if str == "" {
			*i = 0
			return nil
		}
		v, err := parseInt(str)
		if err != nil {
			return err
		}
		*i = Int64(v)
		return nil
	}
	v, err := parseInt(string(s))
	if err != nil {
		return err
	}
	*i = Int64(v)
	return nil
}

// parseInt 把文本解析为 int64，错误信息包含原始文本便于定位字段。 | parseInt parses text into int64, and the error message includes the original text for easy field identification.
func parseInt(s string) (int64, error) {
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("jsonx: 整数 %q 非法，须为十进制整数的数字或字符串: %w", s, err)
	}
	return v, nil
}

// MarshalJSON 实现 json.Marshaler，统一输出 JSON 字符串。 | MarshalJSON implements json.Marshaler, uniformly outputting JSON strings.
//
// 输出字符串而非数字的理由： | Reason for outputting strings instead of numbers:
//   - 与前端「ID 一律以字符串传输」的防精度约定一致，避免下标 ID 被 | - Consistent with the front-end convention of 'all IDs are transmitted as strings' to prevent index IDs from being
//     JS 解析成不精确的 Number； | JS parses into an imprecise Number;
//   - 与解码规则对称，保证 "123" -> Int64(123) -> "123" 往返一致。 | - Symmetric with decoding rules, ensuring that "123" -> Int64(123) -> "123" remains consistent both ways.
func (i Int64) MarshalJSON() ([]byte, error) {
	return []byte(`"` + strconv.FormatInt(int64(i), 10) + `"`), nil
}

// Ptr 返回 Int64 的指针，便于构造可选字段。 | Ptr returns a pointer to Int64, facilitating construction of optional fields.
func Ptr(v int64) *Int64 {
	i := Int64(v)
	return &i
}

// Value 返回 int64 指针（入参为 nil 时返回 nil），用于 *Int64 -> *int64 转换。 | Value returns an int64 pointer (returns nil if the input parameter is nil), used for *Int64 -> *int64 conversion.
//
// 关于指针字段：DTO 使用 *Int64 时无需特殊处理，encoding/json 会自动分配 | About pointer fields: When DTO uses *Int64, no special handling is needed, encoding/json will automatically allocate.
// 底层值再调用 UnmarshalJSON；字段为 JSON null 时标准库直接把指针置为 nil， | The underlying value then calls UnmarshalJSON; when the field is JSON null, the standard library directly sets the pointer to nil.
// 不会调用 UnmarshalJSON——这正好对应「未指定」的可选语义，与 *int64 行为一致。 | Will not call UnmarshalJSON — this corresponds exactly to the "unspecified" optional semantics, consistent with *int64 behavior.
func Value(p *Int64) *int64 {
	if p == nil {
		return nil
	}
	v := int64(*p)
	return &v
}
