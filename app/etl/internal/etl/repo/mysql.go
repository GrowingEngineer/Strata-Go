// Package repo 提供 ETL 服务的数据访问能力：任务定义走 MySQL，水位与事实走 ClickHouse。 | The package repo provides data access capabilities for ETL services: task definitions use MySQL, while watermarks and facts use ClickHouse.
package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"strata/app/etl/internal/etl/model"
)

// ErrNotFound 表示记录不存在。 | ErrNotFound indicates that a record does not exist.
var ErrNotFound = errors.New("record does not exist")

// MySQL 是任务定义与源数据读取的仓储。 | MySQL is the repository for task definitions and source data reading.
//
// 安全约束：源表与列名全部来自 model.Job 的结构化字段，且已在 model.Validate 中做过 | Security constraint: source table and column names all come from structured fields of model.Job, and have been validated in model.Validate.
// 白名单与标识符正则校验；本层不再接受任何外部 SQL 文本。 | Whitelist and identifier regex check; This layer no longer accepts any external SQL text.
type MySQL struct {
	db *sql.DB
}

// NewMySQL 创建 MySQL 仓储。 | NewMySQL creates a MySQL repository.
func NewMySQL(db *sql.DB) *MySQL { return &MySQL{db: db} }

// DB 返回底层连接。 | DB returns the underlying connection.
func (r *MySQL) DB() *sql.DB { return r.db }

const jobColumns = `id, tenant_id, job_code, name, source_table, id_column, value_column, date_column,
	org_column, status_column, status_value, deleted_column, dim_column, metric_column, metric_code,
	domain, batch_size, enabled, create_time, update_time`

// CreateJob 写入任务定义。 | CreateJob writes task definitions.
func (r *MySQL) CreateJob(ctx context.Context, job *model.Job) error {
	const query = `INSERT INTO biz_bi.etl_job
(id, tenant_id, job_code, name, source_table, id_column, value_column, date_column, org_column,
 status_column, status_value, deleted_column, dim_column, metric_column, metric_code, domain,
 batch_size, enabled)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	_, err := r.db.ExecContext(ctx, query, job.ID, job.TenantID, job.JobCode, job.Name, job.SourceTable,
		job.IDColumn, job.ValueColumn, job.DateColumn, job.OrgColumn, nullString(job.StatusColumn),
		nullString(job.StatusValue), nullString(job.DeletedColumn), nullString(job.DimColumn),
		nullString(job.MetricColumn), nullString(job.MetricCode), job.Domain, job.BatchSize, job.Enabled)
	if err != nil {
		return fmt.Errorf("repo: 写入抽取任务失败: %w", err)
	}
	return nil
}

// UpdateJob 更新任务定义（不允许改 job_code，避免水位与运行记录脱节）。 | UpdateJob updates the task definition (job_code cannot be changed to avoid desynchronization of watermark and run logs).
func (r *MySQL) UpdateJob(ctx context.Context, job *model.Job) error {
	const query = `UPDATE biz_bi.etl_job
SET name = ?, source_table = ?, id_column = ?, value_column = ?, date_column = ?, org_column = ?,
    status_column = ?, status_value = ?, deleted_column = ?, dim_column = ?, metric_column = ?,
    metric_code = ?, domain = ?, batch_size = ?, enabled = ?
WHERE id = ? AND tenant_id = ?`
	res, err := r.db.ExecContext(ctx, query, job.Name, job.SourceTable, job.IDColumn, job.ValueColumn,
		job.DateColumn, job.OrgColumn, nullString(job.StatusColumn), nullString(job.StatusValue),
		nullString(job.DeletedColumn), nullString(job.DimColumn), nullString(job.MetricColumn),
		nullString(job.MetricCode), job.Domain, job.BatchSize, job.Enabled, job.ID, job.TenantID)
	if err != nil {
		return fmt.Errorf("repo: 更新抽取任务失败: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("repo: 更新抽取任务失败: %w", err)
	}
	if affected == 0 {
		// 内容未变化时 RowsAffected 也可能是 0，改用存在性判断。 | When content remains unchanged, RowsAffected may also be 0, so use an existence check instead.
		exists, err := r.ExistsJob(ctx, job.TenantID, job.ID)
		if err != nil {
			return err
		}
		if !exists {
			return ErrNotFound
		}
	}
	return nil
}

// ExistsJob 判断任务是否存在。 | ExistsJob checks whether the task exists.
func (r *MySQL) ExistsJob(ctx context.Context, tenantID, id int64) (bool, error) {
	var n int
	if err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM biz_bi.etl_job WHERE tenant_id = ? AND id = ?`, tenantID, id).Scan(&n); err != nil {
		return false, fmt.Errorf("repo: 查询抽取任务失败: %w", err)
	}
	return n > 0, nil
}

