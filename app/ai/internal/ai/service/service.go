// Package service 承载 AI 服务的业务逻辑：PAT 认证、工具注册与执行、待确认动作状态机、 | Package service carries the business logic of the AI service: PAT authentication, tool registry and execution, pending action state machine,
// MCP 协议处理、工作流 AI 任务消费（vLLM 调用与结果回调）以及配额控制。 | MCP protocol handling, workflow AI task consumption (vLLM calls and result callbacks), and quota control.
package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"strata/app/ai/internal/ai/model"
	"strata/app/ai/internal/ai/repo"
	"strata/pkg/authx"
	"strata/pkg/errcode"
	"strata/pkg/i18n"
)

// TokenTypeAIActor 是委派调用令牌类型，网关据此跳过 Redis 会话校验。 | TokenTypeAIActor is the delegated call token type; the gateway skips Redis session verification for it.
const TokenTypeAIActor = "ai_actor"

// ActorTokenTTL 是委派调用令牌的有效期。 | ActorTokenTTL is the validity period of delegated call tokens.
const ActorTokenTTL = 60 * time.Second

// VLLMOptions 是 vLLM 客户端配置（全部来自环境变量）。 | VLLMOptions is the vLLM client configuration (all from environment variables).
type VLLMOptions struct {
	BaseURL       string
	Model         string
	APIKey        string
	Timeout       time.Duration
	MaxTokens     int
	AllowedModels []string
}

// Options 是 AI 服务的装配参数，敏感配置一律来自环境变量。 | Options are the assembly parameters of the AI service; sensitive configurations all come from environment variables.
type Options struct {
	TokenIssuer     string
	TokenSecret     string
	GatewayBaseURL  string
	IAMBaseURL      string
	WorkflowBaseURL string
	InternalToken   string
	WebBaseURL      string
	// ToolResultMaxBytes 是单次工具结果返回给模型/审计的最大字节数。 | ToolResultMaxBytes is the maximum bytes of a single tool result passed to the model/audit.
	ToolResultMaxBytes int
	// PendingActionTTL 是待确认动作的默认有效期。 | PendingActionTTL is the default expiry of pending actions.
	PendingActionTTL time.Duration
	// MaxToolCallsPerMinute 是每用户每分钟工具调用配额。 | MaxToolCallsPerMinute is the per-user per-minute tool call quota.
	MaxToolCallsPerMinute int
	// MaxTokensPerDay 是每用户每日 LLM token 配额。 | MaxTokensPerDay is the per-user daily LLM token quota.
	MaxTokensPerDay int
	// ConfirmTimeout 是确认执行 R1 工具的超时时间。 | ConfirmTimeout is the timeout for executing an R1 tool on confirmation.
	ConfirmTimeout time.Duration
	// SweepInterval 是后台过期扫描周期，默认 30 秒。 | SweepInterval is the background expiry sweep interval, default 30 seconds.
	SweepInterval time.Duration
	VLLM          VLLMOptions
}

// Service 是 AI 服务的业务入口。 | Service is the business entry of the AI service.
type Service struct {
	repo       *repo.Repo
	auth       *authx.Authenticator
	redis      *redis.Client
	opts       Options
	httpClient *http.Client
	now        func() time.Time
	log        *slog.Logger
}

