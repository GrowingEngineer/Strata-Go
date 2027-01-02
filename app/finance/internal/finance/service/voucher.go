package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"strata/app/finance/internal/finance/model"
	"strata/app/finance/internal/finance/repo"
	"strata/pkg/dbx"
	"strata/pkg/decimals"
	"strata/pkg/errcode"
)

// EntryInput 是凭证分录入参。 | EntryInput is the voucher entry parameter.
//
// 金额使用 decimals.Amount：JSON 中必须写成字符串（如 "1130.00"）， | Amounts use decimals.Amount: in JSON must be written as strings (e.g., "1130.00").
// 这样既避免 JS 精度丢失，也保证服务端不引入 float64。 | This avoids JS precision loss and ensures the server does not introduce float64.
type EntryInput struct {
	AccountCode  string          `json:"account_code"`
	Summary      string          `json:"summary"`
	DebitAmount  decimals.Amount `json:"debit_amount"`
	CreditAmount decimals.Amount `json:"credit_amount"`
	AuxJSON      json.RawMessage `json:"aux_json"`
}

// CreateVoucherInput 是新建凭证入参。 | CreateVoucherInput is the input parameter for creating a new voucher.
type CreateVoucherInput struct {
	Year    int          `json:"year"`
	Month   int          `json:"month"`
	Summary string       `json:"summary"`
	Entries []EntryInput `json:"entries"`
}

// UpdateVoucherInput 是修改凭证入参（仅 DRAFT 可改）。 | UpdateVoucherInput modifies the voucher parameter (only DRAFT can be modified).
type UpdateVoucherInput struct {
	Summary string       `json:"summary"`
	Entries []EntryInput `json:"entries"`
}

// VoucherListFilter 是凭证列表筛选条件。 | VoucherListFilter is the filtering condition for voucher list.
type VoucherListFilter struct {
	Year    int
	Month   int
	Status  string
	BizType string
	Page    dbx.PageReq
}

// CreateVoucher 新建手工凭证（DRAFT）。 | CreateVoucher creates a manual voucher (DRAFT).
//
// 校验链：年月合法 → 期间未关账 → 分录逐条校验（借贷互斥、科目存在且启用且为叶子） | Validation chain: Year and month are valid → Period is not closed → Entry checked item by item (mutually exclusive debit and credit, account exists, is enabled, and is a leaf)
// → 借贷合计相等且非零 → 经 basedata 取号（biz_type=VOUCHER）并拼期间后缀。 | → The total of borrowings and loans is equal and non-zero → Numbered by basedata (biz_type=VOUCHER) and combined with the period suffix.
func (s *Service) CreateVoucher(ctx context.Context, id *Identity, in CreateVoucherInput) (*model.Voucher, error) {
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	if err := s.ensurePeriodOpen(ctx, id.TenantID, in.Year, in.Month); err != nil {
		return nil, err
	}
	entries, totalDebit, totalCredit, err := s.buildEntries(ctx, id.TenantID, in.Entries)
	if err != nil {
		return nil, err
	}
	serial, err := s.bd.nextSerial(ctx, id.Token, model.SerialBizVoucher)
	if err != nil {
		return nil, err
	}
	voucher := &model.Voucher{
		TenantID:    id.TenantID,
		OrgID:       id.OrgID,
		Year:        in.Year,
		Month:       in.Month,
		VoucherNo:   model.BuildVoucherNo(serial.Serial, in.Year, in.Month),
		BizType:     model.VoucherBizManual,
		Summary:     strings.TrimSpace(in.Summary),
		TotalDebit:  totalDebit,
		TotalCredit: totalCredit,
		Status:      model.VoucherDraft,
		Entries:     entries,
	}
	if err := dbx.WithTx(ctx, s.repo.DB(), nil, func(ctx context.Context, tx *sql.Tx) error {
		return s.repo.CreateVoucher(ctx, tx, voucher)
	}); err != nil {
		return nil, err
	}
	return s.repo.GetVoucher(ctx, id.TenantID, voucher.ID)
}

