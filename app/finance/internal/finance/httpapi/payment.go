package httpapi

import (
	"net/http"

	"platform/app/finance/internal/finance/service"
	"platform/pkg/decimals"
	"platform/pkg/jsonx"
)

// paymentReq 是新建付款单的请求体。 | paymentReq is the request body for creating a payment.
// 字段与 service.CreatePaymentInput 的 JSON 约定保持一致， | Fields are consistent with the JSON specification of service.CreatePaymentInput.
// 仅把 org_id 换成兼容字符串的 jsonx.Int64（前端以字符串传输雪花 ID）。 | Only replace org_id with a compatible string in jsonx. Int64 (frontend transmits snowflake ID as a string).
type paymentReq struct {
	BizType      string          `json:"biz_type"`
	BizID        string          `json:"biz_id"`
	PayeeName    string          `json:"payee_name"`
	PayeeAccount string          `json:"payee_account"`
	Amount       decimals.Amount `json:"amount"`
	OrgID        jsonx.Int64     `json:"org_id"`
}

// createPayment 新建付款单（DRAFT），pay_no 由 basedata 取号。 | createPayment Create a new payment order (DRAFT), pay_no is obtained from basedata.
func (h *Handler) createPayment(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	var req paymentReq
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	payment, err := h.svc.CreatePayment(r.Context(), id, service.CreatePaymentInput{
		BizType:      req.BizType,
		BizID:        req.BizID,
		PayeeName:    req.PayeeName,
		PayeeAccount: req.PayeeAccount,
		Amount:       req.Amount,
		OrgID:        int64(req.OrgID),
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, payment)
}

// listPayments 分页查询付款单。 | listPayments performs paginated query of payment records.
func (h *Handler) listPayments(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	resp, err := h.svc.ListPayments(r.Context(), id, service.PaymentListFilter{
		Status: r.URL.Query().Get("status"),
		PayNo:  r.URL.Query().Get("pay_no"),
		Page:   pageReq(r),
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, resp)
}

// submitPayment 提交付款单审批。 | submitPayment Submit payment approval.
func (h *Handler) submitPayment(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	paymentID, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	payment, err := h.svc.SubmitPayment(r.Context(), id, paymentID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, payment)
}

// payPayment 付款完成并生成付款凭证。 | payPayment Complete the payment and generate a payment voucher.
func (h *Handler) payPayment(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	paymentID, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	payment, err := h.svc.PayPayment(r.Context(), id, paymentID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, payment)
}
