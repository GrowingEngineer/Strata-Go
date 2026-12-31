package httpapi

import (
	"net/http"

	"platform/app/finance/internal/finance/service"
	"platform/pkg/decimals"
	"platform/pkg/jsonx"
)

// verifyInvoiceReq 是发票验真请求体，verify_status 取 PASSED/FAILED，缺省 PASSED。 | verifyInvoiceReq is the invoice verification request body, verify_status takes PASSED/FAILED, default PASSED.
type verifyInvoiceReq struct {
	VerifyStatus string `json:"verify_status"`
}

// createInvoiceReq 是登记发票的请求体。 | createInvoiceReq is the request body for registering invoices.
// 字段与 service.CreateInvoiceInput 的 JSON 约定保持一致， | The fields are consistent with the JSON convention of service.CreateInvoiceInput.
// 仅把 file_id / org_id 换成兼容字符串的 jsonx.Int64。 | Only converts file_id / org_id to jsonx.Int64 compatible string.
type createInvoiceReq struct {
	InvoiceType string          `json:"invoice_type"`
	InvoiceCode string          `json:"invoice_code"`
	InvoiceNo   string          `json:"invoice_no"`
	Amount      decimals.Amount `json:"amount"`
	TaxAmount   decimals.Amount `json:"tax_amount"`
	IssueDate   string          `json:"issue_date"`
	SellerName  string          `json:"seller_name"`
	FileID      *jsonx.Int64    `json:"file_id"`
	OrgID       jsonx.Int64     `json:"org_id"`
}

// createInvoice 登记发票，同租户内发票号唯一（冲突 40901）。 | createInvoice registers an invoice, invoice numbers must be unique within the same tenant (conflict 40901).
func (h *Handler) createInvoice(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	var req createInvoiceReq
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	invoice, err := h.svc.CreateInvoice(r.Context(), id, service.CreateInvoiceInput{
		InvoiceType: req.InvoiceType,
		InvoiceCode: req.InvoiceCode,
		InvoiceNo:   req.InvoiceNo,
		Amount:      req.Amount,
		TaxAmount:   req.TaxAmount,
		IssueDate:   req.IssueDate,
		SellerName:  req.SellerName,
		FileID:      jsonx.Value(req.FileID),
		OrgID:       int64(req.OrgID),
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, invoice)
}

// listInvoices 分页查询发票。 | listInvoices tabbed to query invoices.
func (h *Handler) listInvoices(w http.ResponseWriter, r *http.Request) {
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
	resp, err := h.svc.ListInvoices(r.Context(), id, service.InvoiceListFilter{
		VerifyStatus: r.URL.Query().Get("verify_status"),
		InvoiceNo:    r.URL.Query().Get("invoice_no"),
		StartTime:    start,
		EndTime:      end,
		Page:         pageReq(r),
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, resp)
}

// verifyInvoice 发票验真。 | verifyInvoice Invoice verification.
func (h *Handler) verifyInvoice(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	invoiceID, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	var req verifyInvoiceReq
	if r.ContentLength > 0 {
		if err := decodeBody(r, &req); err != nil {
			writeErr(w, err)
			return
		}
	}
	invoice, err := h.svc.VerifyInvoice(r.Context(), id, invoiceID, service.VerifyInvoiceInput{
		VerifyStatus: req.VerifyStatus,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, invoice)
}
