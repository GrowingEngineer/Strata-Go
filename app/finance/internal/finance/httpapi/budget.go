package httpapi

import (
	"net/http"

	"platform/app/finance/internal/finance/service"
	"platform/pkg/decimals"
	"platform/pkg/jsonx"
)

// budgetReq 是新建/调整预算的请求体。创建时 total_amount 必填，调整时可选。 | budgetReq is the request body for creating/adjusting budgets. Total_amount is required when creating, optional when adjusting.
type budgetReq struct {
	Year        int              `json:"year"`
	SubjectCode string           `json:"subject_code"`
	TotalAmount *decimals.Amount `json:"total_amount"`
	OrgID       jsonx.Int64      `json:"org_id"`
	Version     int              `json:"version"`
}

// budgetExecReq 是手工释放/转已用的请求体。 | budgetExecReq is a manually released/converted request body.
type budgetExecReq struct {
	Amount  decimals.Amount `json:"amount"`
	BizType string          `json:"biz_type"`
	BizID   string          `json:"biz_id"`
}

// createBudget 新建年度预算。 | createBudget Create a new annual budget.
func (h *Handler) createBudget(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	var req budgetReq
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	in := service.CreateBudgetInput{
		Year:        req.Year,
		SubjectCode: req.SubjectCode,
		OrgID:       int64(req.OrgID),
	}
	if req.TotalAmount != nil {
		in.TotalAmount = *req.TotalAmount
	}
	budget, err := h.svc.CreateBudget(r.Context(), id, in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, budget)
}

// updateBudget 调整预算总额（version 乐观锁，冲突 40901）。 | updateBudget adjusts the total budget amount (version optimistic lock, conflict 40901).
func (h *Handler) updateBudget(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	budgetID, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	var req budgetReq
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	in := service.UpdateBudgetInput{Version: req.Version}
	if req.TotalAmount != nil {
		total := *req.TotalAmount
		in.TotalAmount = &total
	}
	budget, err := h.svc.UpdateBudget(r.Context(), id, budgetID, in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, budget)
}

// listBudgets 分页查询预算。 | listBudgets paginates budget queries.
func (h *Handler) listBudgets(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	resp, err := h.svc.ListBudgets(r.Context(), id, service.BudgetListFilter{
		Year:        queryInt(r, "year"),
		SubjectCode: r.URL.Query().Get("subject_code"),
		Page:        pageReq(r),
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, resp)
}

// listBudgetExecs 查询预算执行流水。 | listBudgetExecs query the budget execution flow.
func (h *Handler) listBudgetExecs(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	budgetID, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	resp, err := h.svc.ListBudgetExecs(r.Context(), id, budgetID, pageReq(r))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, resp)
}

// releaseBudget 释放预算冻结。 | releaseBudget Release budget freeze.
func (h *Handler) releaseBudget(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	budgetID, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	var req budgetExecReq
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	budget, err := h.svc.ReleaseBudget(r.Context(), id, budgetID, service.BudgetExecInput{
		Amount:  req.Amount,
		BizType: req.BizType,
		BizID:   req.BizID,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, budget)
}

// consumeBudget 预算冻结转已用。 | consumeBudget converts frozen budget to used.
func (h *Handler) consumeBudget(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	budgetID, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	var req budgetExecReq
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	budget, err := h.svc.ConsumeBudget(r.Context(), id, budgetID, service.BudgetExecInput{
		Amount:  req.Amount,
		BizType: req.BizType,
		BizID:   req.BizID,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, budget)
}
