package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"strata/app/operation/internal/operation/model"
	"strata/app/operation/internal/operation/repo"
	"strata/app/operation/internal/operation/service"
	"strata/pkg/authx"
	"strata/pkg/dbx"
	"strata/pkg/errcode"
	"strata/pkg/i18n"
)

// apiPrefix 是经营服务的接口前缀。 | apiPrefix is the interface prefix for operation services.
const apiPrefix = "/api/v1/operation"

// maxBodyBytes 限制请求体大小。 | maxBodyBytes limits the request body size.
const maxBodyBytes = 1 << 20

// envelope 是统一响应信封。 | envelope is the unified response envelope.
type envelope struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// Server 是经营服务的 HTTP 入口。 | A server is the HTTP entry point for operating services.
type Server struct {
	svc *service.Service
}

// New 创建 HTTP 入口。缺少鉴权能力时返回错误，避免裸奔上线。 | New creates an HTTP entry point. Returns an error when authentication capabilities are lacking, preventing naked going online.
func New(svc *service.Service) (*Server, error) {
	if svc == nil {
		return nil, errors.New("httpapi: service 不能为空")
	}
	if svc.Authenticator() == nil {
		return nil, errors.New("httpapi: 缺少 JWT_SECRET，无法启用鉴权")
	}
	return &Server{svc: svc}, nil
}

// Handler 返回挂载了全部路由的 http.Handler。 | Handler returns an http.Handler that mounts all routes.
func (h *Server) Handler() http.Handler {
	public := http.NewServeMux()
	public.HandleFunc("GET /healthz", h.healthz)

	protected := http.NewServeMux()

	// 项目 | Project
	protected.HandleFunc("POST "+apiPrefix+"/projects", h.createProject)
	protected.HandleFunc("GET "+apiPrefix+"/projects", h.listProjects)
	protected.HandleFunc("GET "+apiPrefix+"/projects/{id}", h.getProject)
	protected.HandleFunc("PUT "+apiPrefix+"/projects/{id}", h.updateProject)
	protected.HandleFunc("DELETE "+apiPrefix+"/projects/{id}", h.deleteProject)
	protected.HandleFunc("POST "+apiPrefix+"/projects/{id}/cost", h.addProjectCost)
	protected.HandleFunc("POST "+apiPrefix+"/projects/{id}/progress", h.updateProjectProgress)
	protected.HandleFunc("GET "+apiPrefix+"/projects/{id}/profit", h.projectProfit)

	// 合同 | Contract
	protected.HandleFunc("POST "+apiPrefix+"/contracts", h.createContract)
	protected.HandleFunc("GET "+apiPrefix+"/contracts", h.listContracts)
	protected.HandleFunc("GET "+apiPrefix+"/contracts/{id}", h.getContract)
	protected.HandleFunc("PUT "+apiPrefix+"/contracts/{id}", h.updateContract)
	protected.HandleFunc("POST "+apiPrefix+"/contracts/{id}/submit", h.submitContract)
	protected.HandleFunc("POST "+apiPrefix+"/contracts/{id}/cancel", h.cancelContract)
	protected.HandleFunc("POST "+apiPrefix+"/contracts/{id}/received", h.addContractReceived)
	protected.HandleFunc("GET "+apiPrefix+"/contracts/{id}/summary", h.contractSummary)

	// 目标 | Goal
	protected.HandleFunc("GET "+apiPrefix+"/targets", h.listTargets)
	protected.HandleFunc("POST "+apiPrefix+"/targets", h.createTarget)
	protected.HandleFunc("PUT "+apiPrefix+"/targets/{id}", h.updateTarget)
	protected.HandleFunc("GET "+apiPrefix+"/targets/achievement", h.targetsAchievement)

	// 总览与汇总 | Overview and Summary
	protected.HandleFunc("GET "+apiPrefix+"/overview", h.overview)
	protected.HandleFunc("GET "+apiPrefix+"/summary", h.summary)

	// 经营数据 | Operational Data
	protected.HandleFunc("GET "+apiPrefix+"/biz-data", h.listBizData)
	protected.HandleFunc("POST "+apiPrefix+"/biz-data", h.recordBizData)
	protected.HandleFunc("GET "+apiPrefix+"/biz-data/aggregate", h.aggregateBizData)

	public.Handle(apiPrefix+"/", h.svc.Authenticator().Middleware(protected))
	return i18n.Middleware(public)
}