// New 装配 AI 服务。仓储必须注入，Redis 可为 nil（不启用配额），认证器使用共享 JWT 密钥签发 ai_actor 令牌。 | New assembles the AI service. The repository is required, Redis may be nil (quota disabled), and the authenticator uses the shared JWT secret to sign ai_actor tokens.
func New(opts Options, store *repo.Repo, rdb *redis.Client) (*Service, error) {
	if store == nil {
		return nil, errors.New("ai: 仓储不能为空")
	}
	if strings.TrimSpace(opts.TokenSecret) == "" {
		return nil, errors.New("ai: JWT 密钥不能为空")
	}
	opts = withDefaults(opts)
	// 认证器默认 TTL 设为 60 秒，仅用于签发 ai_actor 委派令牌；验签不依赖 TTL。 | Authenticator TTL defaults to 60s for signing ai_actor delegated tokens only; verification does not depend on TTL.
	auth, err := authx.NewAuthenticator(opts.TokenSecret, opts.TokenIssuer, authx.WithTokenTTL(ActorTokenTTL))
	if err != nil {
		return nil, err
	}
	return &Service{
		repo:       store,
		auth:       auth,
		redis:      rdb,
		opts:       opts,
		httpClient: &http.Client{},
		now:        time.Now,
		log:        slog.Default(),
	}, nil
}

// withDefaults 补齐 Options 默认值。 | withDefaults fills in default values for Options.
func withDefaults(opts Options) Options {
	if strings.TrimSpace(opts.GatewayBaseURL) == "" {
		opts.GatewayBaseURL = "http://gateway:8080"
	}
	if strings.TrimSpace(opts.IAMBaseURL) == "" {
		opts.IAMBaseURL = "http://iam:8081"
	}
	if strings.TrimSpace(opts.WorkflowBaseURL) == "" {
		opts.WorkflowBaseURL = "http://workflow:8082"
	}
	if strings.TrimSpace(opts.WebBaseURL) == "" {
		opts.WebBaseURL = "http://localhost:5173"
	}
	if opts.ToolResultMaxBytes <= 0 {
		opts.ToolResultMaxBytes = 32768
	}
	if opts.PendingActionTTL <= 0 {
		opts.PendingActionTTL = 15 * time.Minute
	}
	if opts.MaxToolCallsPerMinute <= 0 {
		opts.MaxToolCallsPerMinute = 30
	}
	if opts.MaxTokensPerDay <= 0 {
		opts.MaxTokensPerDay = 200000
	}
	if opts.ConfirmTimeout <= 0 {
		opts.ConfirmTimeout = 30 * time.Second
	}
	if opts.SweepInterval <= 0 {
		opts.SweepInterval = 30 * time.Second
	}
	if opts.VLLM.Timeout <= 0 {
		opts.VLLM.Timeout = 30 * time.Second
	}
	if opts.VLLM.MaxTokens <= 0 {
		opts.VLLM.MaxTokens = 1024
	}
	return opts
}

// Authenticator 返回令牌校验器，供 HTTP 层中间件使用。 | Authenticator returns the token verifier for the HTTP middleware.
func (s *Service) Authenticator() *authx.Authenticator { return s.auth }

// Repo 返回仓储，供健康检查等装配代码使用。 | Repo returns the repository for assembly code such as health checks.
func (s *Service) Repo() *repo.Repo { return s.repo }

// envelope 是平台统一响应结构。 | envelope is the strata unified response structure.
type envelope struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

