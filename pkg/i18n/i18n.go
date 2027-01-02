// Package i18n 提供接口响应消息的中英文切换能力。 | Package i18n provides Chinese/English switching for API response messages.
//
// 约定：源码中的消息使用英文作为规范文案，中文模式下通过 enToZh 词典翻译； | Convention: messages in source use English as the canonical text, and are translated through the enToZh dictionary in Chinese mode;
// 请求语言由 Accept-Language 头决定（或由中间件写入 context），未携带时默认中文。 | The request language is determined by the Accept-Language header (or written into context by middleware) and defaults to Chinese.
package i18n

import (
	"context"
	"net/http"
	"strconv"
	"strings"
)

// Locale 是界面/响应语言。 | Locale is the UI/response language.
type Locale string

const (
	// LocaleZH 表示中文。 | LocaleZH means Chinese.
	LocaleZH Locale = "zh"
	// LocaleEN 表示英文。 | LocaleEN means English.
	LocaleEN Locale = "en"
)

type localeKey struct{}

// WithLocale 把语言写入 context。 | WithLocale writes the locale into the context.
func WithLocale(ctx context.Context, l Locale) context.Context {
	return context.WithValue(ctx, localeKey{}, l)
}

// FromContext 从 context 读取语言，缺省为中文。 | FromContext reads the locale from context, defaulting to Chinese.
func FromContext(ctx context.Context) Locale {
	if ctx != nil {
		if l, ok := ctx.Value(localeKey{}).(Locale); ok {
			if l == LocaleEN {
				return LocaleEN
			}
			if l == LocaleZH {
				return LocaleZH
			}
		}
	}
	return LocaleZH
}

// ParseAcceptLanguage 按 q 权重解析 Accept-Language，仅识别 zh / en，缺省中文。 | ParseAcceptLanguage parses Accept-Language by q weight, recognizes only zh / en, defaults to Chinese.
func ParseAcceptLanguage(header string) Locale {
	best := LocaleZH
	bestQ := 0.0
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		fields := strings.Split(part, ";")
		tag := strings.ToLower(strings.TrimSpace(fields[0]))
		q := 1.0
		for _, f := range fields[1:] {
			f = strings.TrimSpace(f)
			if strings.HasPrefix(f, "q=") {
				if v, err := strconv.ParseFloat(strings.TrimPrefix(f, "q="), 64); err == nil {
					q = v
				}
			}
		}
		if q <= 0 || q <= bestQ {
			continue
		}
		switch {
		case strings.HasPrefix(tag, "en"):
			best = LocaleEN
			bestQ = q
		case strings.HasPrefix(tag, "zh"):
			best = LocaleZH
			bestQ = q
		}
	}
	return best
}

// FromHeader 根据请求头解析语言，优先读取 X-Locale 便于显式指定。 | FromHeader resolves the locale from headers, preferring X-Locale for explicit selection.
func FromHeader(h http.Header) Locale {
	if h == nil {
		return LocaleZH
	}
	if v := strings.TrimSpace(h.Get("X-Locale")); v != "" {
		v = strings.ToLower(v)
		if strings.HasPrefix(v, "en") {
			return LocaleEN
		}
		if strings.HasPrefix(v, "zh") {
			return LocaleZH
		}
	}
	if al := h.Get("Accept-Language"); al != "" {
		return ParseAcceptLanguage(al)
	}
	return LocaleZH
}

// FromRequest 解析请求语言：优先已写入 context 的语言，其次读取请求头。 | FromRequest resolves the request locale: prefer the one in context, then request headers.
func FromRequest(r *http.Request) Locale {
	if r == nil {
		return LocaleZH
	}
	if l, ok := r.Context().Value(localeKey{}).(Locale); ok {
		return l
	}
	return FromHeader(r.Header)
}

// HeaderValue 返回写入 Accept-Language 的标准值。 | HeaderValue returns the standard Accept-Language value to send.
func HeaderValue(l Locale) string {
	if l == LocaleEN {
		return "en-US"
	}
	return "zh-CN"
}

// T 按语言翻译英文规范消息：英文模式返回原文，中文模式查词典，未收录时回退原文。 | T translates an English canonical message by locale: returns the original in English mode, looks up the dictionary in Chinese mode, and falls back to the original when missing.
func T(locale Locale, en string) string {
	if locale != LocaleZH || en == "" {
		return en
	}
	if zh, ok := enToZh[en]; ok {
		return zh
	}
	if zh, ok := translateTemplate(en); ok {
		return zh
	}
	return en
}

// localeWriter 包装 ResponseWriter 并携带本次请求语言，供只拿到 w 的响应函数读取。 | localeWriter wraps ResponseWriter and carries the request locale for response helpers that only receive w.
type localeWriter struct {
	http.ResponseWriter
	locale Locale
}

func (w *localeWriter) Locale() Locale { return w.locale }

// Unwrap 支持 http.ResponseController 访问底层 writer。 | Unwrap supports http.ResponseController accessing the underlying writer.
func (w *localeWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// LocaleOfWriter 读取包装在 ResponseWriter 中的语言，缺省中文。 | LocaleOfWriter reads the locale wrapped in ResponseWriter, defaulting to Chinese.
func LocaleOfWriter(w http.ResponseWriter) Locale {
	if w != nil {
		if lw, ok := w.(interface{ Locale() Locale }); ok {
			if l := lw.Locale(); l == LocaleEN {
				return l
			}
		}
	}
	return LocaleZH
}

// Middleware 解析请求语言并写入 context 与 ResponseWriter，供消息翻译使用。 | Middleware parses the request locale and stores it in context and ResponseWriter for message translation.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		loc := FromHeader(r.Header)
		lw := &localeWriter{ResponseWriter: w, locale: loc}
		next.ServeHTTP(lw, r.WithContext(WithLocale(r.Context(), loc)))
	})
}

// Lookup 查询英文规范消息的中文译文。 | Lookup looks up the Chinese translation of an English canonical message.
func Lookup(en string) (string, bool) {
	zh, ok := enToZh[en]
	return zh, ok
}
