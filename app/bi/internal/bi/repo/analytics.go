package repo

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"platform/pkg/decimals"
)

// MySQLSummary 承担"尚未进入 ClickHouse 的指标"的只读汇总。 | MySQLSummary undertakes a read-only summary of indicators that have not yet entered ClickHouse.
//
// 用途说明：总览要求同时给出项目成本与凭证数，当前 ETL 内置任务只覆盖 | Usage Description: The overview requires displaying both the project cost and the number of vouchers, and the current built-in ETL tasks only cover
// 报销 / 付款 / 合同 / 经营数据四类，因此这两项由 BI 服务直接对业务库做只读统计。 | Reimbursement / Payment / Contract / Operational data are the four types, so these two items are directly read-only statistics on the business database by the BI service.
// 全部语句为 SELECT，且强制 tenant_id + org 数据权限过滤，不写任何业务库数据。 | All statements are SELECT, and tenant_id and org data permission filtering are enforced, without writing any business database data.
type MySQLSummary struct {
	db *sql.DB
}

// NewMySQLSummary 构造只读汇总器。 | NewMySQLSummary constructs a read-only aggregator.
func NewMySQLSummary(db *sql.DB) *MySQLSummary {
	return &MySQLSummary{db: db}
}

// mysqlOrgCondition 生成 MySQL 侧的 org 过滤条件。 | mysqlOrgCondition generates the org filter condition on the MySQL side.
func mysqlOrgCondition(orgIDs []int64) (string, []any) {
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

// ProjectCost 统计经营项目实际成本合计（biz_operation.op_project.actual_cost）。 | ProjectCost totals the actual cost of business projects (biz_operation.op_project.actual_cost).
func (s *MySQLSummary) ProjectCost(ctx context.Context, tenantID int64, orgIDs []int64) (decimals.Amount, int64, error) {
	cond, args := mysqlOrgCondition(orgIDs)
	query := `SELECT COALESCE(SUM(actual_cost), 0), COUNT(*) FROM biz_operation.op_project
WHERE tenant_id = ? AND deleted = 0` + cond
	full := make([]any, 0, len(args)+1)
	full = append(full, tenantID)
	full = append(full, args...)
	var valueRaw string
	var count int64
	if err := s.db.QueryRowContext(ctx, query, full...).Scan(&valueRaw, &count); err != nil {
		return decimals.FromInt(0), 0, fmt.Errorf("repo: 统计项目成本失败: %w", err)
	}
	amount, err := parseAmount(valueRaw)
	if err != nil {
		return decimals.FromInt(0), 0, err
	}
	return amount, count, nil
}

// VoucherCount 统计财务凭证数量（biz_finance.fin_voucher）。 | VoucherCount counts the number of financial vouchers (biz_finance.fin_voucher).
func (s *MySQLSummary) VoucherCount(ctx context.Context, tenantID int64, orgIDs []int64) (decimals.Amount, int64, error) {
	cond, args := mysqlOrgCondition(orgIDs)
	query := `SELECT COUNT(*) FROM biz_finance.fin_voucher WHERE tenant_id = ?` + cond
	full := make([]any, 0, len(args)+1)
	full = append(full, tenantID)
	full = append(full, args...)
	var count int64
	if err := s.db.QueryRowContext(ctx, query, full...).Scan(&count); err != nil {
		return decimals.FromInt(0), 0, fmt.Errorf("repo: 统计凭证数失败: %w", err)
	}
	return decimals.FromInt(count), count, nil
}
