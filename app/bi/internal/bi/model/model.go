// Package model 定义 BI 服务的领域模型：指标定义、看板配置、查询口径与结果结构。 | Package model defines the domain model of the BI service: metric definitions, dashboard configuration, query scope, and result structure.
//
// 口径约定： | Scope conventions:
//  1. 金额与比率一律使用 pkg/decimals.Amount，JSON 以字符串传输，严禁 float64； | 1. Amounts and ratios always use pkg/decimals.Amount, transmitted as strings in JSON, float64 strictly prohibited;
//  2. 指标编码（metric_code）是唯一口径来源，来自 MySQL biz_bi.bi_metric_def 白名单； | 2. Metric code (metric_code) is the unique source of scope, whitelisted from MySQL biz_bi.bi_metric_def;
//  3. 明细与聚合数据存放在 ClickHouse bi.bi_detail / bi.bi_agg。 | 3. Detail and aggregated data are stored in ClickHouse bi.bi_detail / bi.bi_agg.
package model

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"strata/pkg/decimals"
)

// 指标所属业务域。 | Metric business domain.
const (
	DomainOA  = "OA"  // 办公 | Office
	DomainFIN = "FIN" // 财务 | Finance
	DomainOP  = "OP"  // 经营 | Operations
)

// 指标聚合方式。 | Metric aggregation method.
const (
	AggSum   = "SUM"
	AggAvg   = "AVG"
	AggCount = "COUNT"
	AggMax   = "MAX"
)

// 时间粒度。 | Time granularity.
const (
	GranularityDay   = "DAY"
	GranularityMonth = "MONTH"
)

// 看板类型。 | Dashboard type.
const (
	BoardTypeScreen = "SCREEN" // 大屏 | Large screen
	BoardTypeDash   = "DASH"   // 看板 | Dashboard
)

// 启停状态。 | Start-stop status.
const (
	StatusDisabled int8 = 0
	StatusEnabled  int8 = 1
)

// 查询限制。 | Query restrictions.
const (
	// DetailRowLimit 是明细查询的行数上限。 | DetailRowLimit is the maximum number of rows for a detail query.
	DetailRowLimit = 500
	// DetailTimeout 是明细查询的超时时间。 | DetailTimeout is the timeout period for detailed queries.
	DetailTimeout = 5 * time.Second
	// DefaultComparePeriods 是默认对比期数。 | DefaultComparePeriods is the default number of comparison periods.
	DefaultComparePeriods = 3
	// MaxComparePeriods 是对比期数上限。 | MaxComparePeriods is the upper limit of comparison periods.
	MaxComparePeriods = 12
	// DateLayout 是业务日期格式。 | DateLayout is the business date format.
	DateLayout = "2006-01-02"
)

// AllowedAggTypes 返回合法的聚合方式集合，用于参数白名单校验。 | AllowedAggTypes returns the set of valid aggregation types, used for parameter whitelist verification.
func AllowedAggTypes() map[string]string {
	return map[string]string{
		"sum":   AggSum,
		"avg":   AggAvg,
		"count": AggCount,
		"max":   AggMax,
	}
}

// AllowedGranularities 返回合法的时间粒度集合，用于参数白名单校验。 | AllowedGranularities returns the set of valid time granularities, used for parameter whitelist validation.
func AllowedGranularities() map[string]string {
	return map[string]string{
		"day":   GranularityDay,
		"month": GranularityMonth,
	}
}

// MetricDef 是指标定义（MySQL biz_bi.bi_metric_def）。 | MetricDef is the metric definition (MySQL biz_bi.bi_metric_def).
type MetricDef struct {
	ID          int64     `json:"id"`
	TenantID    int64     `json:"tenant_id"`
	MetricCode  string    `json:"metric_code"`
	Name        string    `json:"name"`
	Domain      string    `json:"domain"`
	AggType     string    `json:"agg_type"`
	Formula     *string   `json:"formula,omitempty"`
	Unit        *string   `json:"unit,omitempty"`
	CaliberDesc *string   `json:"caliber_desc,omitempty"`
	Dims        []string  `json:"dims,omitempty"`
	Status      int8      `json:"status"`
	CreateTime  time.Time `json:"create_time"`
}

