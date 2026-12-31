package repo

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"

	"platform/app/bi/internal/bi/model"
	"platform/pkg/decimals"
)

// DefaultClickHouseDSN 是本地开发默认的 ClickHouse 连接串（库 bi，用户 default 无密码）。 | DefaultClickHouseDSN is the default ClickHouse connection string for local development (database bi, user default with no password).
const DefaultClickHouseDSN = "clickhouse://default:@127.0.0.1:9000/bi"

// MaskClickHouseDSN 隐藏 DSN 中的密码，供日志输出使用。 | MaskClickHouseDSN hides the password in the DSN for use in log output.
func MaskClickHouseDSN(dsn string) string {
	if dsn == "" {
		return ""
	}
	at := strings.LastIndex(dsn, "@")
	scheme := strings.Index(dsn, "://")
	if at < 0 || scheme < 0 || at < scheme {
		return dsn
	}
	credential := dsn[scheme+3 : at]
	user := credential
	if colon := strings.Index(credential, ":"); colon >= 0 {
		user = credential[:colon]
	}
	return dsn[:scheme+3] + user + ":***" + dsn[at:]
}

// ClickHouse 是时序事实与聚合数据的存储访问层。 | ClickHouse is the storage and access layer for time-series facts and aggregated data.
//
// 表分工： | Division of Table Work:
//   - bi.bi_detail 明细事实：ETL 逐条落地，BI 的明细查询与任意口径聚合都基于它； | - bi.bi_detail Detailed facts: ETL lands data row by row, and BI's detailed queries and any caliber aggregations are based on it;
//   - bi.bi_agg   聚合表：ETL 每轮生成 DAY / MONTH 的 SUM 聚合，供看板与总览快速读数。 | - bi.bi_agg   Aggregation table: ETL generates DAY / MONTH SUM aggregations each round, providing quick readings for dashboards and overviews.
type ClickHouse struct {
	db *sql.DB
}

// OpenClickHouse 依据 DSN（默认 clickhouse://default:@127.0.0.1:9000/bi）建立 ClickHouse 连接。 | OpenClickHouse establishes a ClickHouse connection based on DSN (default clickhouse://default:@127.0.0.1:9000/bi).
func OpenClickHouse(dsn string) (*ClickHouse, error) {
	opts, err := clickhouse.ParseDSN(dsn)
	if err != nil {
		return nil, fmt.Errorf("repo: 解析 CLICKHOUSE_DSN 失败: %w", err)
	}
	opts.MaxOpenConns = 8
	opts.MaxIdleConns = 4
	opts.ConnMaxLifetime = time.Hour
	opts.DialTimeout = 5 * time.Second
	opts.ReadTimeout = 30 * time.Second
	db := clickhouse.OpenDB(opts)
	return &ClickHouse{db: db}, nil
}

// DB 返回底层连接。 | DB returns the underlying connection.
func (c *ClickHouse) DB() *sql.DB { return c.db }

// Ping 探测 ClickHouse 可用性。 | Ping to check ClickHouse availability.
func (c *ClickHouse) Ping(ctx context.Context) error {
	if c == nil || c.db == nil {
		return fmt.Errorf("repo: ClickHouse 未初始化")
	}
	return c.db.PingContext(ctx)
}

// Close 关闭连接。 | Close the connection.
func (c *ClickHouse) Close() error {
	if c == nil || c.db == nil {
		return nil
	}
	return c.db.Close()
}

// orgCondition 依据数据权限生成 org 过滤条件；orgIDs 为 nil 表示不限组织。 | orgCondition generates org filtering conditions based on data permissions; orgIDs being nil indicates no restriction on the organization.
func orgCondition(orgIDs []int64) (string, []any) {
	if orgIDs == nil {
		return "", nil
	}
	if len(orgIDs) == 0 {
		return " AND org_id = 0", nil
	}
	holders := make([]string, 0, len(orgIDs))
	args := make([]any, 0, len(orgIDs))
	for _, id := range orgIDs {
		holders = append(holders, "?")
		args = append(args, id)
	}
	return " AND org_id IN (" + strings.Join(holders, ", ") + ")", args
}

// SeriesPointRow 是聚合查询的分组结果。 | SeriesPointRow is the result of a group in an aggregated query.
type SeriesPointRow struct {
	StatDate string
	Value    decimals.Amount
}

