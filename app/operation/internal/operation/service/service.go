package service

import (
	"bytes"
	"context"
	"database/sql"
	"strconv"
	"strings"
	"time"

	"strata/app/operation/internal/operation/model"
	"strata/app/operation/internal/operation/repo"
	"strata/pkg/authx"
	"strata/pkg/datascope"
	"strata/pkg/dbx"
	"strata/pkg/decimals"
	"strata/pkg/errcode"
	"strata/pkg/remote"
)

// Service 是经营服务的核心用例层。 | Service is the core use case layer for operating services.
type Service struct {
	repo  *repo.Repo
	idem  *repo.Idempotent
	scope *datascope.Resolver
	auth  *authx.Authenticator
	wf    workflowAPI
	wfDir workflowDirectAPI
	bd    serialAPI
	opts  Options
}

// New 装配经营服务。 | New Assemble business service.
func New(store *repo.Repo, conn dbx.Querier, opts Options) (*Service, error) {
	if store == nil {
		return nil, errcode.New(errcode.CodeInternal, "operation: missing repository implementation")
	}
	if conn == nil {
		return nil, errcode.New(errcode.CodeInternal, "operation: missing database connection")
	}
	if opts.GatewayBaseURL == "" {
		opts.GatewayBaseURL = DefaultGatewayBaseURL
	}
	if opts.ProcCodeContract == "" {
		opts.ProcCodeContract = model.DefaultProcCodeContract
	}
	if opts.PollerUserID <= 0 {
		opts.PollerUserID = DefaultPollerUserID
	}
	if opts.PollInterval <= 0 {
		opts.PollInterval = DefaultPollInterval
	}
	if opts.RequestTimeout <= 0 {
		opts.RequestTimeout = DefaultRequestTimeout
	}

	base := strings.TrimRight(opts.GatewayBaseURL, "/")
	svc := &Service{
		repo:  store,
		idem:  repo.NewIdempotent(conn),
		scope: datascope.NewResolver(datascope.NewSQLSource(conn)),
		wf:    &workflowClient{c: remote.New(base, remote.WithName("workflow"), remote.WithTimeout(opts.RequestTimeout))},
		bd:    &basedataClient{c: remote.New(base, remote.WithName("basedata"), remote.WithTimeout(opts.RequestTimeout))},
		opts:  opts,
	}
	if opts.TokenSecret != "" {
		auth, err := authx.NewAuthenticator(opts.TokenSecret, opts.TokenIssuer)
		if err != nil {
			return nil, errcode.Newf(errcode.CodeInternal, "operation: failed to initialize token signer: %v", err.Error())
		}
		svc.auth = auth
	}
	return svc, nil
}

// 编译期断言：经营服务可充当数据权限解析器（与 workflow、finance 保持同一能力口径）。 | Compile-time assertion: The business service can act as a data permission resolver (maintaining the same capability scope as workflow and finance).
var _ authx.ScopeResolver = (*Service)(nil)

// Authenticator 返回令牌校验器，供 HTTP 层中间件使用。 | Authenticator returns a token validator for use by HTTP layer middleware.
func (s *Service) Authenticator() *authx.Authenticator { return s.auth }

// Resolve 解析当前登录人的数据权限范围。 | Resolve parses the data permission scope of the current login.
func (s *Service) Resolve(ctx context.Context, claims *authx.Claims) (authx.OrgFilter, error) {
	return s.scope.Resolve(ctx, claims)
}

// Options 返回服务装配参数（只读）。 | Options returns the service assembly parameters (read-only).
func (s *Service) Options() Options { return s.opts }

// SetWorkflowDirect 注入 workflow 直连客户端，供后台轮询使用（测试可省略）。 | SetWorkflowDirect injects direct workflow client for backend polling (can be omitted in tests).
func (s *Service) SetWorkflowDirect(baseURL string, timeout time.Duration) {
	if strings.TrimSpace(baseURL) == "" {
		return
	}
	if timeout <= 0 {
		timeout = DefaultRequestTimeout
	}
	s.wfDir = &workflowDirect{c: remote.New(strings.TrimRight(baseURL, "/"),
		remote.WithName("workflow-direct"), remote.WithTimeout(timeout))}
}

