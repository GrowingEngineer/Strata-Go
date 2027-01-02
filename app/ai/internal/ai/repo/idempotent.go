package repo

import (
	"context"
	"time"

	"strata/pkg/dbx"
	"strata/pkg/idgen"
	"strata/pkg/mqx"
)

// consumeBizType 是 ai 事件消费写入 sys_idempotent 的 biz_type。 | consumeBizType is the biz_type written to sys_idempotent by ai event consumption.
const consumeBizType = "ai_consume"

// Idempotent 基于 sys_idempotent 表实现事件消费幂等。 | Idempotent implements event consumption idempotency based on the sys_idempotent table.
type Idempotent struct {
	db dbx.DB
}

// NewIdempotent 创建幂等仓储。 | NewIdempotent creates the idempotent repository.
func NewIdempotent(db dbx.DB) *Idempotent { return &Idempotent{db: db} }

// 编译期断言：满足 mqx.IdempotentStore。 | Compile-time assertion: satisfies mqx.IdempotentStore.
var _ mqx.IdempotentStore = (*Idempotent)(nil)

// Exist 判断幂等键是否已处理。 | Exist checks whether the idempotent key has been processed.
func (i *Idempotent) Exist(ctx context.Context, key string) (bool, error) {
	var count int64
	if err := i.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sys_idempotent WHERE idem_key = ?", key).Scan(&count); err != nil {
		return false, err
	}
	return count > 0, nil
}

// Mark 标记幂等键已处理（INSERT IGNORE 保证并发安全）。 | Mark marks the idempotent key as processed (INSERT IGNORE ensures concurrency safety).
func (i *Idempotent) Mark(ctx context.Context, key string, _ time.Duration) error {
	id, err := idgen.NextID()
	if err != nil {
		return err
	}
	_, err = i.db.ExecContext(ctx,
		"INSERT IGNORE INTO sys_idempotent (id, idem_key, biz_type, create_time) VALUES (?,?,?,NOW(3))",
		id, key, consumeBizType)
	return err
}