// AggregateResult 是按粒度聚合后的结果集与总量。 | AggregateResult is the result set aggregated by granularity along with the total.
type AggregateResult struct {
	Series   []SeriesPointRow
	Total    decimals.Amount
	RowCount int64
	Source   string
}

// Aggregate 按 metric_code、时间区间、粒度与聚合方式在 ClickHouse 上聚合。 | Aggregate aggregates on ClickHouse by metric_code, time interval, granularity, and aggregation method.
//
// 口径： | Caliber:
//   - agg=SUM 且粒度合法时直接读聚合表 bi.bi_agg（FINAL 去重，ETL 每轮写入）； | - When agg=SUM and granularity is valid, read directly from the aggregation table bi.bi_agg (FINAL deduplication, written each ETL round);
//   - 其余口径（AVG / COUNT / MAX）在明细表 bi.bi_detail 上现算，避免聚合表口径与请求不一致； | - Other calibers (AVG / COUNT / MAX) are calculated on the detail table bi.bi_detail in real-time to avoid inconsistencies between aggregation table caliber and request;
//   - 两种路径都强制 tenant_id 过滤并叠加 org 数据权限。 | - Both paths enforce tenant_id filtering and overlay org data permissions.
func (c *ClickHouse) Aggregate(
	ctx context.Context, tenantID int64, metricCode string,
	start, end time.Time, granularity, agg string, orgIDs []int64,
) (*AggregateResult, error) {
	if agg == model.AggSum {
		result, err := c.aggregateFromAggTable(ctx, tenantID, metricCode, start, end, granularity, orgIDs)
		if err == nil && len(result.Series) > 0 {
			return result, nil
		}
		// 聚合表尚未生成（例如 ETL 未跑）时回落明细聚合，保证查询可用。 | If the aggregation table has not yet been generated (e.g., ETL not run), fallback to detail aggregation to ensure query availability.
	}
	return c.aggregateFromDetail(ctx, tenantID, metricCode, start, end, granularity, agg, orgIDs)
}

// aggregateFromAggTable 读取 bi_agg 的 SUM 聚合结果。 | aggregateFromAggTable reads SUM aggregation results from bi_agg.
func (c *ClickHouse) aggregateFromAggTable(
	ctx context.Context, tenantID int64, metricCode string,
	start, end time.Time, granularity string, orgIDs []int64,
) (*AggregateResult, error) {
	cond, args := orgCondition(orgIDs)
	query := `SELECT toString(stat_date) AS d, toString(sum(value))
FROM bi.bi_agg FINAL
WHERE tenant_id = ? AND metric_code = ? AND granularity = ? AND agg_type = 'SUM'
  AND stat_date BETWEEN ? AND ?` + cond + `
GROUP BY d ORDER BY d`
	full := make([]any, 0, len(args)+5)
	full = append(full, tenantID, metricCode, granularity, start, end)
	full = append(full, args...)
	rows, err := c.db.QueryContext(ctx, query, full...)
	if err != nil {
		return nil, fmt.Errorf("repo: 查询聚合表失败: %w", err)
	}
	defer rows.Close()
	result := &AggregateResult{Source: "clickhouse.bi_agg"}
	total := decimals.FromInt(0)
	count := int64(0)
	for rows.Next() {
		var date, value string
		if err := rows.Scan(&date, &value); err != nil {
			return nil, fmt.Errorf("repo: 解析聚合结果失败: %w", err)
		}
		amount, err := parseAmount(value)
		if err != nil {
			return nil, err
		}
		total = total.Add(amount)
		count++
		result.Series = append(result.Series, SeriesPointRow{StatDate: date, Value: amount})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("repo: 遍历聚合结果失败: %w", err)
	}
	if result.Series == nil {
		result.Series = make([]SeriesPointRow, 0)
	}
	result.Total = total
	result.RowCount = count
	return result, nil
}

