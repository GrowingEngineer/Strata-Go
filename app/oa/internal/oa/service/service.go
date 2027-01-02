package service

import (
	"context"
	"strings"
	"time"

	"strata/app/oa/internal/oa/model"
	"strata/app/oa/internal/oa/repo"
	"strata/pkg/authx"
	"strata/pkg/datascope"
	"strata/pkg/dbx"
	"strata/pkg/errcode"
	"strata/pkg/remote"
)

// 默认配置值。 | Default configuration values.
const (
	// DefaultGatewayBaseURL 是 OA 调用其他 internal service 的默认入口（统一走 gateway）。 | DefaultGatewayBaseURL is the default entry point for OA to call other internal services (unified gateway).
	DefaultGatewayBaseURL = "http://127.0.0.1:8080"
	// DefaultWorkflowDirectURL 是后台兜底轮询直连 workflow 的默认地址（绕开 gateway 会话校验）。 | DefaultWorkflowDirectURL is the default address for backend fallback polling direct to workflow (bypassing gateway session verification).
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

// Options 是 OA 服务装配参数。 | Options are OA service assembly parameters.
type Options struct {
	// GatewayBaseURL 下游服务入口，如 http://127.0.0.1:8080。 | GatewayBaseURL downstream service entry, e.g., http://127.0.0.1:8080.
	GatewayBaseURL string
	// WorkflowDirectURL 后台兜底轮询直连 workflow 的地址，绕开 gateway 会话校验（轮询令牌非登录会话）。 | WorkflowDirectURL is the backend fallback polling direct connection address for the workflow, bypassing the gateway session verification (the polling token is not a logged-in session).
	WorkflowDirectURL string
	// ProcCodeDoc 公文流程定义编码，默认 oa_doc。 | ProcCodeDoc Document Workflow Definition Code, default oa_doc.
	ProcCodeDoc string
	// ProcCodeLeave 请假流程定义编码，默认 oa_leave。 | ProcCodeLeave is the leave process definition code, default is oa_leave.
	ProcCodeLeave string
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
}

// Service 实现 OA 办公协同业务。 | Service implements OA office collaboration business.
type Service struct {
	repo   *repo.Repo
	scope  *datascope.Resolver
	wf     *workflowClient
	wfPoll *workflowClient
	bd     *basedataClient
	fl     *fileClient
	auth   *authx.Authenticator
	opts   Options
}

// New 装配 OA 服务。 | New assembly OA service.
func New(store *repo.Repo, conn dbx.Querier, opts Options) (*Service, error) {
	if store == nil {
		return nil, errcode.New(errcode.CodeInternal, "oa: missing repository implementation")
	}
	if opts.GatewayBaseURL == "" {
		opts.GatewayBaseURL = DefaultGatewayBaseURL
	}
	if opts.ProcCodeDoc == "" {
		opts.ProcCodeDoc = model.DefaultProcCodeDoc
	}
	if opts.ProcCodeLeave == "" {
		opts.ProcCodeLeave = model.DefaultProcCodeLeave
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

	if opts.WorkflowDirectURL == "" {
		opts.WorkflowDirectURL = DefaultWorkflowDirectURL
	}
	base := strings.TrimRight(opts.GatewayBaseURL, "/")
	pollBase := strings.TrimRight(opts.WorkflowDirectURL, "/")
	svc := &Service{
		repo:   store,
		scope:  datascope.NewResolver(datascope.NewSQLSource(conn)),
		wf:     &workflowClient{c: remote.New(base, remote.WithName("workflow"), remote.WithTimeout(opts.RequestTimeout))},
		bd:     &basedataClient{c: remote.New(base, remote.WithName("basedata"), remote.WithTimeout(opts.RequestTimeout))},
		fl:     &fileClient{c: remote.New(base, remote.WithName("file"), remote.WithTimeout(opts.RequestTimeout))},
		wfPoll: &workflowClient{c: remote.New(pollBase, remote.WithName("workflow-direct"), remote.WithTimeout(opts.RequestTimeout))},
		opts:   opts,
	}
	if opts.TokenSecret != "" {
		auth, err := authx.NewAuthenticator(opts.TokenSecret, opts.TokenIssuer)
		if err != nil {
			return nil, errcode.Newf(errcode.CodeInternal, "oa: failed to initialize token signer: %v", err.Error())
		}
		svc.auth = auth
	}
	return svc, nil
}

// 编译期断言：OA 服务可充当数据权限解析器（与 workflow 保持同一能力口径）。 | Compile-time assertion: OA services can act as data permission parsers (maintaining the same capability as workflow).
var _ authx.ScopeResolver = (*Service)(nil)

// Authenticator 返回令牌校验器，供 HTTP 层中间件使用。 | Authenticator returns a token validator for use by HTTP layer middleware.
func (s *Service) Authenticator() *authx.Authenticator { return s.auth }

// Resolve 解析当前登录人的数据权限范围。 | Resolve parses the data permission scope of the current login.
func (s *Service) Resolve(ctx context.Context, claims *authx.Claims) (authx.OrgFilter, error) {
	return s.scope.Resolve(ctx, claims)
}

// Options 返回服务装配参数（只读）。 | Options returns the service assembly parameters (read-only).
func (s *Service) Options() Options { return s.opts }

// resolveScope 是业务侧统一入口：先校验登录态，再解析数据权限。 | resolveScope is the unified entry on the business side: first verify login status, then parse data permissions.
func (s *Service) resolveScope(ctx context.Context, claims *authx.Claims) (authx.OrgFilter, error) {
	if claims == nil || claims.UserID <= 0 || claims.CompanyID <= 0 {
		return authx.OrgFilter{}, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	return s.scope.Resolve(ctx, claims)
}

// pollerToken 为后台轮询签发服务令牌：以 PollerUserID + 指定租户身份访问下游。 | pollerToken is the backend poll issued service token: accesses downstream with PollerUserID + specified tenant identity.
// 该令牌只用于读取流程实例状态，不修改任何数据。 | This token is only used to read workflow instance state, not to modify any data.
func (s *Service) pollerToken(tenantID int64) (string, error) {
	if s.auth == nil {
		return "", errcode.New(errcode.CodeInternal, "oa: JWT secret is not configured; cannot issue polling token")
	}
	claims := authx.Claims{
		UserID:    s.opts.PollerUserID,
		CompanyID: tenantID,
	}
	token, err := s.auth.Sign(claims)
	if err != nil {
		return "", errcode.Newf(errcode.CodeInternal, "oa: failed to issue polling token: %v", err.Error())
	}
	return token, nil
}

// 状态映射：workflow 实例终态与 OA 单据状态一致，非终态不落库。 | Status mapping: workflow instance final status is consistent with OA document status; non-final status is not stored.
const (
	wfStatusApproved = model.StatusApproved
	wfStatusRejected = model.StatusRejected
	wfStatusCanceled = model.StatusCanceled
)

// mapWorkflowStatus 把 workflow 实例状态映射为 OA 单据状态。 | mapWorkflowStatus maps the workflow instance status to the OA document status.
// workflow 的 APPROVED/REJECTED/CANCELED 与 OA 完全同名；其余（RUNNING 等）返回空串表示无需落库。 | APPROVED/REJECTED/CANCELED in workflow is exactly the same as OA; The rest (RUNNING, etc.) return empty strings indicating no need to place a stock.
func mapWorkflowStatus(status string) string {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case wfStatusApproved:
		return model.StatusApproved
	case wfStatusRejected:
		return model.StatusRejected
	case wfStatusCanceled, "WITHDRAWN":
		return model.StatusCanceled
	default:
		return ""
	}
}
