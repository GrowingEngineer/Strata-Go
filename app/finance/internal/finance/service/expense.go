package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"strata/app/finance/internal/finance/model"
	"strata/app/finance/internal/finance/repo"
	"strata/pkg/dbx"
	"strata/pkg/decimals"
	"strata/pkg/errcode"
	"strata/pkg/idgen"
)

// ExpenseItemInput 是报销明细分录入参。 | ExpenseItemInput is the input parameter for reimbursement detail entries.
//
// 金额一律使用 decimals.Amount，JSON 中必须写成字符串（如 "1200.00"）。 | Amount must always be written as a string in JSON (e.g., "1200.00"). Amount must be written as a string in JSON.
type ExpenseItemInput struct {
	FeeType   string          `json:"fee_type"`
	Amount    decimals.Amount `json:"amount"`
	TaxRate   decimals.Amount `json:"tax_rate"`
	TaxAmount decimals.Amount `json:"tax_amount"`
	InvoiceID *int64          `json:"invoice_id"`
	OccurDate string          `json:"occur_date"`
	Remark    string          `json:"remark"`
}

// CreateExpenseInput 是新建报销单入参。 | CreateExpenseInput is the input for creating a new expense report.
type CreateExpenseInput struct {
	ExpenseType string             `json:"expense_type"`
	ApplicantID int64              `json:"applicant_id"`
	TotalAmount decimals.Amount    `json:"total_amount"`
	Currency    string             `json:"currency"`
	BudgetID    *int64             `json:"budget_id"`
	Items       []ExpenseItemInput `json:"items"`
}

// UpdateExpenseInput 是修改报销单入参（仅 DRAFT 可改）。 | UpdateExpenseInput is the input for modifying an expense report (only DRAFT can be modified).
type UpdateExpenseInput struct {
	ExpenseType string             `json:"expense_type"`
	TotalAmount decimals.Amount    `json:"total_amount"`
	Currency    string             `json:"currency"`
	BudgetID    *int64             `json:"budget_id"`
	Items       []ExpenseItemInput `json:"items"`
}

// ExpenseListFilter 是报销单列表筛选条件。 | ExpenseListFilter is the filter condition for the reimbursement list.
type ExpenseListFilter struct {
	Status    string
	BillNo    string
	StartTime *time.Time
	EndTime   *time.Time
	Page      dbx.PageReq
}