// healthz 健康检查。 | healthz Health check.
func (h *Server) healthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: map[string]string{
		"service": "operation",
		"status":  "up",
	}})
}

// createProject 创建项目。 | createProject Create project.
func (h *Server) createProject(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	var in service.CreateProjectInput
	if !decodeBody(w, r, &in) {
		return
	}
	project, err := h.svc.CreateProject(r.Context(), id, in)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: project})
}

// listProjects 分页查询项目。 | listProjects Paginate through projects.
func (h *Server) listProjects(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	f := repoProjectFilter(q)
	items, total, err := h.svc.ListProjects(r.Context(), id, f)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: dbx.NewPageResp(items, total, f.Page)})
}

// getProject 查询单个项目。 | getProject Query a single project.
func (h *Server) getProject(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	projectID, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	project, err := h.svc.GetProject(r.Context(), id, projectID)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: project})
}

// updateProject 修改项目。 | updateProject Modify project.
func (h *Server) updateProject(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	projectID, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in service.UpdateProjectInput
	if !decodeBody(w, r, &in) {
		return
	}
	project, err := h.svc.UpdateProject(r.Context(), id, projectID, in)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: project})
}

// deleteProject 逻辑删除项目。 | deleteProject logically deletes a project.
func (h *Server) deleteProject(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	projectID, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if err := h.svc.DeleteProject(r.Context(), id, projectID); err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: map[string]int64{"project_id": projectID}})
}

// addProjectCost 登记项目实际成本。 | addProjectCost Register the actual cost of a project.
func (h *Server) addProjectCost(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	projectID, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in service.AddCostInput
	if !decodeBody(w, r, &in) {
		return
	}
	result, err := h.svc.AddProjectCost(r.Context(), id, projectID, in)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: result})
}

// updateProjectProgress 更新项目进度。 | updateProjectProgress Update project progress.
func (h *Server) updateProjectProgress(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	projectID, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in service.UpdateProgressInput
	if !decodeBody(w, r, &in) {
		return
	}
	project, err := h.svc.UpdateProjectProgress(r.Context(), id, projectID, in)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: project})
}

// projectProfit 查询项目毛利。 | projectProfit Query project gross profit.
func (h *Server) projectProfit(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	projectID, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	profit, err := h.svc.ProjectProfit(r.Context(), id, projectID)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: profit})
}

// identity 从请求中解析登录身份。 | Parse the login identity from the request.
func (h *Server) identity(w http.ResponseWriter, r *http.Request) (*service.Identity, bool) {
	claims, ok := authx.ClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeJSON(w, http.StatusUnauthorized, envelope{
			Code:    int(errcode.CodeUnauthenticated),
			Message: i18n.T(i18n.FromRequest(r), "missing login credentials"),
		})
		return nil, false
	}
	ident, err := h.svc.CurrentIdentity(r.Context(), bearerToken(r), claims)
	if err != nil {
		writeErr(w, r, err)
		return nil, false
	}
	return ident, true
}

// bearerToken 提取 Authorization: Bearer <token>。 | bearerToken extracts Authorization: Bearer <token>.
func bearerToken(r *http.Request) string {
	raw := strings.TrimSpace(r.Header.Get("Authorization"))
	if raw == "" {
		return ""
	}
	parts := strings.SplitN(raw, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return ""
	}
	return strings.TrimSpace(parts[1])
}

// decodeBody 解析 JSON 请求体，拒绝未知字段。 | decodeBody Parse JSON request body and reject unknown fields.
func decodeBody(w http.ResponseWriter, r *http.Request, out any) bool {
	body := http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		var e *errcode.Error
		if errors.Is(err, io.EOF) {
			e = errcode.New(errcode.CodeInvalidArgument, "request body cannot be empty")
		} else {
			e = errcode.Newf(errcode.CodeInvalidArgument, "failed to parse request body: %v", err)
		}
		writeJSON(w, http.StatusBadRequest, envelope{Code: int(errcode.CodeInvalidArgument), Message: e.MessageFor(i18n.FromRequest(r))})
		return false
	}
	return true
}

