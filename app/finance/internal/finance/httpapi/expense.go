package httpapi

import (
	"net/http"

	"platform/app/finance/internal/finance/service"
	"platform/pkg/decimals"
	"platform/pkg/jsonx"
)

// expenseItemReq 是报销明细请求体。 | expenseItemReq is the reimbursement details request body.
// invoice_id 等 ID 字段使用 jsonx.Int64，兼容前端以字符串传输雪花 ID。 | invoice_id and other ID fields use jsonx. Int64, compatible with frontends that transmit snowflake IDs as strings.
type expenseItemReq struct {
	FeeType   string          `json:"fee_type"`
	Amount    decimals.Amount `json:"amount"`
	TaxRate   decimals.Amount `json:"tax_rate"`
	TaxAmount decimals.Amount `json:"tax_amount"`
	InvoiceID *jsonx.Int64    `json:"invoice_id"`
	OccurDate string          `json:"occur_date"`
	Remark    string          `json:"remark"`
}

// expenseReq 是新建/修改报销单请求体。 | expenseReq is the request body for creating/modifying an expense report.
type expenseReq struct {
	ExpenseType string           `json:"expense_type"`
	ApplicantID jsonx.Int64      `json:"applicant_id"`
	TotalAmount decimals.Amount  `json:"total_amount"`
	Currency    string           `json:"currency"`
	BudgetID    *jsonx.Int64     `json:"budget_id"`
	Items       []expenseItemReq `json:"items"`
}

// toExpenseItems 把请求体明细转为 service 入参。 | toExpenseItems converts request body details to service input parameters.
func toExpenseItems(items []expenseItemReq) []service.ExpenseItemInput {
	out := make([]service.ExpenseItemInput, 0, len(items))
	for _, it := range items {
		out = append(out, service.ExpenseItemInput{
			FeeType:   it.FeeType,
			Amount:    it.Amount,
			TaxRate:   it.TaxRate,
			TaxAmount: it.TaxAmount,
			InvoiceID: jsonx.Value(it.InvoiceID),
			OccurDate: it.OccurDate,
			Remark:    it.Remark,
		})
	}
	return out
}

// createExpense 新建报销单（DRAFT），明细合计必须等于报销总额。 | createExpense creates a new expense claim (DRAFT), detail total must equal total reimbursement amount.
func (h *Handler) createExpense(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	var req expenseReq
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	expense, err := h.svc.CreateExpense(r.Context(), id, service.CreateExpenseInput{
		ExpenseType: req.ExpenseType,
		ApplicantID: int64(req.ApplicantID),
		TotalAmount: req.TotalAmount,
		Currency:    req.Currency,
		BudgetID:    jsonx.Value(req.BudgetID),
		Items:       toExpenseItems(req.Items),
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, expense)
}

// updateExpense 修改草稿报销单。 | updateExpense Modifies draft reimbursement form.
func (h *Handler) updateExpense(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	expenseID, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	var req expenseReq
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	expense, err := h.svc.UpdateExpense(r.Context(), id, expenseID, service.UpdateExpenseInput{
		ExpenseType: req.ExpenseType,
		TotalAmount: req.TotalAmount,
		Currency:    req.Currency,
		BudgetID:    jsonx.Value(req.BudgetID),
		Items:       toExpenseItems(req.Items),
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, expense)
}

// submitExpense 提交报销单审批。 | submitExpense Submit the expense report for approval.
func (h *Handler) submitExpense(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	expenseID, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	expense, err := h.svc.SubmitExpense(r.Context(), id, expenseID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, expense)
}

// cancelExpense 撤回报销单。 | cancelExpense withdraws an expense report.
func (h *Handler) cancelExpense(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	expenseID, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	expense, err := h.svc.CancelExpense(r.Context(), id, expenseID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, expense)
}

// generateExpenseVoucher 为已审批报销单生成凭证。 | generateExpenseVoucher generates a voucher for an approved expense claim.
func (h *Handler) generateExpenseVoucher(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	expenseID, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	expense, err := h.svc.GenerateExpenseVoucher(r.Context(), id, expenseID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, expense)
}

// getExpense 查询报销单详情（含明细）。 | getExpense to check reimbursement details (including details).
func (h *Handler) getExpense(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	expenseID, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	expense, err := h.svc.GetExpense(r.Context(), id, expenseID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, expense)
}

// listExpenses 分页查询报销单。 | listExpenses paginates the reimbursement forms.
func (h *Handler) listExpenses(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	start, end, err := timeRange(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	resp, err := h.svc.ListExpenses(r.Context(), id, service.ExpenseListFilter{
		Status:    r.URL.Query().Get("status"),
		BillNo:    r.URL.Query().Get("bill_no"),
		StartTime: start,
		EndTime:   end,
		Page:      pageReq(r),
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, resp)
}
