// Package repo 负责 BI 服务的数据访问：MySQL 存元数据（指标定义、看板配置）， | Package repo is responsible for BI service data access: MySQL stores metadata (metric definitions, dashboard configurations),
// ClickHouse 存时序事实与聚合数据。 | ClickHouse stores time-series fact and aggregated data.
package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"platform/app/bi/internal/bi/model"
	"platform/pkg/dbx"
)

// ErrNotFound 表示记录不存在。 | ErrNotFound indicates that a record does not exist.
var ErrNotFound = errors.New("repo: 记录不存在")

// Repo 是 BI 元数据仓储（MySQL biz_bi）。 | Repo is the BI metadata repository (MySQL biz_bi).
type Repo struct {
	db *sql.DB
}

// New 构造元数据仓储。 | New constructs a metadata repository.
func New(db *sql.DB) *Repo {
	return &Repo{db: db}
}

// DB 返回底层 MySQL 连接，供事务与健康检查复用。 | DB returns the underlying MySQL connection for transaction and health check reuse.
func (r *Repo) DB() *sql.DB { return r.db }

const metricColumns = `id, tenant_id, metric_code, name, domain, agg_type,
	formula, unit, caliber_desc, dims, status, create_time`

const dashboardColumns = `id, tenant_id, code, name, board_type, layout_json, data_scope, status, create_time`

// CreateMetric 写入指标定义。 | CreateMetric writes metric definitions.
func (r *Repo) CreateMetric(ctx context.Context, def *model.MetricDef) error {
	const query = `INSERT INTO biz_bi.bi_metric_def
(id, tenant_id, metric_code, name, domain, agg_type, formula, unit, caliber_desc, dims, status, create_time)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	dims, err := encodeDims(def.Dims)
	if err != nil {
		return err
	}
	if def.CreateTime.IsZero() {
		def.CreateTime = time.Now()
	}
	if _, err := r.db.ExecContext(ctx, query,
		def.ID, def.TenantID, def.MetricCode, def.Name, def.Domain, def.AggType,
		nullString(def.Formula), nullString(def.Unit), nullString(def.CaliberDesc),
		dims, def.Status, def.CreateTime); err != nil {
		return fmt.Errorf("repo: 写入指标定义失败: %w", err)
	}
	return nil
}

// UpdateMetric 按 id 更新指标定义（tenant 内）。 | UpdateMetric updates the metric definition by id (within tenant).
func (r *Repo) UpdateMetric(ctx context.Context, def *model.MetricDef) error {
	const query = `UPDATE biz_bi.bi_metric_def
SET metric_code = ?, name = ?, domain = ?, agg_type = ?, formula = ?, unit = ?, caliber_desc = ?, dims = ?, status = ?
WHERE id = ? AND tenant_id = ?`
	dims, err := encodeDims(def.Dims)
	if err != nil {
		return err
	}
	res, err := r.db.ExecContext(ctx, query,
		def.MetricCode, def.Name, def.Domain, def.AggType,
		nullString(def.Formula), nullString(def.Unit), nullString(def.CaliberDesc),
		dims, def.Status, def.ID, def.TenantID)
	if err != nil {
		return fmt.Errorf("repo: 更新指标定义失败: %w", err)
	}
	return affected(res)
}

// DeleteMetric 按 id 逻辑上不做物理删除，改为置为停用（status=0），保留口径追溯。 | DeleteMetric logically disables the metric by id (status=0) without physical deletion, keeping the caliber traceable.
func (r *Repo) DeleteMetric(ctx context.Context, tenantID, id int64) error {
	const query = `UPDATE biz_bi.bi_metric_def SET status = 0 WHERE id = ? AND tenant_id = ?`
	res, err := r.db.ExecContext(ctx, query, id, tenantID)
	if err != nil {
		return fmt.Errorf("repo: 删除指标定义失败: %w", err)
	}
	return affected(res)
}

// GetMetric 按 id 读取指标定义。 | GetMetric reads the metric definition by id.
func (r *Repo) GetMetric(ctx context.Context, tenantID, id int64) (*model.MetricDef, error) {
	query := `SELECT ` + metricColumns + ` FROM biz_bi.bi_metric_def WHERE id = ? AND tenant_id = ?`
	def, err := scanMetric(r.db.QueryRowContext(ctx, query, id, tenantID))
	if err != nil {
		return nil, err
	}
	return def, nil
}

// GetMetricByCode 按编码读取指标定义（白名单校验用）。 | GetMetricByCode reads the metric definition by code (used for whitelist verification).
func (r *Repo) GetMetricByCode(ctx context.Context, tenantID int64, code string) (*model.MetricDef, error) {
	query := `SELECT ` + metricColumns + ` FROM biz_bi.bi_metric_def WHERE tenant_id = ? AND metric_code = ?`
	return scanMetric(r.db.QueryRowContext(ctx, query, tenantID, code))
}

// ListMetrics 分页查询指标定义。 | ListMetrics paginates metric definitions.
func (r *Repo) ListMetrics(ctx context.Context, tenantID int64, domain, keyword string, page dbx.PageReq) ([]model.MetricDef, int64, error) {
	where := []string{"tenant_id = ?"}
	args := []any{tenantID}
	if domain != "" {
		where = append(where, "domain = ?")
		args = append(args, domain)
	}
	if keyword != "" {
		where = append(where, "(metric_code LIKE ? OR name LIKE ?)")
		like := "%" + keyword + "%"
		args = append(args, like, like)
	}
	cond := strings.Join(where, " AND ")
	var total int64
	if err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM biz_bi.bi_metric_def WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("repo: 统计指标定义失败: %w", err)
	}
	query := `SELECT ` + metricColumns + ` FROM biz_bi.bi_metric_def WHERE ` + cond + ` ORDER BY id DESC LIMIT ? OFFSET ?`
	rows, err := r.db.QueryContext(ctx, query, append(args, page.Limit(), page.Offset())...)
	if err != nil {
		return nil, 0, fmt.Errorf("repo: 查询指标定义失败: %w", err)
	}
	defer rows.Close()
	list := make([]model.MetricDef, 0, page.Limit())
	for rows.Next() {
		item, err := scanMetricRows(rows)
		if err != nil {
			return nil, 0, err
		}
		list = append(list, *item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("repo: 遍历指标定义失败: %w", err)
	}
	return list, total, nil
}

// ListEnabledMetricCodes 返回租户下所有启用的指标编码（查询白名单）。 | ListEnabledMetricCodes returns all enabled metric codes under a tenant (queries the whitelist).
func (r *Repo) ListEnabledMetricCodes(ctx context.Context, tenantID int64) ([]string, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT metric_code FROM biz_bi.bi_metric_def WHERE tenant_id = ? AND status = 1 ORDER BY metric_code`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("repo: 查询指标白名单失败: %w", err)
	}
	defer rows.Close()
	codes := make([]string, 0, 16)
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, fmt.Errorf("repo: 解析指标编码失败: %w", err)
		}
		codes = append(codes, code)
	}
	return codes, rows.Err()
}

