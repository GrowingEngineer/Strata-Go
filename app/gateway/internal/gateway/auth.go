package gateway

import (
	"net/http"
	"strings"

	"strata/pkg/authx"
	"strata/pkg/errcode"
	"strata/pkg/i18n"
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

// MCP 端点与 PAT 前缀：/api/v1/ai/mcp 仅接受 plat_pat_* 令牌，其余请求路径不允许使用 PAT。 | MCP endpoint and PAT prefix: /api/v1/ai/mcp only accepts plat_pat_* tokens; other request paths do not allow PATs.
const (
	mcpEndpointPath = "/api/v1/ai/mcp"
	patTokenPrefix  = "plat_pat_"
	// tokenTypeAIActor 是 AI 服务签发的委派令牌类型，跳过 Redis 会话校验（仍有短 TTL 与验签）。 | tokenTypeAIActor is the delegated token type signed by the AI service; Redis session verification is skipped (short TTL and signature still enforced).
	tokenTypeAIActor = "ai_actor"
)

// authMiddleware 校验 JWT 并核验 Redis 会话（含 token_version 比对）。 | authMiddleware validates JWT and verifies the Redis session (including token_version comparison).
// 特殊路径：/api/v1/ai/mcp 只透传 PAT（plat_pat_*）由 ai 服务校验；PAT 出现在其他路径一律拒绝；ai_actor 委派令牌跳过会话校验。 | Special paths: /api/v1/ai/mcp only passes through PATs (plat_pat_*) to be verified by the ai service; PATs on other paths are rejected; ai_actor delegated tokens skip session verification.
func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		loc := i18n.FromRequest(r)
		path := r.URL.Path
		if IsWhitelisted(path) {
			next.ServeHTTP(w, r)
			return
		}
		token := authx.BearerToken(r)
		if path == mcpEndpointPath {
			// MCP 端点只接受 PAT，JWT 一律拒绝并由 ai 服务在响应前再校验 PAT。 | MCP endpoint only accepts PATs; JWTs are rejected here and ai verifies the PAT before handling JSON-RPC.
			if strings.HasPrefix(token, patTokenPrefix) {
				next.ServeHTTP(w, r)
				return
			}
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"code":    int(errcode.CodeUnauthenticated),
				"message": "MCP_REQUIRES_PAT",
			})
			return
		}
		if strings.HasPrefix(token, patTokenPrefix) {
			// PAT 不允许访问 MCP 以外的任何接口。 | PATs are not allowed on any endpoint other than MCP.
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"code":    int(errcode.CodeUnauthenticated),
				"message": "MCP_REQUIRES_PAT",
			})
			return
		}
		if token == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"code":    int(errcode.CodeUnauthenticated),
				"message": i18n.T(loc, "missing access token"),
			})
			return
		}
		claims, err := s.auth.Verify(token)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"code":    int(errcode.CodeUnauthenticated),
				"message": i18n.T(loc, "access token is invalid or expired"),
			})
			return
		}
		if s.sessions != nil && claims.TokenType != tokenTypeAIActor {
			ok, err := s.sessions.Exists(r.Context(), claims.UserID, claims.TokenVersion)
			if err != nil {
				writeJSON(w, http.StatusServiceUnavailable, map[string]any{
					"code":    int(errcode.CodeUnavailable),
					"message": i18n.T(loc, "session service is unavailable"),
				})
				return
			}
			if !ok {
				writeJSON(w, http.StatusUnauthorized, map[string]any{
					"code":    int(errcode.CodeUnauthenticated),
					"message": i18n.T(loc, "login session is no longer valid; please sign in again"),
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
