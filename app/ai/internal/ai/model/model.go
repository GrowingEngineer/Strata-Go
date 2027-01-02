// Package model 定义 AI 服务的领域模型，字段与 strata_ai 库表一一对应。 | Package model defines the domain model of the AI service; fields correspond one-to-one with strata_ai tables.
package model

import (
	"encoding/json"
	"time"
)

// 工具风险级别（ai_tool.risk_level）。 | Tool risk level (ai_tool.risk_level).
const (
	RiskR0 = "R0" // 只读，立即执行 | Read-only, execute immediately
	RiskR1 = "R1" // 写操作，需 Web 端本人确认 | Write, requires same-user confirmation in web UI
	RiskR2 = "R2" // 敏感写，V1 一律拒绝 | Sensitive write, always rejected in V1
)

// 工具调用状态（ai_tool_call.status）。 | Tool call status (ai_tool_call.status).
const (
	CallStatusSuccess        = "SUCCESS"
	CallStatusFailed         = "FAILED"
	CallStatusPendingConfirm = "PENDING_CONFIRM"
	CallStatusDenied         = "DENIED"
	CallStatusRejected       = "REJECTED"
)

// 待确认动作状态（ai_pending_action.status）。 | Pending action status (ai_pending_action.status).
const (
	ActionStatusPending   = "PENDING"
	ActionStatusConfirmed = "CONFIRMED"
	ActionStatusExecuted  = "EXECUTED"
	ActionStatusFailed    = "FAILED"
	ActionStatusRejected  = "REJECTED"
	ActionStatusExpired   = "EXPIRED"
)

// 动作与调用的来源。 | Source of an action or call.
const (
	SourceMCP      = "MCP"
	SourceWorkflow = "WORKFLOW"
)

// PAT 状态（ai_pat.status）。 | PAT status (ai_pat.status).
const (
	PATStatusActive  = "ACTIVE"
	PATStatusRevoked = "REVOKED"
)

// PAT scope 取值。 | PAT scope values.
const (
	ScopeMCPTools   = "mcp:tools"
	ScopeToolsRead  = "tools:read"
	ScopeToolsWrite = "tools:write"
)

// Tool 是工具注册表记录（ai_tool）。 | Tool is a tool registry record (ai_tool).
type Tool struct {
	ID            int64           `json:"id"`
	Name          string          `json:"name"`
	Title         string          `json:"title"`
	Description   string          `json:"description"`
	Method        string          `json:"method"`
	Path          string          `json:"path"`
	InputSchema   json.RawMessage `json:"input_schema"`
	RiskLevel     string          `json:"risk_level"`
	RequiredRoles []string        `json:"required_roles,omitempty"`
	Scopes        []string        `json:"scopes,omitempty"`
	Idempotent    bool            `json:"idempotent"`
	Enabled       bool            `json:"enabled"`
	SortNo        int             `json:"sort_no"`
	CreateTime    time.Time       `json:"create_time"`
	UpdateTime    time.Time       `json:"update_time"`
}

// ToolCall 是工具调用记录（ai_tool_call）。 | ToolCall is a tool call record (ai_tool_call).
type ToolCall struct {
	ID            int64     `json:"id"`
	ToolName      string    `json:"tool_name"`
	ActorUserID   int64     `json:"actor_user_id"`
	ActorUsername string    `json:"actor_username,omitempty"`
	Source        string    `json:"source"`
	SourceRef     string    `json:"source_ref,omitempty"`
	ArgsSummary   string    `json:"args_summary,omitempty"`
	ResultSummary string    `json:"result_summary,omitempty"`
	Status        string    `json:"status"`
	HTTPStatus    int       `json:"http_status"`
	DurationMs    int       `json:"duration_ms"`
	ErrorMsg      string    `json:"error_msg,omitempty"`
	TraceID       string    `json:"trace_id,omitempty"`
	CreateTime    time.Time `json:"create_time"`
}

