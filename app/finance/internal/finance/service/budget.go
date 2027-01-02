package service

import (
	"context"
	"database/sql"
	"strings"

	"strata/app/finance/internal/finance/model"
	"strata/app/finance/internal/finance/repo"
	"strata/pkg/dbx"
	"strata/pkg/decimals"
	"strata/pkg/errcode"
)

// 预算流水的业务类型沿用单据业务类型常量。 | The business type of budget transactions follows the constant of the document business type.
const (
	BudgetBizExpense = model.BizTypeExpense
	BudgetBizPayment = model.BizTypePayment
	BudgetBizManual  = "manual"
)

// BudgetListFilter 是预算列表筛选条件。 | BudgetListFilter is the filter condition for the budget list.
type BudgetListFilter struct {
	Year        int
	SubjectCode string
	Page        dbx.PageReq
}

// CreateBudgetInput 是新建预算入参。 | CreateBudgetInput is the input parameter for creating a new budget.
type CreateBudgetInput struct {
	Year        int             `json:"year"`
	SubjectCode string          `json:"subject_code"`
	TotalAmount decimals.Amount `json:"total_amount"`
	OrgID       int64           `json:"org_id"`
}

// UpdateBudgetInput 是调整预算总额入参，Version 用于乐观锁。 | UpdateBudgetInput adjusts the total budget as a parameter, and Version is used for optimistic locks.
type UpdateBudgetInput struct {
	TotalAmount *decimals.Amount `json:"total_amount"`
	Version     int              `json:"version"`
}

// BudgetExecInput 是手工释放/转已用的入参。 | BudgetExecInput is the input parameter for manual release/transfer to used.
type BudgetExecInput struct {
	Amount  decimals.Amount `json:"amount"`
	BizType string          `json:"biz_type"`
	BizID   string          `json:"biz_id"`
}

// ListBudgets 分页查询预算。 | ListBudgets queries budgets with pagination.
func (s *Service) ListBudgets(ctx context.Context, id *Identity, f BudgetListFilter) (dbx.PageResp[model.Budget], error) {
	if err := requireTenant(id); err != nil {
		return dbx.PageResp[model.Budget]{}, err
	}
	list, total, err := s.repo.ListBudgets(ctx, id.TenantID, repo.BudgetFilter{
		Year:    f.Year,
		Subject: strings.TrimSpace(f.SubjectCode),
		Page:    f.Page,
		Scope:   id.Scope,
	})
	if err != nil {
		return dbx.PageResp[model.Budget]{}, err
	}
	return dbx.NewPageResp(list, total, f.Page), nil
}

// CreateBudget 新建年度科目预算，初始已用额与冻结额均为 0。 | CreateBudget creates a new annual account budget, with both used amount and frozen amount initially set to 0.
func (s *Service) CreateBudget(ctx context.Context, id *Identity, in CreateBudgetInput) (*model.Budget, error) {
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	if !isValidPeriod(in.Year, 1) {
		return nil, errcode.New(errcode.CodeInvalidArgument, "invalid budget year")
	}
	subject := strings.TrimSpace(in.SubjectCode)
	if subject == "" {
		return nil, errcode.New(errcode.CodeInvalidArgument, "budget subject code cannot be empty")
	}
	total := model.NormalizeAmount(in.TotalAmount)
	if total.IsZero() || total.IsNegative() {
		return nil, errcode.New(errcode.CodeInvalidArgument, "budget total must be greater than 0")
	}
	orgID := in.OrgID
	if orgID <= 0 {
		orgID = id.OrgID
	}
	orgPath := ""
	if orgID > 0 {
		if p, err := s.repo.QueryOrgPath(ctx, orgID); err == nil {
			orgPath = p
		}
	}
	budget := &model.Budget{
		TenantID:     id.TenantID,
		OrgID:        orgID,
		OrgPath:      orgPath,
		Year:         in.Year,
		SubjectCode:  subject,
		TotalAmount:  total,
		UsedAmount:   decimals.Zero(),
		FrozenAmount: decimals.Zero(),
		Version:      1,
	}
	if err := s.repo.CreateBudget(ctx, budget); err != nil {
		return nil, err
	}
	return s.repo.GetBudget(ctx, id.TenantID, budget.ID)
}

