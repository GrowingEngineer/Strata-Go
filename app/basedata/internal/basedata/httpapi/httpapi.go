// Package httpapi 是基础数据服务的 HTTP 接入层，只用标准库 net/http。 | Package httpapi is the HTTP access layer for the Basic Data Service, using only the standard library net/http.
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

	"strata/app/basedata/internal/basedata/service"
	"strata/pkg/authx"
	"strata/pkg/dbx"
	"strata/pkg/errcode"
	"strata/pkg/i18n"
)

const (
	// apiPrefix 是基础数据服务的路由前缀。 | apiPrefix is the route prefix for the Basic Data Service.
	apiPrefix = "/api/v1/basedata"
	// maxBodyBytes 限制请求体大小，防止超大 JSON 拖垮服务。 | maxBodyBytes limits the request body size to prevent excessively large JSON from overwhelming the service.
	maxBodyBytes = 1 << 20
)

// Handler 聚合基础数据的 HTTP 处理器。 | Handler aggregates the HTTP handlers for Basic Data.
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
	// 字典 | Dictionary
	protected.HandleFunc("GET "+apiPrefix+"/dicts", h.listDicts)
	protected.HandleFunc("POST "+apiPrefix+"/dicts", h.createDict)
	protected.HandleFunc("GET "+apiPrefix+"/dicts/batch", h.batchDictItems)
	protected.HandleFunc("PUT "+apiPrefix+"/dicts/{id}", h.updateDict)
	protected.HandleFunc("DELETE "+apiPrefix+"/dicts/{id}", h.deleteDict)
	protected.HandleFunc("GET "+apiPrefix+"/dicts/{code}/items", h.listDictItems)
	protected.HandleFunc("POST "+apiPrefix+"/dicts/{code}/items", h.createDictItem)
	protected.HandleFunc("PUT "+apiPrefix+"/items/{id}", h.updateDictItem)
	protected.HandleFunc("DELETE "+apiPrefix+"/items/{id}", h.deleteDictItem)
	// 单号 | Order Number
	protected.HandleFunc("POST "+apiPrefix+"/serials/{biz_type}/next", h.nextSerial)
	protected.HandleFunc("POST "+apiPrefix+"/serials/{biz_type}/next-batch", h.nextSerialBatch)
	// 审计 | Audit
	protected.HandleFunc("POST "+apiPrefix+"/audit-logs", h.createAuditLog)
	protected.HandleFunc("GET "+apiPrefix+"/audit-logs", h.listAuditLogs)
	// 接口调用日志 | API call logs
	protected.HandleFunc("GET "+apiPrefix+"/api-logs", h.listAPILogs)
	protected.HandleFunc("GET "+apiPrefix+"/api-logs/stats", h.apiLogStats)
	protected.HandleFunc("GET "+apiPrefix+"/api-logs/{id}", h.getAPILog)

	public.Handle(apiPrefix+"/", h.svc.Authenticator().Middleware(protected))
	return i18n.Middleware(public)
}

// healthz 是探活接口，附带数据库连通性检查结果。 | healthz is a health check endpoint, including database connectivity check results.
func (h *Handler) healthz(w http.ResponseWriter, r *http.Request) {
	data := map[string]any{"service": "basedata", "time": time.Now().Format(time.RFC3339Nano)}
	writeOK(w, data)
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
			return err
		}
		return errcode.Newf(errcode.CodeInvalidArgument, "invalid request body format: %v", err.Error())
	}
	return nil
}

// decodeOptionalBody 允许空请求体，空体时保持 dst 的零值。 | decodeOptionalBody allows an empty request body; when the body is empty, it keeps the zero value of dst.
func decodeOptionalBody(r *http.Request, dst any) error {
	if err := decodeBody(r, dst); err != nil && !errors.Is(err, io.EOF) {
		return err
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
	if desc := q.Get("desc"); desc == "true" || desc == "1" {
		page.Desc = true
	}
	return page.Normalize()
}

// queryBool 解析布尔查询参数。 | queryBool parses boolean query parameters.
func queryBool(r *http.Request, name string) bool {
	switch strings.ToLower(strings.TrimSpace(r.URL.Query().Get(name))) {
	case "true", "1", "yes":
		return true
	default:
		return false
	}
}

// queryInt64 解析 int64 查询参数，缺省返回 nil。 | queryInt64 parses int64 query parameters, returns nil by default.
func queryInt64(r *http.Request, name string) (*int64, error) {
	raw := strings.TrimSpace(r.URL.Query().Get(name))
	if raw == "" {
		return nil, nil
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return nil, errcode.Newf(errcode.CodeInvalidArgument, "query parameter %v must be an integer", name)
	}
	return &v, nil
}

// queryTime 解析时间查询参数，支持 Unix 毫秒与 RFC3339（无时区时按业务时区解析）。 | queryTime parses time query parameters, supporting Unix milliseconds and RFC3339 (interprets no timezone according to business timezone).
func queryTime(r *http.Request, name string) (*time.Time, error) {
	raw := strings.TrimSpace(r.URL.Query().Get(name))
	if raw == "" {
		return nil, nil
	}
	if v, err := strconv.ParseInt(raw, 10, 64); err == nil {
		t := time.UnixMilli(v)
		return &t, nil
	}
	if t, err := time.ParseInLocation(time.RFC3339, raw, time.Local); err == nil {
		return &t, nil
	}
	if t, err := time.ParseInLocation("2006-01-02 15:04:05", raw, time.Local); err == nil {
		return &t, nil
	}
	return nil, errcode.Newf(errcode.CodeInvalidArgument, "query parameter %v must be Unix milliseconds or RFC3339 time", name)
}
