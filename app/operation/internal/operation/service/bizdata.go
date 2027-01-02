package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"strata/app/operation/internal/operation/model"
	"strata/app/operation/internal/operation/repo"
	"strata/pkg/authx"
	"strata/pkg/decimals"
	"strata/pkg/errcode"
)

// RecordBizDataInput 是经营数据上报入参。 | RecordBizDataInput Input parameters for reporting operational data.
// overwrite=true 时，同租户 + 组织 + 指标 + 业务日期的记录会被覆盖（保留原记录 ID，更新 value/source/dim_json）； | overwrite=true will overwrite records with the same tenant, organization, indicator, and business date (retain original record ID, update value/source/dim_json);
// overwrite=false（默认）时，重复上报返回 40901。 | When overwrite=false (default), duplicate reports return 40901.
type RecordBizDataInput struct {
	OrgID      int64           `json:"org_id"`
	MetricCode string          `json:"metric_code"`
	BizDate    model.Date      `json:"biz_date"`
	Value      decimals.Amount `json:"value"`
	Source     string          `json:"source"`
	DimJSON    json.RawMessage `json:"dim_json"`
	Overwrite  bool            `json:"overwrite"`
}

// RecordBizDataResult 是上报结果。 | RecordBizDataResult Reporting result.
type RecordBizDataResult struct {
	Data      *model.BizData `json:"data"`
	Overwrite bool           `json:"overwrite"`
	Created   bool           `json:"created"`
}

// AggregateQuery 是经营数据聚合查询条件。 | AggregateQuery Aggregate query conditions for operational data.
type AggregateQuery struct {
	MetricCodes []string
	StartDate   model.Date
	EndDate     model.Date
}

// AggregateItem 是单项指标聚合结果。 | AggregateItem is the aggregation result of a single indicator.
type AggregateItem struct {
	MetricCode string          `json:"metric_code"`
	Sum        decimals.Amount `json:"sum"`
	Avg        decimals.Amount `json:"avg"`
	Count      int64           `json:"count"`
}

// AggregateResult 是聚合结果（附口径说明）。 | AggregateResult is an aggregate result (with specification explanation).
type AggregateResult struct {
	StartDate   model.Date      `json:"start_date"`
	EndDate     model.Date      `json:"end_date"`
	Items       []AggregateItem `json:"items"`
	TotalCount  int64           `json:"total_count"`
	Granularity string          `json:"granularity"`
	Explain     string          `json:"explain"`
}

// ListBizData 分页查询经营数据（按数据权限过滤）。 | ListBizData Paginate business data query (filtered by data permissions).
func (s *Service) ListBizData(
	ctx context.Context,
	id *Identity,
	f repo.BizDataFilter,
) ([]model.BizData, int64, error) {
	if err := requireTenant(id); err != nil {
		return nil, 0, err
	}
	f.MetricCode = normalizeStatus(f.MetricCode)
	f.Scope = id.Scope
	return s.repo.ListBizData(ctx, id.TenantID, f)
}