// doJSON 执行一次 JSON HTTP 调用并返回状态码与响应体（最多读取 limit 字节）。 | doJSON performs a JSON HTTP call and returns the status code and body (reads at most limit bytes).
func (s *Service) doJSON(ctx context.Context, method, url string, headers map[string]string, body []byte, limit int64) (int, []byte, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, reader)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Accept-Language", i18n.HeaderValue(i18n.FromContext(ctx)))
	for k, v := range headers {
		if v != "" {
			req.Header.Set(k, v)
		}
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if limit <= 0 {
		limit = 4 << 20
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, raw, nil
}

// postInternal 调用内部接口（X-Internal-Token），返回平台 envelope。 | postInternal calls an internal endpoint (X-Internal-Token) and returns the strata envelope.
func (s *Service) postInternal(ctx context.Context, baseURL, path string, payload any, out any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("ai: 序列化请求失败: %w", err)
	}
	headers := map[string]string{"X-Internal-Token": s.opts.InternalToken}
	status, raw, err := s.doJSON(ctx, http.MethodPost, strings.TrimRight(baseURL, "/")+path, headers, body, 4<<20)
	if err != nil {
		return errcode.New(errcode.CodeUnavailable, "downstream service is unavailable").WithCause(err)
	}
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return errcode.Newf(errcode.CodeInternal, "failed to parse downstream response (HTTP %d)", status)
	}
	if status < 200 || status >= 300 || env.Code != 0 {
		msg := env.Message
		if msg == "" {
			msg = fmt.Sprintf("downstream returned HTTP %d", status)
		}
		if env.Code != 0 {
			// 下游返回平台错误码时直接沿用，保留 404/412 等语义。 | Reuse the strata error code returned by downstream to preserve 404/412 semantics.
			return errcode.New(errcode.Code(env.Code), msg)
		}
		code := errcode.CodeInternal
		switch status {
		case http.StatusBadRequest:
			code = errcode.CodeInvalidArgument
		case http.StatusUnauthorized, http.StatusForbidden:
			code = errcode.CodeUnauthenticated
		case http.StatusNotFound:
			code = errcode.CodeNotFound
		case http.StatusConflict:
			code = errcode.CodeConflict
		case http.StatusGone:
			code = errcode.CodeGone
		case http.StatusPreconditionFailed:
			code = errcode.CodeFailedPrecondition
		case http.StatusTooManyRequests:
			code = errcode.CodeResourceExhausted
		case http.StatusServiceUnavailable:
			code = errcode.CodeUnavailable
		}
		return errcode.New(code, msg)
	}
	if out != nil && len(env.Data) > 0 && string(env.Data) != "null" {
		if err := json.Unmarshal(env.Data, out); err != nil {
			return errcode.Newf(errcode.CodeInternal, "failed to parse downstream data: %v", err)
		}
	}
	return nil
}

// signActorToken 用共享 JWT 密钥签发 60 秒 ai_actor 委派令牌。 | signActorToken signs a 60-second ai_actor delegated token with the shared JWT secret.
func (s *Service) signActorToken(claims *model.ActorClaims) (string, error) {
	if claims == nil {
		return "", errcode.New(errcode.CodeUnauthenticated, "missing user claims")
	}
	return s.auth.Sign(authx.Claims{
		UserID:       claims.UserID,
		Username:     claims.Username,
		CompanyID:    claims.TenantID,
		OrgID:        claims.OrgID,
		OrgPath:      claims.OrgPath,
		Roles:        claims.Roles,
		Scope:        authx.DataScope(claims.Scope),
		TokenType:    TokenTypeAIActor,
		TokenVersion: claims.TokenVersion,
	})
}

// isAdmin 判断用户是否为管理员（super_admin / admin）。 | isAdmin reports whether the user is an administrator (super_admin / admin).
func isAdmin(claims *authx.Claims) bool {
	return claims != nil && (claims.HasRole("super_admin") || claims.HasRole("admin"))
}

// isAdminRoles 判断角色集合是否包含管理员角色。 | isAdminRoles reports whether the role set contains an administrator role.
func isAdminRoles(roles []string) bool {
	for _, role := range roles {
		if role == "super_admin" || role == "admin" {
			return true
		}
	}
	return false
}

// containsString 判断字符串是否在集合中。 | containsString reports whether a string is in the collection.
func containsString(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}

// StartSweeper 启动后台扫描：定期把已过期的 PENDING 待确认动作置为 EXPIRED。 | StartSweeper starts the background sweep: periodically mark overdue PENDING actions EXPIRED.
func (s *Service) StartSweeper(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(s.opts.SweepInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if affected, err := s.ExpireOverdueActions(ctx); err != nil {
					s.log.Warn("ai: 扫描过期待确认动作失败", "err", err)
				} else if affected > 0 {
					s.log.Info("ai: 已过期待确认动作", "count", affected)
				}
			}
		}
	}()
}
