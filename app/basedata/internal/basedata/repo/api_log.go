package repo

import (
	"context"
	"database/sql"
	"strings"

	"platform/app/basedata/internal/basedata/model"
	"platform/pkg/dbx"
)

// apiLogColumns 是接口调用日志列表查询列（不含大字段 request_param / response_body）。 | apiLogColumns are the columns queried for the API log list (excluding the large request_param / response_body fields).
const apiLogColumns = "id, user_id, username, client_ip, method, path, api_key, module, func_name, status_code, success, duration_ms, error_msg, trace_id, user_agent, create_time"

// apiLogDetailColumns 是详情查询列（含调用参数与返回结果）。 | apiLogDetailColumns are the columns queried for details (including call parameters and response results).
const apiLogDetailColumns = apiLogColumns + ", request_param, response_body"

// APILogFilter 是接口调用日志查询筛选条件，列表、计数与统计共用。 | APILogFilter is the filter criteria for API call log queries, shared by list, count, and statistics queries.
type APILogFilter struct {
	Keyword   string
	Module    string
	Method    string
	APIKey    string
	Success   *bool
	UserID    *int64
	StartTime *int64 // Unix 毫秒，按 create_time >= 过滤 | Unix milliseconds, filter by create_time >=
	EndTime   *int64 // Unix 毫秒，按 create_time < 过滤 | Unix milliseconds, filter by create_time <
	Offset    int
	Limit     int
}

// where 拼装参数化 WHERE 子句。 | where assembles the parameterized WHERE clause.
func (f APILogFilter) where() (string, []any) {
	clauses := make([]string, 0, 8)
	args := make([]any, 0, 12)
	if kw := strings.TrimSpace(f.Keyword); kw != "" {
		like := "%" + escapeLike(kw) + "%"
		clauses = append(clauses, "(path LIKE ? OR func_name LIKE ? OR username LIKE ? OR api_key LIKE ?)")
		args = append(args, like, like, like, like)
	}
	if f.Module != "" {
		clauses = append(clauses, "module = ?")
		args = append(args, f.Module)
	}
	if f.Method != "" {
		clauses = append(clauses, "method = ?")
		args = append(args, strings.ToUpper(f.Method))
	}
	if f.APIKey != "" {
		clauses = append(clauses, "api_key = ?")
		args = append(args, f.APIKey)
	}
	if f.Success != nil {
		if *f.Success {
			clauses = append(clauses, "success = 1")
		} else {
			clauses = append(clauses, "success = 0")
		}
	}
	if f.UserID != nil {
		// user_id=0 表示匿名（未登录）请求，库中以 NULL 存储。 | user_id=0 means anonymous (not signed in) requests, stored as NULL in the database.
		if *f.UserID == 0 {
			clauses = append(clauses, "user_id IS NULL")
		} else {
			clauses = append(clauses, "user_id = ?")
			args = append(args, *f.UserID)
		}
	}
	if f.StartTime != nil {
		clauses = append(clauses, "create_time >= FROM_UNIXTIME(? / 1000)")
		args = append(args, *f.StartTime)
	}
	if f.EndTime != nil {
		clauses = append(clauses, "create_time < FROM_UNIXTIME(? / 1000)")
		args = append(args, *f.EndTime)
	}
	if len(clauses) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(clauses, " AND "), args
}

// escapeLike 转义 LIKE 模式中的通配符（\、%、_）。 | escapeLike escapes wildcards in a LIKE pattern (\ , % , _).
func escapeLike(s string) string {
	return strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(s)
}

// scanAPILog 把一行结果扫描为 APILog；withDetail 为 true 时同时读取参数与返回结果大字段。 | scanAPILog scans one row into APILog; when withDetail is true it also reads the large parameter and response fields.
func scanAPILog(row rowScanner, withDetail bool) (*model.APILog, error) {
	var (
		a         model.APILog
		userID    sql.NullInt64
		username  sql.NullString
		clientIP  sql.NullString
		success   int64
		errMsg    sql.NullString
		traceID   sql.NullString
		userAgent sql.NullString
		reqParam  sql.NullString
		respBody  sql.NullString
	)
	dest := []any{
		&a.ID, &userID, &username, &clientIP, &a.Method, &a.Path, &a.APIKey, &a.Module, &a.FuncName,
		&a.StatusCode, &success, &a.DurationMs, &errMsg, &traceID, &userAgent, &a.CreateTime,
	}
	if withDetail {
		dest = append(dest, &reqParam, &respBody)
	}
	if err := row.Scan(dest...); err != nil {
		return nil, err
	}
	a.UserID = nullInt(userID)
	a.Username = nullStr(username)
	a.ClientIP = nullStr(clientIP)
	a.Success = success != 0
	a.ErrorMsg = nullStr(errMsg)
	a.TraceID = nullStr(traceID)
	a.UserAgent = nullStr(userAgent)
	if withDetail {
		a.RequestParam = nullStr(reqParam)
		a.ResponseBody = nullStr(respBody)
	}
	return &a, nil
}

