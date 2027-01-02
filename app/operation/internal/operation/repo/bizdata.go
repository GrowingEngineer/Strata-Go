package repo

import (
	"context"
	"encoding/json"

	"strata/app/operation/internal/operation/model"
	"strata/pkg/authx"
	"strata/pkg/dbx"
	"strata/pkg/decimals"
)

// CreateBizData 写入一条经营数据。 | CreateBizData Write a business data record.
func (r *Repo) CreateBizData(ctx context.Context, q dbx.Querier, d *model.BizData) error {
	id := mustID()
	const query = "INSERT INTO op_biz_data (id, tenant_id, org_id, metric_code, biz_date, `value`, source, dim_json, " +
		"create_time) VALUES (?,?,?,?,?,?,?,?,NOW(3))"
	var dim any
	if len(d.DimJSON) > 0 {
		dim = string(d.DimJSON)
	}
	if _, err := q.ExecContext(ctx, query, id, d.TenantID, d.OrgID, d.MetricCode, d.BizDate, d.Value,
		d.Source, dim); err != nil {
		return mapRepoErr(err, "", "operating data for this organization and metric has already been reported today")
	}
	d.ID = id
	return nil
}

// scanBizData 按 bizDataColumns 顺序读取一行经营数据。 | scanBizData reads a row of business data according to the order of bizDataColumns.
func scanBizData(row interface{ Scan(dest ...any) error }) (*model.BizData, error) {
	var (
		d   model.BizData
		dim []byte
	)
	if err := row.Scan(&d.ID, &d.TenantID, &d.OrgID, &d.MetricCode, &d.BizDate, &d.Value, &d.Source,
		&dim, &d.CreateTime); err != nil {
		return nil, err
	}
	if len(dim) > 0 {
		d.DimJSON = json.RawMessage(dim)
	}
	return &d, nil
}

// GetBizData 读取单条经营数据。 | GetBizData Read a single piece of business data.
func (r *Repo) GetBizData(ctx context.Context, q dbx.Querier, tenantID, id int64) (*model.BizData, error) {
	const query = "SELECT " + bizDataColumns + " FROM op_biz_data WHERE tenant_id = ? AND id = ?"
	d, err := scanBizData(q.QueryRowContext(ctx, query, tenantID, id))
	if err != nil {
		return nil, mapRepoErr(err, "operating data does not exist", "")
	}
	return d, nil
}

// LockBizDataByKey 以行锁读取「组织 + 指标 + 日期」维度的经营数据，供覆盖上报使用。 | LockBizDataByKey Read operational data by row lock for the "organization, metric, date" dimension for reporting overrides.
func (r *Repo) LockBizDataByKey(
	ctx context.Context,
	q dbx.Querier,
	tenantID, orgID int64,
	metricCode string,
	bizDate model.Date,
) (*model.BizData, error) {
	const query = "SELECT " + bizDataColumns + " FROM op_biz_data " +
		"WHERE tenant_id = ? AND org_id = ? AND metric_code = ? AND biz_date = ? FOR UPDATE"
	d, err := scanBizData(q.QueryRowContext(ctx, query, tenantID, orgID, metricCode, bizDate))
	if err != nil {
		return nil, mapRepoErr(err, "operating data does not exist", "")
	}
	return d, nil
}

// UpdateBizDataValue 覆盖已有经营数据的数值、来源与维度。 | UpdateBizDataValue Overwrite the values, sources, and dimensions of existing business data.
func (r *Repo) UpdateBizDataValue(
	ctx context.Context,
	q dbx.Querier,
	id int64,
	value decimals.Amount,
	source string,
	dim json.RawMessage,
) error {
	var dimValue any
	if len(dim) > 0 {
		dimValue = string(dim)
	}
	const query = "UPDATE op_biz_data SET `value` = ?, source = ?, dim_json = ? WHERE id = ?"
	_, err := q.ExecContext(ctx, query, value, source, dimValue, id)
	return mapRepoErr(err, "", "")
}

// BizDataFilter 是经营数据列表筛选条件。 | BizDataFilter is the filter condition for the business data list.
type BizDataFilter struct {
	MetricCode string
	StartDate  model.Date
	EndDate    model.Date
	Scope      authx.OrgFilter
	OrgID      int64
	Page       dbx.PageReq
}

// bizDataWhere 组装经营数据的公共过滤条件。 | bizDataWhere Assemble common filter conditions for business data.
func (r *Repo) bizDataWhere(tenantID int64, f BizDataFilter) (string, []any) {
	cond, args, visible := scopeConditionOrgOnly(f.Scope, f.OrgID, "org_id")
	if !visible {
		cond = " AND 1 = 0"
		args = nil
	}
	where := " WHERE tenant_id = ?" + cond
	params := append([]any{tenantID}, args...)
	if f.MetricCode != "" {
		where += " AND metric_code = ?"
		params = append(params, f.MetricCode)
	}
	if !f.StartDate.IsZero() {
		where += " AND biz_date >= ?"
		params = append(params, f.StartDate)
	}
	if !f.EndDate.IsZero() {
		where += " AND biz_date <= ?"
		params = append(params, f.EndDate)
	}
	return where, params
}

