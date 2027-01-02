package service

import (
	"context"
	"strings"
	"time"

	"strata/app/bi/internal/bi/model"
	"strata/app/bi/internal/bi/repo"
	"strata/pkg/dbx"
	"strata/pkg/decimals"
	"strata/pkg/errcode"
	"strata/pkg/i18n"
	"strata/pkg/idgen"
)

// RenderBlock 是看板单块的取数结果。 | RenderBlock is the data retrieval result of a single dashboard block.
type RenderBlock struct {
	Key         string              `json:"key"`
	Title       string              `json:"title"`
	Type        string              `json:"type,omitempty"`
	Metric      string              `json:"metric"`
	MetricName  string              `json:"metric_name"`
	Granularity string              `json:"granularity"`
	Agg         string              `json:"agg"`
	Start       string              `json:"start"`
	End         string              `json:"end"`
	Unit        string              `json:"unit"`
	Caliber     string              `json:"caliber"`
	Source      string              `json:"source"`
	Value       decimals.Amount     `json:"value"`
	RowCount    int64               `json:"row_count"`
	Series      []model.SeriesPoint `json:"series"`
	Error       string              `json:"error,omitempty"`
}

// RenderResult 是看板渲染结果。 | RenderResult is the rendered result of a dashboard.
type RenderResult struct {
	DashboardID int64         `json:"dashboard_id"`
	Code        string        `json:"code"`
	Name        string        `json:"name"`
	BoardType   string        `json:"board_type"`
	DataScope   string        `json:"data_scope"`
	RenderedAt  string        `json:"rendered_at"`
	Blocks      []RenderBlock `json:"blocks"`
}

// CreateDashboard 新建看板。 | CreateDashboard creates a new dashboard.
func (s *Service) CreateDashboard(ctx context.Context, id *Identity, in model.DashboardInput) (*model.Dashboard, error) {
	if id == nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	if err := in.Validate(); err != nil {
		return nil, errcode.New(errcode.CodeInvalidArgument, err.Error())
	}
	exists, err := s.meta.CountByCode(ctx, "bi_dashboard", id.TenantID, in.Code, 0)
	if err != nil {
		return nil, errcode.From(err)
	}
	if exists > 0 {
		return nil, errcode.Newf(errcode.CodeConflict, "dashboard code already exists: %v", in.Code)
	}
	newID, err := idgen.NextID()
	if err != nil {
		return nil, errcode.From(err)
	}
	board := &model.Dashboard{
		ID:         newID,
		TenantID:   id.TenantID,
		Code:       in.Code,
		Name:       in.Name,
		BoardType:  in.BoardType,
		Layout:     in.Layout,
		DataScope:  in.DataScope,
		Status:     model.StatusEnabled,
		CreateTime: time.Now(),
	}
	if in.Status != nil {
		board.Status = *in.Status
	}
	if err := s.meta.CreateDashboard(ctx, board); err != nil {
		return nil, errcode.From(err)
	}
	return board, nil
}

// UpdateDashboard 更新看板（布局与口径）。 | UpdateDashboard (layout and caliber) of the Kanban board.
func (s *Service) UpdateDashboard(ctx context.Context, id *Identity, boardID int64, in model.DashboardInput) (*model.Dashboard, error) {
	if id == nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	if boardID <= 0 {
		return nil, errcode.New(errcode.CodeInvalidArgument, "invalid dashboard id")
	}
	if err := in.Validate(); err != nil {
		return nil, errcode.New(errcode.CodeInvalidArgument, err.Error())
	}
	current, err := s.meta.GetDashboard(ctx, id.TenantID, boardID)
	if err != nil {
		if err == repo.ErrNotFound {
			return nil, errcode.New(errcode.CodeNotFound, "dashboard does not exist")
		}
		return nil, errcode.From(err)
	}
	exists, err := s.meta.CountByCode(ctx, "bi_dashboard", id.TenantID, in.Code, boardID)
	if err != nil {
		return nil, errcode.From(err)
	}
	if exists > 0 {
		return nil, errcode.Newf(errcode.CodeConflict, "dashboard code already exists: %v", in.Code)
	}
	updated := &model.Dashboard{
		ID:        boardID,
		TenantID:  id.TenantID,
		Code:      in.Code,
		Name:      in.Name,
		BoardType: in.BoardType,
		Layout:    in.Layout,
		DataScope: in.DataScope,
		Status:    current.Status,
	}
	if in.Status != nil {
		updated.Status = *in.Status
	}
	if err := s.meta.UpdateDashboard(ctx, updated); err != nil {
		if err == repo.ErrNotFound {
			return nil, errcode.New(errcode.CodeNotFound, "dashboard does not exist")
		}
		return nil, errcode.From(err)
	}
	updated.CreateTime = current.CreateTime
	return updated, nil
}

