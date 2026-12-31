package repo

import (
	"context"
	"time"

	"platform/pkg/dbx"
	"platform/pkg/idgen"
	"platform/pkg/mqx"
)

// consumeBizType 是 OA 事件消费写入 sys_idempotent 的 biz_type，与 notify 区分。 | consumeBizType is the biz_type used for writing OA event consumption into sys_idempotent, distinguished from notify.
const consumeBizType = "oa_consume"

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
// ttl 参数仅为满足 mqx.IdempotentStore 接口，sys_idempotent 表不做过期清理。 | The ttl parameter is only to satisfy the mqx.IdempotentStore interface; the sys_idempotent table does not perform expiration cleanup.
func (i *Idempotent) Mark(ctx context.Context, key string, _ time.Duration) error {
	id, err := idgen.NextID()
	if err != nil {
		return err
	}
	const query = "INSERT IGNORE INTO sys_idempotent (id, idem_key, biz_type, create_time) VALUES (?,?,?,NOW(3))"
	_, err = i.db.ExecContext(ctx, query, id, key, consumeBizType)
	return err
}