// aggregateFromDetail 在明细表上按粒度现算，支持 SUM / AVG / COUNT / MAX。 | aggregateFromDetail calculates in real-time on the detail table by granularity, supporting SUM / AVG / COUNT / MAX.
func (c *ClickHouse) aggregateFromDetail(
	ctx context.Context, tenantID int64, metricCode string,
	start, end time.Time, granularity, agg string, orgIDs []int64,
) (*AggregateResult, error) {
	bucket := "toString(biz_date)"
	if granularity == model.GranularityMonth {
		bucket = "toString(toStartOfMonth(biz_date))"
	}
	expr, err := aggExpr(agg)
	if err != nil {
		return nil, err
	}
	cond, args := orgCondition(orgIDs)
	query := `SELECT ` + bucket + ` AS d, ` + expr + `
FROM bi.bi_detail
WHERE tenant_id = ? AND metric_code = ? AND biz_date BETWEEN ? AND ?` + cond + `
GROUP BY d ORDER BY d`
	full := make([]any, 0, len(args)+4)
	full = append(full, tenantID, metricCode, start, end)
	full = append(full, args...)
	rows, err := c.db.QueryContext(ctx, query, full...)
	if err != nil {
		return nil, fmt.Errorf("repo: 明细聚合失败: %w", err)
	}
	defer rows.Close()
	result := &AggregateResult{Source: "clickhouse.bi_detail"}
	for rows.Next() {
		var date, value string
		if err := rows.Scan(&date, &value); err != nil {
			return nil, fmt.Errorf("repo: 解析聚合结果失败: %w", err)
		}
		amount, err := parseAmount(value)
		if err != nil {
			return nil, err
		}
		result.Series = append(result.Series, SeriesPointRow{StatDate: date, Value: amount})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("repo: 遍历聚合结果失败: %w", err)
	}
	if result.Series == nil {
		result.Series = make([]SeriesPointRow, 0)
	}

	// 区间总量与明细行数单独聚合：AVG 不能由分组值累加得出。 | Total interval and detail row count are aggregated separately: AVG cannot be derived from summing group values.
	totalExpr := expr
	totalQuery := `SELECT ` + totalExpr + `, toString(count())
FROM bi.bi_detail
WHERE tenant_id = ? AND metric_code = ? AND biz_date BETWEEN ? AND ?` + cond
	row := c.db.QueryRowContext(ctx, totalQuery, full...)
	var totalRaw, countRaw string
	if err := row.Scan(&totalRaw, &countRaw); err != nil {
		return nil, fmt.Errorf("repo: 汇总区间总量失败: %w", err)
	}
	total, err := parseAmount(totalRaw)
	if err != nil {
		return nil, err
	}
	rowCount, err := strconv.ParseInt(strings.TrimSpace(countRaw), 10, 64)
	if err != nil {
		return nil, fmt.Errorf("repo: 解析明细行数失败: %w", err)
	}
	result.Total = total
	result.RowCount = rowCount
	return result, nil
}

// aggExpr 返回聚合表达式（白名单，杜绝拼接注入）。 | aggExpr returns aggregation expressions (whitelisted, preventing concatenation injection).
func aggExpr(agg string) (string, error) {
	switch agg {
	case model.AggSum:
		return "toString(sum(value))", nil
	case model.AggAvg:
		return "toString(round(avg(value), 4))", nil
	case model.AggCount:
		return "toString(count())", nil
	case model.AggMax:
		return "toString(max(value))", nil
	default:
		return "", fmt.Errorf("repo: 不支持的聚合方式 %q", agg)
	}
}

// DetailFilter 是明细查询条件。 | DetailFilter is the detail query condition.
type DetailFilter struct {
	TenantID   int64
	MetricCode string
	Start      time.Time
	End        time.Time
	OrgIDs     []int64
	Limit      int
	Offset     int
}

