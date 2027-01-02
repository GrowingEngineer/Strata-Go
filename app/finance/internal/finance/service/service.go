// Package service 实现 biz_finance 财务记账服务的业务逻辑。 | The Package service implements the business logic of the biz_finance financial accounting service.
//
// 分层约定：httpapi 只做参数解码与错误映射；service 负责校验、状态机与跨服务编排； | Layered conventions: HTTPAPI only performs parameter decoding and error mapping; Service is responsible for verification, state machine, and cross-service orchestration;
// repo 负责 SQL。金额一律使用 pkg/decimals.Amount，禁止 float64。 | repo handles SQL. Amounts always use pkg/decimals.Amount, float64 is prohibited.
package service

import (
	"context"
	"strings"
	"time"

	"strata/app/finance/internal/finance/model"
	"strata/app/finance/internal/finance/repo"
	"strata/pkg/authx"
	"strata/pkg/datascope"
	"strata/pkg/dbx"
	"strata/pkg/errcode"
	"strata/pkg/remote"
)

// 默认配置值。 | Default configuration values.
const (
	// DefaultGatewayBaseURL 是 finance 调用其他 internal service 的默认入口（统一走 gateway）。 | DefaultGatewayBaseURL is the default entry point for finance to call other internal services (all through the gateway).
	DefaultGatewayBaseURL = "http://127.0.0.1:8080"
	// DefaultWorkflowDirectURL 是后台轮询直连 workflow 的默认地址（绕开 gateway 会话校验）。 | DefaultWorkflowDirectURL is the default address for background polling of direct-connected workflows (bypassing gateway session validation).
	DefaultWorkflowDirectURL = "http://127.0.0.1:8082"
	// DefaultPollInterval 是审批结果兜底轮询间隔。 | DefaultPollInterval is the fallback polling interval for approval results.
	DefaultPollInterval = 60 * time.Second
	// DefaultRequestTimeout 是单次下游调用超时。 | DefaultRequestTimeout is the timeout for a single downstream call.
	DefaultRequestTimeout = 5 * time.Second
	// DefaultPollerUserID 是兜底轮询使用的系统账号（admin），需具备全量数据权限。 | DefaultPollerUserID is the system account (admin) used for fallback polling and must have full data access permissions.
	DefaultPollerUserID = int64(1)
	// PollBatchSize 是单轮轮询处理的单据上限。 | PollBatchSize is the maximum number of documents processed in a single poll.
	PollBatchSize = 100
)

// Options 是 finance 服务装配参数。 | Options are assembly parameters for the finance service.
type Options struct {
	// GatewayBaseURL 下游服务入口，如 http://127.0.0.1:8080。 | GatewayBaseURL downstream service entry, e.g., http://127.0.0.1:8080.
	GatewayBaseURL string
	// ProcCodeExpense 报销流程定义编码，默认 fin_expense。 | ProcCodeExpense reimbursement process definition code, default is fin_expense.
	ProcCodeExpense string
	// ProcCodePayment 付款流程定义编码，默认 fin_payment。 | ProcCodePayment payment process defines the code, default fin_payment.
	ProcCodePayment string
	// TokenSecret 用于后台轮询签发服务令牌，与 JWT_SECRET 一致。 | TokenSecret is used by the backend poll to issue service tokens, same as JWT_SECRET.
	TokenSecret string
	// TokenIssuer 令牌签发方，与 JWT_ISSUER 一致。 | TokenIssuer token issuer, consistent with JWT_ISSUER.
	TokenIssuer string
	// PollerUserID 轮询使用的用户 ID，默认 1。 | PollerUserID The user ID used for polling, default is 1.
	PollerUserID int64
	// PollInterval 轮询间隔，默认 60 秒。 | PollInterval polling interval, default 60 seconds.
	PollInterval time.Duration
	// RequestTimeout 下游调用超时。 | RequestTimeout is the downstream call timeout.
	RequestTimeout time.Duration
	// AutoConsume 审批通过后是否自动把预算冻结转为已用，默认 true。 | AutoConsume whether to automatically convert budget freeze to used after approval, default true.
	AutoConsume bool
}

// Service 实现财务记账业务。 | The Service implements financial accounting business.
type Service struct {
	repo  *repo.Repo
	scope *datascope.Resolver
	wf    *workflowClient
	wfDir *workflowDirect
	bd    *basedataClient
	fl    *fileClient
	auth  *authx.Authenticator
	opts  Options
}

// Identity 是一次请求的调用者身份与数据权限。 | Identity is the caller's identity and data permissions for a single request.
type Identity struct {
	TenantID int64
	UserID   int64
	OrgID    int64
	OrgPath  string
	Scope    authx.OrgFilter
	Token    string
}

