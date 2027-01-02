// Package errcode 提供平台统一的业务错误码，以及到 HTTP 状态码、 | The package errcode provides strata-unified business error codes, as well as mapping to HTTP status codes,
// gRPC 状态码的稳定映射。业务层只返回 *Error，由 gateway 统一转成响应。 | Stable mapping of gRPC status codes. The business layer only returns *Error, which is uniformly converted into a response by the gateway.
package errcode

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"strata/pkg/i18n"
)

// Code 是平台统一错误码。前三位对齐 HTTP 语义，末两位为业务细分。 | Code is the unified error code for the strata. The first three digits align with HTTP semantics, the last two for business subdivisions.
type Code int32

// 平台通用错误码，业务错误码在此基础上按模块分段扩展。 | Strata general error codes, business error codes are extended based on this according to modules.
const (
	CodeOK                 Code = 0
	CodeInvalidArgument    Code = 40001
	CodeUnauthenticated    Code = 40101
	CodeTokenExpired       Code = 40102
	CodePermissionDenied   Code = 40301
	CodeNotFound           Code = 40401
	CodeConflict           Code = 40901
	CodeFailedPrecondition Code = 41201
	CodeGone               Code = 41001
	CodeResourceExhausted  Code = 42901
	CodeInternal           Code = 50001
	CodeNotImplemented     Code = 50101
	CodeUnavailable        Code = 50301
	CodeDeadlineExceeded   Code = 50401
)

// gRPC canonical status code，避免为骨架引入 grpc 依赖， | gRPC canonical status code, avoid introducing gRPC dependencies for the skeleton,
// 数值与 google.golang.org/grpc/codes 保持一一对应。 | The numeric values correspond one-to-one with google.golang.org/grpc/codes.
const (
	grpcOK                 int32 = 0
	grpcInvalidArgument    int32 = 3
	grpcDeadlineExceeded   int32 = 4
	grpcNotFound           int32 = 5
	grpcAlreadyExists      int32 = 6
	grpcPermissionDenied   int32 = 7
	grpcResourceExhausted  int32 = 8
	grpcFailedPrecondition int32 = 9
	grpcUnimplemented      int32 = 12
	grpcInternal           int32 = 13
	grpcUnavailable        int32 = 14
	grpcUnauthenticated    int32 = 16
)

// Message 返回错误码的英文默认描述（源码规范文案）。 | Message returns the default English description of the error code (canonical source message).
// 需要按用户语言切换时使用 MessageFor（或 Error.MessageFor）。 | Use MessageFor (or Error.MessageFor) when switching by user locale.
func (c Code) Message() string {
	switch c {
	case CodeOK:
		return "Success"
	case CodeInvalidArgument:
		return "Invalid argument"
	case CodeUnauthenticated:
		return "Unauthenticated"
	case CodeTokenExpired:
		return "Session expired"
	case CodePermissionDenied:
		return "Permission denied"
	case CodeNotFound:
		return "Resource not found"
	case CodeConflict:
		return "Resource conflict"
	case CodeGone:
		return "Resource expired or does not exist"
	case CodeFailedPrecondition:
		return "Precondition failed"
	case CodeResourceExhausted:
		return "Too many requests"
	case CodeInternal:
		return "Internal service error"
	case CodeNotImplemented:
		return "Not implemented"
	case CodeUnavailable:
		return "Service unavailable"
	case CodeDeadlineExceeded:
		return "Request timed out"
	default:
		return "Unknown error"
	}
}

// MessageFor 按语言返回错误码默认描述。 | MessageFor returns the default error code description by locale.
func (c Code) MessageFor(locale i18n.Locale) string {
	return i18n.T(locale, c.Message())
}

// HTTPStatus 返回错误码对应的 HTTP 状态码。 | HTTPStatus returns the HTTP status code corresponding to the error code.
func (c Code) HTTPStatus() int {
	switch c {
	case CodeOK:
		return http.StatusOK
	case CodeInvalidArgument:
		return http.StatusBadRequest
	case CodeUnauthenticated, CodeTokenExpired:
		return http.StatusUnauthorized
	case CodePermissionDenied:
		return http.StatusForbidden
	case CodeNotFound:
		return http.StatusNotFound
	case CodeConflict:
		return http.StatusConflict
	case CodeGone:
		return http.StatusGone
	case CodeFailedPrecondition:
		return http.StatusPreconditionFailed
	case CodeResourceExhausted:
		return http.StatusTooManyRequests
	case CodeNotImplemented:
		return http.StatusNotImplemented
	case CodeUnavailable:
		return http.StatusServiceUnavailable
	case CodeDeadlineExceeded:
		return http.StatusGatewayTimeout
	case CodeInternal:
		return http.StatusInternalServerError
	default:
		return http.StatusInternalServerError
	}
}

// GRPCCode 返回错误码对应的 gRPC canonical 状态码（数值）�� | GRPCCode returns the error code corresponding to the gRPC canonical status code (numeric)
func (c Code) GRPCCode() int32 {
	switch c {
	case CodeOK:
		return grpcOK
	case CodeInvalidArgument:
		return grpcInvalidArgument
	case CodeUnauthenticated, CodeTokenExpired:
		return grpcUnauthenticated
	case CodePermissionDenied:
		return grpcPermissionDenied
	case CodeNotFound:
		return grpcNotFound
	case CodeConflict:
		return grpcAlreadyExists
	case CodeGone, CodeFailedPrecondition:
		return grpcFailedPrecondition
	case CodeResourceExhausted:
		return grpcResourceExhausted
	case CodeNotImplemented:
		return grpcUnimplemented
	case CodeUnavailable:
		return grpcUnavailable
	case CodeDeadlineExceeded:
		return grpcDeadlineExceeded
	case CodeInternal:
		return grpcInternal
	default:
		return grpcInternal
	}
}

