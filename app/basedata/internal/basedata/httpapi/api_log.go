package httpapi

import (
	"net/http"
	"strings"

	"strata/app/basedata/internal/basedata/service"
	"strata/pkg/errcode"
)

// parseAPILogFilter 解析接口调用日志列表与统计共用的查询参数。 | parseAPILogFilter parses the query parameters shared by the API call log list and statistics endpoints.
func parseAPILogFilter(r *http.Request) (service.APILogListFilter, error) {
	q := r.URL.Query()
	userID, err := queryInt64(r, "user_id")
	if err != nil {
		return service.APILogListFilter{}, err
	}
	start, err := queryTime(r, "start_time")
	if err != nil {
		return service.APILogListFilter{}, err
	}
	end, err := queryTime(r, "end_time")
	if err != nil {
		return service.APILogListFilter{}, err
	}
	success, err := queryTriBool(r, "success")
	if err != nil {
		return service.APILogListFilter{}, err
	}
	return service.APILogListFilter{
		Keyword:   strings.TrimSpace(q.Get("keyword")),
		Module:    strings.TrimSpace(q.Get("module")),
		Method:    strings.TrimSpace(q.Get("method")),
		APIKey:    strings.TrimSpace(q.Get("api_key")),
		Success:   success,
		UserID:    userID,
		StartTime: start,
		EndTime:   end,
	}, nil
}

// queryTriBool 解析三态布尔查询参数：空表示不限，true/1/yes 表示成功，false/0/no 表示失败。 | queryTriBool parses a tri-state boolean query parameter: empty means unset, true/1/yes means success, false/0/no means failure.
func queryTriBool(r *http.Request, name string) (*bool, error) {
	switch strings.ToLower(strings.TrimSpace(r.URL.Query().Get(name))) {
	case "":
		return nil, nil
	case "true", "1", "yes":
		v := true
		return &v, nil
	case "false", "0", "no":
		v := false
		return &v, nil
	default:
		return nil, errcode.Newf(errcode.CodeInvalidArgument, "query parameter %v must be true or false", name)
	}
}

// listAPILogs 处理 GET /api/v1/basedata/api-logs。 | listAPILogs handles GET /api/v1/basedata/api-logs.
func (h *Handler) listAPILogs(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	filter, err := parseAPILogFilter(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	resp, err := h.svc.ListAPILogs(r.Context(), c, filter, pageReq(r))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, resp)
}

// apiLogStats 处理 GET /api/v1/basedata/api-logs/stats。 | apiLogStats handles GET /api/v1/basedata/api-logs/stats.
func (h *Handler) apiLogStats(w http.ResponseWriter, r *http.Request) {
	c, err := claims(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	filter, err := parseAPILogFilter(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	stats, err := h.svc.APILogStats(r.Context(), c, filter)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, stats)
}

// getAPILog 处理 GET /api/v1/basedata/api-logs/{id}。 | getAPILog handles GET /api/v1/basedata/api-logs/{id}.
func (h *Handler) getAPILog(w http.ResponseWriter, r *http.Request) {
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
	item, err := h.svc.GetAPILog(r.Context(), c, id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeOK(w, item)
}
