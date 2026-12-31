package httpapi

import (
	"encoding/json"
	"net/http"

	"platform/app/finance/internal/finance/service"
	"platform/pkg/decimals"
)

// voucherEntryReq 是凭证分录请求体。金额必须以字符串传输。 | voucherEntryReq is the voucher entry request body. Amounts must be transmitted as strings.
type voucherEntryReq struct {
	AccountCode  string          `json:"account_code"`
	Summary      string          `json:"summary"`
	DebitAmount  decimals.Amount `json:"debit_amount"`
	CreditAmount decimals.Amount `json:"credit_amount"`
	AuxJSON      json.RawMessage `json:"aux_json"`
}

// createVoucherReq 是新建凭证请求体。 | createVoucherReq is the request body for creating a new voucher.
type createVoucherReq struct {
	Year    int               `json:"year"`
	Month   int               `json:"month"`
	Summary string            `json:"summary"`
	Entries []voucherEntryReq `json:"entries"`
}

// updateVoucherReq 是修改凭证请求体。 | updateVoucherReq Request body for modifying a voucher.
type updateVoucherReq struct {
	Summary string            `json:"summary"`
	Entries []voucherEntryReq `json:"entries"`
}

// toEntryInputs 把请求体分录转为 service 入参。 | toEntryInputs Convert request body entries to service input parameters.
func toEntryInputs(items []voucherEntryReq) []service.EntryInput {
	out := make([]service.EntryInput, 0, len(items))
	for _, it := range items {
		out = append(out, service.EntryInput{
			AccountCode:  it.AccountCode,
			Summary:      it.Summary,
			DebitAmount:  it.DebitAmount,
			CreditAmount: it.CreditAmount,
			AuxJSON:      it.AuxJSON,
		})
	}
	return out
}

// createVoucher 新建手工凭证（DRAFT）。 | createVoucher creates a manual voucher (DRAFT).
func (h *Handler) createVoucher(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	var req createVoucherReq
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	voucher, err := h.svc.CreateVoucher(r.Context(), id, service.CreateVoucherInput{
		Year:    req.Year,
		Month:   req.Month,
		Summary: req.Summary,
		Entries: toEntryInputs(req.Entries),
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, voucher)
}

// updateVoucher 修改草稿凭证。 | updateVoucher modifies a draft voucher.
func (h *Handler) updateVoucher(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	voucherID, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	var req updateVoucherReq
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	voucher, err := h.svc.UpdateVoucher(r.Context(), id, voucherID, service.UpdateVoucherInput{
		Summary: req.Summary,
		Entries: toEntryInputs(req.Entries),
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, voucher)
}

// postVoucher 凭证过账。 | postVoucher Voucher posting.
func (h *Handler) postVoucher(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	voucherID, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	voucher, err := h.svc.PostVoucher(r.Context(), id, voucherID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, voucher)
}

// voidVoucher 凭证作废。 | voidVoucher Void a voucher.
func (h *Handler) voidVoucher(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	voucherID, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	voucher, err := h.svc.VoidVoucher(r.Context(), id, voucherID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, voucher)
}

// getVoucher 查询凭证详情（含分录）。 | getVoucher queries voucher details (including entries).
func (h *Handler) getVoucher(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	voucherID, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	voucher, err := h.svc.GetVoucher(r.Context(), id, voucherID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, voucher)
}

// listVouchers 分页查询凭证。 | listVouchers queries vouchers with pagination.
func (h *Handler) listVouchers(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	filter := service.VoucherListFilter{
		Year:    queryInt(r, "year"),
		Month:   queryInt(r, "month"),
		Status:  r.URL.Query().Get("status"),
		BizType: r.URL.Query().Get("biz_type"),
		Page:    pageReq(r),
	}
	resp, err := h.svc.ListVouchers(r.Context(), id, filter)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, resp)
}
