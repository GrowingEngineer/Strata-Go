package repo

import (
	"context"
	"time"

	"platform/pkg/dbx"
	"platform/pkg/idgen"
	"platform/pkg/mqx"
)

// consumeBizType 是 finance 事件消费写入 sys_idempotent 的 biz_type，与 oa/notify 区分。 | consumeBizType is the finance event consumption written to sys_idempotent as biz_type, distinguished from oa/notify.
const consumeBizType = "fin_consume"

// Idempotent 基于 sys_idempotent 表实现事件消费幂等。 | Idempotent Event consumption idempotency implemented based on sys_idempotent table.
type Idempotent struct {
	db dbx.DB
}

// NewIdempotent 创建幂等仓储。 | NewIdempotent Create idempotent repository.
func NewIdempotent(db dbx.DB) *Idempotent { return &Idempotent{db: db} }

// 编译期断言：满足 mqx.IdempotentStore。 | Compile-time assertion: satisfies mqx.IdempotentStore.
var _ mqx.IdempotentStore = (*Idempotent)(nil)

// Exist 判断幂等键是否已处理。 | Exist checks whether the idempotent key has been processed.
func (i *Idempotent) Exist(ctx context.Context, key string) (bool, error) {
	var count int64
	const query = "SELECT COUNT(*) FROM sys_idempotent WHERE idem_key = ?"
	if err := i.db.QueryRowContext(ctx, query, key).Scan(&count); err != nil {
		return false, err
	}
	return count > 0, nil
}

// Mark 标记幂等键已处理（INSERT IGNORE 保证并发安全）。 | Mark Mark idempotent key as processed (INSERT IGNORE ensures concurrency safety).
func (i *Idempotent) Mark(ctx context.Context, key string, _ time.Duration) error {
	id, err := idgen.NextID()
	if err != nil {
		return err
	}
	const query = "INSERT IGNORE INTO sys_idempotent (id, idem_key, biz_type, create_time) VALUES (?,?,?,NOW(3))"
	_, err = i.db.ExecContext(ctx, query, id, key, consumeBizType)
	return err
}
