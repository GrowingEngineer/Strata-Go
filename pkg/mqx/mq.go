// Package mqx 定义 Kafka 生产者/消费者抽象与幂等消费骨架。 | Package mqx defines Kafka producer/consumer abstractions and idempotent consumption skeletons.
// P0 只约定接口，具体实现（kafka-go 或 sarama）在 P1 接入。 | P0 only specifies the interface, the specific implementation (kafka-go or sarama) is integrated in P1.
package mqx

import (
	"context"
	"errors"
	"time"
)

// Message 是统一消息结构。 | Message is the unified message structure.
type Message struct {
	Topic     string            `json:"topic"`
	Key       []byte            `json:"key,omitempty"`
	Value     []byte            `json:"value"`
	Headers   map[string]string `json:"headers,omitempty"`
	Partition int32             `json:"partition"`
	Offset    int64             `json:"offset"`
	Timestamp time.Time         `json:"timestamp"`
}

// Handler 处理单条消息，返回错误时由实现决定是否重投。 | Handler processes a single message, and when an error is returned, it is up to the implementation to decide whether to retry.
type Handler interface {
	Handle(ctx context.Context, msg *Message) error
}

// HandlerFunc 便于以函数适配 Handler。 | HandlerFunc makes it convenient to adapt Handlers with functions.
type HandlerFunc func(ctx context.Context, msg *Message) error

// Handle 实现 Handler。 | Handle implements Handler.
func (f HandlerFunc) Handle(ctx context.Context, msg *Message) error { return f(ctx, msg) }

// Producer 是消息生产者接口。 | Producer is the message producer interface.
type Producer interface {
	Send(ctx context.Context, msg *Message) error
	SendBatch(ctx context.Context, msgs []*Message) error
	Close() error
}

// Consumer 是消息消费者接口。 | Consumer is the message consumer interface.
type Consumer interface {
	Subscribe(ctx context.Context, topics []string, handler Handler) error
	Close() error
}

// Config 是 Kafka 客户端参数。 | Config contains Kafka client parameters.
type Config struct {
	Brokers        []string
	GroupID        string
	ClientID       string
	AutoCommit     bool
	CommitInterval time.Duration
	MaxRetries     int
}

// NewConfig 构造带默认值的配置。 | NewConfig constructs a configuration with default values.
func NewConfig(brokers []string, groupID string) Config {
	return Config{
		Brokers:        brokers,
		GroupID:        groupID,
		ClientID:       "platform",
		AutoCommit:     false,
		CommitInterval: time.Second,
		MaxRetries:     3,
	}
}

// Validate 校验必填参数。 | Validate checks required parameters.
func (c Config) Validate() error {
	if len(c.Brokers) == 0 {
		return errors.New("mqx: brokers 不能为空")
	}
	return nil
}

// IdempotentStore 是消费幂等存储抽象，对应 sys_idempotent 表。 | IdempotentStore is an abstraction of idempotent storage for consumption, corresponding to the sys_idempotent table.
type IdempotentStore interface {
	Exist(ctx context.Context, key string) (bool, error)
	Mark(ctx context.Context, key string, ttl time.Duration) error
}

// WrapIdempotent 包装 Handler，实现「先查后处理再标记」的幂等消费。 | WrapIdempotent wraps a Handler to implement idempotent consumption through "check first, process, then mark".
// 已处理过的消息直接返回 nil，避免业务重复执行。 | Messages that have already been processed return nil directly to avoid duplicate business execution.
func WrapIdempotent(store IdempotentStore, next Handler, ttl time.Duration) Handler {
	return HandlerFunc(func(ctx context.Context, msg *Message) error {
		if store == nil {
			return next.Handle(ctx, msg)
		}
		key := msg.Topic + ":" + string(msg.Key)
		exist, err := store.Exist(ctx, key)
		if err != nil {
			return err
		}
		if exist {
			return nil
		}
		if err := next.Handle(ctx, msg); err != nil {
			return err
		}
		return store.Mark(ctx, key, ttl)
	})
}