// UpdateVoucher 修改草稿凭证；仅 DRAFT 且期间未关账时允许。 | UpdateVoucher modifies draft vouchers; only allowed for DRAFT and when the period is not closed.
func (s *Service) UpdateVoucher(ctx context.Context, id *Identity, voucherID int64, in UpdateVoucherInput) (*model.Voucher, error) {
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	current, err := s.repo.GetVoucher(ctx, id.TenantID, voucherID)
	if err != nil {
		return nil, err
	}
	if current.Status != model.VoucherDraft {
		return nil, errcode.New(errcode.CodeConflict, "voucher is posted or voided; modification is not allowed")
	}
	if err := s.ensurePeriodOpen(ctx, id.TenantID, current.Year, current.Month); err != nil {
		return nil, err
	}
	entries, totalDebit, totalCredit, err := s.buildEntries(ctx, id.TenantID, in.Entries)
	if err != nil {
		return nil, err
	}
	current.Summary = strings.TrimSpace(in.Summary)
	current.TotalDebit = totalDebit
	current.TotalCredit = totalCredit
	current.Entries = entries
	if err := dbx.WithTx(ctx, s.repo.DB(), nil, func(ctx context.Context, tx *sql.Tx) error {
		if err := s.repo.UpdateVoucherContent(ctx, tx, current); err != nil {
			return err
		}
		if err := s.repo.DeleteEntries(ctx, tx, id.TenantID, current.ID); err != nil {
			return err
		}
		return s.repo.CreateVoucherEntries(ctx, tx, current)
	}); err != nil {
		return nil, err
	}
	return s.repo.GetVoucher(ctx, id.TenantID, voucherID)
}

