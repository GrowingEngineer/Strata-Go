package channel

import (
	"net/http"
	"strconv"
	"time"
)

// DefaultHTTPTimeout 是外部通道（短信 / Webhook / SMTP 拨号）的默认网络超时。 | DefaultHTTPTimeout is the default network timeout for external channels (SMS / Webhook / SMTP dialing).
const DefaultHTTPTimeout = 10 * time.Second

// options 是适配器的可选装配参数。 | options are optional assembly parameters for the adapter.
type options struct {
	now    func() time.Time
	client *http.Client
}

// Option 是适配器装配选项。 | Option is the adapter assembly option.
type Option func(*options)

// WithNow 注入时钟，便于测试断言投递时间。 | Inject a clock with WithNow to facilitate testing of assertion delivery time.
func WithNow(fn func() time.Time) Option {
	return func(o *options) {
		if fn != nil {
			o.now = fn
		}
	}
}

// WithHTTPClient 注入 HTTP 客户端，便于测试替换传输层。 | WithHTTPClient injects an HTTP client, making it easier to test by replacing the transport layer.
func WithHTTPClient(c *http.Client) Option {
	return func(o *options) {
		if c != nil {
			o.client = c
		}
	}
}

// applyOptions 应用选项并填充默认值。 | applyOptions applies the option and fills in the default value.
func applyOptions(opts []Option) options {
	o := options{now: time.Now, client: &http.Client{Timeout: DefaultHTTPTimeout}}
	for _, fn := range opts {
		if fn != nil {
			fn(&o)
		}
	}
	if o.now == nil {
		o.now = time.Now
	}
	if o.client == nil {
		o.client = &http.Client{Timeout: DefaultHTTPTimeout}
	}
	return o
}

// formatInt 把 int64 转成十进制字符串。 | formatInt converts int64 to a decimal string.
func formatInt(v int64) string { return strconv.FormatInt(v, 10) }
