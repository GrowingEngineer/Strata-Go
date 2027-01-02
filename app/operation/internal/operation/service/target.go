package service

import (
	"context"
	"database/sql"
	"time"

	"strata/app/operation/internal/operation/model"
	"strata/app/operation/internal/operation/repo"
	"strata/pkg/decimals"
	"strata/pkg/errcode"
)

// CreateTargetInput 是新建经营目标入参。 | CreateTargetInput is the input parameter for creating a new business target.
type CreateTargetInput struct {
	OrgID       int64           `json:"org_id"`
	Year        int             `json:"year"`
	MetricCode  string          `json:"metric_code"`
	TargetValue decimals.Amount `json:"target_value"`
}

// UpdateTargetInput 是修改目标入参（组织、年度、指标为唯一键，不可改）。 | UpdateTargetInput is used to modify the target input parameters (organization, year, and metric are unique keys and cannot be changed).
type UpdateTargetInput struct {
	TargetValue decimals.Amount `json:"target_value"`
}

// ListTargets 查询年度目标列表（按数据权限过滤）。 | ListTargets Query annual target list (filtered by data permissions).
func (s *Service) ListTargets(ctx context.Context, id *Identity, year int, metricCode string) ([]model.Target, error) {
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	if year <= 0 {
		year = time.Now().Year()
	}
	return s.repo.ListTargets(ctx, id.TenantID, repo.TargetFilter{
		Year:       year,
		MetricCode: normalizeStatus(metricCode),
		Scope:      id.Scope,
		OrgID:      id.OrgID,
	})
}

// CreateTarget 新建经营目标；同租户 + 组织 + 年度 + 指标唯一。 | CreateTarget: Create a new business target; the same tenant, organization, and year must have unique indicators.
func (s *Service) CreateTarget(ctx context.Context, id *Identity, in CreateTargetInput) (*model.Target, error) {
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	if in.Year < 2000 || in.Year > 2999 {
		return nil, errcode.New(errcode.CodeInvalidArgument, "year must be between 2000 and 2999")
	}
	metricCode, err := requireText(in.MetricCode, "metric code")
	if err != nil {
		return nil, err
	}
	if err := requirePositive(in.TargetValue, "target value"); err != nil {
		return nil, err
	}
	orgID := in.OrgID
	if orgID <= 0 {
		orgID = id.OrgID
	}
	if orgID <= 0 {
		return nil, errcode.New(errcode.CodeInvalidArgument, "organization cannot be empty")
	}
	target := &model.Target{
		TenantID:    id.TenantID,
		OrgID:       orgID,
		Year:        in.Year,
		MetricCode:  normalizeStatus(metricCode),
		TargetValue: in.TargetValue,
	}
	if err := s.repo.CreateTarget(ctx, s.repo.DB(), target); err != nil {
		return nil, err
	}
	return s.repo.GetTarget(ctx, s.repo.DB(), id.TenantID, target.ID)
}

// UpdateTarget 修改目标值。 | UpdateTarget Modify target values.
func (s *Service) UpdateTarget(
	ctx context.Context,
	id *Identity,
	targetID int64,
	in UpdateTargetInput,
) (*model.Target, error) {
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	if err := requirePositive(in.TargetValue, "target value"); err != nil {
		return nil, err
	}
	err := s.withTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		current, lerr := s.repo.LockTarget(ctx, tx, id.TenantID, targetID)
		if lerr != nil {
			return lerr
		}
		if !visibleOrgOnly(id.Scope, current.OrgID) {
			return errcode.New(errcode.CodePermissionDenied, "not authorized to modify this organization target")
		}
		return s.repo.UpdateTargetValue(ctx, tx, id.TenantID, targetID, in.TargetValue)
	})
	if err != nil {
		return nil, err
	}
	return s.repo.GetTarget(ctx, s.repo.DB(), id.TenantID, targetID)
}

// AchievementQuery 是目标达成率查询条件。 | AchievementQuery is the query condition for target achievement rate.
type AchievementQuery struct {
	Year       int
	Month      int
	MetricCode string
}

