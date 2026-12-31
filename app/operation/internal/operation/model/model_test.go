package model

import (
	"testing"

	"platform/pkg/decimals"
)

// TestCostCeiling 校验成本上限为预算的 120%。 | TestCostCeiling Check that cost ceiling is 120% of the budget.
func TestCostCeiling(t *testing.T) {
	budget := decimals.MustFromString("100000.00")
	got := CostCeiling(budget)
	if got.StringFixed(2) != "120000.00" {
		t.Fatalf("CostCeiling=%s, 期望 120000.00", got.StringFixed(2))
	}
}

// TestGrossProfit 校验毛利与毛利率口径。 | TestGrossProfit verifies the caliber of gross profit and gross profit margin.
func TestGrossProfit(t *testing.T) {
	budget := decimals.MustFromString("100000.00")
	actual := decimals.MustFromString("75000.00")
	if got := GrossProfit(budget, actual).StringFixed(2); got != "25000.00" {
		t.Fatalf("GrossProfit=%s, 期望 25000.00", got)
	}
	if got := PercentOf(decimals.MustFromString("25000.00"), budget).StringFixed(2); got != "25.00" {
		t.Fatalf("毛利率=%s, 期望 25.00", got)
	}
	// 分母为零时返回零，避免除零崩溃。 | Returns zero when denominator is zero to avoid division by zero crashes.
	if got := PercentOf(decimals.MustFromString("1"), decimals.Amount{}).StringFixed(2); got != "0.00" {
		t.Fatalf("分母为零时=%s, 期望 0.00", got)
	}
}

// TestProgressValid 校验进度值域 0~100。 | TestProgressValid Validate progress values between 0~100.
func TestProgressValid(t *testing.T) {
	cases := map[string]bool{
		"0":      true,
		"55.5":   true,
		"100":    true,
		"-1":     false,
		"100.01": false,
	}
	for raw, want := range cases {
		if got := ProgressValid(decimals.MustFromString(raw)); got != want {
			t.Fatalf("ProgressValid(%s)=%v, 期望 %v", raw, got, want)
		}
	}
}

// TestAchievement 校验达成率、差额与达标判定。 | TestAchievement Check achievement rate, difference, and compliance determination.
func TestAchievement(t *testing.T) {
	target := decimals.MustFromString("1000.0000")
	actual := decimals.MustFromString("1200.0000")
	rate, diff, achieved := Achievement(target, actual)
	if rate.StringFixed(2) != "120.00" {
		t.Fatalf("达成率=%s, 期望 120.00", rate.StringFixed(2))
	}
	if diff.StringFixed(4) != "200.0000" {
		t.Fatalf("差额=%s, 期望 200.0000", diff.StringFixed(4))
	}
	if !achieved {
		t.Fatal("实际大于目标应判定达标")
	}

	rate, diff, achieved = Achievement(target, decimals.MustFromString("800.0000"))
	if rate.StringFixed(2) != "80.00" || diff.StringFixed(4) != "-200.0000" || achieved {
		t.Fatalf("未达标场景计算错误: rate=%s diff=%s achieved=%v", rate.StringFixed(2), diff.StringFixed(4), achieved)
	}

	// 目标为零时不计算比率。 | When the target is zero, the ratio is not calculated.
	rate, _, _ = Achievement(decimals.Amount{}, decimals.MustFromString("10"))
	if !rate.IsZero() {
		t.Fatalf("目标为零时达成率=%s, 期望 0", rate.String())
	}
}

// TestUnreceivedAmount 校验未收款金额与负数保护。 | TestUnreceivedAmount Validate unreceived amount and negative protection.
func TestUnreceivedAmount(t *testing.T) {
	got := UnreceivedAmount(decimals.MustFromString("1000"), decimals.MustFromString("600"))
	if got.StringFixed(2) != "400.00" {
		t.Fatalf("未收款=%s, 期望 400.00", got.StringFixed(2))
	}
	if v := UnreceivedAmount(decimals.MustFromString("100"), decimals.MustFromString("300")); !v.IsZero() {
		t.Fatalf("超收时未收款=%s, 期望 0", v.String())
	}
}

// TestEditableContractStatus 校验合同可编辑状态。 | TestEditableContractStatus Validate editable contract status.
func TestEditableContractStatus(t *testing.T) {
	if !EditableContractStatus(ContractStatusDraft) || !EditableContractStatus(ContractStatusRejected) {
		t.Fatal("DRAFT/REJECTED 应可编辑")
	}
	for _, status := range []string{ContractStatusRunning, ContractStatusApproved, ContractStatusCanceled, ContractStatusCompleted} {
		if EditableContractStatus(status) {
			t.Fatalf("%s 不应可编辑", status)
		}
	}
}

// TestParseDate 校验日期解析与序列化。 | TestParseDate Check date parsing and serialization.
func TestParseDate(t *testing.T) {
	d, err := ParseDate("2026-12-24")
	if err != nil {
		t.Fatalf("ParseDate 报错: %v", err)
	}
	if d.String() != "2026-12-24" {
		t.Fatalf("日期=%s, 期望 2026-12-24", d.String())
	}
	if _, err := ParseDate("2026-13-01"); err == nil {
		t.Fatal("非法日期应报错")
	}

	raw, err := d.MarshalJSON()
	if err != nil || string(raw) != `"2026-12-24"` {
		t.Fatalf("MarshalJSON=%s err=%v", string(raw), err)
	}

	var zero Date
	raw, err = zero.MarshalJSON()
	if err != nil || string(raw) != "null" {
		t.Fatalf("零值序列化=%s err=%v", string(raw), err)
	}

	if err := zero.UnmarshalJSON([]byte("null")); err != nil {
		t.Fatalf("null 反序列化报错: %v", err)
	}
	if !zero.IsZero() {
		t.Fatal("null 反序列化应为零值")
	}
}

// TestLastDayOfMonth 校验月度期间右端点。 | TestLastDayOfMonth checks the right endpoint of the monthly period.
func TestLastDayOfMonth(t *testing.T) {
	if got := LastDayOfMonth(2026, 2).String(); got != "2026-02-28" {
		t.Fatalf("2026年2月最后一天=%s, 期望 2026-02-28", got)
	}
	if got := LastDayOfMonth(2024, 2).String(); got != "2024-02-29" {
		t.Fatalf("2024年2月最后一天=%s, 期望 2024-02-29", got)
	}
	if got := LastDayOfMonth(2026, 12).String(); got != "2026-12-31" {
		t.Fatalf("2026年12月最后一天=%s, 期望 2026-12-31", got)
	}
}
