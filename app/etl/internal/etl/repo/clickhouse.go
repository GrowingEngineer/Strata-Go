package repo

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"

	"platform/app/etl/internal/etl/model"
)

// DefaultClickHouseDSN 是本地开发默认的 ClickHouse 连接串（库 bi，用户 default 无密码）。 | DefaultClickHouseDSN is the default ClickHouse connection string for local development (database bi, user default with no password).
const DefaultClickHouseDSN = "clickhouse://default:@127.0.0.1:9000/bi"

// ClickHouse 是水位、事实明细、聚合与运行日志的存储访问层。 | ClickHouse is a storage access layer for water levels, facts, aggregation, and run logs.
type ClickHouse struct {
	db *sql.DB
}

// OpenClickHouse 建立 ClickHouse 连接。 | OpenClickHouse establishes a ClickHouse connection.
func OpenClickHouse(dsn string) (*ClickHouse, error) {
	opts, err := clickhouse.ParseDSN(dsn)
	if err != nil {
		return nil, fmt.Errorf("repo: 解析 CLICKHOUSE_DSN 失败: %w", err)
	}
	opts.MaxOpenConns = 8
	opts.MaxIdleConns = 4
	opts.ConnMaxLifetime = time.Hour
	opts.DialTimeout = 5 * time.Second
	opts.ReadTimeout = 60 * time.Second
	return &ClickHouse{db: clickhouse.OpenDB(opts)}, nil
}

// DB 返回底层连接。 | DB returns the underlying connection.
func (c *ClickHouse) DB() *sql.DB { return c.db }

// Ping 探测 ClickHouse 可用性。 | Ping to check ClickHouse availability.
func (c *ClickHouse) Ping(ctx context.Context) error {
	if c == nil || c.db == nil {
		return fmt.Errorf("repo: ClickHouse 未初始化")
	}
	return c.db.PingContext(ctx)
}

// Close 关闭连接。 | Close the connection.
func (c *ClickHouse) Close() error {
	if c == nil || c.db == nil {
		return nil
	}
	return c.db.Close()
}

// LoadWatermark 读取任务当前水位，返回空字符串表示尚未跑过。 | LoadWatermark reads the current watermark of a task; returning an empty string indicates it hasn't run before.
func (c *ClickHouse) LoadWatermark(ctx context.Context, jobCode string) (string, error) {
	const query = `SELECT last_value FROM bi.etl_watermark FINAL WHERE job_code = ? LIMIT 1`
	var lastValue string
	if err := c.db.QueryRowContext(ctx, query, jobCode).Scan(&lastValue); err != nil {
		if err == sql.ErrNoRows || strings.Contains(strings.ToLower(err.Error()), "no rows") {
			return "", nil
		}
		return "", fmt.Errorf("repo: 读取水位失败: %w", err)
	}
	return lastValue, nil
}

// SaveWatermark 写入水位（ReplacingMergeTree 按 update_time 保留最新）。 | SaveWatermark writes the watermark (ReplacingMergeTree keeps the latest according to update_time).
func (c *ClickHouse) SaveWatermark(ctx context.Context, jobCode, lastValue string) error {
	const query = `INSERT INTO bi.etl_watermark (job_code, last_value, update_time) VALUES (?, ?, ?)`
	if _, err := c.db.ExecContext(ctx, query, jobCode, lastValue, time.Now().Truncate(time.Second)); err != nil {
		return fmt.Errorf("repo: 保存水位失败: %w", err)
	}
	return nil
}

// ExistingSrcIDs 返回给定 src_id 中已落库的部分，用于 src_table+src_id 幂等去重。 | ExistingSrcIDs returns the portion of a given src_id that has been deposited for src_table+src_id deduplication.
func (c *ClickHouse) ExistingSrcIDs(ctx context.Context, srcTable string, srcIDs []string) (map[string]bool, error) {
	existing := make(map[string]bool, len(srcIDs))
	if len(srcIDs) == 0 {
		return existing, nil
	}
	placeholders := make([]string, 0, len(srcIDs))
	args := make([]any, 0, len(srcIDs)+1)
	args = append(args, srcTable)
	for _, id := range srcIDs {
		placeholders = append(placeholders, "?")
		args = append(args, id)
	}
	query := `SELECT DISTINCT src_id FROM bi.bi_detail WHERE src_table = ? AND src_id IN (` +
		strings.Join(placeholders, ", ") + `)`
	rows, err := c.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("repo: 查询已入库明细失败: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("repo: 解析已入库明细失败: %w", err)
		}
		existing[id] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("repo: 遍历已入库明细失败: %w", err)
	}
	return existing, nil
}

