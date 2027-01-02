package service

import (
	"context"

	"strata/app/finance/internal/finance/model"
	"strata/app/finance/internal/finance/repo"
	"strata/pkg/dbx"
	"strata/pkg/decimals"
	"strata/pkg/errcode"
)

// AccountBalanceRow 是科目余额表的一行。 | AccountBalanceRow is a row in the account balance sheet.
//
// 口径：余额一律按科目方向展示；净额内部以「借-贷」表示， | Standard: balances are always displayed according to account direction; net amounts internally represented as "debit - credit".
// 借方科目期末余额 = 期初 + 本期借 - 本期贷，贷方科目期末余额 = 期初 + 本期贷 - 本期借。 | Ending balance of debit account = beginning balance + debit this period - credit this period; ending balance of credit account = beginning balance + credit this period - debit this period.
type AccountBalanceRow struct {
	AccountCode      string          `json:"account_code"`
	AccountName      string          `json:"account_name"`
	Direction        string          `json:"direction"`
	OpeningBalance   decimals.Amount `json:"opening_balance"`
	DebitAmount      decimals.Amount `json:"debit_amount"`
	CreditAmount     decimals.Amount `json:"credit_amount"`
	ClosingBalance   decimals.Amount `json:"closing_balance"`
	BalanceDirection string          `json:"balance_direction"`
}

// TrialBalanceReport 是含期初余额的试算平衡表。 | TrialBalanceReport is a trial balance that includes the beginning balances.
type TrialBalanceReport struct {
	Year               int                 `json:"year"`
	Month              int                 `json:"month"`
	Rows               []AccountBalanceRow `json:"rows"`
	TotalOpeningDebit  decimals.Amount     `json:"total_opening_debit"`
	TotalOpeningCredit decimals.Amount     `json:"total_opening_credit"`
	TotalDebit         decimals.Amount     `json:"total_debit"`
	TotalCredit        decimals.Amount     `json:"total_credit"`
	TotalClosingDebit  decimals.Amount     `json:"total_closing_debit"`
	TotalClosingCredit decimals.Amount     `json:"total_closing_credit"`
	Balanced           bool                `json:"balanced"`
	UnbalancedBy       decimals.Amount     `json:"unbalanced_by"`
}

// TrialBalanceReport 生成含期初余额的科目余额试算平衡表。 | TrialBalanceReport generates a trial balance sheet of accounts including the beginning balance.
// 期初余额取同年度 1 月至上月已过账分录累计，本期发生额取本月已过账分录。 | Beginning balance is the cumulative posted entries from January to last month of the same year; current period activity is the posted entries for this month.
func (s *Service) TrialBalanceReport(ctx context.Context, id *Identity, year, month int) (*TrialBalanceReport, error) {
	if !isValidPeriod(year, month) {
		return nil, errcode.New(errcode.CodeInvalidArgument, "invalid year/month")
	}
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	// 期初净额：1..month-1 月累计的「借-贷」。 | Beginning net amount: cumulative "debit - credit" from months 1..month-1.
	opening := make(map[string]decimals.Amount, 16)
	for m := 1; m < month; m++ {
		sums, err := s.repo.SumPostedEntries(ctx, id.TenantID, year, m)
		if err != nil {
			return nil, err
		}
		for _, it := range sums {
			opening[it.AccountCode] = opening[it.AccountCode].Add(it.Debit).Sub(it.Credit)
		}
	}
	current, err := s.repo.SumPostedEntries(ctx, id.TenantID, year, month)
	if err != nil {
		return nil, err
	}
	codes := make([]string, 0, len(current)+len(opening))
	seen := make(map[string]bool, len(current)+len(opening))
	for code := range opening {
		if !seen[code] {
			seen[code] = true
			codes = append(codes, code)
		}
	}
	for _, it := range current {
		if !seen[it.AccountCode] {
			seen[it.AccountCode] = true
			codes = append(codes, it.AccountCode)
		}
	}
	accounts, err := s.repo.ListAccountsByCodes(ctx, id.TenantID, codes)
	if err != nil {
		return nil, err
	}

	report := &TrialBalanceReport{Year: year, Month: month, Rows: make([]AccountBalanceRow, 0, len(codes))}
	totalOpeningDebit := decimals.Zero()
	totalOpeningCredit := decimals.Zero()
	totalDebit := decimals.Zero()
	totalCredit := decimals.Zero()
	totalClosingDebit := decimals.Zero()
	totalClosingCredit := decimals.Zero()
	debitOf := make(map[string]decimals.Amount, len(current))
	creditOf := make(map[string]decimals.Amount, len(current))
	for _, it := range current {
		debitOf[it.AccountCode] = it.Debit
		creditOf[it.AccountCode] = it.Credit
		totalDebit = totalDebit.Add(it.Debit)
		totalCredit = totalCredit.Add(it.Credit)
	}

	for _, code := range codes {
		acc, ok := accounts[code]
		name := ""
		direction := model.DirectionDebit
		if ok {
			name = acc.Name
			if acc.Direction != "" {
				direction = acc.Direction
			}
		}
		debit := debitOf[code]
		credit := creditOf[code]
		openingNet := opening[code]
		closingNet := openingNet.Add(debit).Sub(credit)

		openingAmount, openingDirection := presentByDirection(openingNet, direction)
		closingAmount, closingDirection := presentByDirection(closingNet, direction)
		if openingDirection == model.DirectionDebit {
			totalOpeningDebit = totalOpeningDebit.Add(openingAmount)
		} else {
			totalOpeningCredit = totalOpeningCredit.Add(openingAmount)
		}
		if closingDirection == model.DirectionDebit {
			totalClosingDebit = totalClosingDebit.Add(closingAmount)
		} else {
			totalClosingCredit = totalClosingCredit.Add(closingAmount)
		}

		report.Rows = append(report.Rows, AccountBalanceRow{
			AccountCode:      code,
			AccountName:      name,
			Direction:        direction,
			OpeningBalance:   openingAmount,
			DebitAmount:      debit,
			CreditAmount:     credit,
			ClosingBalance:   closingAmount,
			BalanceDirection: closingDirection,
		})
	}

	report.TotalOpeningDebit = totalOpeningDebit
	report.TotalOpeningCredit = totalOpeningCredit
	report.TotalDebit = totalDebit
	report.TotalCredit = totalCredit
	report.TotalClosingDebit = totalClosingDebit
	report.TotalClosingCredit = totalClosingCredit

	periodDiff := totalDebit.Sub(totalCredit).Abs()
	closingDiff := totalClosingDebit.Sub(totalClosingCredit).Abs()
	openingDiff := totalOpeningDebit.Sub(totalOpeningCredit).Abs()
	diff := periodDiff
	if closingDiff.Cmp(diff) > 0 {
		diff = closingDiff
	}
	if openingDiff.Cmp(diff) > 0 {
		diff = openingDiff
	}
	report.UnbalancedBy = diff
	report.Balanced = diff.IsZero()
	if !report.Balanced {
		return nil, errcode.Newf(errcode.CodeInternal, "trial balance is unbalanced; difference=%v", diff.StringFixed(2))
	}
	return report, nil
}

