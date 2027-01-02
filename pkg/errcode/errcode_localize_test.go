package errcode

import (
	"errors"
	"testing"

	"strata/pkg/i18n"
)

func TestCodeMessageFor(t *testing.T) {
	if got := CodeOK.MessageFor(i18n.LocaleZH); got != "成功" {
		t.Errorf("zh = %q", got)
	}
	if got := CodePermissionDenied.MessageFor(i18n.LocaleEN); got != "Permission denied" {
		t.Errorf("en = %q", got)
	}
}

func TestErrorLocalizedMessage(t *testing.T) {
	plain := New(CodeInvalidArgument, "")
	if got := plain.MessageFor(i18n.LocaleEN); got != "Invalid argument" {
		t.Errorf("plain en = %q", got)
	}
	if got := plain.MessageFor(i18n.LocaleZH); got != "参数不合法" {
		t.Errorf("plain zh = %q", got)
	}
	formatted := Newf(CodeInvalidArgument, "invalid path parameter %s", "id")
	if got := formatted.MessageFor(i18n.LocaleEN); got != "invalid path parameter id" {
		t.Errorf("formatted en = %q", got)
	}
	if formatted.Message() != "invalid path parameter id" {
		t.Errorf("raw en = %q", formatted.Message())
	}
	if got := formatted.MessageFor(i18n.LocaleZH); got != "路径参数 id 非法" {
		t.Errorf("formatted zh = %q", got)
	}
	if got := Localize(formatted, i18n.LocaleEN); got != "invalid path parameter id" {
		t.Errorf("Localize = %q", got)
	}
	if got := Localize(errors.New("raw failure"), i18n.LocaleEN); got != "raw failure" {
		t.Errorf("Localize raw = %q", got)
	}
}
