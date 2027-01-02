package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"strata/app/finance/internal/finance/model"
	"strata/pkg/errcode"
)

// ListPeriods 列出某年的会计期间；year=0 时使用当前年份。 | ListPeriods lists accounting periods of a year; when year=0, current year is used.
func (s *Service) ListPeriods(ctx context.Context, id *Identity, year int) ([]model.Period, error) {
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	if year <= 0 {
		year = time.Now().Year()
	}
	if !isValidPeriod(year, 1) {
		return nil, errcode.New(errcode.CodeInvalidArgument, "invalid year")
	}
	return s.repo.ListPeriods(ctx, id.TenantID, year)
}

// InitPeriods 初始化某年的 12 个会计期间，重复调用幂等（已存在的期间不再新增）。 | InitPeriods initializes the 12 accounting periods of a certain year, and repeated calls are idempotent (existing periods will not be added again).
func (s *Service) InitPeriods(ctx context.Context, id *Identity, year int) ([]model.Period, error) {
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	if year <= 0 {
		year = time.Now().Year()
	}
	if !isValidPeriod(year, 1) {
		return nil, errcode.New(errcode.CodeInvalidArgument, "invalid year")
	}
	if _, err := s.repo.EnsurePeriods(ctx, id.TenantID, year); err != nil {
		return nil, err
	}
	return s.repo.ListPeriods(ctx, id.TenantID, year)
}

// ClosePeriod 关账：关账后该期间禁止新增/修改凭证。 | ClosePeriod: After closing accounts, new or modified vouchers are prohibited during this period.
func (s *Service) ClosePeriod(ctx context.Context, id *Identity, year, month int) (*model.Period, error) {
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	if !isValidPeriod(year, month) {
		return nil, errcode.New(errcode.CodeInvalidArgument, "invalid year/month")
	}
	period, err := s.repo.GetPeriod(ctx, s.repo.DB(), id.TenantID, year, month)
	if err != nil {
		return nil, err
	}
	if period.Status == model.PeriodClosed {
		return nil, errcode.New(errcode.CodeConflict, "this period is already closed; no need to close again")
	}
	ok, err := s.repo.ClosePeriod(ctx, id.TenantID, year, month, id.UserID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errcode.New(errcode.CodeConflict, "this period is already closed; no need to close again")
	}
	if err := s.repo.WriteAudit(ctx, id.TenantID, id.OrgID, id.UserID, "finance", "period.close", "fin_period",
		periodKey(year, month), map[string]any{"year": year, "month": month}); err != nil {
		return nil, err
	}
	return s.repo.GetPeriod(ctx, s.repo.DB(), id.TenantID, year, month)
}

// ReopenPeriod 反关账：必须给出原因，并写入平台审计日志。 | ReopenPeriod reverses the closing: a reason must be provided and logged in the strata audit log.
func (s *Service) ReopenPeriod(ctx context.Context, id *Identity, year, month int, reason string) (*model.Period, error) {
	if err := requireTenant(id); err != nil {
		return nil, err
	}
	if !isValidPeriod(year, month) {
		return nil, errcode.New(errcode.CodeInvalidArgument, "invalid year/month")
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, errcode.New(errcode.CodeInvalidArgument, "reason is required when reversing period close")
	}
	period, err := s.repo.GetPeriod(ctx, s.repo.DB(), id.TenantID, year, month)
	if err != nil {
		return nil, err
	}
	if period.Status == model.PeriodOpen {
		return nil, errcode.New(errcode.CodeConflict, "this period is not closed; no need to reopen")
	}
	ok, err := s.repo.ReopenPeriod(ctx, id.TenantID, year, month)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errcode.New(errcode.CodeConflict, "this period is not closed; no need to reopen")
	}
	if err := s.repo.WriteAudit(ctx, id.TenantID, id.OrgID, id.UserID, "finance", "period.reopen", "fin_period",
		periodKey(year, month), map[string]any{"year": year, "month": month, "reason": reason}); err != nil {
		return nil, err
	}
	return s.repo.GetPeriod(ctx, s.repo.DB(), id.TenantID, year, month)
}

// periodKey 生成期间审计业务主键，如 2026-12。 | periodKey generates audit business key for the period, e.g., 2026-12.
func periodKey(year, month int) string {
	return fmt.Sprintf("%04d-%02d", year, month)
}

// ensurePeriodOpen 校验期间存在且未关账，供凭证写入使用。 | ensurePeriodOpen Checks that the period exists and is not closed, for use in voucher entry.
func (s *Service) ensurePeriodOpen(ctx context.Context, tenantID int64, year, month int) error {
	if !isValidPeriod(year, month) {
		return errcode.New(errcode.CodeInvalidArgument, "invalid accounting year/month")
	}
	period, err := s.repo.GetPeriod(ctx, s.repo.DB(), tenantID, year, month)
	if err != nil {
		return err
	}
	if period.Status == model.PeriodClosed {
		return errcode.New(errcode.CodeConflict, "accounting period is closed; adding or modifying vouchers is not allowed")
	}
	return nil
}
