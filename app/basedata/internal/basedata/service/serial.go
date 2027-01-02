package service

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"strata/app/basedata/internal/basedata/model"
	"strata/pkg/authx"
	"strata/pkg/errcode"
)

// 单号相关常量。 | Order-related constants.
const (
	// MaxSerialBatch 是单次批量取号上限。 | MaxSerialBatch is the maximum number of numbers that can be taken in a single batch.
	MaxSerialBatch int64 = 1000
	// serialSeqWidth 是序号左补零宽度。 | serialSeqWidth is the width for left-padding the serial number with zeros.
	serialSeqWidth = 6
	// defaultSerialStep 与 sys_serial.step 默认值保持一致。 | defaultSerialStep is consistent with the default value of sys_serial.step.
	defaultSerialStep = 100
	// serialDateLayout 是 date_part 的日切格式（业务时区 yyyyMMdd）。 | serialDateLayout is the daily cutting format of date_part (business time zone yyyyMMdd).
	serialDateLayout = "20060102"
	// maxBizTypeLen 与 sys_serial.biz_type 列宽一致。 | maxBizTypeLen is consistent with the column width of sys_serial.biz_type.
	maxBizTypeLen = 32
	// maxPrefixLen 与 sys_serial.prefix 列宽一致。 | maxPrefixLen is consistent with the column width of sys_serial.prefix.
	maxPrefixLen = 16
)

// 单号接口入参。 | Order number interface input parameters.
type (
	// NextSerialInput 是单号取号入参，Prefix 为空时沿用既有序列前缀。 | NextSerialInput is the parameter for obtaining a single number. When Prefix is empty, the existing sequence prefix is used.
	NextSerialInput struct {
		Prefix string `json:"prefix"`
	}
	// NextSerialBatchInput 是批量取号入参。 | NextSerialBatchInput is the input parameter for batch number retrieval.
	NextSerialBatchInput struct {
		Count  int64  `json:"count"`
		Prefix string `json:"prefix"`
	}
)

// SerialNumber 是单个单号结果。 | SerialNumber is the result of a single order number.
type SerialNumber struct {
	Serial   string `json:"serial"`
	BizType  string `json:"biz_type"`
	Prefix   string `json:"prefix"`
	DatePart string `json:"date_part"`
	Value    int64  `json:"value"`
}

// SerialBatch 是批量取号结果，同时给出首尾单号与对应数值区间。 | SerialBatch is the result of batch number retrieval, providing the first and last order numbers along with the corresponding numerical range.
type SerialBatch struct {
	BizType     string `json:"biz_type"`
	Prefix      string `json:"prefix"`
	DatePart    string `json:"date_part"`
	Count       int64  `json:"count"`
	StartValue  int64  `json:"start_value"`
	EndValue    int64  `json:"end_value"`
	StartSerial string `json:"start_serial"`
	EndSerial   string `json:"end_serial"`
}

// NextSerial 取下一个单号。 | NextSerial gets the next serial number.
func (s *Service) NextSerial(ctx context.Context, c *authx.Claims, bizType string, in NextSerialInput) (*SerialNumber, error) {
	bizType, datePart, prefix, value, err := s.allocate(ctx, c, bizType, in.Prefix, 1)
	if err != nil {
		return nil, err
	}
	return &SerialNumber{
		Serial:   formatSerial(prefix, datePart, value),
		BizType:  bizType,
		Prefix:   prefix,
		DatePart: datePart,
		Value:    value,
	}, nil
}

// NextSerialBatch 取连续 count 个单号，返回首尾单号与数值区间。 | NextSerialBatch retrieves a consecutive count of serial numbers and returns the first and last serial numbers along with the numeric range.
func (s *Service) NextSerialBatch(ctx context.Context, c *authx.Claims, bizType string, in NextSerialBatchInput) (*SerialBatch, error) {
	if in.Count <= 0 {
		return nil, invalid("count must be greater than 0")
	}
	if in.Count > MaxSerialBatch {
		return nil, errcode.Newf(errcode.CodeInvalidArgument, "count cannot exceed %d", MaxSerialBatch)
	}
	bizType, datePart, prefix, endValue, err := s.allocate(ctx, c, bizType, in.Prefix, in.Count)
	if err != nil {
		return nil, err
	}
	startValue := endValue - in.Count + 1
	return &SerialBatch{
		BizType:     bizType,
		Prefix:      prefix,
		DatePart:    datePart,
		Count:       in.Count,
		StartValue:  startValue,
		EndValue:    endValue,
		StartSerial: formatSerial(prefix, datePart, startValue),
		EndSerial:   formatSerial(prefix, datePart, endValue),
	}, nil
}

