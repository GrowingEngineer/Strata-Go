package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"strata/pkg/dbx"
	"strata/pkg/idgen"
)

// 接口调用日志采集上限。 | Capture limits for API call logs.
const (
	// maxAPILogRequestBytes 是请求体预读上限（字节），超出部分不落库但完整转发。 | maxAPILogRequestBytes is the request body peek limit in bytes; bytes beyond it are not stored but are forwarded intact.
	maxAPILogRequestBytes = 8 << 10
	// maxAPILogResponseBytes 是响应体捕获上限（字节），超出部分标记截断。 | maxAPILogResponseBytes is the response body capture limit in bytes; anything beyond is marked truncated.
	maxAPILogResponseBytes = 16 << 10
	// maxAPILogResultRunes 是参数与返回结果入库后的最大字符数。 | maxAPILogResultRunes is the maximum number of characters stored for parameters and response results.
	maxAPILogResultRunes = 16000
	// apiLogQueueSize 是异步写入队列容量，队列满时丢弃并计数。 | apiLogQueueSize is the async write queue capacity; entries are dropped and counted when the queue is full.
	apiLogQueueSize = 1024
)

// APILogEntry 是一条接口调用日志，字段与 strata_base.sys_api_log 一一对应。 | APILogEntry is a single API call log record whose fields map one-to-one to strata_base.sys_api_log.
type APILogEntry struct {
	ID           int64
	UserID       int64
	Username     string
	ClientIP     string
	Method       string
	Path         string
	APIKey       string
	Module       string
	FuncName     string
	StatusCode   int
	Success      bool
	DurationMs   int
	RequestParam string
	ResponseBody string
	ErrorMsg     string
	TraceID      string
	UserAgent    string
	CreateTime   time.Time
}

// APILogSink 是接口调用日志的写入端，实现必须快速返回，不得阻塞请求。 | APILogSink is the write side of API call logs; implementations must return quickly and never block requests.
type APILogSink interface {
	Write(entry APILogEntry)
}

// APILogStore 通过带缓冲通道异步批量写入 sys_api_log，队列满时丢弃。 | APILogStore writes sys_api_log asynchronously in batches through a buffered channel and drops entries when the queue is full.
type APILogStore struct {
	db       dbx.DB
	entries  chan APILogEntry
	done     chan struct{}
	closeOne sync.Once
	dropped  atomic.Int64
}

// NewAPILogStore 创建异步写入器并启动后台批量落库协程。 | NewAPILogStore creates the asynchronous writer and starts the background batch flush goroutine.
func NewAPILogStore(db dbx.DB) *APILogStore {
	s := &APILogStore{
		db:      db,
		entries: make(chan APILogEntry, apiLogQueueSize),
		done:    make(chan struct{}),
	}
	go s.run()
	return s
}

// Write 把日志放入缓冲区；队列满时丢弃并限频告警，绝不阻塞请求。 | Write puts the log into the buffer; when the queue is full it drops the entry and logs a rate-limited warning, never blocking the request.
func (s *APILogStore) Write(entry APILogEntry) {
	if s == nil {
		return
	}
	select {
	case s.entries <- entry:
	default:
		if n := s.dropped.Add(1); n == 1 || n%1000 == 0 {
			slog.Warn("接口调用日志队列已满，已丢弃记录", "dropped_total", n, "api_key", entry.APIKey)
		}
	}
}

// Close 关闭队列并刷出剩余日志，可重复调用。 | Close closes the queue and flushes remaining logs; calling it repeatedly is safe.
func (s *APILogStore) Close() {
	if s == nil {
		return
	}
	s.closeOne.Do(func() {
		close(s.entries)
		<-s.done
	})
}

