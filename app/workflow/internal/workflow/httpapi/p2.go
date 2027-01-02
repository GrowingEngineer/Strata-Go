package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"strata/app/workflow/internal/workflow/service"
	"strata/pkg/errcode"
	"strata/pkg/i18n"
)

// getDefForm 返回流程定义绑定的表单定义与 schema。 | getDefForm Return the form definition and schema bound to the workflow definition.
func (h *Handler) getDefForm(w http.ResponseWriter, r *http.Request) {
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
	detail, err := h.svc.GetDefForm(r.Context(), c, id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, detail)
}

// createForm 创建表单定义（JSON Schema）。 | createForm Create form definition (JSON Schema).
func (h *Handler) createForm(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	var body service.CreateFormInput
	if err := decodeBody(r, &body); err != nil {
		writeErr(w, err)
		return
	}
	form, err := h.svc.CreateForm(r.Context(), c, body)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, form)
}

// listForms 分页查询表单定义。 | listForms Paginate and query form definitions.
func (h *Handler) listForms(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	page := pageReq(r)
	normalized := page.Normalize()
	items, err := h.svc.ListForms(r.Context(), c, queryString(r, "code"), normalized.Offset(), normalized.Limit())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, items)
}

// addSignTask 加签：前加签/后加签，原任务保持待处理。 | addSignTask Add sign: pre-sign/post-sign, the original task remains pending.
func (h *Handler) addSignTask(w http.ResponseWriter, r *http.Request) {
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
	var body service.AddSignInput
	if err := decodeBody(r, &body); err != nil {
		writeErr(w, err)
		return
	}
	detail, err := h.svc.AddSignTask(r.Context(), c, id, body)
	if err != nil {
		writeErr(w, err)
		return
	}
	localizeInstanceDetail(i18n.FromRequest(r), detail)
	writeOK(w, detail)
}

// transferTask 转办：把待办转给指定用户。 | transferTask Reassign: transfer the task to a specified user.
func (h *Handler) transferTask(w http.ResponseWriter, r *http.Request) {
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
	var body service.TransferInput
	if err := decodeBody(r, &body); err != nil {
		writeErr(w, err)
		return
	}
	detail, err := h.svc.TransferTask(r.Context(), c, id, body)
	if err != nil {
		writeErr(w, err)
		return
	}
	localizeInstanceDetail(i18n.FromRequest(r), detail)
	writeOK(w, detail)
}

// listCCs 查询我的抄送，read_flag=0/1 可按未读/已读过滤。 | listCCs queries my CCs, read_flag=0/1 can filter by unread/read.
func (h *Handler) listCCs(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	var readFlag *int8
	if raw := queryString(r, "read_flag"); raw != "" {
		parsed, convErr := strconv.Atoi(raw)
		if convErr != nil || (parsed != 0 && parsed != 1) {
			writeErr(w, errcode.New(errcode.CodeInvalidArgument, "read_flag only supports 0 or 1"))
			return
		}
		value := int8(parsed)
		readFlag = &value
	}
	result, err := h.svc.ListCCs(r.Context(), c, readFlag, pageReq(r))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, result)
}

// markCCRead 把一条抄送标记为已读。 | markCCRead Mark a CC as read.
func (h *Handler) markCCRead(w http.ResponseWriter, r *http.Request) {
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
	if err := h.svc.MarkCCRead(r.Context(), c, id); err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, map[string]any{"cc_id": id, "read_flag": 1})
}

// resubmitInstance 驳回后重新提交，复制表单生成新实例并关联原实例。 | After resubmitInstance is rejected, resubmit it by copying the form to create a new instance and link it to the original instance.
func (h *Handler) resubmitInstance(w http.ResponseWriter, r *http.Request) {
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
	var body service.StartInstInput
	if r.ContentLength != 0 {
		if err := decodeBody(r, &body); err != nil && !strings.Contains(err.Error(), "EOF") {
			writeErr(w, err)
			return
		}
	}
	detail, err := h.svc.ResubmitInstance(r.Context(), c, id, body)
	if err != nil {
		writeErr(w, err)
		return
	}
	localizeInstanceDetail(i18n.FromRequest(r), detail)
	writeOK(w, detail)
}
