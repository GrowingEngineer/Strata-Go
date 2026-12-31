package service

import (
	"context"
	"strings"
	"time"

	"platform/app/bi/internal/bi/model"
	"platform/app/bi/internal/bi/repo"
	"platform/pkg/dbx"
	"platform/pkg/decimals"
	"platform/pkg/errcode"
)

// ETL 内置任务落地使用的指标编码（与 ETL 服务约定一致）。 | The indicator code used for ETL built-in task implementation (consistent with ETL service agreements).
const (
	MetricContractAmount = "operation_contract_amount"
	MetricProjectRevenue = "REVENUE"
	MetricExpenseAmount  = "finance_expense_amount"
	MetricPaymentAmount  = "finance_payment_amount"
)

// QueryRequest 是取数请求参数。 | QueryRequest is the parameter for data retrieval requests.
type QueryRequest struct {
	MetricCode  string
	Start       string
	End         string
	Granularity string
	Agg         string
	OrgID       int64
}

// QueryResult 组装口径说明与聚合结果。 | QueryResult assembles the scope descriptions and aggregation results.
func (s *Service) buildQueryResult(def *model.MetricDef, granularity, agg string, start, end time.Time, res *repo.AggregateResult) *model.QueryResult {
	series := make([]model.SeriesPoint, 0, len(res.Series))
	for _, point := range res.Series {
		series = append(series, model.SeriesPoint{StatDate: point.StatDate, Value: point.Value})
	}
	caliber := "按 biz_date 分桶，" + aggLabel(agg) + " 聚合 ClickHouse bi_detail 明细"
	if res.Source == "clickhouse.bi_agg" {
		caliber = "按 stat_date 读 ClickHouse bi_agg 聚合表（ETL 预聚合 " + agg + "，FINAL 去重）"
	}
	if def.CaliberDesc != nil && strings.TrimSpace(*def.CaliberDesc) != "" {
		caliber = strings.TrimSpace(*def.CaliberDesc) + "；" + caliber
	}
	unit := ""
	if def.Unit != nil {
		unit = *def.Unit
	}
	return &model.QueryResult{
		MetricCode:  def.MetricCode,
		MetricName:  def.Name,
		Unit:        unit,
		Caliber:     caliber,
		Granularity: strings.ToLower(granularity),
		Agg:         strings.ToLower(agg),
		Start:       start.Format(model.DateLayout),
		End:         end.Format(model.DateLayout),
		Total:       res.Total,
		Series:      series,
		RowCount:    res.RowCount,
		Source:      res.Source,
	}
}

// aggLabel 返回聚合方式的中文口径描述。 | aggLabel returns a Chinese description of the aggregation method.
func aggLabel(agg string) string {
	switch agg {
	case model.AggSum:
		return "求和"
	case model.AggAvg:
		return "均值"
	case model.AggCount:
		return "计数"
	case model.AggMax:
		return "取最大值"
	default:
		return agg
	}
}

// Query 按指标口径查询聚合结果（GET /query）。 | Query: Query aggregated results by metric criteria (GET /query).
func (s *Service) Query(ctx context.Context, id *Identity, req QueryRequest) (*model.QueryResult, error) {
	if id == nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "缺少登录信息")
	}
	def, err := s.metricWhitelist(ctx, id.TenantID, req.MetricCode)
	if err != nil {
		return nil, err
	}
	start, end, err := resolveRange(req.Start, req.End)
	if err != nil {
		return nil, err
	}
	granularity, err := normalizeGranularity(req.Granularity)
	if err != nil {
		return nil, err
	}
	agg, err := normalizeAgg(req.Agg)
	if err != nil {
		return nil, err
	}
	orgIDs, err := filterByOrg(req.OrgID, id.OrgIDs())
	if err != nil {
		return nil, err
	}
	res, err := s.ch.Aggregate(ctx, id.TenantID, def.MetricCode, start, end, granularity, agg, orgIDs)
	if err != nil {
		return nil, errcode.From(err)
	}
	return s.buildQueryResult(def, granularity, agg, start, end, res), nil
}

// Series 返回时间序列数组（GET /query/series），口径与 Query 一致，仅结构更精简。 | Series returns a time series array (GET /query/series), with the same caliber as Query, but the structure is more streamlined.
func (s *Service) Series(ctx context.Context, id *Identity, req QueryRequest) (*model.QueryResult, error) {
	return s.Query(ctx, id, req)
}

