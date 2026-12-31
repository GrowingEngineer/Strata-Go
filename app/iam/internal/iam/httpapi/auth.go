package httpapi

import (
	"net/http"

	"platform/app/iam/internal/iam/service"
)

type loginRequest struct {
	TenantCode string `json:"tenant_code"`
	Username   string `json:"username"`
	Password   string `json:"password"`
}

// login 处理用户名密码登录。 | login handles username and password login.
func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	result, err := h.svc.Login(r.Context(), service.LoginInput{
		TenantCode: req.TenantCode,
		Username:   req.Username,
		Password:   req.Password,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, result)
}

// logout 使当前会话失效并递增令牌版本。 | Logout invalidates the current session and increments the token version.
func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	version, err := h.svc.Logout(r.Context(), c)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, map[string]any{"token_version": version})
}

// me 返回当前登录用户信息。 | me returns the current logged-in user information.
func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	result, err := h.svc.Me(r.Context(), c)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, result)
}