// CreateDashboard 写入看板配置。 | CreateDashboard writes dashboard configuration.
func (r *Repo) CreateDashboard(ctx context.Context, board *model.Dashboard) error {
	const query = `INSERT INTO biz_bi.bi_dashboard
(id, tenant_id, code, name, board_type, layout_json, data_scope, status, create_time)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`
	layout, err := model.EncodeLayout(board.Layout)
	if err != nil {
		return err
	}
	if board.CreateTime.IsZero() {
		board.CreateTime = time.Now()
	}
	if _, err := r.db.ExecContext(ctx, query,
		board.ID, board.TenantID, board.Code, board.Name, board.BoardType, layout,
		board.DataScope, board.Status, board.CreateTime); err != nil {
		return fmt.Errorf("repo: 写入看板失败: %w", err)
	}
	return nil
}

// UpdateDashboard 按 id 更新看板配置。 | UpdateDashboard updates dashboard configuration by id.
func (r *Repo) UpdateDashboard(ctx context.Context, board *model.Dashboard) error {
	const query = `UPDATE biz_bi.bi_dashboard
SET code = ?, name = ?, board_type = ?, layout_json = ?, data_scope = ?, status = ?
WHERE id = ? AND tenant_id = ?`
	layout, err := model.EncodeLayout(board.Layout)
	if err != nil {
		return err
	}
	res, err := r.db.ExecContext(ctx, query,
		board.Code, board.Name, board.BoardType, layout, board.DataScope, board.Status,
		board.ID, board.TenantID)
	if err != nil {
		return fmt.Errorf("repo: 更新看板失败: %w", err)
	}
	return affected(res)
}