// CountByCode 判断同租户下 job_code 是否重复（excludeID>0 时排除自身）。 | CountByCode checks if job_code is duplicated under the same tenant (excludeID>0 excludes itself).
func (r *MySQL) CountByCode(ctx context.Context, tenantID int64, jobCode string, excludeID int64) (int, error) {
	var n int
	if err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM biz_bi.etl_job WHERE tenant_id = ? AND job_code = ? AND id <> ?`,
		tenantID, jobCode, excludeID).Scan(&n); err != nil {
		return 0, fmt.Errorf("repo: 校验任务编码失败: %w", err)
	}
	return n, nil
}

// GetJob 按主键读取任务。 | GetJob reads a task by primary key.
func (r *MySQL) GetJob(ctx context.Context, tenantID, id int64) (*model.Job, error) {
	query := `SELECT ` + jobColumns + ` FROM biz_bi.etl_job WHERE tenant_id = ? AND id = ?`
	job, err := scanJob(r.db.QueryRowContext(ctx, query, tenantID, id))
	if err != nil {
		return nil, err
	}
	return job, nil
}

// GetJobByCode 按任务编码读取任务（定时调度使用）。 | GetJobByCode reads tasks by task code (used for scheduled scheduling).
func (r *MySQL) GetJobByCode(ctx context.Context, tenantID int64, jobCode string) (*model.Job, error) {
	query := `SELECT ` + jobColumns + ` FROM biz_bi.etl_job WHERE tenant_id = ? AND job_code = ?`
	return scanJob(r.db.QueryRowContext(ctx, query, tenantID, jobCode))
}

// ListJobs 分页查询任务定义。 | ListJobs paginates the query of job definitions.
func (r *MySQL) ListJobs(ctx context.Context, tenantID int64, keyword string, enabled *bool, limit, offset int) ([]model.Job, int, error) {
	cond := "tenant_id = ?"
	args := []any{tenantID}
	if kw := strings.TrimSpace(keyword); kw != "" {
		cond += " AND (job_code LIKE ? OR name LIKE ?)"
		like := "%" + kw + "%"
		args = append(args, like, like)
	}
	if enabled != nil {
		cond += " AND enabled = ?"
		args = append(args, *enabled)
	}
	var total int
	if err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM biz_bi.etl_job WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("repo: 统计抽取任务失败: %w", err)
	}
	query := `SELECT ` + jobColumns + ` FROM biz_bi.etl_job WHERE ` + cond + ` ORDER BY id ASC LIMIT ? OFFSET ?`
	rows, err := r.db.QueryContext(ctx, query, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("repo: 查询抽取任务失败: %w", err)
	}
	defer rows.Close()
	list := make([]model.Job, 0, limit)
	for rows.Next() {
		job, err := scanJobRows(rows)
		if err != nil {
			return nil, 0, err
		}
		list = append(list, *job)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("repo: 遍历抽取任务失败: %w", err)
	}
	return list, total, nil
}

// ListRunnable 返回某个租户下所有启用任务（定时调度使用）。 | ListRunnable returns all enabled tasks under a tenant (used for scheduled tasks).
func (r *MySQL) ListRunnable(ctx context.Context, tenantID int64) ([]model.Job, error) {
	list, _, err := r.ListJobs(ctx, tenantID, "", boolPtr(true), 200, 0)
	return list, err
}

// ListTenants 返回任务定义中出现的租户列表，供定时调度跨租户执行。 | ListTenants returns the list of tenants appearing in task definitions for cross-tenant execution in scheduled tasks.
func (r *MySQL) ListTenants(ctx context.Context) ([]int64, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT DISTINCT tenant_id FROM biz_bi.etl_job ORDER BY tenant_id`)
	if err != nil {
		return nil, fmt.Errorf("repo: 查询任务租户失败: %w", err)
	}
	defer rows.Close()
	tenants := make([]int64, 0, 8)
	for rows.Next() {
		var tenantID int64
		if err := rows.Scan(&tenantID); err != nil {
			return nil, fmt.Errorf("repo: 解析任务租户失败: %w", err)
		}
		tenants = append(tenants, tenantID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("repo: 遍历任务租户失败: %w", err)
	}
	return tenants, nil
}

