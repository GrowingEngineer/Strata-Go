package gateway

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"platform/pkg/dbx"
)

func TestResolveAPI(t *testing.T) {
	cases := []struct {
		method string
		path   string
		apiKey string
		fn     string
		module string
	}{
		{"GET", "/api/v1/iam/users", "GET /api/v1/iam/users", "List users", "iam"},
		{"GET", "/api/v1/iam/users/261794052205187072/roles", "GET /api/v1/iam/users/{id}/roles", "Get user roles", "iam"},
		{"PUT", "/api/v1/iam/users/12/status", "PUT /api/v1/iam/users/{id}/status", "Update user status", "iam"},
		{"POST", "/api/v1/basedata/serials/LEAVE/next", "POST /api/v1/basedata/serials/{biz_type}/next", "Generate next serial number", "basedata"},
		{"POST", "/api/v1/basedata/serials/EXPENSE/next-batch", "POST /api/v1/basedata/serials/{biz_type}/next-batch", "Generate serial numbers in batch", "basedata"},
		{"GET", "/api/v1/basedata/dicts/gender/items", "GET /api/v1/basedata/dicts/{code}/items", "List dictionary items", "basedata"},
		{"GET", "/api/v1/basedata/dicts/batch", "GET /api/v1/basedata/dicts/batch", "Batch get dictionary items", "basedata"},
		{"POST", "/api/v1/finance/periods/2026/12/close", "POST /api/v1/finance/periods/{id}/{id}/close", "Close accounting period", "finance"},
		{"GET", "/gateway/routes", "GET /gateway/routes", "List gateway routes", "gateway"},
		{"GET", "/api/v1/iam/orgs/3f2a8a2e-1c2b-4d5e-8f90-1234567890ab", "GET /api/v1/iam/orgs/{id}", "Get organization detail", "iam"},
		{"POST", "/api/v1/iam/auth/login?x=1", "POST /api/v1/iam/auth/login", "User sign in", "iam"},
		{"GET", "/api/v1/iam/unknown/list", "GET /api/v1/iam/unknown/list", "Call GET /api/v1/iam/unknown/list", "iam"},
	}
	for _, tc := range cases {
		apiKey, fn, module := ResolveAPI(tc.method, tc.path)
		if apiKey != tc.apiKey || fn != tc.fn || module != tc.module {
			t.Errorf("ResolveAPI(%s, %s) = (%s, %s, %s), want (%s, %s, %s)", tc.method, tc.path, apiKey, fn, module, tc.apiKey, tc.fn, tc.module)
		}
	}
}

func TestBuildAPILogParamsMasksSensitiveFields(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/api/v1/iam/auth/login?password=pwquery77&page=1", strings.NewReader(`{"username":"admin","password":"secret77","nested":{"access_token":"tokvalue88"}}`))
	r.Header.Set("Content-Type", "application/json")
	body, truncated := peekRequestBody(r, maxAPILogRequestBytes)
	if truncated {
		t.Fatalf("small body should not be truncated")
	}
	raw := buildAPILogParams(r, body, truncated)
	for _, leak := range []string{"secret77", "tokvalue88", "pwquery77"} {
		if strings.Contains(raw, leak) {
			t.Errorf("params leaked sensitive value %q: %s", leak, raw)
		}
	}
	var parsed struct {
		Query map[string]any `json:"query"`
		Body  map[string]any `json:"body"`
	}
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		t.Fatalf("params is not valid json: %v (%s)", err, raw)
	}
	if parsed.Body["username"] != "admin" || parsed.Query["page"] != "1" {
		t.Errorf("non-sensitive values should be kept: %s", raw)
	}
	if parsed.Body["password"] != "***" || parsed.Query["password"] != "***" {
		t.Errorf("sensitive values should be masked: %s", raw)
	}
}

func TestBuildAPILogParamsMultipartAndTruncated(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/api/v1/file/files", strings.NewReader("--boundary--"))
	r.Header.Set("Content-Type", "multipart/form-data; boundary=boundary")
	r.ContentLength = 12345
	raw := buildAPILogParams(r, []byte("--boundary--"), false)
	if !strings.Contains(raw, `"content_type":"multipart/form-data"`) || !strings.Contains(raw, `"content_length":12345`) || strings.Contains(raw, "boundary") {
		t.Errorf("multipart summary unexpected: %s", raw)
	}

	r2 := httptest.NewRequest(http.MethodPost, "/api/v1/iam/users", strings.NewReader(`{"password":"secret"`))
	r2.Header.Set("Content-Type", "application/json")
	raw2 := buildAPILogParams(r2, []byte(`{"password":"secret"`), true)
	if strings.Contains(raw2, "secret") || !strings.Contains(raw2, `"body_truncated":true`) {
		t.Errorf("truncated body should be dropped, got: %s", raw2)
	}
}

