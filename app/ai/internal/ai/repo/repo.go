// Package repo 是 AI 服务的仓储层，基于 database/sql 访问 strata_ai 库； | Package repo is the repository layer of the AI service, accessing the strata_ai database based on database/sql;
// 所有 SQL 均为参数化查询。 | all SQL queries are parameterized.
package repo

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/go-sql-driver/mysql"

	"strata/pkg/dbx"
	"strata/pkg/idgen"
)

// 仓储层统一错误。 | Unified repository errors.
var (
	ErrNotFound  = errors.New("ai: 记录不存在")
	ErrDuplicate = errors.New("ai: 记录已存在")
)

// Repo 是 AI 服务仓储入口。 | Repo is the repository entry of the AI service.
type Repo struct {
	db dbx.DB
}

// New 创建仓储。 | New creates the repository.
func New(db dbx.DB) *Repo { return &Repo{db: db} }

// DB 返回底层连接，供健康检查与事务使用。 | DB returns the underlying connection for health checks and transactions.
func (r *Repo) DB() dbx.DB { return r.db }

// pick 为 nil 时回落到主连接，便于方法与事务复用。 | When pick is nil, it falls back to the main connection, facilitating method reuse.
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
		return 0, fmt.Errorf("ai: 生成主键失败: %w", err)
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

// rowScanner 抽取 *sql.Row 与 *sql.Rows 的公共扫描方法。 | rowScanner extracts the common scanning methods of *sql.Row and *sql.Rows.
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

// strVal 返回可空字符串的值，NULL 时返回空串。 | strVal returns the nullable string value, or an empty string when NULL.
func strVal(v sql.NullString) string {
	if !v.Valid {
		return ""
	}
	return v.String
}

// nullTime 把可空时间转为指针。 | nullTime converts a nullable time to a pointer.
func nullTime(v sql.NullTime) *time.Time {
	if !v.Valid {
		return nil
	}
	t := v.Time
	return &t
}

// argOrNilStr 把指针字符串转为 SQL 参数。 | argOrNilStr converts a pointer string into an SQL parameter.
func argOrNilStr(v *string) any {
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
	out := make([]byte, len(raw))
	copy(out, raw)
	return out
}

// rawArg 把 JSON 文本转为 SQL 参数，空值写入 NULL。 | rawArg converts JSON text into an SQL parameter, writing NULL for empty values.
func rawArg(raw []byte) any {
	if len(raw) == 0 {
		return nil
	}
	return []byte(raw)
}
