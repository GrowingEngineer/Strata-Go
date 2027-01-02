package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"strata/app/ai/internal/ai/model"
	"strata/app/ai/internal/ai/repo"
	"strata/app/ai/internal/ai/schema"
	"strata/pkg/authx"
	"strata/pkg/errcode"
	"strata/pkg/i18n"
)

// ToolAllowed 判断用户当前角色是否允许使用该工具（required_roles 为空表示所有登录用户可用，管理员始终可用）。 | ToolAllowed reports whether the user's current roles permit the tool (empty required_roles means any logged-in user; administrators always allowed).
func ToolAllowed(tool *model.Tool, claims *model.ActorClaims) bool {
	if tool == nil {
		return false
	}
	if claims == nil {
		return false
	}
	if isAdminRoles(claims.Roles) {
		return true
	}
	if len(tool.RequiredRoles) == 0 {
		return true
	}
	return claims.HasRole(tool.RequiredRoles...)
}

// PATCanUseTool 判断 PAT 的 scope 是否覆盖工具所需 scope（R0 需要 tools:read，R1 需要 tools:write，R2 一律拒绝）。 | PATCanUseTool reports whether the PAT scopes cover the tool's required scopes (R0 needs tools:read, R1 needs tools:write, R2 always rejected).
func PATCanUseTool(pat *model.PAT, tool *model.Tool) bool {
	if pat == nil || tool == nil {
		return false
	}
	if !pat.HasScope(model.ScopeMCPTools) {
		return false
	}
	switch tool.RiskLevel {
	case model.RiskR0:
		return pat.HasScope(model.ScopeToolsRead)
	case model.RiskR1:
		return pat.HasScope(model.ScopeToolsWrite)
	default:
		return false
	}
}

// VisibleTools 返回在 MCP tools/list 中对当前 PAT 可见的工具：已启用、非 R2、角色允许且 scope 覆盖。 | VisibleTools returns tools visible in MCP tools/list for the PAT: enabled, non-R2, role-permitted and scope-covered.
func (s *Service) VisibleTools(ctx context.Context, principal *PATPrincipal) ([]model.Tool, error) {
	if principal == nil || principal.PAT == nil || principal.Claims == nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing caller information")
	}
	all, err := s.repo.ListTools(ctx, nil)
	if err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "failed to query tool list: %v", err)
	}
	visible := make([]model.Tool, 0, len(all))
	for i := range all {
		tool := &all[i]
		if !tool.Enabled || tool.RiskLevel == model.RiskR2 {
			continue
		}
		if !ToolAllowed(tool, principal.Claims) {
			continue
		}
		if !PATCanUseTool(principal.PAT, tool) {
			continue
		}
		visible = append(visible, *tool)
	}
	return visible, nil
}

// ListAllTools 供管理员查看全部工具（含停用）。 | ListAllTools lets administrators view all tools (including disabled ones).
func (s *Service) ListAllTools(ctx context.Context, claims *authx.Claims) ([]model.Tool, error) {
	if !isAdmin(claims) {
		return nil, errcode.New(errcode.CodePermissionDenied, "only administrators can manage tools")
	}
	all, err := s.repo.ListTools(ctx, nil)
	if err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "failed to query tool list: %v", err)
	}
	return all, nil
}

// UpdateToolInput 是管理员更新工具的入参：enabled 与 required_roles 均可选。 | UpdateToolInput is the administrator's tool update input: both enabled and required_roles are optional.
type UpdateToolInput struct {
	Enabled       *bool     `json:"enabled"`
	RequiredRoles *[]string `json:"required_roles"`
}

