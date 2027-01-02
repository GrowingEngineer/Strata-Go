package httpapi

import (
	"net/http"

	"strata/app/workflow/internal/workflow/service"
	"strata/pkg/i18n"
)

// startInstance 发起流程实例。 | startInstance initiates the process instance.
func (h *Handler) startInstance(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	var body service.StartInstInput
	if err := decodeBody(r, &body); err != nil {
		writeErr(w, err)
		return
	}
	detail, err := h.svc.StartInstance(r.Context(), c, body)
	if err != nil {
		writeErr(w, err)
		return
	}
	localizeInstanceDetail(i18n.FromRequest(r), detail)
	writeOK(w, detail)
}

// listInstances 分页查询流程实例。 | listInstances paginates and queries process instances.
func (h *Handler) listInstances(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	filter := service.InstListFilter{
		Status:  queryString(r, "status"),
		ProcKey: queryString(r, "proc_key"),
	}
	resp, err := h.svc.ListInstances(r.Context(), c, filter, pageReq(r))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, resp)
}

// getInstance 查询流程实例详情。 | getInstance queries the process instance details.
func (h *Handler) getInstance(w http.ResponseWriter, r *http.Request) {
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
	detail, err := h.svc.GetInstance(r.Context(), c, id)
	if err != nil {
		writeErr(w, err)
		return
	}
	localizeInstanceDetail(i18n.FromRequest(r), detail)
	writeOK(w, detail)
}

// cancelInstance 撤销流程实例。 | cancelInstance cancels a workflow instance.
func (h *Handler) cancelInstance(w http.ResponseWriter, r *http.Request) {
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
	detail, err := h.svc.CancelInstance(r.Context(), c, id)
	if err != nil {
		writeErr(w, err)
		return
	}
	localizeInstanceDetail(i18n.FromRequest(r), detail)
	writeOK(w, detail)
}
