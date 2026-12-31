// Package repo 是文件服务的仓储层，只负责 sys_file 的 SQL 读写。 | Package repo is the repository layer of the file service, responsible only for SQL read and write of sys_file.
package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"platform/app/file/internal/file/model"
	"platform/pkg/dbx"
)

// ErrNotFound 表示记录不存在或已被逻辑删除。 | ErrNotFound indicates the record does not exist or has been logically deleted.
var ErrNotFound = errors.New("file: 记录不存在")

// baseColumns 是统一的查询列，避免扫描顺序散落各处。 | baseColumns is a unified query column that prevents scan order from scattering everywhere.
const baseColumns = "id, tenant_id, file_name, object_key, file_size, " +
	"COALESCE(content_type,''), COALESCE(md5,''), COALESCE(sha256,''), " +
	"COALESCE(biz_type,''), COALESCE(biz_id,''), COALESCE(created_by,0), " +
	"upload_status, deleted, create_time, update_time"

// Filter 是文件分页查询条件。 | Filter is the condition for file pagination query.
type Filter struct {
	BizType  string
	BizID    string
	FileName string
}

// Repo 是 sys_file 的仓储实现。 | Repo is the implementation of the sys_file repository.
type Repo struct {
	db dbx.Querier
}

// New 创建仓储。 | New create warehouse.
func New(db dbx.Querier) *Repo { return &Repo{db: db} }

// Create 写入一条文件记录。 | Create writes a file record.
func (r *Repo) Create(ctx context.Context, f *model.File) error {
	const q = `INSERT INTO sys_file
		(id, tenant_id, file_name, object_key, file_size, content_type, md5, sha256,
		 biz_type, biz_id, created_by, upload_status, deleted, create_time, update_time)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?)`
	now := time.Now()
	if f.CreateTime.IsZero() {
		f.CreateTime = now
	}
	f.UpdateTime = f.CreateTime
	_, err := r.db.ExecContext(ctx, q,
		f.ID, f.TenantID, f.FileName, f.ObjectKey, f.FileSize, f.ContentType,
		nullString(f.MD5), nullString(f.SHA256), nullString(f.BizType), nullString(f.BizID),
		nullInt64(f.CreatedBy), f.UploadStatus, f.CreateTime, f.UpdateTime)
	if err != nil {
		return fmt.Errorf("file: 写入 sys_file 失败: %w", err)
	}
	return nil
}

// GetByID 按租户与主键读取未删除记录。 | GetByID reads undeleted records by tenant and primary key.
func (r *Repo) GetByID(ctx context.Context, tenantID, id int64) (*model.File, error) {
	q := "SELECT " + baseColumns + " FROM sys_file WHERE tenant_id = ? AND id = ? AND deleted = 0"
	f, err := scanOne(r.db.QueryRowContext(ctx, q, tenantID, id))
	if err != nil {
		return nil, err
	}
	return f, nil
}

// FindBySHA256 按租户与内容摘要查询可复用的记录，命中即代表内容去重。 | FindBySHA256 queries reusable records by tenant and content hash; a hit indicates content deduplication.
func (r *Repo) FindBySHA256(ctx context.Context, tenantID int64, sha string) (*model.File, error) {
	if strings.TrimSpace(sha) == "" {
		return nil, ErrNotFound
	}
	q := "SELECT " + baseColumns + ` FROM sys_file
		WHERE tenant_id = ? AND sha256 = ? AND deleted = 0 AND upload_status = 1
		ORDER BY id DESC LIMIT 1`
	f, err := scanOne(r.db.QueryRowContext(ctx, q, tenantID, sha))
	if err != nil {
		return nil, err
	}
	return f, nil
}