// TargetsAchievement 计算目标达成率：目标值对齐 op_biz_data 同口径区间聚合值。 | TargetsAchievement Calculate target achievement rate: align target values with op_biz_data aggregated values in the same caliber range.
// 口径： | Caliber:
//   - 期间：month=0 取全年 01-01~12-31；month=1..12 取当月首末日； | - Period: month=0 means the whole year 01-01~12-31; month=1..12 means the first and last day of the respective month;
//   - 达成率 = 实际值 / 目标值 × 100%（目标值为 0 时返回 0）； | - Achievement rate = actual value / target value × 100% (returns 0 if target value is 0);
//   - 差额 = 实际值 − 目标值，大于等于 0 视为达成； | - Difference = Actual value − Target value, considered achieved if greater than or equal to 0;
//   - 实际值取 op_biz_data 在可见组织范围内、与目标同组织（org_id 精确匹配）、 | - Actual values take op_biz_data within visible organization scope and match the same organization as the target (exact org_id match),
//     相同 metric_code、相同期间的 sum(value)。 | The sum of value for the same metric_code and the same period.
func (s *Service) TargetsAchievement(
	ctx context.Context,
	id *Identity,
	q AchievementQuery,
) (*model.AchievementSummary, error) {
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	year := q.Year
	if year <= 0 {
		year = time.Now().Year()
	}
	if year < 2000 || year > 2999 {
		return nil, errcode.New(errcode.CodeInvalidArgument, "year must be between 2000 and 2999")
	}
	if q.Month < 0 || q.Month > 12 {
		return nil, errcode.New(errcode.CodeInvalidArgument, "month must be between 1 and 12 (omit for the full year)")
	}
	start := model.NewDate(year, time.Month(1), 1)
	end := model.NewDate(year, time.Month(12), 31)
	if q.Month > 0 {
		start = model.NewDate(year, time.Month(q.Month), 1)
		end = model.LastDayOfMonth(year, time.Month(q.Month))
	}

	targets, err := s.repo.ListTargets(ctx, id.TenantID, repo.TargetFilter{
		Year:       year,
		MetricCode: normalizeStatus(q.MetricCode),
		Scope:      id.Scope,
		OrgID:      id.OrgID,
	})
	if err != nil {
		return nil, err
	}
	metricCodes := make([]string, 0, len(targets))
	seen := make(map[string]struct{}, len(targets))
	for _, t := range targets {
		if _, ok := seen[t.MetricCode]; ok {
			continue
		}
		seen[t.MetricCode] = struct{}{}
		metricCodes = append(metricCodes, t.MetricCode)
	}
	aggregates, err := s.repo.AggregateBizDataByOrg(ctx, id.TenantID, repo.BizDataFilter{
		StartDate: start,
		EndDate:   end,
		Scope:     id.Scope,
		OrgID:     id.OrgID,
	}, metricCodes)
	if err != nil {
		return nil, err
	}

	items := make([]model.AchievementItem, 0, len(targets))
	targetTotal := decimals.Zero()
	actualTotal := decimals.Zero()
	achievedCount := 0
	for _, t := range targets {
		actual := decimals.Zero()
		if byMetric, ok := aggregates[t.OrgID]; ok {
			if v, has := byMetric[t.MetricCode]; has {
				actual = v
			}
		}
		rate, diff, achieved := model.Achievement(t.TargetValue, actual)
		if achieved {
			achievedCount++
		}
		targetTotal = targetTotal.Add(t.TargetValue)
		actualTotal = actualTotal.Add(actual)
		items = append(items, model.AchievementItem{
			TargetID:    t.ID,
			OrgID:       t.OrgID,
			Year:        t.Year,
			MetricCode:  t.MetricCode,
			TargetValue: t.TargetValue,
			ActualValue: actual,
			Diff:        diff,
			Rate:        rate,
			Achieved:    achieved,
		})
	}
	totalRate, _, _ := model.Achievement(targetTotal, actualTotal)
	return &model.AchievementSummary{
		Year:          year,
		Month:         q.Month,
		StartDate:     start,
		EndDate:       end,
		TargetTotal:   targetTotal,
		ActualTotal:   actualTotal,
		Rate:          totalRate,
		Items:         items,
		Count:         len(items),
		AchievedCount: achievedCount,
	}, nil
}
