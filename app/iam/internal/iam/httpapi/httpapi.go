// Package httpapi 提供 IAM 服务的 HTTP 接入层：路由、JSON 编解码与统一错误响应。 | The httpapi package provides the HTTP access layer for the IAM service: routing, JSON encoding/decoding, and unified error responses.
package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"strata/app/iam/internal/iam/service"
	"strata/pkg/authx"
	"strata/pkg/errcode"
	"strata/pkg/i18n"
)

// Handler 承载 IAM HTTP 处理器。 | Handler hosts the IAM HTTP handler.
type Handler struct {
	svc *service.Service
}

// New 创建 HTTP 处理器。 | New creates the HTTP handler.
func New(svc *service.Service) *Handler { return &Handler{svc: svc} }

// Routes 返回挂载了鉴权中间件的路由表。 | Routes returns the routing table with the authentication middleware mounted.
// 登录接口与健康检查无需鉴权，其余 /api/v1/iam/** 必须携带有效令牌。 | Login interface and health checks do not require authentication; other /api/v1/iam/** must carry a valid token.
func (h *Handler) Routes() http.Handler {
	public := http.NewServeMux()
	public.HandleFunc("POST /api/v1/iam/auth/login", h.login)
	public.HandleFunc("POST /internal/iam/claims", h.internalClaims)
	public.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "service": "iam"})
	})

	protected := http.NewServeMux()
	protected.HandleFunc("POST /api/v1/iam/auth/logout", h.logout)
	protected.HandleFunc("GET /api/v1/iam/me", h.me)

	protected.HandleFunc("GET /api/v1/iam/orgs/tree", h.orgTree)
	protected.HandleFunc("POST /api/v1/iam/orgs", h.createOrg)
	protected.HandleFunc("GET /api/v1/iam/orgs/{id}", h.getOrg)
	protected.HandleFunc("PUT /api/v1/iam/orgs/{id}", h.updateOrg)
	protected.HandleFunc("DELETE /api/v1/iam/orgs/{id}", h.deleteOrg)
	protected.HandleFunc("POST /api/v1/iam/orgs/{id}/move", h.moveOrg)
	protected.HandleFunc("GET /api/v1/iam/orgs/{id}/descendants", h.orgDescendants)

	protected.HandleFunc("GET /api/v1/iam/users", h.listUsers)
	protected.HandleFunc("POST /api/v1/iam/users", h.createUser)
	protected.HandleFunc("PUT /api/v1/iam/users/{id}/status", h.setUserStatus)
	protected.HandleFunc("GET /api/v1/iam/users/{id}/roles", h.userRoles)
	protected.HandleFunc("PUT /api/v1/iam/users/{id}/roles", h.assignRoles)

	protected.HandleFunc("GET /api/v1/iam/roles", h.listRoles)
	protected.HandleFunc("POST /api/v1/iam/roles", h.createRole)
	protected.HandleFunc("PUT /api/v1/iam/roles/{id}", h.updateRole)
	protected.HandleFunc("DELETE /api/v1/iam/roles/{id}", h.deleteRole)
	protected.HandleFunc("GET /api/v1/iam/roles/{id}/permissions", h.rolePermissions)
	protected.HandleFunc("PUT /api/v1/iam/roles/{id}/permissions", h.bindPermissions)
	protected.HandleFunc("PUT /api/v1/iam/roles/{id}/data-scope", h.setDataScope)
	protected.HandleFunc("GET /api/v1/iam/permissions", h.listPermissions)

	public.Handle("/api/v1/iam/", h.svc.Authenticator().Middleware(protected))
	return i18n.Middleware(public)
}

// ---- 通用工具 | General Tools ----

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeOK(w http.ResponseWriter, data any) {
	writeJSON(w, http.StatusOK, map[string]any{"code": 0, "message": "ok", "data": data})
}

func writeErr(w http.ResponseWriter, err error) {
	var e *errcode.Error
	if errors.As(err, &e) {
		writeJSON(w, e.HTTPStatus(), map[string]any{"code": int(e.Code()), "message": e.MessageFor(i18n.LocaleOfWriter(w))})
		return
	}
	writeJSON(w, http.StatusInternalServerError, map[string]any{
		"code":    int(errcode.CodeInternal),
		"message": errcode.Localize(err, i18n.LocaleOfWriter(w)),
	})
}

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

func claims(r *http.Request) (*authx.Claims, error) {
	c, ok := authx.ClaimsFromContext(r.Context())
	if !ok {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	return c, nil
}

func pathID(r *http.Request, name string) (int64, error) {
	raw := r.PathValue(name)
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, errcode.Newf(errcode.CodeInvalidArgument, "invalid path parameter %s", name)
	}
	return id, nil
}

func queryInt64(r *http.Request, name string) (int64, error) {
	raw := strings.TrimSpace(r.URL.Query().Get(name))
	if raw == "" {
		return 0, nil
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, errcode.Newf(errcode.CodeInvalidArgument, "parameter %s must be an integer", name)
	}
	return v, nil
}

func queryInt(r *http.Request, name string, def int) (int, error) {
	raw := strings.TrimSpace(r.URL.Query().Get(name))
	if raw == "" {
		return def, nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return 0, errcode.Newf(errcode.CodeInvalidArgument, "parameter %s must be an integer", name)
	}
	return v, nil
}

func queryBool(r *http.Request, name string) bool {
	raw := strings.ToLower(strings.TrimSpace(r.URL.Query().Get(name)))
	return raw == "1" || raw == "true" || raw == "yes"
}

func tenantOf(c *authx.Claims) int64 { return c.CompanyID }