// SoftDelete 逻辑删除记录，不动 MinIO 对象。 | SoftDelete logically deletes a record without affecting the MinIO object.
func (r *Repo) SoftDelete(ctx context.Context, tenantID, id int64) error {
	const q = `UPDATE sys_file SET deleted = 1, update_time = ? WHERE tenant_id = ? AND id = ? AND deleted = 0`
	res, err := r.db.ExecContext(ctx, q, time.Now(), tenantID, id)
	if err != nil {
		return fmt.Errorf("file: 逻辑删除失败: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("file: 逻辑删除结果读取失败: %w", err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// ConfirmUpload 确认直传完成：回填大小/类型并将 upload_status 置 1。 | ConfirmUpload confirms direct upload completion: fills in size/type and sets upload_status to 1.
func (r *Repo) ConfirmUpload(ctx context.Context, tenantID, id, size int64, contentType string) error {
	const q = `UPDATE sys_file SET file_size = ?, content_type = ?, upload_status = 1, update_time = ?
WHERE tenant_id = ? AND id = ? AND deleted = 0`
	if _, err := r.db.ExecContext(ctx, q, size, contentType, time.Now(), tenantID, id); err != nil {
		return fmt.Errorf("file: 确认直传失败: %w", err)
	}
	return nil
}

// List 分页查询文件，支持业务类型/业务主键/文件名模糊过滤。 | List Paginated File Query, supports fuzzy filtering by business type/business primary key/filename.
func (r *Repo) List(ctx context.Context, tenantID int64, filter Filter, page dbx.PageReq) ([]*model.File, int64, error) {
	where := []string{"tenant_id = ?", "deleted = 0"}
	args := []any{tenantID}
	if v := strings.TrimSpace(filter.BizType); v != "" {
		where = append(where, "biz_type = ?")
		args = append(args, v)
	}
	if v := strings.TrimSpace(filter.BizID); v != "" {
		where = append(where, "biz_id = ?")
		args = append(args, v)
	}
	if v := strings.TrimSpace(filter.FileName); v != "" {
		where = append(where, "file_name LIKE ?")
		args = append(args, "%"+v+"%")
	}
	cond := strings.Join(where, " AND ")

	var total int64
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sys_file WHERE "+cond, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("file: 统计文件数失败: %w", err)
	}

	q := "SELECT " + baseColumns + " FROM sys_file WHERE " + cond + " ORDER BY id DESC LIMIT ? OFFSET ?"
	rows, err := r.db.QueryContext(ctx, q, append(args, page.Limit(), page.Offset())...)
	if err != nil {
		return nil, 0, fmt.Errorf("file: 查询文件列表失败: %w", err)
	}
	defer func() { _ = rows.Close() }()

	list := make([]*model.File, 0, page.Limit())
	for rows.Next() {
		f, err := scanRows(rows)
		if err != nil {
			return nil, 0, err
		}
		list = append(list, f)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("file: 遍历文件列表失败: %w", err)
	}
	return list, total, nil
}

// ListStalePending 查询超过 before 仍未完成的直传记录，供清理任务回收。 | ListStalePending queries direct upload records that are still not completed after 'before', for cleanup tasks to reclaim.
func (r *Repo) ListStalePending(ctx context.Context, tenantID int64, before time.Time, limit int) ([]*model.File, error) {
	q := "SELECT " + baseColumns + ` FROM sys_file
		WHERE tenant_id = ? AND deleted = 0 AND upload_status = 0 AND create_time < ?
		ORDER BY id ASC LIMIT ?`
	return r.listStalePending(ctx, limit, q, tenantID, before)
}

// ListStalePendingAllTenants 跨租户查询超过 before 仍未完成的直传记录。 | ListStalePendingAllTenants queries across tenants for direct upload records that are still incomplete after before.
// 供后台回收任务使用：租户未知时按创建时间全库扫描。 | Used for backend cleanup tasks: if tenant is unknown, scans the whole database by creation time.
func (r *Repo) ListStalePendingAllTenants(ctx context.Context, before time.Time, limit int) ([]*model.File, error) {
	q := "SELECT " + baseColumns + ` FROM sys_file
		WHERE deleted = 0 AND upload_status = 0 AND create_time < ?
		ORDER BY create_time ASC, id ASC LIMIT ?`
	return r.listStalePending(ctx, limit, q, before)
}

// listStalePending 执行超期直传记录的查询与扫描。 | listStalePending performs queries and scans of overdue passthrough records.
func (r *Repo) listStalePending(ctx context.Context, limit int, q string, args ...any) ([]*model.File, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := r.db.QueryContext(ctx, q, append(args, limit)...)
	if err != nil {
		return nil, fmt.Errorf("file: 查询未完成直传记录失败: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]*model.File, 0, limit)
	for rows.Next() {
		f, err := scanRows(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("file: 遍历未完成直传记录失败: %w", err)
	}
	return out, nil
}

// MarkUploadExpired 把超期未完成的直传记录标记为已回收： | MarkUploadExpired marks direct upload records that are overdue and unfinished as recycled:
// upload_status 置 2、deleted 置 1，使其不再出现在业务列表与后续扫描中。 | upload_status is set to 2 and deleted to 1, so it no longer appears in business lists or subsequent scanning.
// 返回受影响行数；重复执行时返回 0，保证回收任务幂等。 | Returns the number of affected rows; returns 0 if executed repeatedly to guarantee idempotency of cleanup tasks.
func (r *Repo) MarkUploadExpired(ctx context.Context, tenantID, id int64, now time.Time) (int64, error) {
	const q = `UPDATE sys_file SET upload_status = 2, deleted = 1, update_time = ?
		WHERE tenant_id = ? AND id = ? AND deleted = 0 AND upload_status = 0`
	res, err := r.db.ExecContext(ctx, q, now, tenantID, id)
	if err != nil {
		return 0, fmt.Errorf("file: 标记直传记录已回收失败: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("file: 读取回收标记行数失败: %w", err)
	}
	return affected, nil
}

// rowScanner 抽象 QueryRow 与 Rows 的公共扫描能力。 | rowScanner abstracts the common scanning capabilities of QueryRow and Rows.
type rowScanner interface {
	Scan(dest ...any) error
}

// scanOne 扫描单行，无记录时映射为 ErrNotFound。 | scanOne scans a single line; when there are no records, it maps to ErrNotFound.
func scanOne(row rowScanner) (*model.File, error) {
	f, err := scanInto(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return f, err
}

// scanRows 扫描多行中的一行。 | scanRows scans a row among multiple rows.
func scanRows(rows *sql.Rows) (*model.File, error) { return scanInto(rows) }

// scanInto 按 baseColumns 顺序扫描为 model.File。 | scanInto scans into model.File in the order of baseColumns.
func scanInto(row rowScanner) (*model.File, error) {
	f := &model.File{}
	var deleted int8
	err := row.Scan(&f.ID, &f.TenantID, &f.FileName, &f.ObjectKey, &f.FileSize,
		&f.ContentType, &f.MD5, &f.SHA256, &f.BizType, &f.BizID, &f.CreatedBy,
		&f.UploadStatus, &deleted, &f.CreateTime, &f.UpdateTime)
	if err != nil {
		return nil, err
	}
	f.Deleted = deleted == 1
	return f, nil
}

// nullString 把空串写成 NULL，保持索引与「未填写」语义清晰。 | nullString writes empty strings as NULL, keeping the index and the "not filled" semantic clear.
func nullString(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}

// nullInt64 把 0 写成 NULL。 | nullInt64 writes 0 as NULL.
func nullInt64(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}
