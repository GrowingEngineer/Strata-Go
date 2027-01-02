package service

import (
	"context"
	"strings"
	"time"

	"strata/app/bi/internal/bi/model"
	"strata/app/bi/internal/bi/repo"
	"strata/pkg/dbx"
	"strata/pkg/errcode"
	"strata/pkg/idgen"
)

// CreateMetric 新建指标定义。 | CreateMetric creates a new metric definition.
func (s *Service) CreateMetric(ctx context.Context, id *Identity, in model.MetricInput) (*model.MetricDef, error) {
	if id == nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	if err := in.Validate(); err != nil {
		return nil, errcode.New(errcode.CodeInvalidArgument, err.Error())
	}
	exists, err := s.meta.CountByCode(ctx, "bi_metric_def", id.TenantID, in.MetricCode, 0)
	if err != nil {
		return nil, errcode.From(err)
	}
	if exists > 0 {
		return nil, errcode.Newf(errcode.CodeConflict, "metric code already exists: %v", in.MetricCode)
	}
	newID, err := idgen.NextID()
	if err != nil {
		return nil, errcode.From(err)
	}
	def := &model.MetricDef{
		ID:          newID,
		TenantID:    id.TenantID,
		MetricCode:  in.MetricCode,
		Name:        in.Name,
		Domain:      in.Domain,
		AggType:     in.AggType,
		Formula:     in.Formula,
		Unit:        in.Unit,
		CaliberDesc: in.CaliberDesc,
		Dims:        in.Dims,
		Status:      model.StatusEnabled,
		CreateTime:  time.Now(),
	}
	if in.Status != nil {
		def.Status = *in.Status
	}
	if err := s.meta.CreateMetric(ctx, def); err != nil {
		return nil, errcode.From(err)
	}
	return def, nil
}

// UpdateMetric 更新指标定义（支持改口径、改状态）。 | UpdateMetric updates the metric definition (supports changing the caliber and changing the status).
func (s *Service) UpdateMetric(ctx context.Context, id *Identity, metricID int64, in model.MetricInput) (*model.MetricDef, error) {
	if id == nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	if metricID <= 0 {
		return nil, errcode.New(errcode.CodeInvalidArgument, "invalid metric id")
	}
	if err := in.Validate(); err != nil {
		return nil, errcode.New(errcode.CodeInvalidArgument, err.Error())
	}
	current, err := s.meta.GetMetric(ctx, id.TenantID, metricID)
	if err != nil {
		if err == repo.ErrNotFound {
			return nil, errcode.New(errcode.CodeNotFound, "metric does not exist")
		}
		return nil, errcode.From(err)
	}
	// 指标编码是 ETL 与查询共同依赖的标识，一旦创建不允许改名，只允许调整口径与状态。 | Metric codes are identifiers jointly relied upon by ETL and queries; once created, they cannot be renamed, only the scope and status can be adjusted.
	if !strings.EqualFold(current.MetricCode, in.MetricCode) {
		return nil, errcode.New(errcode.CodeInvalidArgument, "metric_code cannot be modified; create a new metric to change it")
	}
	exists, err := s.meta.CountByCode(ctx, "bi_metric_def", id.TenantID, in.MetricCode, metricID)
	if err != nil {
		return nil, errcode.From(err)
	}
	if exists > 0 {
		return nil, errcode.Newf(errcode.CodeConflict, "metric code already exists: %v", in.MetricCode)
	}
	updated := &model.MetricDef{
		ID:          metricID,
		TenantID:    id.TenantID,
		MetricCode:  in.MetricCode,
		Name:        in.Name,
		Domain:      in.Domain,
		AggType:     in.AggType,
		Formula:     in.Formula,
		Unit:        in.Unit,
		CaliberDesc: in.CaliberDesc,
		Dims:        in.Dims,
		Status:      current.Status,
	}
	if in.Status != nil {
		updated.Status = *in.Status
	}
	if err := s.meta.UpdateMetric(ctx, updated); err != nil {
		if err == repo.ErrNotFound {
			return nil, errcode.New(errcode.CodeNotFound, "metric does not exist")
		}
		return nil, errcode.From(err)
	}
	updated.CreateTime = current.CreateTime
	return updated, nil
}

// DeleteMetric 停用指标定义（保留历史口径，不做物理删除）。 | DeleteMetric disables metric definitions (historical definitions are retained, no physical deletion).
func (s *Service) DeleteMetric(ctx context.Context, id *Identity, metricID int64) error {
	if id == nil {
		return errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	if metricID <= 0 {
		return errcode.New(errcode.CodeInvalidArgument, "invalid metric id")
	}
	if err := s.meta.DeleteMetric(ctx, id.TenantID, metricID); err != nil {
		if err == repo.ErrNotFound {
			return errcode.New(errcode.CodeNotFound, "metric does not exist")
		}
		return errcode.From(err)
	}
	return nil
}

// GetMetric 按 id 读取指标定义。 | GetMetric reads the metric definition by id.
func (s *Service) GetMetric(ctx context.Context, id *Identity, metricID int64) (*model.MetricDef, error) {
	if id == nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	if metricID <= 0 {
		return nil, errcode.New(errcode.CodeInvalidArgument, "invalid metric id")
	}
	def, err := s.meta.GetMetric(ctx, id.TenantID, metricID)
	if err != nil {
		if err == repo.ErrNotFound {
			return nil, errcode.New(errcode.CodeNotFound, "metric does not exist")
		}
		return nil, errcode.From(err)
	}
	return def, nil
}

// ListMetrics 分页查询指标定义。 | ListMetrics paginates metric definitions.
func (s *Service) ListMetrics(ctx context.Context, id *Identity, domain, keyword string, page dbx.PageReq) (*dbx.PageResp[model.MetricDef], error) {
	if id == nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	page = page.Normalize()
	list, total, err := s.meta.ListMetrics(ctx, id.TenantID, strings.TrimSpace(domain), strings.TrimSpace(keyword), page)
	if err != nil {
		return nil, errcode.From(err)
	}
	return pagePtr(dbx.NewPageResp(list, total, page)), nil
}
