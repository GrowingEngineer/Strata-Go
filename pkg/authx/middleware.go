package authx

import (
	"encoding/json"
	"net/http"
)

// Middleware 返回 JWT 验签中间件：验签通过后把 Claims 注入上下文， | Middleware returns JWT verification middleware: after verification passes, it injects Claims into the context,
// 失败直接返回 401。白名单路径由调用方在挂载前放行。 | Failure returns 401 directly. Whitelist paths are allowed by the caller before mounting.
func (a *Authenticator) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := BearerToken(r)
		if token == "" {
			writeUnauthorized(w, ErrMissingToken.Error())
			return
		}
		claims, err := a.Verify(token)
		if err != nil {
			writeUnauthorized(w, "访问令牌无效或已过期")
			return
		}
		next.ServeHTTP(w, r.WithContext(WithClaims(r.Context(), claims)))
	})
}

// RequireRoles 返回角色校验中间件，需挂在 Middleware 之后。 | RequireRoles returns role-checking middleware, must be mounted after Middleware.
func RequireRoles(roles ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims, ok := ClaimsFromContext(r.Context())
			if !ok {
				writeUnauthorized(w, ErrMissingToken.Error())
				return
			}
			for _, role := range roles {
				if claims.HasRole(role) {
					next.ServeHTTP(w, r)
					return
				}
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":    40301,
				"message": "无访问权限",
			})
		})
	}
}

func writeUnauthorized(w http.ResponseWriter, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusUnauthorized)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"code":    40101,
		"message": msg,
	})
}
