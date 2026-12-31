package httpapi

import (
	"net/http/httptest"
	"net/url"
	"testing"

	"platform/pkg/dbx"
)

// TestParsePage 校验分页参数默认值与上限。 | TestParsePage verifies the default and upper limits of the paging parameter.
func TestParsePage(t *testing.T) {
	cases := []struct {
		name     string
		query    url.Values
		wantPage int
		wantSize int
	}{
		{name: "默认值", query: url.Values{}, wantPage: dbx.DefaultPage, wantSize: dbx.DefaultPageSize},
		{name: "显式指定", query: url.Values{"page": {"3"}, "page_size": {"50"}}, wantPage: 3, wantSize: 50},
		{name: "非法值回落默认", query: url.Values{"page": {"abc"}, "page_size": {"-1"}}, wantPage: dbx.DefaultPage, wantSize: dbx.DefaultPageSize},
		{name: "超上限收敛", query: url.Values{"page_size": {"5000"}}, wantPage: dbx.DefaultPage, wantSize: dbx.MaxPageSize},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := parsePage(c.query)
			if got.Page != c.wantPage || got.PageSize != c.wantSize {
				t.Fatalf("parsePage=%+v, 期望 page=%d size=%d", got, c.wantPage, c.wantSize)
			}
		})
	}
}

// TestParseDate 校验日期参数解析。 | TestParseDate verifies date parameter parsing.
func TestParseDate(t *testing.T) {
	q := url.Values{"start_date": {"2026-03-01"}}
	d, err := parseDate(q, "start_date")
	if err != nil {
		t.Fatalf("parseDate 报错: %v", err)
	}
	if d.String() != "2026-03-01" {
		t.Fatalf("parseDate=%s, 期望 2026-03-01", d.String())
	}

	if _, err := parseDate(url.Values{"start_date": {"2026/03/01"}}, "start_date"); err == nil {
		t.Fatal("非法日期应返回错误")
	}

	empty, err := parseDate(url.Values{}, "end_date")
	if err != nil {
		t.Fatalf("缺省日期不应报错: %v", err)
	}
	if !empty.IsZero() {
		t.Fatalf("缺省日期应为零值, 实际 %s", empty.String())
	}
}

// TestSplitCSV 校验多指标参数拆分。 | TestSplitCSV validates multi-metric parameter splitting.
func TestSplitCSV(t *testing.T) {
	got := splitCSV(" revenue , profit ,,cost ")
	want := []string{"revenue", "profit", "cost"}
	if len(got) != len(want) {
		t.Fatalf("splitCSV=%v, 期望 %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("splitCSV[%d]=%s, 期望 %s", i, got[i], want[i])
		}
	}
	if len(splitCSV("")) != 0 {
		t.Fatal("空串应返回空切片")
	}
}

// TestBearerToken 校验令牌提取。 | TestBearerToken token extraction verification.
func TestBearerToken(t *testing.T) {
	r := httptest.NewRequest("GET", "/api/v1/operation/projects", nil)
	if got := bearerToken(r); got != "" {
		t.Fatalf("无 Authorization 时 token=%q, 期望空", got)
	}
	r.Header.Set("Authorization", "Bearer abc.def.ghi")
	if got := bearerToken(r); got != "abc.def.ghi" {
		t.Fatalf("token=%q, 期望 abc.def.ghi", got)
	}
	r.Header.Set("Authorization", "Basic xyz")
	if got := bearerToken(r); got != "" {
		t.Fatalf("非 Bearer 方案 token=%q, 期望空", got)
	}
}

// TestPathID 校验路径参数解析。 | TestPathID verifies path parameter resolution.
func TestPathID(t *testing.T) {
	r := httptest.NewRequest("GET", "/api/v1/operation/projects/12", nil)
	r.SetPathValue("id", "12")
	rec := httptest.NewRecorder()
	id, ok := pathID(rec, r, "id")
	if !ok || id != 12 {
		t.Fatalf("pathID=%d ok=%v, 期望 12", id, ok)
	}

	r.SetPathValue("id", "abc")
	rec = httptest.NewRecorder()
	if _, ok := pathID(rec, r, "id"); ok {
		t.Fatal("非法路径参数应返回失败")
	}
	if rec.Code != 400 {
		t.Fatalf("非法路径参数 HTTP 状态=%d, 期望 400", rec.Code)
	}
}

// TestRepoFilters 校验列表筛选条件装配。 | TestRepoFilters verifies list filter condition assembly.
func TestRepoFilters(t *testing.T) {
	q := url.Values{"status": {"RUNNING"}, "keyword": {"云"}, "manager_id": {"7"}, "org_id": {"9"}, "page": {"2"}}
	f := repoProjectFilter(q)
	if f.Status != "RUNNING" || f.Keyword != "云" || f.ManagerID != 7 || f.OrgID != 9 || f.Page.Page != 2 {
		t.Fatalf("项目筛选装配错误: %+v", f)
	}

	cf := repoContractFilter(url.Values{"contract_type": {"SALES"}, "owner_id": {"5"}, "status": {"APPROVED"}})
	if cf.ContractType != "SALES" || cf.OwnerID != 5 || cf.Status != "APPROVED" {
		t.Fatalf("合同筛选装配错误: %+v", cf)
	}
}
