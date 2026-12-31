package model

import (
	"encoding/json"
	"testing"

	"platform/pkg/decimals"
)

// sumEntries 汇总分录借贷合计，模拟 service 的平衡校验口径。 | sumEntries Summarize debit and credit totals of entries, simulating the balancing check of the service.
func sumEntries(entries []VoucherEntry) (decimals.Amount, decimals.Amount) {
	debit, credit := decimals.Zero(), decimals.Zero()
	for _, e := range entries {
		debit = debit.Add(e.DebitAmount)
		credit = credit.Add(e.CreditAmount)
	}
	return debit, credit
}

// TestAvailable 覆盖预算四态：未使用、已占用、已冻结、超额。 | TestAvailable Override the four states of budget: unused, occupied, frozen, overused.
func TestAvailable(t *testing.T) {
	cases := []struct {
		name   string
		total  string
		used   string
		frozen string
		want   string
	}{
		{"全新预算", "10000.00", "0", "0", "10000"},
		{"已使用", "10000.00", "3000.00", "0", "7000"},
		{"已冻结", "10000.00", "0", "2500.50", "7499.5"},
		{"使用加冻结", "10000.00", "3000.00", "2500.50", "4499.5"},
		{"超额为负", "1000.00", "800.00", "500.00", "-300"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Available(
				decimals.MustFromString(tc.total),
				decimals.MustFromString(tc.used),
				decimals.MustFromString(tc.frozen),
			)
			want := decimals.MustFromString(tc.want)
			if !got.Equal(want) {
				t.Fatalf("Available() = %s, want %s", got.String(), want.String())
			}
		})
	}
}

// TestBudgetAvailable 校验 Budget 快捷方法与管理口径一致。 | TestBudgetAvailable validates that the Budget quick method is consistent with management standards.
func TestBudgetAvailable(t *testing.T) {
	b := &Budget{
		TotalAmount:  decimals.MustFromString("5000"),
		UsedAmount:   decimals.MustFromString("1200"),
		FrozenAmount: decimals.MustFromString("300"),
	}
	if got := b.Available(); !got.Equal(decimals.MustFromString("3500")) {
		t.Fatalf("Budget.Available() = %s, want 3500", got.String())
	}
}

// TestNormalizeAmount 校验金额归一到分（2 位小数）。 | TestNormalizeAmount validates amounts normalized to cents (2 decimal places).
func TestNormalizeAmount(t *testing.T) {
	cases := map[string]string{
		"0":         "0",
		"12.345":    "12.35",
		"12.344":    "12.34",
		"0.005":     "0.01",
		"100":       "100",
		"99.999999": "100",
	}
	for in, want := range cases {
		got := NormalizeAmount(decimals.MustFromString(in))
		if !got.Equal(decimals.MustFromString(want)) {
			t.Fatalf("NormalizeAmount(%s) = %s, want %s", in, got.String(), want)
		}
	}
}

// TestExpenseAccount 校验费用科目映射：明细优先、单据兜底、未知落默认。 | TestExpenseAccount Validate expense account mapping: detail first, voucher fallback, unknowns fall to default.
func TestExpenseAccount(t *testing.T) {
	cases := []struct {
		name        string
		feeType     string
		expenseType string
		want        string
	}{
		{"差旅", "TRAVEL", "DAILY", "660201"},
		{"招待去空格小写", " entertain ", "", "660204"},
		{"明细为空用单据类型", "", "PURCHASE", "140301"},
		{"未知类型落兜底", "UNKNOWN", "UNKNOWN", AccountDefaultExpense},
		{"全空落兜底", "", "", AccountDefaultExpense},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ExpenseAccount(tc.feeType, tc.expenseType); got != tc.want {
				t.Fatalf("ExpenseAccount(%q,%q) = %s, want %s", tc.feeType, tc.expenseType, got, tc.want)
			}
		})
	}
}

