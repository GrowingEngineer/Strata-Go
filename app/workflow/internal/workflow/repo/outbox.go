package repo

import (
	"context"
	"encoding/json"

	"platform/pkg/dbx"
)

// OutboxRecord 是待写入 sys_outbox 的终态事件。 | OutboxRecord is the end-state event for the sys_outbox to be written.
type OutboxRecord struct {
	EventID   string
	Topic     string
	EventType string
	Payload   json.RawMessage
}

// InsertOutbox 写入终态事件，event_id 唯一约束保证幂等（重复写入直接忽略）。 | InsertOutbox writes a terminal event; the unique constraint on event_id ensures idempotency (duplicate writes are directly ignored).
func (r *Repo) InsertOutbox(ctx context.Context, q dbx.Querier, tenantID int64, rec OutboxRecord) error {
	if _, err := r.pick(q).ExecContext(ctx,
		`INSERT IGNORE INTO sys_outbox (id, tenant_id, event_id, topic, event_type, payload, status, retry_count)
		 VALUES (?,?,?,?,?,?,?,0)`,
		mustNextID(), tenantID, rec.EventID, rec.Topic, rec.EventType, rawArg(rec.Payload),
		"NEW"); err != nil {
		return wrapErr(err)
	}
	return nil
}