// presentByDirection 按科目方向把「借-贷」净额转换为「金额 + 方向」。 | presentByDirection converts the 'debit-credit' net amount into 'amount direction' according to the subject direction.
// 净额与科目方向同向时直接取绝对值，反向时翻转方向。 | If the net amount is in the same direction as the account, the absolute value is taken directly; if reversed, the direction is flipped.
func presentByDirection(net decimals.Amount, direction string) (decimals.Amount, string) {
	var amount decimals.Amount
	natural := model.DirectionDebit
	if direction == model.DirectionCredit {
		amount = net.Neg()
		natural = model.DirectionCredit
	} else {
		amount = net
	}
	if amount.IsNegative() {
		amount = amount.Abs()
		if natural == model.DirectionDebit {
			return amount, model.DirectionCredit
		}
		return amount, model.DirectionDebit
	}
	return amount, natural
}

// SumBudgetExecs 汇总某预算在给定期间的冻结、释放与消耗金额，供报表核对使用。 | SumBudgetExecs summarizes frozen, released, and consumed amounts of a budget within a given period, for report verification.
func (s *Service) SumBudgetExecs(ctx context.Context, id *Identity, budgetID int64) (map[string]decimals.Amount, error) {
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	if _, err := s.repo.GetBudget(ctx, id.TenantID, budgetID); err != nil {
		return nil, err
	}
	out := map[string]decimals.Amount{
		model.ExecFreeze:  decimals.Zero(),
		model.ExecRelease: decimals.Zero(),
		model.ExecConsume: decimals.Zero(),
	}
	page := dbx.PageReq{Page: 1, PageSize: 200}
	loaded := 0
	for {
		list, total, err := s.repo.ListExecs(ctx, id.TenantID, budgetID, page)
		if err != nil {
			return nil, err
		}
		for _, exec := range list {
			prev, ok := out[exec.ExecType]
			if !ok {
				prev = decimals.Zero()
			}
			out[exec.ExecType] = prev.Add(exec.Amount)
		}
		loaded += len(list)
		if len(list) == 0 || int64(loaded) >= total {
			break
		}
		page.Page++
	}
	return out, nil
}

// accountSumsByCode 便于测试断言：把 repo.AccountSum 转为按科目编码索引。 | accountSumsByCode is convenient for test assertions: converts repo.AccountSum indexed by account code.
func accountSumsByCode(sums []repo.AccountSum) map[string]repo.AccountSum {
	out := make(map[string]repo.AccountSum, len(sums))
	for _, it := range sums {
		out[it.AccountCode] = it
	}
	return out
}
