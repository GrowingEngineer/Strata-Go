// Package repo 是 IAM 的仓储层，直接基于 database/sql 访问 platform_iam 库的 11 张业务表。 | The Package repo is the storage layer of IAM, directly accessing the 11 business tables of the platform_iam database based on database/sql.
// 所有 SQL 均为参数化查询；需要参与事务的方法接受 dbx.Querier，便于与 *sql.Tx 组合。 | All SQL queries are parameterized; methods that need to participate in transactions accept dbx.Querier, making it convenient to work with *sql.Tx.
package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/go-sql-driver/mysql"

	"platform/pkg/dbx"
	"platform/pkg/idgen"
)

// 仓储层统一错误。 | Unified error at the storage level.
var (
	ErrNotFound  = errors.New("iam: 记录不存在")
	ErrDuplicate = errors.New("iam: 记录已存在")
)

// Repo 是 IAM 仓储入口。 | Repo is the entry point for IAM repository.
type Repo struct {
	db dbx.DB
}

// New 创建仓储。 | New create warehouse.
func New(db dbx.DB) *Repo { return &Repo{db: db} }

// DB 返回底层连接，供健康检查与事务使用。 | DB returns the underlying connection for health checks and transactions.
func (r *Repo) DB() dbx.DB { return r.db }

// WithTx 在一个事务内执行 fn。 | WithTx executes fn within a transaction.
func (r *Repo) WithTx(ctx context.Context, fn dbx.TxFunc) error {
	return dbx.WithTx(ctx, r.db, nil, fn)
}

// pick 为 nil 时回落到主连接，便于方法与事务复用。 | When pick is nil, it falls back to the main connection, facilitating method and transaction reuse.
func (r *Repo) pick(q dbx.Querier) dbx.Querier {
	if q == nil {
		return r.db
	}
	return q
}

// nextID 生成雪花主键。 | nextID generates a Snowflake primary key.
func nextID() (int64, error) {
	id, err := idgen.NextID()
	if err != nil {
		return 0, fmt.Errorf("iam: 生成主键失败: %w", err)
	}
	return id, nil
}

// wrapErr 把驱动错误转换为领域错误。 | wrapErr converts driver errors into domain errors.
func wrapErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	var mysqlErr *mysql.MySQLError
	if errors.As(err, &mysqlErr) && (mysqlErr.Number == 1062 || mysqlErr.Number == 1586) {
		return fmt.Errorf("%w: %s", ErrDuplicate, mysqlErr.Message)
	}
	return err
}

// nullStr 把可空字符串转为指针。 | nullStr converts a nullable string to a pointer.
func nullStr(v sql.NullString) *string {
	if !v.Valid {
		return nil
	}
	s := v.String
	return &s
}

// nullInt 把可空整数转为指针。 | nullInt converts a nullable integer to a pointer.
func nullInt(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	i := v.Int64
	return &i
}

// nullTime 把可空时间转为指针。 | nullTime converts a nullable time to a pointer.
func nullTime(v sql.NullTime) *time.Time {
	if !v.Valid {
		return nil
	}
	t := v.Time
	return &t
}

// strVal 取可空字符串的值。 | strVal gets the value of a nullable string.
func strVal(v sql.NullString) string {
	if !v.Valid {
		return ""
	}
	return v.String
}

// intVal 取可空整数的值。 | intVal retrieves the value of a nullable integer.
func intVal(v sql.NullInt64) int64 {
	if !v.Valid {
		return 0
	}
	return v.Int64
}

// argOrZero 把指针整数转为 SQL 参数。 | argOrZero converts a pointer integer into a SQL parameter.
func argOrZero(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}

// argOrNilStr 把指针字符串转为 SQL 参数。 | argOrNilStr converts a pointer string to an SQL parameter.
func argOrNilStr(v *string) any {
	if v == nil {
		return nil
	}
	return *v
}
