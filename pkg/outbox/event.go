// Package outbox 实现 transactional outbox 模式：业务事务内先写 sys_outbox， | Package outbox implements the transactional outbox pattern: within the business transaction, first write to sys_outbox,
// 再由投递器异步发往 Kafka，保证「业务落库」与「消息投递」最终一致。 | Messages are then asynchronously sent to Kafka by the dispatcher, ensuring final consistency between "business data persistence" and "message delivery".
package outbox

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// TableName 是事务消息表名，与 schema/mysql_schema.sql 保持一致。 | TableName is the transaction message table name, consistent with schema/mysql_schema.sql.
const TableName = "sys_outbox"

// Status 是消息投递状态。 | Status is the message delivery status.
type Status string

// 状态取值。 | State values.
const (
	StatusPending Status = "PENDING"
	StatusSent    Status = "SENT"
	StatusFailed  Status = "FAILED"
)

// Execer 抽象事务内的写入能力，*sql.Tx 与 *sql.DB 均满足。 | Execer abstracts write capability within transactions; both *sql.Tx and *sql.DB satisfy it.
type Execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

var _ Execer = (*sql.Tx)(nil)

// Event 对应 sys_outbox 一行记录。 | Event corresponds to one record in sys_outbox.
type Event struct {
	ID            int64             `json:"id"`
	Topic         string            `json:"topic"`
	EventType     string            `json:"event_type"`
	AggregateType string            `json:"aggregate_type"`
	AggregateID   string            `json:"aggregate_id"`
	Payload       json.RawMessage   `json:"payload"`
	Headers       map[string]string `json:"headers,omitempty"`
	Status        Status            `json:"status"`
	RetryCount    int32             `json:"retry_count"`
	MaxRetry      int32             `json:"max_retry"`
	TraceID       string            `json:"trace_id,omitempty"`
	LastError     string            `json:"last_error,omitempty"`
	AvailableAt   time.Time         `json:"available_at"`
	CreatedAt     time.Time         `json:"created_at"`
	SentAt        *time.Time        `json:"sent_at,omitempty"`
}

// NewEvent 组装待投递事件，payload 会被序列化为 JSON。 | NewEvent assembles an event to be delivered; payload will be serialized as JSON.
func NewEvent(topic, eventType, aggregateType, aggregateID string, payload any) (*Event, error) {
	if topic == "" {
		return nil, errors.New("outbox: topic 不能为空")
	}
	if eventType == "" {
		return nil, errors.New("outbox: eventType 不能为空")
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("outbox: 序列化 payload 失败: %w", err)
	}
	now := time.Now()
	return &Event{
		Topic:         topic,
		EventType:     eventType,
		AggregateType: aggregateType,
		AggregateID:   aggregateID,
		Payload:       raw,
		Status:        StatusPending,
		MaxRetry:      16,
		AvailableAt:   now,
		CreatedAt:     now,
	}, nil
}

// Publisher 把事件发往消息中间件。 | The publisher sends the event to the message middleware.
type Publisher interface {
	Publish(ctx context.Context, event *Event) error
}

// Store 是 outbox 持久化接口，P1 提供 MySQL 实现。 | Store is the outbox persistence interface, with MySQL implementation provided in P1.
type Store interface {
	Save(ctx context.Context, exec Execer, event *Event) error
	FetchPending(ctx context.Context, limit int) ([]*Event, error)
	MarkSent(ctx context.Context, id int64, sentAt time.Time) error
	MarkFailed(ctx context.Context, id int64, reason string, retryAt time.Time) error
}