// UpdateBudget 调整预算总额，使用 version 乐观锁，版本冲突返回 40901。 | UpdateBudget adjusts the total budget, using version optimistic locking; version conflicts return 40901.
func (s *Service) UpdateBudget(ctx context.Context, id *Identity, budgetID int64, in UpdateBudgetInput) (*model.Budget, error) {
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	current, err := s.repo.GetBudget(ctx, id.TenantID, budgetID)
	if err != nil {
		return nil, err
	}
	total := current.TotalAmount
	if in.TotalAmount != nil {
		total = model.NormalizeAmount(*in.TotalAmount)
	}
	if total.IsZero() || total.IsNegative() {
		return nil, errcode.New(errcode.CodeInvalidArgument, "budget total must be greater than 0")
	}
	committed := current.UsedAmount.Add(current.FrozenAmount)
	if total.Cmp(committed) < 0 {
		return nil, errcode.Newf(errcode.CodeInvalidArgument,
			"budget total cannot be less than used + frozen amount (%s)", committed.StringFixed(2))
	}
	version := in.Version
	if version <= 0 {
		version = current.Version
	}
	// 乐观锁：以读到的 version 作为 CAS 条件，未命中说明并发修改。 | Optimistic lock: uses the read version as the CAS condition; a missed mark indicates concurrent modification.
	ok, err := s.repo.UpdateBudgetTotal(ctx, id.TenantID, budgetID, total, version)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errcode.New(errcode.CodeConflict, "budget has been modified by another user; please refresh and retry")
	}
	return s.repo.GetBudget(ctx, id.TenantID, budgetID)
}

// ListBudgetExecs 分页查询预算执行流水。 | ListBudgetExecs paginates the query of budget execution transactions.
func (s *Service) ListBudgetExecs(ctx context.Context, id *Identity, budgetID int64, page dbx.PageReq) (dbx.PageResp[model.BudgetExec], error) {
	if err := requireTenant(id); err != nil {
		return dbx.PageResp[model.BudgetExec]{}, err
	}
	if _, err := s.repo.GetBudget(ctx, id.TenantID, budgetID); err != nil {
		return dbx.PageResp[model.BudgetExec]{}, err
	}
	list, total, err := s.repo.ListExecs(ctx, id.TenantID, budgetID, page)
	if err != nil {
		return dbx.PageResp[model.BudgetExec]{}, err
	}
	return dbx.NewPageResp(list, total, page), nil
}

// ReleaseBudget 手工释放预算冻结（写 RELEASE 流水）。 | ReleaseBudget manually releases budget freeze (writes RELEASE transaction).
func (s *Service) ReleaseBudget(ctx context.Context, id *Identity, budgetID int64, in BudgetExecInput) (*model.Budget, error) {
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	amount := model.NormalizeAmount(in.Amount)
	if amount.IsZero() || amount.IsNegative() {
		return nil, errcode.New(errcode.CodeInvalidArgument, "release amount must be greater than 0")
	}
	bizType := strings.TrimSpace(in.BizType)
	if bizType == "" {
		bizType = BudgetBizManual
	}
	if _, err := s.repo.GetBudget(ctx, id.TenantID, budgetID); err != nil {
		return nil, err
	}
	if err := dbx.WithTx(ctx, s.repo.DB(), nil, func(ctx context.Context, tx *sql.Tx) error {
		return s.releaseBudget(ctx, tx, id.TenantID, budgetID, amount, bizType, strings.TrimSpace(in.BizID))
	}); err != nil {
		return nil, err
	}
	return s.repo.GetBudget(ctx, id.TenantID, budgetID)
}

// ConsumeBudget 手工把预算冻结转为已用（写 CONSUME 流水）。 | Manually convert the frozen budget in ConsumeBudget to used (write CONSUME transaction).
func (s *Service) ConsumeBudget(ctx context.Context, id *Identity, budgetID int64, in BudgetExecInput) (*model.Budget, error) {
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	amount := model.NormalizeAmount(in.Amount)
	if amount.IsZero() || amount.IsNegative() {
		return nil, errcode.New(errcode.CodeInvalidArgument, "amount transferred to used must be greater than 0")
	}
	bizType := strings.TrimSpace(in.BizType)
	if bizType == "" {
		bizType = BudgetBizManual
	}
	if _, err := s.repo.GetBudget(ctx, id.TenantID, budgetID); err != nil {
		return nil, err
	}
	if err := dbx.WithTx(ctx, s.repo.DB(), nil, func(ctx context.Context, tx *sql.Tx) error {
		return s.consumeBudget(ctx, tx, id.TenantID, budgetID, amount, bizType, strings.TrimSpace(in.BizID))
	}); err != nil {
		return nil, err
	}
	return s.repo.GetBudget(ctx, id.TenantID, budgetID)
}
