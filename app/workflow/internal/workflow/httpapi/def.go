package httpapi

import (
	"net/http"

	"strata/app/workflow/internal/workflow/service"
	"strata/pkg/i18n"
)

// createDef 创建流程定义。 | createDef Create process definition.
func (h *Handler) createDef(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	var body service.CreateDefInput
	if err := decodeBody(r, &body); err != nil {
		writeErr(w, err)
		return
	}
	detail, err := h.svc.CreateDef(r.Context(), c, body)
	if err != nil {
		writeErr(w, err)
		return
	}
	localizeDefDetail(i18n.FromRequest(r), detail)
	writeOK(w, detail)
}

// listDefs 分页查询流程定义。 | listDefs paginates the query of process definitions.
func (h *Handler) listDefs(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	filter := service.DefListFilter{
		ProcKey:     queryString(r, "proc_key"),
		Status:      queryString(r, "status"),
		OwnerSystem: queryString(r, "owner_system"),
	}
	resp, err := h.svc.ListDefs(r.Context(), c, filter, pageReq(r))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, resp)
}

// getDef 查询流程定义详情。 | getDef Query workflow definition details.
func (h *Handler) getDef(w http.ResponseWriter, r *http.Request) {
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
	detail, err := h.svc.GetDef(r.Context(), c, id)
	if err != nil {
		writeErr(w, err)
		return
	}
	localizeDefDetail(i18n.FromRequest(r), detail)
	writeOK(w, detail)
}

// publishDef 发布流程定义。 | publishDef Publish process definition.
func (h *Handler) publishDef(w http.ResponseWriter, r *http.Request) {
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
	detail, err := h.svc.PublishDef(r.Context(), c, id)
	if err != nil {
		writeErr(w, err)
		return
	}
	localizeDefDetail(i18n.FromRequest(r), detail)
	writeOK(w, detail)
}

// offlineDef 停用流程定义。 | offlineDef Disable process definition.
func (h *Handler) offlineDef(w http.ResponseWriter, r *http.Request) {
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
	detail, err := h.svc.OfflineDef(r.Context(), c, id)
	if err != nil {
		writeErr(w, err)
		return
	}
	localizeDefDetail(i18n.FromRequest(r), detail)
	writeOK(w, detail)
}
