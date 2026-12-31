package repo

import (
	"context"
	"errors"
	"time"

	"github.com/go-sql-driver/mysql"

	"platform/app/basedata/internal/basedata/model"
	"platform/pkg/dbx"
)

// serialRetryAttempts 是并发瞬时错误的最大重试次数。 | serialRetryAttempts is the maximum number of retry attempts for transient concurrent errors.
const serialRetryAttempts = 3

// isTransientSerialErr 识别 MySQL 并发冲突类错误：死锁(1213)、锁等待超时(1205)、 | isTransientSerialErr identifies MySQL concurrency conflict errors: deadlock (1213), lock wait timeout (1205),
// 并发插入同一唯一键的记录锁冲突(1020)，这类错误重试即可成功。 | Concurrent insertion of records with the same unique key causes lock conflicts (1020); this type of error can be resolved by retrying.
func isTransientSerialErr(err error) bool {
	var me *mysql.MySQLError
	if errors.As(err, &me) {
		switch me.Number {
		case 1020, 1205, 1213:
			return true
		}
	}
	return false
}

// retryTransientSerial 对并发瞬时错误做有限重试（20ms/40ms/60ms 退避）。 | retryTransientSerial performs limited retries for concurrent transient errors (20ms/40ms/60ms backoff).
func retryTransientSerial(fn func() error) error {
	var err error
	for attempt := 0; attempt < serialRetryAttempts; attempt++ {
		if err = fn(); err == nil {
			return nil
		}
		if !isTransientSerialErr(err) {
			return err
		}
		time.Sleep(time.Duration(attempt+1) * 20 * time.Millisecond)
	}
	return err
}

// serialColumns 是 sys_serial 的查询列。 | serialColumns is the query column of sys_serial.
const serialColumns = "id, tenant_id, biz_type, prefix, date_part, current_val, step, update_time"

// EnsureSerial 保证 (tenant_id, biz_type, date_part) 序列行存在。 | EnsureSerial ensures that the sequence row (tenant_id, biz_type, date_part) exists.
// 使用 INSERT ... ON DUPLICATE KEY UPDATE 让并发首取时只有一个事务真正建行， | Use INSERT ... ON DUPLICATE KEY UPDATE so that when concurrent requests occur, only one transaction actually creates the record.
// 其余请求退化为一次空更新，不会因唯一键冲突报错。 | The remaining requests degrade to a no-op update and will not report an error due to a unique key conflict.
func (r *Repo) EnsureSerial(ctx context.Context, q dbx.Querier, tenantID int64, bizType, prefix, datePart string, step int) error {
	id, err := nextID()
	if err != nil {
		return err
	}
	if step <= 0 {
		step = 1
	}
	// 并发首次取号时多个进程会同时插入同一唯一键，可能触发死锁/锁冲突， | When multiple processes obtain a number for the first time concurrently, they may insert the same unique key at the same time, which could trigger deadlocks/lock conflicts.
	// ON DUPLICATE KEY UPDATE 保证最终只有一行，配合重试即可稳定成功。 | ON DUPLICATE KEY UPDATE guarantees that there will ultimately be only one row, and with retries it can succeed reliably.
	return retryTransientSerial(func() error {
		_, err := r.pick(q).ExecContext(ctx,
			`INSERT INTO sys_serial (id, tenant_id, biz_type, prefix, date_part, current_val, step, update_time)
			 VALUES (?, ?, ?, ?, ?, 0, ?, NOW(3))
			 ON DUPLICATE KEY UPDATE update_time = update_time`,
			id, tenantID, bizType, prefix, datePart, step)
		return wrapErr(err)
	})
}

// GetSerial 查询指定日期的序列行。 | GetSerial queries the sequence rows for a specified date.
func (r *Repo) GetSerial(ctx context.Context, q dbx.Querier, tenantID int64, bizType, datePart string) (*model.Serial, error) {
	row := r.pick(q).QueryRowContext(ctx,
		"SELECT "+serialColumns+" FROM sys_serial WHERE tenant_id = ? AND biz_type = ? AND date_part = ?",
		tenantID, bizType, datePart)
	var s model.Serial
	if err := row.Scan(&s.ID, &s.TenantID, &s.BizType, &s.Prefix, &s.DatePart,
		&s.CurrentVal, &s.Step, &s.UpdateTime); err != nil {
		return nil, wrapErr(err)
	}
	return &s, nil
}