// New 装配 finance 服务。 | New assembles the finance service.
func New(store *repo.Repo, conn dbx.Querier, opts Options) (*Service, error) {
	if store == nil {
		return nil, errcode.New(errcode.CodeInternal, "finance: missing repository implementation")
	}
	if opts.GatewayBaseURL == "" {
		opts.GatewayBaseURL = DefaultGatewayBaseURL
	}
	if opts.ProcCodeExpense == "" {
		opts.ProcCodeExpense = model.DefaultProcCodeExpense
	}
	if opts.ProcCodePayment == "" {
		opts.ProcCodePayment = model.DefaultProcCodePayment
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
		scope: datascope.NewResolver(datascope.NewSQLSource(conn)),
		wf:    &workflowClient{c: remote.New(base, remote.WithName("workflow"), remote.WithTimeout(opts.RequestTimeout))},
		bd:    &basedataClient{c: remote.New(base, remote.WithName("basedata"), remote.WithTimeout(opts.RequestTimeout))},
		fl:    &fileClient{c: remote.New(base, remote.WithName("file"), remote.WithTimeout(opts.RequestTimeout))},
		opts:  opts,
	}
	if opts.TokenSecret != "" {
		auth, err := authx.NewAuthenticator(opts.TokenSecret, opts.TokenIssuer)
		if err != nil {
			return nil, errcode.Newf(errcode.CodeInternal, "finance: failed to initialize token signer: %v", err.Error())
		}
		svc.auth = auth
	}
	return svc, nil
}

// 编译期断言：finance 服务可充当数据权限解析器（与 workflow 保持同一能力口径）。 | Compile-time assertion: finance service can act as data permission resolver (maintaining same capability scope as workflow).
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
	if timeout <= 0 {
		timeout = DefaultRequestTimeout
	}
	s.wfDir = &workflowDirect{c: remote.New(strings.TrimRight(baseURL, "/"),
		remote.WithName("workflow-direct"), remote.WithTimeout(timeout))}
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

// CurrentIdentity 依据令牌声明构造当前请求身份，供 HTTP 接入层调用。 | CurrentIdentity constructs the current request identity based on token declarations for HTTP access layer calls.
func (s *Service) CurrentIdentity(ctx context.Context, token string, claims *authx.Claims) (*Identity, error) {
	return s.identity(ctx, token, claims)
}

// pollerToken 为后台轮询签发服务令牌：以 PollerUserID + 指定租户身份访问下游。 | pollerToken is the backend poll issued service token: accesses downstream with PollerUserID + specified tenant identity.
// 该令牌只用于读取流程实例状态，不修改任何数据。 | This token is only used to read workflow instance state, not to modify any data.
func (s *Service) pollerToken(tenantID int64) (string, error) {
	if s.auth == nil {
		return "", errcode.New(errcode.CodeInternal, "finance: JWT secret is not configured; cannot issue polling token")
	}
	claims := authx.Claims{
		UserID:    s.opts.PollerUserID,
		CompanyID: tenantID,
	}
	token, err := s.auth.Sign(claims)
	if err != nil {
		return "", errcode.Newf(errcode.CodeInternal, "finance: failed to issue polling token: %v", err.Error())
	}
	return token, nil
}

// mapWorkflowStatus 把 workflow 实例状态映射为财务单据状态。 | mapWorkflowStatus maps the workflow instance status to the financial document status.
// workflow 的 APPROVED/REJECTED/CANCELED 与财务单据同名；其余（RUNNING 等）返回空串表示无需落库。 | APPROVED/REJECTED/CANCELED in workflow have the same name as the financial document; The rest (RUNNING, etc.) returns empty strings indicating no inventory is needed.
func mapWorkflowStatus(status string) string {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case model.StatusApproved:
		return model.StatusApproved
	case model.StatusRejected:
		return model.StatusRejected
	case model.StatusCanceled, "WITHDRAWN":
		return model.StatusCanceled
	default:
		return ""
	}
}

// 通用校验工具。 | General validation tools.

// requireTenant 校验租户上下文。 | requireTenant validates tenant context.
func requireTenant(id *Identity) error {
	if id == nil || id.TenantID <= 0 {
		return errcode.New(errcode.CodeUnauthenticated, "missing tenant context")
	}
	return nil
}

// isValidPeriod 校验年月合法。 | isValidPeriod validates whether the year and month are valid.
func isValidPeriod(year, month int) bool {
	return year >= 2000 && year <= 2999 && month >= 1 && month <= model.MonthsPerYear
}
