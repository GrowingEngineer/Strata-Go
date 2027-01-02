// Package authx 承载 JWT 签发/验签、HTTP 中间件与数据权限下推骨架。 | Package authx handles JWT issue/validation, HTTP middleware, and data permission pushback framework.
package authx

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// TokenTypeAccess 表示访问令牌。 | TokenTypeAccess represents the access token.
const TokenTypeAccess = "access"

// DefaultTokenTTL 是访问令牌默认有效期。 | DefaultTokenTTL is the default validity period of access tokens.
const DefaultTokenTTL = 2 * time.Hour

// 错误定义。 | Error definitions.
var (
	ErrMissingToken = errors.New("authx: missing access token")
	ErrInvalidToken = errors.New("authx: invalid access token")
)

// DataScope 是数据权限范围，与组织闭包表配合下推过滤条件。 | DataScope is a data permission scope, working with organizational closure tables to push down filtering conditions.
type DataScope string

// 数据权限取值。 | Data permission values.
const (
	ScopeAll        DataScope = "ALL"          // 全租户 | All tenants
	ScopeCompany    DataScope = "COMPANY"      // 本公司 | Our company
	ScopeDeptAndSub DataScope = "DEPT_AND_SUB" // 本部门及下级 | This department and subordinates
	ScopeSelfAndSub DataScope = "SELF_AND_SUB" // 本人及下级 | Myself and subordinates
	ScopeSelf       DataScope = "SELF"         // 仅本人 | Only self
)

// Claims 是平台访问令牌载荷，字段与 IAM 签发契约保持一致。 | Claims is the strata access token payload, fields consistent with IAM issuance contract.
type Claims struct {
	UserID    int64     `json:"uid"`
	Username  string    `json:"usr"`
	CompanyID int64     `json:"cid"`
	OrgID     int64     `json:"oid"`
	OrgPath   string    `json:"opath"`
	Roles     []string  `json:"roles,omitempty"`
	Scope     DataScope `json:"scope"`
	TokenType string    `json:"typ"`
	// TokenVersion 是签发时的用户令牌版本号，登出或踢下线后库中版本递增， | TokenVersion is the version number of the user token at issuance. After logging out or being taken offline, the version in the library increments.
	// 旧的访问令牌随之失效（网关侧据此与 Redis 会话键比对）。 | The old access token is then invalidated (the gateway side matches this with the Redis session key).
	TokenVersion int `json:"tv"`
	jwt.RegisteredClaims
}

// HasRole 判断是否具备指定角色。 | HasRole determines if the specified role is held.
func (c *Claims) HasRole(role string) bool {
	for _, r := range c.Roles {
		if r == role {
			return true
		}
	}
	return false
}

// Option 是 Authenticator 的可选配置。 | Option is optional configuration for Authenticator.
type Option func(*Authenticator)

// WithTokenTTL 设置签发有效期。 | WithTokenTTL sets the issuance validity period.
func WithTokenTTL(ttl time.Duration) Option {
	return func(a *Authenticator) {
		if ttl > 0 {
			a.ttl = ttl
		}
	}
}

// WithLeeway 设置时钟偏移容忍。 | WithLeeway sets clock offset tolerance.
func WithLeeway(d time.Duration) Option { return func(a *Authenticator) { a.leeway = d } }

// Authenticator 负责签发与校验访问令牌。 | Authenticator is responsible for issuing and verifying access tokens.
type Authenticator struct {
	key    []byte
	issuer string
	ttl    time.Duration
	leeway time.Duration
	parser *jwt.Parser
}

// NewAuthenticator 创建验签器。生产环境密钥必须来自密钥管理，长度不少于 32 字节。 | NewAuthenticator creates a verifier. Production environment keys must come from key management, at least 32 bytes.
func NewAuthenticator(secret, issuer string, opts ...Option) (*Authenticator, error) {
	if strings.TrimSpace(secret) == "" {
		return nil, errors.New("authx: JWT 密钥不能为空")
	}
	a := &Authenticator{
		key:    []byte(secret),
		issuer: issuer,
		ttl:    DefaultTokenTTL,
	}
	for _, opt := range opts {
		opt(a)
	}
	parserOpts := []jwt.ParserOption{
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
	}
	if a.issuer != "" {
		parserOpts = append(parserOpts, jwt.WithIssuer(a.issuer))
	}
	if a.leeway > 0 {
		parserOpts = append(parserOpts, jwt.WithLeeway(a.leeway))
	}
	a.parser = jwt.NewParser(parserOpts...)
	return a, nil
}

// Sign 签发访问令牌，未设置过期时间时按 TTL 补齐。 | Sign issues access tokens; if no expiration time is set, TTL is used to fill in the token.
func (a *Authenticator) Sign(claims Claims) (string, error) {
	now := time.Now()
	if claims.ExpiresAt == nil {
		claims.ExpiresAt = jwt.NewNumericDate(now.Add(a.ttl))
	}
	if claims.IssuedAt == nil {
		claims.IssuedAt = jwt.NewNumericDate(now)
	}
	if claims.NotBefore == nil {
		claims.NotBefore = jwt.NewNumericDate(now)
	}
	if claims.TokenType == "" {
		claims.TokenType = TokenTypeAccess
	}
	claims.Issuer = a.issuer
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(a.key)
	if err != nil {
		return "", fmt.Errorf("authx: 签发令牌失败: %w", err)
	}
	return token, nil
}

// Verify 校验令牌并返回载荷。 | Verify the token and return the payload.
func (a *Authenticator) Verify(token string) (*Claims, error) {
	if strings.TrimSpace(token) == "" {
		return nil, ErrMissingToken
	}
	claims := &Claims{}
	parsed, err := a.parser.ParseWithClaims(token, claims, func(*jwt.Token) (any, error) {
		return a.key, nil
	})
	if err != nil || !parsed.Valid {
		return nil, fmt.Errorf("%w: %v", ErrInvalidToken, err)
	}
	return claims, nil
}

// BearerToken 从请求头 Authorization 中提取 Bearer 令牌。 | BearerToken extracts Bearer token from the request header Authorization.
func BearerToken(r *http.Request) string {
	raw := r.Header.Get("Authorization")
	if raw == "" {
		return ""
	}
	const prefix = "Bearer "
	if len(raw) > len(prefix) && strings.EqualFold(raw[:len(prefix)], prefix) {
		return strings.TrimSpace(raw[len(prefix):])
	}
	return ""
}

type claimsKey struct{}

// WithClaims 把令牌载荷写入上下文。 | WithClaims writes the token payload into context.
func WithClaims(ctx context.Context, claims *Claims) context.Context {
	return context.WithValue(ctx, claimsKey{}, claims)
}

// ClaimsFromContext 从上下文取回令牌载荷。 | ClaimsFromContext retrieves the token payload from the context.
func ClaimsFromContext(ctx context.Context) (*Claims, bool) {
	claims, ok := ctx.Value(claimsKey{}).(*Claims)
	return claims, ok
}
