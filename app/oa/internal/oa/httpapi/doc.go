package httpapi

import (
	"net/http"

	"platform/app/oa/internal/oa/repo"
	"platform/app/oa/internal/oa/service"
)

// createDoc 新建公文草稿。 | createDoc Create a new official document draft.
// POST /api/v1/oa/docs
func (h *Handler) createDoc(w http.ResponseWriter, r *http.Request) {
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
	var in service.CreateDocInput
	if err := decodeBody(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	doc, err := h.svc.CreateDoc(r.Context(), token, cl, in)
	if err != nil {
		writeErr(w, err)
		return
	}
	doc.DecodeForOutput()
	writeOK(w, doc)
}

// updateDoc 修改公文，仅 DRAFT/REJECTED 且本人可改。 | updateDoc modifies official documents, only DRAFT/REJECTED and can be edited by the individual.
// PUT /api/v1/oa/docs/{id}
func (h *Handler) updateDoc(w http.ResponseWriter, r *http.Request) {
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
	var in service.UpdateDocInput
	if err := decodeBody(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	doc, err := h.svc.UpdateDoc(r.Context(), token, cl, id, in)
	if err != nil {
		writeErr(w, err)
		return
	}
	doc.DecodeForOutput()
	writeOK(w, doc)
}

// submitDoc 提交公文审批。 | submitDoc submits a document for approval.
// POST /api/v1/oa/docs/{id}/submit
func (h *Handler) submitDoc(w http.ResponseWriter, r *http.Request) {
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
	// 允许空请求体：流程编码与表单单据均由服务端兜底。 | Allow empty request body: both process code and form documents default to the service side.
	if r.ContentLength != 0 {
		if err := decodeBody(r, &in); err != nil {
			writeErr(w, err)
			return
		}
	}
	doc, err := h.svc.SubmitDoc(r.Context(), token, cl, id, in)
	if err != nil {
		writeErr(w, err)
		return
	}
	doc.DecodeForOutput()
	writeOK(w, doc)
}

// cancelDoc 撤回公文审批。 | cancelDoc withdraws document approval.
// POST /api/v1/oa/docs/{id}/cancel
func (h *Handler) cancelDoc(w http.ResponseWriter, r *http.Request) {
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
	doc, err := h.svc.CancelDoc(r.Context(), token, cl, id)
	if err != nil {
		writeErr(w, err)
		return
	}
	doc.DecodeForOutput()
	writeOK(w, doc)
}

// archiveDoc 归档公文，仅 APPROVED 可归档。 | archiveDoc archives official documents, only APPROVED can be archived.
// POST /api/v1/oa/docs/{id}/archive
func (h *Handler) archiveDoc(w http.ResponseWriter, r *http.Request) {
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
	doc, err := h.svc.ArchiveDoc(r.Context(), cl, id)
	if err != nil {
		writeErr(w, err)
		return
	}
	doc.DecodeForOutput()
	writeOK(w, doc)
}

// listDocs 分页查询公文，按数据权限过滤。 | listDocs queries documents with pagination, filtered by data permissions.
// GET /api/v1/oa/docs
func (h *Handler) listDocs(w http.ResponseWriter, r *http.Request) {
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
	items, err := h.svc.ListDocs(r.Context(), cl, repo.DocFilter{
		Title:     q.Get("title"),
		DocNo:     q.Get("doc_no"),
		DocType:   q.Get("doc_type"),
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

// getDoc 查询公文详情，含审批时间线与抄送。 | getDoc queries document details, including approval timeline and copies.
// GET /api/v1/oa/docs/{id}
func (h *Handler) getDoc(w http.ResponseWriter, r *http.Request) {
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
	detail, err := h.svc.GetDoc(r.Context(), token, cl, id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, detail)
}
