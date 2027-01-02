// Package httpapi 提供 AI 服务的 HTTP 接入层：MCP 端点、PAT 管理、待确认动作、工具管理与健康检查。 | The httpapi package provides the HTTP access layer of the AI service: MCP endpoint, PAT management, pending actions, tool management and health check.
package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"strata/app/ai/internal/ai/service"
	"strata/pkg/authx"
	"strata/pkg/dbx"
	"strata/pkg/errcode"
	"strata/pkg/i18n"
)

// Handler 是 AI 服务的 HTTP 处理器。 | Handler is the HTTP handler of the AI service.
type Handler struct {
	svc *service.Service
}

// New 创建 HTTP 处理器。 | New creates the HTTP handler.
func New(svc *service.Service) *Handler { return &Handler{svc: svc} }

// Routes 注册全部路由并返回 http.Handler：MCP 走 PAT 认证，管理接口走用户 JWT。 | Routes registers all routes and returns http.Handler: MCP uses PAT authentication, management APIs use user JWT.
func (h *Handler) Routes() http.Handler {
	public := http.NewServeMux()
	public.HandleFunc("GET /healthz", h.healthz)
	public.HandleFunc("POST /api/v1/ai/mcp", h.mcp)

	protected := http.NewServeMux()
	protected.HandleFunc("POST /api/v1/ai/pats", h.createPAT)
	protected.HandleFunc("GET /api/v1/ai/pats", h.listPATs)
	protected.HandleFunc("DELETE /api/v1/ai/pats/{id}", h.revokePAT)
	protected.HandleFunc("GET /api/v1/ai/actions", h.listActions)
	protected.HandleFunc("GET /api/v1/ai/actions/{id}", h.getAction)
	protected.HandleFunc("POST /api/v1/ai/actions/{id}/confirm", h.confirmAction)
	protected.HandleFunc("POST /api/v1/ai/actions/{id}/reject", h.rejectAction)
	protected.HandleFunc("GET /api/v1/ai/tools", h.listTools)
	protected.HandleFunc("PUT /api/v1/ai/tools/{name}", h.updateTool)

	public.Handle("/api/v1/ai/", h.svc.Authenticator().Middleware(protected))
	return i18n.Middleware(public)
}

// healthz 返回服务健康状态。 | healthz returns the service health status.
func (h *Handler) healthz(w http.ResponseWriter, _ *http.Request) {
	writeOK(w, map[string]any{"status": "ok", "service": "ai"})
}

