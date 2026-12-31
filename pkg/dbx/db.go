// Package dbx 封装 database/sql：连接初始化、事务助手与分页结构。 | Package dbx encapsulates database/sql: connection initialization, transaction helpers, and pagination structures.
// P0 不引入重型 ORM，仓储层直接使用 database/sql 接口。 | P0 does not introduce heavy ORM; the repository layer uses the database/sql interface directly.
package dbx

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Querier 抽取 *sql.DB 与 *sql.Tx 的公共方法，仓储层依赖它可以同时接受连接与事务。 | Querier extracts the common methods of *sql.DB and *sql.Tx, allowing the repository layer to depend on it and accept both connections and transactions.
type Querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Beginner 抽象事务开启能力。 | Beginner abstract task activation ability.
type Beginner interface {
	BeginTx(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error)
}

// DB 是平台对数据库句柄的最小抽象，便于替换与单测。 | DB is the platform's minimal abstraction of a database handle, making it convenient for replacement and unit testing.
type DB interface {
	Querier
	Beginner
	PingContext(ctx context.Context) error
	Close() error
	Stats() sql.DBStats
}

var _ DB = (*sql.DB)(nil)

// Options 是连接池参数。 | Options are connection pool parameters.
type Options struct {
	Driver          string
	DSN             string
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
	ConnMaxIdleTime time.Duration
}

// Open 初始化连接池。驱动需由调用方按需空导入，例如： | Open and initialize the connection pool. The driver needs to be imported by the caller as needed, for example:
//
//	import _ "github.com/go-sql-driver/mysql"
func Open(opts Options) (DB, error) {
	if opts.Driver == "" {
		return nil, errors.New("dbx: 驱动名不能为空")
	}
	if opts.DSN == "" {
		return nil, errors.New("dbx: DSN 不能为空")
	}
	handle, err := sql.Open(opts.Driver, opts.DSN)
	if err != nil {
		return nil, fmt.Errorf("dbx: 打开数据库失败: %w", err)
	}
	if opts.MaxOpenConns > 0 {
		handle.SetMaxOpenConns(opts.MaxOpenConns)
	}
	if opts.MaxIdleConns > 0 {
		handle.SetMaxIdleConns(opts.MaxIdleConns)
	}
	if opts.ConnMaxLifetime > 0 {
		handle.SetConnMaxLifetime(opts.ConnMaxLifetime)
	}
	if opts.ConnMaxIdleTime > 0 {
		handle.SetConnMaxIdleTime(opts.ConnMaxIdleTime)
	}
	return handle, nil
}

// TxFunc 是事务体，返回 nil 提交，返回错误回滚。 | TxFunc is the transaction body; returning nil commits, returning an error rolls back.
type TxFunc func(ctx context.Context, tx *sql.Tx) error

// WithTx 执行带自动提交/回滚的事务；panic 时同样回滚后再抛出。 | WithTx executes a transaction with automatic commit/rollback; in the event of a panic, it also rolls back before throwing.
func WithTx(ctx context.Context, db Beginner, opts *sql.TxOptions, fn TxFunc) (err error) {
	tx, err := db.BeginTx(ctx, opts)
	if err != nil {
		return fmt.Errorf("dbx: 开启事务失败: %w", err)
	}

	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback()
			panic(p)
		}
		if err != nil {
			_ = tx.Rollback()
		}
	}()

	if err = fn(ctx, tx); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("dbx: 提交事务失败: %w", err)
	}
	return nil
}

// Ping 探测数据库连通性，用于健康检查。 | Ping checks database connectivity, used for health checks.
func Ping(ctx context.Context, db DB) error {
	if db == nil {
		return errors.New("dbx: 数据库未初始化")
	}
	return db.PingContext(ctx)
}
