package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"strata/app/ai/internal/ai/model"
	"strata/app/ai/internal/ai/repo"
)

// CallSource 描述一次工具调用的来源与追踪信息。 | CallSource describes the source and tracing info of a tool call.
type CallSource struct {
	Source    string
	SourceRef string
	TraceID   string
}

// ExecOutcome 是一次工具执行的结果，含审计所需的摘要与给模型/MCP 的结构化结果。 | ExecOutcome is the result of a tool execution, including audit summaries and the structured result passed to the model/MCP.
type ExecOutcome struct {
	Status     string
	HTTPStatus int
	DurationMs int
	Structured map[string]any
	Text       string
	ErrorMsg   string
}

// IsError 判断工具执行是否失败。 | IsError reports whether the tool execution failed.
func (o *ExecOutcome) IsError() bool { return o == nil || o.Status != model.CallStatusSuccess }

// 敏感字段词表与网关 apilog.go 保持一致。 | The sensitive field vocabulary is consistent with gateway apilog.go.
var sensitiveKeyParts = []string{
	"password", "passwd", "pwd", "secret", "token", "authorization",
	"credential", "idcard", "bankaccount", "cvv", "captcha", "signature",
}

// isSensitiveKey 判断键名是否命中敏感词表（忽略大小写与分隔符）。 | isSensitiveKey reports whether the key hits the sensitive vocabulary (case and separators ignored).
func isSensitiveKey(key string) bool {
	normalized := strings.ToLower(key)
	normalized = strings.NewReplacer("_", "", "-", "").Replace(normalized)
	for _, part := range sensitiveKeyParts {
		if strings.Contains(normalized, part) {
			return true
		}
	}
	return false
}

// redactJSONValue 递归遮蔽敏感键对应的值。 | redactJSONValue recursively masks values of sensitive keys.
func redactJSONValue(value any) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			if isSensitiveKey(key) {
				out[key] = "***"
				continue
			}
			out[key] = redactJSONValue(item)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i := range v {
			out[i] = redactJSONValue(v[i])
		}
		return out
	default:
		return value
	}
}

// truncateUTF8 按字节上限截断字符串并保证不切断 UTF-8 字符。 | truncateUTF8 truncates a string to the byte limit without breaking UTF-8 characters.
func truncateUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

// truncateRunes 按字符上限截断字符串。 | truncateRunes truncates a string to the rune limit.
func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return s
	}
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes])
}

// limitOutcome 对工具结果做脱敏与截断，生成给模型/调用方的结构化对象与审计文本。 | limitOutcome redacts and truncates the tool result, producing the structured object and audit text for the model/caller.
func (s *Service) limitOutcome(value any) (structured map[string]any, text string) {
	redacted := redactJSONValue(value)
	raw, err := json.Marshal(redacted)
	if err != nil {
		raw = []byte("null")
	}
	if len(raw) > s.opts.ToolResultMaxBytes {
		preview := truncateUTF8(string(raw), s.opts.ToolResultMaxBytes) + "...[truncated]"
		structured = map[string]any{"truncated": true, "preview": preview}
		out, _ := json.Marshal(structured)
		return structured, string(out)
	}
	if obj, ok := redacted.(map[string]any); ok {
		structured = obj
	} else {
		structured = map[string]any{"data": redacted}
	}
	out, err := json.Marshal(structured)
	if err != nil {
		return map[string]any{}, "{}"
	}
	return structured, string(out)
}

// ExecuteTool 以 actor 身份执行工具（经网关调用目标 API 或读取本地数据），记录 ai_tool_call 审计并返回结果。 | ExecuteTool executes the tool as the actor (calling the target API via gateway or reading local data), records an ai_tool_call audit row and returns the result.
func (s *Service) ExecuteTool(ctx context.Context, tool *model.Tool, args map[string]any, actor *model.ActorClaims, cc CallSource) *ExecOutcome {
	start := time.Now()
	argsSummary := truncateRunes(stringifyArgs(redactJSONValue(args)), 2000)
	var outcome *ExecOutcome
	if tool == nil {
		outcome = &ExecOutcome{Status: model.CallStatusFailed, ErrorMsg: "tool not found"}
	} else if isLocalTool(tool) {
		outcome = s.executeLocalTool(ctx, tool, args, actor)
	} else {
		outcome = s.executeHTTPTool(ctx, tool, args, actor, cc.TraceID)
	}
	if outcome.DurationMs <= 0 {
		outcome.DurationMs = int(time.Since(start).Milliseconds())
	}
	status := outcome.Status
	if status == "" {
		status = model.CallStatusFailed
	}
	resultSummary := outcome.Text
	if outcome.IsError() {
		resultSummary = outcome.ErrorMsg
	}
	s.recordCall(ctx, tool, actor, cc, argsSummary, truncateRunes(resultSummary, 2000),
		status, outcome.HTTPStatus, outcome.DurationMs, truncateRunes(outcome.ErrorMsg, 500))
	return outcome
}

