// Package repo 是通知中心的持久层，读写 platform_notify 库的 notify_* 与 sys_idempotent 表。 | Package repo is the persistence layer of the notification center, read/write the notify_* and sys_idempotent tables in the platform_notify library.
package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"platform/app/notify/internal/notify/model"
	"platform/pkg/dbx"
	"platform/pkg/idgen"
)

// ErrNotFound 表示目标记录不存在或不属于当前租户。 | ErrNotFound indicates that the target record does not exist or does not belong to the current tenant.
var ErrNotFound = errors.New("notify: 记录不存在")

// ErrDuplicate 表示违反唯一约束（模板 code + channel 重复）。 | ErrDuplicate indicates a violation of the unique constraint (template code and channel are duplicated).
var ErrDuplicate = errors.New("notify: 唯一约束冲突")

const templateColumns = `id, tenant_id, template_code, template_name, channel,
	title_tpl, content_tpl, enabled, create_time, update_time`

const messageColumns = `id, tenant_id, template_code, channel, receiver_id, title, content,
	biz_type, biz_id, status, send_status, retry_count, create_time, read_time, send_time`

// Repo 聚合通知中心的全部持久化操作。 | Repo aggregates all persistent operations of the notification center.
type Repo struct {
	db dbx.Querier
}

// New 创建仓储。 | New create warehouse.
func New(db dbx.Querier) *Repo { return &Repo{db: db} }

// ---------------- 模板 | Templates ----------------

// Filter 是模板列表过滤条件。 | Filter is the filter condition for the template list.
type Filter struct {
	Channel string
	Keyword string
}