// PendingAction 是待确认动作（ai_pending_action）。 | PendingAction is a pending action (ai_pending_action).
type PendingAction struct {
	ID             int64           `json:"id"`
	ActorUserID    int64           `json:"actor_user_id"`
	ActorUsername  string          `json:"actor_username,omitempty"`
	ToolName       string          `json:"tool_name"`
	Args           json.RawMessage `json:"args"`
	Summary        string          `json:"summary"`
	Status         string          `json:"status"`
	Source         string          `json:"source"`
	SourceRef      string          `json:"source_ref,omitempty"`
	IdempotencyKey string          `json:"idempotency_key,omitempty"`
	ResultSummary  string          `json:"result_summary,omitempty"`
	ErrorMsg       string          `json:"error_msg,omitempty"`
	ExpiresAt      time.Time       `json:"expires_at"`
	ConfirmedAt    *time.Time      `json:"confirmed_at,omitempty"`
	ExecutedAt     *time.Time      `json:"executed_at,omitempty"`
	CreateTime     time.Time       `json:"create_time"`
	UpdateTime     time.Time       `json:"update_time"`
}

// PAT 是个人访问令牌记录（ai_pat）；TokenHash 只在仓储层使用，不对外输出。 | PAT is a personal access token record (ai_pat); TokenHash is used only in repository and never exposed.
type PAT struct {
	ID          int64      `json:"id"`
	UserID      int64      `json:"user_id"`
	CompanyID   int64      `json:"company_id"`
	Name        string     `json:"name"`
	TokenPrefix string     `json:"token_prefix"`
	TokenHash   string     `json:"-"`
	Scopes      []string   `json:"scopes"`
	Status      string     `json:"status"`
	ExpiresAt   time.Time  `json:"expires_at"`
	LastUsedAt  *time.Time `json:"last_used_at,omitempty"`
	LastUsedIP  string     `json:"last_used_ip,omitempty"`
	RevokedAt   *time.Time `json:"revoked_at,omitempty"`
	CreateTime  time.Time  `json:"create_time"`
}

// PATView 是 PAT 的对外视图，不含哈希。 | PATView is the external view of a PAT, without the hash.
type PATView struct {
	ID          int64      `json:"id"`
	Name        string     `json:"name"`
	TokenPrefix string     `json:"token_prefix"`
	Scopes      []string   `json:"scopes"`
	Status      string     `json:"status"`
	ExpiresAt   time.Time  `json:"expires_at"`
	LastUsedAt  *time.Time `json:"last_used_at,omitempty"`
	LastUsedIP  string     `json:"last_used_ip,omitempty"`
	RevokedAt   *time.Time `json:"revoked_at,omitempty"`
	CreateTime  time.Time  `json:"create_time"`
}

// View 把 PAT 记录转换为对外视图。 | View converts a PAT record into its external view.
func (p *PAT) View() PATView {
	if p == nil {
		return PATView{}
	}
	return PATView{
		ID:          p.ID,
		Name:        p.Name,
		TokenPrefix: p.TokenPrefix,
		Scopes:      p.Scopes,
		Status:      p.Status,
		ExpiresAt:   p.ExpiresAt,
		LastUsedAt:  p.LastUsedAt,
		LastUsedIP:  p.LastUsedIP,
		RevokedAt:   p.RevokedAt,
		CreateTime:  p.CreateTime,
	}
}

// HasScope 判断 PAT 是否包含指定 scope。 | HasScope reports whether the PAT contains the given scope.
func (p *PAT) HasScope(scope string) bool {
	for _, s := range p.Scopes {
		if s == scope {
			return true
		}
	}
	return false
}

// ActorClaims 是 IAM 内部接口返回的用户当前 claims，用于过滤工具与签发委派令牌。 | ActorClaims are the user's current claims returned by the IAM internal endpoint, used to filter tools and mint delegated tokens.
type ActorClaims struct {
	UserID       int64    `json:"user_id"`
	TenantID     int64    `json:"tenant_id"`
	Username     string   `json:"username"`
	RealName     string   `json:"real_name,omitempty"`
	OrgID        int64    `json:"org_id"`
	OrgPath      string   `json:"org_path,omitempty"`
	Roles        []string `json:"roles"`
	Scope        string   `json:"scope"`
	OrgIDs       []int64  `json:"org_ids,omitempty"`
	TokenVersion int      `json:"token_version"`
	Status       int8     `json:"status"`
}

// Enabled 判断用户是否处于启用状态。 | Enabled reports whether the user account is active.
func (c *ActorClaims) Enabled() bool { return c != nil && c.Status == 1 }

// HasRole 判断用户是否具备任一指定角色。 | HasRole reports whether the user has any of the given roles.
func (c *ActorClaims) HasRole(roles ...string) bool {
	if c == nil {
		return false
	}
	for _, role := range c.Roles {
		for _, want := range roles {
			if role == want {
				return true
			}
		}
	}
	return false
}