// UpdateTool 更新工具的启停状态与角色白名单；R2 工具不允许启用。 | UpdateTool updates the tool's enabled flag and role allowlist; R2 tools cannot be enabled.
func (s *Service) UpdateTool(ctx context.Context, claims *authx.Claims, name string, in UpdateToolInput) (*model.Tool, error) {
	if !isAdmin(claims) {
		return nil, errcode.New(errcode.CodePermissionDenied, "only administrators can manage tools")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errcode.New(errcode.CodeInvalidArgument, "tool name cannot be empty")
	}
	if in.Enabled == nil && in.RequiredRoles == nil {
		return nil, errcode.New(errcode.CodeInvalidArgument, "at least one of enabled or required_roles must be provided")
	}
	tool, err := s.repo.GetToolByName(ctx, nil, name)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return nil, errcode.New(errcode.CodeNotFound, "tool does not exist")
		}
		return nil, errcode.Newf(errcode.CodeInternal, "failed to query tool: %v", err)
	}
	if in.Enabled != nil && *in.Enabled && tool.RiskLevel == model.RiskR2 {
		return nil, errcode.New(errcode.CodeFailedPrecondition, "R2 tools cannot be enabled in V1")
	}
	var roles *[]string
	if in.RequiredRoles != nil {
		clean := make([]string, 0, len(*in.RequiredRoles))
		seen := make(map[string]struct{}, len(*in.RequiredRoles))
		for _, role := range *in.RequiredRoles {
			role = strings.TrimSpace(role)
			if role == "" {
				return nil, errcode.New(errcode.CodeInvalidArgument, "required_roles cannot contain empty strings")
			}
			if len([]rune(role)) > 64 {
				return nil, errcode.New(errcode.CodeInvalidArgument, "role code must not exceed 64 characters")
			}
			if _, dup := seen[role]; dup {
				continue
			}
			seen[role] = struct{}{}
			clean = append(clean, role)
		}
		roles = &clean
	}
	updated, err := s.repo.UpdateTool(ctx, nil, name, in.Enabled, roles)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return nil, errcode.New(errcode.CodeNotFound, "tool does not exist")
		}
		return nil, errcode.Newf(errcode.CodeInternal, "failed to update tool: %v", err)
	}
	return updated, nil
}

// ParsedToolArgs 是校验后的工具入参。 | ParsedToolArgs is the validated tool arguments.
type ParsedToolArgs struct {
	Schema *schema.Schema
	Args   map[string]any
	Values json.RawMessage
}

// ParseToolArgs 解析工具 input_schema 并校验入参（必须为 JSON 对象且未知属性被拒绝）。 | ParseToolArgs parses the tool input_schema and validates arguments (must be a JSON object with unknown properties rejected).
func ParseToolArgs(tool *model.Tool, raw json.RawMessage) (*ParsedToolArgs, error) {
	if tool == nil {
		return nil, errcode.New(errcode.CodeInvalidArgument, "tool does not exist")
	}
	compiled, err := schema.ParseObject(tool.InputSchema)
	if err != nil {
		return nil, errcode.Newf(errcode.CodeInternal, "invalid input_schema for tool %s: %v", tool.Name, err)
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		trimmed = []byte("{}")
	}
	if string(trimmed) == "null" {
		trimmed = []byte("{}")
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, errcode.Newf(errcode.CodeInvalidArgument, "parameter is not valid JSON: %v", err)
	}
	obj, ok := value.(map[string]any)
	if !ok {
		return nil, errcode.New(errcode.CodeInvalidArgument, "parameter must be a JSON object")
	}
	if err := compiled.Validate(value); err != nil {
		return nil, errcode.Newf(errcode.CodeInvalidArgument, "parameter validation failed: %v", err)
	}
	return &ParsedToolArgs{Schema: compiled, Args: obj, Values: raw}, nil
}

// ToolInputSchemaJSON 返回工具入参 schema 的 JSON 文本，供 MCP tools/list 输出。 | ToolInputSchemaJSON returns the JSON text of the tool input schema for MCP tools/list.
func ToolInputSchemaJSON(tool *model.Tool) json.RawMessage {
	if tool == nil || len(tool.InputSchema) == 0 {
		return json.RawMessage(`{"type":"object","properties":{}}`)
	}
	return compactJSON(tool.InputSchema)
}

// compactJSON 把 JSON 文本压缩为单行；不合法时返回空对象。 | compactJSON compacts JSON text into one line; returns an empty object when invalid.
func compactJSON(raw []byte) json.RawMessage {
	if len(bytes.TrimSpace(raw)) == 0 {
		return json.RawMessage(`{}`)
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err != nil {
		return json.RawMessage(`{}`)
	}
	return buf.Bytes()
}

// stringifyArgs 把入参压缩序列化为字符串，用于审计摘要。 | stringifyArgs serializes arguments into a compact string for audit summaries.
func stringifyArgs(args any) string {
	if args == nil {
		return "{}"
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return "{}"
	}
	return string(raw)
}

// describeToolError 把错误格式化为简短消息，并按调用方语言返回。 | describeToolError formats an error into a short message in the caller's locale.
func describeToolError(locale i18n.Locale, err error) string {
	if err == nil {
		return ""
	}
	if e := errcode.From(err); e != nil {
		return e.MessageFor(locale)
	}
	return i18n.T(locale, fmt.Sprintf("%v", err))
}
