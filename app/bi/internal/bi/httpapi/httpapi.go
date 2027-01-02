// Package httpapi 暴露 BI 服务的 REST 接口。 | Package httpapi exposes the REST interface of the BI service.
package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"strata/app/bi/internal/bi/model"
	"strata/app/bi/internal/bi/service"
	"strata/pkg/authx"
	"strata/pkg/dbx"
	"strata/pkg/errcode"
	"strata/pkg/i18n"
)

// apiPrefix 是 BI 服务接口前缀。 | apiPrefix is the BI service interface prefix.
const apiPrefix = "/api/v1/bi"

// maxBodyBytes 限制请求体大小。 | maxBodyBytes limits the request body size.
const maxBodyBytes = 1 << 20

// envelope 是统一响应信封。 | envelope is the unified response envelope.
type envelope struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// Server 是 BI 服务的 HTTP 入口。 | Server is the HTTP entry point of the BI service.
type Server struct {
	svc *service.Service
}

// New 创建 HTTP 入口；缺少鉴权能力时直接拒绝启动，避免裸奔。 | New creates the HTTP entry; if authentication capability is missing, it directly refuses to start to avoid running unsecured.
func New(svc *service.Service) (*Server, error) {
	if svc == nil {
		return nil, errors.New("httpapi: service 不能为空")
	}
	if svc.Authenticator() == nil {
		return nil, errors.New("httpapi: 缺少 JWT_SECRET，无法启用鉴权")
	}
	return &Server{svc: svc}, nil
}

// Handler 返回挂载全部路由的 http.Handler。 | Handler returns an http.Handler with all routes mounted.
func (h *Server) Handler() http.Handler {
	public := http.NewServeMux()
	public.HandleFunc("GET /healthz", h.healthz)

	protected := http.NewServeMux()

	// 指标定义（元数据，MySQL biz_bi.bi_metric_def） | Metric definition (metadata, MySQL biz_bi.bi_metric_def)
	protected.HandleFunc("POST "+apiPrefix+"/metrics", h.createMetric)
	protected.HandleFunc("GET "+apiPrefix+"/metrics", h.listMetrics)
	protected.HandleFunc("GET "+apiPrefix+"/metrics/{id}", h.getMetric)
	protected.HandleFunc("PUT "+apiPrefix+"/metrics/{id}", h.updateMetric)
	protected.HandleFunc("DELETE "+apiPrefix+"/metrics/{id}", h.deleteMetric)

	// 看板（元数据，MySQL biz_bi.bi_dashboard） | Dashboard (metadata, MySQL biz_bi.bi_dashboard)
	protected.HandleFunc("POST "+apiPrefix+"/dashboards", h.createDashboard)
	protected.HandleFunc("GET "+apiPrefix+"/dashboards", h.listDashboards)
	protected.HandleFunc("GET "+apiPrefix+"/dashboards/{id}", h.getDashboard)
	protected.HandleFunc("PUT "+apiPrefix+"/dashboards/{id}", h.updateDashboard)
	protected.HandleFunc("DELETE "+apiPrefix+"/dashboards/{id}", h.deleteDashboard)
	protected.HandleFunc("GET "+apiPrefix+"/dashboards/{id}/render", h.renderDashboard)

	// 数据查询（ClickHouse bi.bi_detail / bi.bi_agg） | Data query (ClickHouse bi.bi_detail / bi.bi_agg)
	protected.HandleFunc("GET "+apiPrefix+"/query", h.query)
	protected.HandleFunc("GET "+apiPrefix+"/query/series", h.querySeries)
	protected.HandleFunc("GET "+apiPrefix+"/query/compare", h.queryCompare)
	protected.HandleFunc("GET "+apiPrefix+"/query/detail", h.queryDetail)

	// 首页总览 | Homepage overview
	protected.HandleFunc("GET "+apiPrefix+"/overview", h.overview)

	public.Handle(apiPrefix+"/", h.svc.Authenticator().Middleware(protected))
	return i18n.Middleware(public)
}