// writeJSON 输出 JSON 响应。 | writeJSON outputs a JSON response.
func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Warn("operation httpapi: 输出响应失败", "error", err)
	}
}

// writeErr 将业务错误映射为 HTTP 响应。 | writeErr Map business errors to HTTP responses.
func writeErr(w http.ResponseWriter, r *http.Request, err error) {
	e := errcode.From(err)
	status := e.HTTPStatus()
	if status <= 0 {
		status = http.StatusInternalServerError
	}
	if status >= http.StatusInternalServerError {
		slog.ErrorContext(r.Context(), "operation httpapi: 请求失败",
			"path", r.URL.Path, "method", r.Method, "error", err)
	}
	writeJSON(w, status, envelope{Code: int(e.Code()), Message: e.MessageFor(i18n.FromRequest(r))})
}

// pathID 解析路径参数中的整数 ID。 | pathID parses integer ID from path parameter.
func pathID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	raw := r.PathValue(name)
	v, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || v <= 0 {
		writeJSON(w, http.StatusBadRequest, envelope{
			Code:    int(errcode.CodeInvalidArgument),
			Message: errcode.Newf(errcode.CodeInvalidArgument, "path parameter %v must be a positive integer", name).MessageFor(i18n.FromRequest(r)),
		})
		return 0, false
	}
	return v, true
}

// queryInt 解析整型查询参数。 | queryInt Parse integer query parameters.
func queryInt(q map[string][]string, key string) (int64, bool) {
	values, ok := q[key]
	if !ok || len(values) == 0 || strings.TrimSpace(values[0]) == "" {
		return 0, false
	}
	v, err := strconv.ParseInt(strings.TrimSpace(values[0]), 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

// queryString 读取字符串查询参数。 | queryString reads string query parameters.
func queryString(q map[string][]string, key string) string {
	values, ok := q[key]
	if !ok || len(values) == 0 {
		return ""
	}
	return strings.TrimSpace(values[0])
}

// parsePage 解析分页参数。 | parsePage Parse pagination parameters.
func parsePage(q map[string][]string) dbx.PageReq {
	page := dbx.PageReq{}
	if v, ok := queryInt(q, "page"); ok {
		page.Page = int(v)
	}
	if v, ok := queryInt(q, "page_size"); ok {
		page.PageSize = int(v)
	}
	return page.Normalize()
}

// parseDate 解析 YYYY-MM-DD 日期查询参数，非法时返回零值。 | parseDate Parse YYYY-MM-DD date query parameters, return zero value if invalid.
func parseDate(q map[string][]string, key string) (model.Date, error) {
	raw := queryString(q, key)
	if raw == "" {
		return model.Date{}, nil
	}
	d, err := model.ParseDate(raw)
	if err != nil {
		return model.Date{}, errcode.Newf(errcode.CodeInvalidArgument, "%v must be in YYYY-MM-DD format", key)
	}
	return d, nil
}

// repoProjectFilter 组装项目查询条件（数据权限由 service 注入）。 | repoProjectFilter Assemble project query conditions (data permissions injected by service).
func repoProjectFilter(q map[string][]string) repo.ProjectFilter {
	f := repo.ProjectFilter{
		Status:  queryString(q, "status"),
		Keyword: queryString(q, "keyword"),
		Page:    parsePage(q),
	}
	if v, ok := queryInt(q, "manager_id"); ok {
		f.ManagerID = v
	}
	if v, ok := queryInt(q, "org_id"); ok {
		f.OrgID = v
	}
	return f
}

// repoContractFilter 组装合同查询条件。 | repoContractFilter assembles contract query conditions.
func repoContractFilter(q map[string][]string) repo.ContractFilter {
	f := repo.ContractFilter{
		Status:       queryString(q, "status"),
		ContractType: queryString(q, "contract_type"),
		Keyword:      queryString(q, "keyword"),
		Page:         parsePage(q),
	}
	if v, ok := queryInt(q, "owner_id"); ok {
		f.OwnerID = v
	}
	return f
}
