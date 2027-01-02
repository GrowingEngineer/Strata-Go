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
	"strata/pkg/i18n"
)

// MCPProtocolVersion 是服务端默认支持的 MCP 协议版本。 | MCPProtocolVersion is the MCP protocol version supported by default by the server.
const MCPProtocolVersion = "2025-06-18"

// MCPServerName 是 MCP serverInfo.name。 | MCPServerName is the MCP serverInfo.name.
const MCPServerName = "strata-ai"

// MCPServerVersion 是 MCP serverInfo.version。 | MCPServerVersion is the MCP serverInfo.version.
const MCPServerVersion = "1.0.0"

// supportedMCPVersions 是兼容的协议版本集合。 | supportedMCPVersions is the set of compatible protocol versions.
var supportedMCPVersions = map[string]struct{}{
	"2025-06-18": {},
	"2025-03-26": {},
	"2024-11-05": {},
}

// JSON-RPC 2.0 错误码。 | JSON-RPC 2.0 error codes.
const (
	rpcParseError     = -32700
	rpcInvalidRequest = -32600
	rpcMethodNotFound = -32601
	rpcInvalidParams  = -32602
	rpcInternalError  = -32603
)

// rpcRequest 是 JSON-RPC 2.0 请求。 | rpcRequest is a JSON-RPC 2.0 request.
type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

// rpcError 是 JSON-RPC 2.0 错误对象。 | rpcError is a JSON-RPC 2.0 error object.
type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// rpcResponse 是 JSON-RPC 2.0 响应。 | rpcResponse is a JSON-RPC 2.0 response.
type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// HandleMCP 处理一次 MCP Streamable HTTP 请求：无状态、纯 JSON 响应，通知返回 202 无响应体。 | HandleMCP handles one MCP Streamable HTTP request: stateless, plain JSON responses, notifications return 202 with no body.
func (s *Service) HandleMCP(ctx context.Context, principal *PATPrincipal, rawBody []byte, traceID string) (int, []byte) {
	if principal == nil || principal.PAT == nil || principal.Claims == nil {
		return 401, []byte(`{"code":40101,"message":"MCP_REQUIRES_PAT"}`)
	}
	trimmed := bytes.TrimSpace(rawBody)
	if len(trimmed) == 0 {
		return 200, rpcErrorBody(nil, rpcParseError, "Parse error: empty request body")
	}
	var req rpcRequest
	if err := json.Unmarshal(trimmed, &req); err != nil {
		return 200, rpcErrorBody(nil, rpcParseError, "Parse error: "+err.Error())
	}
	idPresent := len(bytes.TrimSpace(req.ID)) > 0 && string(bytes.TrimSpace(req.ID)) != "null"
	if req.JSONRPC != "2.0" || strings.TrimSpace(req.Method) == "" {
		if !idPresent {
			return 202, nil
		}
		return 200, rpcErrorBody(req.ID, rpcInvalidRequest, "Invalid Request")
	}
	// 无 id 的消息是通知，按 JSON-RPC 规范不返回响应体。 | Messages without an id are notifications and get no response body per JSON-RPC.
	if !idPresent {
		return 202, nil
	}

	switch req.Method {
	case "initialize":
		result := s.mcpInitialize(req.Params)
		return 200, rpcResultBody(req.ID, result)
	case "ping":
		return 200, rpcResultBody(req.ID, map[string]any{})
	case "notifications/initialized":
		return 200, rpcResultBody(req.ID, map[string]any{})
	case "tools/list":
		result, err := s.mcpToolsList(ctx, principal)
		if err != nil {
			return 200, rpcErrorBody(req.ID, rpcInternalError, "Internal error: "+err.Error())
		}
		return 200, rpcResultBody(req.ID, result)
	case "tools/call":
		result, rpcErr := s.mcpToolsCall(ctx, principal, req.Params, traceID)
		if rpcErr != nil {
			return 200, rpcErrorBody(req.ID, rpcErr.Code, rpcErr.Message)
		}
		return 200, rpcResultBody(req.ID, result)
	default:
		return 200, rpcErrorBody(req.ID, rpcMethodNotFound, "Method not found: "+req.Method)
	}
}