// MetricInput 是创建 / 修改指标定义的入参。 | MetricInput is the input parameter for creating/modifying metric definitions.
type MetricInput struct {
	MetricCode  string   `json:"metric_code"`
	Name        string   `json:"name"`
	Domain      string   `json:"domain"`
	AggType     string   `json:"agg_type"`
	Formula     *string  `json:"formula,omitempty"`
	Unit        *string  `json:"unit,omitempty"`
	CaliberDesc *string  `json:"caliber_desc,omitempty"`
	Dims        []string `json:"dims,omitempty"`
	Status      *int8    `json:"status,omitempty"`
}

// Validate 校验指标定义入参，metric_code 只允许字母、数字、下划线与点，防止拼进 SQL 造成注入。 | Validate the input parameters for metric definition; metric_code only allows letters, numbers, underscores, and dots to prevent SQL injection.
func (in *MetricInput) Validate() error {
	in.MetricCode = strings.TrimSpace(in.MetricCode)
	in.Name = strings.TrimSpace(in.Name)
	in.Domain = strings.ToUpper(strings.TrimSpace(in.Domain))
	in.AggType = strings.ToUpper(strings.TrimSpace(in.AggType))
	if in.MetricCode == "" {
		return fmt.Errorf("metric_code cannot be empty")
	}
	if !IsSafeCode(in.MetricCode) {
		return fmt.Errorf("metric_code 只允许字母、数字、下划线与点: %s", in.MetricCode)
	}
	if in.Name == "" {
		return fmt.Errorf("name 不能为空")
	}
	switch in.Domain {
	case DomainOA, DomainFIN, DomainOP:
	default:
		return fmt.Errorf("domain 必须是 OA / FIN / OP 之一")
	}
	switch in.AggType {
	case AggSum, AggAvg, AggCount, AggMax:
	default:
		return fmt.Errorf("agg_type 必须是 SUM / AVG / COUNT / MAX 之一")
	}
	if in.Status != nil && *in.Status != StatusDisabled && *in.Status != StatusEnabled {
		return fmt.Errorf("status 必须是 0 或 1")
	}
	return nil
}

// IsSafeCode 判断字符串是否只由字母、数字、下划线与点组成（用于指标编码、看板块键等标识符）。 | IsSafeCode determines whether a string consists only of letters, numbers, underscores, and dots (used for indicator codes, dashboard key identifiers, etc.).
func IsSafeCode(raw string) bool {
	if raw == "" || len(raw) > 128 {
		return false
	}
	for _, r := range raw {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '.', r == '-':
		default:
			return false
		}
	}
	return true
}

// DashboardBlock 是看板中的一个组件块（layout_json 的元素）。 | DashboardBlock is a component block in the dashboard (an element of layout_json).
//
// metric 为指标编码；granularity / agg 覆盖查询口径；org_id 可选，用于指定只统计某个组织。 | metric is for indicator coding; granularity / agg covers the query scope; org_id is optional, used to specify statistics for only a certain organization.
type DashboardBlock struct {
	Key         string `json:"key"`
	Title       string `json:"title,omitempty"`
	Type        string `json:"type,omitempty"`
	Metric      string `json:"metric"`
	Granularity string `json:"granularity,omitempty"`
	Agg         string `json:"agg,omitempty"`
	Start       string `json:"start,omitempty"`
	End         string `json:"end,omitempty"`
	OrgID       int64  `json:"org_id,omitempty"`
}