// Compare 计算环比：以当前区间长度为步长向前回溯 periods 个区间，逐一取总量对比。 | Compare calculates sequential ratio: it looks back periods intervals from the current interval length, comparing total amounts one by one.
func (s *Service) Compare(ctx context.Context, id *Identity, req QueryRequest, periods int) (*model.CompareResult, error) {
	if id == nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "缺少登录信息")
	}
	if periods <= 0 {
		periods = model.DefaultComparePeriods
	}
	if periods > model.MaxComparePeriods {
		return nil, errcode.New(errcode.CodeInvalidArgument, "periods 最大支持 12")
	}
	def, err := s.metricWhitelist(ctx, id.TenantID, req.MetricCode)
	if err != nil {
		return nil, err
	}
	start, end, err := resolveRange(req.Start, req.End)
	if err != nil {
		return nil, err
	}
	agg, err := normalizeAgg(req.Agg)
	if err != nil {
		return nil, err
	}
	orgIDs, err := filterByOrg(req.OrgID, id.OrgIDs())
	if err != nil {
		return nil, err
	}
	span := end.Sub(start)
	result := &model.CompareResult{
		MetricCode: def.MetricCode,
		MetricName: def.Name,
		Agg:        strings.ToLower(agg),
		Periods:    make([]model.ComparePeriod, 0, periods),
	}
	if def.Unit != nil {
		result.Unit = *def.Unit
	}
	for i := 0; i < periods; i++ {
		pEnd := end.Add(-time.Duration(i) * span)
		pStart := start.Add(-time.Duration(i) * span)
		res, err := s.ch.Aggregate(ctx, id.TenantID, def.MetricCode, pStart, pEnd, model.GranularityMonth, agg, orgIDs)
		if err != nil {
			return nil, errcode.From(err)
		}
		result.Periods = append(result.Periods, model.ComparePeriod{
			Start: pStart.Format(model.DateLayout),
			End:   pEnd.Format(model.DateLayout),
			Value: res.Total,
		})
	}
	result.Current = result.Periods[0].Value
	if len(result.Periods) > 1 {
		result.Previous = result.Periods[1].Value
	} else {
		result.Previous = decimals.FromInt(0)
	}
	result.Diff = result.Current.Sub(result.Previous)
	result.ChangeRate = changeRate(result.Diff, result.Previous)
	return result, nil
}

// changeRate 计算环比变化率（百分比字符串，保留两位小数）。 | changeRate calculates the sequential change rate (percentage string, keeping two decimal places).
func changeRate(diff, previous decimals.Amount) string {
	if previous.IsZero() {
		if diff.IsZero() {
			return "0.00%"
		}
		return "—"
	}
	rate, err := diff.Div(previous)
	if err != nil {
		return "—"
	}
	return rate.MulInt(100).Round(2).StringFixed(2) + "%"
}

// DetailRequest 是明细分页查询参数。 | DetailRequest is a detail pagination query parameter.
type DetailRequest struct {
	MetricCode string
	Start      string
	End        string
	OrgID      int64
	Page       int
	PageSize   int
}

// Detail 分页查询明细，单次最多 500 行、服务端 5 秒超时。 | Detail paginated query details, up to 500 rows per request, server-side 5-second timeout.
func (s *Service) Detail(ctx context.Context, id *Identity, req DetailRequest) (*dbx.PageResp[model.DetailRow], error) {
	if id == nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "缺少登录信息")
	}
	def, err := s.metricWhitelist(ctx, id.TenantID, req.MetricCode)
	if err != nil {
		return nil, err
	}
	start, end, err := resolveRange(req.Start, req.End)
	if err != nil {
		return nil, err
	}
	orgIDs, err := filterByOrg(req.OrgID, id.OrgIDs())
	if err != nil {
		return nil, err
	}
	page := dbx.PageReq{Page: req.Page, PageSize: req.PageSize}.Normalize()
	if page.PageSize > model.DetailRowLimit {
		page.PageSize = model.DetailRowLimit
	}
	queryCtx, cancel := context.WithTimeout(ctx, model.DetailTimeout)
	defer cancel()
	list, total, err := s.ch.ListDetail(queryCtx, repo.DetailFilter{
		TenantID:   id.TenantID,
		MetricCode: def.MetricCode,
		Start:      start,
		End:        end,
		OrgIDs:     orgIDs,
		Limit:      page.PageSize,
		Offset:     page.Offset(),
	})
	if err != nil {
		if queryCtx.Err() == context.DeadlineExceeded {
			return nil, errcode.New(errcode.CodeDeadlineExceeded, "明细查询超时（上限 5 秒），请缩小时间范围")
		}
		return nil, errcode.From(err)
	}
	return pagePtr(dbx.NewPageResp(list, total, page)), nil
}