// mcpInitialize 生成 initialize 应答；客户端版本不受支持时回落为服务端支持的版本。 | mcpInitialize builds the initialize response; falls back to the server-supported version when the client's is unsupported.
func (s *Service) mcpInitialize(params json.RawMessage) map[string]any {
	version := MCPProtocolVersion
	if len(bytes.TrimSpace(params)) > 0 {
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if err := json.Unmarshal(params, &p); err == nil {
			if _, ok := supportedMCPVersions[p.ProtocolVersion]; ok {
				version = p.ProtocolVersion
			}
		}
	}
	return map[string]any{
		"protocolVersion": version,
		"capabilities": map[string]any{
			"tools": map[string]any{"listChanged": false},
		},
		"serverInfo": map[string]any{
			"name":    MCPServerName,
			"version": MCPServerVersion,
		},
	}
}

// mcpToolsList 返回当前 PAT 可见的工具列表。 | mcpToolsList returns tools visible to the PAT.
func (s *Service) mcpToolsList(ctx context.Context, principal *PATPrincipal) (map[string]any, error) {
	tools, err := s.VisibleTools(ctx, principal)
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(tools))
	for i := range tools {
		tool := &tools[i]
		item := map[string]any{
			"name":        tool.Name,
			"description": tool.Description,
			"inputSchema": ToolInputSchemaJSON(tool),
			"annotations": map[string]any{
				"readOnlyHint":    tool.RiskLevel == model.RiskR0,
				"destructiveHint": false,
				"idempotentHint":  tool.Idempotent,
			},
		}
		if tool.Title != "" {
			item["title"] = tool.Title
		}
		items = append(items, item)
	}
	return map[string]any{"tools": items}, nil
}