// isLocalTool 判断工具是否由 ai 服务本地实现（不经过网关）。 | isLocalTool reports whether the tool is implemented locally in the ai service (not via gateway).
func isLocalTool(tool *model.Tool) bool {
	return strings.EqualFold(strings.TrimSpace(tool.Method), "LOCAL")
}

// recordCall 写入一条 ai_tool_call 审计记录（失败仅记录日志，不影响主流程）。 | recordCall inserts an ai_tool_call audit row (failures are only logged and do not affect the main flow).
func (s *Service) recordCall(ctx context.Context, tool *model.Tool, actor *model.ActorClaims,
	cc CallSource, argsSummary, resultSummary, status string, httpStatus, durationMs int, errMsg string) {
	toolName := ""
	if tool != nil {
		toolName = tool.Name
	}
	if toolName == "" {
		toolName = "unknown"
	}
	call := &model.ToolCall{
		ToolName:      toolName,
		Source:        cc.Source,
		SourceRef:     cc.SourceRef,
		ArgsSummary:   argsSummary,
		ResultSummary: resultSummary,
		Status:        status,
		HTTPStatus:    httpStatus,
		DurationMs:    durationMs,
		ErrorMsg:      errMsg,
		TraceID:       cc.TraceID,
		CreateTime:    s.now(),
	}
	if call.Source == "" {
		call.Source = model.SourceMCP
	}
	if actor != nil {
		call.ActorUserID = actor.UserID
		call.ActorUsername = actor.Username
	}
	// 审计写入使用独立短超时，避免请求上下文取消导致漏记。 | Audit writes use an independent short timeout so request cancellation does not lose records.
	writeCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := s.repo.InsertToolCall(writeCtx, nil, call); err != nil {
		s.log.Warn("ai: 写入工具调用审计失败", "tool", toolName, "err", err)
	}
}

// executeLocalTool 执行本地工具。 | executeLocalTool executes a local tool.
func (s *Service) executeLocalTool(ctx context.Context, tool *model.Tool, args map[string]any, actor *model.ActorClaims) *ExecOutcome {
	switch tool.Name {
	case "strata_action_status":
		id := intArg(args, "id")
		action, err := s.repo.GetPendingActionByID(ctx, nil, id)
		if err != nil {
			if errors.Is(err, repo.ErrNotFound) {
				return &ExecOutcome{Status: model.CallStatusFailed, HTTPStatus: http.StatusNotFound, ErrorMsg: "action not found"}
			}
			return &ExecOutcome{Status: model.CallStatusFailed, HTTPStatus: http.StatusInternalServerError, ErrorMsg: "query action failed"}
		}
		if actor == nil || action.ActorUserID != actor.UserID {
			return &ExecOutcome{Status: model.CallStatusFailed, HTTPStatus: http.StatusForbidden, ErrorMsg: "forbidden: action belongs to another user"}
		}
		data := map[string]any{
			"id":             action.ID,
			"tool_name":      action.ToolName,
			"summary":        action.Summary,
			"status":         action.Status,
			"expires_at":     action.ExpiresAt.Format(time.RFC3339),
			"result_summary": action.ResultSummary,
			"error_msg":      action.ErrorMsg,
		}
		if action.ConfirmedAt != nil {
			data["confirmed_at"] = action.ConfirmedAt.Format(time.RFC3339)
		}
		if action.ExecutedAt != nil {
			data["executed_at"] = action.ExecutedAt.Format(time.RFC3339)
		}
		structured, text := s.limitOutcome(data)
		return &ExecOutcome{Status: model.CallStatusSuccess, HTTPStatus: http.StatusOK, Structured: structured, Text: text}
	default:
		return &ExecOutcome{Status: model.CallStatusFailed, HTTPStatus: http.StatusNotImplemented, ErrorMsg: "local tool not implemented"}
	}
}