func TestBuildAPILogResponse(t *testing.T) {
	masked := buildAPILogResponse("application/json; charset=utf-8", []byte(`{"code":0,"data":{"access_token":"tokvalue88","name":"a"}}`), false)
	if strings.Contains(masked, "tokvalue88") || !strings.Contains(masked, `"name":"a"`) {
		t.Errorf("response mask failed: %s", masked)
	}

	truncated := buildAPILogResponse("application/json", []byte(`{"access_token":"tokvalue88","big":"xxxx`), true)
	if strings.Contains(truncated, "tokvalue88") || !strings.Contains(truncated, "truncated") {
		t.Errorf("truncated response mask failed: %s", truncated)
	}

	binary := buildAPILogResponse("application/octet-stream", []byte{0x89, 0x50}, false)
	if !strings.Contains(binary, "binary response omitted") {
		t.Errorf("binary response should be summarized: %s", binary)
	}
	if got := buildAPILogResponse("application/json", nil, false); got != "" {
		t.Errorf("empty body should yield empty string, got %q", got)
	}
}

func TestJudgeAPILogResult(t *testing.T) {
	if ok, msg := judgeAPILogResult(200, []byte(`{"code":0,"message":"ok","data":{}}`)); !ok || msg != "" {
		t.Errorf("code 0 should succeed, got %v %q", ok, msg)
	}
	if ok, msg := judgeAPILogResult(200, []byte(`{"code":1001,"message":"参数错误"}`)); ok || msg != "参数错误" {
		t.Errorf("non-zero code should fail with message, got %v %q", ok, msg)
	}
	if ok, msg := judgeAPILogResult(401, []byte(`{"code":40101,"message":"缺少访问令牌"}`)); ok || msg == "" {
		t.Errorf("401 should fail, got %v %q", ok, msg)
	}
	if ok, msg := judgeAPILogResult(502, nil); ok || msg != "Bad Gateway" {
		t.Errorf("502 without body should use status text, got %v %q", ok, msg)
	}
	if ok, _ := judgeAPILogResult(204, nil); !ok {
		t.Errorf("204 should succeed")
	}
}

func TestPeekRequestBodyRestoresBody(t *testing.T) {
	payload := strings.Repeat("a", maxAPILogRequestBytes+100)
	r := httptest.NewRequest(http.MethodPost, "/api/v1/iam/users", strings.NewReader(payload))
	head, truncated := peekRequestBody(r, maxAPILogRequestBytes)
	if !truncated || len(head) != maxAPILogRequestBytes {
		t.Fatalf("expected truncated head of %d bytes, got %d (truncated=%v)", maxAPILogRequestBytes, len(head), truncated)
	}
	rest, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatalf("read restored body: %v", err)
	}
	if string(rest) != payload {
		t.Errorf("restored body differs: got %d bytes, want %d", len(rest), len(payload))
	}
}

func TestPeekRequestBodySmall(t *testing.T) {
	payload := `{"a":1}`
	r := httptest.NewRequest(http.MethodPost, "/api/v1/iam/users", strings.NewReader(payload))
	head, truncated := peekRequestBody(r, maxAPILogRequestBytes)
	if truncated || string(head) != payload {
		t.Fatalf("unexpected peek: truncated=%v head=%q", truncated, head)
	}
	rest, _ := io.ReadAll(r.Body)
	if string(rest) != payload {
		t.Errorf("body should still be fully readable, got %q", rest)
	}
}

// fakeDB 是只实现 ExecContext 的测试替身，用于断言批量写入语句与参数。 | fakeDB is a test double implementing only ExecContext, used to assert the batch insert statement and arguments.
type fakeDB struct {
	mu    sync.Mutex
	execs []fakeExec
}

type fakeExec struct {
	query string
	args  []any
}

func (f *fakeDB) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.execs = append(f.execs, fakeExec{query: query, args: append([]any{}, args...)})
	return nil, nil
}

func (f *fakeDB) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return nil, errors.New("not implemented")
}

func (f *fakeDB) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return &sql.Row{}
}

