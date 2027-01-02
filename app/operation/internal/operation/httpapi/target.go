package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"strata/app/operation/internal/operation/repo"
	"strata/app/operation/internal/operation/service"
	"strata/pkg/dbx"
	"strata/pkg/errcode"
	"strata/pkg/i18n"
)

// listTargets 查询经营目标（默认当前年度）。 | listTargets Query business targets (default is the current year).
func (h *Server) listTargets(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	year := 0
	if v, has := queryInt(q, "year"); has {
		year = int(v)
	}
	items, err := h.svc.ListTargets(r.Context(), id, year, queryString(q, "metric_code"))
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: map[string]any{
		"list":  items,
		"total": len(items),
		"year":  year,
	}})
}

// createTarget 创建经营目标（同组织+年度+指标唯一）。 | createTarget Create operational goals (unique within the organization for the year).
func (h *Server) createTarget(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	var in service.CreateTargetInput
	if !decodeBody(w, r, &in) {
		return
	}
	target, err := h.svc.CreateTarget(r.Context(), id, in)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: target})
}

// updateTarget 调整目标值。 | updateTarget Adjust target values.
func (h *Server) updateTarget(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	targetID, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in service.UpdateTargetInput
	if !decodeBody(w, r, &in) {
		return
	}
	target, err := h.svc.UpdateTarget(r.Context(), id, targetID, in)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: target})
}

// targetsAchievement 计算目标达成率。 | targetsAchievement Calculate target achievement rate.
func (h *Server) targetsAchievement(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	query := service.AchievementQuery{MetricCode: queryString(q, "metric_code")}
	if v, has := queryInt(q, "year"); has {
		query.Year = int(v)
	}
	if v, has := queryInt(q, "month"); has {
		if v < 0 || v > 12 {
			writeJSON(w, http.StatusBadRequest, envelope{
				Code:    int(errcode.CodeInvalidArgument),
				Message: i18n.T(i18n.FromRequest(r), "month must be between 0 and 12 (0 means the full year)"),
			})
			return
		}
		query.Month = int(v)
	}
	summary, err := h.svc.TargetsAchievement(r.Context(), id, query)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: summary})
}

// listBizData 分页查询经营数据。 | listBizData Paginate query of business data.
func (h *Server) listBizData(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	f := repo.BizDataFilter{
		MetricCode: queryString(q, "metric_code"),
		Page:       parsePage(q),
	}
	startDate, err := parseDate(q, "start_date")
	if err != nil {
		writeErr(w, r, err)
		return
	}
	endDate, err := parseDate(q, "end_date")
	if err != nil {
		writeErr(w, r, err)
		return
	}
	f.StartDate = startDate
	f.EndDate = endDate
	if v, has := queryInt(q, "org_id"); has {
		f.OrgID = v
	}
	items, total, err := h.svc.ListBizData(r.Context(), id, f)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: dbx.NewPageResp(items, total, f.Page)})
}

// recordBizData 上报经营数据（重复上报返回 40901，overwrite=true 覆盖）。 | recordBizData reports business data (duplicate reports return 40901, overwrite=true to overwrite).
func (h *Server) recordBizData(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	var in service.RecordBizDataInput
	if !decodeBody(w, r, &in) {
		return
	}
	if raw := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("overwrite"))); raw != "" {
		flag, err := strconv.ParseBool(raw)
		if err != nil {
			writeErr(w, r, errcode.New(errcode.CodeInvalidArgument,
				"overwrite only supports true / false"))
			return
		}
		in.Overwrite = flag
	}
	result, err := h.svc.RecordBizData(r.Context(), id, in)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: result})
}

// aggregateBizData 按指标聚合经营数据。 | aggregateBizData Aggregate business data by metrics.
func (h *Server) aggregateBizData(w http.ResponseWriter, r *http.Request) {
	id, ok := h.identity(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	query := service.AggregateQuery{}
	if raw := queryString(q, "metric_code"); raw != "" {
		query.MetricCodes = splitCSV(raw)
	}
	startDate, err := parseDate(q, "start_date")
	if err != nil {
		writeErr(w, r, err)
		return
	}
	endDate, err := parseDate(q, "end_date")
	if err != nil {
		writeErr(w, r, err)
		return
	}
	query.StartDate = startDate
	query.EndDate = endDate
	result, err := h.svc.AggregateBizData(r.Context(), id, query)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{Code: 0, Message: "ok", Data: result})
}

// splitCSV 拆分逗号分隔参数。 | splitCSV Split comma-separated parameters.
func splitCSV(raw string) []string {
	parts := make([]string, 0, 4)
	current := make([]byte, 0, 16)
	flush := func() {
		if len(current) > 0 {
			parts = append(parts, string(current))
			current = current[:0]
		}
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] == ',' {
			flush()
			continue
		}
		if raw[i] == ' ' || raw[i] == '\t' {
			continue
		}
		current = append(current, raw[i])
	}
	flush()
	return parts
}