// mcpToolsCall 处理 tools/call：校验工具权限、参数与配额后执行或创建待确认动作。 | mcpToolsCall handles tools/call: validates tool permission, arguments and quota, then executes or creates a pending action.
func (s *Service) mcpToolsCall(ctx context.Context, principal *PATPrincipal, params json.RawMessage,
	traceID string) (map[string]any, *rpcError) {
	var p struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if len(bytes.TrimSpace(params)) == 0 {
		return nil, &rpcError{Code: rpcInvalidParams, Message: "Invalid params: missing params"}
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &rpcError{Code: rpcInvalidParams, Message: "Invalid params: " + err.Error()}
	}
	name := strings.TrimSpace(p.Name)
	if name == "" {
		return nil, &rpcError{Code: rpcInvalidParams, Message: "Invalid params: tool name is required"}
	}

	cc := CallSource{Source: model.SourceMCP, TraceID: traceID}
	tool, err := s.repo.GetToolByName(ctx, nil, name)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return nil, &rpcError{Code: rpcInvalidParams, Message: "Invalid params: unknown tool " + name}
		}
		return nil, &rpcError{Code: rpcInternalError, Message: "Internal error: query tool failed"}
	}

	deny := func(reason string, argsSummary string) (map[string]any, *rpcError) {
		s.recordCall(ctx, tool, principal.Claims, cc, argsSummary, "", model.CallStatusDenied, 0, 0, truncateRunes(reason, 500))
		return mcpErrorResult(reason), nil
	}

	parsed, parseErr := ParseToolArgs(tool, p.Arguments)
	argsSummary := "{}"
	if parsed != nil {
		argsSummary = truncateRunes(stringifyArgs(redactJSONValue(parsed.Args)), 2000)
	} else if len(bytes.TrimSpace(p.Arguments)) > 0 {
		if raw, err := json.Marshal(redactJSONValue(decodeArgsAny(p.Arguments))); err == nil {
			argsSummary = truncateRunes(string(raw), 2000)
		}
	}

	if !tool.Enabled {
		return deny("tool is disabled: "+tool.Name, argsSummary)
	}
	if tool.RiskLevel == model.RiskR2 {
		return deny("R2 tools are disabled in V1: "+tool.Name, argsSummary)
	}
	if !ToolAllowed(tool, principal.Claims) {
		return deny("permission denied: current user lacks required role for "+tool.Name, argsSummary)
	}
	if !PATCanUseTool(principal.PAT, tool) {
		need := model.ScopeToolsRead
		if tool.RiskLevel == model.RiskR1 {
			need = model.ScopeToolsWrite
		}
		return deny("permission denied: token is missing scope "+need, argsSummary)
	}
	if parseErr != nil {
		reason := describeToolError(i18n.FromContext(ctx), parseErr)
		s.recordCall(ctx, tool, principal.Claims, cc, argsSummary, "", model.CallStatusDenied, 0, 0, truncateRunes(reason, 500))
		return nil, &rpcError{Code: rpcInvalidParams, Message: "Invalid params: " + reason}
	}

	if err := s.AllowToolCall(ctx, principal.Claims.UserID); err != nil {
		return deny(describeToolError(i18n.FromContext(ctx), err), argsSummary)
	}

	switch tool.RiskLevel {
	case model.RiskR0:
		outcome := s.ExecuteTool(ctx, tool, parsed.Args, principal.Claims, cc)
		if outcome.IsError() {
			return mcpErrorResult(outcome.ErrorMsg), nil
		}
		return map[string]any{
			"isError":           false,
			"content":           []map[string]any{{"type": "text", "text": outcome.Text}},
			"structuredContent": outcome.Structured,
		}, nil
	case model.RiskR1:
		outcome, err := s.CreatePendingAction(ctx, principal, tool, parsed.Args, cc)
		if err != nil {
			return mcpErrorResult(describeToolError(i18n.FromContext(ctx), err)), nil
		}
		structured := map[string]any{
			"status":      outcome.Status,
			"action_id":   outcome.ActionID,
			"summary":     outcome.Summary,
			"expires_at":  outcome.ExpiresAt,
			"confirm_url": outcome.ConfirmURL,
		}
		text, err := json.Marshal(structured)
		if err != nil {
			return mcpErrorResult("serialize pending action failed"), nil
		}
		return map[string]any{
			"isError":           false,
			"content":           []map[string]any{{"type": "text", "text": string(text)}},
			"structuredContent": structured,
		}, nil
	default:
		return deny("unsupported risk level: "+tool.RiskLevel, argsSummary)
	}
}

// mcpErrorResult 构造业务失败的工具结果（JSON-RPC 层仍为 result，isError=true）。 | mcpErrorResult builds a business-failure tool result (still a JSON-RPC result with isError=true).
func mcpErrorResult(message string) map[string]any {
	if strings.TrimSpace(message) == "" {
		message = "tool execution failed"
	}
	return map[string]any{
		"isError": true,
		"content": []map[string]any{{"type": "text", "text": message}},
	}
}

// rpcResultBody 序列化 JSON-RPC 成功响应。 | rpcResultBody serializes a JSON-RPC success response.
func rpcResultBody(id json.RawMessage, result any) []byte {
	if len(bytes.TrimSpace(id)) == 0 {
		id = json.RawMessage("null")
	}
	body, err := json.Marshal(rpcResponse{JSONRPC: "2.0", ID: id, Result: result})
	if err != nil {
		return rpcErrorBody(id, rpcInternalError, fmt.Sprintf("Internal error: %v", err))
	}
	return body
}

// rpcErrorBody 序列化 JSON-RPC 错误响应。 | rpcErrorBody serializes a JSON-RPC error response.
func rpcErrorBody(id json.RawMessage, code int, message string) []byte {
	if len(bytes.TrimSpace(id)) == 0 {
		id = json.RawMessage("null")
	}
	body, err := json.Marshal(rpcResponse{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: code, Message: message}})
	if err != nil {
		return []byte(`{"jsonrpc":"2.0","id":null,"error":{"code":-32603,"message":"Internal error"}}`)
	}
	return body
}