// ListBizData 分页查询经营数据。 | ListBizData Paginate query operational data.
func (r *Repo) ListBizData(ctx context.Context, tenantID int64, f BizDataFilter) ([]model.BizData, int64, error) {
	where, params := r.bizDataWhere(tenantID, f)
	var total int64
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM op_biz_data"+where, params...).Scan(&total); err != nil {
		return nil, 0, mapRepoErr(err, "", "")
	}
	page := f.Page.Normalize()
	query := "SELECT " + bizDataColumns + " FROM op_biz_data" + where + " ORDER BY biz_date DESC, id DESC LIMIT ? OFFSET ?"
	rows, err := r.db.QueryContext(ctx, query, append(params, page.Limit(), page.Offset())...)
	if err != nil {
		return nil, 0, mapRepoErr(err, "", "")
	}
	defer rows.Close()
	list := make([]model.BizData, 0, page.Limit())
	for rows.Next() {
		d, serr := scanBizData(rows)
		if serr != nil {
			return nil, 0, mapRepoErr(serr, "", "")
		}
		list = append(list, *d)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapRepoErr(err, "", "")
	}
	return list, total, nil
}

// AggregateBizData 按指标聚合区间内的经营数据（sum / avg / count）。 | AggregateBizData Aggregate business data within a range by indicators (sum / avg / count).
// metricCodes 为空时返回空结果（目标达成场景总是带指标清单）。 | Returns an empty result when metricCodes is empty (the goal achievement scenario always comes with a list of metrics).
func (r *Repo) AggregateBizData(
	ctx context.Context,
	tenantID int64,
	f BizDataFilter,
	metricCodes []string,
) (map[string]model.MetricAggregate, error) {
	result := make(map[string]model.MetricAggregate, len(metricCodes))
	if len(metricCodes) == 0 {
		return result, nil
	}
	where, params := r.bizDataWhere(tenantID, f)
	placeholders, inArgs := buildStringInClause(metricCodes)
	where += " AND metric_code IN (" + placeholders + ")"
	params = append(params, inArgs...)
	query := "SELECT metric_code, COALESCE(SUM(`value`),0) AS sum_value, COALESCE(AVG(`value`),0) AS avg_value, " +
		"COUNT(*)" + " FROM op_biz_data" + where + " GROUP BY metric_code"
	rows, err := r.db.QueryContext(ctx, query, params...)
	if err != nil {
		return nil, mapRepoErr(err, "", "")
	}
	defer rows.Close()
	for rows.Next() {
		var item model.MetricAggregate
		if err := rows.Scan(&item.MetricCode, &item.Sum, &item.Avg, &item.Count); err != nil {
			return nil, mapRepoErr(err, "", "")
		}
		result[item.MetricCode] = item
	}
	if err := rows.Err(); err != nil {
		return nil, mapRepoErr(err, "", "")
	}
	return result, nil
}

// AggregateBizDataByOrg 按「组织 + 指标」聚合区间内的经营数据（sum）。 | AggregateBizDataByOrg Aggregate business data within a range by "organization   metric" (sum).
// 目标达成率需要把目标值对齐到目标所属组织自身的实际值，因此这里保留 org_id 维度。 | Target achievement rate requires aligning target values to the actual values of the organization to which the target belongs, so the org_id dimension is retained here.
func (r *Repo) AggregateBizDataByOrg(
	ctx context.Context,
	tenantID int64,
	f BizDataFilter,
	metricCodes []string,
) (map[int64]map[string]decimals.Amount, error) {
	result := make(map[int64]map[string]decimals.Amount, 8)
	if len(metricCodes) == 0 {
		return result, nil
	}
	where, params := r.bizDataWhere(tenantID, f)
	placeholders, inArgs := buildStringInClause(metricCodes)
	where += " AND metric_code IN (" + placeholders + ")"
	params = append(params, inArgs...)
	query := "SELECT org_id, metric_code, COALESCE(SUM(`value`),0) FROM op_biz_data" + where +
		" GROUP BY org_id, metric_code"
	rows, err := r.db.QueryContext(ctx, query, params...)
	if err != nil {
		return nil, mapRepoErr(err, "", "")
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			orgID  int64
			code   string
			sumVal decimals.Amount
		)
		if err := rows.Scan(&orgID, &code, &sumVal); err != nil {
			return nil, mapRepoErr(err, "", "")
		}
		byMetric, ok := result[orgID]
		if !ok {
			byMetric = make(map[string]decimals.Amount, len(metricCodes))
			result[orgID] = byMetric
		}
		byMetric[code] = sumVal
	}
	if err := rows.Err(); err != nil {
		return nil, mapRepoErr(err, "", "")
	}
	return result, nil
}

// buildStringInClause 生成字符串 IN 占位符与参数。 | buildStringInClause Generate string IN placeholders and parameters.
func buildStringInClause(values []string) (string, []any) {
	args := make([]any, 0, len(values))
	for _, v := range values {
		args = append(args, v)
	}
	placeholders := ""
	for i := range values {
		if i > 0 {
			placeholders += ","
		}
		placeholders += "?"
	}
	return placeholders, args
}

// DistinctMetrics 查询区间内出现过的指标编码（用于聚合未指定指标时枚举口径）。 | DistinctMetrics queries the metric codes that have appeared within the interval (used to enumerate the scope when aggregating unspecified metrics).
func (r *Repo) DistinctMetrics(ctx context.Context, tenantID int64, f BizDataFilter) ([]string, error) {
	where, args := r.bizDataWhere(tenantID, f)
	if where == "" {
		return []string{}, nil
	}
	q := "SELECT DISTINCT metric_code FROM op_biz_data " + where + " ORDER BY metric_code"
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, mapRepoErr(err, "op_biz_data", "query metric code")
	}
	defer func() { _ = rows.Close() }()
	codes := make([]string, 0, 16)
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, mapRepoErr(err, "op_biz_data", "read metric code")
		}
		codes = append(codes, code)
	}
	if err := rows.Err(); err != nil {
		return nil, mapRepoErr(err, "op_biz_data", "read metric code")
	}
	return codes, nil
}
