package service

import (
	"regexp"
	"strings"
)

// placeholderPattern 匹配 {{var}}、{{ .var }}、{{.var}} 三种占位写法。 | placeholderPattern matches three placeholder formats: {{var}}, {{ .var }}, and {{.var}}.
var placeholderPattern = regexp.MustCompile(`\{\{\s*\.?([A-Za-z0-9_]+)\s*\}\}`)

// Render 用变量表渲染模板占位，返回渲染结果与未提供取值的占位名。 | Render renders template placeholders using a variable table, returning the rendering result and the names of placeholders without provided values.
// 未提供的占位保持原样，便于调用方发现变量缺失而不是静默吞掉。 | Placeholders not provided remain as they are, so that the caller can detect missing variables instead of silently ignoring them.
func Render(tpl string, vars map[string]string) (string, []string) {
	if tpl == "" {
		return "", nil
	}
	if len(vars) == 0 {
		// 无变量时不改动原文，但仍需报告未解析的占位。 | When there are no variables, the original text is not modified, but unresolved placeholders still must be reported.
		var missing []string
		for _, m := range placeholderPattern.FindAllStringSubmatch(tpl, -1) {
			missing = append(missing, m[1])
		}
		return tpl, dedupe(missing)
	}
	var missing []string
	out := placeholderPattern.ReplaceAllStringFunc(tpl, func(s string) string {
		m := placeholderPattern.FindStringSubmatch(s)
		if len(m) < 2 {
			return s
		}
		if v, ok := vars[m[1]]; ok {
			return v
		}
		missing = append(missing, m[1])
		return s
	})
	return out, dedupe(missing)
}

// dedupe 去重并保持出现顺序，同时跳过空值。 | Dedupe to remove duplicates while preserving order, and skip empty values.
func dedupe(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}
