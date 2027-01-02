package httpapi

import (
	"net/http"

	"strata/app/workflow/internal/workflow/service"
	"strata/pkg/i18n"
)

// listTodo 查询我的待办。 | listTodo Query my pending tasks.
func (h *Handler) listTodo(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	resp, err := h.svc.ListTodo(r.Context(), c, pageReq(r))
	if err != nil {
		writeErr(w, err)
		return
	}
	localizeTasks(i18n.FromRequest(r), resp.List)
	writeOK(w, resp)
}

// listDone 查询我的已办。 | listDone Query my completed tasks.
func (h *Handler) listDone(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	resp, err := h.svc.ListDone(r.Context(), c, pageReq(r))
	if err != nil {
		writeErr(w, err)
		return
	}
	localizeTasks(i18n.FromRequest(r), resp.List)
	writeOK(w, resp)
}

// approveTask 审批通过。 | approveTask Approve task.
func (h *Handler) approveTask(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	var body service.CheckInput
	if err := decodeBody(r, &body); err != nil {
		writeErr(w, err)
		return
	}
	detail, err := h.svc.ApproveTask(r.Context(), c, id, body)
	if err != nil {
		writeErr(w, err)
		return
	}
	localizeInstanceDetail(i18n.FromRequest(r), detail)
	writeOK(w, detail)
}

// rejectTask 审批驳回。 | rejectTask Approval rejected.
func (h *Handler) rejectTask(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	var body service.CheckInput
	if err := decodeBody(r, &body); err != nil {
		writeErr(w, err)
		return
	}
	detail, err := h.svc.RejectTask(r.Context(), c, id, body)
	if err != nil {
		writeErr(w, err)
		return
	}
	localizeInstanceDetail(i18n.FromRequest(r), detail)
	writeOK(w, detail)
}
