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
)

// PaymentListFilter 是付款单列表筛选条件。 | PaymentListFilter is the filtering condition for the payment list.
type PaymentListFilter struct {
	Status string
	PayNo  string
	Page   dbx.PageReq
}

// CreatePaymentInput 是新建付款单入参。 | CreatePaymentInput is the input for creating a payment.
type CreatePaymentInput struct {
	BizType      string          `json:"biz_type"`
	BizID        string          `json:"biz_id"`
	PayeeName    string          `json:"payee_name"`
	PayeeAccount string          `json:"payee_account"`
	Amount       decimals.Amount `json:"amount"`
	OrgID        int64           `json:"org_id"`
}

// CreatePayment 新建付款单（DRAFT），pay_no 经 basedata 以 biz_type=PAYMENT 取号。 | CreatePayment creates a new payment order (DRAFT), and pay_no is assigned based on basedata with biz_type=PAYMENT.
func (s *Service) CreatePayment(ctx context.Context, id *Identity, in CreatePaymentInput) (*model.Payment, error) {
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	amount := model.NormalizeAmount(in.Amount)
	if amount.IsZero() || amount.IsNegative() {
		return nil, errcode.New(errcode.CodeInvalidArgument, "payment amount must be greater than 0")
	}
	payee := strings.TrimSpace(in.PayeeName)
	if payee == "" {
		return nil, errcode.New(errcode.CodeInvalidArgument, "payee name cannot be empty")
	}
	serial, err := s.bd.nextSerial(ctx, id.Token, model.SerialBizPayment)
	if err != nil {
		return nil, err
	}
	orgID := in.OrgID
	if orgID <= 0 {
		orgID = id.OrgID
	}
	bizType := strings.TrimSpace(in.BizType)
	if bizType == "" {
		bizType = model.BizTypePayment
	}
	payment := &model.Payment{
		TenantID:     id.TenantID,
		OrgID:        orgID,
		PayNo:        serial.Serial,
		BizType:      bizType,
		BizID:        strings.TrimSpace(in.BizID),
		PayeeName:    payee,
		PayeeAccount: strings.TrimSpace(in.PayeeAccount),
		Amount:       amount,
		Status:       model.StatusDraft,
	}
	if err := dbx.WithTx(ctx, s.repo.DB(), nil, func(ctx context.Context, tx *sql.Tx) error {
		return s.repo.CreatePayment(ctx, payment)
	}); err != nil {
		return nil, err
	}
	return s.repo.GetPayment(ctx, id.TenantID, payment.ID)
}

// SubmitPayment 提交付款审批：DRAFT → RUNNING，发起 fin_payment 流程实例。 | SubmitPayment submits payment approval: DRAFT → RUNNING, initiating fin_payment process instances.
func (s *Service) SubmitPayment(ctx context.Context, id *Identity, paymentID int64) (*model.Payment, error) {
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	current, err := s.repo.GetPayment(ctx, id.TenantID, paymentID)
	if err != nil {
		return nil, err
	}
	if current.Status == model.StatusRunning {
		return nil, errcode.New(errcode.CodeFailedPrecondition, "payment order has already been submitted for approval; duplicate submission is not allowed")
	}
	if current.Status != model.StatusDraft {
		return nil, errcode.New(errcode.CodeFailedPrecondition, "only draft payment orders can be submitted for approval")
	}
	form, err := json.Marshal(map[string]any{
		"pay_no":        current.PayNo,
		"payee_name":    current.PayeeName,
		"payee_account": current.PayeeAccount,
		"amount":        current.Amount.StringFixed(2),
		"biz_type":      current.BizType,
		"biz_id":        current.BizID,
	})
	if err != nil {
		return nil, errcode.New(errcode.CodeInternal, "failed to build approval form").WithCause(err)
	}
	detail, err := s.wf.startInstance(ctx, id.Token, StartInstInput{
		ProcKey:     s.opts.ProcCodePayment,
		BizType:     model.BizTypePayment,
		BusinessKey: current.PayNo,
		BizTitle:    fmt.Sprintf("付款单 %s", current.PayNo),
		FormData:    form,
	})
	if err != nil {
		return nil, err
	}
	if detail == nil || detail.Inst == nil || detail.Inst.ID <= 0 {
		return nil, errcode.New(errcode.CodeInternal, "failed to initiate approval: workflow did not return a process instance ID")
	}
	instID := detail.Inst.ID
	ok, err := s.repo.UpdatePaymentStatus(ctx, s.repo.DB(), id.TenantID, paymentID,
		[]string{model.StatusDraft}, model.StatusRunning, repo.PaymentStatusUpdate{ProcessInstID: &instID})
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errcode.New(errcode.CodeFailedPrecondition, "payment order status has changed; please refresh and retry")
	}
	if target := mapWorkflowStatus(detail.Inst.Status); target != "" && target != model.StatusRunning {
		evt := ProcessFinishedEvent{
			BizID:             current.PayNo,
			BizType:           model.BizTypePayment,
			ProcessInstanceID: instID,
			Result:            detail.Inst.Status,
			TenantID:          current.TenantID,
		}
		if detail.Inst.EndTime != nil {
			evt.EndTime = detail.Inst.EndTime.Format(time.RFC3339)
		}
		if _, err := s.ApplyResult(ctx, evt); err != nil {
			slog.Warn("付款单审批即时结算失败", "pay_no", current.PayNo, "error", err)
		}
	}
	return s.repo.GetPayment(ctx, id.TenantID, paymentID)
}