// DeleteDashboard 物理删除看板配置（看板是纯配置，删除不影响业务数据）。 | DeleteDashboard physically deletes the dashboard configuration (dashboard is purely configurational; deletion does not affect business data).
func (r *Repo) DeleteDashboard(ctx context.Context, tenantID, id int64) error {
	res, err := r.db.ExecContext(ctx,
		`DELETE FROM biz_bi.bi_dashboard WHERE id = ? AND tenant_id = ?`, id, tenantID)
	if err != nil {
		return fmt.Errorf("repo: 删除看板失败: %w", err)
	}
	return affected(res)
}

// GetDashboard 按 id 读取看板。 | GetDashboard reads the dashboard by id.
func (r *Repo) GetDashboard(ctx context.Context, tenantID, id int64) (*model.Dashboard, error) {
	query := `SELECT ` + dashboardColumns + ` FROM biz_bi.bi_dashboard WHERE id = ? AND tenant_id = ?`
	return scanDashboard(r.db.QueryRowContext(ctx, query, id, tenantID))
}

// GetDashboardByCode 按编码读取看板。 | GetDashboardByCode reads the dashboard by code.
func (r *Repo) GetDashboardByCode(ctx context.Context, tenantID int64, code string) (*model.Dashboard, error) {
	query := `SELECT ` + dashboardColumns + ` FROM biz_bi.bi_dashboard WHERE tenant_id = ? AND code = ?`
	return scanDashboard(r.db.QueryRowContext(ctx, query, tenantID, code))
}

// ListDashboards 分页查询看板。 | ListDashboards paginates dashboards.
func (r *Repo) ListDashboards(ctx context.Context, tenantID int64, keyword string, page dbx.PageReq) ([]model.Dashboard, int64, error) {
	where := []string{"tenant_id = ?"}
	args := []any{tenantID}
	if keyword != "" {
		where = append(where, "(code LIKE ? OR name LIKE ?)")
		like := "%" + keyword + "%"
		args = append(args, like, like)
	}
	cond := strings.Join(where, " AND ")
	var total int64
	if err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM biz_bi.bi_dashboard WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("repo: 统计看板失败: %w", err)
	}
	query := `SELECT ` + dashboardColumns + ` FROM biz_bi.bi_dashboard WHERE ` + cond + ` ORDER BY id DESC LIMIT ? OFFSET ?`
	rows, err := r.db.QueryContext(ctx, query, append(args, page.Limit(), page.Offset())...)
	if err != nil {
		return nil, 0, fmt.Errorf("repo: 查询看板失败: %w", err)
	}
	defer rows.Close()
	list := make([]model.Dashboard, 0, page.Limit())
	for rows.Next() {
		item, err := scanDashboardRows(rows)
		if err != nil {
			return nil, 0, err
		}
		list = append(list, *item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("repo: 遍历看板失败: %w", err)
	}
	return list, total, nil
}

// CountByCode 判断同租户下编码是否已存在（excludeID>0 时排除自身）。 | CountByCode checks whether a code already exists under the same tenant (excludeID>0 excludes itself).
func (r *Repo) CountByCode(ctx context.Context, table string, tenantID int64, code string, excludeID int64) (int, error) {
	allowed := map[string]bool{"bi_metric_def": true, "bi_dashboard": true}
	if !allowed[table] {
		return 0, fmt.Errorf("repo: 不支持的表 %s", table)
	}
	column := "code"
	if table == "bi_metric_def" {
		column = "metric_code"
	}
	query := `SELECT COUNT(*) FROM biz_bi.` + table + ` WHERE tenant_id = ? AND ` + column + ` = ? AND id <> ?`
	var n int
	if err := r.db.QueryRowContext(ctx, query, tenantID, code, excludeID).Scan(&n); err != nil {
		return 0, fmt.Errorf("repo: 校验编码唯一性失败: %w", err)
	}
	return n, nil
}

