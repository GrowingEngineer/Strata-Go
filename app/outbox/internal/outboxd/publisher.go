package outboxd

import (
	"context"
	"log/slog"
	"time"

	"github.com/segmentio/kafka-go"
)

// DryRunPublisher 是 dry-run 投递器：只打印将要投递的消息，不连接 Kafka。 | DryRunPublisher is a dry-run publisher: it only prints the messages that are about to be published, without connecting to Kafka.
type DryRunPublisher struct {
	log *slog.Logger
}

// NewDryRunPublisher 创建 dry-run 投递器。 | NewDryRunPublisher Create dry-run dispatcher.
func NewDryRunPublisher(log *slog.Logger) *DryRunPublisher {
	if log == nil {
		log = slog.Default()
	}
	return &DryRunPublisher{log: log}
}

// Name 返回投递器名称。 | Name returns the name of the dispatcher.
func (p *DryRunPublisher) Name() string { return "dry-run" }

// Publish 打印事件内容。 | Publish Print event content.
func (p *DryRunPublisher) Publish(_ context.Context, record *Record) error {
	p.log.Info("outbox dry-run 投递",
		"id", record.ID, "event_id", record.EventID, "topic", record.Topic,
		"event_type", record.EventType, "retry_count", record.RetryCount, "payload", string(record.Payload))
	return nil
}

// Close 实现 Publisher，dry-run 无需释放资源。 | Close implements Publisher; dry-run does not require releasing resources.
func (p *DryRunPublisher) Close() error { return nil }

// KafkaPublisher 通过 kafka-go 写入 Kafka，按事件 topic 动态选目标。 | KafkaPublisher Write to Kafka via kafka-go, dynamically select target by event topic.
type KafkaPublisher struct {
	brokers []string
	timeout time.Duration
	writers map[string]*kafka.Writer
}

// NewKafkaPublisher 创建 Kafka 投递器。 | NewKafkaPublisher creates a Kafka publisher.
func NewKafkaPublisher(brokers []string, timeout time.Duration) *KafkaPublisher {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &KafkaPublisher{brokers: brokers, timeout: timeout, writers: make(map[string]*kafka.Writer)}
}

// Name 返回投递器名称。 | Name returns the name of the dispatcher.
func (p *KafkaPublisher) Name() string { return "kafka" }

// Publish 把事件写入对应 topic，消息 key 使用 event_id 保证同事件分区有序。 | Publish Write the event to the corresponding topic; message key uses event_id to ensure ordering within the same event partition.
func (p *KafkaPublisher) Publish(ctx context.Context, record *Record) error {
	writer, ok := p.writers[record.Topic]
	if !ok {
		writer = &kafka.Writer{
			Addr:         kafka.TCP(p.brokers...),
			Topic:        record.Topic,
			Balancer:     &kafka.Hash{},
			RequiredAcks: kafka.RequireAll,
			BatchTimeout: 50 * time.Millisecond,
			// 首次投递时允许自动创建 topic，避免因 topic 未预建导致事件堆积。 | Automatic topic creation is allowed during the first delivery to prevent event accumulation due to the topic not being pre-created.
			AllowAutoTopicCreation: true,
		}
		p.writers[record.Topic] = writer
	}
	msg := kafka.Message{
		Key:   []byte(record.EventID),
		Value: record.Payload,
		Headers: []kafka.Header{
			{Key: "event_id", Value: []byte(record.EventID)},
			{Key: "event_type", Value: []byte(record.EventType)},
		},
	}
	writeCtx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()
	return writer.WriteMessages(writeCtx, msg)
}

// Close 关闭全部 writer。 | Close Close all writers.
func (p *KafkaPublisher) Close() error {
	var firstErr error
	for _, writer := range p.writers {
		if err := writer.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
