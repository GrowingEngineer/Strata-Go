// Package httpapi 是通知中心的 HTTP 接入层，统一前缀 /api/v1/notify。 | The package httpapi is the HTTP access layer of the notification center, with a unified prefix /api/v1/notify.
package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"strata/app/notify/internal/notify/service"
	"strata/pkg/authx"
	"strata/pkg/dbx"
	"strata/pkg/errcode"
	"strata/pkg/i18n"
)

// apiPrefix 是通知中心的统一接口前缀。 | apiPrefix is the unified interface prefix of the notification center.
const apiPrefix = "/api/v1/notify"

// maxBodyBytes 是 JSON 请求体大小上限。 | maxBodyBytes is the maximum size of the JSON request body.
const maxBodyBytes = 1 << 20

// Handler 聚合通知中心的 HTTP 处理器。 | Handler is the HTTP handler of the notification center.
type Handler struct {
	svc *service.Service
}

// New 创建 HTTP 处理器。 | New creates the HTTP handler.
func New(svc *service.Service) *Handler { return &Handler{svc: svc} }

// Routes 返回挂载了鉴权的路由表。 | Routes returns the route table with authentication mounted.
func (h *Handler) Routes() http.Handler {
	public := http.NewServeMux()
	public.HandleFunc("GET /healthz", h.health)

	protected := http.NewServeMux()
	protected.HandleFunc("GET "+apiPrefix+"/templates", h.listTemplates)
	protected.HandleFunc("POST "+apiPrefix+"/templates", h.createTemplate)
	protected.HandleFunc("PUT "+apiPrefix+"/templates/{id}", h.updateTemplate)
	protected.HandleFunc("DELETE "+apiPrefix+"/templates/{id}", h.deleteTemplate)
	protected.HandleFunc("POST "+apiPrefix+"/messages", h.send)
	protected.HandleFunc("GET "+apiPrefix+"/messages", h.listMessages)
	protected.HandleFunc("GET "+apiPrefix+"/messages/unread-count", h.unreadCount)
	protected.HandleFunc("POST "+apiPrefix+"/messages/read-all", h.markAllRead)
	protected.HandleFunc("POST "+apiPrefix+"/messages/{id}/read", h.markRead)

	public.Handle(apiPrefix+"/", h.svc.Authenticator().Middleware(protected))
	return i18n.Middleware(public)
}

// health 是健康检查，供探针与 gateway 直连探测使用。 | Health is a health check, used for probe detection with direct connection to the gateway.
// 附带各通知通道的可用性快照，便于确认外部通道是否已启用。 | Includes a snapshot of the availability of each notification channel, making it easy to confirm whether external channels have been enabled.
func (h *Handler) health(w http.ResponseWriter, _ *http.Request) {
	data := map[string]any{
		"service": "notify",
		"status":  "up",
	}
	if statuses := h.svc.ChannelStatuses(); len(statuses) > 0 {
		data["channels"] = statuses
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: data})
}

// ---------------- 通用响应与参数解析 | General response and parameter parsing ----------------

// envelope 是统一响应结构。 | Envelope is a unified response structure.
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
		slog.Error("写出响应失败", "err", err)
	}
}

// writeOK 输出成功响应。 | writeOK outputs a success response.
func writeOK(w http.ResponseWriter, data any) {
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: data})
}

// writeErr 输出错误响应，统一使用 errcode 的 HTTP 状态与业务码。 | writeErr outputs an error response, uniformly using the HTTP status and business code of errcode.
func writeErr(w http.ResponseWriter, err error) {
	var e *errcode.Error
	if errors.As(err, &e) {
		writeJSON(w, e.HTTPStatus(), envelope{Code: int(e.Code()), Message: e.MessageFor(i18n.LocaleOfWriter(w))})
		return
	}
	slog.Error("请求处理失败", "err", err)
	writeJSON(w, http.StatusInternalServerError, envelope{Code: int(errcode.CodeInternal), Message: i18n.T(i18n.LocaleOfWriter(w), "Internal server error")})
}

// decodeBody 解码 JSON 请求体并禁止未知字段。 | decodeBody decodes the JSON request body and disallows unknown fields.
func decodeBody(r *http.Request, dst any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return errcode.Newf(errcode.CodeInvalidArgument, "failed to parse request body: %v", err)
	}
	return nil
}

// claims 取出当前请求的鉴权主体。 | claims extracts the authorization subject of the current request.
func claims(r *http.Request) (*authx.Claims, error) {
	c, ok := authx.ClaimsFromContext(r.Context())
	if !ok || c == nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing authentication information")
	}
	return c, nil
}

// pathID 解析路径中的数字 ID。 | pathID parses the numeric ID in the path.
func pathID(r *http.Request, name string) (int64, error) {
	raw := r.PathValue(name)
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, errcode.Newf(errcode.CodeInvalidArgument, "invalid path parameter %s: %s", name, raw)
	}
	return id, nil
}

// pageReq 解析分页参数。 | pageReq parses pagination parameters.
func pageReq(r *http.Request) dbx.PageReq {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	size, _ := strconv.Atoi(q.Get("page_size"))
	if size == 0 {
		size, _ = strconv.Atoi(q.Get("size"))
	}
	req := dbx.PageReq{Page: page, PageSize: size}
	req.Normalize()
	return req
}

// queryInt8 解析可选的小整型查询参数。 | queryInt8 parses optional small integer query parameters.
func queryInt8(r *http.Request, name string) (*int8, error) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return nil, nil
	}
	v, err := strconv.ParseInt(raw, 10, 8)
	if err != nil {
		return nil, errcode.Newf(errcode.CodeInvalidArgument, "invalid parameter %s: %s", name, raw)
	}
	out := int8(v)
	return &out, nil
}
