package mqx

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/segmentio/kafka-go"
)

// ErrConsumerClosed 表示消费者已关闭。 | ErrConsumerClosed indicates that the consumer has been closed.
var ErrConsumerClosed = errors.New("mqx: 消费者已关闭")

// NewConsumer 依据配置创建 kafka-go 消费者。 | NewConsumer creates a kafka-go consumer based on the configuration.
// 未配置 brokers 时返回错误，由调用方决定是否降级为「不启用事件消费」。 | Returns an error when brokers are not configured, and it is up to the caller to decide whether to degrade to 'event consumption disabled'.
func NewConsumer(cfg Config) (Consumer, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if cfg.GroupID == "" {
		return nil, errors.New("mqx: groupID 不能为空")
	}
	return &kafkaConsumer{cfg: cfg}, nil
}

// kafkaConsumer 是基于 kafka-go Reader 的消费者实现。 | kafkaConsumer is a consumer implementation based on kafka-go Reader.
// 采用手动提交位点：Handler 成功返回后才提交，失败则重投。 | Using manual submission of sites: submit only after the Handler successfully returns; if it fails, retry.
type kafkaConsumer struct {
	cfg    Config
	reader *kafka.Reader
	closed bool
}

// Subscribe 阻塞消费指定 topic 集合，直到 ctx 结束或消费者被关闭。 | Subscribe blocks consumption of the specified topic collection until the context ends or the consumer is closed.
func (c *kafkaConsumer) Subscribe(ctx context.Context, topics []string, handler Handler) error {
	if len(topics) == 0 {
		return errors.New("mqx: topics 不能为空")
	}
	if handler == nil {
		return errors.New("mqx: handler 不能为空")
	}
	if c.closed {
		return ErrConsumerClosed
	}
	// 必须先确保 topic 存在再建 Reader：消费组在 topic 尚未创建时加入， | You must first ensure that the topic exists before creating a Reader: a consumer group joins before the topic is created,
	// 会以空分区分配进入 Stable 状态且不会自动重新加入，之后投递到该 topic | It will enter Stable state with empty partition allocation and will not automatically rejoin, then deliver to this topic.
	// 的消息将永远收不到（表现为「有事件但下游无任何消费日志」）。 | The messages will never be received (manifested as "there are events but no consumption logs downstream").
	ensureTopics(ctx, c.cfg.Brokers, topics)
	if c.reader == nil {
		c.reader = kafka.NewReader(kafka.ReaderConfig{
			Brokers:        c.cfg.Brokers,
			GroupID:        c.cfg.GroupID,
			GroupTopics:    topics,
			MinBytes:       1,
			MaxBytes:       10 << 20,
			MaxWait:        500 * time.Millisecond,
			CommitInterval: 0, // 手动提交，保证业务成功后再提交位点 | Submit manually, ensure the business succeeds before submitting the position
			StartOffset:    kafka.FirstOffset,
			ErrorLogger: kafka.LoggerFunc(func(format string, args ...any) {
				slog.Warn("kafka 客户端错误", "detail", fmt.Sprintf(format, args...))
			}),
		})
	}

	for {
		msg, err := c.reader.FetchMessage(ctx)
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || c.closed {
				return nil
			}
			return fmt.Errorf("mqx: 拉取消息失败: %w", err)
		}
		out := &Message{
			Topic:     msg.Topic,
			Key:       msg.Key,
			Value:     msg.Value,
			Headers:   headersToMap(msg.Headers),
			Partition: int32(msg.Partition),
			Offset:    msg.Offset,
			Timestamp: msg.Time,
		}
		if handleErr := handler.Handle(ctx, out); handleErr != nil {
			// 不提交位点，交由 kafka 重投；退避避免同一分区空转。 | Do not submit the offset; let Kafka retry; back off to avoid idle spinning on the same partition.
			slog.Error("消息处理失败，稍后重试", "topic", msg.Topic, "partition", msg.Partition, "offset", msg.Offset, "err", handleErr)
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(500 * time.Millisecond):
			}
			continue
		}
		if commitErr := c.reader.CommitMessages(ctx, msg); commitErr != nil {
			if errors.Is(commitErr, context.Canceled) {
				return nil
			}
			return fmt.Errorf("mqx: 提交位点失败: %w", commitErr)
		}
	}
}

// ensureTopics 在订阅前显式创建 topic，已存在时视为成功。 | ensureTopics explicitly creates topics before subscribing; if the topic exists, it is considered successful.
// 建 topic 失败只告警不阻断：broker 若开启自动建 topic，后续投递仍可创建。 | Topic creation failure only triggers a warning without blocking: if the broker has automatic topic creation enabled, subsequent deliveries can still create it.
func ensureTopics(ctx context.Context, brokers, topics []string) {
	if len(brokers) == 0 {
		return
	}
	configs := make([]kafka.TopicConfig, 0, len(topics))
	for _, topic := range topics {
		topic = strings.TrimSpace(topic)
		if topic == "" {
			continue
		}
		// NumPartitions / ReplicationFactor 传 -1 表示沿用 broker 端默认值， | Passing -1 for NumPartitions / ReplicationFactor indicates using the broker-side default value,
		// 避免把分区数与副本数写死，导致多副本集群里建出单副本 topic。 | Avoid hardcoding the number of partitions and replicas, which could result in creating a single-replica topic in a multi-replica cluster.
		configs = append(configs, kafka.TopicConfig{
			Topic:             topic,
			NumPartitions:     -1,
			ReplicationFactor: -1,
		})
	}
	if len(configs) == 0 {
		return
	}
	var lastErr error
	for _, broker := range brokers {
		conn, err := kafka.DialContext(ctx, "tcp", broker)
		if err != nil {
			lastErr = err
			continue
		}
		err = conn.CreateTopics(configs...)
		_ = conn.Close()
		if err == nil || errors.Is(err, kafka.TopicAlreadyExists) {
			return
		}
		lastErr = err
	}
	slog.Warn("mqx: 订阅前创建 topic 失败，继续尝试消费",
		"topics", strings.Join(topics, ","), "err", lastErr)
}

// Close 关闭底层 reader，可重复调用。 | Close closes the underlying reader and can be called multiple times.
func (c *kafkaConsumer) Close() error {
	if c.closed {
		return nil
	}
	c.closed = true
	if c.reader == nil {
		return nil
	}
	return c.reader.Close()
}

// headersToMap 把 kafka header 转为 map，同名 header 后者覆盖。 | headersToMap Convert Kafka headers to a map, for headers with the same name the latter overwrites the former.
func headersToMap(headers []kafka.Header) map[string]string {
	if len(headers) == 0 {
		return nil
	}
	out := make(map[string]string, len(headers))
	for _, h := range headers {
		out[h.Key] = string(h.Value)
	}
	return out
}
