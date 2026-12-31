// Package decimals 封装金额类型。平台内所有金额只允许使用 Amount， | Package decimals encapsulates the amount type. Within the platform, all amounts are only allowed to use Amount,
// 严禁 float64 参与计算与序列化，避免精度丢失。 | It is strictly forbidden for float64 to participate in calculations and serialization to avoid precision loss.
package decimals

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/shopspring/decimal"
)

// DefaultScale 是金额默认保留小数位（分）。 | DefaultScale is the default decimal places for amounts (cents).
const DefaultScale int32 = 2

// ErrDivisionByZero 表示除数为零。 | ErrDivisionByZero indicates that the divisor is zero.
var ErrDivisionByZero = errors.New("decimals: 除数为零")

// Amount 是不可变金额值对象，零值等价于 0。 | Amount is an immutable monetary value object, with a zero value equivalent to 0.
type Amount struct {
	d decimal.Decimal
}

// Zero 返回零金额。 | Zero returns a zero amount.
func Zero() Amount { return Amount{d: decimal.Zero} }

// FromInt 以「元」为单位构造金额。 | FromInt constructs an amount in units of "Yuan".
func FromInt(v int64) Amount { return Amount{d: decimal.NewFromInt(v)} }

// FromDecimal 包装 shopspring/decimal。 | FromDecimal wraps shopspring/decimal.
func FromDecimal(d decimal.Decimal) Amount { return Amount{d: d} }

// FromString 从字符串构造金额，空串与非法输入返回错误。 | FromString constructs an amount from a string; empty strings and invalid input return an error.
func FromString(s string) (Amount, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Amount{}, fmt.Errorf("decimals: 金额不能为空")
	}
	d, err := decimal.NewFromString(s)
	if err != nil {
		return Amount{}, fmt.Errorf("decimals: 金额 %q 非法: %w", s, err)
	}
	return Amount{d: d}, nil
}

// MustFromString 同 FromString，非法输入直接 panic，仅用于常量与测试。 | MustFromString is the same as FromString; it panics directly on illegal input and is only used for constants and testing.
func MustFromString(s string) Amount {
	a, err := FromString(s)
	if err != nil {
		panic(err)
	}
	return a
}

// Decimal 返回底层 decimal，用于与数据库驱动桥接。 | Decimal returns the underlying decimal, used for bridging with database drivers.
func (a Amount) Decimal() decimal.Decimal { return a.d }

// Add 返回 a+b。 | Add return a b.
func (a Amount) Add(b Amount) Amount { return Amount{d: a.d.Add(b.d)} }

// Sub 返回 a-b。 | Sub returns a-b.
func (a Amount) Sub(b Amount) Amount { return Amount{d: a.d.Sub(b.d)} }

// Mul 返回 a*b。 | Mul returns a*b.
func (a Amount) Mul(b Amount) Amount { return Amount{d: a.d.Mul(b.d)} }

// MulInt 返回 a*n，用于数量乘以单价。 | MulInt returns a*n, used for multiplying quantity by unit price.
func (a Amount) MulInt(n int64) Amount { return Amount{d: a.d.Mul(decimal.NewFromInt(n))} }

// Div 返回 a/b，按 DefaultScale 四舍五入；除数为零返回错误。 | Div returns a/b, rounded according to DefaultScale; returns an error if the divisor is zero.
func (a Amount) Div(b Amount) (Amount, error) {
	if b.IsZero() {
		return Amount{}, ErrDivisionByZero
	}
	return Amount{d: a.d.DivRound(b.d, DefaultScale)}, nil
}

// DivByInt 返回 a/n；除数为零返回错误。 | DivByInt returns a/n; returns an error if the divisor is zero.
func (a Amount) DivByInt(n int64) (Amount, error) {
	if n == 0 {
		return Amount{}, ErrDivisionByZero
	}
	return Amount{d: a.d.DivRound(decimal.NewFromInt(n), DefaultScale)}, nil
}

// Round 按指定小数位四舍五入。 | Round to the specified number of decimal places.
func (a Amount) Round(scale int32) Amount { return Amount{d: a.d.Round(scale)} }

