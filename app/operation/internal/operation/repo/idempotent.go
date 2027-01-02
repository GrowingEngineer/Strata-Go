package repo

import (
	"context"
	"database/sql"
	"errors"

	"strata/pkg/errcode"
)

// consumeBizType 是 operation 服务消费事件时写入幂等表的业务类型标识。 | consumeBizType Business type identifier written into the idempotent table when the operation service consumes events.
const consumeBizType = "op_consume"

// Idempotent 是 sys_idempotent 表的幂等仓储。 | Idempotent Is the idempotent repository from sys_idempotent table.
type Idempotent struct {
	db interface {
		ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
		QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	}
}

// NewIdempotent 创建幂等仓储。 | NewIdempotent Create idempotent repository.
func NewIdempotent(handle interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}) *Idempotent {
	return &Idempotent{db: handle}
}

// Exist 判断幂等键是否已处理过。 | Exist Determine whether the idempotent key has been processed.
func (i *Idempotent) Exist(ctx context.Context, key string) (bool, error) {
	if key == "" {
		return false, nil
	}
	var id int64
	const query = "SELECT id FROM sys_idempotent WHERE idem_key = ? LIMIT 1"
	err := i.db.QueryRowContext(ctx, query, key).Scan(&id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, errcode.New(errcode.CodeInternal, "failed to query idempotency records").WithCause(err)
	}
	return true, nil
}

// Mark 标记幂等键已处理（INSERT IGNORE 保证并发下只成功一次）。 | Mark the idempotent key as processed (INSERT IGNORE ensures it succeeds only once under concurrency).
func (i *Idempotent) Mark(ctx context.Context, key string) error {
	if key == "" {
		return nil
	}
	const query = "INSERT IGNORE INTO sys_idempotent (id, idem_key, biz_type, create_time) VALUES (?,?,?,NOW(3))"
	if _, err := i.db.ExecContext(ctx, query, mustID(), key, consumeBizType); err != nil {
		return errcode.New(errcode.CodeInternal, "failed to write idempotency record").WithCause(err)
	}
	return nil
}
