package httpapi

import (
	"net/http"

	"strata/pkg/errcode"
)

// initPeriodsReq 是初始化年度会计期间的请求体。 | initPeriodsReq is the request body for initializing annual accounting periods.
type initPeriodsReq struct {
	Year int `json:"year"`
}

// reopenPeriodReq 是反关账请求体，reason 必填。 | reopenPeriodReq is the request body for reopening accounting periods; reason is mandatory.
type reopenPeriodReq struct {
	Reason string `json:"reason"`
}

// listPeriods 查询某年度的会计期间，year 缺省为当前年。 | listPeriods Query accounting periods for a given year, with year defaulting to the current year.
func (h *Handler) listPeriods(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	year := queryInt(r, "year")
	list, err := h.svc.ListPeriods(r.Context(), id, year)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, map[string]any{"items": list, "total": len(list)})
}

// initPeriods 幂等初始化某年度 12 个会计期间。 | initPeriods Idempotently initialize 12 accounting periods for a certain year.
func (h *Handler) initPeriods(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	var req initPeriodsReq
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	list, err := h.svc.InitPeriods(r.Context(), id, req.Year)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, map[string]any{"items": list, "total": len(list)})
}

// closePeriod 关账。 | closePeriod closes a period.
func (h *Handler) closePeriod(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	year, err := pathInt(r, "year")
	if err != nil {
		writeErr(w, err)
		return
	}
	month, err := pathInt(r, "month")
	if err != nil {
		writeErr(w, err)
		return
	}
	period, err := h.svc.ClosePeriod(r.Context(), id, year, month)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, period)
}

// reopenPeriod 反关账，必须给出原因并写入审计日志。 | reopenPeriod reopens the accounting period, a reason must be provided and logged in the audit log.
func (h *Handler) reopenPeriod(w http.ResponseWriter, r *http.Request) {
	id, err := h.identity(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	year, err := pathInt(r, "year")
	if err != nil {
		writeErr(w, err)
		return
	}
	month, err := pathInt(r, "month")
	if err != nil {
		writeErr(w, err)
		return
	}
	var req reopenPeriodReq
	if r.ContentLength > 0 {
		if err := decodeBody(r, &req); err != nil {
			writeErr(w, err)
			return
		}
	} else {
		writeErr(w, errcode.New(errcode.CodeInvalidArgument, "reason is required when reversing period close"))
		return
	}
	period, err := h.svc.ReopenPeriod(r.Context(), id, year, month, req.Reason)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, period)
}