// Neg 返回相反数，用于红冲。 | Neg returns the negation, used for red flush.
func (a Amount) Neg() Amount { return Amount{d: a.d.Neg()} }

// Abs 返回绝对值。 | Abs returns the absolute value.
func (a Amount) Abs() Amount { return Amount{d: a.d.Abs()} }

// IsZero 判断是否为零。 | IsZero determines whether it is zero.
func (a Amount) IsZero() bool { return a.d.IsZero() }

// IsNegative 判断是否为负数。 | IsNegative determines whether it is a negative number.
func (a Amount) IsNegative() bool { return a.d.IsNegative() }

// Cmp 比较大小，返回 -1 / 0 / 1。 | Cmp compares sizes, returning -1 / 0 / 1.
func (a Amount) Cmp(b Amount) int { return a.d.Cmp(b.d) }

// Equal 判断金额是否相等（数值相等，忽略尾随零）。 | Equal determines whether the amounts are equal (numerically equal, ignoring trailing zeros).
func (a Amount) Equal(b Amount) bool { return a.d.Equal(b.d) }

// String 返回十进制字符串，不做额外截断。 | String returns a decimal string without additional truncation.
func (a Amount) String() string { return a.d.String() }

// StringFixed 按指定小数位输出字符串，用于展示与落库。 | StringFixed outputs a string according to the specified number of decimal places, used for display and storing in the database.
func (a Amount) StringFixed(scale int32) string { return a.d.StringFixed(scale) }

// MarshalJSON 按字符串序列化，避免 JSON 数字在 JS 侧丢精度。 | MarshalJSON serializes as a string, avoiding precision loss on the JS side.
func (a Amount) MarshalJSON() ([]byte, error) {
	return json.Marshal(a.d.String())
}

// UnmarshalJSON 只接受 JSON 字符串或 null，拒绝数字以免隐式引入 float64。 | UnmarshalJSON only accepts JSON strings or null, and rejects numbers to avoid implicitly introducing float64.
func (a *Amount) UnmarshalJSON(data []byte) error {
	raw := strings.TrimSpace(string(data))
	if raw == "null" || raw == "" {
		*a = Amount{}
		return nil
	}
	if !strings.HasPrefix(raw, "\"") {
		return fmt.Errorf("decimals: 金额必须以字符串传输，收到 %s", raw)
	}
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return fmt.Errorf("decimals: 金额反序列化失败: %w", err)
	}
	v, err := FromString(s)
	if err != nil {
		return err
	}
	*a = v
	return nil
}

// MarshalText 实现 encoding.TextMarshaler。 | MarshalText implements encoding.TextMarshaler.
func (a Amount) MarshalText() ([]byte, error) { return []byte(a.d.String()), nil }

// UnmarshalText 实现 encoding.TextUnmarshaler。 | UnmarshalText implements encoding.TextUnmarshaler.
func (a *Amount) UnmarshalText(text []byte) error {
	v, err := FromString(string(text))
	if err != nil {
		return err
	}
	*a = v
	return nil
}

// Value 实现 driver.Valuer，按字符串落库到 DECIMAL 列。 | Value implements driver.Valuer, storing to DECIMAL columns as a string.
func (a Amount) Value() (driver.Value, error) { return a.d.String(), nil }

// Scan 实现 sql.Scanner，支持字符串、字节与 nil；收到 float64 直接报错。 | Scan implements sql.Scanner, supporting strings, bytes, and nil; directly reports an error when receiving float64.
func (a *Amount) Scan(src any) error {
	switch v := src.(type) {
	case nil:
		*a = Amount{}
		return nil
	case string:
		parsed, err := FromString(v)
		if err != nil {
			return err
		}
		*a = parsed
		return nil
	case []byte:
		parsed, err := FromString(string(v))
		if err != nil {
			return err
		}
		*a = parsed
		return nil
	default:
		return fmt.Errorf("decimals: 不支持从 %T 扫描金额", src)
	}
}