// EnsureBuiltinJobs 幂等写入内置任务定义：不存在则创建，存在则保持运营侧对启停的调整。 | EnsureBuiltinJobs exponents write built-in task definitions: if not present, create; if present, maintain operational adjustments to start-stop status.
func (r *MySQL) EnsureBuiltinJobs(ctx context.Context, tenantID int64, newID func() (int64, error)) error {
	for _, in := range model.BuiltinJobs() {
		input := in
		if err := input.Validate(); err != nil {
			return fmt.Errorf("repo: 内置任务定义非法（%s）: %w", input.JobCode, err)
		}
		exists, err := r.CountByCode(ctx, tenantID, input.JobCode, 0)
		if err != nil {
			return err
		}
		if exists > 0 {
			continue
		}
		id, err := newID()
		if err != nil {
			return fmt.Errorf("repo: 生成任务主键失败: %w", err)
		}
		enabled := true
		if input.Enabled != nil {
			enabled = *input.Enabled
		}
		job := &model.Job{
			ID: id, TenantID: tenantID, JobCode: input.JobCode, Name: input.Name,
			SourceTable: input.SourceTable, IDColumn: input.IDColumn, ValueColumn: input.ValueColumn,
			DateColumn: input.DateColumn, OrgColumn: input.OrgColumn, StatusColumn: input.StatusColumn,
			StatusValue: input.StatusValue, DeletedColumn: input.DeletedColumn, DimColumn: input.DimColumn,
			MetricColumn: input.MetricColumn, MetricCode: input.MetricCode, Domain: input.Domain,
			BatchSize: input.BatchSize, Enabled: enabled,
		}
		if err := r.CreateJob(ctx, job); err != nil {
			// 并发启动时可能撞唯一键，视为已存在。 | When starting concurrently, it may hit a unique key, which is considered as already existing.
			if strings.Contains(err.Error(), "Duplicate entry") {
				continue
			}
			return err
		}
	}
	return nil
}

// SourceRow 是从业务库读到的一行源数据。 | SourceRow is a row of source data read from the business database.
type SourceRow struct {
	ID       int64
	TenantID int64
	OrgID    int64
	Value    string
	DateRaw  string
	Metric   string
	DimJSON  string
}

