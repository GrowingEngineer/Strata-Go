package service

import "testing"

// TestRender 校验 {{var}} / {{ .var }} / {{.var}} 三种占位写法与缺失变量上报。 | TestRender checks {{var}} / {{ .var }} / {{.var}} three placeholder syntaxes and reporting of missing variables.
func TestRender(t *testing.T) {
	cases := []struct {
		name      string
		tpl       string
		vars      map[string]string
		want      string
		missingNo int
	}{
		{
			name: "点号加花括号",
			tpl:  "尊敬的用户，流程【{{.taskName}}】已分配，请于 {{.dueDate}} 前处理。",
			vars: map[string]string{"taskName": "费用报销", "dueDate": "2026-12-26"},
			want: "尊敬的用户，流程【费用报销】已分配，请于 2026-12-26 前处理。",
		},
		{
			name: "无点号写法",
			tpl:  "标题：{{taskName}}",
			vars: map[string]string{"taskName": "采购申请"},
			want: "标题：采购申请",
		},
		{
			name: "带空格写法",
			tpl:  "结果 {{ .result }}",
			vars: map[string]string{"result": "通过"},
			want: "结果 通过",
		},
		{
			name:      "缺失变量保留原占位并上报",
			tpl:       "您好 {{.name}}",
			vars:      map[string]string{},
			want:      "您好 {{.name}}",
			missingNo: 1,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, missing := Render(c.tpl, c.vars)
			if got != c.want {
				t.Fatalf("Render = %q, want %q", got, c.want)
			}
			if len(missing) != c.missingNo {
				t.Fatalf("missing = %v, want %d 项", missing, c.missingNo)
			}
		})
	}
}