// ListAPILogs 分页查询接口调用日志，按 create_time、id 倒序，不返回参数与返回结果大字段。 | ListAPILogs paginates API call logs ordered by create_time and id descending, omitting the large parameter and response fields.
func (r *Repo) ListAPILogs(ctx context.Context, q dbx.Querier, f APILogFilter) ([]model.APILog, int64, error) {
	where, args := f.where()
	var total int64
	if err := r.pick(q).QueryRowContext(ctx, "SELECT COUNT(*) FROM sys_api_log"+where, args...).Scan(&total); err != nil {
		return nil, 0, wrapErr(err)
	}
	if total == 0 {
		return nil, 0, nil
	}
	pageArgs := append(append([]any{}, args...), f.Limit, f.Offset)
	rows, err := r.pick(q).QueryContext(ctx,
		"SELECT "+apiLogColumns+" FROM sys_api_log"+where+" ORDER BY create_time DESC, id DESC LIMIT ? OFFSET ?",
		pageArgs...)
	if err != nil {
		return nil, 0, wrapErr(err)
	}
	defer func() { _ = rows.Close() }()

	list := make([]model.APILog, 0, f.Limit)
	for rows.Next() {
		item, scanErr := scanAPILog(rows, false)
		if scanErr != nil {
			return nil, 0, wrapErr(scanErr)
		}
		list = append(list, *item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, wrapErr(err)
	}
	return list, total, nil
}

// GetAPILog 按主键查询单条接口调用日志（含参数与返回结果）。 | GetAPILog fetches one API call log by primary key (including parameters and response result).
func (r *Repo) GetAPILog(ctx context.Context, q dbx.Querier, id int64) (*model.APILog, error) {
	row := r.pick(q).QueryRowContext(ctx,
		"SELECT "+apiLogDetailColumns+" FROM sys_api_log WHERE id = ? ORDER BY create_time DESC LIMIT 1", id)
	item, err := scanAPILog(row, true)
	if err != nil {
		return nil, wrapErr(err)
	}
	return item, nil
}

// APILogSummaryStat 查询总体统计：调用次数、成功/失败数、平均耗时、涉及接口数与用户数。 | APILogSummaryStat queries the overall statistics: total calls, successes/failures, average duration, distinct API count, and distinct user count.
func (r *Repo) APILogSummaryStat(ctx context.Context, q dbx.Querier, f APILogFilter) (*model.APILogSummary, error) {
	where, args := f.where()
	const query = "SELECT COUNT(*), CAST(COALESCE(SUM(success), 0) AS SIGNED), ROUND(COALESCE(AVG(duration_ms), 0), 1), COUNT(DISTINCT api_key), COUNT(DISTINCT COALESCE(user_id, 0)) FROM sys_api_log"
	var s model.APILogSummary
	if err := r.pick(q).QueryRowContext(ctx, query+where, args...).Scan(
		&s.Total, &s.Success, &s.AvgDuration, &s.APICount, &s.UserCount); err != nil {
		return nil, wrapErr(err)
	}
	s.Failed = s.Total - s.Success
	return &s, nil
}

// APILogFuncStats 按功能（归一化接口 api_key）统计访问次数，按调用次数降序取前 limit 条。 | APILogFuncStats counts visits grouped by function (normalized api_key), ordered by call count descending, taking the first limit rows.
func (r *Repo) APILogFuncStats(ctx context.Context, q dbx.Querier, f APILogFilter, limit int) ([]model.APILogFuncStat, error) {
	where, args := f.where()
	query := "SELECT api_key, func_name, module, method, COUNT(*), CAST(COALESCE(SUM(success), 0) AS SIGNED), ROUND(COALESCE(AVG(duration_ms), 0), 1), MAX(create_time) FROM sys_api_log" +
		where + " GROUP BY api_key, func_name, module, method ORDER BY COUNT(*) DESC, api_key ASC LIMIT ?"
	rows, err := r.pick(q).QueryContext(ctx, query, append(args, limit)...)
	if err != nil {
		return nil, wrapErr(err)
	}
	defer func() { _ = rows.Close() }()

	list := make([]model.APILogFuncStat, 0, limit)
	for rows.Next() {
		var st model.APILogFuncStat
		if scanErr := rows.Scan(&st.APIKey, &st.FuncName, &st.Module, &st.Method, &st.Calls, &st.Success, &st.AvgDuration, &st.LastTime); scanErr != nil {
			return nil, wrapErr(scanErr)
		}
		st.Failed = st.Calls - st.Success
		list = append(list, st)
	}
	if err := rows.Err(); err != nil {
		return nil, wrapErr(err)
	}
	return list, nil
}

// APILogUserStats 按用户统计访问次数（未登录请求归入 user_id = 0 一组），按调用次数降序取前 limit 条。 | APILogUserStats counts visits grouped by user (anonymous requests fall into the user_id = 0 group), ordered by call count descending, taking the first limit rows.
func (r *Repo) APILogUserStats(ctx context.Context, q dbx.Querier, f APILogFilter, limit int) ([]model.APILogUserStat, error) {
	where, args := f.where()
	query := "SELECT COALESCE(user_id, 0), COALESCE(MAX(username), ''), COUNT(*), CAST(COALESCE(SUM(success), 0) AS SIGNED), COUNT(DISTINCT api_key), ROUND(COALESCE(AVG(duration_ms), 0), 1), MAX(create_time) FROM sys_api_log" +
		where + " GROUP BY COALESCE(user_id, 0) ORDER BY COUNT(*) DESC, COALESCE(user_id, 0) ASC LIMIT ?"
	rows, err := r.pick(q).QueryContext(ctx, query, append(args, limit)...)
	if err != nil {
		return nil, wrapErr(err)
	}
	defer func() { _ = rows.Close() }()

	list := make([]model.APILogUserStat, 0, limit)
	for rows.Next() {
		var st model.APILogUserStat
		if scanErr := rows.Scan(&st.UserID, &st.Username, &st.Calls, &st.Success, &st.APICount, &st.AvgDuration, &st.LastTime); scanErr != nil {
			return nil, wrapErr(scanErr)
		}
		st.Failed = st.Calls - st.Success
		list = append(list, st)
	}
	if err := rows.Err(); err != nil {
		return nil, wrapErr(err)
	}
	return list, nil
}