// UpdateSerialPrefix 覆盖序列前缀（仅影响后续生成的单号）。 | UpdateSerialPrefix Override serial prefix (only affects subsequently generated order numbers).
func (r *Repo) UpdateSerialPrefix(ctx context.Context, q dbx.Querier, tenantID int64, bizType, datePart, prefix string) error {
	res, err := r.pick(q).ExecContext(ctx,
		"UPDATE sys_serial SET prefix = ? WHERE tenant_id = ? AND biz_type = ? AND date_part = ?",
		prefix, tenantID, bizType, datePart)
	if err != nil {
		return wrapErr(err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return wrapErr(err)
	}
	if affected == 0 {
		// 前缀未变化时 RowsAffected 可能为 0，再确认一次行是否存在。 | When the prefix has not changed, RowsAffected may be 0. Confirm once again whether the row exists.
		if _, err := r.GetSerial(ctx, q, tenantID, bizType, datePart); err != nil {
			return err
		}
	}
	return nil
}

// AllocateSerial 在单个事务内原子占用 n 个连续序号，返回占用后的当前值。 | AllocateSerial atomically occupies n consecutive sequence numbers within a single transaction and returns the current value after occupation.
//
// 并发安全依赖 InnoDB 行锁： | Concurrency safety relies on InnoDB row locks:
//  1. UPDATE sys_serial SET current_val = current_val + n 对唯一键命中的行加排他锁， | 1. UPDATE sys_serial SET current_val = current_val   n Add an exclusive lock to the row hit by the unique key,
//     并发的其他事务（含其他进程）在同一行上串行排队，不会读到相同的旧值； | Other concurrent transactions (including other processes) queue serially on the same row and will not read the same old value.
//  2. 同一事务内紧接着 SELECT current_val，读到的必然是本次 UPDATE 之后的值 | 2. Immediately following SELECT current_val within the same transaction will inevitably read the value after this UPDATE
//     （Read Committed / Repeatable Read 下都能读到自己的修改）； | (Under Read Committed / Repeatable Read, you can read your own modifications);
//  3. 事务提交后锁释放，下一个请求才可能拿到行锁，因此既不会重号也不会断号 | 3. The lock is released after the transaction is committed, so the next request can only acquire the row lock afterwards; therefore, there will be neither duplicate numbers nor gaps.
//     （仅事务回滚时该号段被丢弃，属于可接受的空洞）。 | (This number range is discarded only when the transaction is rolled back, which is an acceptable gap).
func (r *Repo) AllocateSerial(ctx context.Context, tenantID int64, bizType, datePart string, n int64) (int64, error) {
	if n <= 0 {
		return 0, ErrNotFound
	}
	var endVal int64
	err := retryTransientSerial(func() error {
		return r.WithTx(ctx, func(ctx context.Context, q dbx.Querier) error {
			res, err := q.ExecContext(ctx,
				"UPDATE sys_serial SET current_val = current_val + ?, update_time = NOW(3) WHERE tenant_id = ? AND biz_type = ? AND date_part = ?",
				n, tenantID, bizType, datePart)
			if err != nil {
				return wrapErr(err)
			}
			affected, err := res.RowsAffected()
			if err != nil {
				return wrapErr(err)
			}
			if affected == 0 {
				return ErrNotFound
			}
			// 行锁未释放，本事务内读回的就是本次分配后的值。 | The row lock has not been released, so the value read back in this transaction is the value allocated this time.
			if err := q.QueryRowContext(ctx,
				"SELECT current_val FROM sys_serial WHERE tenant_id = ? AND biz_type = ? AND date_part = ?",
				tenantID, bizType, datePart).Scan(&endVal); err != nil {
				return wrapErr(err)
			}
			return nil
		})
	})
	if err != nil {
		return 0, err
	}
	return endVal, nil
}

// SerialStat 是序列探测结果，供自测与运维排查使用。 | SerialStat is the result of sequence detection, used for self-testing and operations troubleshooting.
type SerialStat struct {
	BizType    string    `json:"biz_type"`
	Prefix     string    `json:"prefix"`
	DatePart   string    `json:"date_part"`
	CurrentVal int64     `json:"current_val"`
	UpdateTime time.Time `json:"update_time"`
}
