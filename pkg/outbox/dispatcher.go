package outbox

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

// 投递器默认参数。 | Default parameters of the delivery device.
const (
	DefaultBatchSize  = 100
	DefaultInterval   = 2 * time.Second
	DefaultMaxBackoff = 5 * time.Minute
)

// Option 是 Dispatcher 的可选配置。 | Option is an optional configuration for Dispatcher.
type Option func(*Dispatcher)

// WithBatchSize 设置单批拉取条数。 | WithBatchSize sets the number of items fetched per batch.
func WithBatchSize(n int) Option {
	return func(d *Dispatcher) {
		if n > 0 {
			d.batchSize = n
		}
	}
}

// WithInterval 设置轮询间隔。 | WithInterval sets the polling interval.
func WithInterval(interval time.Duration) Option {
	return func(d *Dispatcher) {
		if interval > 0 {
			d.interval = interval
		}
	}
}

// WithLogger 设置日志器。 | WithLogger sets the logger.
func WithLogger(l *slog.Logger) Option {
	return func(d *Dispatcher) {
		if l != nil {
			d.log = l
		}
	}
}

// Dispatcher 周期拉取待投递事件并写入消息队列。 | Dispatcher periodically fetches pending events and writes them to the message queue.
type Dispatcher struct {
	store     Store
	publisher Publisher
	batchSize int
	interval  time.Duration
	log       *slog.Logger
}

// NewDispatcher 创建投递器。 | NewDispatcher Create a dispatcher.
func NewDispatcher(store Store, publisher Publisher, opts ...Option) *Dispatcher {
	d := &Dispatcher{
		store:     store,
		publisher: publisher,
		batchSize: DefaultBatchSize,
		interval:  DefaultInterval,
		log:       slog.Default(),
	}
	for _, opt := range opts {
		opt(d)
	}
	return d
}

// Run 阻塞运行投递循环，直到 ctx 取消。 | Run blocks to run the delivery loop until ctx is canceled.
func (d *Dispatcher) Run(ctx context.Context) error {
	if d.store == nil || d.publisher == nil {
		return errors.New("outbox: store 与 publisher 均不能为空")
	}
	ticker := time.NewTicker(d.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if _, err := d.DispatchOnce(ctx); err != nil {
				d.log.Warn("outbox 投递失败", "err", err)
			}
		}
	}
}

// DispatchOnce 执行一批投递，返回成功条数。 | DispatchOnce Execute a batch of dispatches, return the number of successes.
func (d *Dispatcher) DispatchOnce(ctx context.Context) (int, error) {
	events, err := d.store.FetchPending(ctx, d.batchSize)
	if err != nil {
		return 0, err
	}

	sent := 0
	for _, event := range events {
		if event == nil {
			continue
		}
		if err := d.publisher.Publish(ctx, event); err != nil {
			backoff := Backoff(event.RetryCount)
			if markErr := d.store.MarkFailed(ctx, event.ID, err.Error(), time.Now().Add(backoff)); markErr != nil {
				d.log.Error("outbox 标记失败状态出错", "id", event.ID, "err", markErr)
			}
			continue
		}
		if err := d.store.MarkSent(ctx, event.ID, time.Now()); err != nil {
			d.log.Error("outbox 标记已发送出错", "id", event.ID, "err", err)
			continue
		}
		sent++
	}
	return sent, nil
}

// Backoff 按重试次数计算指数退避，上限 DefaultMaxBackoff。 | Backoff Calculate exponential backoff based on retry count, with a maximum of DefaultMaxBackoff.
func Backoff(retryCount int32) time.Duration {
	if retryCount < 0 {
		retryCount = 0
	}
	backoff := time.Second * time.Duration(1<<min(retryCount, 10))
	if backoff > DefaultMaxBackoff {
		return DefaultMaxBackoff
	}
	return backoff
}

func min(a, b int32) int32 {
	if a < b {
		return a
	}
	return b
}