// InsertDetails 批量写入事实明细。金额与日期以字符串传入后由 ClickHouse 精确转换， | InsertDetails batch writes fact details. Amounts and dates are passed as strings and then precisely converted by ClickHouse.
// 全程不经过 float64，避免精度丢失。 | It does not go through float64 at any stage to avoid precision loss.
func (c *ClickHouse) InsertDetails(ctx context.Context, rows []model.Detail) (int64, error) {
	if len(rows) == 0 {
		return 0, nil
	}
	const query = `INSERT INTO bi.bi_detail
(tenant_id, org_id, domain, metric_code, biz_date, value, dim_json, src_table, src_id, etl_time)
VALUES (?, ?, ?, ?, CAST(? AS Date), CAST(? AS Decimal(18,4)), ?, ?, ?, ?)`
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("repo: 开启明细写入事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	stmt, err := tx.PrepareContext(ctx, query)
	if err != nil {
		return 0, fmt.Errorf("repo: 准备明细写入语句失败: %w", err)
	}
	defer func() { _ = stmt.Close() }()
	var written int64
	for _, row := range rows {
		dim := row.DimJSON
		if strings.TrimSpace(dim) == "" {
			dim = "{}"
		}
		if _, err := stmt.ExecContext(ctx,
			uint64(row.TenantID), uint64(row.OrgID), row.Domain, row.Metric,
			row.BizDate.Format(model.DateLayout), row.Value, dim, row.SrcTable, row.SrcID,
			row.ETLTime.Truncate(time.Second)); err != nil {
			return written, fmt.Errorf("repo: 写入明细失败(src_id=%s): %w", row.SrcID, err)
		}
		written++
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("repo: 提交明细写入失败: %w", err)
	}
	return written, nil
}

// RebuildAgg 重算指定租户 + 指标 + 日期区间的 DAY / MONTH 聚合（SUM）。 | RebuildAgg recalculates DAY/MONTH aggregation (SUM) for the specified tenant + metric + date range.
// bi_agg 为 ReplacingMergeTree(update_time)，重复重算不会产生重复读数。 | bi_agg is ReplacingMergeTree(update_time), repeated recalculation does not produce duplicate readings.
func (c *ClickHouse) RebuildAgg(ctx context.Context, tenantID int64, metricCode string, start, end time.Time) error {
	dayQuery := `INSERT INTO bi.bi_agg
(tenant_id, org_id, domain, metric_code, granularity, stat_date, agg_type, value, update_time)
SELECT tenant_id, org_id, domain, metric_code, 'DAY', biz_date, 'SUM', sum(value), now()
FROM bi.bi_detail
WHERE tenant_id = ? AND metric_code = ? AND biz_date >= CAST(? AS Date) AND biz_date <= CAST(? AS Date)
GROUP BY tenant_id, org_id, domain, metric_code, biz_date`
	if _, err := c.db.ExecContext(ctx, dayQuery, uint64(tenantID), metricCode,
		start.Format(model.DateLayout), end.Format(model.DateLayout)); err != nil {
		return fmt.Errorf("repo: 重算 DAY 聚合失败: %w", err)
	}
	monthQuery := `INSERT INTO bi.bi_agg
(tenant_id, org_id, domain, metric_code, granularity, stat_date, agg_type, value, update_time)
SELECT tenant_id, org_id, domain, metric_code, 'MONTH', toStartOfMonth(biz_date), 'SUM', sum(value), now()
FROM bi.bi_detail
WHERE tenant_id = ? AND metric_code = ? AND biz_date >= CAST(? AS Date) AND biz_date <= CAST(? AS Date)
GROUP BY tenant_id, org_id, domain, metric_code, toStartOfMonth(biz_date)`
	if _, err := c.db.ExecContext(ctx, monthQuery, uint64(tenantID), metricCode,
		start.Format(model.DateLayout), end.Format(model.DateLayout)); err != nil {
		return fmt.Errorf("repo: 重算 MONTH 聚合失败: %w", err)
	}
	return nil
}

// InsertRunLog 写入一次运行记录。 | InsertRunLog writes a run record once.
func (c *ClickHouse) InsertRunLog(ctx context.Context, log model.RunLog) error {
	const query = `INSERT INTO bi.etl_run_log
(job_code, run_id, start_time, end_time, status, rows_read, rows_written, err_msg)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)`
	if _, err := c.db.ExecContext(ctx, query, log.JobCode, log.RunID,
		log.StartTime.Truncate(time.Second), log.EndTime.Truncate(time.Second), log.Status,
		uint64(log.RowsRead), uint64(log.RowsWritten), log.ErrMsg); err != nil {
		return fmt.Errorf("repo: 写入运行记录失败: %w", err)
	}
	return nil
}

// ListRunLogs 分页查询运行记录，可按 job_code 过滤。 | ListRunLogs paginates query run records and can filter by job_code.
func (c *ClickHouse) ListRunLogs(ctx context.Context, jobCode string, limit, offset int) ([]model.RunLog, int64, error) {
	cond := "1 = 1"
	args := make([]any, 0, 2)
	if code := strings.TrimSpace(jobCode); code != "" {
		cond = "job_code = ?"
		args = append(args, code)
	}
	var total uint64
	if err := c.db.QueryRowContext(ctx,
		`SELECT count() FROM bi.etl_run_log WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("repo: 统计运行记录失败: %w", err)
	}
	query := `SELECT job_code, run_id, start_time, end_time, status, rows_read, rows_written, err_msg
FROM bi.etl_run_log WHERE ` + cond + ` ORDER BY start_time DESC LIMIT ? OFFSET ?`
	rows, err := c.db.QueryContext(ctx, query, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("repo: 查询运行记录失败: %w", err)
	}
	defer rows.Close()
	list := make([]model.RunLog, 0, limit)
	for rows.Next() {
		var (
			item                model.RunLog
			rowsRead, rowsWrite uint64
		)
		if err := rows.Scan(&item.JobCode, &item.RunID, &item.StartTime, &item.EndTime,
			&item.Status, &rowsRead, &rowsWrite, &item.ErrMsg); err != nil {
			return nil, 0, fmt.Errorf("repo: 解析运行记录失败: %w", err)
		}
		item.RowsRead = int64(rowsRead)
		item.RowsWritten = int64(rowsWrite)
		list = append(list, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("repo: 遍历运行记录失败: %w", err)
	}
	return list, int64(total), nil
}

// CountDetails 统计明细行数，用于幂等验证。 | CountDetails counts the number of detail rows for idempotency verification.
func (c *ClickHouse) CountDetails(ctx context.Context, srcTable string) (int64, error) {
	query := `SELECT count() FROM bi.bi_detail`
	args := make([]any, 0, 1)
	if table := strings.TrimSpace(srcTable); table != "" {
		query += ` WHERE src_table = ?`
		args = append(args, table)
	}
	var total uint64
	if err := c.db.QueryRowContext(ctx, query, args...).Scan(&total); err != nil {
		return 0, fmt.Errorf("repo: 统计明细失败: %w", err)
	}
	return int64(total), nil
}

// FormatID 把源表主键转成 ClickHouse 中的字符串形式。 | FormatID converts the primary key of the source table into a string in ClickHouse.
func FormatID(id int64) string { return strconv.FormatInt(id, 10) }

// MaskClickHouseDSN 隐藏 DSN 中的密码，供日志输出使用。 | MaskClickHouseDSN hides the password in the DSN for use in log output.
func MaskClickHouseDSN(dsn string) string {
	opts, err := clickhouse.ParseDSN(dsn)
	if err != nil {
		return "invalid-dsn"
	}
	addr := "127.0.0.1:9000"
	if len(opts.Addr) > 0 {
		addr = opts.Addr[0]
	}
	password := ""
	if opts.Auth.Password != "" {
		password = "***"
	}
	return fmt.Sprintf("clickhouse://%s:%s@%s/%s", opts.Auth.Username, password, addr, opts.Auth.Database)
}