// PayPayment 付款完成：审批通过的付款单置 PAID，并生成付款记账凭证回写 voucher_id。 | PayPayment completes the payment: approved payment orders are set to PAID, and a payment voucher is generated and written back as voucher_id.
//
// 借方：其他应付款 224101；贷方：银行存款 100201。 | Debit: Other Payables 224101; Credit: Bank Deposit 100201.
func (s *Service) PayPayment(ctx context.Context, id *Identity, paymentID int64) (*model.Payment, error) {
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	current, err := s.repo.GetPayment(ctx, id.TenantID, paymentID)
	if err != nil {
		return nil, err
	}
	if current.Status == model.StatusPaid {
		return nil, errcode.New(errcode.CodeFailedPrecondition, "payment order has already been paid; duplicate payment is not allowed")
	}
	if current.Status != model.StatusApproved && current.Status != model.StatusRunning {
		return nil, errcode.New(errcode.CodeFailedPrecondition, "only payment orders that are approved or under approval can be paid")
	}
	now := time.Now()
	year, month := now.Year(), int(now.Month())
	if err := s.ensurePeriodOpen(ctx, id.TenantID, year, month); err != nil {
		return nil, err
	}
	entries, totalDebit, totalCredit, err := s.buildPaymentEntries(ctx, id.TenantID, current)
	if err != nil {
		return nil, err
	}
	voucher := &model.Voucher{
		TenantID:    id.TenantID,
		OrgID:       current.OrgID,
		Year:        year,
		Month:       month,
		BizType:     model.VoucherBizPayment,
		BizID:       current.PayNo,
		Summary:     fmt.Sprintf("付款单 %s", current.PayNo),
		TotalDebit:  totalDebit,
		TotalCredit: totalCredit,
		Status:      model.VoucherDraft,
		Entries:     entries,
	}
	if err := dbx.WithTx(ctx, s.repo.DB(), nil, func(ctx context.Context, tx *sql.Tx) error {
		locked, err := s.repo.LockPayment(ctx, tx, id.TenantID, paymentID)
		if err != nil {
			return err
		}
		if locked.Status == model.StatusPaid {
			return errcode.New(errcode.CodeFailedPrecondition, "payment order has already been paid; duplicate payment is not allowed")
		}
		if locked.Status != model.StatusApproved && locked.Status != model.StatusRunning {
			return errcode.New(errcode.CodeFailedPrecondition, "only payment orders that are approved or under approval can be paid")
		}
		serial, err := s.bd.nextSerial(ctx, id.Token, model.SerialBizVoucher)
		if err != nil {
			return err
		}
		voucher.VoucherNo = model.BuildVoucherNo(serial.Serial, year, month)
		if err := s.repo.CreateVoucher(ctx, tx, voucher); err != nil {
			return err
		}
		ok, err := s.repo.UpdatePaymentStatus(ctx, tx, id.TenantID, paymentID,
			[]string{model.StatusApproved, model.StatusRunning}, model.StatusPaid,
			repo.PaymentStatusUpdate{VoucherID: &voucher.ID, PayDate: &now})
		if err != nil {
			return err
		}
		if !ok {
			return errcode.New(errcode.CodeFailedPrecondition, "payment order status has changed; please refresh and retry")
		}
		return nil
	}); err != nil {
		return nil, err
	}
	// 若付款单关联预算，付款完成即把冻结额转为已用。 | If the payment order is linked to a budget, the frozen amount will be converted to used once the payment is completed.
	if current.BizType == model.BizTypeExpense && strings.TrimSpace(current.BizID) != "" {
		s.consumeExpenseBudgetByBillNo(ctx, id.TenantID, current.BizID)
	}
	return s.repo.GetPayment(ctx, id.TenantID, paymentID)
}

