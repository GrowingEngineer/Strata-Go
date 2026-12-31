package httpapi

import (
	"net/http/httptest"
	"testing"
)

// TestPageReq 校验分页参数解析：缺省取默认值、显式取值生效、非法值回落默认。 | TestPageReq validates pagination parameter parsing: defaulting when missing, applying explicit values, reverting to default for invalid values.
func TestPageReq(t *testing.T) {
	cases := []struct {
		name     string
		query    string
		wantPage int
		wantSize int
	}{
		{"缺省", "", 1, 20},
		{"显式", "?page=3&page_size=50", 3, 50},
		{"非法回落", "?page=abc&page_size=xyz", 1, 20},
		{"负数回落", "?page=-2&page_size=-9", 1, 20},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/x"+tc.query, nil)
			got := pageReq(r)
			if got.Page != tc.wantPage || got.PageSize != tc.wantSize {
				t.Fatalf("pageReq() = (%d,%d), want (%d,%d)",
					got.Page, got.PageSize, tc.wantPage, tc.wantSize)
			}
		})
	}
}

// TestTimeRange 校验时间区间解析：空参数返回 nil、RFC3339 与日期串均可解析、非法格式报错。 | TestTimeRange validates time range parsing: empty parameters return nil, RFC3339 and date strings can be parsed, invalid formats return errors.
func TestTimeRange(t *testing.T) {
	r := httptest.NewRequest("GET", "/x", nil)
	start, end, err := timeRange(r)
	if err != nil || start != nil || end != nil {
		t.Fatalf("空参数 timeRange() = (%v,%v,%v), want (nil,nil,nil)", start, end, err)
	}

	r = httptest.NewRequest("GET", "/x?start_time=2026-12-01&end_time=2026-12-31T23:59:59%2B08:00", nil)
	start, end, err = timeRange(r)
	if err != nil {
		t.Fatalf("timeRange() 解析失败: %v", err)
	}
	if start == nil || end == nil {
		t.Fatalf("timeRange() 返回 nil, want 两端非空")
	}
	if start.Month() != 12 || start.Day() != 1 {
		t.Fatalf("start = %v, want 2026-12-01", start)
	}
	if end.Year() != 2026 || end.Hour() != 23 {
		t.Fatalf("end = %v, want 2026-12-31T23:59:59+08:00", end)
	}

	r = httptest.NewRequest("GET", "/x?start_time=2026/12/01", nil)
	if _, _, err := timeRange(r); err == nil {
		t.Fatalf("timeRange() 非法格式应报错")
	}
}

// TestQueryInt 校验整型查询参数：缺省为 0、显式生效、非法为 0。 | TestQueryInteger query parameter: default is 0, explicitly enabled, illegal is 0.
func TestQueryInt(t *testing.T) {
	r := httptest.NewRequest("GET", "/x?year=2026&month=abc", nil)
	if got := queryInt(r, "year"); got != 2026 {
		t.Fatalf("queryInt(year) = %d, want 2026", got)
	}
	if got := queryInt(r, "month"); got != 0 {
		t.Fatalf("queryInt(month) = %d, want 0", got)
	}
	if got := queryInt(r, "absent"); got != 0 {
		t.Fatalf("queryInt(absent) = %d, want 0", got)
	}
}

// TestBearerToken 校验 Authorization 头解析：缺失、非 Bearer、正常三种形态。 | TestBearerToken validation of Authorization header parsing: three forms—missing, non-Bearer, and normal.
func TestBearerToken(t *testing.T) {
	r := httptest.NewRequest("GET", "/x", nil)
	if _, err := bearerToken(r); err == nil {
		t.Fatalf("无 Authorization 头 bearerToken() 应返回错误")
	}
	r.Header.Set("Authorization", "Basic abc")
	if _, err := bearerToken(r); err == nil {
		t.Fatalf("非 Bearer 头 bearerToken() 应返回错误")
	}
	r.Header.Set("Authorization", "Bearer token-abc")
	tok, err := bearerToken(r)
	if err != nil || tok != "token-abc" {
		t.Fatalf("bearerToken() = (%q,%v), want (token-abc,nil)", tok, err)
	}
}