// scanMetric 读取单行指标定义。 | scanMetric reads a single-row metric definition.
func scanMetric(row *sql.Row) (*model.MetricDef, error) {
	var (
		def                            model.MetricDef
		formula, unit, caliber, dimRaw sql.NullString
	)
	err := row.Scan(&def.ID, &def.TenantID, &def.MetricCode, &def.Name, &def.Domain, &def.AggType,
		&formula, &unit, &caliber, &dimRaw, &def.Status, &def.CreateTime)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("repo: 解析指标定义失败: %w", err)
	}
	def.Formula = nullable(formula)
	def.Unit = nullable(unit)
	def.CaliberDesc = nullable(caliber)
	def.Dims = decodeDims(dimRaw)
	return &def, nil
}

// scanMetricRows 从游标读取指标定义。 | scanMetricRows reads metric definitions from a cursor.
func scanMetricRows(rows *sql.Rows) (*model.MetricDef, error) {
	var (
		def                            model.MetricDef
		formula, unit, caliber, dimRaw sql.NullString
	)
	if err := rows.Scan(&def.ID, &def.TenantID, &def.MetricCode, &def.Name, &def.Domain, &def.AggType,
		&formula, &unit, &caliber, &dimRaw, &def.Status, &def.CreateTime); err != nil {
		return nil, fmt.Errorf("repo: 解析指标定义失败: %w", err)
	}
	def.Formula = nullable(formula)
	def.Unit = nullable(unit)
	def.CaliberDesc = nullable(caliber)
	def.Dims = decodeDims(dimRaw)
	return &def, nil
}

// scanDashboard 读取单行看板。 | scanDashboard reads a single-row dashboard.
func scanDashboard(row *sql.Row) (*model.Dashboard, error) {
	var (
		board  model.Dashboard
		layout sql.NullString
	)
	err := row.Scan(&board.ID, &board.TenantID, &board.Code, &board.Name, &board.BoardType,
		&layout, &board.DataScope, &board.Status, &board.CreateTime)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("repo: 解析看板失败: %w", err)
	}
	blocks, err := model.DecodeLayout(layout.String)
	if err != nil {
		return nil, err
	}
	board.Layout = blocks
	return &board, nil
}

// scanDashboardRows 从游标读取看板。 | scanDashboardRows reads dashboards from a cursor.
func scanDashboardRows(rows *sql.Rows) (*model.Dashboard, error) {
	var (
		board  model.Dashboard
		layout sql.NullString
	)
	if err := rows.Scan(&board.ID, &board.TenantID, &board.Code, &board.Name, &board.BoardType,
		&layout, &board.DataScope, &board.Status, &board.CreateTime); err != nil {
		return nil, fmt.Errorf("repo: 解析看板失败: %w", err)
	}
	blocks, err := model.DecodeLayout(layout.String)
	if err != nil {
		return nil, err
	}
	board.Layout = blocks
	return &board, nil
}

// affected 把受影响行数转换为 ErrNotFound。 | affected converts affected rows into ErrNotFound.
func affected(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("repo: 读取受影响行数失败: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// nullString 把可选字符串转换为 sql.NullString。 | nullString converts an optional string to sql.NullString.
func nullString(raw *string) sql.NullString {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: strings.TrimSpace(*raw), Valid: true}
}

// nullable 把 sql.NullString 转回可选字符串。 | nullable converts sql.NullString back to an optional string.
func nullable(raw sql.NullString) *string {
	if !raw.Valid || raw.String == "" {
		return nil
	}
	value := raw.String
	return &value
}

// encodeDims 把维度列表编码为 JSON 数组文本。 | encodeDims encodes a dimension list as JSON array text.
func encodeDims(dims []string) (string, error) {
	if len(dims) == 0 {
		return "[]", nil
	}
	raw, err := json.Marshal(dims)
	if err != nil {
		return "", fmt.Errorf("repo: 编码维度失败: %w", err)
	}
	return string(raw), nil
}

// decodeDims 解析维度 JSON 数组文本。 | decodeDims parses dimension JSON array text.
func decodeDims(raw sql.NullString) []string {
	if !raw.Valid || strings.TrimSpace(raw.String) == "" {
		return nil
	}
	var dims []string
	if err := json.Unmarshal([]byte(raw.String), &dims); err != nil {
		return nil
	}
	return dims
}