// Error 是平台统一业务错误。 | Error is a strata-wide business error.
type Error struct {
	code  Code
	msg   string
	cause error
	// format/args 保留 Newf 的原始模板与参数，便于按语言重新格式化。 | format/args keep the original template and arguments from Newf so messages can be reformatted per locale.
	format string
	args   []any
}

// New 构造一个业务错误。 | New constructs a business error.
func New(code Code, msg string) *Error {
	if msg == "" {
		msg = code.Message()
	}
	return &Error{code: code, msg: msg}
}

// Newf 构造带格式化描述的业务错误。 | Newf constructs business errors with formatted descriptions.
func Newf(code Code, format string, args ...any) *Error {
	return &Error{code: code, msg: fmt.Sprintf(format, args...), format: format, args: args}
}

// Code 返回错误码。 | Code returns an error code.
func (e *Error) Code() Code { return e.code }

// Message 返回错误描述（英文规范文案）。 | Message returns the error description (canonical English text).
func (e *Error) Message() string { return e.msg }

// MessageFor 按语言返回错误描述；Newf 构造的错误会先按语言翻译模板再代入参数。 | MessageFor returns the error description by locale; errors built by Newf translate the template for the locale before applying arguments.
func (e *Error) MessageFor(locale i18n.Locale) string {
	if locale == i18n.LocaleZH {
		if e.format != "" {
			if tpl, ok := i18n.Lookup(e.format); ok {
				args := make([]any, len(e.args))
				for i, arg := range e.args {
					args[i] = localizeArg(locale, arg)
				}
				return fmt.Sprintf(tpl, args...)
			}
		}
		return i18n.T(locale, e.msg)
	}
	if e.format != "" {
		args := make([]any, len(e.args))
		for i, arg := range e.args {
			args[i] = localizeArg(locale, arg)
		}
		return fmt.Sprintf(e.format, args...)
	}
	return e.msg
}

// localizeArg 对参数中的消息文本按词典翻译，数据值未收录时保持原样。 | localizeArg translates message text among arguments via the dictionary and leaves data values unchanged when not found.
func localizeArg(locale i18n.Locale, arg any) any {
	switch v := arg.(type) {
	case string:
		return i18n.T(locale, v)
	case error:
		var e *Error
		if errors.As(v, &e) {
			return e.MessageFor(locale)
		}
		return i18n.T(locale, v.Error())
	default:
		return arg
	}
}

// Localize 按语言返回任意错误的展示文本，保留非业务错误的原始信息。 | Localize returns the display text of any error by locale, preserving raw details for non-business errors.
func Localize(err error, locale i18n.Locale) string {
	if err == nil {
		return ""
	}
	var e *Error
	if errors.As(err, &e) {
		return e.MessageFor(locale)
	}
	return i18n.T(locale, err.Error())
}

// Error 实现 error 接口，输出形如 `40001: 参数不合法`。 | Error implements the error interface, outputting in the form `40001: invalid parameter`.
func (e *Error) Error() string {
	if e.cause != nil {
		return fmt.Sprintf("%d: %s: %v", e.code, e.msg, e.cause)
	}
	return fmt.Sprintf("%d: %s", e.code, e.msg)
}

// Unwrap 支持 errors.Is / errors.As 穿透到底层错误。 | Unwrap supports errors.Is / errors.As to penetrate down to the underlying error.
func (e *Error) Unwrap() error { return e.cause }

// WithCause 附加底层错误，便于日志记录原始堆栈。 | WithCause adds the underlying error, making it easier to log the original stack trace.
func (e *Error) WithCause(err error) *Error {
	clone := *e
	clone.cause = err
	return &clone
}

// Is 支持按错误码比较：errors.Is(err, errcode.New(errcode.CodeNotFound, ""))。 | Supports comparison by error code: errors.Is(err, errcode.New(errcode.CodeNotFound, ""))。
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.code == e.code
}

// HTTPStatus 返回该错误的 HTTP 状态码。 | HTTPStatus returns the HTTP status code for that error.
func (e *Error) HTTPStatus() int { return e.code.HTTPStatus() }

// GRPCCode 返回该错误的 gRPC 状态码。 | GRPCCode returns the gRPC status code for this error.
func (e *Error) GRPCCode() int32 { return e.code.GRPCCode() }

// From 把任意 error 归一成 *Error，未识别的一律视为内部错误。 | Normalize any error into *Error, and treat all unrecognized ones as internal errors.
func From(err error) *Error {
	if err == nil {
		return nil
	}
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return New(CodeDeadlineExceeded, "").WithCause(err)
	case errors.Is(err, context.Canceled):
		return New(CodeInvalidArgument, "request was canceled").WithCause(err)
	}
	return New(CodeInternal, "").WithCause(err)
}

// Is 判断 err 是否属于指定错误码。 | Check whether err belongs to the specified error code.
func Is(err error, code Code) bool {
	var e *Error
	if errors.As(err, &e) {
		return e.code == code
	}
	return false
}
