// Package httpapi 是文件服务的 HTTP 接入层，只用标准库 net/http。 | Package httpapi is the HTTP access layer for file services, using only the standard library net/http.
package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"strata/app/file/internal/file/service"
	"strata/pkg/authx"
	"strata/pkg/dbx"
	"strata/pkg/errcode"
	"strata/pkg/i18n"
)

// apiPrefix 是文件服务的接口前缀。 | apiPrefix is the interface prefix for the file service.
const apiPrefix = "/api/v1/file"

// maxBodyBytes 是 JSON 请求体上限。 | maxBodyBytes is the JSON request body limit.
const maxBodyBytes int64 = 1 << 20

// maxUploadBytes 是一次 multipart 请求的总量上限（单文件仍各自限制 100MB）。 | maxUploadBytes is the total limit for a single multipart request (individual files are still limited to 100MB each).
const maxUploadBytes int64 = 560 << 20

// Handler 汇总文件服务 HTTP 处理器。 | Handler aggregates file service HTTP processors.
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
	protected.HandleFunc("POST "+apiPrefix+"/files", h.upload)
	protected.HandleFunc("GET "+apiPrefix+"/files", h.list)
	protected.HandleFunc("GET "+apiPrefix+"/files/pending", h.listPending)
	protected.HandleFunc("POST "+apiPrefix+"/files/presign", h.presign)
	protected.HandleFunc("GET "+apiPrefix+"/files/{id}", h.get)
	protected.HandleFunc("GET "+apiPrefix+"/files/{id}/download", h.download)
	protected.HandleFunc("DELETE "+apiPrefix+"/files/{id}", h.delete)
	protected.HandleFunc("POST "+apiPrefix+"/files/{id}/complete", h.complete)

	public.Handle(apiPrefix+"/", h.svc.Authenticator().Middleware(protected))
	return i18n.Middleware(public)
}

// healthz 是探活接口。 | healthz is a liveness probe interface.
func (h *Handler) healthz(w http.ResponseWriter, _ *http.Request) {
	writeOK(w, map[string]any{"service": "file", "time": time.Now().Format(time.RFC3339Nano)})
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
	return page.Normalize()
}

// contentDisposition 构造 RFC 5987 的下载头：ASCII 回退名 + UTF-8 原名。 | contentDisposition constructs the RFC 5987 download header: ASCII fallback name + UTF-8 original name.
func contentDisposition(name string) string {
	fallback := make([]rune, 0, len(name))
	for _, r := range name {
		if r < 0x20 || r > 0x7e || r == '"' || r == '\\' {
			fallback = append(fallback, '_')
			continue
		}
		fallback = append(fallback, r)
	}
	if len(fallback) == 0 {
		fallback = []rune("download")
	}
	return fmt.Sprintf("attachment; filename=\"%s\"; filename*=UTF-8''%s", string(fallback), encodeRFC5987(name))
}

// encodeRFC5987 按 RFC 5987 对文件名做百分号编码。 | encodeRFC5987 percent-encodes filenames according to RFC 5987.
func encodeRFC5987(s string) string {
	var b strings.Builder
	b.Grow(len(s) * 3)
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9',
			c == '-', c == '.', c == '_', c == '~':
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}
