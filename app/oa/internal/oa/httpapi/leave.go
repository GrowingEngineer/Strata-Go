package httpapi

import (
	"net/http"

	"platform/app/oa/internal/oa/repo"
	"platform/app/oa/internal/oa/service"
)

// createLeave 提交请假申请：类型校验、天数自动计算、取号落库。 | createLeave submits leave requests: type verification, automatic calculation of days, number retrieval and storage.
// POST /api/v1/oa/leaves
func (h *Handler) createLeave(w http.ResponseWriter, r *http.Request) {
	cl, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	token, err := bearerToken(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	var in service.CreateLeaveInput
	if err := decodeBody(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	leave, err := h.svc.CreateLeave(r.Context(), token, cl, in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, leave)
}

// submitLeave 提交请假审批。 | submitLeave submits a leave request for approval.
// POST /api/v1/oa/leaves/{id}/submit
func (h *Handler) submitLeave(w http.ResponseWriter, r *http.Request) {
	cl, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	token, err := bearerToken(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	in := service.SubmitInput{}
	if r.ContentLength != 0 {
		if err := decodeBody(r, &in); err != nil {
			writeErr(w, err)
			return
		}
	}
	leave, err := h.svc.SubmitLeave(r.Context(), token, cl, id, in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, leave)
}

// cancelLeave 撤销请假申请。 | cancelLeave cancels leave applications.
// POST /api/v1/oa/leaves/{id}/cancel
func (h *Handler) cancelLeave(w http.ResponseWriter, r *http.Request) {
	cl, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	token, err := bearerToken(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	leave, err := h.svc.CancelLeave(r.Context(), token, cl, id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, leave)
}

// listLeaves 分页查询请假单，按数据权限过滤。 | listLeaves paginates the leave requests, filtered according to data permissions.
// GET /api/v1/oa/leaves
func (h *Handler) listLeaves(w http.ResponseWriter, r *http.Request) {
	cl, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	start, end, err := timeRange(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	q := r.URL.Query()
	items, err := h.svc.ListLeaves(r.Context(), cl, repo.LeaveFilter{
		LeaveType: q.Get("leave_type"),
		BillNo:    q.Get("bill_no"),
		Status:    q.Get("status"),
		StartTime: start,
		EndTime:   end,
		Page:      pageReq(r),
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, items)
}

// leaveStats 请假统计：按状态、按月聚合。 | leaveStats: Leave statistics aggregated by status and month.
// GET /api/v1/oa/leaves/stats
func (h *Handler) leaveStats(w http.ResponseWriter, r *http.Request) {
	cl, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	start, end, err := timeRange(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	q := r.URL.Query()
	stats, err := h.svc.Stats(r.Context(), cl, repo.LeaveFilter{
		LeaveType: q.Get("leave_type"),
		StartTime: start,
		EndTime:   end,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, stats)
}

// getLeave 查询请假单详情，含审批时间线与抄送。 | getLeave queries leave request details, including approval timeline and CC information.
// GET /api/v1/oa/leaves/{id}
func (h *Handler) getLeave(w http.ResponseWriter, r *http.Request) {
	cl, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	token, err := bearerToken(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	detail, err := h.svc.GetLeave(r.Context(), token, cl, id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, detail)
}