// run 批量消费队列：攒满 100 条或每秒刷出一次。 | run consumes the queue in batches: flush when 100 entries accumulate or every second.
func (s *APILogStore) run() {
	defer close(s.done)
	const batchSize = 100
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	batch := make([]APILogEntry, 0, batchSize)
	flush := func() {
		if len(batch) == 0 {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := insertAPILogs(ctx, s.db, batch); err != nil {
			slog.Warn("写入接口调用日志失败", "count", len(batch), "err", err)
		}
		batch = batch[:0]
	}

	for {
		select {
		case entry, ok := <-s.entries:
			if !ok {
				flush()
				return
			}
			batch = append(batch, entry)
			if len(batch) >= batchSize {
				flush()
			}
		case <-ticker.C:
			flush()
		}
	}
}

// insertAPILogs 用一条多值 INSERT 批量写入接口调用日志。 | insertAPILogs writes API call logs in one multi-row INSERT.
func insertAPILogs(ctx context.Context, db dbx.DB, batch []APILogEntry) error {
	if len(batch) == 0 {
		return nil
	}
	var sb strings.Builder
	sb.WriteString("INSERT INTO sys_api_log (id, user_id, username, client_ip, method, path, api_key, module, func_name, status_code, success, duration_ms, request_param, response_body, error_msg, trace_id, user_agent, create_time) VALUES ")
	args := make([]any, 0, len(batch)*18)
	for i, e := range batch {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString("(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)")
		id := e.ID
		if id == 0 {
			next, err := idgen.NextID()
			if err != nil {
				return err
			}
			id = next
		}
		args = append(args,
			id,
			nullInt64(e.UserID),
			nullString(e.Username),
			nullString(e.ClientIP),
			e.Method,
			e.Path,
			e.APIKey,
			e.Module,
			e.FuncName,
			e.StatusCode,
			e.Success,
			e.DurationMs,
			nullString(e.RequestParam),
			nullString(e.ResponseBody),
			nullString(e.ErrorMsg),
			nullString(e.TraceID),
			nullString(e.UserAgent),
			e.CreateTime,
		)
	}
	_, err := db.ExecContext(ctx, sb.String(), args...)
	return err
}

// shouldCaptureAPILog 判断请求是否需要采集接口日志：探活与指标端点不记录，避免噪音。 | shouldCaptureAPILog reports whether a request should be captured: health and metrics endpoints are skipped to avoid noise.
func shouldCaptureAPILog(path string) bool {
	if path == "/healthz" || path == "/metrics" {
		return false
	}
	// 内部接口不经过网关采集，显式跳过 /internal/ 前缀。 | Internal endpoints are not captured by the gateway; explicitly skip the /internal/ prefix.
	if strings.HasPrefix(path, "/internal/") {
		return false
	}
	return true
}

// replayBody 把预读的请求体前缀与剩余流拼接回 r.Body，保持原 Close 语义。 | replayBody stitches the peeked request body prefix back with the remaining stream for r.Body, preserving Close semantics.
type replayBody struct {
	io.Reader
	io.Closer
}

// peekRequestBody 预读请求体最前面的 limit 字节并还原 r.Body，超过 limit 时标记 truncated。 | peekRequestBody peeks up to limit leading bytes of the request body and restores r.Body, flagging truncated when the body exceeds limit.
func peekRequestBody(r *http.Request, limit int) (head []byte, truncated bool) {
	if r.Body == nil || r.Body == http.NoBody || limit <= 0 {
		return nil, false
	}
	orig := r.Body
	buf, err := io.ReadAll(io.LimitReader(orig, int64(limit)+1))
	if err != nil {
		r.Body = orig
		return nil, false
	}
	if len(buf) > limit {
		truncated = true
		head = buf[:limit]
	} else {
		head = buf
	}
	r.Body = &replayBody{Reader: io.MultiReader(bytes.NewReader(buf), orig), Closer: orig}
	return head, truncated
}

// 敏感字段判定词表（键名去掉下划线与连字符后做包含匹配）。 | Sensitive field vocabulary (keys are matched by containment after stripping underscores and hyphens).
var sensitiveKeyParts = []string{
	"password", "passwd", "pwd", "secret", "token", "authorization",
	"credential", "idcard", "bankaccount", "cvv", "captcha", "signature",
}

// isSensitiveKey 判断 JSON 键名是否属于敏感字段（密码、令牌、证件、银行卡等）。 | isSensitiveKey reports whether a JSON key is sensitive (passwords, tokens, IDs, bank cards, and so on).
func isSensitiveKey(key string) bool {
	k := strings.ToLower(key)
	k = strings.NewReplacer("_", "", "-", "").Replace(k)
	for _, part := range sensitiveKeyParts {
		if strings.Contains(k, part) {
			return true
		}
	}
	return false
}

// redactValue 递归把 JSON 结构中的敏感字段替换为 ***。 | redactValue recursively replaces sensitive fields in a JSON structure with ***.
func redactValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, val := range t {
			if isSensitiveKey(k) {
				t[k] = "***"
				continue
			}
			t[k] = redactValue(val)
		}
		return t
	case []any:
		for i := range t {
			t[i] = redactValue(t[i])
		}
		return t
	default:
		return v
	}
}

