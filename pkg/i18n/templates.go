package i18n

import (
	"regexp"
	"sort"
	"strings"
)

// templateRule 把含格式化占位符的英文规范消息模板编译为正则，用于翻译运行时已拼接好的嵌套错误。 | templateRule compiles English canonical message templates with format verbs into regular expressions to translate nested errors already formatted at runtime.
type templateRule struct {
	re   *regexp.Regexp
	repl string
}

var templateRules []templateRule

var verbPattern = regexp.MustCompile(`%(?:%|[-+#0 ]*\d*(?:\.\d+)?[svdqfgxXTtbc])`)

func init() {
	type rawRule struct {
		litLen int
		re     *regexp.Regexp
		repl   string
	}
	var raws []rawRule
	for en, zh := range enToZh {
		verbs := verbPattern.FindAllString(en, -1)
		if len(verbs) == 0 {
			continue
		}
		var pattern strings.Builder
		pattern.WriteString("(?s)^")
		var repl strings.Builder
		argIdx := 0
		litLen := 0
		last := 0
		for _, loc := range verbPattern.FindAllStringIndex(en, -1) {
			seg := en[last:loc[0]]
			litLen += len([]rune(seg))
			pattern.WriteString(regexp.QuoteMeta(seg))
			verb := en[loc[0]:loc[1]]
			last = loc[1]
			if verb == "%%" {
				pattern.WriteString("%")
				repl.WriteString("%")
				continue
			}
			argIdx++
			switch {
			case strings.HasSuffix(verb, "q"):
				pattern.WriteString(`("(?:[^"\\]|\\.)*")`)
				repl.WriteString("${" + itoa(argIdx) + "}")
			case strings.HasSuffix(verb, "d"):
				pattern.WriteString(`(-?\d+)`)
				repl.WriteString("${" + itoa(argIdx) + "}")
			default:
				pattern.WriteString(`(.+?)`)
				repl.WriteString("${" + itoa(argIdx) + "}")
			}
		}
		tail := en[last:]
		litLen += len([]rune(tail))
		pattern.WriteString(regexp.QuoteMeta(tail))
		pattern.WriteString("$")
		// 中文模板中的占位符按相同顺序替换为捕获组引用。 | Placeholders in the Chinese template are replaced by capture references in the same order.
		zhRepl := zh
		idx := 0
		zhRepl = verbPattern.ReplaceAllStringFunc(zhRepl, func(v string) string {
			if v == "%%" {
				return "%"
			}
			idx++
			return "${" + itoa(idx) + "}"
		})
		re, err := regexp.Compile(pattern.String())
		if err != nil {
			continue
		}
		raws = append(raws, rawRule{litLen: litLen, re: re, repl: zhRepl})
	}
	// 字面量更长的模板更具体，优先匹配。 | Templates with more literal characters are more specific and matched first.
	sort.SliceStable(raws, func(i, j int) bool { return raws[i].litLen > raws[j].litLen })
	templateRules = make([]templateRule, 0, len(raws))
	for _, r := range raws {
		templateRules = append(templateRules, templateRule{re: r.re, repl: r.repl})
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

// translateTemplate 用词典中的英文模板匹配已格式化文本并返回中文结果。 | translateTemplate matches formatted text against English templates in the dictionary and returns the Chinese result.
func translateTemplate(en string) (string, bool) {
	for _, rule := range templateRules {
		if rule.re.MatchString(en) {
			return rule.re.ReplaceAllString(en, rule.repl), true
		}
	}
	return en, false
}
