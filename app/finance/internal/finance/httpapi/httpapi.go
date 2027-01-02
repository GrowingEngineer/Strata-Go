// Package httpapi 是财务记账服务的 HTTP 接入层，只用标准库 net/http。 | Package httpapi is the HTTP access layer for the financial accounting service, using only the standard library net/http.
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

	"strata/app/finance/internal/finance/service"
	"strata/pkg/authx"
	"strata/pkg/dbx"
	"strata/pkg/errcode"
	"strata/pkg/i18n"
)

// apiPrefix 是财务服务的接口前缀。 | apiPrefix is the financial service API prefix.
const apiPrefix = "/api/v1/finance"

// maxBodyBytes 是 JSON 请求体上限。 | maxBodyBytes is the JSON request body limit.
const maxBodyBytes int64 = 1 << 20

// Handler 汇总财务服务 HTTP 处理器。 | Handler aggregates the financial services HTTP processor.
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
	// 会计科目 | Accounting Subject
	protected.HandleFunc("GET "+apiPrefix+"/accounts/tree", h.accountTree)
	protected.HandleFunc("POST "+apiPrefix+"/accounts", h.createAccount)
	protected.HandleFunc("PUT "+apiPrefix+"/accounts/{id}", h.updateAccount)
	// 会计期间 | Accounting period
	protected.HandleFunc("GET "+apiPrefix+"/periods", h.listPeriods)
	protected.HandleFunc("POST "+apiPrefix+"/periods", h.initPeriods)
	protected.HandleFunc("POST "+apiPrefix+"/periods/{year}/{month}/close", h.closePeriod)
	protected.HandleFunc("POST "+apiPrefix+"/periods/{year}/{month}/reopen", h.reopenPeriod)
	// 凭证 | Voucher
	protected.HandleFunc("POST "+apiPrefix+"/vouchers", h.createVoucher)
	protected.HandleFunc("GET "+apiPrefix+"/vouchers", h.listVouchers)
	protected.HandleFunc("GET "+apiPrefix+"/vouchers/{id}", h.getVoucher)
	protected.HandleFunc("PUT "+apiPrefix+"/vouchers/{id}", h.updateVoucher)
	protected.HandleFunc("POST "+apiPrefix+"/vouchers/{id}/post", h.postVoucher)
	protected.HandleFunc("POST "+apiPrefix+"/vouchers/{id}/void", h.voidVoucher)
	// 报表 | Report
	protected.HandleFunc("GET "+apiPrefix+"/reports/trial-balance", h.trialBalance)
	// 报销 | reimbursement
	protected.HandleFunc("POST "+apiPrefix+"/expenses", h.createExpense)
	protected.HandleFunc("GET "+apiPrefix+"/expenses", h.listExpenses)
	protected.HandleFunc("GET "+apiPrefix+"/expenses/{id}", h.getExpense)
	protected.HandleFunc("PUT "+apiPrefix+"/expenses/{id}", h.updateExpense)
	protected.HandleFunc("POST "+apiPrefix+"/expenses/{id}/submit", h.submitExpense)
	protected.HandleFunc("POST "+apiPrefix+"/expenses/{id}/cancel", h.cancelExpense)
	protected.HandleFunc("POST "+apiPrefix+"/expenses/{id}/voucher", h.generateExpenseVoucher)
	// 发票 | Invoice
	protected.HandleFunc("POST "+apiPrefix+"/invoices", h.createInvoice)
	protected.HandleFunc("GET "+apiPrefix+"/invoices", h.listInvoices)
	protected.HandleFunc("POST "+apiPrefix+"/invoices/{id}/verify", h.verifyInvoice)
	// 付款 | Payment
	protected.HandleFunc("POST "+apiPrefix+"/payments", h.createPayment)
	protected.HandleFunc("GET "+apiPrefix+"/payments", h.listPayments)
	protected.HandleFunc("POST "+apiPrefix+"/payments/{id}/submit", h.submitPayment)
	protected.HandleFunc("POST "+apiPrefix+"/payments/{id}/pay", h.payPayment)
	// 预算 | Budget
	protected.HandleFunc("GET "+apiPrefix+"/budgets", h.listBudgets)
	protected.HandleFunc("POST "+apiPrefix+"/budgets", h.createBudget)
	protected.HandleFunc("PUT "+apiPrefix+"/budgets/{id}", h.updateBudget)
	protected.HandleFunc("GET "+apiPrefix+"/budgets/{id}/execs", h.listBudgetExecs)
	protected.HandleFunc("POST "+apiPrefix+"/budgets/{id}/release", h.releaseBudget)
	protected.HandleFunc("POST "+apiPrefix+"/budgets/{id}/consume", h.consumeBudget)

	public.Handle(apiPrefix+"/", h.svc.Authenticator().Middleware(protected))
	return i18n.Middleware(public)
}

// healthz 是探活接口。 | healthz is a liveness probe interface.
func (h *Handler) healthz(w http.ResponseWriter, _ *http.Request) {
	writeOK(w, map[string]any{"service": "finance", "time": time.Now().Format(time.RFC3339Nano)})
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

// identity 构造当前请求身份（租户、用户、数据权限、原始令牌）。 | identity constructs the current request identity (tenant, user, data permissions, original token).
func (h *Handler) identity(r *http.Request) (*service.Identity, error) {
	c, ok := authx.ClaimsFromContext(r.Context())
	if !ok || c == nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing access token")
	}
	token, err := bearerToken(r)
	if err != nil {
		return nil, err
	}
	return h.svc.CurrentIdentity(r.Context(), token, c)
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

// pathInt 解析路径中的正整数（如年份、月份）。 | pathInt parses positive integers in path (e.g., year, month).
func pathInt(r *http.Request, name string) (int, error) {
	raw := r.PathValue(name)
	v, err := strconv.Atoi(raw)
	if err != nil || v <= 0 {
		return 0, errcode.Newf(errcode.CodeInvalidArgument, "invalid path parameter %v", name)
	}
	return v, nil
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

// queryInt 解析查询参数中的整数，缺省返回 0。 | queryInt parses integers in the query parameters, returns 0 by default.
func queryInt(r *http.Request, name string) int {
	v, err := strconv.Atoi(r.URL.Query().Get(name))
	if err != nil {
		return 0
	}
	return v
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