// allocate 是取号主流程：校验 → 解析前缀 → 定位日切 → 建行/改前缀 → 事务内原子占号。 | allocate is the main process for obtaining a number: verification → prefix parsing → locating the daily cut → building/changing prefix → atomic number allocation within the transaction.
func (s *Service) allocate(ctx context.Context, c *authx.Claims, bizType, prefixInput string, n int64) (string, string, string, int64, error) {
	tenantID, err := tenantOf(c)
	if err != nil {
		return "", "", "", 0, err
	}
	bizType = strings.TrimSpace(bizType)
	if bizType == "" || utf8.RuneCountInString(bizType) > maxBizTypeLen {
		return "", "", "", 0, invalid("biz_type is required and must not exceed 32 characters")
	}
	override := strings.TrimSpace(prefixInput)
	if override != "" && (utf8.RuneCountInString(override) > maxPrefixLen || !validPrefix(override)) {
		return "", "", "", 0, invalid("prefix may only contain letters, digits, - or _, and must not exceed 16 characters")
	}

	datePart := s.now().In(s.loc).Format(serialDateLayout)

	// 1) 保证当日序列行存在：并发首取时 ON DUPLICATE KEY UPDATE 让唯一键冲突退化为空更新。 | 1) Ensure the sequence row exists for the day: during concurrent first retrieval, ON DUPLICATE KEY UPDATE allows the unique key conflict to degrade to a no-op update.
	prefix := override
	if prefix == "" {
		if existing, getErr := s.repo.GetSerial(ctx, nil, tenantID, bizType, datePart); getErr == nil {
			prefix = existing.Prefix
		} else if mapErr := mapRepoErr(getErr, "", ""); !errcode.Is(mapErr, errcode.CodeNotFound) {
			return "", "", "", 0, mapErr
		}
	}
	if prefix == "" {
		prefix = defaultPrefix(bizType)
	}
	if err := s.repo.EnsureSerial(ctx, nil, tenantID, bizType, prefix, datePart, defaultSerialStep); err != nil {
		return "", "", "", 0, mapRepoErr(err, "", "")
	}
	// 2) 显式传入的前缀覆盖既有序列前缀（仅影响后续单号）。 | 2) Explicitly passed prefixes override existing sequence prefixes (only affecting subsequent order numbers).
	if override != "" {
		if err := s.repo.UpdateSerialPrefix(ctx, nil, tenantID, bizType, datePart, override); err != nil {
			return "", "", "", 0, mapRepoErr(err, "", "")
		}
	}

	// 3) 单事务内 UPDATE 加锁 + 回读，保证多进程并发不重号、不断号。 | 3) UPDATE locking within a single transaction for read-back, ensuring that multiple processes do not generate duplicate or missing numbers concurrently.
	endValue, err := s.repo.AllocateSerial(ctx, tenantID, bizType, datePart, n)
	if err != nil {
		return "", "", "", 0, mapRepoErr(err, "serial sequence does not exist", "")
	}
	return bizType, datePart, prefix, endValue, nil
}

// formatSerial 组装单号：prefix + datePart + "-" + 6 位左补零序号。 | formatSerial assembles the order number: prefix   datePart   "-"   6-digit zero-padded sequence number.
func formatSerial(prefix, datePart string, value int64) string {
	return fmt.Sprintf("%s%s-%0*d", prefix, datePart, serialSeqWidth, value)
}

// defaultPrefix 在序列不存在时按 biz_type 大写前 2 位生成前缀。 | defaultPrefix generates the prefix based on the first 2 uppercase letters of biz_type when the sequence does not exist.
func defaultPrefix(bizType string) string {
	upper := strings.ToUpper(bizType)
	runes := []rune(upper)
	if len(runes) > 2 {
		runes = runes[:2]
	}
	prefix := string(runes)
	if prefix == "" {
		return "SN"
	}
	return prefix
}

// validPrefix 校验前缀字符集。 | validPrefix Validates the prefix character set.
func validPrefix(prefix string) bool {
	for _, r := range prefix {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
		default:
			return false
		}
	}
	return true
}

// GetSerial 查询某业务类型当日序列状态，供排查序号是否连续。 | GetSerial queries the daily sequence status of a certain business type, used to check whether the serial numbers are continuous.
func (s *Service) GetSerial(ctx context.Context, c *authx.Claims, bizType string) (*model.Serial, error) {
	tenantID, err := tenantOf(c)
	if err != nil {
		return nil, err
	}
	bizType = strings.TrimSpace(bizType)
	if bizType == "" {
		return nil, invalid("biz_type cannot be empty")
	}
	datePart := s.now().In(s.loc).Format(serialDateLayout)
	serial, err := s.repo.GetSerial(ctx, nil, tenantID, bizType, datePart)
	if err != nil {
		return nil, mapRepoErr(err, "serial sequence does not exist", "")
	}
	return serial, nil
}