// RecordBizData 上报经营数据：默认禁止重复上报，overwrite=true 时覆盖。 | RecordBizData Report operational data: duplicate reporting is prohibited by default; overwrite=true to override.
func (s *Service) RecordBizData(
	ctx context.Context,
	id *Identity,
	in RecordBizDataInput,
) (*RecordBizDataResult, error) {
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	metricCode, err := requireText(in.MetricCode, "metric code")
	if err != nil {
		return nil, err
	}
	if in.BizDate.IsZero() {
		return nil, errcode.New(errcode.CodeInvalidArgument, "business date cannot be empty")
	}
	if in.Value.IsZero() {
		return nil, errcode.New(errcode.CodeInvalidArgument, "metric value cannot be 0")
	}
	orgID := in.OrgID
	if orgID <= 0 {
		orgID = id.OrgID
	}
	if orgID <= 0 {
		return nil, errcode.New(errcode.CodeInvalidArgument, "organization cannot be empty")
	}
	source := normalizeStatus(in.Source)
	if source == "" {
		source = model.SourceManual
	}
	if !validSource(source) {
		return nil, errcode.New(errcode.CodeInvalidArgument, "invalid data source; allowed values are MANUAL/IMPORT/EVENT")
	}
	dim := normalizeDim(in.DimJSON)

	metricCode = normalizeStatus(metricCode)
	result := &RecordBizDataResult{Overwrite: in.Overwrite}
	err = s.withTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		existing, lerr := s.repo.LockBizDataByKey(ctx, tx, id.TenantID, orgID, metricCode, in.BizDate)
		switch {
		case lerr == nil && existing != nil:
			if !in.Overwrite {
				return errcode.Newf(errcode.CodeConflict, "operating data for the same organization, metric and business date already exists (id=%v); set overwrite=true to overwrite", itoa(existing.ID))
			}
			if err := s.repo.UpdateBizDataValue(ctx, tx, existing.ID, in.Value, source, dim); err != nil {
				return err
			}
			updated := *existing
			updated.Value = in.Value
			updated.Source = source
			updated.DimJSON = dim
			result.Data = &updated
			return nil
		case lerr != nil && !isNotFound(lerr):
			return lerr
		}
		record := &model.BizData{
			TenantID:   id.TenantID,
			OrgID:      orgID,
			MetricCode: metricCode,
			BizDate:    in.BizDate,
			Value:      in.Value,
			Source:     source,
			DimJSON:    dim,
		}
		if err := s.repo.CreateBizData(ctx, tx, record); err != nil {
			return err
		}
		result.Data = record
		result.Created = true
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// AggregateBizData 按指标聚合经营数据：返回 sum / avg / count。 | AggregateBizData Aggregate business data by indicators: return sum / avg / count.
// 口径：区间为 [start_date, end_date] 闭区间（含首末两天），按 metric_code 分组， | Caliber: The interval is a closed interval [start_date, end_date] (including both the first and last day), grouped by metric_code,
// sum 为区间内该指标全部上报值之和，avg 为按记录条数的算术平均，count 为上报记录数。 | sum is the sum of all reported values in the range, avg is the arithmetic mean by record count, count is the number of reported records.
func (s *Service) AggregateBizData(
	ctx context.Context,
	id *Identity,
	q AggregateQuery,
) (*AggregateResult, error) {
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	start, end := q.StartDate, q.EndDate
	if start.IsZero() {
		now := time.Now()
		start = model.NewDate(now.Year(), time.Month(1), 1)
	}
	if end.IsZero() {
		end = model.LastDayOfMonth(start.Year(), time.Month(12))
	}
	if end.Time.Before(start.Time) {
		return nil, errcode.New(errcode.CodeInvalidArgument, "End date cannot be earlier than start date")
	}
	codes := make([]string, 0, len(q.MetricCodes))
	for _, code := range q.MetricCodes {
		if normalized := normalizeStatus(code); normalized != "" {
			codes = append(codes, normalized)
		}
	}
	if len(codes) == 0 {
		distinct, err := s.repo.DistinctMetrics(ctx, id.TenantID, repo.BizDataFilter{
			StartDate: start,
			EndDate:   end,
			Scope:     id.Scope,
		})
		if err != nil {
			return nil, err
		}
		codes = distinct
	}
	aggregates, err := s.repo.AggregateBizData(ctx, id.TenantID, repo.BizDataFilter{
		StartDate: start,
		EndDate:   end,
		Scope:     id.Scope,
	}, codes)
	if err != nil {
		return nil, err
	}
	items := make([]AggregateItem, 0, len(aggregates))
	total := int64(0)
	for _, code := range codes {
		agg, ok := aggregates[code]
		if !ok {
			items = append(items, AggregateItem{MetricCode: code})
			continue
		}
		total += agg.Count
		items = append(items, AggregateItem{
			MetricCode: code,
			Sum:        agg.Sum,
			Avg:        agg.Avg.Round(2),
			Count:      agg.Count,
		})
	}
	return &AggregateResult{
		StartDate:   start,
		EndDate:     end,
		Items:       items,
		TotalCount:  total,
		Granularity: "metric_code",
		Explain: "按 metric_code 分组，统计区间 [" + start.String() + ", " + end.String() +
			"] 内的 sum(value) / avg(value) / count(*)；仅统计当前登录人数据权限范围内组织的数据",
	}, nil
}

// visibleOrgOnly 按组织口径判断可见性（无归属人字段的表使用）。 | visibleOrgOnly Determine visibility by organization perspective (used for tables without owner fields).
func visibleOrgOnly(f authx.OrgFilter, orgID int64) bool {
	switch f.Scope {
	case authx.ScopeAll, authx.ScopeCompany:
		return true
	}
	for _, candidate := range f.OrgIDs {
		if candidate == orgID {
			return true
		}
	}
	return false
}

// validSource 校验经营数据来源。 | validSource Validate source of business data.
func validSource(source string) bool {
	switch source {
	case model.SourceManual, model.SourceImport, model.SourceEvent:
		return true
	default:
		return false
	}
}

// normalizeDim 归一化维度 JSON（空值返回 nil，避免写入非法 JSON）。 | normalizeDim Normalized dimension JSON (returns nil for null values to avoid writing invalid JSON).
func normalizeDim(raw json.RawMessage) json.RawMessage {
	trimmed := trimSpaceBytes(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return nil
	}
	if !json.Valid(trimmed) {
		// 非法 JSON 直接丢弃，避免写入脏维度。 | Illegal JSON is discarded immediately to avoid writing dirty dimensions.
		return nil
	}
	return json.RawMessage(trimmed)
}