// ListDetail 分页查询明细，返回结果集与总行数。 | ListDetail paginates the detail query, returning the result set and total row count.
//
// 约束：单次最多返回 model.DetailRowLimit 行，并在 SQL 侧限制 max_execution_time 防止慢查询拖垮服务。 | Constraint: a single query returns at most model.DetailRowLimit rows, and SQL limits max_execution_time to prevent slow queries from overwhelming the service.
func (c *ClickHouse) ListDetail(ctx context.Context, filter DetailFilter) ([]model.DetailRow, int64, error) {
	limit := filter.Limit
	if limit <= 0 || limit > model.DetailRowLimit {
		limit = model.DetailRowLimit
	}
	if filter.Offset < 0 {
		filter.Offset = 0
	}
	cond, args := orgCondition(filter.OrgIDs)
	where := `WHERE tenant_id = ? AND metric_code = ? AND biz_date BETWEEN ? AND ?` + cond
	base := make([]any, 0, len(args)+4)
	base = append(base, filter.TenantID, filter.MetricCode, filter.Start, filter.End)
	base = append(base, args...)

	query := `SELECT tenant_id, org_id, domain, metric_code, toString(biz_date), toString(value),
       dim_json, src_table, src_id, toString(etl_time)
FROM bi.bi_detail ` + where + `
ORDER BY biz_date DESC, src_id DESC
LIMIT ? OFFSET ? SETTINGS max_execution_time = 5`
	queryArgs := append(append([]any{}, base...), limit, filter.Offset)
	rows, err := c.db.QueryContext(ctx, query, queryArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("repo: 查询明细失败: %w", err)
	}
	defer rows.Close()
	list := make([]model.DetailRow, 0, limit)
	for rows.Next() {
		var (
			item  model.DetailRow
			value string
		)
		if err := rows.Scan(&item.TenantID, &item.OrgID, &item.Domain, &item.MetricCode, &item.BizDate,
			&value, &item.DimJSON, &item.SrcTable, &item.SrcID, &item.ETLTime); err != nil {
			return nil, 0, fmt.Errorf("repo: 解析明细失败: %w", err)
		}
		amount, err := parseAmount(value)
		if err != nil {
			return nil, 0, err
		}
		item.Value = amount
		list = append(list, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("repo: 遍历明细失败: %w", err)
	}

	countQuery := `SELECT toString(count()) FROM bi.bi_detail ` + where + ` SETTINGS max_execution_time = 5`
	var countRaw string
	if err := c.db.QueryRowContext(ctx, countQuery, base...).Scan(&countRaw); err != nil {
		return nil, 0, fmt.Errorf("repo: 统计明细行数失败: %w", err)
	}
	total, err := strconv.ParseInt(strings.TrimSpace(countRaw), 10, 64)
	if err != nil {
		return nil, 0, fmt.Errorf("repo: 解析明细行数失败: %w", err)
	}
	return list, total, nil
}

// SumMetric 在明细表上求某指标区间总额（总览用）。 | SumMetric calculates the total of a metric over an interval on the detail table (for overview).
func (c *ClickHouse) SumMetric(ctx context.Context, tenantID int64, metricCode string, orgIDs []int64) (decimals.Amount, int64, error) {
	cond, args := orgCondition(orgIDs)
	query := `SELECT toString(sum(value)), toString(count()) FROM bi.bi_detail
WHERE tenant_id = ? AND metric_code = ?` + cond
	full := make([]any, 0, len(args)+2)
	full = append(full, tenantID, metricCode)
	full = append(full, args...)
	var valueRaw, countRaw string
	if err := c.db.QueryRowContext(ctx, query, full...).Scan(&valueRaw, &countRaw); err != nil {
		return decimals.FromInt(0), 0, fmt.Errorf("repo: 汇总指标 %s 失败: %w", metricCode, err)
	}
	amount, err := parseAmount(valueRaw)
	if err != nil {
		return decimals.FromInt(0), 0, err
	}
	count, err := strconv.ParseInt(strings.TrimSpace(countRaw), 10, 64)
	if err != nil {
		return decimals.FromInt(0), 0, fmt.Errorf("repo: 解析行数失败: %w", err)
	}
	return amount, count, nil
}

// parseAmount 把 ClickHouse 返回的数值字符串解析为精确金额。 | parseAmount parses numeric strings returned by ClickHouse into precise amounts.
func parseAmount(raw string) (decimals.Amount, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return decimals.FromInt(0), nil
	}
	// 非法定数值（如 Decimal 序列化出的极短串）统一按 0 处理，避免查询整体失败。 | Illegal numeric values (e.g., extremely short strings serialized from Decimal) are uniformly treated as 0 to avoid overall query failure.
	amount, err := decimals.FromString(trimmed)
	if err != nil {
		return decimals.FromInt(0), fmt.Errorf("repo: 解析金额 %q 失败: %w", trimmed, err)
	}
	return amount, nil
}
