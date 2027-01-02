package gateway

import (
	"net"
	"net/http"
	"sync"
	"time"

	"strata/pkg/errcode"
	"strata/pkg/i18n"
)

// ipLimiter 是按 IP 的令牌桶限流器。 | ipLimiter is a token bucket rate limiter by IP.
type ipLimiter struct {
	mu      sync.Mutex
	rate    float64 // 每秒补充令牌数 | Number of tokens replenished per second
	burst   float64 // 桶容量 | Bucket capacity
	buckets map[string]*bucket
	now     func() time.Time
}

type bucket struct {
	tokens float64
	last   time.Time
}

func newIPLimiter(rate float64, burst int) *ipLimiter {
	if rate <= 0 {
		rate = DefaultQPS
	}
	if burst <= 0 {
		burst = int(rate)
	}
	return &ipLimiter{
		rate:    rate,
		burst:   float64(burst),
		buckets: make(map[string]*bucket, 256),
		now:     time.Now,
	}
}

// Allow 判断某个 IP 当前是否允许放行，同时返回建议的重试等待时间。 | Allow to determine whether a certain IP is currently allowed to pass, and at the same time return the recommended retry wait time.
func (l *ipLimiter) Allow(ip string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	b, ok := l.buckets[ip]
	if !ok {
		b = &bucket{tokens: l.burst, last: now}
		l.buckets[ip] = b
	}
	elapsed := now.Sub(b.last).Seconds()
	if elapsed > 0 {
		b.tokens += elapsed * l.rate
		if b.tokens > l.burst {
			b.tokens = l.burst
		}
		b.last = now
	}
	if b.tokens >= 1 {
		b.tokens--
		return true, 0
	}
	need := (1 - b.tokens) / l.rate
	return false, time.Duration(need * float64(time.Second))
}

// rateLimitMiddleware 按 IP 限流，超限返回 429。 | rateLimitMiddleware limits by IP and returns 429 when exceeded.
func (s *Server) rateLimitMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := clientIP(r)
		ok, retryAfter := s.limiter.Allow(ip)
		if !ok {
			wait := int(retryAfter.Seconds() + 0.999)
			if wait < 1 {
				wait = 1
			}
			w.Header().Set("Retry-After", itoa(wait))
			writeJSON(w, http.StatusTooManyRequests, map[string]any{
				"code":    int(errcode.CodeResourceExhausted),
				"message": i18n.T(i18n.FromRequest(r), "too many requests; please try again later"),
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// clientIP 解析客户端 IP，优先取代理头。 | clientIP parses the client's IP, giving priority to the proxy header.
func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		if idx := indexByte(xff, ','); idx > 0 {
			return trimSpace(xff[:idx])
		}
		return trimSpace(xff)
	}
	if xr := r.Header.Get("X-Real-Ip"); xr != "" {
		return trimSpace(xr)
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