func (f *fakeDB) BeginTx(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error) {
	return nil, errors.New("not implemented")
}

func (f *fakeDB) PingContext(ctx context.Context) error { return nil }
func (f *fakeDB) Close() error                          { return nil }
func (f *fakeDB) Stats() sql.DBStats                    { return sql.DBStats{} }

var _ dbx.DB = (*fakeDB)(nil)

func TestAPILogStoreBatchesInsert(t *testing.T) {
	db := &fakeDB{}
	store := NewAPILogStore(db)
	for i := 0; i < 3; i++ {
		store.Write(APILogEntry{
			UserID:     1,
			Username:   "admin",
			Method:     "GET",
			Path:       "/api/v1/iam/users",
			APIKey:     "GET /api/v1/iam/users",
			Module:     "iam",
			FuncName:   "List users",
			StatusCode: 200,
			Success:    true,
			CreateTime: time.Now(),
		})
	}
	// 匿名请求的 user_id 应写入 NULL | Anonymous requests must store NULL user_id.
	store.Write(APILogEntry{Method: "GET", Path: "/api/v1/iam/me", APIKey: "GET /api/v1/iam/me", Module: "iam", FuncName: "Get current user profile", StatusCode: 401})
	store.Close()
	store.Close() // 重复关闭应安全 | Repeated close must be safe

	db.mu.Lock()
	defer db.mu.Unlock()
	if len(db.execs) != 1 {
		t.Fatalf("expected 1 batched insert, got %d", len(db.execs))
	}
	if !strings.HasPrefix(db.execs[0].query, "INSERT INTO sys_api_log") {
		t.Errorf("unexpected sql: %s", db.execs[0].query)
	}
	if got := strings.Count(db.execs[0].query, "?"); got != 4*18 {
		t.Errorf("expected 4 rows x 18 columns placeholders, got %d", got)
	}
	if len(db.execs[0].args) != 4*18 {
		t.Fatalf("expected 72 args, got %d", len(db.execs[0].args))
	}
	if db.execs[0].args[0] == nil {
		t.Errorf("id should be generated")
	}
	if db.execs[0].args[1] != int64(1) {
		t.Errorf("first row user_id = %v, want 1", db.execs[0].args[1])
	}
	// 第 4 行为匿名：user_id 与 username 写 NULL | 4th row is anonymous: user_id and username are NULL
	base := 3 * 18
	if db.execs[0].args[base+1] != nil || db.execs[0].args[base+2] != nil {
		t.Errorf("anonymous user_id/username should be nil, got %v / %v", db.execs[0].args[base+1], db.execs[0].args[base+2])
	}
}

type captureSink struct {
	entries []APILogEntry
}

func (s *captureSink) Write(entry APILogEntry) { s.entries = append(s.entries, entry) }

func TestCaptureAPILog(t *testing.T) {
	body := `{"username":"admin","password":"secret77"}`
	r := httptest.NewRequest(http.MethodPost, "/api/v1/iam/auth/login", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	reqBody, truncated := peekRequestBody(r, maxAPILogRequestBytes)

	rec := httptest.NewRecorder()
	rec.Header().Set("Content-Type", "application/json; charset=utf-8")
	sr := &statusRecorder{ResponseWriter: rec, limit: maxAPILogResponseBytes}
	sr.WriteHeader(http.StatusOK)
	_, _ = sr.Write([]byte(`{"code":0,"message":"ok","data":{"access_token":"tokvalue88","username":"admin"}}`))

	sink := &captureSink{}
	captureAPILog(sink, r, 7, "admin", sr, reqBody, truncated, time.Now(), "trace-1")
	if len(sink.entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(sink.entries))
	}
	e := sink.entries[0]
	if e.APIKey != "POST /api/v1/iam/auth/login" || e.FuncName != "User sign in" || e.Module != "iam" {
		t.Errorf("unexpected api meta: %s / %s / %s", e.APIKey, e.FuncName, e.Module)
	}
	if !e.Success || e.StatusCode != 200 || e.UserID != 7 || e.Username != "admin" {
		t.Errorf("unexpected entry fields: %+v", e)
	}
	if strings.Contains(e.RequestParam, "secret77") || strings.Contains(e.ResponseBody, "tokvalue88") {
		t.Errorf("sensitive values leaked: param=%s resp=%s", e.RequestParam, e.ResponseBody)
	}
	if e.TraceID != "trace-1" {
		t.Errorf("trace id = %q", e.TraceID)
	}
}
