// Package repo 是流程中心的仓储层，基于 database/sql 访问 platform_wf 库的业务表； | Package repo is the warehouse layer at the process center, accessing business tables in platform_wf databases based on database/sql;
// 组织、角色与数据权限配置以只读方式跨库查询 platform_iam。 | Organization, role, and data permission configurations query platform_iam across databases in read-only mode.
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
	ErrNotFound  = errors.New("workflow: 记录不存在")
	ErrDuplicate = errors.New("workflow: 记录已存在")
)

// Repo 是流程中心仓储入口。 | Repo is the entry point for the process center repository.
type Repo struct {
	db dbx.DB
}

// New 创建仓储。 | New create warehouse.
func New(db dbx.DB) *Repo { return &Repo{db: db} }

// DB 返回底层连接，供健康检查与事务使用。 | DB returns the underlying connection for health checks and transactions.
func (r *Repo) DB() dbx.DB { return r.db }

// TxFunc 是事务体，参数为可复用的查询器（事务内即 *sql.Tx）。 | TxFunc is the transaction body, with the parameter being a reusable querier (which is *sql.Tx within the transaction).
type TxFunc func(ctx context.Context, q dbx.Querier) error

// WithTx 在一个事务内执行 fn。 | WithTx executes fn within a transaction.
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
		return 0, fmt.Errorf("workflow: 生成主键失败: %w", err)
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

// rowScanner 抽取 *sql.Row 与 *sql.Rows 的公共扫描方法。 | rowScanner extracts *sql. Row and *sql. Common scanning methods for rows.
type rowScanner interface {
	Scan(dest ...any) error
}

// nullStr 把可空字符串转为指针。 | nullStr converts a nullable string to a pointer.
func nullStr(v sql.NullString) *string {
	if !v.Valid {
		return nil
	}
	s := v.String
	return &s
}

// strVal 取可空字符串的值。 | strVal gets the value of a nullable string.
func strVal(v sql.NullString) string {
	if !v.Valid {
		return ""
	}
	return v.String
}

// nullInt 把可空整数转为指针。 | nullInt converts a nullable integer to a pointer.
func nullInt(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	i := v.Int64
	return &i
}

// nullInt32 把可空整数转为指针（用于 INT 列）。 | nullInt32 converts null integers to pointers (used for INT columns).
func nullInt32(v sql.NullInt64) *int {
	if !v.Valid {
		return nil
	}
	i := int(v.Int64)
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

// argOrNilInt 把指针整数（int）转为 SQL 参数。 | argOrNilInt converts a pointer integer (int) into an SQL parameter.
func argOrNilInt(v *int) any {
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

// appendIDs 把 ID 列表追加为查询参数。 | appendIDs appends a list of IDs as query parameters.
func appendIDs(args []any, ids []int64) []any {
	for _, id := range ids {
		args = append(args, id)
	}
	return args
}