// ReadSourceRows 按 id 增量读取源表数据。只使用 SELECT，绝不写业务库。 | ReadSourceRows incrementally reads source table data by id. Only uses SELECT, never writes to the business database.
func (r *MySQL) ReadSourceRows(ctx context.Context, job *model.Job, afterID int64, limit int) ([]SourceRow, error) {
	if !model.IsAllowedTable(job.SourceTable) {
		return nil, fmt.Errorf("repo: 源表不在白名单内：%s", job.SourceTable)
	}
	selects := []string{
		"`" + job.IDColumn + "`",
		"`tenant_id`",
		"`" + job.OrgColumn + "`",
		"CAST(`" + job.ValueColumn + "` AS CHAR)",
		"CAST(`" + job.DateColumn + "` AS CHAR)",
	}
	if job.MetricColumn != "" {
		selects = append(selects, "CAST(`"+job.MetricColumn+"` AS CHAR)")
	}
	if job.DimColumn != "" {
		selects = append(selects, "CAST(`"+job.DimColumn+"` AS CHAR)")
	}
	conds := []string{"`" + job.IDColumn + "` > ?"}
	args := []any{afterID}
	if job.StatusColumn != "" {
		conds = append(conds, "`"+job.StatusColumn+"` = ?")
		args = append(args, job.StatusValue)
	}
	if job.DeletedColumn != "" {
		conds = append(conds, "`"+job.DeletedColumn+"` = 0")
	}
	query := "SELECT " + strings.Join(selects, ", ") + " FROM " + job.SourceTable +
		" WHERE " + strings.Join(conds, " AND ") +
		" ORDER BY `" + job.IDColumn + "` ASC LIMIT ?"
	args = append(args, limit)

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("repo: 读取源表失败: %w", err)
	}
	defer rows.Close()
	list := make([]SourceRow, 0, limit)
	for rows.Next() {
		var (
			item      SourceRow
			valueRaw  sql.NullString
			dateRaw   sql.NullString
			metricRaw sql.NullString
			dimRaw    sql.NullString
		)
		dest := []any{&item.ID, &item.TenantID, &item.OrgID, &valueRaw, &dateRaw}
		if job.MetricColumn != "" {
			dest = append(dest, &metricRaw)
		}
		if job.DimColumn != "" {
			dest = append(dest, &dimRaw)
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, fmt.Errorf("repo: 解析源表数据失败: %w", err)
		}
		item.Value = valueRaw.String
		item.DateRaw = dateRaw.String
		item.Metric = metricRaw.String
		item.DimJSON = dimRaw.String
		list = append(list, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("repo: 遍历源表数据失败: %w", err)
	}
	return list, nil
}

// TimeoutContext 返回带超时的上下文，避免单次抽取无限阻塞。 | TimeoutContext returns a timeout context to avoid a single pull with infinite blocking.
func TimeoutContext(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if d <= 0 {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, d)
}

func scanJob(row *sql.Row) (*model.Job, error) {
	var (
		job                                      model.Job
		statusCol, statusVal, deletedCol, dimCol sql.NullString
		metricCol, metricCode                    sql.NullString
	)
	err := row.Scan(&job.ID, &job.TenantID, &job.JobCode, &job.Name, &job.SourceTable, &job.IDColumn,
		&job.ValueColumn, &job.DateColumn, &job.OrgColumn, &statusCol, &statusVal, &deletedCol, &dimCol,
		&metricCol, &metricCode, &job.Domain, &job.BatchSize, &job.Enabled, &job.CreateTime, &job.UpdateTime)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("repo: 解析抽取任务失败: %w", err)
	}
	job.StatusColumn = statusCol.String
	job.StatusValue = statusVal.String
	job.DeletedColumn = deletedCol.String
	job.DimColumn = dimCol.String
	job.MetricColumn = metricCol.String
	job.MetricCode = metricCode.String
	return &job, nil
}

func scanJobRows(rows *sql.Rows) (*model.Job, error) {
	var (
		job                                      model.Job
		statusCol, statusVal, deletedCol, dimCol sql.NullString
		metricCol, metricCode                    sql.NullString
	)
	err := rows.Scan(&job.ID, &job.TenantID, &job.JobCode, &job.Name, &job.SourceTable, &job.IDColumn,
		&job.ValueColumn, &job.DateColumn, &job.OrgColumn, &statusCol, &statusVal, &deletedCol, &dimCol,
		&metricCol, &metricCode, &job.Domain, &job.BatchSize, &job.Enabled, &job.CreateTime, &job.UpdateTime)
	if err != nil {
		return nil, fmt.Errorf("repo: 解析抽取任务失败: %w", err)
	}
	job.StatusColumn = statusCol.String
	job.StatusValue = statusVal.String
	job.DeletedColumn = deletedCol.String
	job.DimColumn = dimCol.String
	job.MetricColumn = metricCol.String
	job.MetricCode = metricCode.String
	return &job, nil
}

func nullString(v string) any {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	return v
}

func boolPtr(v bool) *bool { return &v }