// Dashboard 是看板配置（MySQL biz_bi.bi_dashboard）。 | Dashboard is the board configuration (MySQL biz_bi.bi_dashboard).
type Dashboard struct {
	ID         int64            `json:"id"`
	TenantID   int64            `json:"tenant_id"`
	Code       string           `json:"code"`
	Name       string           `json:"name"`
	BoardType  string           `json:"board_type"`
	Layout     []DashboardBlock `json:"layout"`
	DataScope  string           `json:"data_scope"`
	Status     int8             `json:"status"`
	CreateTime time.Time        `json:"create_time"`
}

// DashboardInput 是创建 / 修改看板的入参。 | DashboardInput is the input parameter for creating/modifying a dashboard.
type DashboardInput struct {
	Code      string           `json:"code"`
	Name      string           `json:"name"`
	BoardType string           `json:"board_type"`
	Layout    []DashboardBlock `json:"layout"`
	DataScope string           `json:"data_scope"`
	Status    *int8            `json:"status,omitempty"`
}

// Validate 校验看板入参。 | Validate the input parameters of the dashboard.
func (in *DashboardInput) Validate() error {
	in.Code = strings.TrimSpace(in.Code)
	in.Name = strings.TrimSpace(in.Name)
	in.BoardType = strings.ToUpper(strings.TrimSpace(in.BoardType))
	in.DataScope = strings.ToUpper(strings.TrimSpace(in.DataScope))
	if in.Code == "" || !IsSafeCode(in.Code) {
		return fmt.Errorf("code 不能为空且只允许字母、数字、下划线与点")
	}
	if in.Name == "" {
		return fmt.Errorf("name 不能为空")
	}
	switch in.BoardType {
	case BoardTypeScreen, BoardTypeDash:
	default:
		return fmt.Errorf("board_type 必须是 SCREEN 或 DASH 之一")
	}
	if in.DataScope == "" {
		in.DataScope = "DEPT_AND_SUB"
	}
	switch in.DataScope {
	case "ALL", "COMPANY", "DEPT_AND_SUB", "SELF_AND_SUB", "SELF", "CUSTOM":
	default:
		return fmt.Errorf("data_scope 取值不合法")
	}
	if len(in.Layout) == 0 {
		return fmt.Errorf("layout 不能为空")
	}
	for i := range in.Layout {
		block := &in.Layout[i]
		block.Metric = strings.TrimSpace(block.Metric)
		if block.Metric == "" || !IsSafeCode(block.Metric) {
			return fmt.Errorf("第 %d 个组件块的 metric 不合法", i+1)
		}
		if block.Key == "" {
			block.Key = block.Metric
		}
		if block.Granularity != "" {
			if _, ok := AllowedGranularities()[strings.ToLower(block.Granularity)]; !ok {
				return fmt.Errorf("第 %d 个组件块的 granularity 不合法", i+1)
			}
		}
		if block.Agg != "" {
			if _, ok := AllowedAggTypes()[strings.ToLower(block.Agg)]; !ok {
				return fmt.Errorf("第 %d 个组件块的 agg 不合法", i+1)
			}
		}
		for _, raw := range []string{block.Start, block.End} {
			if raw == "" {
				continue
			}
			if _, err := time.ParseInLocation(DateLayout, raw, time.Local); err != nil {
				return fmt.Errorf("第 %d 个组件块的日期应为 YYYY-MM-DD", i+1)
			}
		}
	}
	if in.Status != nil && *in.Status != StatusDisabled && *in.Status != StatusEnabled {
		return fmt.Errorf("status 必须是 0 或 1")
	}
	return nil
}

// EncodeLayout 把组件块编码为入库 JSON。 | EncodeLayout encodes component blocks into storage JSON.
func EncodeLayout(blocks []DashboardBlock) (string, error) {
	raw, err := json.Marshal(blocks)
	if err != nil {
		return "", fmt.Errorf("编码看板布局失败: %w", err)
	}
	return string(raw), nil
}

// DecodeLayout 解析入库的 layout_json。 | DecodeLayout parses the imported layout_json.
func DecodeLayout(raw string) ([]DashboardBlock, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	var blocks []DashboardBlock
	if err := json.Unmarshal([]byte(trimmed), &blocks); err != nil {
		return nil, fmt.Errorf("解析看板布局失败: %w", err)
	}
	return blocks, nil
}