// mcp 处理 MCP Streamable HTTP 端点：仅接受 PAT（plat_pat_*），认证失败返回 401 MCP_REQUIRES_PAT。 | mcp handles the MCP Streamable HTTP endpoint: only PATs (plat_pat_*) are accepted, authentication failure returns 401 MCP_REQUIRES_PAT.
func (h *Handler) mcp(w http.ResponseWriter, r *http.Request) {
	token := authx.BearerToken(r)
	principal, err := h.svc.VerifyPAT(r.Context(), token, clientIP(r))
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{
			"code":    int(errcode.CodeUnauthenticated),
			"message": "MCP_REQUIRES_PAT",
		})
		return
	}
	if r.Body == nil {
		writeJSON(w, http.StatusOK, mcpParseErrorBody())
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"code":    int(errcode.CodeInvalidArgument),
			"message": i18n.T(i18n.FromRequest(r), "failed to read request body"),
		})
		return
	}
	status, body := h.svc.HandleMCP(r.Context(), principal, raw, strings.TrimSpace(r.Header.Get("X-Trace-Id")))
	if status == http.StatusAccepted || len(body) == 0 {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

// mcpParseErrorBody 在请求体不可读时返回 JSON-RPC 解析错误。 | mcpParseErrorBody returns a JSON-RPC parse error when the body cannot be read.
func mcpParseErrorBody() []byte {
	return []byte(`{"jsonrpc":"2.0","id":null,"error":{"code":-32700,"message":"Parse error: empty request body"}}`)
}

// createPAT 为当前登录用户创建 PAT，明文仅返回一次。 | createPAT creates a PAT for the current logged-in user; plaintext is returned only once.
func (h *Handler) createPAT(w http.ResponseWriter, r *http.Request) {
	claims, err := claimsOf(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	var in service.CreatePATInput
	if err := decodeBody(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	result, err := h.svc.CreatePAT(r.Context(), claims, in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, result)
}

// listPATs 返回当前登录用户的 PAT 列表。 | listPATs returns the PAT list of the current logged-in user.
func (h *Handler) listPATs(w http.ResponseWriter, r *http.Request) {
	claims, err := claimsOf(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	items, err := h.svc.ListPATs(r.Context(), claims)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, items)
}

// revokePAT 吊销当前登录用户自己的 PAT。 | revokePAT revokes the current user's own PAT.
func (h *Handler) revokePAT(w http.ResponseWriter, r *http.Request) {
	claims, err := claimsOf(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	view, err := h.svc.RevokePAT(r.Context(), claims, id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, view)
}

// listActions 分页查询当前用户的待确认动作。 | listActions paginates the current user's pending actions.
func (h *Handler) listActions(w http.ResponseWriter, r *http.Request) {
	claims, err := claimsOf(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	resp, err := h.svc.ListActions(r.Context(), claims, status, pageReq(r))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, resp)
}

// getAction 查询当前用户的待确认动作详情。 | getAction queries the current user's pending action detail.
func (h *Handler) getAction(w http.ResponseWriter, r *http.Request) {
	claims, err := claimsOf(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	action, err := h.svc.GetAction(r.Context(), claims, id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, action)
}

// confirmAction 本人确认并执行待确认动作。 | confirmAction confirms and executes the pending action by its owner.
func (h *Handler) confirmAction(w http.ResponseWriter, r *http.Request) {
	claims, err := claimsOf(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	action, err := h.svc.ConfirmAction(r.Context(), claims, id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, action)
}

// rejectAction 本人拒绝待确认动作。 | rejectAction rejects the pending action by its owner.
func (h *Handler) rejectAction(w http.ResponseWriter, r *http.Request) {
	claims, err := claimsOf(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	action, err := h.svc.RejectAction(r.Context(), claims, id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, action)
}

// listTools 管理员查看全部工具（含停用）。 | listTools lets administrators view all tools (including disabled).
func (h *Handler) listTools(w http.ResponseWriter, r *http.Request) {
	claims, err := claimsOf(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	items, err := h.svc.ListAllTools(r.Context(), claims)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, items)
}

// updateTool 管理员更新工具启停与角色白名单。 | updateTool lets administrators update tool enabled state and role allowlist.
func (h *Handler) updateTool(w http.ResponseWriter, r *http.Request) {
	claims, err := claimsOf(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	name := strings.TrimSpace(r.PathValue("name"))
	var in service.UpdateToolInput
	if err := decodeBody(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	tool, err := h.svc.UpdateTool(r.Context(), claims, name, in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, tool)
}

// clientIP 解析客户端 IP：优先 X-Forwarded-For 首段，其次 RemoteAddr。 | clientIP resolves the client IP: prefers the first X-Forwarded-For entry, then RemoteAddr.
func clientIP(r *http.Request) string {
	if forwarded := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-For"), ",")[0]); forwarded != "" {
		return forwarded
	}
	return strings.TrimSpace(r.RemoteAddr)
}

// writeJSON 输出 JSON 响应。 | writeJSON outputs a JSON response.
func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// writeOK 输出统一成功响应体。 | writeOK outputs the unified success response body.
func writeOK(w http.ResponseWriter, data any) {
	writeJSON(w, http.StatusOK, map[string]any{"code": 0, "message": "ok", "data": data})
}

// writeErr 按错误码输出统一错误响应体。 | writeErr outputs the unified error response body according to the error code.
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

// decodeBody 解析请求体，限制 1MB 并拒绝未知字段。 | decodeBody parses the request body, limiting to 1MB and rejecting unknown fields.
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

// claimsOf 从上下文取登录信息。 | claimsOf retrieves login information from the context.
func claimsOf(r *http.Request) (*authx.Claims, error) {
	c, ok := authx.ClaimsFromContext(r.Context())
	if !ok {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	return c, nil
}

// pathID 解析路径参数中的正整数 ID。 | pathID parses a positive integer ID from path parameters.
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
	return dbx.PageReq{Page: page, PageSize: pageSize}
}
