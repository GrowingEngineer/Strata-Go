package jsonx

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
)

// Int64Slice 是可以从 JSON 数字数组或字符串数组解码的 []int64。 | Int64Slice is a []int64 that can be decoded from a JSON array of numbers or a JSON array of strings.
//
// 兼容规则与 Int64 一致：元素可以是数字或字符串，字符串先裁剪首尾空白； | Compatibility rules are consistent with Int64: elements can be numbers or strings, and strings are trimmed of leading and trailing whitespace first;
// 元素为 null 或空字符串时按 0 处理；非法元素返回错误并指出第几个元素非法。 | Treat elements as 0 if they are null or empty strings; return an error for invalid elements and indicate which element is invalid.
type Int64Slice []Int64

// Int64s 返回标准库 []int64，用于向 service/repo 层传参。 | Int64s returns the standard library []int64, used to pass parameters to service/repo layers.
// nil 保持 nil，空数组返回空切片（非 nil），与解码 JSON 的原始语义一致。 | nil remains nil, an empty array returns an empty slice (non-nil), consistent with the original semantics of decoding JSON.
func (s Int64Slice) Int64s() []int64 {
	if s == nil {
		return nil
	}
	out := make([]int64, len(s))
	for i, v := range s {
		out[i] = v.Int64()
	}
	return out
}

// UnmarshalJSON 实现 json.Unmarshaler。 | UnmarshalJSON implements json.Unmarshaler.
//
// 兼容形态： | Compatible forms:
//   - [1,2]            数字数组； | - [1,2]            Numeric array;
//   - ["1","2"]        字符串数组； | - ["1","2"] string array;
//   - [1,"2",null,""]  混合形态，null 与空串按 0； | - [1,"2",null,""] Mixed form, null and empty string are treated as 0;
//   - []               空数组，结果为长度 0 的非 nil 切片； | - []               An empty array, resulting in a non-nil slice of length 0;
//   - null             结果为 nil（与 []int64 的默认解码语义一致）。 | - null             The result is nil (consistent with the default decoding semantics of []int64).
//
// 非数组或含非法元素时返回错误，错误信息包含元素序号，便于定位字段。 | If not an array or containing invalid elements, returns an error; the error message includes element index for easy field location.
func (s *Int64Slice) UnmarshalJSON(data []byte) error {
	b := bytes.TrimSpace(data)
	if len(b) == 0 || string(b) == "null" {
		*s = nil
		return nil
	}
	var raws []json.RawMessage
	if err := json.Unmarshal(b, &raws); err != nil {
		return fmt.Errorf("jsonx: 整数数组 %s 非法，须为数组: %w", clipText(b), err)
	}
	out := make(Int64Slice, 0, len(raws))
	for i, raw := range raws {
		var v Int64
		if err := v.UnmarshalJSON(raw); err != nil {
			return fmt.Errorf("jsonx: 第 %d 个元素非法: %w", i+1, err)
		}
		out = append(out, v)
	}
	*s = out
	return nil
}

// MarshalJSON 实现 json.Marshaler，输出字符串数组，与 Int64 的编码策略一致 | MarshalJSON implements json.Marshaler, outputting an array of strings, consistent with the encoding strategy of Int64
// （雪花 ID 超出 JS 安全整数范围，统一以字符串传输保证精度）。 | (Snowflake ID exceeds the JS safe integer range, and is uniformly transmitted as a string to ensure precision).
// nil 输出空数组 []，便于前端直接遍历。 | nil outputs an empty array [], making it convenient for the front end to iterate directly.
func (s Int64Slice) MarshalJSON() ([]byte, error) {
	out := make([]string, len(s))
	for i, v := range s {
		out[i] = strconv.FormatInt(v.Int64(), 10)
	}
	return json.Marshal(out)
}

// clipText 截断过长原文，避免错误信息里塞入超大请求体。 | clipText truncates overly long original text to avoid huge request bodies in the error message.
func clipText(b []byte) string {
	const max = 64
	if len(b) > max {
		return string(b[:max]) + "..."
	}
	return string(b)
}
