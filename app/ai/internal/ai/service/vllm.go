package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// chatToolFunction 是 OpenAI 兼容的 function 调用描述。 | chatToolFunction is the OpenAI-compatible function call descriptor.
type chatToolFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// chatToolCall 是模型返回的工具调用。 | chatToolCall is a tool call returned by the model.
type chatToolCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function chatToolFunction `json:"function"`
}

// chatMessage 是发送给 / 接收到自 vLLM 的对话消息。 | chatMessage is a conversation message sent to / received from vLLM.
type chatMessage struct {
	Role       string         `json:"role"`
	Content    any            `json:"content"`
	ToolCalls  []chatToolCall `json:"tool_calls,omitempty"`
	ToolCallID string         `json:"tool_call_id,omitempty"`
}

// chatUsage 是 LLM token 用量。 | chatUsage is the LLM token usage.
type chatUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
}

// chatCompletionRequest 是 /v1/chat/completions 请求体。 | chatCompletionRequest is the request body of /v1/chat/completions.
type chatCompletionRequest struct {
	Model          string           `json:"model"`
	Messages       []chatMessage    `json:"messages"`
	Temperature    float64          `json:"temperature"`
	MaxTokens      int              `json:"max_tokens"`
	ResponseFormat map[string]any   `json:"response_format,omitempty"`
	Tools          []map[string]any `json:"tools,omitempty"`
	ToolChoice     any              `json:"tool_choice,omitempty"`
}

// chatCompletionResponse 是 /v1/chat/completions 响应体。 | chatCompletionResponse is the response body of /v1/chat/completions.
type chatCompletionResponse struct {
	Choices []struct {
		Message      chatMessage `json:"message"`
		FinishReason string      `json:"finish_reason"`
	} `json:"choices"`
	Usage chatUsage `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// vllmChatResult 是一次 chat completion 调用的结果。 | vllmChatResult is the result of one chat completion call.
type vllmChatResult struct {
	Message chatMessage
	Usage   chatUsage
}

// vllmRetryableError 标记可重试的传输/服务端错误。 | vllmRetryableError marks a retryable transport/server error.
type vllmRetryableError struct {
	err error
}

// Error 实现 error 接口。 | Error implements the error interface.
func (e *vllmRetryableError) Error() string { return e.err.Error() }

// Unwrap 支持 errors.Is/As 穿透。 | Unwrap supports errors.Is/As traversal.
func (e *vllmRetryableError) Unwrap() error { return e.err }

// chatCompletion 调用 vLLM OpenAI 兼容接口；传输错误或 5xx 仅重试一次，4xx 与业务错误不重试。 | chatCompletion calls the vLLM OpenAI-compatible API; transport errors or 5xx retry once only, 4xx and business errors do not retry.
func (s *Service) chatCompletion(ctx context.Context, req chatCompletionRequest) (*vllmChatResult, error) {
	if strings.TrimSpace(s.opts.VLLM.BaseURL) == "" {
		return nil, errors.New("AI_VLLM_BASE_URL 未配置")
	}
	if len(req.Messages) == 0 {
		return nil, errors.New("messages 不能为空")
	}
	if req.Model == "" {
		req.Model = s.opts.VLLM.Model
	}
	if req.Model == "" {
		return nil, errors.New("AI_VLLM_MODEL 未配置")
	}
	if req.Temperature <= 0 {
		req.Temperature = 0.2
	}
	if req.MaxTokens <= 0 {
		req.MaxTokens = s.opts.VLLM.MaxTokens
	}
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("序列化 vLLM 请求失败: %w", err)
	}
	url := strings.TrimRight(s.opts.VLLM.BaseURL, "/") + "/v1/chat/completions"
	headers := map[string]string{}
	if key := strings.TrimSpace(s.opts.VLLM.APIKey); key != "" {
		headers["Authorization"] = "Bearer " + key
	}

	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		callCtx, cancel := context.WithTimeout(ctx, s.opts.VLLM.Timeout)
		status, raw, callErr := s.doJSON(callCtx, http.MethodPost, url, headers, body, 4<<20)
		cancel()
		if callErr != nil {
			// 父上下文已取消时不重试。 | Do not retry when the parent context is already canceled.
			if ctx.Err() != nil {
				return nil, fmt.Errorf("vLLM 调用被取消: %w", callErr)
			}
			lastErr = fmt.Errorf("vLLM 调用失败: %w", callErr)
			continue
		}
		if status >= 500 || status == http.StatusTooManyRequests {
			lastErr = fmt.Errorf("vLLM 返回 HTTP %d", status)
			continue
		}
		if status < 200 || status >= 300 {
			msg := extractVLLMError(raw)
			return nil, fmt.Errorf("vLLM 返回 HTTP %d: %s", status, msg)
		}
		var resp chatCompletionResponse
		if err := json.Unmarshal(raw, &resp); err != nil {
			return nil, fmt.Errorf("解析 vLLM 响应失败: %w", err)
		}
		if resp.Error != nil && resp.Error.Message != "" {
			return nil, fmt.Errorf("vLLM 错误: %s", resp.Error.Message)
		}
		if len(resp.Choices) == 0 {
			return nil, errors.New("vLLM 响应缺少 choices")
		}
		return &vllmChatResult{Message: resp.Choices[0].Message, Usage: resp.Usage}, nil
	}
	if lastErr == nil {
		lastErr = errors.New("vLLM 调用失败")
	}
	return nil, lastErr
}

// extractVLLMError 从错误响应中提取可读错误信息。 | extractVLLMError extracts a readable message from an error response.
func extractVLLMError(raw []byte) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "empty response"
	}
	var resp struct {
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(trimmed, &resp); err == nil {
		if resp.Error != nil && resp.Error.Message != "" {
			return truncateRunes(resp.Error.Message, 300)
		}
		if resp.Message != "" {
			return truncateRunes(resp.Message, 300)
		}
	}
	return truncateRunes(string(trimmed), 300)
}

// buildResponseFormat 构造 vLLM guided decoding 的 json_schema response_format。 | buildResponseFormat builds the json_schema response_format for vLLM guided decoding.
func buildResponseFormat(schemaName string, rawSchema json.RawMessage) map[string]any {
	return map[string]any{
		"type": "json_schema",
		"json_schema": map[string]any{
			"name":   schemaName,
			"schema": rawSchema,
			"strict": true,
		},
	}
}

// stripJSONFence 剥离模型输出可能包裹的 Markdown 代码块外壳。 | stripJSONFence strips the Markdown code fence wrapper that model output may contain.
func stripJSONFence(content string) string {
	trimmed := strings.TrimSpace(content)
	if !strings.HasPrefix(trimmed, "```") {
		return trimmed
	}
	lines := strings.Split(trimmed, "\n")
	if len(lines) < 2 {
		return trimmed
	}
	lines = lines[1:]
	if len(lines) > 0 && strings.HasPrefix(strings.TrimSpace(lines[len(lines)-1]), "```") {
		lines = lines[:len(lines)-1]
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}
