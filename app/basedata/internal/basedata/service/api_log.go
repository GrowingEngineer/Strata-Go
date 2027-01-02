package service

import (
	"context"
	"strings"
	"time"

	"strata/app/basedata/internal/basedata/model"
	"strata/app/basedata/internal/basedata/repo"
	"strata/pkg/authx"
	"strata/pkg/dbx"
	"strata/pkg/errcode"
)

// apiLogStatTopN 是按功能、按用户统计返回的最大行数。 | apiLogStatTopN is the maximum number of rows returned by function and user statistics.
const apiLogStatTopN = 50

// APILogListFilter 是接口调用日志查询的筛选参数（时间已解析为 time.Time）。 | APILogListFilter is the filter for API call log queries (times already parsed into time.Time).
type APILogListFilter struct {
	Keyword   string
	Module    string
	Method    string
	APIKey    string
	Success   *bool
	UserID    *int64
	StartTime *time.Time
	EndTime   *time.Time
}

// toRepoFilter 校验筛选条件并转换为仓储层结构。 | toRepoFilter validates the filter and converts it into the repository structure.
func (f APILogListFilter) toRepoFilter() (repo.APILogFilter, error) {
	if f.UserID != nil && *f.UserID < 0 {
		return repo.APILogFilter{}, invalid("user_id is invalid")
	}
	if f.StartTime != nil && f.EndTime != nil && f.EndTime.Before(*f.StartTime) {
		return repo.APILogFilter{}, invalid("end_time cannot be earlier than start_time")
	}
	out := repo.APILogFilter{
		Keyword: strings.TrimSpace(f.Keyword),
		Module:  strings.TrimSpace(f.Module),
		Method:  strings.ToUpper(strings.TrimSpace(f.Method)),
		APIKey:  strings.TrimSpace(f.APIKey),
		Success: f.Success,
		UserID:  f.UserID,
	}
	if f.StartTime != nil {
		ms := f.StartTime.UnixMilli()
		out.StartTime = &ms
	}
	if f.EndTime != nil {
		ms := f.EndTime.UnixMilli()
		out.EndTime = &ms
	}
	return out, nil
}

// requireLogin 校验调用方已登录；接口日志为平台级只读运维数据，任何登录用户均可查询，不区分租户。 | requireLogin verifies the caller is signed in; API logs are strata-level read-only operational data available to any signed-in user, not partitioned by tenant.
func requireLogin(c *authx.Claims) error {
	if c == nil || c.UserID <= 0 {
		return errcode.New(errcode.CodeUnauthenticated, "missing access token")
	}
	return nil
}

// ListAPILogs 分页查询接口调用日志（按时间倒序，不含参数与返回结果大字段）。 | ListAPILogs paginates API call logs (newest first, without the large parameter and response fields).
func (s *Service) ListAPILogs(ctx context.Context, c *authx.Claims, f APILogListFilter, page dbx.PageReq) (*dbx.PageResp[model.APILog], error) {
	if err := requireLogin(c); err != nil {
		return nil, err
	}
	filter, err := f.toRepoFilter()
	if err != nil {
		return nil, err
	}
	page = page.Normalize()
	filter.Offset = page.Offset()
	filter.Limit = page.Limit()
	list, total, err := s.repo.ListAPILogs(ctx, nil, filter)
	if err != nil {
		return nil, mapRepoErr(err, "", "")
	}
	resp := dbx.NewPageResp(list, total, page)
	return &resp, nil
}

// GetAPILog 查询单条接口调用日志详情（含调用参数与返回结果）。 | GetAPILog returns the detail of one API call log (including call parameters and response result).
func (s *Service) GetAPILog(ctx context.Context, c *authx.Claims, id int64) (*model.APILog, error) {
	if err := requireLogin(c); err != nil {
		return nil, err
	}
	if id <= 0 {
		return nil, invalid("invalid API log id")
	}
	item, err := s.repo.GetAPILog(ctx, nil, id)
	if err != nil {
		return nil, mapRepoErr(err, "API call log does not exist", "")
	}
	return item, nil
}

// APILogStats 按功能与用户统计接口访问次数，并返回总体统计；筛选条件与列表接口一致。 | APILogStats counts API visits by function and by user and returns the overall statistics; filters match the list endpoint.
func (s *Service) APILogStats(ctx context.Context, c *authx.Claims, f APILogListFilter) (*model.APILogStats, error) {
	if err := requireLogin(c); err != nil {
		return nil, err
	}
	filter, err := f.toRepoFilter()
	if err != nil {
		return nil, err
	}
	summary, err := s.repo.APILogSummaryStat(ctx, nil, filter)
	if err != nil {
		return nil, mapRepoErr(err, "", "")
	}
	byFunc, err := s.repo.APILogFuncStats(ctx, nil, filter, apiLogStatTopN)
	if err != nil {
		return nil, mapRepoErr(err, "", "")
	}
	byUser, err := s.repo.APILogUserStats(ctx, nil, filter, apiLogStatTopN)
	if err != nil {
		return nil, mapRepoErr(err, "", "")
	}
	return &model.APILogStats{Summary: *summary, ByFunc: byFunc, ByUser: byUser}, nil
}
