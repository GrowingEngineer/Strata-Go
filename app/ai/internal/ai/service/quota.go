package service

import (
	"context"
	"time"

	"strata/pkg/errcode"
)

// quotaToolKey 返回每分钟工具调用配额计数器的 Redis key。 | quotaToolKey returns the Redis key of the per-minute tool call quota counter.
func quotaToolKey(userID int64, now time.Time) string {
	return "ai:quota:tool:" + formatInt64(userID) + ":" + now.Format("200601021504")
}

// quotaTokenKey 返回每日 LLM token 配额计数器的 Redis key。 | quotaTokenKey returns the Redis key of the daily LLM token quota counter.
func quotaTokenKey(userID int64, now time.Time) string {
	return "ai:quota:llm:" + formatInt64(userID) + ":" + now.Format("20060102")
}

// AllowToolCall 检查并累加当前分钟的每用户工具调用次数；超过配额返回 ResourceExhausted，Redis 未启用或异常时放行。 | AllowToolCall checks and increments the per-minute per-user tool call count; exceeding the quota returns ResourceExhausted; passes through when Redis is disabled or fails.
func (s *Service) AllowToolCall(ctx context.Context, userID int64) error {
	if s.redis == nil || userID <= 0 {
		return nil
	}
	key := quotaToolKey(userID, s.now())
	pipe := s.redis.TxPipeline()
	incr := pipe.Incr(ctx, key)
	pipe.Expire(ctx, key, 2*time.Minute)
	if _, err := pipe.Exec(ctx); err != nil {
		s.log.Warn("ai: 工具调用配额计数失败，放行本次调用", "user_id", userID, "err", err)
		return nil
	}
	if incr.Val() > int64(s.opts.MaxToolCallsPerMinute) {
		return errcode.Newf(errcode.CodeResourceExhausted,
			"quota exceeded: tool calls per minute limit is %d", s.opts.MaxToolCallsPerMinute)
	}
	return nil
}

// ConsumeTokens 累加当日 LLM token 用量并检查配额，超过上限返回 ResourceExhausted；Redis 未启用或异常时放行。 | ConsumeTokens adds the daily LLM token usage and checks the quota, returning ResourceExhausted when exceeded; passes through when Redis is disabled or fails.
func (s *Service) ConsumeTokens(ctx context.Context, userID int64, tokens int) error {
	if s.redis == nil || userID <= 0 || tokens < 0 {
		return nil
	}
	key := quotaTokenKey(userID, s.now())
	pipe := s.redis.TxPipeline()
	incr := pipe.IncrBy(ctx, key, int64(tokens))
	pipe.Expire(ctx, key, 48*time.Hour)
	if _, err := pipe.Exec(ctx); err != nil {
		s.log.Warn("ai: LLM token 配额计数失败，放行本次调用", "user_id", userID, "err", err)
		return nil
	}
	if incr.Val() > int64(s.opts.MaxTokensPerDay) {
		return errcode.Newf(errcode.CodeResourceExhausted,
			"quota exceeded: daily LLM token limit is %d", s.opts.MaxTokensPerDay)
	}
	return nil
}

// formatInt64 以十进制格式化 int64，避免依赖 strconv 之外的库。 | formatInt64 formats an int64 in decimal without extra dependencies.
func formatInt64(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	var buf [20]byte
	i := len(buf)
	if neg {
		v = -v
	}
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