// sensitiveJSONPattern 用于截断响应文本的兜底脱敏：匹配「敏感键: 字符串值」。 | sensitiveJSONPattern is the fallback masking for truncated response text: it matches "sensitive key: string value".
var sensitiveJSONPattern = regexp.MustCompile(`(?i)"([a-z0-9_-]*(password|passwd|pwd|secret|token|authorization|credential|idcard|cvv|captcha)[a-z0-9_-]*)"\s*:\s*"(?:[^"\\]|\\.)*"`)

// buildAPILogParams 组装调用参数 JSON：query 与 body 一并记录，敏感字段脱敏，multipart 只记摘要。 | buildAPILogParams assembles the call parameter JSON: query and body are recorded together, sensitive fields are masked, and multipart bodies are summarized only.
func buildAPILogParams(r *http.Request, body []byte, truncated bool) string {
	param := map[string]any{}
	if len(r.URL.RawQuery) > 0 {
		if q, err := url.ParseQuery(r.URL.RawQuery); err == nil && len(q) > 0 {
			qm := make(map[string]any, len(q))
			for k, vs := range q {
				if isSensitiveKey(k) {
					qm[k] = "***"
					continue
				}
				if len(vs) == 1 {
					qm[k] = vs[0]
				} else {
					qm[k] = vs
				}
			}
			param["query"] = qm
		}
	}
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	switch {
	case strings.Contains(ct, "multipart/form-data"):
		// 文件上传不保存表单内容，仅记录类型与长度。 | File uploads do not store form content; only type and length are recorded.
		param["content_type"] = "multipart/form-data"
		param["content_length"] = r.ContentLength
	case len(body) > 0:
		if truncated {
			// 截断的 JSON 无法完整解析，直接丢弃内容以避免敏感字段泄漏。 | Truncated JSON cannot be fully parsed; content is dropped to avoid leaking sensitive fields.
			param["body_truncated"] = true
			param["content_length"] = r.ContentLength
			break
		}
		var parsed any
		if err := json.Unmarshal(body, &parsed); err == nil {
			param["body"] = redactValue(parsed)
		} else {
			param["body"] = truncateRunes(string(body), maxAPILogRequestBytes)
		}
	case truncated:
		param["body_truncated"] = true
		param["content_length"] = r.ContentLength
	}
	if len(param) == 0 {
		return ""
	}
	out, err := json.Marshal(param)
	if err != nil {
		return ""
	}
	return truncateRunes(string(out), maxAPILogResultRunes)
}

// isBinaryContentType 判断响应是否为二进制内容（不保存原文）。 | isBinaryContentType reports whether a response is binary (raw content is not stored).
func isBinaryContentType(ct string) bool {
	for _, kw := range []string{
		"octet-stream", "image/", "audio/", "video/", "application/pdf", "zip",
		"spreadsheet", "excel", "msword", "wordprocessingml", "presentation", "protobuf", "grpc",
	} {
		if strings.Contains(ct, kw) {
			return true
		}
	}
	return false
}

