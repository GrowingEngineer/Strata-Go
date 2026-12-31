package gateway

import (
	"net/http"
	"strings"

	"platform/pkg/authx"
	"platform/pkg/errcode"
)

// whitelist 是免鉴权路径（精确匹配）。 | whitelist is an authentication-free path (exact match).
var whitelist = map[string]struct{}{
	"/healthz":                   {},
	"/metrics":                   {},
	"/gateway/routes":            {},
	"/api/v1/iam/auth/login":     {},
	"/api/v1/iam/auth/refresh":   {},
	"/api/v1/iam/auth/publickey": {},
}

// whitelistPrefixes 是免鉴权路径前缀。 | whitelistPrefixes are path prefixes exempt from authentication.
var whitelistPrefixes = []string{"/api/v1/iam/auth/login/"}

// IsWhitelisted 判断路径是否免鉴权。 | IsWhitelisted determines whether a path is exempt from authentication.
func IsWhitelisted(path string) bool {
	if _, ok := whitelist[path]; ok {
		return true
	}
	for _, p := range whitelistPrefixes {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	return false
}

// authMiddleware 校验 JWT 并核验 Redis 会话（含 token_version 比对）。 | authMiddleware validates JWT and verifies the Redis session (including token_version comparison).
func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if IsWhitelisted(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		token := authx.BearerToken(r)
		if token == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"code":    int(errcode.CodeUnauthenticated),
				"message": "缺少访问令牌",
			})
			return
		}
		claims, err := s.auth.Verify(token)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"code":    int(errcode.CodeUnauthenticated),
				"message": "访问令牌无效或已过期",
			})
			return
		}
		if s.sessions != nil {
			ok, err := s.sessions.Exists(r.Context(), claims.UserID, claims.TokenVersion)
			if err != nil {
				writeJSON(w, http.StatusServiceUnavailable, map[string]any{
					"code":    int(errcode.CodeUnavailable),
					"message": "会话服务暂不可用",
				})
				return
			}
			if !ok {
				writeJSON(w, http.StatusUnauthorized, map[string]any{
					"code":    int(errcode.CodeUnauthenticated),
					"message": "登录状态已失效，请重新登录",
				})
				return
			}
		}
		ctx := authx.WithClaims(r.Context(), claims)
		if info, ok := ctx.Value(reqInfoKey{}).(*reqInfo); ok {
			info.userID = claims.UserID
			info.username = claims.Username
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