// TestBuildVoucherNo 校验凭证号形如 <serial>-YYYYMM。 | TestBuildVoucherNo Validate voucher number format <serial>-YYYYMM.
func TestBuildVoucherNo(t *testing.T) {
	if got := BuildVoucherNo(" VO20261224-000001 ", 2026, 7); got != "VO20261224-000001-202607" {
		t.Fatalf("BuildVoucherNo() = %s", got)
	}
	if got := BuildVoucherNo("S1", 2026, 12); got != "S1-202612" {
		t.Fatalf("BuildVoucherNo() = %s", got)
	}
}

// TestVoucherEntriesBalanced 校验借贷合计平衡判定（借方合计等于贷方合计且非零）。 | TestVoucherEntriesBalanced validates debit and credit balance (total debit equals total credit and non-zero).
func TestVoucherEntriesBalanced(t *testing.T) {
	balanced := []VoucherEntry{
		{AccountCode: "660201", DebitAmount: decimals.MustFromString("800.00")},
		{AccountCode: "222101", DebitAmount: decimals.MustFromString("72.00")},
		{AccountCode: "100201", CreditAmount: decimals.MustFromString("872.00")},
	}
	debit, credit := sumEntries(balanced)
	if !debit.Equal(credit) {
		t.Fatalf("分录应平衡: debit=%s credit=%s", debit.String(), credit.String())
	}
	if debit.IsZero() {
		t.Fatal("平衡分录合计不应为零")
	}

	unbalanced := []VoucherEntry{
		{AccountCode: "660201", DebitAmount: decimals.MustFromString("800.00")},
		{AccountCode: "100201", CreditAmount: decimals.MustFromString("799.99")},
	}
	debit, credit = sumEntries(unbalanced)
	if debit.Equal(credit) {
		t.Fatalf("分录不应平衡: debit=%s credit=%s", debit.String(), credit.String())
	}
}

// TestAmountJSONRoundTrip 校验金额 JSON 口径：输出字符串、输入只接受字符串或 null。 | TestAmountJSONRoundTrip validates the amount JSON standard: output as string, input accepts only string or null.
func TestAmountJSONRoundTrip(t *testing.T) {
	type payload struct {
		Amount decimals.Amount `json:"amount"`
	}
	raw, err := json.Marshal(payload{Amount: decimals.MustFromString("1234.50")})
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}
	if string(raw) != `{"amount":"1234.5"}` {
		t.Fatalf("金额必须以字符串输出，得到 %s", string(raw))
	}

	var back payload
	if err := json.Unmarshal([]byte(`{"amount":"1234.50"}`), &back); err != nil {
		t.Fatalf("反序列化字符串金额失败: %v", err)
	}
	if !back.Amount.Equal(decimals.MustFromString("1234.5")) {
		t.Fatalf("金额等值比较失败: %s", back.Amount.String())
	}

	if err := json.Unmarshal([]byte(`{"amount":1234.5}`), &back); err == nil {
		t.Fatal("金额为 JSON 数字时应报错")
	}
	if err := json.Unmarshal([]byte(`{"amount":null}`), &back); err != nil {
		t.Fatalf("金额为 null 应允许: %v", err)
	}
	if !back.Amount.IsZero() {
		t.Fatalf("null 金额应为零值，得到 %s", back.Amount.String())
	}
}

// TestAmountCompareEquivalence 校验不同精度表示的金额判等（12.5 与 12.50 等值）。 | TestAmountCompareEquivalence Validate equality of amounts with different precision (12.5 and 12.50 are equivalent).
func TestAmountCompareEquivalence(t *testing.T) {
	a := decimals.MustFromString("12.50")
	b := decimals.MustFromString("12.5")
	if !a.Equal(b) {
		t.Fatalf("%s 与 %s 应判等", a.String(), b.String())
	}
	if a.Cmp(b) != 0 {
		t.Fatal("Cmp 应返回 0")
	}
	if decimals.MustFromString("12.51").Cmp(a) <= 0 {
		t.Fatal("12.51 应大于 12.50")
	}
}
