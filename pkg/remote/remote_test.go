package remote

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"platform/pkg/errcode"
)

// TestDoSuccess 校验正常返回时 data 被正确反序列化，且请求头透传。 | TestDoSuccess validates that data is correctly deserialized when returned normally and request headers are propagated.
func TestDoSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer token-abc" {
			t.Errorf("Authorization 期望 Bearer token-abc，实际 %q", got)
		}
		if got := r.Header.Get(HeaderTraceID); got != "trace-1" {
			t.Errorf("%s 期望 trace-1，实际 %q", HeaderTraceID, got)
		}
		if got := r.URL.Query().Get("page"); got != "1" {
			t.Errorf("page 期望 1，实际 %q", got)
		}
		_, _ = w.Write([]byte(`{"code":0,"message":"ok","data":{"id":9,"name":"n"}}`))
	}))
	defer srv.Close()

	c := New(srv.URL, WithName("wf"))
	var out struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	err := c.Do(context.Background(), Request{
		Method: http.MethodGet,
		Path:   "/api/v1/x",
		Query:  url.Values{"page": {"1"}},
		Token:  "token-abc",
		Header: map[string]string{HeaderTraceID: "trace-1"},
	}, &out)
	if err != nil {
		t.Fatalf("Do 返回错误: %v", err)
	}
	if out.ID != 9 || out.Name != "n" {
		t.Fatalf("响应解析异常: %+v", out)
	}
}

// TestDoBusinessErrorPassthrough 校验下游业务错误码原样透传。 | TestDoBusinessErrorPassthrough checks whether downstream business error codes are passed through as-is.
func TestDoBusinessErrorPassthrough(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"code":40901,"message":"流程已结束","data":null}`))
	}))
	defer srv.Close()

	c := New(srv.URL, WithName("wf"))
	err := c.Do(context.Background(), Request{Path: "/x"}, nil)
	if err == nil {
		t.Fatal("业务错误码应返回错误")
	}
	if !errcode.Is(err, errcode.CodeConflict) {
		t.Fatalf("期望错误码 %d，实际 %v", errcode.CodeConflict, err)
	}
}

// TestDoHTTPErrorMapping 校验非 2xx 状态映射为错误码。 | TestDoHTTPErrorMapping validates that non-2xx statuses are mapped to error codes.
func TestDoHTTPErrorMapping(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"code":40101,"message":"未登录"}`))
	}))
	defer srv.Close()

	c := New(srv.URL)
	err := c.Do(context.Background(), Request{Path: "/x"}, nil)
	if !errcode.Is(err, errcode.CodeUnauthenticated) {
		t.Fatalf("期望未认证错误，实际 %v", err)
	}
}

// TestDoTimeout 校验超时映射为截止超时错误码。 | TestDoTimeout checks that timeouts map to deadline timeout error codes.
func TestDoTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(120 * time.Millisecond)
		_, _ = w.Write([]byte(`{"code":0,"data":null}`))
	}))
	defer srv.Close()

	c := New(srv.URL, WithTimeout(20*time.Millisecond))
	err := c.Do(context.Background(), Request{Path: "/x"}, nil)
	if !errcode.Is(err, errcode.CodeDeadlineExceeded) && !errcode.Is(err, errcode.CodeUnavailable) {
		t.Fatalf("期望超时类错误，实际 %v", err)
	}
}

// TestDoEmptyData 校验下游 data 为空时不报错。 | TestDoEmptyData validates that when downstream data is empty, no error is reported.
func TestDoEmptyData(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"message":"ok","data":null}`))
	}))
	defer srv.Close()

	var out map[string]any
	if err := New(srv.URL).Do(context.Background(), Request{Path: "/x"}, &out); err != nil {
		t.Fatalf("Do 返回错误: %v", err)
	}
	if out != nil {
		t.Fatalf("期望 out 保持 nil，实际 %v", out)
	}
}

// TestPostBody 校验 POST 请求体序列化。 | TestPostBody validates POST request body serialization.
func TestPostBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("解析请求体失败: %v", err)
		}
		if body["proc_key"] != "oa_leave" {
			t.Errorf("proc_key 期望 oa_leave，实际 %q", body["proc_key"])
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"id":1}}`))
	}))
	defer srv.Close()

	var out struct {
		ID int64 `json:"id"`
	}
	err := New(srv.URL, WithName("wf")).Post(context.Background(), "t", "/x",
		map[string]string{"proc_key": "oa_leave"}, &out)
	if err != nil {
		t.Fatalf("Post 返回错误: %v", err)
	}
	if out.ID != 1 {
		t.Fatalf("期望 id=1，实际 %d", out.ID)
	}
}

// TestStatusToCode 覆盖状态码映射分支。 | TestStatusToCode covers branches in status code mapping.
func TestStatusToCode(t *testing.T) {
	cases := map[int]errcode.Code{
		http.StatusBadRequest:          errcode.CodeInvalidArgument,
		http.StatusForbidden:           errcode.CodePermissionDenied,
		http.StatusNotFound:            errcode.CodeNotFound,
		http.StatusConflict:            errcode.CodeConflict,
		http.StatusPreconditionFailed:  errcode.CodeFailedPrecondition,
		http.StatusTooManyRequests:     errcode.CodeResourceExhausted,
		http.StatusNotImplemented:      errcode.CodeNotImplemented,
		http.StatusServiceUnavailable:  errcode.CodeUnavailable,
		http.StatusInternalServerError: errcode.CodeInternal,
	}
	for status, want := range cases {
		if got := statusToCode(status); got != want {
			t.Fatalf("status %d 期望 %d，实际 %d", status, want, got)
		}
	}
}

// TestTruncate 覆盖截断分支。 | TestTruncate overrides the truncation branch.
func TestTruncate(t *testing.T) {
	if got := truncate("abc", 5); got != "abc" {
		t.Fatalf("短文本应原样返回，实际 %q", got)
	}
	if got := truncate("abcdefg", 3); got != "abc..." {
		t.Fatalf("长文本应截断，实际 %q", got)
	}
}
