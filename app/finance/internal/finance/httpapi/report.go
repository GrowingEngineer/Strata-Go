package httpapi

import (
	"net/http"

	"strata/pkg/errcode"
)

// trialBalance 返回试算平衡表。 | trialBalance Return trial balance.
// year/month 缺省时取当前年月；with_opening=true 时返回含期初余额的科目余额表。 | year/month Defaults to the current year and month; with_opening=true returns the account balance sheet including the opening balance.
func (h *Handler) trialBalance(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	year := queryInt(r, "year")
	month := queryInt(r, "month")
	withOpening := r.URL.Query().Get("with_opening") == "true" || r.URL.Query().Get("with_opening") == "1"
	if withOpening {
		if year <= 0 || month <= 0 {
			writeErr(w, errcode.New(errcode.CodeInvalidArgument, "year and month are required when with_opening=true"))
			return
		}
		report, err := h.svc.TrialBalanceReport(r.Context(), id, year, month)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeOK(w, report)
		return
	}
	report, err := h.svc.TrialBalance(r.Context(), id, year, month)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, report)
}
