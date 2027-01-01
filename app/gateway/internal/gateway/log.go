package gateway

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"platform/pkg/authx"
)

// traceHeader 是链路 ID 头。 | traceHeader is the link ID header.
const traceHeader = "X-Trace-Id"

// reqInfo 保存鉴权中间件解析出的用户信息，供外层的访问日志读取。 | reqInfo stores user information parsed by the authentication middleware, for outer access logs to read.
type reqInfo struct {
	userID   int64
	username string
}

// reqInfoKey 是 reqInfo 在 context 中的键。 | reqInfoKey is the key of reqInfo in the context.
type reqInfoKey struct{}

// logger 返回网关结构化日志器。 | logger returns a structured logger for the gateway.
func logger() *slog.Logger {
	if l := slog.Default(); l != nil {
		return l.With("component", "gateway")
	}
	return slog.New(slog.NewJSONHandler(os.Stdout, nil))
}

// writeJSON 输出 JSON 响应。 | writeJSON outputs a JSON response.
func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// traceIDFrom 从请求头读取链路 ID，缺失时生成一个 16 位十六进制串。 | traceIDFrom reads the trace ID from the request header, and generates a 16-digit hexadecimal string if it is missing.
func traceIDFrom(r *http.Request) string {
	if v := strings.TrimSpace(r.Header.Get(traceHeader)); v != "" {
		return v
	}
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "unknown"
	}
	return hex.EncodeToString(buf)
}

// statusRecorder 记录响应状态码与字节数，并按需捕获响应体前若干字节。 | statusRecorder records the response status code and byte count, and optionally captures the leading bytes of the response body.
type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
	// limit 为响应体捕获上限，0 表示不捕获。 | limit is the response body capture limit; 0 disables capture.
	limit int
	body  bytes.Buffer
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	n, err := s.ResponseWriter.Write(b)
	s.bytes += n
	if s.limit > 0 && n > 0 && s.body.Len() < s.limit {
		remain := s.limit - s.body.Len()
		if remain > n {
			remain = n
		}
		s.body.Write(b[:remain])
	}
	return n, err
}

// Flush 透传流式响应（反向代理可能用到）。 | Flush pass-through streaming response (may be used for reverse proxy).
func (s *statusRecorder) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// accessLogMiddleware 输出包含 trace id、user id、耗时与状态码的访问日志，并采集接口调用日志。 | accessLogMiddleware outputs access logs containing trace id, user id, duration, and status code, and captures API call logs.
// 接口调用日志经 sink 异步落库，采集失败或队列满不影响请求本身。 | API call logs are persisted asynchronously through the sink; capture failures or a full queue never affect the request.
func accessLogMiddleware(next http.Handler, sink APILogSink, logEnabled bool) http.Handler {
	l := logger()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		traceID := traceIDFrom(r)
		info := &reqInfo{}
		r = r.WithContext(context.WithValue(r.Context(), reqInfoKey{}, info))
		w.Header().Set(traceHeader, traceID)

		capture := sink != nil && shouldCaptureAPILog(r.URL.Path)
		var reqBody []byte
		var reqTruncated bool
		if capture && !strings.Contains(strings.ToLower(r.Header.Get("Content-Type")), "multipart/") {
			reqBody, reqTruncated = peekRequestBody(r, maxAPILogRequestBytes)
		}
		rec := &statusRecorder{ResponseWriter: w}
		if capture {
			rec.limit = maxAPILogResponseBytes
		}
		next.ServeHTTP(rec, r)

		status := rec.status
		if status == 0 {
			status = http.StatusOK
		}
		userID := info.userID
		username := info.username
		if claims, ok := authx.ClaimsFromContext(r.Context()); ok && claims != nil && userID == 0 {
			userID = claims.UserID
			username = claims.Username
		}
		if logEnabled {
			l.Info("access",
				"trace_id", traceID,
				"method", r.Method,
				"path", r.URL.Path,
				"query", r.URL.RawQuery,
				"status", status,
				"bytes", rec.bytes,
				"duration_ms", float64(time.Since(start).Microseconds())/1000.0,
				"client_ip", clientIP(r),
				"user_id", userID,
				"username", username,
				"user_agent", r.UserAgent(),
			)
		}
		if capture {
			captureAPILog(sink, r, userID, username, rec, reqBody, reqTruncated, start, traceID)
		}
	})
}

func itoa(v int) string { return strconv.Itoa(v) }

func trimSpace(s string) string { return strings.TrimSpace(s) }

func indexByte(s string, c byte) int { return strings.IndexByte(s, c) }
