package httpapi

import (
	"net/http"
	"strings"

	"strata/app/basedata/internal/basedata/service"
	"strata/pkg/errcode"
)

// listDicts 处理 GET /api/v1/basedata/dicts。 | listDicts handles GET /api/v1/basedata/dicts.
func (h *Handler) listDicts(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	filter := service.DictListFilter{
		DictCode: strings.TrimSpace(r.URL.Query().Get("dict_code")),
		DictName: strings.TrimSpace(r.URL.Query().Get("dict_name")),
	}
	resp, err := h.svc.ListDicts(r.Context(), c, filter, pageReq(r))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, resp)
}

// createDict 处理 POST /api/v1/basedata/dicts。 | createDict handles POST /api/v1/basedata/dicts.
func (h *Handler) createDict(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	var in service.CreateDictInput
	if err := decodeBody(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	dict, err := h.svc.CreateDict(r.Context(), c, in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, dict)
}

// updateDict 处理 PUT /api/v1/basedata/dicts/{id}。 | updateDict handles PUT /api/v1/basedata/dicts/{id}.
func (h *Handler) updateDict(w http.ResponseWriter, r *http.Request) {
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
	var in service.UpdateDictInput
	if err := decodeBody(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	dict, err := h.svc.UpdateDict(r.Context(), c, id, in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, dict)
}

// deleteDict 处理 DELETE /api/v1/basedata/dicts/{id}。 | deleteDict handles DELETE /api/v1/basedata/dicts/{id}.
func (h *Handler) deleteDict(w http.ResponseWriter, r *http.Request) {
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
	if err := h.svc.DeleteDict(r.Context(), c, id); err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, map[string]any{"id": id, "deleted": true})
}

// listDictItems 处理 GET /api/v1/basedata/dicts/{code}/items。 | listDictItems handles GET /api/v1/basedata/dicts/{code}/items.
func (h *Handler) listDictItems(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	code := r.PathValue("code")
	items, err := h.svc.ListDictItems(r.Context(), c, code, queryBool(r, "include_disabled"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, map[string]any{"dict_code": code, "items": items, "total": len(items)})
}

// batchDictItems 处理 GET /api/v1/basedata/dicts/batch?codes=a,b,c。 | batchDictItems handles GET /api/v1/basedata/dicts/batch?codes=a,b,c.
func (h *Handler) batchDictItems(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	raw := strings.TrimSpace(r.URL.Query().Get("codes"))
	if raw == "" {
		writeErr(w, errcode.New(errcode.CodeInvalidArgument, "codes query parameter cannot be empty"))
		return
	}
	result, err := h.svc.BatchDictItems(r.Context(), c, strings.Split(raw, ","), queryBool(r, "include_disabled"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, result)
}

// createDictItem 处理 POST /api/v1/basedata/dicts/{code}/items。 | createDictItem handles POST /api/v1/basedata/dicts/{code}/items.
func (h *Handler) createDictItem(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	var in service.CreateItemInput
	if err := decodeBody(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	item, err := h.svc.CreateDictItem(r.Context(), c, r.PathValue("code"), in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, item)
}

// updateDictItem 处理 PUT /api/v1/basedata/items/{id}。 | updateDictItem handles PUT /api/v1/basedata/items/{id}.
func (h *Handler) updateDictItem(w http.ResponseWriter, r *http.Request) {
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
	var in service.UpdateItemInput
	if err := decodeBody(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	item, err := h.svc.UpdateDictItem(r.Context(), c, id, in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, item)
}

// deleteDictItem 处理 DELETE /api/v1/basedata/items/{id}。 | deleteDictItem handles DELETE /api/v1/basedata/items/{id}.
func (h *Handler) deleteDictItem(w http.ResponseWriter, r *http.Request) {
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
	if err := h.svc.DeleteDictItem(r.Context(), c, id); err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, map[string]any{"id": id, "deleted": true})
}
