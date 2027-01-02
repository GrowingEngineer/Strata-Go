// Package httpapi 是 OA 办公协同服务的 HTTP 接入层，只用标准库 net/http。 | The package httpapi is the HTTP access layer for OA office collaboration services and only uses the standard library net/http.
package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"strata/app/oa/internal/oa/service"
	"strata/pkg/authx"
	"strata/pkg/dbx"
	"strata/pkg/errcode"
	"strata/pkg/i18n"
)

// apiPrefix 是 OA 服务的接口前缀。 | apiPrefix is the interface prefix for the OA service.
const apiPrefix = "/api/v1/oa"

// maxBodyBytes 是 JSON 请求体上限。 | maxBodyBytes is the JSON request body limit.
const maxBodyBytes int64 = 1 << 20

// Handler 汇总 OA 服务 HTTP 处理器。 | Handler aggregates OA service HTTP handlers.
type Handler struct {
	svc *service.Service
}

// New 创建 HTTP 处理器。 | New creates the HTTP handler.
func New(svc *service.Service) *Handler { return &Handler{svc: svc} }

// Routes 注册全部路由。healthz 为公开探活，其余全部走 JWT 鉴权。 | Routes registers all routes. healthz is a public health check endpoint, while the rest all use JWT authentication.
func (h *Handler) Routes() http.Handler {
	public := http.NewServeMux()
	public.HandleFunc("GET /healthz", h.healthz)

	protected := http.NewServeMux()
	// 公文 | Official Document
	protected.HandleFunc("POST "+apiPrefix+"/docs", h.createDoc)
	protected.HandleFunc("GET "+apiPrefix+"/docs", h.listDocs)
	protected.HandleFunc("GET "+apiPrefix+"/docs/{id}", h.getDoc)
	protected.HandleFunc("PUT "+apiPrefix+"/docs/{id}", h.updateDoc)
	protected.HandleFunc("POST "+apiPrefix+"/docs/{id}/submit", h.submitDoc)
	protected.HandleFunc("POST "+apiPrefix+"/docs/{id}/cancel", h.cancelDoc)
	protected.HandleFunc("POST "+apiPrefix+"/docs/{id}/archive", h.archiveDoc)
	// 请假 | Ask for leave
	protected.HandleFunc("POST "+apiPrefix+"/leaves", h.createLeave)
	protected.HandleFunc("GET "+apiPrefix+"/leaves", h.listLeaves)
	protected.HandleFunc("GET "+apiPrefix+"/leaves/stats", h.leaveStats)
	protected.HandleFunc("GET "+apiPrefix+"/leaves/{id}", h.getLeave)
	protected.HandleFunc("POST "+apiPrefix+"/leaves/{id}/submit", h.submitLeave)
	protected.HandleFunc("POST "+apiPrefix+"/leaves/{id}/cancel", h.cancelLeave)

	public.Handle(apiPrefix+"/", h.svc.Authenticator().Middleware(protected))
	return i18n.Middleware(public)
}

// healthz 是探活接口。 | healthz is a liveness probe interface.
func (h *Handler) healthz(w http.ResponseWriter, _ *http.Request) {
	writeOK(w, map[string]any{"service": "oa", "time": time.Now().Format(time.RFC3339Nano)})
}

// ---- 通用响应与解析 | Common Response and Parsing ----

// envelope 是统一响应体。 | envelope is a unified response body.
type envelope struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// writeJSON 输出 JSON 响应。 | writeJSON outputs a JSON response.
func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Error("写入响应失败", "err", err)
	}
}

// writeOK 输出成功响应。 | writeOK outputs a success response.
func writeOK(w http.ResponseWriter, data any) {
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: data})
}

// writeErr 输出错误响应，业务错误走 errcode 的 HTTP 状态映射。 | writeErr outputs an error response; business errors follow HTTP status mapping of errcode.
func writeErr(w http.ResponseWriter, err error) {
	var e *errcode.Error
	if errors.As(err, &e) {
		writeJSON(w, e.HTTPStatus(), envelope{Code: int(e.Code()), Message: e.MessageFor(i18n.LocaleOfWriter(w))})
		return
	}
	slog.Error("未预期的错误", "err", err)
	writeJSON(w, http.StatusInternalServerError, envelope{Code: int(errcode.CodeInternal), Message: i18n.T(i18n.LocaleOfWriter(w), "Internal service error")})
}

// decodeBody 解析 JSON 请求体，限制大小并拒绝未知字段。 | decodeBody parses the JSON request body, limits its size, and rejects unknown fields.
func decodeBody(r *http.Request, dst any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return errcode.New(errcode.CodeInvalidArgument, "request body cannot be empty")
		}
		return errcode.Newf(errcode.CodeInvalidArgument, "invalid request body format: %v", err.Error())
	}
	return nil
}

// claims 取出鉴权中间件注入的令牌声明。 | claims retrieves the token claims injected by the authentication middleware.
func claims(r *http.Request) (*authx.Claims, error) {
	c, ok := authx.ClaimsFromContext(r.Context())
	if !ok || c == nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing access token")
	}
	return c, nil
}

// bearerToken 取出来自客户端的原始 JWT，用于向下游服务透传身份。 | bearerToken retrieves the original JWT from the client for downstream service identity propagation.
func bearerToken(r *http.Request) (string, error) {
	raw := strings.TrimSpace(r.Header.Get("Authorization"))
	if raw == "" {
		return "", errcode.New(errcode.CodeUnauthenticated, "missing access token")
	}
	parts := strings.SplitN(raw, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || strings.TrimSpace(parts[1]) == "" {
		return "", errcode.New(errcode.CodeUnauthenticated, "invalid access token format")
	}
	return strings.TrimSpace(parts[1]), nil
}

// pathID 解析路径中的整型 ID。 | pathID parses the integer ID in the path.
func pathID(r *http.Request, name string) (int64, error) {
	raw := r.PathValue(name)
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, errcode.Newf(errcode.CodeInvalidArgument, "invalid path parameter %v", name)
	}
	return id, nil
}

// pageReq 解析分页参数。 | pageReq parses pagination parameters.
func pageReq(r *http.Request) dbx.PageReq {
	q := r.URL.Query()
	page := dbx.PageReq{}
	if v, err := strconv.Atoi(q.Get("page")); err == nil {
		page.Page = v
	}
	if v, err := strconv.Atoi(q.Get("page_size")); err == nil {
		page.PageSize = v
	}
	return page.Normalize()
}

// timeRange 解析起止时间参数，支持 RFC3339 与 2006-01-02 两种写法。 | timeRange parses the start and end time parameters, supporting both RFC3339 and 2006-01-02 formats.
func timeRange(r *http.Request) (*time.Time, *time.Time, error) {
	q := r.URL.Query()
	start, err := parseTime(q.Get("start_time"))
	if err != nil {
		return nil, nil, errcode.Newf(errcode.CodeInvalidArgument, "start_time has an invalid format: %v", err.Error())
	}
	end, err := parseTime(q.Get("end_time"))
	if err != nil {
		return nil, nil, errcode.Newf(errcode.CodeInvalidArgument, "end_time has an invalid format: %v", err.Error())
	}
	return start, end, nil
}

// parseTime 解析单个时间参数，空串返回 nil。 | parseTime parses a single time parameter, returning nil for empty string.
func parseTime(raw string) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	if ts, err := time.Parse(time.RFC3339, raw); err == nil {
		return &ts, nil
	}
	ts, err := time.ParseInLocation("2006-01-02", raw, time.Local)
	if err != nil {
		return nil, err
	}
	return &ts, nil
}