// DeleteDashboard 删除看板配置。 | DeleteDashboard Delete dashboard configuration.
func (s *Service) DeleteDashboard(ctx context.Context, id *Identity, boardID int64) error {
	if id == nil {
		return errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	if boardID <= 0 {
		return errcode.New(errcode.CodeInvalidArgument, "invalid dashboard id")
	}
	if err := s.meta.DeleteDashboard(ctx, id.TenantID, boardID); err != nil {
		if err == repo.ErrNotFound {
			return errcode.New(errcode.CodeNotFound, "dashboard does not exist")
		}
		return errcode.From(err)
	}
	return nil
}

// GetDashboard 按 id 读取看板。 | GetDashboard reads the dashboard by id.
func (s *Service) GetDashboard(ctx context.Context, id *Identity, boardID int64) (*model.Dashboard, error) {
	if id == nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	if boardID <= 0 {
		return nil, errcode.New(errcode.CodeInvalidArgument, "invalid dashboard id")
	}
	board, err := s.meta.GetDashboard(ctx, id.TenantID, boardID)
	if err != nil {
		if err == repo.ErrNotFound {
			return nil, errcode.New(errcode.CodeNotFound, "dashboard does not exist")
		}
		return nil, errcode.From(err)
	}
	return board, nil
}

// ListDashboards 分页查询看板。 | ListDashboards paginates dashboards.
func (s *Service) ListDashboards(ctx context.Context, id *Identity, keyword string, page dbx.PageReq) (*dbx.PageResp[model.Dashboard], error) {
	if id == nil {
		return nil, errcode.New(errcode.CodeUnauthenticated, "missing login information")
	}
	page = page.Normalize()
	list, total, err := s.meta.ListDashboards(ctx, id.TenantID, strings.TrimSpace(keyword), page)
	if err != nil {
		return nil, errcode.From(err)
	}
	return pagePtr(dbx.NewPageResp(list, total, page)), nil
}

// Render 按 layout_json 逐块取数，返回每块的指标、口径与数值。 | Render fetches data block by block according to layout_json, returning each block's metrics, scope, and values.
//
// 单块失败不影响整体：该块记录 error 字段，其余块照常返回，便于前端局部降级。 | Single block failure does not affect the whole: the block records an error field, and the other blocks return as usual, facilitating partial frontend degradation.
func (s *Service) Render(ctx context.Context, id *Identity, boardID int64) (*RenderResult, error) {
	board, err := s.GetDashboard(ctx, id, boardID)
	if err != nil {
		return nil, err
	}
	result := &RenderResult{
		DashboardID: board.ID,
		Code:        board.Code,
		Name:        board.Name,
		BoardType:   board.BoardType,
		DataScope:   board.DataScope,
		RenderedAt:  time.Now().Format("2006-01-02 15:04:05"),
		Blocks:      make([]RenderBlock, 0, len(board.Layout)),
	}
	for _, block := range board.Layout {
		item := RenderBlock{
			Key:         block.Key,
			Title:       block.Title,
			Type:        block.Type,
			Metric:      block.Metric,
			Granularity: strings.ToLower(block.Granularity),
			Agg:         strings.ToLower(block.Agg),
			Start:       block.Start,
			End:         block.End,
			Series:      make([]model.SeriesPoint, 0),
		}
		if item.Granularity == "" {
			item.Granularity = strings.ToLower(model.GranularityDay)
		}
		if item.Agg == "" {
			item.Agg = strings.ToLower(model.AggSum)
		}
		res, qerr := s.Query(ctx, id, QueryRequest{
			MetricCode:  block.Metric,
			Start:       block.Start,
			End:         block.End,
			Granularity: block.Granularity,
			Agg:         block.Agg,
			OrgID:       block.OrgID,
		})
		if qerr != nil {
			item.Error = errcode.From(qerr).MessageFor(i18n.FromContext(ctx))
			result.Blocks = append(result.Blocks, item)
			continue
		}
		item.MetricName = res.MetricName
		item.Unit = res.Unit
		item.Caliber = res.Caliber
		item.Source = res.Source
		item.Value = res.Total
		item.RowCount = res.RowCount
		item.Series = res.Series
		item.Start = res.Start
		item.End = res.End
		result.Blocks = append(result.Blocks, item)
	}
	return result, nil
}
