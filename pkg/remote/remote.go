// Package remote 提供 internal service 之间的轻量 HTTP 客户端。 | Package remote provides a lightweight HTTP client between internal services.
//
// 能力： | Capabilities:
//  1. 用户 JWT 透传：调用方把当前请求携带的用户令牌原样带给下游，保证下游按真实用户鉴权； | 1. User JWT pass-through: the caller passes the user token carried in the current request to the downstream as-is, ensuring that the downstream performs authentication based on the real user;
//  2. 超时控制：客户端级默认超时 + 单次调用可覆盖； | 2. Timeout control: client-level default timeout + per-call override;
//  3. 错误码透传：下游统一响应 envelope（code/message/data）中的业务错误码原样返回为 pkg/errcode； | 3. Error codes are passed through: downstream uniformly responds with the envelope (code/message/data), and business error codes are returned as pkg/errcode;
//  4. Trace 透传：从 context 提取 OpenTelemetry SpanContext 写入 X-Trace-Id，并向下游传播 traceparent。 | 4. Trace pass-through: extracts OpenTelemetry SpanContext from context, writes to X-Trace-Id, and propagates traceparent downstream.
package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/otel/trace"

	"strata/pkg/errcode"
	"strata/pkg/i18n"
)

// HeaderTraceID 是平台内部约定的链路标识头，gateway 与各服务复用同一名称。 | HeaderTraceID is a link identification header agreed upon internally within the strata, and the gateway and various services reuse the same name.
const HeaderTraceID = "X-Trace-Id"

// DefaultTimeout 是单次内部调用的默认超时时间。 | DefaultTimeout is the default timeout for a single internal call.
const DefaultTimeout = 5 * time.Second

// maxResponseBytes 限制下游响应体读取大小，避免异常响应占满内存。 | maxResponseBytes limits the size of downstream response body reads to prevent abnormal responses from consuming memory.
const maxResponseBytes = 4 << 20

// envelope 是平台统一的 HTTP 响应结构。 | Envelope is the strata's unified HTTP response structure.
type envelope struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

// Client 是面向单个下游服务的轻量客户端。 | Client is a lightweight client oriented towards a single downstream service.
type Client struct {
	name    string
	baseURL string
	hc      *http.Client
	timeout time.Duration
}

// Option 定制客户端行为。 | Option customizes client behavior.
type Option func(*Client)

// WithName 设置服务名（仅用于错误信息可读性）。 | WithName sets the service name (only for error message readability).
func WithName(name string) Option {
	return func(c *Client) { c.name = name }
}

// WithTimeout 设置单次调用默认超时。 | WithTimeout sets the default timeout for a single call.
func WithTimeout(d time.Duration) Option {
	return func(c *Client) {
		if d > 0 {
			c.timeout = d
		}
	}
}

// WithHTTPClient 复用外部 http.Client（如共享连接池）。 | WithHTTPClient reuses an external http.Client (such as a shared connection pool).
func WithHTTPClient(hc *http.Client) Option {
	return func(c *Client) {
		if hc != nil {
			c.hc = hc
		}
	}
}

// New 创建指向 baseURL 的内部服务客户端。 | New creates an internal service client pointing to baseURL.
func New(baseURL string, opts ...Option) *Client {
	c := &Client{
		name:    "remote",
		baseURL: strings.TrimRight(baseURL, "/"),
		timeout: DefaultTimeout,
	}
	for _, opt := range opts {
		opt(c)
	}
	if c.hc == nil {
		c.hc = &http.Client{}
	}
	return c
}

// Name 返回客户端名称。 | Name returns the client name.
func (c *Client) Name() string { return c.name }

// BaseURL 返回下游服务基地址。 | BaseURL returns the base URL of the downstream service.
func (c *Client) BaseURL() string { return c.baseURL }

// Request 描述一次内部调用。 | Request describes an internal call.
type Request struct {
	// Method 为 HTTP 方法，默认 GET。 | Method is the HTTP method, default GET.
	Method string
	// Path 是以 / 开头的路径，例如 /api/v1/workflow/instances。 | Path is a path starting with /, e.g., /api/v1/workflow/instances.
	Path string
	// Query 是查询参数。 | Query is the query parameter.
	Query url.Values
	// Body 会被 JSON 序列化（nil 表示无请求体）。 | The body will be serialized to JSON (nil indicates no request body).
	Body any
	// Token 是当前用户 JWT，非空时写入 Authorization: Bearer。 | Token is the current user's JWT; if non-empty, it writes into Authorization: Bearer.
	Token string
	// Timeout 覆盖客户端默认超时。 | Timeout overrides the client's default timeout.
	Timeout time.Duration
	// Header 追加自定义请求头。 | Header appends custom request headers.
	Header map[string]string
}