// QueryParams 是 /query、/query/series 的标准化查询条件。 | QueryParams are the standardized query conditions for /query and /query/series.
type QueryParams struct {
	MetricCode  string
	Start       time.Time
	End         time.Time
	Granularity string // DAY / MONTH
	Agg         string // SUM / AVG / COUNT / MAX
	OrgID       int64  // 0 表示不限 | 0 means unlimited
}

// SeriesPoint 是时间序列上的一个点。 | SeriesPoint is a point on a time series.
type SeriesPoint struct {
	StatDate string          `json:"stat_date"`
	Value    decimals.Amount `json:"value"`
}

// QueryResult 是 /query 的返回：单值 + 时间序列。 | QueryResult is the return of /query: single value time series.
type QueryResult struct {
	MetricCode  string          `json:"metric_code"`
	MetricName  string          `json:"metric_name"`
	Unit        string          `json:"unit"`
	Caliber     string          `json:"caliber"`
	Granularity string          `json:"granularity"`
	Agg         string          `json:"agg"`
	Start       string          `json:"start"`
	End         string          `json:"end"`
	Total       decimals.Amount `json:"total"`
	Series      []SeriesPoint   `json:"series"`
	RowCount    int64           `json:"row_count"`
	Source      string          `json:"source"`
}

// ComparePeriod 是对比结果中的一期。 | ComparePeriod is a period in the comparison results.
type ComparePeriod struct {
	Start string          `json:"start"`
	End   string          `json:"end"`
	Value decimals.Amount `json:"value"`
}

// CompareResult 是 /query/compare 的返回：本期与往期对比。 | CompareResult is the return of /query/compare: a comparison between the current period and previous periods.
type CompareResult struct {
	MetricCode string          `json:"metric_code"`
	MetricName string          `json:"metric_name"`
	Unit       string          `json:"unit"`
	Agg        string          `json:"agg"`
	Periods    []ComparePeriod `json:"periods"`
	Current    decimals.Amount `json:"current"`
	Previous   decimals.Amount `json:"previous"`
	Diff       decimals.Amount `json:"diff"`
	ChangeRate string          `json:"change_rate"`
}

// DetailRow 是 /query/detail 返回的一行明细。 | DetailRow is a row of details returned by /query/detail.
type DetailRow struct {
	TenantID   int64           `json:"tenant_id"`
	OrgID      int64           `json:"org_id"`
	Domain     string          `json:"domain"`
	MetricCode string          `json:"metric_code"`
	BizDate    string          `json:"biz_date"`
	Value      decimals.Amount `json:"value"`
	DimJSON    string          `json:"dim_json"`
	SrcTable   string          `json:"src_table"`
	SrcID      string          `json:"src_id"`
	ETLTime    string          `json:"etl_time"`
}

// OverviewItem 是总览中的一个关键指标。 | OverviewItem is a key metric in the overview.
type OverviewItem struct {
	Key     string          `json:"key"`
	Name    string          `json:"name"`
	Metric  string          `json:"metric"`
	Value   decimals.Amount `json:"value"`
	Unit    string          `json:"unit"`
	Caliber string          `json:"caliber"`
	Source  string          `json:"source"`
}

// Overview 是 /overview 的返回。 | Overview is the return of /overview.
type Overview struct {
	TenantID int64          `json:"tenant_id"`
	OrgID    int64          `json:"org_id"`
	Scope    string         `json:"scope"`
	AsOf     string         `json:"as_of"`
	Items    []OverviewItem `json:"items"`
	// Facts 承载总览的补充计数等辅助事实（键值均为字符串，避免前端精度问题）。 | Facts carry auxiliary information such as additional counts for the overview (both keys and values are strings to avoid frontend precision issues).
	Facts map[string]string `json:"facts,omitempty"`
}