// CreateTemplate 写入通知模板。 | CreateTemplate Write notification template.
func (r *Repo) CreateTemplate(ctx context.Context, t *model.Template) error {
	const q = `INSERT INTO notify_template
		(id, tenant_id, template_code, template_name, channel, title_tpl, content_tpl, enabled, create_time, update_time)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	_, err := r.db.ExecContext(ctx, q, t.ID, t.TenantID, t.TemplateCode, t.TemplateName, t.Channel,
		t.TitleTpl, t.ContentTpl, boolToInt(t.Enabled), t.CreateTime, t.UpdateTime)
	if err != nil {
		if isDuplicate(err) {
			return ErrDuplicate
		}
		return fmt.Errorf("notify: 写入模板失败: %w", err)
	}
	return nil
}

// UpdateTemplate 按主键更新模板的可变字段。 | UpdateTemplate updates the variable fields of the template by primary key.
func (r *Repo) UpdateTemplate(ctx context.Context, t *model.Template) error {
	const q = `UPDATE notify_template SET template_name = ?, title_tpl = ?, content_tpl = ?,
		enabled = ?, update_time = ? WHERE tenant_id = ? AND id = ?`
	res, err := r.db.ExecContext(ctx, q, t.TemplateName, t.TitleTpl, t.ContentTpl, boolToInt(t.Enabled),
		t.UpdateTime, t.TenantID, t.ID)
	if err != nil {
		return fmt.Errorf("notify: 更新模板失败: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("notify: 读取模板更新行数失败: %w", err)
	}
	if affected == 0 {
		// 值未变化时 MySQL 也返回 0，需再确认记录是否存在。 | When the value has not changed, MySQL also returns 0, need to check whether the record exists.
		if _, err := r.GetTemplate(ctx, t.TenantID, t.ID); err != nil {
			return err
		}
	}
	return nil
}

// DeleteTemplate 物理删除模板（模板为配置数据，不参与审计追溯）。 | DeleteTemplate Physically delete the template (the template is configuration data and does not participate in audit tracing).
func (r *Repo) DeleteTemplate(ctx context.Context, tenantID, id int64) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM notify_template WHERE tenant_id = ? AND id = ?`, tenantID, id)
	if err != nil {
		return fmt.Errorf("notify: 删除模板失败: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("notify: 读取模板删除行数失败: %w", err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// GetTemplate 按主键读取模板。 | GetTemplate reads the template by primary key.
func (r *Repo) GetTemplate(ctx context.Context, tenantID, id int64) (*model.Template, error) {
	q := `SELECT ` + templateColumns + ` FROM notify_template WHERE tenant_id = ? AND id = ?`
	row := r.db.QueryRowContext(ctx, q, tenantID, id)
	t, err := scanTemplate(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("notify: 查询模板失败: %w", err)
	}
	return t, nil
}

// FindTemplate 按 code + channel 读取启用中的模板，供发送时渲染使用。 | FindTemplate reads the enabled template based on code and channel, for rendering during sending.
func (r *Repo) FindTemplate(ctx context.Context, tenantID int64, code, channel string) (*model.Template, error) {
	q := `SELECT ` + templateColumns + ` FROM notify_template
		WHERE tenant_id = ? AND template_code = ? AND channel = ? AND enabled = 1`
	row := r.db.QueryRowContext(ctx, q, tenantID, code, channel)
	t, err := scanTemplate(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("notify: 查询模板失败: %w", err)
	}
	return t, nil
}

// ListTemplates 分页查询模板。 | ListTemplates queries templates with pagination.
func (r *Repo) ListTemplates(ctx context.Context, tenantID int64, f Filter, page dbx.PageReq) ([]*model.Template, int64, error) {
	conds := []string{"tenant_id = ?"}
	args := []any{tenantID}
	if ch := strings.TrimSpace(f.Channel); ch != "" {
		conds = append(conds, "channel = ?")
		args = append(args, ch)
	}
	if kw := strings.TrimSpace(f.Keyword); kw != "" {
		conds = append(conds, "(template_code LIKE ? OR template_name LIKE ?)")
		like := "%" + kw + "%"
		args = append(args, like, like)
	}
	cond := strings.Join(conds, " AND ")

	var total int64
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM notify_template WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("notify: 统计模板数失败: %w", err)
	}
	q := `SELECT ` + templateColumns + ` FROM notify_template WHERE ` + cond + ` ORDER BY id DESC LIMIT ? OFFSET ?`
	rows, err := r.db.QueryContext(ctx, q, append(args, page.Limit(), page.Offset())...)
	if err != nil {
		return nil, 0, fmt.Errorf("notify: 查询模板列表失败: %w", err)
	}
	defer func() { _ = rows.Close() }()

	list := make([]*model.Template, 0, page.Limit())
	for rows.Next() {
		t, err := scanTemplate(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("notify: 解析模板失败: %w", err)
		}
		list = append(list, t)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("notify: 遍历模板失败: %w", err)
	}
	return list, total, nil
}

func scanTemplate(row rowScanner) (*model.Template, error) {
	t := &model.Template{}
	var enabled int8
	if err := row.Scan(&t.ID, &t.TenantID, &t.TemplateCode, &t.TemplateName, &t.Channel,
		&t.TitleTpl, &t.ContentTpl, &enabled, &t.CreateTime, &t.UpdateTime); err != nil {
		return nil, err
	}
	t.Enabled = enabled == 1
	return t, nil
}

// ---------------- 消息 | Message ----------------

// CreateMessage 写入一条通知消息。 | CreateMessage writes a notification message.
func (r *Repo) CreateMessage(ctx context.Context, m *model.Message) error {
	const q = `INSERT INTO notify_message
		(id, tenant_id, template_code, channel, receiver_id, title, content, biz_type, biz_id,
		 status, send_status, retry_count, create_time, read_time, send_time)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	_, err := r.db.ExecContext(ctx, q, m.ID, m.TenantID, m.TemplateCode, m.Channel, m.ReceiverID,
		m.Title, m.Content, strings.TrimSpace(m.BizType), strings.TrimSpace(m.BizID), m.Status, m.SendStatus,
		m.RetryCount, m.CreateTime, m.ReadTime, m.SendTime)
	if err != nil {
		return fmt.Errorf("notify: 写入消息失败: %w", err)
	}
	return nil
}

// GetMessage 按主键读取当前租户的消息。 | GetMessage reads the current tenant's message by primary key.
func (r *Repo) GetMessage(ctx context.Context, tenantID, id int64) (*model.Message, error) {
	q := `SELECT ` + messageColumns + ` FROM notify_message WHERE tenant_id = ? AND id = ?`
	row := r.db.QueryRowContext(ctx, q, tenantID, id)
	m, err := scanMessage(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("notify: 查询消息失败: %w", err)
	}
	return m, nil
}

// ListMessages 分页查询「我的消息」，receiver 必填，status 为 nil 表示不过滤。 | ListMessages queries "my messages" with pagination, receiver is required, status nil means no filter.
func (r *Repo) ListMessages(ctx context.Context, tenantID, receiver int64, status *int8, page dbx.PageReq) ([]*model.Message, int64, error) {
	conds := []string{"tenant_id = ?", "receiver_id = ?"}
	args := []any{tenantID, receiver}
	if status != nil {
		conds = append(conds, "status = ?")
		args = append(args, *status)
	}
	cond := strings.Join(conds, " AND ")

	var total int64
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM notify_message WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("notify: 统计消息数失败: %w", err)
	}
	q := `SELECT ` + messageColumns + ` FROM notify_message WHERE ` + cond + ` ORDER BY id DESC LIMIT ? OFFSET ?`
	rows, err := r.db.QueryContext(ctx, q, append(args, page.Limit(), page.Offset())...)
	if err != nil {
		return nil, 0, fmt.Errorf("notify: 查询消息列表失败: %w", err)
	}
	defer func() { _ = rows.Close() }()

	list := make([]*model.Message, 0, page.Limit())
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("notify: 解析消息失败: %w", err)
		}
		list = append(list, m)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("notify: 遍历消息失败: %w", err)
	}
	return list, total, nil
}

// CountUnread 统计指定接收人的未读消息数。 | CountUnread counts the number of unread messages for the specified recipient.
func (r *Repo) CountUnread(ctx context.Context, tenantID, receiver int64) (int64, error) {
	var total int64
	err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM notify_message WHERE tenant_id = ? AND receiver_id = ? AND status = 0`,
		tenantID, receiver).Scan(&total)
	if err != nil {
		return 0, fmt.Errorf("notify: 统计未读数失败: %w", err)
	}
	return total, nil
}

