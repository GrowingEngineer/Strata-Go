package httpapi

import (
	"net"
	"net/http"
	"strings"

	"platform/app/basedata/internal/basedata/service"
)

// createAuditLog 处理 POST /api/v1/basedata/audit-logs。 | createAuditLog handles POST /api/v1/basedata/audit-logs.
// user_id / org_id 默认取令牌，未传 ip 时按请求来源补全。 | user_id / org_id default to the token; if ip is not provided, it is filled based on the request source.
func (h *Handler) createAuditLog(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	var in service.CreateAuditInput
	if err := decodeBody(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	if strings.TrimSpace(in.IP) == "" {
		in.IP = clientIP(r)
	}
	entry, err := h.svc.WriteAudit(r.Context(), c, in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, entry)
}

// listAuditLogs 处理 GET /api/v1/basedata/audit-logs。 | listAuditLogs handles GET /api/v1/basedata/audit-logs.
func (h *Handler) listAuditLogs(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	userID, err := queryInt64(r, "user_id")
	if err != nil {
		writeErr(w, err)
		return
	}
	start, err := queryTime(r, "start_time")
	if err != nil {
		writeErr(w, err)
		return
	}
	end, err := queryTime(r, "end_time")
	if err != nil {
		writeErr(w, err)
		return
	}
	filter := service.AuditListFilter{
		UserID:    userID,
		Module:    strings.TrimSpace(r.URL.Query().Get("module")),
		Action:    strings.TrimSpace(r.URL.Query().Get("action")),
		StartTime: start,
		EndTime:   end,
	}
	resp, err := h.svc.ListAudits(r.Context(), c, filter, pageReq(r))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, resp)
}

// clientIP 从请求中提取客户端 IP，优先取反向代理透传头。 | clientIP extracts the client IP from the request, favoring the reverse proxy forwarded headers.
func clientIP(r *http.Request) string {
	if v := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); v != "" {
		if idx := strings.IndexByte(v, ','); idx > 0 {
			v = strings.TrimSpace(v[:idx])
		}
		if len(v) <= 64 {
			return v
		}
		return v[:64]
	}
	if v := strings.TrimSpace(r.Header.Get("X-Real-IP")); v != "" {
		return v
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