// executeHTTPTool 签发 ai_actor 委派令牌并经由网关调用工具目标 API。 | executeHTTPTool signs an ai_actor delegated token and calls the tool's target API through the gateway.
func (s *Service) executeHTTPTool(ctx context.Context, tool *model.Tool, args map[string]any, actor *model.ActorClaims, traceID string) *ExecOutcome {
	if actor == nil {
		return &ExecOutcome{Status: model.CallStatusFailed, HTTPStatus: http.StatusUnauthorized, ErrorMsg: "missing actor claims"}
	}
	token, err := s.signActorToken(actor)
	if err != nil {
		return &ExecOutcome{Status: model.CallStatusFailed, HTTPStatus: http.StatusInternalServerError, ErrorMsg: "sign actor token failed"}
	}
	method := strings.ToUpper(strings.TrimSpace(tool.Method))
	path := tool.Path
	remaining := make(map[string]any, len(args))
	for key, value := range args {
		placeholder := "{" + key + "}"
		if strings.Contains(path, placeholder) {
			path = strings.ReplaceAll(path, placeholder, url.PathEscape(stringifyScalar(value)))
			continue
		}
		remaining[key] = value
	}

	var body []byte
	fullURL := strings.TrimRight(s.opts.GatewayBaseURL, "/") + path
	if method == http.MethodGet || method == http.MethodDelete {
		query := url.Values{}
		for key, value := range remaining {
			appendQueryValue(query, key, value)
		}
		if encoded := query.Encode(); encoded != "" {
			fullURL += "?" + encoded
		}
	} else {
		payload := remaining
		if payload == nil {
			payload = map[string]any{}
		}
		raw, marshalErr := json.Marshal(payload)
		if marshalErr != nil {
			return &ExecOutcome{Status: model.CallStatusFailed, HTTPStatus: http.StatusBadRequest, ErrorMsg: "serialize arguments failed"}
		}
		body = raw
	}

	callCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	headers := map[string]string{"Authorization": "Bearer " + token}
	if traceID != "" {
		headers["X-Trace-Id"] = traceID
	}
	status, raw, err := s.doJSON(callCtx, method, fullURL, headers, body, 4<<20)
	if err != nil {
		return &ExecOutcome{Status: model.CallStatusFailed, HTTPStatus: 0, ErrorMsg: "downstream unavailable: " + err.Error()}
	}
	var env envelope
	if parseErr := json.Unmarshal(raw, &env); parseErr != nil {
		msg := "downstream returned invalid response"
		if status < 200 || status >= 300 {
			msg = fmt.Sprintf("downstream HTTP %d", status)
		}
		return &ExecOutcome{Status: model.CallStatusFailed, HTTPStatus: status, ErrorMsg: msg}
	}
	if status < 200 || status >= 300 || env.Code != 0 {
		msg := strings.TrimSpace(env.Message)
		if msg == "" {
			msg = fmt.Sprintf("downstream HTTP %d", status)
		}
		return &ExecOutcome{Status: model.CallStatusFailed, HTTPStatus: status, ErrorMsg: truncateRunes(msg, 500)}
	}
	data, value, err := decodeEnvelopeData(env.Data)
	if err != nil {
		return &ExecOutcome{Status: model.CallStatusFailed, HTTPStatus: status, ErrorMsg: "invalid downstream data"}
	}
	_ = data
	structured, text := s.limitOutcome(value)
	return &ExecOutcome{Status: model.CallStatusSuccess, HTTPStatus: status, Structured: structured, Text: text}
}

// decodeEnvelopeData 解析 envelope.data 为通用值（保留 json.Number）。 | decodeEnvelopeData parses envelope.data into a generic value (keeping json.Number).
func decodeEnvelopeData(raw json.RawMessage) ([]byte, any, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, nil, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, nil, err
	}
	return trimmed, value, nil
}

// appendQueryValue 把参数追加到查询串，数组按逗号连接。 | appendQueryValue appends an argument to the query string; arrays are joined by commas.
func appendQueryValue(query url.Values, key string, value any) {
	switch v := value.(type) {
	case nil:
		return
	case []any:
		parts := make([]string, 0, len(v))
		for _, item := range v {
			parts = append(parts, stringifyScalar(item))
		}
		query.Set(key, strings.Join(parts, ","))
	case map[string]any:
		if raw, err := json.Marshal(v); err == nil {
			query.Set(key, string(raw))
		}
	default:
		query.Set(key, stringifyScalar(v))
	}
}

// stringifyScalar 把标量参数转为字符串。 | stringifyScalar converts a scalar argument to a string.
func stringifyScalar(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case json.Number:
		return v.String()
	case bool:
		return strconv.FormatBool(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(v), 'f', -1, 32)
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	default:
		raw, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprintf("%v", v)
		}
		return string(raw)
	}
}

// intArg 从入参中读取整数（兼容 json.Number/float64/字符串）。 | intArg reads an integer from arguments (compatible with json.Number/float64/string).
func intArg(args map[string]any, key string) int64 {
	value, ok := args[key]
	if !ok || value == nil {
		return 0
	}
	switch v := value.(type) {
	case json.Number:
		if i, err := v.Int64(); err == nil {
			return i
		}
		if f, err := v.Float64(); err == nil {
			return int64(f)
		}
	case float64:
		return int64(v)
	case int:
		return int64(v)
	case int64:
		return v
	case string:
		if i, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
			return i
		}
	}
	return 0
}

// stringArg 从入参中读取字符串。 | stringArg reads a string from arguments.
func stringArg(args map[string]any, key string) string {
	value, ok := args[key]
	if !ok || value == nil {
		return ""
	}
	if s, ok := value.(string); ok {
		return s
	}
	return stringifyScalar(value)
}