// MarkRead 把单条消息置为已读，已读不重复更新时间。 | MarkRead marks a single message as read, and reading it does not update the time repeatedly.
func (r *Repo) MarkRead(ctx context.Context, tenantID, receiver, id int64, now time.Time) (int64, error) {
	const q = `UPDATE notify_message SET status = 1, read_time = ?
		WHERE tenant_id = ? AND receiver_id = ? AND id = ? AND status = 0`
	res, err := r.db.ExecContext(ctx, q, now, tenantID, receiver, id)
	if err != nil {
		return 0, fmt.Errorf("notify: 标记消息已读失败: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("notify: 读取标记行数失败: %w", err)
	}
	return affected, nil
}

// MarkAllRead 把指定接收人的全部未读消息置为已读，返回受影响行数。 | MarkAllRead marks all unread messages of the specified recipient as read and returns the number of affected rows.
func (r *Repo) MarkAllRead(ctx context.Context, tenantID, receiver int64, now time.Time) (int64, error) {
	const q = `UPDATE notify_message SET status = 1, read_time = ?
		WHERE tenant_id = ? AND receiver_id = ? AND status = 0`
	res, err := r.db.ExecContext(ctx, q, now, tenantID, receiver)
	if err != nil {
		return 0, fmt.Errorf("notify: 全部标记已读失败: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("notify: 读取批量标记行数失败: %w", err)
	}
	return affected, nil
}

// ListPendingExternal 扫描待投递的外部渠道消息，供发送任务消费。 | ListPendingExternal scans pending external channel messages for consumption by sending tasks.
// 只返回 send_status = 0（待发）且渠道非 INBOX 的消息，按创建时间先后排序。 | Only return messages with send_status = 0 (pending) and channels other than INBOX, sorted by creation time in chronological order.
func (r *Repo) ListPendingExternal(ctx context.Context, limit int) ([]*model.Message, error) {
	if limit <= 0 {
		limit = 100
	}
	q := `SELECT ` + messageColumns + ` FROM notify_message
		WHERE send_status = ? AND channel IN (?, ?, ?)
		ORDER BY create_time ASC, id ASC LIMIT ?`
	rows, err := r.db.QueryContext(ctx, q, model.SendStatusPending,
		model.ChannelEmail, model.ChannelSMS, model.ChannelWebhook, limit)
	if err != nil {
		return nil, fmt.Errorf("notify: 查询待发消息失败: %w", err)
	}
	defer func() { _ = rows.Close() }()

	list := make([]*model.Message, 0, limit)
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, fmt.Errorf("notify: 解析待发消息失败: %w", err)
		}
		list = append(list, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("notify: 遍历待发消息失败: %w", err)
	}
	return list, nil
}

// UpdateSendStatus 回写消息发送状态，供后续接入真实通道时使用。 | UpdateSendStatus writes back the message sending status for use when connecting to the real channel later.
func (r *Repo) UpdateSendStatus(ctx context.Context, tenantID, id int64, sendStatus int8, sendTime *time.Time, incRetry bool) error {
	retry := 0
	if incRetry {
		retry = 1
	}
	const q = `UPDATE notify_message SET send_status = ?, send_time = ?, retry_count = retry_count + ?
		WHERE tenant_id = ? AND id = ?`
	if _, err := r.db.ExecContext(ctx, q, sendStatus, sendTime, retry, tenantID, id); err != nil {
		return fmt.Errorf("notify: 回写发送状态失败: %w", err)
	}
	return nil
}

func scanMessage(row rowScanner) (*model.Message, error) {
	m := &model.Message{}
	if err := row.Scan(&m.ID, &m.TenantID, &m.TemplateCode, &m.Channel, &m.ReceiverID,
		&m.Title, &m.Content, &m.BizType, &m.BizID, &m.Status, &m.SendStatus, &m.RetryCount,
		&m.CreateTime, &m.ReadTime, &m.SendTime); err != nil {
		return nil, err
	}
	return m, nil
}

// ---------------- 发送日志 | Send logs ----------------

// CreateSendLog 写入发送日志；外部通道未接入时作为待发占位记录。 | CreateSendLog writes sending logs; when external channels are not connected, it acts as a pending placeholder record.
func (r *Repo) CreateSendLog(ctx context.Context, l *model.SendLog) error {
	const q = `INSERT INTO notify_send_log (id, tenant_id, message_id, channel, target, result, error_msg, create_time)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`
	_, err := r.db.ExecContext(ctx, q, l.ID, l.TenantID, l.MessageID, l.Channel, l.Target,
		l.Result, strings.TrimSpace(l.ErrorMsg), l.CreateTime)
	if err != nil {
		return fmt.Errorf("notify: 写入发送日志失败: %w", err)
	}
	return nil
}

// ---------------- 幂等存储（sys_idempotent） | Idempotent Storage (sys_idempotent) ----------------

// Idempotent 实现 mqx.IdempotentStore，用 sys_idempotent 表去重消费。 | Idempotent implements mqx.IdempotentStore, using the sys_idempotent table for deduplicated consumption.
type Idempotent struct {
	db dbx.Querier
}

// NewIdempotent 创建幂等存储。 | NewIdempotent creates idempotent storage.
func NewIdempotent(db dbx.Querier) *Idempotent { return &Idempotent{db: db} }

// Exist 判断幂等键是否已处理。 | Exist checks whether the idempotent key has been processed.
func (s *Idempotent) Exist(ctx context.Context, key string) (bool, error) {
	var total int64
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sys_idempotent WHERE idem_key = ?`, key).Scan(&total); err != nil {
		return false, fmt.Errorf("notify: 查询幂等键失败: %w", err)
	}
	return total > 0, nil
}

// Mark 登记幂等键。ttl 参数仅为接口对齐，表结构不含过期时间。 | Mark registers idempotent keys. The ttl parameter is only for interface alignment, the table structure does not include expiration time.
func (s *Idempotent) Mark(ctx context.Context, key string, _ time.Duration) error {
	id, err := idgen.NextID()
	if err != nil {
		return fmt.Errorf("notify: 生成幂等记录主键失败: %w", err)
	}
	const q = `INSERT IGNORE INTO sys_idempotent (id, idem_key, biz_type, create_time) VALUES (?, ?, ?, ?)`
	if _, err := s.db.ExecContext(ctx, q, id, key, "notify_consume", time.Now()); err != nil {
		return fmt.Errorf("notify: 登记幂等键失败: %w", err)
	}
	return nil
}

// ---------------- 辅助 | Assist ----------------

// rowScanner 抽象 QueryRow 与 Rows 的公共扫描能力。 | rowScanner abstracts the common scanning capabilities of QueryRow and Rows.
type rowScanner interface {
	Scan(dest ...any) error
}

// boolToInt 把布尔转换为 tinyint(1) 存储值。 | boolToInt converts a boolean to a tinyint(1) storage value.
func boolToInt(b bool) int8 {
	if b {
		return 1
	}
	return 0
}

// nullString 把空串写成 NULL，保持「未填写」语义清晰。 | nullString writes empty strings as NULL to keep the "not filled" semantic clear.
func nullString(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}

// isDuplicate 识别 MySQL 唯一键冲突。 | isDuplicate identifies MySQL unique key conflicts.
func isDuplicate(err error) bool {
	return err != nil && strings.Contains(err.Error(), "Duplicate entry")
}
