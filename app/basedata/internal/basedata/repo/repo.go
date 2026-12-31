// Package repo 是基础数据服务的仓储层，基于 database/sql 访问 platform_base 库的 | Package repo is the repository layer of the basic data service, accessing the platform_base database via database/sql
// sys_dict / sys_dict_item / sys_serial / sys_audit_log 四张表。 | Four tables: sys_dict / sys_dict_item / sys_serial / sys_audit_log.
// 所有 SQL 均为参数化查询；需要参与事务的方法接受 dbx.Querier，便于与 *sql.Tx 组合。 | All SQL queries are parameterized; methods that need to participate in transactions accept dbx.Querier, making it convenient to work with *sql.Tx.
package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"

	"platform/pkg/dbx"
	"platform/pkg/idgen"
)

// 仓储层统一错误。 | Unified error at the storage level.
var (
	// ErrNotFound 表示记录不存在（含 UPDATE/DELETE 未命中行）。 | ErrNotFound indicates that the record does not exist (including UPDATE/DELETE not hitting any rows).
	ErrNotFound = errors.New("basedata: 记录不存在")
	// ErrDuplicate 表示唯一键冲突。 | ErrDuplicate indicates a unique key conflict.
	ErrDuplicate = errors.New("basedata: 记录已存在")
)

// Repo 是基础数据仓储入口。 | Repo is the entry point for the basic data warehouse.
type Repo struct {
	db dbx.DB
}

// New 创建仓储。 | New create warehouse.
func New(db dbx.DB) *Repo { return &Repo{db: db} }

// DB 返回底层连接，供健康检查与事务使用。 | DB returns the underlying connection for health checks and transactions.
func (r *Repo) DB() dbx.DB { return r.db }

// TxFunc 是事务体，参数为可复用的查询器（事务内即 *sql.Tx）。 | TxFunc is the transaction body, with the parameter being a reusable querier (which is *sql.Tx within the transaction).
type TxFunc func(ctx context.Context, q dbx.Querier) error

// WithTx 在一个事务内执行 fn，返回错误即回滚。 | WithTx executes fn within a transaction and rolls back if an error occurs.
func (r *Repo) WithTx(ctx context.Context, fn TxFunc) error {
	return dbx.WithTx(ctx, r.db, nil, func(ctx context.Context, tx *sql.Tx) error {
		return fn(ctx, tx)
	})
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
		return 0, fmt.Errorf("basedata: 生成主键失败: %w", err)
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

// like 把关键词转为 LIKE 模糊匹配参数，转义通配符避免用户输入被当作模式。 | like Convert keywords into LIKE fuzzy matching parameters, escaping wildcards to prevent user input from being treated as a pattern.
func like(keyword string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + replacer.Replace(keyword) + "%"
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

// argOrNilStr 把指针字符串转为 SQL 参数。 | argOrNilStr converts a pointer string to an SQL parameter.
func argOrNilStr(v *string) any {
	if v == nil {
		return nil
	}
	return *v
}

// argOrNilInt 把指针整数转为 SQL 参数。 | argOrNilInt converts a pointer integer into a SQL parameter.
func argOrNilInt(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}

// argOrNilTime 把指针时间转为 SQL 参数。 | argOrNilTime converts a pointer time to an SQL parameter.
func argOrNilTime(v *time.Time) any {
	if v == nil {
		return nil
	}
	return *v
}

// rawJSON 把 JSON 列值转为 RawMessage，NULL 时返回 nil。 | rawJSON converts a JSON column value to RawMessage, returning nil when it is NULL.
func rawJSON(raw []byte) []byte {
	if len(raw) == 0 {
		return nil
	}
	return raw
}

// placeholders 生成 n 个逗号分隔的占位符，用于 IN 查询。 | placeholders generate n comma-separated placeholders for IN queries.
func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	buf := make([]byte, 0, n*2)
	for i := 0; i < n; i++ {
		if i > 0 {
			buf = append(buf, ',')
		}
		buf = append(buf, '?')
	}
	return string(buf)
}

// appendStrings 把字符串列表追加为查询参数。 | appendStrings appends a list of strings as query parameters.
func appendStrings(args []any, values []string) []any {
	for _, v := range values {
		args = append(args, v)
	}
	return args
}