// CreateExpense 新建报销单（DRAFT）。 | Create Expense Create a new reimbursement form (DRAFT).
//
// 校验链：明细非空且逐条金额合法 → total_amount 必须等于明细 amount+tax_amount 合计 | Validation chain: details are not empty and each amount is valid → total_amount must equal the sum of detail amount+tax_amount.
// → 预算可用额（total-used-frozen >= 本次额）→ 经 basedata 取号（biz_type=EXPENSE） | → Budget available amount (total-used-frozen >= this amount) → obtain number via basedata (biz_type=EXPENSE)
// → 事务内写单据、冻结预算并记录 FREEZE 流水。 | → Write documents within the transaction, freeze the budget, and record the FREEZE transaction.
func (s *Service) CreateExpense(ctx context.Context, id *Identity, in CreateExpenseInput) (*model.Expense, error) {
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	items, itemsTotal, err := s.buildExpenseItems(id.TenantID, in.Items)
	if err != nil {
		return nil, err
	}
	total := model.NormalizeAmount(in.TotalAmount)
	if total.IsZero() {
		total = itemsTotal
	}
	if !total.Equal(itemsTotal) {
		return nil, errcode.Newf(errcode.CodeInvalidArgument,
			"expense claim total does not match line item sum: total %s, line item sum %s", total.StringFixed(2), itemsTotal.StringFixed(2))
	}
	if total.IsNegative() || total.IsZero() {
		return nil, errcode.New(errcode.CodeInvalidArgument, "expense claim total must be greater than 0")
	}
	budgetID := in.BudgetID
	if budgetID != nil && *budgetID <= 0 {
		budgetID = nil
	}
	if budgetID != nil {
		if _, err := s.checkBudgetAvailable(ctx, id.TenantID, *budgetID, total); err != nil {
			return nil, err
		}
	}
	serial, err := s.bd.nextSerial(ctx, id.Token, model.SerialBizExpense)
	if err != nil {
		return nil, err
	}
	applicantID := in.ApplicantID
	if applicantID <= 0 {
		applicantID = id.UserID
	}
	expenseType := strings.ToUpper(strings.TrimSpace(in.ExpenseType))
	if expenseType == "" {
		expenseType = "OTHER"
	}
	currency := strings.ToUpper(strings.TrimSpace(in.Currency))
	if currency == "" {
		currency = "CNY"
	}
	orgPath := id.OrgPath
	if orgPath == "" && id.OrgID > 0 {
		if p, err := s.repo.QueryOrgPath(ctx, id.OrgID); err == nil {
			orgPath = p
		}
	}
	expense := &model.Expense{
		TenantID:    id.TenantID,
		OrgID:       id.OrgID,
		OrgPath:     orgPath,
		BillNo:      serial.Serial,
		ApplicantID: applicantID,
		ExpenseType: expenseType,
		TotalAmount: total,
		Currency:    currency,
		Status:      model.StatusDraft,
		BudgetID:    budgetID,
		CreatedBy:   id.UserID,
		Items:       items,
	}
	if err := dbx.WithTx(ctx, s.repo.DB(), nil, func(ctx context.Context, tx *sql.Tx) error {
		if err := s.repo.CreateExpense(ctx, tx, expense); err != nil {
			return err
		}
		if expense.BudgetID != nil {
			return s.freezeBudget(ctx, tx, id.TenantID, *expense.BudgetID, expense.TotalAmount,
				model.BudgetBizExpense, expense.BillNo)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return s.repo.GetExpense(ctx, id.TenantID, expense.ID, true)
}

// UpdateExpense 修改报销单，仅 DRAFT 允许。 | UpdateExpense modifies reimbursement forms, only allowed in DRAFT.
//
// 金额或预算变化时：先 RELEASE 旧冻结，再按新额度 FREEZE， | When amounts or budgets change: first RELEASE the old freeze, then FREEZE according to the new quota.
// 保证 fin_budget.frozen_amount 与单据始终一致。 | Ensure fin_budget.frozen_amount always aligns with the document.
func (s *Service) UpdateExpense(ctx context.Context, id *Identity, expenseID int64, in UpdateExpenseInput) (*model.Expense, error) {
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	current, err := s.repo.GetExpense(ctx, id.TenantID, expenseID, true)
	if err != nil {
		return nil, err
	}
	if current.Status != model.StatusDraft {
		return nil, errcode.New(errcode.CodeConflict, "only draft expense claims can be modified")
	}
	items := current.Items
	itemsTotal := current.TotalAmount
	if len(in.Items) > 0 {
		items, itemsTotal, err = s.buildExpenseItems(id.TenantID, in.Items)
		if err != nil {
			return nil, err
		}
	}
	total := itemsTotal
	if !in.TotalAmount.IsZero() {
		total = model.NormalizeAmount(in.TotalAmount)
		if !total.Equal(itemsTotal) {
			return nil, errcode.Newf(errcode.CodeInvalidArgument,
				"expense claim total does not match line item sum: total %s, line item sum %s", total.StringFixed(2), itemsTotal.StringFixed(2))
		}
	}
	if total.IsZero() || total.IsNegative() {
		return nil, errcode.New(errcode.CodeInvalidArgument, "expense claim total must be greater than 0")
	}
	newBudgetID := current.BudgetID
	if in.BudgetID != nil {
		if *in.BudgetID > 0 {
			newBudgetID = in.BudgetID
		} else {
			newBudgetID = nil
		}
	}
	if newBudgetID != nil {
		available := decimals.Zero()
		budget, err := s.repo.GetBudget(ctx, id.TenantID, *newBudgetID)
		if err != nil {
			return nil, err
		}
		available = model.Available(budget.TotalAmount, budget.UsedAmount, budget.FrozenAmount)
		// 同一预算下旧冻结会在本事务内释放，因此可用额先加回旧冻结额。 | Under the same budget, the old freeze will be released within this transaction, so the available amount will first be increased by the old freeze amount.
		if current.BudgetID != nil && *current.BudgetID == *newBudgetID {
			available = available.Add(current.TotalAmount)
		}
		if available.Cmp(total) < 0 {
			return nil, errcode.Newf(errcode.CodeInvalidArgument,
				"insufficient available budget: budget %d has %s available, requested %s",
				*newBudgetID, available.StringFixed(2), total.StringFixed(2))
		}
	}
	if expenseType := strings.ToUpper(strings.TrimSpace(in.ExpenseType)); expenseType != "" {
		current.ExpenseType = expenseType
	}
	if currency := strings.ToUpper(strings.TrimSpace(in.Currency)); currency != "" {
		current.Currency = currency
	}
	prevBudgetID := current.BudgetID
	prevAmount := current.TotalAmount
	budgetChanged := !sameBudgetID(prevBudgetID, newBudgetID)
	amountChanged := !prevAmount.Equal(total)
	current.TotalAmount = total
	current.Items = items
	current.BudgetID = newBudgetID
	if err := dbx.WithTx(ctx, s.repo.DB(), nil, func(ctx context.Context, tx *sql.Tx) error {
		// 预算或金额变化时，先释放旧冻结，保证 frozen_amount 与单据一致。 | When budgets or amounts change, release the old freeze first to ensure frozen_amount is consistent with the documents.
		if prevBudgetID != nil && (budgetChanged || amountChanged) {
			if err := s.releaseBudget(ctx, tx, id.TenantID, *prevBudgetID, prevAmount,
				model.BudgetBizExpense, current.BillNo); err != nil {
				return err
			}
		}
		if err := s.repo.UpdateExpenseHead(ctx, tx, current); err != nil {
			return err
		}
		if len(in.Items) > 0 {
			if err := s.repo.DeleteItems(ctx, tx, id.TenantID, current.ID); err != nil {
				return err
			}
			if err := s.repo.CreateExpenseItems(ctx, tx, current); err != nil {
				return err
			}
		}
		if current.BudgetID != nil {
			return s.freezeBudget(ctx, tx, id.TenantID, *current.BudgetID, current.TotalAmount,
				model.BudgetBizExpense, current.BillNo)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return s.repo.GetExpense(ctx, id.TenantID, expenseID, true)
}

// sameBudgetID 判断两个预算引用是否指向同一预算。 | sameBudgetID determines whether two budget references point to the same budget.
func sameBudgetID(a, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// SubmitExpense 提交审批：DRAFT → RUNNING，并通过 workflow 发起 fin_expense 实例。 | SubmitExpense submits for approval: DRAFT → RUNNING, and initiates fin_expense instance via workflow.
func (s *Service) SubmitExpense(ctx context.Context, id *Identity, expenseID int64) (*model.Expense, error) {
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	current, err := s.repo.GetExpense(ctx, id.TenantID, expenseID, true)
	if err != nil {
		return nil, err
	}
	if current.Status == model.StatusRunning {
		return nil, errcode.New(errcode.CodeFailedPrecondition, "expense claim has already been submitted for approval; duplicate submission is not allowed")
	}
	if current.Status != model.StatusDraft {
		return nil, errcode.New(errcode.CodeFailedPrecondition, "only draft expense claims can be submitted for approval")
	}
	form, err := json.Marshal(map[string]any{
		"bill_no":      current.BillNo,
		"expense_type": current.ExpenseType,
		"total_amount": current.TotalAmount.StringFixed(2),
		"currency":     current.Currency,
		"applicant_id": current.ApplicantID,
		"budget_id":    current.BudgetID,
	})
	if err != nil {
		return nil, errcode.New(errcode.CodeInternal, "failed to build approval form").WithCause(err)
	}
	detail, err := s.wf.startInstance(ctx, id.Token, StartInstInput{
		ProcKey:     s.opts.ProcCodeExpense,
		BizType:     model.BizTypeExpense,
		BusinessKey: current.BillNo,
		BizTitle:    fmt.Sprintf("报销单 %s", current.BillNo),
		FormData:    form,
	})
	if err != nil {
		return nil, err
	}
	if detail == nil || detail.Inst == nil || detail.Inst.ID <= 0 {
		return nil, errcode.New(errcode.CodeInternal, "failed to initiate approval: workflow did not return a process instance ID")
	}
	instID := detail.Inst.ID
	s.applyWorkflowStatus(ctx, current.TenantID, current, model.StatusRunning, &instID, nil)
	// 若 workflow 已即时给出终态，同步结算，避免依赖兜底轮询。 | If the workflow provides the final state immediately, settle synchronously to avoid relying on fallback polling.
	if target := mapWorkflowStatus(detail.Inst.Status); target != "" && target != model.StatusRunning {
		evt := ProcessFinishedEvent{
			BizID:             current.BillNo,
			BizType:           model.BizTypeExpense,
			ProcessInstanceID: instID,
			Result:            detail.Inst.Status,
			TenantID:          current.TenantID,
		}
		if detail.Inst.EndTime != nil {
			evt.EndTime = detail.Inst.EndTime.Format(time.RFC3339)
		}
		if _, err := s.ApplyResult(ctx, evt); err != nil {
			slog.Warn("报销单审批即时结算失败", "bill_no", current.BillNo, "error", err)
		}
	}
	return s.repo.GetExpense(ctx, id.TenantID, expenseID, true)
}

// CancelExpense 撤回报销单：DRAFT/RUNNING → CANCELED，并释放预算冻结。 | CancelExpense Cancel cancellation orders: DRAFT/RUNNING → CANCELED, and release the budget freeze.
func (s *Service) CancelExpense(ctx context.Context, id *Identity, expenseID int64) (*model.Expense, error) {
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	current, err := s.repo.GetExpense(ctx, id.TenantID, expenseID, true)
	if err != nil {
		return nil, err
	}
	if current.Status != model.StatusDraft && current.Status != model.StatusRunning && current.Status != model.StatusApproved {
		return nil, errcode.New(errcode.CodeFailedPrecondition, "expense claim cannot be withdrawn in its current status")
	}
	if current.Status == model.StatusRunning && current.ProcessInstID != nil && *current.ProcessInstID > 0 {
		if err := s.wf.cancelInstance(ctx, id.Token, *current.ProcessInstID); err != nil {
			slog.Warn("报销单撤回时取消流程实例失败", "bill_no", current.BillNo, "error", err)
		}
	}
	if err := dbx.WithTx(ctx, s.repo.DB(), nil, func(ctx context.Context, tx *sql.Tx) error {
		ok, err := s.repo.UpdateExpenseStatus(ctx, tx, id.TenantID, current.ID,
			[]string{model.StatusDraft, model.StatusRunning, model.StatusApproved}, model.StatusCanceled, repo.StatusUpdate{})
		if err != nil {
			return err
		}
		if !ok {
			return errcode.New(errcode.CodeFailedPrecondition, "expense claim status has changed; please refresh and retry")
		}
		if current.BudgetID != nil {
			return s.releaseBudget(ctx, tx, id.TenantID, *current.BudgetID, current.TotalAmount,
				model.BudgetBizExpense, current.BillNo)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return s.repo.GetExpense(ctx, id.TenantID, expenseID, true)
}

// GetExpense 查询报销单详情（含明细）。 | GetExpense queries expense report details (including details).
func (s *Service) GetExpense(ctx context.Context, id *Identity, expenseID int64) (*model.Expense, error) {
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	return s.repo.GetExpense(ctx, id.TenantID, expenseID, true)
}

// ListExpenses 分页查询报销单。 | ListExpenses Paginated query of reimbursement documents.
func (s *Service) ListExpenses(ctx context.Context, id *Identity, f ExpenseListFilter) (dbx.PageResp[model.Expense], error) {
	if err := requireTenant(id); err != nil {
		return dbx.PageResp[model.Expense]{}, err
	}
	list, total, err := s.repo.ListExpenses(ctx, id.TenantID, repo.ExpenseFilter{
		Status:    strings.ToUpper(strings.TrimSpace(f.Status)),
		BillNo:    strings.TrimSpace(f.BillNo),
		StartTime: f.StartTime,
		EndTime:   f.EndTime,
		Page:      f.Page,
		Scope:     id.Scope,
		UserID:    id.UserID,
	})
	if err != nil {
		return dbx.PageResp[model.Expense]{}, err
	}
	return dbx.NewPageResp(list, total, f.Page), nil
}

// GenerateExpenseVoucher 为审批通过的报销单生成记账凭证（DRAFT）。 | GenerateExpenseVoucher generates accounting vouchers for approved expense reports (DRAFT).
//
// 借方：按明细 fee_type/expense_type 映射费用科目（同科目合并），进项税单列； | Debit: Map the expense account according to the detailed fee_type/expense_type (combine the same accounts), and list input tax separately;
// 贷方：默认其他应付款 224101。重复生成返回 41201。 | Credit: Default other payables 224101. Duplicate generation returns 41201.
func (s *Service) GenerateExpenseVoucher(ctx context.Context, id *Identity, expenseID int64) (*model.Expense, error) {
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	current, err := s.repo.GetExpense(ctx, id.TenantID, expenseID, true)
	if err != nil {
		return nil, err
	}
	if current.Status != model.StatusApproved {
		return nil, errcode.New(errcode.CodeFailedPrecondition, "only approved expense claims can generate vouchers")
	}
	if current.VoucherID != nil && *current.VoucherID > 0 {
		return nil, errcode.New(errcode.CodeFailedPrecondition, "a voucher has already been generated for this expense claim; duplicate generation is not allowed")
	}
	if len(current.Items) == 0 {
		return nil, errcode.New(errcode.CodeFailedPrecondition, "expense claim has no line items; cannot generate voucher")
	}
	year, month := s.expenseVoucherPeriod(current)
	if err := s.ensurePeriodOpen(ctx, id.TenantID, year, month); err != nil {
		return nil, err
	}
	entries, totalDebit, totalCredit, err := s.buildExpenseEntries(ctx, id.TenantID, current)
	if err != nil {
		return nil, err
	}
	voucher := &model.Voucher{
		TenantID:    id.TenantID,
		OrgID:       current.OrgID,
		Year:        year,
		Month:       month,
		BizType:     model.VoucherBizExpense,
		BizID:       current.BillNo,
		Summary:     fmt.Sprintf("报销单 %s", current.BillNo),
		TotalDebit:  totalDebit,
		TotalCredit: totalCredit,
		Status:      model.VoucherDraft,
		Entries:     entries,
	}
	if err := dbx.WithTx(ctx, s.repo.DB(), nil, func(ctx context.Context, tx *sql.Tx) error {
		locked, err := s.repo.LockExpense(ctx, tx, id.TenantID, expenseID)
		if err != nil {
			return err
		}
		if locked.Status != model.StatusApproved {
			return errcode.New(errcode.CodeFailedPrecondition, "only approved expense claims can generate vouchers")
		}
		if locked.VoucherID != nil && *locked.VoucherID > 0 {
			return errcode.New(errcode.CodeFailedPrecondition, "a voucher has already been generated for this expense claim; duplicate generation is not allowed")
		}
		serial, err := s.bd.nextSerial(ctx, id.Token, model.SerialBizVoucher)
		if err != nil {
			return err
		}
		voucher.VoucherNo = model.BuildVoucherNo(serial.Serial, year, month)
		if err := s.repo.CreateVoucher(ctx, tx, voucher); err != nil {
			return err
		}
		ok, err := s.repo.UpdateExpenseStatus(ctx, tx, id.TenantID, expenseID,
			[]string{model.StatusApproved}, model.StatusApproved, repo.StatusUpdate{VoucherID: &voucher.ID})
		if err != nil {
			return err
		}
		if !ok {
			return errcode.New(errcode.CodeFailedPrecondition, "expense claim status has changed; please refresh and retry")
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return s.repo.GetExpense(ctx, id.TenantID, expenseID, true)
}

// applyWorkflowStatus 把单据状态推进到 RUNNING 并回写流程实例号。 | applyWorkflowStatus advances the document status to RUNNING and writes back the process instance number.
func (s *Service) applyWorkflowStatus(ctx context.Context, tenantID int64, e *model.Expense, to string, instID *int64, approveTime *time.Time) {
	ok, err := s.repo.UpdateExpenseStatus(ctx, s.repo.DB(), tenantID, e.ID,
		[]string{model.StatusDraft}, to, repo.StatusUpdate{ProcessInstID: instID, ApproveTime: approveTime})
	if err != nil {
		slog.Error("更新报销单状态失败", "bill_no", e.BillNo, "to", to, "error", err)
		return
	}
	if !ok {
		slog.Warn("报销单状态未按预期推进", "bill_no", e.BillNo, "to", to)
	}
}

// buildExpenseItems 校验并构造报销明细，返回明细合计（amount+tax_amount）。 | buildExpenseItems validates and constructs expense details, returning total of details (amount+tax_amount).
func (s *Service) buildExpenseItems(tenantID int64, in []ExpenseItemInput) ([]model.ExpenseItem, decimals.Amount, error) {
	if len(in) == 0 {
		return nil, decimals.Zero(), errcode.New(errcode.CodeInvalidArgument, "expense claim line items cannot be empty")
	}
	if len(in) > 200 {
		return nil, decimals.Zero(), errcode.New(errcode.CodeInvalidArgument, "expense claim cannot contain more than 200 line items")
	}
	total := decimals.Zero()
	items := make([]model.ExpenseItem, 0, len(in))
	for i, item := range in {
		amount := model.NormalizeAmount(item.Amount)
		tax := model.NormalizeAmount(item.TaxAmount)
		if amount.IsNegative() || tax.IsNegative() {
			return nil, decimals.Zero(), errcode.Newf(errcode.CodeInvalidArgument, "line %d amount cannot be negative", i+1)
		}
		if item.TaxRate.IsNegative() {
			return nil, decimals.Zero(), errcode.Newf(errcode.CodeInvalidArgument, "line %d tax rate cannot be negative", i+1)
		}
		sum := amount.Add(tax)
		if sum.IsZero() {
			return nil, decimals.Zero(), errcode.Newf(errcode.CodeInvalidArgument, "total amount of line %d must be greater than 0", i+1)
		}
		feeType := strings.ToUpper(strings.TrimSpace(item.FeeType))
		if feeType == "" {
			feeType = "OTHER"
		}
		occur, err := parseOccurDate(item.OccurDate)
		if err != nil {
			return nil, decimals.Zero(), errcode.Newf(errcode.CodeInvalidArgument, "line %d has an invalid date: %v", i+1, err)
		}
		items = append(items, model.ExpenseItem{
			TenantID:  tenantID,
			FeeType:   feeType,
			Amount:    amount,
			TaxRate:   model.NormalizeAmount(item.TaxRate),
			TaxAmount: tax,
			InvoiceID: item.InvoiceID,
			OccurDate: occur,
			Remark:    strings.TrimSpace(item.Remark),
		})
		total = total.Add(sum)
	}
	return items, model.NormalizeAmount(total), nil
}

// buildExpenseEntries 把报销明细转换为记账分录。 | buildExpenseEntries converts reimbursement details into accounting entries.
func (s *Service) buildExpenseEntries(ctx context.Context, tenantID int64, e *model.Expense) ([]model.VoucherEntry, decimals.Amount, decimals.Amount, error) {
	amounts := map[string]decimals.Amount{}
	order := make([]string, 0, len(e.Items)+2)
	taxTotal := decimals.Zero()
	for _, item := range e.Items {
		code := model.ExpenseAccount(item.FeeType, e.ExpenseType)
		if _, ok := amounts[code]; !ok {
			order = append(order, code)
		}
		amounts[code] = amounts[code].Add(item.Amount)
		taxTotal = taxTotal.Add(item.TaxAmount)
	}
	codes := append([]string{}, order...)
	if !taxTotal.IsZero() {
		codes = append(codes, model.AccountInputTax)
		amounts[model.AccountInputTax] = taxTotal
	}
	codes = append(codes, model.AccountOtherPayable)
	known, err := s.repo.ListAccountsByCodes(ctx, tenantID, codes)
	if err != nil {
		return nil, decimals.Zero(), decimals.Zero(), err
	}
	entries := make([]model.VoucherEntry, 0, len(codes)+1)
	line := 0
	totalDebit := decimals.Zero()
	for _, code := range order {
		amount := model.NormalizeAmount(amounts[code])
		if amount.IsZero() {
			continue
		}
		acc, ok := known[code]
		if !ok {
			return nil, decimals.Zero(), decimals.Zero(), errcode.Newf(errcode.CodeInvalidArgument, "expense subject does not exist: %s", code)
		}
		if acc.Status != model.AccountEnabled || !acc.IsLeaf {
			return nil, decimals.Zero(), decimals.Zero(), errcode.Newf(errcode.CodeInvalidArgument, "expense subject cannot be posted (must be enabled and a leaf): %s", code)
		}
		line++
		entries = append(entries, model.VoucherEntry{
			LineNo:       line,
			AccountCode:  code,
			Summary:      fmt.Sprintf("报销费用 %s", e.BillNo),
			DebitAmount:  amount,
			CreditAmount: decimals.Zero(),
		})
		totalDebit = totalDebit.Add(amount)
	}
	if !taxTotal.IsZero() {
		acc, ok := known[model.AccountInputTax]
		if !ok {
			return nil, decimals.Zero(), decimals.Zero(), errcode.Newf(errcode.CodeInvalidArgument, "input tax subject does not exist: %s", model.AccountInputTax)
		}
		if acc.Status != model.AccountEnabled || !acc.IsLeaf {
			return nil, decimals.Zero(), decimals.Zero(), errcode.Newf(errcode.CodeInvalidArgument, "input tax subject cannot be posted (must be enabled and a leaf): %s", model.AccountInputTax)
		}
		line++
		entries = append(entries, model.VoucherEntry{
			LineNo:       line,
			AccountCode:  model.AccountInputTax,
			Summary:      fmt.Sprintf("报销进项税 %s", e.BillNo),
			DebitAmount:  model.NormalizeAmount(taxTotal),
			CreditAmount: decimals.Zero(),
		})
		totalDebit = totalDebit.Add(model.NormalizeAmount(taxTotal))
	}
	if totalDebit.IsZero() {
		return nil, decimals.Zero(), decimals.Zero(), errcode.New(errcode.CodeFailedPrecondition, "bookable amount of the expense claim is 0; cannot generate voucher")
	}
	acc, ok := known[model.AccountOtherPayable]
	if !ok {
		return nil, decimals.Zero(), decimals.Zero(), errcode.Newf(errcode.CodeInvalidArgument, "accounts payable subject does not exist: %s", model.AccountOtherPayable)
	}
	if acc.Status != model.AccountEnabled || !acc.IsLeaf {
		return nil, decimals.Zero(), decimals.Zero(), errcode.Newf(errcode.CodeInvalidArgument, "accounts payable subject cannot be posted (must be enabled and a leaf): %s", model.AccountOtherPayable)
	}
	totalCredit := totalDebit
	line++
	entries = append(entries, model.VoucherEntry{
		LineNo:       line,
		AccountCode:  model.AccountOtherPayable,
		Summary:      fmt.Sprintf("应付报销款 %s", e.BillNo),
		DebitAmount:  decimals.Zero(),
		CreditAmount: totalCredit,
	})
	return entries, totalDebit, totalCredit, nil
}

// expenseVoucherPeriod 取报销单的记账年月：优先审批时间，其次最早明细发生日期。 | expenseVoucherPeriod: The posting date of reimbursement receipt: priority approval time, followed by the earliest detailed statement date.
func (s *Service) expenseVoucherPeriod(e *model.Expense) (int, int) {
	if e.ApproveTime != nil {
		return e.ApproveTime.Year(), int(e.ApproveTime.Month())
	}
	var earliest *time.Time
	for _, item := range e.Items {
		if item.OccurDate == nil {
			continue
		}
		if earliest == nil || item.OccurDate.Before(*earliest) {
			earliest = item.OccurDate
		}
	}
	if earliest != nil {
		return earliest.Year(), int(earliest.Month())
	}
	now := time.Now()
	return now.Year(), int(now.Month())
}

// checkBudgetAvailable 校验预算可用额是否足够本次申请。 | checkBudgetAvailable checks whether the available budget is sufficient for this application.
func (s *Service) checkBudgetAvailable(ctx context.Context, tenantID, budgetID int64, amount decimals.Amount) (*model.Budget, error) {
	budget, err := s.repo.GetBudget(ctx, tenantID, budgetID)
	if err != nil {
		return nil, err
	}
	available := model.Available(budget.TotalAmount, budget.UsedAmount, budget.FrozenAmount)
	if available.Cmp(amount) < 0 {
		return budget, errcode.Newf(errcode.CodeInvalidArgument,
			"insufficient available budget: budget %d has %s available, requested %s",
			budgetID, available.StringFixed(2), amount.StringFixed(2))
	}
	return budget, nil
}

// freezeBudget 冻结预算并记录 FREEZE 流水。 | freezeBudget freezes budget and records FREEZE transaction.
func (s *Service) freezeBudget(ctx context.Context, q dbx.Querier, tenantID, budgetID int64, amount decimals.Amount, bizType, bizID string) error {
	if budgetID <= 0 || amount.IsZero() {
		return nil
	}
	ok, err := s.repo.FreezeBudget(ctx, q, tenantID, budgetID, amount)
	if err != nil {
		return err
	}
	if !ok {
		return errcode.New(errcode.CodeFailedPrecondition, "insufficient available budget; failed to freeze budget")
	}
	return s.recordBudgetExec(ctx, q, tenantID, budgetID, bizType, bizID, model.ExecFreeze, amount)
}

// releaseBudget 释放预算冻结并记录 RELEASE 流水。 | releaseBudget Release the budget freeze and record the RELEASE transaction.
func (s *Service) releaseBudget(ctx context.Context, q dbx.Querier, tenantID, budgetID int64, amount decimals.Amount, bizType, bizID string) error {
	if budgetID <= 0 || amount.IsZero() {
		return nil
	}
	ok, err := s.repo.ReleaseBudget(ctx, q, tenantID, budgetID, amount)
	if err != nil {
		return err
	}
	if !ok {
		return errcode.New(errcode.CodeFailedPrecondition, "insufficient frozen budget; failed to release budget")
	}
	return s.recordBudgetExec(ctx, q, tenantID, budgetID, bizType, bizID, model.ExecRelease, amount)
}

// consumeBudget 把冻结额转为已用额并记录 CONSUME 流水。 | consumeBudget converts frozen amounts into spent amounts and records CONSUME transactions.
func (s *Service) consumeBudget(ctx context.Context, q dbx.Querier, tenantID, budgetID int64, amount decimals.Amount, bizType, bizID string) error {
	if budgetID <= 0 || amount.IsZero() {
		return nil
	}
	ok, err := s.repo.ConsumeBudget(ctx, q, tenantID, budgetID, amount)
	if err != nil {
		return err
	}
	if !ok {
		return errcode.New(errcode.CodeFailedPrecondition, "insufficient frozen budget; cannot convert to used")
	}
	return s.recordBudgetExec(ctx, q, tenantID, budgetID, bizType, bizID, model.ExecConsume, amount)
}

// recordBudgetExec 写入预算执行流水。 | recordBudgetExec writes budget execution records.
func (s *Service) recordBudgetExec(ctx context.Context, q dbx.Querier, tenantID, budgetID int64, bizType, bizID, execType string, amount decimals.Amount) error {
	newID, err := idgen.NextID()
	if err != nil {
		return errcode.New(errcode.CodeInternal, "failed to generate budget execution transaction primary key").WithCause(err)
	}
	return s.repo.UpsertExec(ctx, q, &model.BudgetExec{
		ID:       newID,
		TenantID: tenantID,
		BudgetID: budgetID,
		BizType:  bizType,
		BizID:    bizID,
		Amount:   model.NormalizeAmount(amount),
		ExecType: execType,
		ExecTime: time.Now(),
	})
}

// parseOccurDate 解析发生日期，支持 2006-01-02 与 RFC3339。 | parseOccurDate parses transaction date, supporting 2006-01-02 and RFC3339.
func parseOccurDate(raw string) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	for _, layout := range []string{"2006-01-02", time.RFC3339} {
		if ts, err := time.ParseInLocation(layout, raw, time.Local); err == nil {
			return &ts, nil
		}
	}
	return nil, fmt.Errorf("日期格式需为 2006-01-02 或 RFC3339: %s", raw)
}