// Do 执行调用并把 data 反序列化到 out（out 为 nil 时忽略响应体）。 | Do executes a call and deserializes the data into out (when out is nil, the response body is ignored).
// 下游返回非 0 业务码或非 2xx 状态时，返回携带相同错误码的 *errcode.Error。 | When the downstream returns a non-zero business code or non-2xx status, it returns *errcode.Error with the same error code.
func (c *Client) Do(ctx context.Context, req Request, out any) error {
	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = http.MethodGet
	}

	endpoint := c.baseURL + req.Path
	if len(req.Query) > 0 {
		endpoint += "?" + req.Query.Encode()
	}

	var bodyReader io.Reader
	if req.Body != nil {
		payload, err := json.Marshal(req.Body)
		if err != nil {
			return errcode.Newf(errcode.CodeInternal, "%s: failed to serialize request body: %v", c.name, err)
		}
		bodyReader = bytes.NewReader(payload)
	}

	timeout := req.Timeout
	if timeout <= 0 {
		timeout = c.timeout
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	httpReq, err := http.NewRequestWithContext(callCtx, method, endpoint, bodyReader)
	if err != nil {
		return errcode.Newf(errcode.CodeInternal, "%s: failed to build request: %v", c.name, err)
	}
	if req.Body != nil {
		httpReq.Header.Set("Content-Type", "application/json")
	}
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("Accept-Language", i18n.HeaderValue(i18n.FromContext(ctx)))
	if req.Token != "" {
		httpReq.Header.Set("Authorization", "Bearer "+req.Token)
	}
	propagateTrace(callCtx, httpReq.Header)
	for key, value := range req.Header {
		httpReq.Header.Set(key, value)
	}

	resp, err := c.hc.Do(httpReq)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || callCtx.Err() != nil {
			return errcode.Newf(errcode.CodeDeadlineExceeded, "%s: request timed out %s %s", c.name, method, req.Path)
		}
		return errcode.Newf(errcode.CodeUnavailable, "%s: request failed %s: %v", c.name, req.Path, err)
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return errcode.Newf(errcode.CodeUnavailable, "%s: failed to read response: %v", c.name, err)
	}

	var env envelope
	hasEnvelope := len(bytes.TrimSpace(raw)) > 0 && json.Unmarshal(raw, &env) == nil && env.Code != 0
	if env.Code != 0 {
		// 下游业务错误码原样透传，便于前端与调用链保持一致。 | Downstream business error codes are transparently passed through to keep consistency with the frontend and call chain.
		if env.Message != "" {
			return errcode.New(errcode.Code(env.Code), env.Message)
		}
		return errcode.Newf(errcode.Code(env.Code), "%s: downstream returned error code %d", c.name, env.Code)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		code := statusToCode(resp.StatusCode)
		msg := strings.TrimSpace(string(raw))
		if msg == "" {
			msg = http.StatusText(resp.StatusCode)
		}
		_ = hasEnvelope
		return errcode.Newf(code, "%s: downstream HTTP %d: %s", c.name, resp.StatusCode, truncate(msg, 200))
	}
	if out == nil {
		return nil
	}
	if len(bytes.TrimSpace(env.Data)) == 0 || string(env.Data) == "null" {
		// 下游无数据：保持 out 零值，调用方自行判断。 | No data from downstream: keeps the out at zero value, caller determines by itself.
		return nil
	}
	if err := json.Unmarshal(env.Data, out); err != nil {
		return errcode.Newf(errcode.CodeInternal, "%s: failed to parse response data: %v", c.name, err)
	}
	return nil
}

// Get 是 GET 调用的语法糖。 | Get is syntactic sugar for a GET call.
func (c *Client) Get(ctx context.Context, token, path string, query url.Values, out any) error {
	return c.Do(ctx, Request{Method: http.MethodGet, Path: path, Query: query, Token: token}, out)
}

// Post 是 POST 调用的语法糖。 | Post is syntactic sugar for POST calls.
func (c *Client) Post(ctx context.Context, token, path string, body, out any) error {
	return c.Do(ctx, Request{Method: http.MethodPost, Path: path, Body: body, Token: token}, out)
}

// propagateTrace 把链路标识传给下游：优先使用 context 中的 SpanContext。 | propagateTrace passes the trace identifier to downstream: prefer using SpanContext from context.
func propagateTrace(ctx context.Context, header http.Header) {
	spanCtx := trace.SpanContextFromContext(ctx)
	if !spanCtx.IsValid() {
		return
	}
	header.Set(HeaderTraceID, spanCtx.TraceID().String())
	// 同时注入标准 traceparent，兼容支持 W3C Trace Context 的下游。 | Injects standard traceparent simultaneously, compatible with downstreams supporting W3C Trace Context.
	sampled := "00"
	if spanCtx.IsSampled() {
		sampled = "01"
	}
	header.Set("traceparent", "00-"+spanCtx.TraceID().String()+"-"+spanCtx.SpanID().String()+"-"+sampled)
}

// statusToCode 把 HTTP 状态映射为平台错误码。 | statusToCode maps HTTP status to strata error codes.
func statusToCode(status int) errcode.Code {
	switch status {
	case http.StatusBadRequest:
		return errcode.CodeInvalidArgument
	case http.StatusUnauthorized:
		return errcode.CodeUnauthenticated
	case http.StatusForbidden:
		return errcode.CodePermissionDenied
	case http.StatusNotFound:
		return errcode.CodeNotFound
	case http.StatusConflict:
		return errcode.CodeConflict
	case http.StatusGone:
		return errcode.CodeGone
	case http.StatusPreconditionFailed:
		return errcode.CodeFailedPrecondition
	case http.StatusTooManyRequests:
		return errcode.CodeResourceExhausted
	case http.StatusNotImplemented:
		return errcode.CodeNotImplemented
	case http.StatusServiceUnavailable, http.StatusBadGateway, http.StatusGatewayTimeout:
		return errcode.CodeUnavailable
	default:
		if status >= 500 {
			return errcode.CodeInternal
		}
		return errcode.CodeInternal
	}
}

// truncate 截断过长文本，避免错误信息膨胀。 | truncate trims overly long text to avoid error message expansion.
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// FormatQueryInt64 是查询参数构造辅助。 | FormatQueryInt64 helps construct query parameters.
func FormatQueryInt64(v int64) string { return strconv.FormatInt(v, 10) }