// buildAPILogResponse 组装返回结果：JSON 脱敏后紧凑保存，二进制只记摘要，超长截断。 | buildAPILogResponse assembles the response result: JSON is masked and stored compactly, binary content is summarized, and long content is truncated.
func buildAPILogResponse(contentType string, body []byte, truncated bool) string {
	if len(body) == 0 {
		return ""
	}
	ct := strings.ToLower(contentType)
	if isBinaryContentType(ct) {
		return "[binary response omitted] content-type=" + ct
	}
	if truncated {
		masked := sensitiveJSONPattern.ReplaceAllString(string(body), `"$1":"***"`)
		return truncateRunes(masked, maxAPILogResultRunes) + "\n…(truncated)"
	}
	trimmed := bytes.TrimSpace(body)
	if json.Valid(trimmed) {
		var v any
		if err := json.Unmarshal(trimmed, &v); err == nil {
			if out, err := json.Marshal(redactValue(v)); err == nil {
				return truncateRunes(string(out), maxAPILogResultRunes)
			}
		}
	}
	return truncateRunes(string(body), maxAPILogResultRunes)
}

// judgeAPILogResult 判定请求成功或失败：HTTP 2xx/3xx 且业务响应 code 为 0 视为成功，并返回失败原因。 | judgeAPILogResult decides success or failure: HTTP 2xx/3xx with business code 0 counts as success, and the failure reason is returned.
func judgeAPILogResult(status int, body []byte) (success bool, errMsg string) {
	success = status >= 200 && status < 400
	var env struct {
		Code    *int   `json:"code"`
		Message string `json:"message"`
	}
	if json.Unmarshal(bytes.TrimSpace(body), &env) == nil && env.Code != nil {
		if *env.Code != 0 {
			success = false
		}
		if !success {
			errMsg = env.Message
		}
	}
	if !success && errMsg == "" && status >= 400 {
		errMsg = http.StatusText(status)
	}
	return success, errMsg
}

// truncateRunes 按字符数截断字符串，避免切断 UTF-8 多字节字符。 | truncateRunes truncates a string by character count without splitting UTF-8 characters.
func truncateRunes(s string, max int) string {
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max])
}

// nullString 把空字符串转为 NULL 参数。 | nullString converts an empty string to a NULL argument.
func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// nullInt64 把 0 或负数转为 NULL 参数（用于匿名用户）。 | nullInt64 converts zero or negative values to NULL arguments (for anonymous users).
func nullInt64(v int64) any {
	if v <= 0 {
		return nil
	}
	return v
}

// captureAPILog 在请求完成后组装一条接口调用日志并写入 sink。 | captureAPILog assembles an API call log after the request completes and writes it to the sink.
func captureAPILog(sink APILogSink, r *http.Request, userID int64, username string, rec *statusRecorder, reqBody []byte, reqTruncated bool, start time.Time, traceID string) {
	if sink == nil {
		return
	}
	status := rec.status
	if status == 0 {
		status = http.StatusOK
	}
	apiKey, funcName, module := ResolveAPI(r.Method, r.URL.Path)
	respBody := rec.body.Bytes()
	respTruncated := rec.limit > 0 && rec.bytes > rec.limit
	success, errMsg := judgeAPILogResult(status, respBody)

	entry := APILogEntry{
		UserID:       userID,
		Username:     truncateRunes(username, 64),
		ClientIP:     truncateRunes(clientIP(r), 64),
		Method:       truncateRunes(strings.ToUpper(r.Method), 8),
		Path:         truncateRunes(r.URL.Path, 255),
		APIKey:       truncateRunes(apiKey, 191),
		Module:       truncateRunes(module, 32),
		FuncName:     truncateRunes(funcName, 128),
		StatusCode:   status,
		Success:      success,
		DurationMs:   int(time.Since(start).Milliseconds()),
		RequestParam: buildAPILogParams(r, reqBody, reqTruncated),
		ResponseBody: buildAPILogResponse(rec.Header().Get("Content-Type"), respBody, respTruncated),
		ErrorMsg:     truncateRunes(errMsg, 512),
		TraceID:      truncateRunes(traceID, 64),
		UserAgent:    truncateRunes(r.UserAgent(), 255),
		CreateTime:   start,
	}
	sink.Write(entry)
}