// healthz 健康检查，同时探测 ClickHouse 可用性。 | healthz is a health check, also probing the availability of ClickHouse.
func (h *Server) healthz(w http.ResponseWriter, r *http.Request) {
	status := "up"
	if err := h.svc.ClickHouse().Ping(r.Context()); err != nil {
		status = "degraded: " + err.Error()
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: map[string]string{
		"service":    "bi",
		"status":     status,
		"clickhouse": "bi",
	}})
}

// createMetric 新建指标定义。 | createMetric creates a new metric definition.
func (h *Server) createMetric(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	var in model.MetricInput
	if !decodeBody(w, r, &in) {
		return
	}
	def, err := h.svc.CreateMetric(r.Context(), id, in)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: def})
}

// updateMetric 更新指标定义。 | updateMetric updates a metric definition.
func (h *Server) updateMetric(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	metricID, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in model.MetricInput
	if !decodeBody(w, r, &in) {
		return
	}
	def, err := h.svc.UpdateMetric(r.Context(), id, metricID, in)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: def})
}

// deleteMetric 停用指标定义。 | deleteMetric disables a metric definition.
func (h *Server) deleteMetric(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	metricID, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if err := h.svc.DeleteMetric(r.Context(), id, metricID); err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: map[string]any{
		"id": metricID, "status": model.StatusDisabled,
	}})
}

// getMetric 读取指标定义。 | getMetric reads a metric definition.
func (h *Server) getMetric(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	metricID, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	def, err := h.svc.GetMetric(r.Context(), id, metricID)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: def})
}

// listMetrics 分页查询指标定义。 | listMetrics queries metric definitions with pagination.
func (h *Server) listMetrics(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	page := dbx.PageReq{Page: queryInt(q.Get("page"), 1), PageSize: queryInt(q.Get("page_size"), 20)}
	resp, err := h.svc.ListMetrics(r.Context(), id, q.Get("domain"), q.Get("keyword"), page)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: resp})
}

// createDashboard 新建看板。 | createDashboard creates a new dashboard.
func (h *Server) createDashboard(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	var in model.DashboardInput
	if !decodeBody(w, r, &in) {
		return
	}
	board, err := h.svc.CreateDashboard(r.Context(), id, in)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: board})
}

// updateDashboard 更新看板。 | updateDashboard updates a dashboard.
func (h *Server) updateDashboard(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	boardID, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in model.DashboardInput
	if !decodeBody(w, r, &in) {
		return
	}
	board, err := h.svc.UpdateDashboard(r.Context(), id, boardID, in)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: board})
}

// deleteDashboard 删除看板。 | deleteDashboard deletes a dashboard.
func (h *Server) deleteDashboard(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	boardID, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if err := h.svc.DeleteDashboard(r.Context(), id, boardID); err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: map[string]any{"id": boardID}})
}

// getDashboard 读取看板。 | getDashboard reads a dashboard.
func (h *Server) getDashboard(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	boardID, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	board, err := h.svc.GetDashboard(r.Context(), id, boardID)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: board})
}

// listDashboards 分页查询看板。 | listDashboards queries dashboards with pagination.
func (h *Server) listDashboards(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	page := dbx.PageReq{Page: queryInt(q.Get("page"), 1), PageSize: queryInt(q.Get("page_size"), 20)}
	resp, err := h.svc.ListDashboards(r.Context(), id, q.Get("keyword"), page)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: resp})
}

// renderDashboard 按布局逐块取数渲染看板。 | renderDashboard fetches data block by block according to layout to render the dashboard.
func (h *Server) renderDashboard(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	boardID, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	result, err := h.svc.Render(r.Context(), id, boardID)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: result})
}

// query 聚合取数。 | query performs aggregated data retrieval.
func (h *Server) query(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	req, reqErr := queryRequest(r)
	if reqErr != nil {
		writeErr(w, r, reqErr)
		return
	}
	result, err := h.svc.Query(r.Context(), id, req)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: result})
}

// querySeries 返回时间序列。 | querySeries returns time series.
func (h *Server) querySeries(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	req, reqErr := queryRequest(r)
	if reqErr != nil {
		writeErr(w, r, reqErr)
		return
	}
	result, err := h.svc.Series(r.Context(), id, req)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: map[string]any{
		"metric_code":  result.MetricCode,
		"metric_name":  result.MetricName,
		"unit":         result.Unit,
		"granularity":  result.Granularity,
		"agg":          result.Agg,
		"start":        result.Start,
		"end":          result.End,
		"total":        result.Total,
		"series":       result.Series,
		"source":       result.Source,
		"caliber":      result.Caliber,
		"series_count": len(result.Series),
	}})
}

