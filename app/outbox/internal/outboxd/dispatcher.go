// Package outboxd 实现 sys_outbox 的独立投递器：轮询待投递事件，按 topic 发往 Kafka 或 dry-run 打印， | Package outboxd implements an independent deliverer for sys_outbox: polling events to be delivered, sending them to Kafka by topic or printing them in dry-run mode,
// 投递成功置 SENT，失败累加 retry_count 并设置指数退避的 next_retry_time。 | Set status to SENT upon successful delivery, increment retry_count on failure, and set next_retry_time using exponential backoff.
package outboxd

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"
)

// 表状态取值，与 sys_outbox.status 保持一致。 | The table status value is taken to be consistent with sys_outbox.status.
const (
	StatusNew  = "NEW"
	StatusSent = "SENT"
	StatusFail = "FAILED"
)

// Record 对应 sys_outbox 一行。 | Record Corresponds to one row in sys_outbox.
type Record struct {
	ID            int64           `json:"id"`
	TenantID      int64           `json:"tenant_id"`
	EventID       string          `json:"event_id"`
	Topic         string          `json:"topic"`
	EventType     string          `json:"event_type"`
	Payload       json.RawMessage `json:"payload"`
	Status        string          `json:"status"`
	RetryCount    int             `json:"retry_count"`
	NextRetryTime *time.Time      `json:"next_retry_time,omitempty"`
	CreateTime    time.Time       `json:"create_time"`
}

// Publisher 把一条事件发往消息中间件。 | The publisher sends an event to the message middleware.
type Publisher interface {
	Publish(ctx context.Context, record *Record) error
	Close() error
	Name() string
}

// Store 提供 sys_outbox 的读取与状态回写。 | Store Provides reading and status write-back for sys_outbox.
type Store struct {
	db *sql.DB
}

// NewStore 创建仓储。 | NewStore creates a warehouse.
func NewStore(db *sql.DB) *Store { return &Store{db: db} }

// FetchPending 拉取一批待投递事件：NEW 或 FAILED 且到达重试时间。 | FetchPending Pull a batch of pending events: NEW or FAILED and reached retry time.
func (s *Store) FetchPending(ctx context.Context, limit int) ([]Record, error) {
	if limit <= 0 {
		limit = 100
	}
	const query = `SELECT id, tenant_id, event_id, topic, event_type, payload, status, retry_count,
       next_retry_time, create_time
  FROM sys_outbox
 WHERE status IN ('NEW','FAILED')
   AND (next_retry_time IS NULL OR next_retry_time <= NOW(3))
 ORDER BY id
 LIMIT ?`
	rows, err := s.db.QueryContext(ctx, query, limit)
	if err != nil {
		return nil, fmt.Errorf("outboxd: 查询待投递事件失败: %w", err)
	}
	defer func() { _ = rows.Close() }()

	records := make([]Record, 0, limit)
	for rows.Next() {
		var (
			record  Record
			payload []byte
			next    sql.NullTime
		)
		if err := rows.Scan(&record.ID, &record.TenantID, &record.EventID, &record.Topic, &record.EventType,
			&payload, &record.Status, &record.RetryCount, &next, &record.CreateTime); err != nil {
			return nil, fmt.Errorf("outboxd: 扫描事件失败: %w", err)
		}
		record.Payload = payload
		if next.Valid {
			value := next.Time
			record.NextRetryTime = &value
		}
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("outboxd: 遍历事件失败: %w", err)
	}
	return records, nil
}

// MarkSent 把事件置为已发送。 | MarkSent marks the event as sent.
func (s *Store) MarkSent(ctx context.Context, id int64) error {
	const query = `UPDATE sys_outbox SET status = 'SENT', update_time = NOW(3) WHERE id = ? AND status <> 'SENT'`
	if _, err := s.db.ExecContext(ctx, query, id); err != nil {
		return fmt.Errorf("outboxd: 标记 SENT 失败: %w", err)
	}
	return nil
}

