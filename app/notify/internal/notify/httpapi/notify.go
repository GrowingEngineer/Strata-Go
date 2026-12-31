package httpapi

import (
	"net/http"
	"strings"

	"platform/app/notify/internal/notify/repo"
	"platform/app/notify/internal/notify/service"
)

// listTemplates 分页查询通知模板。 | listTemplates queries notification templates with pagination.
func (h *Handler) listTemplates(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	q := r.URL.Query()
	f := repo.Filter{Channel: strings.ToUpper(strings.TrimSpace(q.Get("channel"))), Keyword: q.Get("keyword")}
	resp, err := h.svc.ListTemplates(r.Context(), c, f, pageReq(r))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, resp)
}

// createTemplate 新建通知模板。 | createTemplate creates a new notification template.
func (h *Handler) createTemplate(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	var in service.TemplateInput
	if err := decodeBody(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	tpl, err := h.svc.CreateTemplate(r.Context(), c, &in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, tpl)
}

// updateTemplate 更新通知模板。 | updateTemplate Update notification template.
func (h *Handler) updateTemplate(w http.ResponseWriter, r *http.Request) {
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
	var in service.TemplateInput
	if err := decodeBody(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	tpl, err := h.svc.UpdateTemplate(r.Context(), c, id, &in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, tpl)
}

// deleteTemplate 删除通知模板。 | deleteTemplate deletes a notification template.
func (h *Handler) deleteTemplate(w http.ResponseWriter, r *http.Request) {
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
	if err := h.svc.DeleteTemplate(r.Context(), c, id); err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, map[string]any{"id": id, "deleted": true})
}

// send 按模板批量发送通知。 | send sends notifications in bulk according to the template.
func (h *Handler) send(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	var in service.SendInput
	if err := decodeBody(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	res, err := h.svc.Send(r.Context(), c, &in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, res)
}

// listMessages 查询当前登录人的消息列表。 | listMessages queries the message list of the currently logged-in user.
func (h *Handler) listMessages(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	status, err := queryInt8(r, "status")
	if err != nil {
		writeErr(w, err)
		return
	}
	resp, err := h.svc.ListMy(r.Context(), c, status, pageReq(r))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, resp)
}

// unreadCount 查询当前登录人的未读消息数。 | unreadCount queries the number of unread messages for the currently logged-in user.
func (h *Handler) unreadCount(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	data, err := h.svc.UnreadCount(r.Context(), c)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, data)
}

// markRead 标记单条消息已读。 | markRead Marks a single message as read.
func (h *Handler) markRead(w http.ResponseWriter, r *http.Request) {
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
	data, err := h.svc.MarkRead(r.Context(), c, id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, data)
}

// markAllRead 一键全部已读。 | markAllRead marks all as read with one click.
func (h *Handler) markAllRead(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	data, err := h.svc.MarkAllRead(r.Context(), c)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, data)
}