// queryCompare 环比对比。 | queryCompare performs sequential comparison.
func (h *Server) queryCompare(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	periods := queryInt(q.Get("periods"), model.DefaultComparePeriods)
	req, reqErr := queryRequest(r)
	if reqErr != nil {
		writeErr(w, r, reqErr)
		return
	}
	result, err := h.svc.Compare(r.Context(), id, req, periods)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: result})
}

// queryDetail 明细分页查询。 | queryDetail paginated detail query.
func (h *Server) queryDetail(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	orgID, orgErr := queryIntStrict(q.Get("org_id"), 0)
	if orgErr != nil {
		writeErr(w, r, orgErr)
		return
	}
	page, pageErr := queryIntStrict(q.Get("page"), 1)
	if pageErr != nil {
		writeErr(w, r, pageErr)
		return
	}
	pageSize, sizeErr := queryIntStrict(q.Get("page_size"), 20)
	if sizeErr != nil {
		writeErr(w, r, sizeErr)
		return
	}
	req := service.DetailRequest{
		MetricCode: q.Get("metric_code"),
		Start:      q.Get("start"),
		End:        q.Get("end"),
		OrgID:      int64(orgID),
		Page:       page,
		PageSize:   pageSize,
	}
	resp, err := h.svc.Detail(r.Context(), id, req)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: resp})
}

// overview 首页总览。 | overview homepage overview.
func (h *Server) overview(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	orgID, orgErr := queryIntStrict(r.URL.Query().Get("org_id"), 0)
	if orgErr != nil {
		writeErr(w, r, orgErr)
		return
	}
	result, err := h.svc.Overview(r.Context(), id, int64(orgID))
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: result})
}

// queryRequest 从 URL 查询串构造取数参数。 | queryRequest constructs data retrieval parameters from URL query string.
func queryRequest(r *http.Request) (service.QueryRequest, error) {
	q := r.URL.Query()
	orgID, err := queryIntStrict(q.Get("org_id"), 0)
	if err != nil {
		return service.QueryRequest{}, err
	}
	return service.QueryRequest{
		MetricCode:  q.Get("metric_code"),
		Start:       q.Get("start"),
		End:         q.Get("end"),
		Granularity: q.Get("granularity"),
		Agg:         q.Get("agg"),
		OrgID:       int64(orgID),
	}, nil
}

// queryIntStrict 解析整数查询参数：为空时用默认值，非法（含注入尝试）时报 40001。 | queryIntStrict parses integer query parameters: uses default if empty, returns 40001 if invalid (including injection attempts).
func queryIntStrict(raw string, fallback int) (int, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fallback, nil
	}
	v, err := strconv.Atoi(trimmed)
	if err != nil {
		return 0, errcode.Newf(errcode.CodeInvalidArgument, "parameter must be an integer: %v", trimmed)
	}
	return v, nil
}

// queryInt 解析整数查询参数，非法或为空时回落到默认值。 | queryInt parses integer query parameters, falls back to default if invalid or empty.
func queryInt(raw string, fallback int) int {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fallback
	}
	v, err := strconv.Atoi(trimmed)
	if err != nil {
		return fallback
	}
	return v
}

// identity 解析当前登录身份。 | identity parses the currently logged-in identity.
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

// decodeBody 解析并校验 JSON 请求体（拒绝未知字段）。 | decodeBody parses and validates JSON request body (rejects unknown fields).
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
		slog.Warn("bi httpapi: 输出响应失败", "error", err)
	}
}

// writeErr 把业务错误映射为 HTTP 响应。 | writeErr maps business errors to HTTP responses.
func writeErr(w http.ResponseWriter, r *http.Request, err error) {
	e := errcode.From(err)
	status := e.HTTPStatus()
	if status <= 0 {
		status = http.StatusInternalServerError
	}
	if status >= http.StatusInternalServerError {
		slog.ErrorContext(r.Context(), "bi httpapi: 请求失败",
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
