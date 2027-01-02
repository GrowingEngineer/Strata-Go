// Package service 承载流程中心业务逻辑：流程定义管理、实例发起、串行审批引擎、 | Package service carries the core business logic of the process: process definition management, instance initiation, serial approval engine,
// 待办与已办查询、审批与驳回处理，以及列表接口的数据权限过滤。 | To-do and done query, approval and rejection handling, and data permission filtering for list interfaces.
package service

import (
	"context"
	"errors"
	"time"

	"strata/app/workflow/internal/workflow/repo"
	"strata/pkg/authx"
)

// DefaultTokenTTL 是访问令牌默认有效期，与 IAM 侧保持一致。 | DefaultTokenTTL is the default validity period for access tokens, consistent with IAM side.
const DefaultTokenTTL = 2 * time.Hour

// OrgFilterProvider 是列表接口的数据权限依赖，默认实现由跨库只读 DataScopeResolver 提供。 | OrgFilterProvider is the data permission dependency of the list interface, and by default is provided by the cross-database read-only DataScopeResolver.
type OrgFilterProvider interface {
	Resolve(ctx context.Context, claims *authx.Claims) (authx.OrgFilter, error)
}

// Options 是流程服务的装配参数，敏感配置一律来自环境变量。 | Options are assembly parameters for process services, and sensitive configurations all come from environment variables.
type Options struct {
	TokenIssuer string
	TokenSecret string
	TokenTTL    time.Duration
	// InternalToken 是内部接口 X-Internal-Token 共享密钥（AI 任务上下文/结果回调）。 | InternalToken is the shared secret for internal endpoint header X-Internal-Token (AI task context/result callbacks).
	InternalToken string
	// AIAllowedModels 是 AI 节点 ai_config.model 允许的模型白名单，为空表示不限制。 | AIAllowedModels is the allowlist for ai_config.model on AI nodes; empty means unrestricted.
	AIAllowedModels []string
}

// Service 是流程中心的服务入口。 | Service is the entry point for process center services.
type Service struct {
	repo  *repo.Repo
	auth  *authx.Authenticator
	scope OrgFilterProvider
	opts  Options
}

// New 装配流程服务。仓储与数据权限解析器必须显式注入。 | New assembles the process service. Repository and data permission resolver must be explicitly injected.
func New(opts Options, store *repo.Repo, scope OrgFilterProvider) (*Service, error) {
	if store == nil {
		return nil, errors.New("workflow: 仓储不能为空")
	}
	if scope == nil {
		return nil, errors.New("workflow: 数据权限解析器不能为空")
	}
	ttl := opts.TokenTTL
	if ttl <= 0 {
		ttl = DefaultTokenTTL
	}
	auth, err := authx.NewAuthenticator(opts.TokenSecret, opts.TokenIssuer, authx.WithTokenTTL(ttl))
	if err != nil {
		return nil, err
	}
	return &Service{repo: store, auth: auth, scope: scope, opts: opts}, nil
}

// Authenticator 返回令牌校验器，供 HTTP 层中间件使用。 | Authenticator returns a token validator for use by HTTP layer middleware.
func (s *Service) Authenticator() *authx.Authenticator { return s.auth }

// Repo 返回仓储，供健康检查等装配代码使用。 | Repo returns to the warehouse for use in assembly codes such as health checks.
func (s *Service) Repo() *repo.Repo { return s.repo }

// InternalToken 返回内部接口共享密钥，供 HTTP 层做常量时间比对。 | InternalToken returns the shared secret for internal endpoints for constant-time comparison in the HTTP layer.
func (s *Service) InternalToken() string { return s.opts.InternalToken }

// Resolve 代理数据权限解析，使服务自身满足 authx.ScopeResolver。 | Resolve proxy data permission parsing, enabling the service itself to meet authx. ScopeResolver。
func (s *Service) Resolve(ctx context.Context, claims *authx.Claims) (authx.OrgFilter, error) {
	return s.scope.Resolve(ctx, claims)
}

var _ authx.ScopeResolver = (*Service)(nil)
