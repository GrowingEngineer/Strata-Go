package model

import (
	"database/sql/driver"
	"fmt"
	"strings"
	"time"
)

// DateLayout 是业务日期（DATE 列）的字符串格式。 | DateLayout is the string format for business date (DATE column).
const DateLayout = "2006-01-02"

// Date 表示 MySQL DATE 列，JSON 以 "2006-01-02" 传输。 | Date represents a MySQL DATE column, and JSON transmits it as "2006-01-02".
// 零值表示未填写，序列化为 null。 | Zero value indicates not filled, serialized as null.
type Date struct {
	time.Time
}

// NewDate 由年月日构造业务日期。 | NewDate Construct business date from year, month, and day.
func NewDate(year int, month time.Month, day int) Date {
	return Date{Time: time.Date(year, month, day, 0, 0, 0, 0, time.UTC)}
}

// ParseDate 解析 "2006-01-02" 格式的业务日期。 | ParseDate Parse business date in "2006-01-02" format.
func ParseDate(raw string) (Date, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Date{}, nil
	}
	t, err := time.ParseInLocation(DateLayout, raw, time.Local)
	if err != nil {
		return Date{}, fmt.Errorf("日期格式应为 YYYY-MM-DD: %w", err)
	}
	return Date{Time: t}, nil
}

// IsZero 判断是否为空日期。 | IsZero determines whether it is a null date.
func (d Date) IsZero() bool { return d.Time.IsZero() }

// String 返回 "2006-01-02" 格式文本，空日期返回空串。 | String Returns text in "2006-01-02" format; empty date returns an empty string.
func (d Date) String() string {
	if d.IsZero() {
		return ""
	}
	return d.Time.Format(DateLayout)
}

// MarshalJSON 实现 json.Marshaler：空日期输出 null。 | MarshalJSON Implement json.Marshaler: output null for empty dates.
func (d Date) MarshalJSON() ([]byte, error) {
	if d.IsZero() {
		return []byte("null"), nil
	}
	return []byte(`"` + d.String() + `"`), nil
}

// UnmarshalJSON 实现 json.Unmarshaler：兼容 null、日期串与 RFC3339 时间串。 | UnmarshalJSON Implements json.Unmarshaler: compatible with null, date strings, and RFC3339 time strings.
func (d *Date) UnmarshalJSON(data []byte) error {
	raw := strings.TrimSpace(string(data))
	if raw == "" || raw == "null" {
		*d = Date{}
		return nil
	}
	raw = strings.Trim(raw, `"`)
	if raw == "" {
		*d = Date{}
		return nil
	}
	if parsed, err := ParseDate(raw); err == nil {
		*d = parsed
		return nil
	}
	// 兼容前端直接传 ISO8601/RFC3339 时间串的场景。 | Compatible with scenarios where the front end directly passes ISO8601/RFC3339 time strings.
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
		if parsed, err := time.ParseInLocation(layout, raw, time.Local); err == nil {
			*d = Date{Time: parsed}
			return nil
		}
	}
	return fmt.Errorf("日期格式应为 YYYY-MM-DD，实际为 %q", raw)
}

// Scan 实现 sql.Scanner：支持 time.Time、[]byte、string 与 nil。 | Scan Implements sql.Scanner: supports time.Time, []byte, string, and nil.
func (d *Date) Scan(value any) error {
	switch v := value.(type) {
	case nil:
		*d = Date{}
		return nil
	case time.Time:
		*d = Date{Time: v}
		return nil
	case []byte:
		return d.scanString(string(v))
	case string:
		return d.scanString(v)
	default:
		return fmt.Errorf("model: 无法将 %T 解析为日期", value)
	}
}

// scanString 解析数据库返回的日期文本（可能带时间部分）。 | scanString Parse date text returned by the database (may include time part).
func (d *Date) scanString(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		*d = Date{}
		return nil
	}
	for _, layout := range []string{DateLayout, "2006-01-02 15:04:05", time.RFC3339} {
		if parsed, err := time.ParseInLocation(layout, raw, time.Local); err == nil {
			*d = Date{Time: parsed}
			return nil
		}
	}
	return fmt.Errorf("model: 无法解析日期 %q", raw)
}

// Value 实现 driver.Valuer：空日期落库为 NULL。 | Value Implements driver.Valuer: empty dates stored as NULL.
func (d Date) Value() (driver.Value, error) {
	if d.IsZero() {
		return nil, nil
	}
	return d.Time.Format(DateLayout), nil
}

// FirstDay 返回该日期所在月份的第一天。 | FirstDay returns the first day of the month that the date belongs to.
func (d Date) FirstDay() Date {
	if d.IsZero() {
		return Date{}
	}
	return NewDate(d.Year(), d.Month(), 1)
}

// LastDayOfMonth 返回指定年月的最后一天。 | LastDayOfMonth Returns the last day of the specified year and month.
func LastDayOfMonth(year int, month time.Month) Date {
	return Date{Time: time.Date(year, month, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 1, -1)}
}
