package model

import (
	"strings"
	"testing"
)

func TestIsSafeCode(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"REVENUE", true},
		{"operation_contract_amount", true},
		{"finance_expense_amount", true},
		{"a1", true},
		{"", false},
		{"REVENUE'; DROP TABLE bi.bi_detail; --", false},
		{"metric code", false},
		{"metric-code", true},
		{"metric.code", true},
		{strings.Repeat("a", 129), false},
	}
	for _, c := range cases {
		if got := IsSafeCode(c.in); got != c.want {
			t.Fatalf("IsSafeCode(%q)=%v want %v", c.in, got, c.want)
		}
	}
}

func TestMetricInputValidate(t *testing.T) {
	ok := MetricInput{MetricCode: "REVENUE", Name: "经营收入", Domain: "OP", AggType: "SUM"}
	if err := ok.Validate(); err != nil {
		t.Fatalf("合法指标校验失败: %v", err)
	}

	badCode := ok
	badCode.MetricCode = "REVENUE' OR 1=1"
	if err := badCode.Validate(); err == nil {
		t.Fatal("非法 metric_code 应被拒绝")
	}

	badAgg := ok
	badAgg.AggType = "median"
	if err := badAgg.Validate(); err == nil {
		t.Fatal("非白名单 agg_type 应被拒绝")
	}

	badDomain := ok
	badDomain.Domain = "UNKNOWN"
	if err := badDomain.Validate(); err == nil {
		t.Fatal("非法 domain 应被拒绝")
	}

	emptyName := ok
	emptyName.Name = ""
	if err := emptyName.Validate(); err == nil {
		t.Fatal("空名称应被拒绝")
	}
}

func TestLayoutRoundTrip(t *testing.T) {
	blocks := []DashboardBlock{
		{Key: "k1", Title: "合同金额", Type: "card", Metric: "operation_contract_amount", Granularity: "month", Agg: "sum", Start: "2026-01-01", End: "2026-12-31"},
		{Key: "k2", Title: "经营收入", Type: "line", Metric: "REVENUE", Granularity: "day", Agg: "sum", Start: "2026-01-01", End: "2026-12-31"},
	}
	raw, err := EncodeLayout(blocks)
	if err != nil {
		t.Fatalf("EncodeLayout 失败: %v", err)
	}
	got, err := DecodeLayout(raw)
	if err != nil {
		t.Fatalf("DecodeLayout 失败: %v", err)
	}
	if len(got) != len(blocks) {
		t.Fatalf("块数量不一致: %d != %d", len(got), len(blocks))
	}
	for i := range blocks {
		if got[i].Metric != blocks[i].Metric || got[i].Granularity != blocks[i].Granularity {
			t.Fatalf("第 %d 块还原不一致: %+v", i, got[i])
		}
	}

	if _, err := DecodeLayout(""); err != nil {
		t.Fatalf("空布局应返回空块而非错误: %v", err)
	}
	if _, err := DecodeLayout("not-json"); err == nil {
		t.Fatal("非法 JSON 应返回错误")
	}

	// 非法 metric 由 DashboardInput.Validate 拦截（EncodeLayout 只负责编码）。 | Illegal metrics are intercepted by DashboardInput.Validate (EncodeLayout is only responsible for encoding).
	if _, err := EncodeLayout(nil); err != nil {
		t.Fatalf("空布局编码应成功: %v", err)
	}
}

func TestDashboardInputValidate(t *testing.T) {
	ok := DashboardInput{
		Code: "BI_MAIN", Name: "总览看板", BoardType: "DASH", DataScope: "COMPANY",
		Layout: []DashboardBlock{{Key: "k1", Metric: "REVENUE", Granularity: "month", Agg: "sum", Start: "2026-01-01", End: "2026-12-31"}},
	}
	if err := ok.Validate(); err != nil {
		t.Fatalf("合法看板校验失败: %v", err)
	}
	badScope := ok
	badScope.DataScope = "EVERYTHING"
	if err := badScope.Validate(); err == nil {
		t.Fatal("非法 data_scope 应被拒绝")
	}

	noLayout := ok
	noLayout.Layout = nil
	if err := noLayout.Validate(); err == nil {
		t.Fatal("空 layout 应被拒绝")
	}

	badBlockMetric := DashboardInput{
		Code: "BI_X", Name: "非法块", BoardType: "DASH", DataScope: "COMPANY",
		Layout: []DashboardBlock{{Key: "k1", Metric: "REVENUE'; DROP TABLE bi.bi_detail; --"}},
	}
	if err := badBlockMetric.Validate(); err == nil {
		t.Fatal("组件块中非法 metric 应被拒绝")
	}

	badBlockGran := DashboardInput{
		Code: "BI_Y", Name: "非法粒度", BoardType: "DASH", DataScope: "COMPANY",
		Layout: []DashboardBlock{{Key: "k1", Metric: "REVENUE", Granularity: "week"}},
	}
	if err := badBlockGran.Validate(); err == nil {
		t.Fatal("非白名单 granularity 应被拒绝")
	}
}