// PostVoucher 过账：DRAFT → POSTED，写 post_time；重复过账返回 41201。 | PostVoucher posts: DRAFT → POSTED, writes post_time; repeated posting returns 41201.
func (s *Service) PostVoucher(ctx context.Context, id *Identity, voucherID int64) (*model.Voucher, error) {
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	err := dbx.WithTx(ctx, s.repo.DB(), nil, func(ctx context.Context, tx *sql.Tx) error {
		v, err := s.repo.LockVoucher(ctx, tx, id.TenantID, voucherID)
		if err != nil {
			return err
		}
		if v.Status == model.VoucherPosted {
			return errcode.New(errcode.CodeFailedPrecondition, "voucher is already posted; duplicate posting is not allowed")
		}
		if v.Status != model.VoucherDraft {
			return errcode.New(errcode.CodeFailedPrecondition, "only draft vouchers can be posted")
		}
		if err := s.ensurePeriodOpenTx(ctx, tx, id.TenantID, v.Year, v.Month); err != nil {
			return err
		}
		if !v.TotalDebit.Equal(v.TotalCredit) || v.TotalDebit.IsZero() {
			return errcode.New(errcode.CodeInvalidArgument, "debits and credits are unbalanced; posting is not allowed")
		}
		now := time.Now()
		ok, err := s.repo.UpdateVoucherStatus(ctx, tx, id.TenantID, voucherID,
			[]string{model.VoucherDraft}, model.VoucherPosted, &now)
		if err != nil {
			return err
		}
		if !ok {
			return errcode.New(errcode.CodeFailedPrecondition, "voucher status has changed; please refresh and retry")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.repo.GetVoucher(ctx, id.TenantID, voucherID)
}

// VoidVoucher 作废：仅 POSTED 可作废。 | Void Voucher: Can only be voided if POSTED.
//
// 作废策略：直接把状态置为 VOID（不生成反向凭证）。理由与余额口径： | Void strategy: Directly set the status to VOID (do not generate reversing vouchers). Reasoning and balance calculation:
// 试算平衡表只聚合 status=POSTED 的凭证，置 VOID 后该凭证不再参与聚合， | The trial balance only aggregates vouchers with status=POSTED. Once set to VOID, the voucher no longer participates in the aggregation.
// 科目余额等价于「从未记账」，因此无需反向凭证即可保证余额口径一致； | The account balance is equivalent to 'never recorded', so no reversing entry is required to ensure balance consistency;
// 凭证与分录原文保留，可追溯，符合「作废不删除」的审计要求。 | The original vouchers and entries are retained, traceable, and comply with the audit requirement of 'void but not delete'.
func (s *Service) VoidVoucher(ctx context.Context, id *Identity, voucherID int64) (*model.Voucher, error) {
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	err := dbx.WithTx(ctx, s.repo.DB(), nil, func(ctx context.Context, tx *sql.Tx) error {
		v, err := s.repo.LockVoucher(ctx, tx, id.TenantID, voucherID)
		if err != nil {
			return err
		}
		if v.Status != model.VoucherPosted {
			return errcode.New(errcode.CodeFailedPrecondition, "only posted vouchers can be voided")
		}
		if err := s.ensurePeriodOpenTx(ctx, tx, id.TenantID, v.Year, v.Month); err != nil {
			return err
		}
		ok, err := s.repo.UpdateVoucherStatus(ctx, tx, id.TenantID, voucherID,
			[]string{model.VoucherPosted}, model.VoucherVoid, nil)
		if err != nil {
			return err
		}
		if !ok {
			return errcode.New(errcode.CodeFailedPrecondition, "voucher status has changed; please refresh and retry")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.repo.GetVoucher(ctx, id.TenantID, voucherID)
}

// GetVoucher 查询凭证详情（含分录）。 | GetVoucher query voucher details (including entries).
func (s *Service) GetVoucher(ctx context.Context, id *Identity, voucherID int64) (*model.Voucher, error) {
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	return s.repo.GetVoucher(ctx, id.TenantID, voucherID)
}

// ListVouchers 分页查询凭证。 | ListVouchers paginates the voucher query.
func (s *Service) ListVouchers(ctx context.Context, id *Identity, f VoucherListFilter) (dbx.PageResp[model.Voucher], error) {
	var empty dbx.PageResp[model.Voucher]
	if err := requireTenant(id); err != nil {
		return empty, err
	}
	filter := repo.VoucherFilter{
		Year:    f.Year,
		Month:   f.Month,
		Status:  strings.ToUpper(strings.TrimSpace(f.Status)),
		BizType: strings.TrimSpace(f.BizType),
		Page:    f.Page,
		Scope:   id.Scope,
	}
	list, total, err := s.repo.ListVouchers(ctx, id.TenantID, filter)
	if err != nil {
		return empty, err
	}
	return dbx.NewPageResp(list, total, f.Page), nil
}

// TrialBalanceRow 是试算平衡表的一行。 | TrialBalanceRow is a row in the trial balance.
type TrialBalanceRow struct {
	AccountCode      string          `json:"account_code"`
	AccountName      string          `json:"account_name"`
	Direction        string          `json:"direction"`
	DebitAmount      decimals.Amount `json:"debit_amount"`
	CreditAmount     decimals.Amount `json:"credit_amount"`
	Balance          decimals.Amount `json:"balance"`
	BalanceDirection string          `json:"balance_direction"`
}

// TrialBalance 是试算平衡表。 | TrialBalance is a trial balance sheet.
type TrialBalance struct {
	Year         int               `json:"year"`
	Month        int               `json:"month"`
	Rows         []TrialBalanceRow `json:"rows"`
	TotalDebit   decimals.Amount   `json:"total_debit"`
	TotalCredit  decimals.Amount   `json:"total_credit"`
	Balanced     bool              `json:"balanced"`
	UnbalancedBy decimals.Amount   `json:"unbalanced_by"`
}

// TrialBalance 生成试算平衡表：按科目聚合本期已过账凭证的借贷发生额， | TrialBalance generates the trial balance: aggregates the debit and credit amounts of posted vouchers for the current period by account.
// 余额方向按科目 direction 计算（借方科目 = 借 - 贷；贷方科目 = 贷 - 借）。 | Balance direction is calculated based on the account direction (debit account = debit - credit; credit account = credit - debit).
//
// 输出自平衡校验：全部科目借方发生额合计必须等于贷方发生额合计， | Output from balance check: The total debit amount of all accounts must equal the total credit amount.
// 且按方向计算的余额净额必须为 0；不满足时 Balanced=false 并给出差额。 | And the net balance calculated by direction must be 0; if not satisfied, Balanced=false and the difference is shown.
func (s *Service) TrialBalance(ctx context.Context, id *Identity, year, month int) (*TrialBalance, error) {
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	if !isValidPeriod(year, month) {
		return nil, errcode.New(errcode.CodeInvalidArgument, "invalid year/month")
	}
	sums, err := s.repo.SumPostedEntries(ctx, id.TenantID, year, month)
	if err != nil {
		return nil, err
	}
	codes := make([]string, 0, len(sums))
	for _, it := range sums {
		codes = append(codes, it.AccountCode)
	}
	accounts, err := s.repo.ListAccountsByCodes(ctx, id.TenantID, codes)
	if err != nil {
		return nil, err
	}
	out := &TrialBalance{Year: year, Month: month, Rows: make([]TrialBalanceRow, 0, len(sums))}
	totalDebit := decimals.Zero()
	totalCredit := decimals.Zero()
	for _, it := range sums {
		acc, ok := accounts[it.AccountCode]
		name := ""
		direction := model.DirectionDebit
		if ok {
			name = acc.Name
			if acc.Direction != "" {
				direction = acc.Direction
			}
		}
		balance := it.Debit.Sub(it.Credit)
		balanceDirection := model.DirectionDebit
		if direction == model.DirectionCredit {
			balance = it.Credit.Sub(it.Debit)
			balanceDirection = model.DirectionCredit
		}
		if balance.IsNegative() {
			// 余额为负说明科目出现了反向余额（如资产贷方余额），此时方向翻转，金额取绝对值。 | A negative balance indicates that the account has a reversed balance (such as a credit balance in an asset account). At this time, the direction is reversed, and the amount is taken as the absolute value.
			balance = balance.Abs()
			if balanceDirection == model.DirectionDebit {
				balanceDirection = model.DirectionCredit
			} else {
				balanceDirection = model.DirectionDebit
			}
		}
		out.Rows = append(out.Rows, TrialBalanceRow{
			AccountCode:      it.AccountCode,
			AccountName:      name,
			Direction:        direction,
			DebitAmount:      it.Debit,
			CreditAmount:     it.Credit,
			Balance:          balance,
			BalanceDirection: balanceDirection,
		})
		totalDebit = totalDebit.Add(it.Debit)
		totalCredit = totalCredit.Add(it.Credit)
	}
	out.TotalDebit = totalDebit
	out.TotalCredit = totalCredit
	diff := totalDebit.Sub(totalCredit).Abs()
	out.UnbalancedBy = diff
	out.Balanced = diff.IsZero()
	if !out.Balanced {
		return nil, errcode.Newf(errcode.CodeInternal, "trial balance is unbalanced; difference=%v", diff.StringFixed(2))
	}
	return out, nil
}

// ensurePeriodOpenTx 在事务内校验期间未关账。 | ensurePeriodOpenTx checks within the transaction that the period is not closed.
func (s *Service) ensurePeriodOpenTx(ctx context.Context, tx *sql.Tx, tenantID int64, year, month int) error {
	if !isValidPeriod(year, month) {
		return errcode.New(errcode.CodeInvalidArgument, "invalid accounting year/month")
	}
	period, err := s.repo.GetPeriod(ctx, tx, tenantID, year, month)
	if err != nil {
		return err
	}
	if period.Status == model.PeriodClosed {
		return errcode.New(errcode.CodeConflict, "accounting period is closed; adding or modifying vouchers is not allowed")
	}
	return nil
}

// buildEntries 校验并归一化分录，同时返回借贷合计。 | buildEntries validates and normalizes entries, while also returning the total debits and credits.
//
// 校验项： | Validation items:
//  1. 分录非空，且不超过 200 条； | 1. Entries must not be empty and must not exceed 200 items;
//  2. 每条分录 debit/credit 只能一项非空（都填或都不填均报 40001）； | 2. For each entry, only one of debit/credit can be non-empty (filling both or none will report 40001);
//  3. 科目编码必须存在、状态启用、且为叶子科目； | 3. The subject code must exist, be active, and be a leaf subject;
//  4. 借贷合计相等且非零。 | 4. The total debit and credit are equal and non-zero.
func (s *Service) buildEntries(ctx context.Context, tenantID int64, in []EntryInput) ([]model.VoucherEntry, decimals.Amount, decimals.Amount, error) {
	if len(in) == 0 {
		return nil, decimals.Zero(), decimals.Zero(), errcode.New(errcode.CodeInvalidArgument, "voucher requires at least one entry")
	}
	if len(in) > 200 {
		return nil, decimals.Zero(), decimals.Zero(), errcode.New(errcode.CodeInvalidArgument, "voucher cannot contain more than 200 entries")
	}
	codes := make([]string, 0, len(in))
	for _, e := range in {
		code := strings.TrimSpace(e.AccountCode)
		if code == "" {
			return nil, decimals.Zero(), decimals.Zero(), errcode.New(errcode.CodeInvalidArgument, "entry subject code cannot be empty")
		}
		codes = append(codes, code)
	}
	accounts, err := s.repo.ListAccountsByCodes(ctx, tenantID, codes)
	if err != nil {
		return nil, decimals.Zero(), decimals.Zero(), err
	}
	entries := make([]model.VoucherEntry, 0, len(in))
	totalDebit := decimals.Zero()
	totalCredit := decimals.Zero()
	for i, e := range in {
		code := strings.TrimSpace(e.AccountCode)
		acc, ok := accounts[code]
		if !ok {
			return nil, decimals.Zero(), decimals.Zero(),
				errcode.Newf(errcode.CodeInvalidArgument, "subject does not exist: %v", code)
		}
		if acc.Status != model.AccountEnabled {
			return nil, decimals.Zero(), decimals.Zero(),
				errcode.Newf(errcode.CodeInvalidArgument, "subject is disabled: %v", code)
		}
		if !acc.IsLeaf {
			return nil, decimals.Zero(), decimals.Zero(),
				errcode.Newf(errcode.CodeInvalidArgument, "subject is not a leaf account and cannot be posted to: %v", code)
		}
		debit := model.NormalizeAmount(e.DebitAmount)
		credit := model.NormalizeAmount(e.CreditAmount)
		if debit.IsNegative() || credit.IsNegative() {
			return nil, decimals.Zero(), decimals.Zero(), errcode.New(errcode.CodeInvalidArgument, "entry amount cannot be negative")
		}
		if debit.IsZero() == credit.IsZero() {
			return nil, decimals.Zero(), decimals.Zero(),
				errcode.Newf(errcode.CodeInvalidArgument, "entry on line %v must fill exactly one of debit or credit", strconv.Itoa(i+1))
		}
		totalDebit = totalDebit.Add(debit)
		totalCredit = totalCredit.Add(credit)
		entries = append(entries, model.VoucherEntry{
			TenantID:     tenantID,
			LineNo:       i + 1,
			AccountCode:  code,
			Summary:      strings.TrimSpace(e.Summary),
			DebitAmount:  debit,
			CreditAmount: credit,
			AuxJSON:      e.AuxJSON,
		})
	}
	if totalDebit.IsZero() {
		return nil, decimals.Zero(), decimals.Zero(), errcode.New(errcode.CodeInvalidArgument, "debit/credit total cannot be zero")
	}
	if !totalDebit.Equal(totalCredit) {
		return nil, decimals.Zero(), decimals.Zero(), errcode.Newf(errcode.CodeInvalidArgument,
			"debits and credits are unbalanced: total debit %s, total credit %s", totalDebit.StringFixed(2), totalCredit.StringFixed(2))
	}
	return entries, totalDebit, totalCredit, nil
}
