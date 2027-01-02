// Package service 承载 IAM 的业务逻辑：登录登出、组织树、用户、角色与数据权限解析。 | Package service carries the business logic of IAM: logout, organizational tree, users, roles, and data permission resolution.
package service

import (
	"errors"
	"time"

	"strata/app/iam/internal/iam/orgtree"
	"strata/app/iam/internal/iam/repo"
	"strata/pkg/authx"
	"strata/pkg/session"
)

// Options 是 IAM 服务运行参数，均来自环境变量注入。 | Options are the operating parameters of the IAM service, all injected from environment variables.
type Options struct {
	TenantCode  string
	TokenIssuer string
	TokenSecret string
	TokenTTL    time.Duration
	// InternalToken 是内部接口 X-Internal-Token 共享密钥（/internal/iam/claims 校验）。 | InternalToken is the shared secret for the internal endpoint header X-Internal-Token (checked by /internal/iam/claims).
	InternalToken string
}

// Service 是 IAM 业务服务。 | Service is an IAM business service.
type Service struct {
	repo          *repo.Repo
	tree          *orgtree.Tree
	sess          *session.Store
	auth          *authx.Authenticator
	tenantCode    string
	ttl           time.Duration
	internalToken string
}

// New 创建 IAM 业务服务。 | Newly create IAM business service.
func New(opts Options, store *repo.Repo, tree *orgtree.Tree, sess *session.Store) (*Service, error) {
	if store == nil {
		return nil, errors.New("iam: 仓储不能为空")
	}
	if opts.TokenSecret == "" {
		return nil, errors.New("iam: JWT 密钥不能为空")
	}
	tenantCode := opts.TenantCode
	if tenantCode == "" {
		tenantCode = "strata"
	}
	ttl := opts.TokenTTL
	if ttl <= 0 {
		ttl = authx.DefaultTokenTTL
	}
	auth, err := authx.NewAuthenticator(opts.TokenSecret, opts.TokenIssuer, authx.WithTokenTTL(ttl))
	if err != nil {
		return nil, err
	}
	return &Service{
		repo:          store,
		tree:          tree,
		sess:          sess,
		auth:          auth,
		tenantCode:    tenantCode,
		ttl:           ttl,
		internalToken: opts.InternalToken,
	}, nil
}

// Authenticator 返回令牌签发器，供 HTTP 层按需复用。 | Authenticator returns to the token issuer for on-demand reuse by the HTTP layer.
func (s *Service) Authenticator() *authx.Authenticator { return s.auth }

// Repo 返回仓储，供健康检查使用。 | Repo returns the repository for health check purposes.
func (s *Service) Repo() *repo.Repo { return s.repo }

// Tree 返回组织树服务。 | Tree returns the organizational tree service.
func (s *Service) Tree() *orgtree.Tree { return s.tree }

// InternalToken 返回内部接口共享密钥，供 HTTP 层做常量时间比对。 | InternalToken returns the shared secret for internal endpoints for constant-time comparison in the HTTP layer.
func (s *Service) InternalToken() string { return s.internalToken }