// MarkFailed 累加重试次数并设置下次重试时间。 | MarkFailed Increment retry count and set next retry time.
func (s *Store) MarkFailed(ctx context.Context, id int64, next time.Time) error {
	const query = `UPDATE sys_outbox
   SET status = 'FAILED', retry_count = retry_count + 1, next_retry_time = ?, update_time = NOW(3)
 WHERE id = ? AND status <> 'SENT'`
	if _, err := s.db.ExecContext(ctx, query, next, id); err != nil {
		return fmt.Errorf("outboxd: 标记 FAILED 失败: %w", err)
	}
	return nil
}

// 投递器默认参数。 | Default parameters of the delivery device.
const (
	DefaultBatchSize  = 100
	DefaultInterval   = 2 * time.Second
	DefaultMaxBackoff = 5 * time.Minute
)

// Dispatcher 周期投递 sys_outbox。 | Dispatcher Periodically dispatch sys_outbox.
type Dispatcher struct {
	store     *Store
	publisher Publisher
	batchSize int
	interval  time.Duration
	logger    *slog.Logger
}

// WithLogger 注入日志器。 | WithLogger injects a logger.
func (d *Dispatcher) WithLogger(logger *slog.Logger) *Dispatcher {
	d.logger = logger
	return d
}

// NewDispatcher 创建投递器。 | NewDispatcher Create a dispatcher.
func NewDispatcher(store *Store, publisher Publisher, batchSize int, interval time.Duration) *Dispatcher {
	if batchSize <= 0 {
		batchSize = DefaultBatchSize
	}
	if interval <= 0 {
		interval = DefaultInterval
	}
	return &Dispatcher{store: store, publisher: publisher, batchSize: batchSize, interval: interval}
}

// Run 持续投递直到 ctx 取消。 | Run continues delivering until ctx is canceled.
func (d *Dispatcher) Run(ctx context.Context) error {
	if d.store == nil || d.publisher == nil {
		return errors.New("outboxd: store 与 publisher 均不能为空")
	}
	ticker := time.NewTicker(d.interval)
	defer ticker.Stop()
	for {
		if _, err := d.DispatchOnce(ctx); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

// DispatchOnce 执行一批投递，返回成功条数。 | DispatchOnce Execute a batch of dispatches, return the number of successes.
func (d *Dispatcher) DispatchOnce(ctx context.Context) (int, error) {
	records, err := d.store.FetchPending(ctx, d.batchSize)
	if err != nil {
		return 0, err
	}
	sent := 0
	for i := range records {
		record := &records[i]
		if err := d.publisher.Publish(ctx, record); err != nil {
			d.logFailure(record, err)
			if markErr := d.store.MarkFailed(ctx, record.ID, time.Now().Add(Backoff(record.RetryCount))); markErr != nil {
				return sent, markErr
			}
			continue
		}
		if err := d.store.MarkSent(ctx, record.ID); err != nil {
			return sent, err
		}
		sent++
	}
	return sent, nil
}

// logFailure 记录一次投递失败，便于排查 Kafka 等下游问题。 | logFailure records a delivery failure, which helps troubleshoot downstream issues such as Kafka.
func (d *Dispatcher) logFailure(record *Record, err error) {
	logger := d.logger
	if logger == nil {
		logger = slog.Default()
	}
	logger.Warn("outbox 投递失败",
		"id", record.ID, "event_id", record.EventID, "topic", record.Topic,
		"retry_count", record.RetryCount, "error", err.Error())
}

// Backoff 按重试次数计算指数退避，上限 DefaultMaxBackoff。 | Backoff Calculate exponential backoff based on retry count, with a maximum of DefaultMaxBackoff.
func Backoff(retryCount int) time.Duration {
	const base = time.Second
	if retryCount <= 0 {
		return base
	}
	shift := retryCount
	if shift > 16 {
		shift = 16
	}
	delay := base << uint(shift)
	if delay <= 0 || delay > DefaultMaxBackoff {
		return DefaultMaxBackoff
	}
	return delay
}
