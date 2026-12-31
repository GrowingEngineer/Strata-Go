// Package errcode 提供平台统一的业务错误码，以及到 HTTP 状态码、 | The package errcode provides platform-unified business error codes, as well as mapping to HTTP status codes,
// gRPC 状态码的稳定映射。业务层只返回 *Error，由 gateway 统一转成响应。 | Stable mapping of gRPC status codes. The business layer only returns *Error, which is uniformly converted into a response by the gateway.
package errcode

import (
	"context"
	"errors"
	"fmt"
	"net/http"
)

// Code 是平台统一错误码。前三位对齐 HTTP 语义，末两位为业务细分。 | Code is the unified error code for the platform. The first three digits align with HTTP semantics, the last two for business subdivisions.
type Code int32

// 平台通用错误码，业务错误码在此基础上按模块分段扩展。 | Platform general error codes, business error codes are extended based on this according to modules.
const (
	CodeOK                 Code = 0
	CodeInvalidArgument    Code = 40001
	CodeUnauthenticated    Code = 40101
	CodeTokenExpired       Code = 40102
	CodePermissionDenied   Code = 40301
	CodeNotFound           Code = 40401
	CodeConflict           Code = 40901
	CodeFailedPrecondition Code = 41201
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

// Message 返回错误码的中文默认描述。 | Message returns the default Chinese description of the error code.
func (c Code) Message() string {
	switch c {
	case CodeOK:
		return "成功"
	case CodeInvalidArgument:
		return "参数不合法"
	case CodeUnauthenticated:
		return "未认证"
	case CodeTokenExpired:
		return "登录已过期"
	case CodePermissionDenied:
		return "无访问权限"
	case CodeNotFound:
		return "资源不存在"
	case CodeConflict:
		return "资源冲突"
	case CodeFailedPrecondition:
		return "前置条件不满足"
	case CodeResourceExhausted:
		return "请求过于频繁"
	case CodeInternal:
		return "服务内部错误"
	case CodeNotImplemented:
		return "功能尚未实现"
	case CodeUnavailable:
		return "服务暂不可用"
	case CodeDeadlineExceeded:
		return "请求超时"
	default:
		return "未知错误"
	}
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
	case CodeFailedPrecondition:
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

// Error 是平台统一业务错误。 | Error is a platform-wide business error.
type Error struct {
	code  Code
	msg   string
	cause error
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
	return New(code, fmt.Sprintf(format, args...))
}

// Code 返回错误码。 | Code returns an error code.
func (e *Error) Code() Code { return e.code }

// Message 返回错误描述。 | Message returns error description.
func (e *Error) Message() string { return e.msg }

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
		return New(CodeInvalidArgument, "请求已取消").WithCause(err)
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
