package jsonx_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"platform/pkg/jsonx"
)

// TestInt64SliceUnmarshal 覆盖纯数字、纯字符串、混合、空数组、null、非法元素。 | TestInt64SliceUnmarshal covers pure numbers, pure strings, mixed, empty array, null, and invalid elements.
func TestInt64SliceUnmarshal(t *testing.T) {
	cases := []struct {
		name    string
		input   string
		want    []int64
		wantNil bool
		wantErr string
	}{
		{name: "纯数字数组", input: `[1,2,3]`, want: []int64{1, 2, 3}},
		{name: "纯字符串数组", input: `["1","2","3"]`, want: []int64{1, 2, 3}},
		{name: "混合数组", input: `[1,"2",null,"",3]`, want: []int64{1, 2, 0, 0, 3}},
		{name: "带空白字符串", input: `[" 7 ", "8"]`, want: []int64{7, 8}},
		{name: "雪花ID字符串数组", input: `["262476251669762048","262476251669762049"]`, want: []int64{262476251669762048, 262476251669762049}},
		{name: "空数组", input: `[]`, want: []int64{}},
		{name: "null", input: `null`, wantNil: true},
		{name: "非法元素", input: `[1,"abc",3]`, wantErr: "第 2 个元素非法"},
		{name: "非法元素在首位", input: `["x"]`, wantErr: "第 1 个元素非法"},
		{name: "小数字符串元素", input: `["1.5"]`, wantErr: "第 1 个元素非法"},
		{name: "非数组形式", input: `"1,2"`, wantErr: "须为数组"},
		{name: "对象形式", input: `{"a":1}`, wantErr: "须为数组"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var s jsonx.Int64Slice
			err := json.Unmarshal([]byte(c.input), &s)
			if c.wantErr != "" {
				if err == nil {
					t.Fatalf("输入 %s 期望报错，实际得到 %v", c.input, s.Int64s())
				}
				if !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("错误信息应包含 %q，实际: %v", c.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("输入 %s 期望成功，实际报错: %v", c.input, err)
			}
			if c.wantNil {
				if s != nil {
					t.Fatalf("null 期望 nil，实际 %v", s.Int64s())
				}
				if s.Int64s() != nil {
					t.Fatalf("nil 切片的 Int64s() 期望 nil，实际 %v", s.Int64s())
				}
				return
			}
			if !reflect.DeepEqual(s.Int64s(), c.want) {
				t.Fatalf("输入 %s 期望 %v，实际 %v", c.input, c.want, s.Int64s())
			}
		})
	}
}

// TestInt64SliceMarshal 验证编码输出字符串数组且往返一致。 | TestInt64SliceMarshal verifies encoding outputs a string array and the round-trip is consistent.
func TestInt64SliceMarshal(t *testing.T) {
	s := jsonx.Int64Slice{1, 262476251669762048}
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("编码失败: %v", err)
	}
	if string(b) != `["1","262476251669762048"]` {
		t.Fatalf("期望字符串数组，实际 %s", b)
	}

	var back jsonx.Int64Slice
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatalf("往返解码失败: %v", err)
	}
	if !reflect.DeepEqual(back.Int64s(), []int64{1, 262476251669762048}) {
		t.Fatalf("往返不一致: %v", back.Int64s())
	}

	// nil 编码为空数组 | nil encoding is an empty array
	bn, err := json.Marshal(jsonx.Int64Slice(nil))
	if err != nil {
		t.Fatalf("nil 编码失败: %v", err)
	}
	if string(bn) != `[]` {
		t.Fatalf("nil 期望输出 []，实际 %s", bn)
	}
}

// TestInt64SliceInStruct 验证结构体字段（数组型 ID）的解码。 | TestInt64SliceInStruct verifies decoding of struct fields (array-type IDs).
func TestInt64SliceInStruct(t *testing.T) {
	type dto struct {
		RoleIDs jsonx.Int64Slice `json:"role_ids"`
		OrgID   jsonx.Int64      `json:"org_id"`
	}
	var d dto
	if err := json.Unmarshal([]byte(`{"role_ids":["3","4"],"org_id":"1"}`), &d); err != nil {
		t.Fatalf("解码失败: %v", err)
	}
	if len(d.RoleIDs) != 2 || d.RoleIDs[0].Int64() != 3 || d.RoleIDs[1].Int64() != 4 {
		t.Fatalf("role_ids 解析错误: %v", d.RoleIDs)
	}
	if d.OrgID.Int64() != 1 {
		t.Fatalf("org_id 期望 1，实际 %d", d.OrgID.Int64())
	}

	// 未提供数组字段时保持 nil | Keep nil when the array field is not provided
	var absent dto
	if err := json.Unmarshal([]byte(`{"org_id":1}`), &absent); err != nil {
		t.Fatalf("缺省解码失败: %v", err)
	}
	if absent.RoleIDs != nil {
		t.Fatalf("未提供的 role_ids 期望 nil，实际 %v", absent.RoleIDs)
	}

	// 非法元素在结构体上同样报错 | Illegal elements also cause errors on the structure
	var bad dto
	if err := json.Unmarshal([]byte(`{"role_ids":["3","abc"]}`), &bad); err == nil {
		t.Fatal("非法元素期望报错")
	} else if !strings.Contains(err.Error(), "第 2 个元素") {
		t.Fatalf("错误信息应指出元素序号，实际: %v", err)
	}
}