// CurrentIdentity 依据令牌声明构造当前请求身份，供 HTTP 接入层调用。 | CurrentIdentity constructs the current request identity based on token declarations for HTTP access layer calls.
func (s *Service) CurrentIdentity(ctx context.Context, token string, claims *authx.Claims) (*Identity, error) {
	return s.identity(ctx, token, claims)
}

// identity 由登录态构造调用者身份，并解析数据权限。 | Identity constructs the caller's identity from the login state and parses the data permissions.
func (s *Service) identity(ctx context.Context, token string, claims *authx.Claims) (*Identity, error) {
	if claims == nil || claims.UserID <= 0 || claims.CompanyID <= 0 {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	scope, err := s.scope.Resolve(ctx, claims)
	if err != nil {
		return nil, err
	}
	return &Identity{
		TenantID: claims.CompanyID,
		UserID:   claims.UserID,
		OrgID:    claims.OrgID,
		OrgPath:  claims.OrgPath,
		Scope:    scope,
		Token:    token,
	}, nil
}

// pollerToken 为后台轮询签发服务令牌：只用于读取流程实例状态，不修改任何业务数据。 | pollerToken Token for background polling issuance service: only used to read process instance status, does not modify any business data.
func (s *Service) pollerToken(tenantID int64) (string, error) {
	if s.auth == nil {
		return "", errcode.New(errcode.CodeInternal, "operation: JWT secret is not configured; cannot issue polling token")
	}
	return s.auth.Sign(authx.Claims{
		UserID:    s.opts.PollerUserID,
		CompanyID: tenantID,
	})
}

// withTx 在事务中执行 fn，自动提交或回滚。 | withTx executes fn within a transaction, automatically committing or rolling back.
func (s *Service) withTx(ctx context.Context, fn func(ctx context.Context, tx *sql.Tx) error) error {
	return dbx.WithTx(ctx, s.repo.DB(), nil, func(ctx context.Context, tx *sql.Tx) error {
		return fn(ctx, tx)
	})
}

// Idempotent 暴露幂等仓储给事件消费者。 | Idempotent Expose idempotent repository to event consumers.
func (s *Service) Idempotent() *repo.Idempotent { return s.idem }

// normalizeStatus 归一化状态文本（去空格并转大写）。 | normalizeStatus normalize status text (remove spaces and convert to uppercase).
func normalizeStatus(raw string) string {
	return strings.ToUpper(strings.TrimSpace(raw))
}

// requireTenant 校验租户上下文。 | requireTenant validates tenant context.
func requireTenant(id *Identity) error {
	if id == nil || id.TenantID <= 0 {
		return errcode.New(errcode.CodeUnauthenticated, "missing tenant context")
	}
	return nil
}

// requireOrg 校验组织上下文。 | requireOrg Validate organizational context.
func requireOrg(id *Identity) error {
	if id == nil || id.OrgID <= 0 {
		return errcode.New(errcode.CodeInvalidArgument, "missing organization information; contact an administrator to complete your organization assignment")
	}
	return nil
}

// requireText 校验必填文本。 | requireText Validate required text.
func requireText(value, field string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", errcode.Newf(errcode.CodeInvalidArgument, "%v cannot be empty", field)
	}
	if len([]rune(trimmed)) > 128 {
		return "", errcode.Newf(errcode.CodeInvalidArgument, "%v must not exceed 128 characters", field)
	}
	return trimmed, nil
}

// requirePositive 校验金额必须为正数（金额统一使用 decimals.Amount，禁止 float64）。 | requirePositive Validate that the amount must be positive (amounts uniformly use decimals.Amount, float64 is prohibited).
func requirePositive(amount decimals.Amount, field string) error {
	if amount.IsNegative() || amount.IsZero() {
		return errcode.Newf(errcode.CodeInvalidArgument, "%v must be greater than 0", field)
	}
	return nil
}

// itoa 将 int64 转为十进制字符串（用于错误提示拼装）。 | itoa converts int64 to a decimal string (used for assembling error messages).
func itoa(v int64) string { return strconv.FormatInt(v, 10) }

// isNotFound 判断错误是否为资源不存在。 | isNotFound Determine if the error is a resource not found.
func isNotFound(err error) bool { return errcode.Is(err, errcode.CodeNotFound) }

// trimSpaceBytes 去除字节串首尾空白。 | trimSpaceBytes removes leading and trailing whitespace from a byte slice.
func trimSpaceBytes(raw []byte) []byte { return bytes.TrimSpace(raw) }
