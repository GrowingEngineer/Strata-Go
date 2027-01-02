package i18n

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestParseAcceptLanguage(t *testing.T) {
	cases := []struct {
		header string
		want   Locale
	}{
		{"", LocaleZH},
		{"en-US,en;q=0.9", LocaleEN},
		{"zh-CN,zh;q=0.9,en;q=0.8", LocaleZH},
		{"fr-FR,en;q=0.5", LocaleEN},
		{"en;q=0.4,zh;q=0.9", LocaleZH},
	}
	for _, c := range cases {
		if got := ParseAcceptLanguage(c.header); got != c.want {
			t.Errorf("ParseAcceptLanguage(%q)=%v want %v", c.header, got, c.want)
		}
	}
}

func TestTranslateExactPatternAndTemplate(t *testing.T) {
	if got := T(LocaleEN, "Permission denied"); got != "Permission denied" {
		t.Errorf("en should keep original, got %q", got)
	}
	if got := T(LocaleZH, "Permission denied"); got != "无访问权限" {
		t.Errorf("exact zh translation got %q", got)
	}
	if got := T(LocaleZH, "Dictionary demo does not exist"); got != "字典 demo 不存在" {
		t.Errorf("dynamic pattern translation got %q", got)
	}
	if got := T(LocaleZH, "field amount must be a number"); got != "字段 amount 必须是数值" {
		t.Errorf("template translation got %q", got)
	}
	if got := T(LocaleZH, "plain text"); got != "plain text" {
		t.Errorf("unknown en text should stay unchanged, got %q", got)
	}
}

func TestMiddlewareSetsLocale(t *testing.T) {
	var got Locale
	var writerLocale Locale
	h := Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = FromContext(r.Context())
		writerLocale = LocaleOfWriter(w)
		if FromRequest(r) != LocaleEN {
			t.Errorf("FromRequest should return en")
		}
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	h.ServeHTTP(httptest.NewRecorder(), req)
	if got != LocaleEN || writerLocale != LocaleEN {
		t.Errorf("locale not propagated: ctx=%v writer=%v", got, writerLocale)
	}
	if got := FromContext(context.Background()); got != LocaleZH {
		t.Errorf("default context locale should be zh, got %v", got)
	}
}

func TestTranslateNestedValidatorMessage(t *testing.T) {
	cases := map[string]string{
		"field amount must be a number":      "字段 amount 必须是数值",
		"field 姓名 must be a string":          "字段 姓名 必须是字符串",
		"schema: unsupported format \"foo\"": "schema: 不支持的 format \"foo\"",
		"Dictionary 财务 does not exist":       "字典 财务 不存在",
		"cumulative actual cost 100 exceeds the budget cap (budget 200 at 50%, cap 150); current balance 20": "累计实际成本 100 超过预算上限（预算 200 的 50%，上限 150），当前余额 20",
	}
	for en, want := range cases {
		if got := T(LocaleZH, en); got != want {
			t.Errorf("T(%q)=%q want %q", en, got, want)
		}
	}
}

func TestDynamicMessageTemplates(t *testing.T) {
	cases := map[string]string{
		"Dictionary code fin_currency already exists":                               "字典编码 fin_currency 已存在",
		"Dictionary fin_status does not exist":                                      "字典 fin_status 不存在",
		"Item value CNY already exists in the same dictionary":                      "条目值 CNY 在同一字典下已存在",
		"Expense claim number already exists: BX2026010001":                         "报销单号已存在: BX2026010001",
		"Expense claim does not exist: BX2026010001":                                "报销单不存在: BX2026010001",
		"A budget already exists for the same organization, year and subject: 6602": "同一组织、年度、科目的预算已存在: 6602",
		"Subject does not exist: 6602":                                              "科目不存在: 6602",
		"Subject code already exists: 6602":                                         "科目编码已存在: 6602",
		"Period 2026-01 is not initialized":                                         "期间 2026-01 未初始化",
		"Invoice number already exists: FP20260101":                                 "发票号已存在: FP20260101",
		"Payment order number already exists: FK2026010001":                         "付款单号已存在: FK2026010001",
		"Voucher number already exists: JZ-2026-01-0001":                            "凭证号已存在: JZ-2026-01-0001",
		"Voucher does not exist: JZ-2026-01-0001":                                   "凭证不存在: JZ-2026-01-0001",
		"downstream returned HTTP 502":                                              "下游返回 HTTP 502",
		"record already exists":                                                     "记录已存在",
	}
	for en, want := range cases {
		if got := T(LocaleZH, en); got != want {
			t.Errorf("T(zh, %q)=%q want %q", en, got, want)
		}
		if got := T(LocaleEN, en); got != en {
			t.Errorf("T(en, %q)=%q want original", en, got)
		}
	}
}