// consumeExpenseBudgetByBillNo 在付款完成时把关联报销单的预算冻结转为已用。 | consumeExpenseBudgetByBillNo sets the budget freeze associated with the reimbursement to used upon payment completion.
func (s *Service) consumeExpenseBudgetByBillNo(ctx context.Context, tenantID int64, billNo string) {
	expense, err := s.repo.GetExpenseByBillNo(ctx, tenantID, billNo)
	if err != nil || expense == nil || expense.BudgetID == nil {
		return
	}
	if err := dbx.WithTx(ctx, s.repo.DB(), nil, func(ctx context.Context, tx *sql.Tx) error {
		ok, err := s.repo.UpdateExpenseStatus(ctx, tx, tenantID, expense.ID,
			[]string{model.StatusApproved}, model.StatusPaid, repo.StatusUpdate{})
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
		return s.consumeBudget(ctx, tx, tenantID, *expense.BudgetID, expense.TotalAmount,
			model.BizTypeExpense, expense.BillNo)
	}); err != nil {
		slog.Warn("报销单预算冻结转已用失败", "bill_no", billNo, "error", err)
	}
}

// buildPaymentEntries 构造付款分录：借其他应付款，贷银行存款。 | buildPaymentEntries constructs payment entries: debit other payables, credit bank deposits.
func (s *Service) buildPaymentEntries(ctx context.Context, tenantID int64, p *model.Payment) ([]model.VoucherEntry, decimals.Amount, decimals.Amount, error) {
	codes := []string{model.AccountOtherPayable, model.AccountBankDeposit}
	known, err := s.repo.ListAccountsByCodes(ctx, tenantID, codes)
	if err != nil {
		return nil, decimals.Zero(), decimals.Zero(), err
	}
	for _, code := range codes {
		acc, ok := known[code]
		if !ok {
			return nil, decimals.Zero(), decimals.Zero(), errcode.Newf(errcode.CodeInvalidArgument, "payment subject does not exist: %s", code)
		}
		if acc.Status != model.AccountEnabled || !acc.IsLeaf {
			return nil, decimals.Zero(), decimals.Zero(), errcode.Newf(errcode.CodeInvalidArgument, "payment subject cannot be posted (must be enabled and a leaf): %s", code)
		}
	}
	amount := model.NormalizeAmount(p.Amount)
	entries := []model.VoucherEntry{
		{
			LineNo:       1,
			AccountCode:  model.AccountOtherPayable,
			Summary:      fmt.Sprintf("支付应付款 %s", p.PayNo),
			DebitAmount:  amount,
			CreditAmount: decimals.Zero(),
		},
		{
			LineNo:       2,
			AccountCode:  model.AccountBankDeposit,
			Summary:      fmt.Sprintf("银行付款 %s", p.PayNo),
			DebitAmount:  decimals.Zero(),
			CreditAmount: amount,
		},
	}
	return entries, amount, amount, nil
}

// ListPayments 分页查询付款单。 | ListPayments Paginate query of payments.
func (s *Service) ListPayments(ctx context.Context, id *Identity, f PaymentListFilter) (dbx.PageResp[model.Payment], error) {
	if err := requireTenant(id); err != nil {
		return dbx.PageResp[model.Payment]{}, err
	}
	list, total, err := s.repo.ListPayments(ctx, id.TenantID, repo.PaymentFilter{
		Status: strings.ToUpper(strings.TrimSpace(f.Status)),
		PayNo:  strings.TrimSpace(f.PayNo),
		Page:   f.Page,
		Scope:  id.Scope,
	})
	if err != nil {
		return dbx.PageResp[model.Payment]{}, err
	}
	return dbx.NewPageResp(list, total, f.Page), nil
}
