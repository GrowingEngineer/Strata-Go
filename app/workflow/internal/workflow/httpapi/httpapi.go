// Package httpapi 提供流程中心的 HTTP 接入层：路由注册、JSON 编解码与统一响应。 | The httpapi package provides the HTTP access layer for the process center: route registration, JSON encoding and decoding, and unified response.
// 路由全部基于标准库 net/http 的 ServeMux 方法模式，敏感操作统一走 authx 鉴权中间件。 | Routing is entirely based on the standard library net/http ServeMux method pattern, sensitive operations uniformly go through authx authentication middleware.
package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"strata/app/workflow/internal/workflow/service"
	"strata/pkg/authx"
	"strata/pkg/dbx"
	"strata/pkg/errcode"
	"strata/pkg/i18n"
)

// Handler 是流程中心的 HTTP 处理器。 | Handler is the HTTP handler of the Process Center.
type Handler struct {
	svc *service.Service
}

// New 创建 HTTP 处理器。 | New creates the HTTP handler.
func New(svc *service.Service) *Handler { return &Handler{svc: svc} }

// Routes 注册全部路由并返回 http.Handler。 | Routes Register all routes and return http.Handler.
func (h *Handler) Routes() http.Handler {
	public := http.NewServeMux()
	public.HandleFunc("GET /healthz", h.healthz)
	// 内部接口（仅 ai 服务调用，X-Internal-Token 校验，不经网关）。 | Internal endpoints (called only by the ai service, X-Internal-Token checked, not via gateway).
	public.HandleFunc("POST /internal/workflow/ai-tasks/{id}/context", h.internalAITaskContext)
	public.HandleFunc("POST /internal/workflow/ai-tasks/{id}/result", h.internalAITaskResult)

	protected := http.NewServeMux()
	// 流程定义 | Process Definition
	protected.HandleFunc("POST /api/v1/workflow/defs", h.createDef)
	protected.HandleFunc("GET /api/v1/workflow/defs", h.listDefs)
	protected.HandleFunc("GET /api/v1/workflow/defs/{id}", h.getDef)
	protected.HandleFunc("POST /api/v1/workflow/defs/{id}/publish", h.publishDef)
	protected.HandleFunc("POST /api/v1/workflow/defs/{id}/offline", h.offlineDef)
	// 流程实例 | Workflow instance
	protected.HandleFunc("POST /api/v1/workflow/instances", h.startInstance)
	protected.HandleFunc("GET /api/v1/workflow/instances", h.listInstances)
	protected.HandleFunc("GET /api/v1/workflow/instances/{id}", h.getInstance)
	protected.HandleFunc("POST /api/v1/workflow/instances/{id}/cancel", h.cancelInstance)
	// 待办与已办 | To-Do and Done
	protected.HandleFunc("GET /api/v1/workflow/tasks/todo", h.listTodo)
	protected.HandleFunc("GET /api/v1/workflow/tasks/done", h.listDone)
	protected.HandleFunc("POST /api/v1/workflow/tasks/{id}/approve", h.approveTask)
	protected.HandleFunc("POST /api/v1/workflow/tasks/{id}/reject", h.rejectTask)
	// P2：加签、转办、抄送、驳回重提、表单 | P2: Add sign, transfer, CC, resubmit after rejection, form
	protected.HandleFunc("POST /api/v1/workflow/tasks/{id}/add-sign", h.addSignTask)
	protected.HandleFunc("POST /api/v1/workflow/tasks/{id}/transfer", h.transferTask)
	protected.HandleFunc("GET /api/v1/workflow/ccs", h.listCCs)
	protected.HandleFunc("POST /api/v1/workflow/ccs/{id}/read", h.markCCRead)
	protected.HandleFunc("POST /api/v1/workflow/instances/{id}/resubmit", h.resubmitInstance)
	protected.HandleFunc("GET /api/v1/workflow/defs/{id}/form", h.getDefForm)
	protected.HandleFunc("POST /api/v1/workflow/forms", h.createForm)
	protected.HandleFunc("GET /api/v1/workflow/forms", h.listForms)
	// AI 节点任务重试（管理员） | AI node task retry (administrator)
	protected.HandleFunc("POST /api/v1/workflow/ai-tasks/{id}/retry", h.retryAITask)

	public.Handle("/api/v1/workflow/", h.svc.Authenticator().Middleware(protected))
	return i18n.Middleware(public)
}

// healthz 返回服务健康状态。 | healthz returns the service health status.
func (h *Handler) healthz(w http.ResponseWriter, _ *http.Request) {
	writeOK(w, map[string]any{"status": "ok", "service": "workflow"})
}

// writeJSON 输出 JSON 响应。 | writeJSON outputs a JSON response.
func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// writeOK 输出统一成功响应体。 | writeOK Output unified success response body.
func writeOK(w http.ResponseWriter, data any) {
	writeJSON(w, http.StatusOK, map[string]any{"code": 0, "message": "ok", "data": data})
}

// writeErr 按错误码输出统一错误响应体。 | writeErr outputs a unified error response body according to the error code.
func writeErr(w http.ResponseWriter, err error) {
	var coded *errcode.Error
	if errors.As(err, &coded) {
		writeJSON(w, coded.HTTPStatus(), map[string]any{"code": int(coded.Code()), "message": coded.MessageFor(i18n.LocaleOfWriter(w))})
		return
	}
	writeJSON(w, http.StatusInternalServerError, map[string]any{
		"code":    int(errcode.CodeInternal),
		"message": errcode.Localize(err, i18n.LocaleOfWriter(w)),
	})
}

// decodeBody 解析请求体，限制 1MB 并拒绝未知字段。 | decodeBody Parse request body, limit 1MB, reject unknown fields.
func decodeBody(r *http.Request, dst any) error {
	if r.Body == nil {
		return errcode.New(errcode.CodeInvalidArgument, "request body cannot be empty")
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return errcode.Newf(errcode.CodeInvalidArgument, "failed to parse request body: %v", err)
	}
	return nil
}

// claims 从上下文取登录信息。 | claims retrieves login information from the context.
func claims(r *http.Request) (*authx.Claims, error) {
	c, ok := authx.ClaimsFromContext(r.Context())
	if !ok {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	return c, nil
}

// pathID 解析路径参数中的正整数 ID。 | pathID Parse positive integer ID from path parameters.
func pathID(r *http.Request, name string) (int64, error) {
	raw := strings.TrimSpace(r.PathValue(name))
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, errcode.Newf(errcode.CodeInvalidArgument, "invalid path parameter %s", name)
	}
	return id, nil
}

// pageReq 从查询参数构造分页请求。 | pageReq constructs a pagination request from query parameters.
func pageReq(r *http.Request) dbx.PageReq {
	query := r.URL.Query()
	page, _ := strconv.Atoi(strings.TrimSpace(query.Get("page")))
	pageSize, _ := strconv.Atoi(strings.TrimSpace(query.Get("page_size")))
	if pageSize <= 0 {
		pageSize, _ = strconv.Atoi(strings.TrimSpace(query.Get("pageSize")))
	}
	desc, _ := strconv.ParseBool(strings.TrimSpace(query.Get("desc")))
	return dbx.PageReq{
		Page:     page,
		PageSize: pageSize,
		OrderBy:  strings.TrimSpace(query.Get("order_by")),
		Desc:     desc,
	}
}

// queryString 取查询参数并去除首尾空格。 | queryString Get query parameters and trim leading/trailing spaces.
func queryString(r *http.Request, name string) string {
	return strings.TrimSpace(r.URL.Query().Get(name))
}