// Overview 返回首页总览：关键指标一次性返回。 | Overview returns the homepage overview: key metrics are returned all at once.
func (s *Service) Overview(ctx context.Context, id *Identity, orgID int64) (*model.Overview, error) {
	if id == nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "缺少登录信息")
	}
	orgIDs, err := filterByOrg(orgID, id.OrgIDs())
	if err != nil {
		return nil, err
	}
	items := make([]model.OverviewItem, 0, 6)

	// 1~4 项来自 ClickHouse 明细事实（由 ETL 从 finance / operation 抽取）。 | Items 1~4 come from ClickHouse detailed facts (extracted from finance/operation by ETL).
	chItems := []struct {
		key, name, metric, unit, caliber string
	}{
		{MetricContractAmount, "合同金额", MetricContractAmount, "元", "经营合同（APPROVED）金额合计，来自 biz_operation.op_contract"},
		{MetricExpenseAmount, "报销金额", MetricExpenseAmount, "元", "报销单据（APPROVED）金额合计，来自 biz_finance.fin_expense"},
		{MetricPaymentAmount, "付款金额", MetricPaymentAmount, "元", "已付款单据（PAID）金额合计，来自 biz_finance.fin_payment"},
		{MetricProjectRevenue, "经营收入", MetricProjectRevenue, "元", "经营业务数据 REVENUE 指标合计，来自 biz_operation.op_biz_data"},
	}
	for _, item := range chItems {
		value, _, err := s.ch.SumMetric(ctx, id.TenantID, item.metric, orgIDs)
		if err != nil {
			return nil, errcode.From(err)
		}
		items = append(items, model.OverviewItem{
			Key:     item.key,
			Name:    item.name,
			Metric:  item.metric,
			Value:   value,
			Unit:    item.unit,
			Caliber: item.caliber,
			Source:  "clickhouse.bi_detail",
		})
	}

	// 5~6 项尚未纳入 ETL，直接对业务库做只读统计。 | Items 5~6 have not yet been included in ETL; directly perform read-only statistics on the business database.
	cost, costCount, err := s.summary.ProjectCost(ctx, id.TenantID, orgIDs)
	if err != nil {
		return nil, errcode.From(err)
	}
	items = append(items, model.OverviewItem{
		Key:     "project_cost",
		Name:    "项目成本",
		Metric:  "project_actual_cost",
		Value:   cost,
		Unit:    "元",
		Caliber: "在建项目实际成本合计（op_project.actual_cost，未删除项目），只读统计",
		Source:  "mysql.biz_operation.op_project",
	})
	vouchers, _, err := s.summary.VoucherCount(ctx, id.TenantID, orgIDs)
	if err != nil {
		return nil, errcode.From(err)
	}
	items = append(items, model.OverviewItem{
		Key:     "voucher_count",
		Name:    "凭证数",
		Metric:  "voucher_count",
		Value:   vouchers,
		Unit:    "张",
		Caliber: "财务凭证数量（fin_voucher），只读统计",
		Source:  "mysql.biz_finance.fin_voucher",
	})

	scopeLabel := string(id.Scope.Scope)
	return &model.Overview{
		TenantID: id.TenantID,
		OrgID:    id.OrgID,
		Scope:    scopeLabel,
		AsOf:     time.Now().Format(model.DateLayout),
		Items:    items,
		Facts: map[string]string{
			"project_count": itoa(costCount),
			"cost_amount":   cost.StringFixed(2),
		},
	}, nil
}

// itoa 把计数转换为字符串（放进 facts 便于前端展示）。 | itoa converts a count into a string (put into facts for easier front-end display).
func itoa(v int64) string {
	return decimals.FromInt(v).String()
}
