package model

import "testing"

func TestIsAllowedTable(t *testing.T) {
	allowed := []string{
		"biz_finance.fin_expense",
		"biz_finance.fin_payment",
		"biz_operation.op_contract",
		"biz_operation.op_biz_data",
	}
	for _, name := range allowed {
		if !IsAllowedTable(name) {
			t.Fatalf("白名单表被拒绝: %s", name)
		}
	}
	denied := []string{
		"mysql.user",
		"biz_finance.fin_expense; DROP TABLE x",
		"platform_iam.iam_user",
		"",
		"biz_finance.fin_expense ",
	}
	for _, name := range denied {
		if IsAllowedTable(name) {
			t.Fatalf("非白名单表被放行: %q", name)
		}
	}
}

func TestJobInputValidate(t *testing.T) {
	ok := JobInput{
		JobCode:      "custom.contract_amount",
		Name:         "合同金额",
		SourceTable:  "biz_operation.op_contract",
		MetricColumn: "",
		MetricCode:   "operation_contract_amount",
		ValueColumn:  "amount",
		DateColumn:   "create_time",
		Domain:       "OP",
	}
	if err := ok.Validate(); err != nil {
		t.Fatalf("合法任务定义校验失败: %v", err)
	}

	badTable := ok
	badTable.SourceTable = "mysql.user"
	if err := badTable.Validate(); err == nil {
		t.Fatal("非白名单源表应被拒绝")
	}

	badColumn := ok
	badColumn.ValueColumn = "amount) FROM x; DROP TABLE y; --"
	if err := badColumn.Validate(); err == nil {
		t.Fatal("非法列名应被拒绝")
	}

	badCode := ok
	badCode.MetricCode = "金额'; --"
	if err := badCode.Validate(); err == nil {
		t.Fatal("非法 metric_code 应被拒绝")
	}

	badDomain := ok
	badDomain.Domain = "OTHER"
	if err := badDomain.Validate(); err == nil {
		t.Fatal("非法 domain 应被拒绝")
	}

	noMetric := ok
	noMetric.MetricCode = ""
	if err := noMetric.Validate(); err == nil {
		t.Fatal("metric_code 与 metric_column 同时为空应被拒绝")
	}

	passthrough := ok
	passthrough.MetricCode = ""
	passthrough.MetricColumn = "metric_code"
	if err := passthrough.Validate(); err != nil {
		t.Fatalf("透传 metric_column 的任务定义应合法: %v", err)
	}
}

func TestBuiltinJobs(t *testing.T) {
	jobs := BuiltinJobs()
	if len(jobs) != 4 {
		t.Fatalf("内置任务数量应为 4，实际 %d", len(jobs))
	}
	want := map[string]string{
		"finance.expense":    "finance_expense_amount",
		"finance.payment":    "finance_payment_amount",
		"operation.contract": "operation_contract_amount",
		"operation.bizdata":  "",
	}
	for _, job := range jobs {
		if err := job.Validate(); err != nil {
			t.Fatalf("内置任务 %s 定义不合法: %v", job.JobCode, err)
		}
		if !IsAllowedTable(job.SourceTable) {
			t.Fatalf("内置任务 %s 源表不在白名单: %s", job.JobCode, job.SourceTable)
		}
		expect, exists := want[job.JobCode]
		if !exists {
			t.Fatalf("出现未预期的内置任务: %s", job.JobCode)
		}
		if job.MetricCode != expect {
			t.Fatalf("内置任务 %s 的 metric_code 应为 %q，实际 %q", job.JobCode, expect, job.MetricCode)
		}
	}
}

func TestNormalizeAmount(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"1200.00", "1200.00"},
		{" 1200.5 ", "1200.5"},
		{"1,234.56", "1234.56"},
		{"", "0"},
		{"   ", "0"},
	}
	for _, c := range cases {
		if got := NormalizeAmount(c.in); got != c.want {
			t.Fatalf("NormalizeAmount(%q)=%q want %q", c.in, got, c.want)
		}
	}
}

func TestParseBizDate(t *testing.T) {
	if _, err := ParseBizDate(""); err == nil {
		t.Fatal("空业务日期应报错")
	}
	got, err := ParseBizDate("2026-03-10")
	if err != nil {
		t.Fatalf("解析业务日期失败: %v", err)
	}
	if got.Format("2006-01-02") != "2026-03-10" {
		t.Fatalf("业务日期解析结果错误: %s", got.Format("2006-01-02"))
	}
}
