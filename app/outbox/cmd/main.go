// Command outboxd 是可独立运行的 sys_outbox 投递器：支持 Kafka 与 dry-run 两种模式。 | Command outboxd is an independently runnable sys_outbox dispatcher: supports Kafka and dry-run modes.
// 运行示例： | Run example:
//
//	OUTBOX_DB_DSN='platform:Platform@2026@tcp(127.0.0.1:3306)/platform_wf?charset=utf8mb4&parseTime=true&loc=Local' \
//	OUTBOX_MODE=dry-run OUTBOX_INTERVAL=2s ./bin/outboxd
package main

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	_ "github.com/go-sql-driver/mysql"

	"platform/app/outbox/internal/outboxd"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(log)

	if err := run(log); err != nil {
		log.Error("outboxd 退出", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	dsn := strings.TrimSpace(os.Getenv("OUTBOX_DB_DSN"))
	if dsn == "" {
		dsn = strings.TrimSpace(os.Getenv("DB_DSN"))
	}
	if dsn == "" {
		return errors.New("outboxd: 缺少 OUTBOX_DB_DSN 或 DB_DSN 环境变量，代码内无默认值")
	}

	mode := strings.ToLower(strings.TrimSpace(os.Getenv("OUTBOX_MODE")))
	if mode == "" {
		mode = "dry-run"
	}
	if mode != "dry-run" && mode != "kafka" {
		return errors.New("outboxd: OUTBOX_MODE 只支持 dry-run 或 kafka")
	}

	interval := parseDuration(os.Getenv("OUTBOX_INTERVAL"), outboxd.DefaultInterval)
	batchSize := parseInt(os.Getenv("OUTBOX_BATCH_SIZE"), outboxd.DefaultBatchSize)
	once := strings.EqualFold(strings.TrimSpace(os.Getenv("OUTBOX_ONCE")), "true")

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(2)
	db.SetConnMaxLifetime(30 * time.Minute)

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		return err
	}

	var publisher outboxd.Publisher
	if mode == "kafka" {
		brokers := splitAndTrim(os.Getenv("KAFKA_BROKERS"))
		if len(brokers) == 0 {
			return errors.New("outboxd: kafka 模式需要 KAFKA_BROKERS，例如 127.0.0.1:9092")
		}
		publisher = outboxd.NewKafkaPublisher(brokers, parseDuration(os.Getenv("KAFKA_WRITE_TIMEOUT"), 10*time.Second))
	} else {
		publisher = outboxd.NewDryRunPublisher(log)
	}
	defer func() { _ = publisher.Close() }()

	dispatcher := outboxd.NewDispatcher(outboxd.NewStore(db), publisher, batchSize, interval).WithLogger(log)
	if once {
		sent, err := dispatcher.DispatchOnce(ctx)
		if err != nil {
			return err
		}
		log.Info("outboxd 单次投递完成", "mode", mode, "sent", sent)
		return nil
	}
	log.Info("outboxd 启动", "mode", mode, "interval", interval.String(), "batch_size", batchSize)
	return dispatcher.Run(ctx)
}

// parseDuration 解析时长，非法或为空时回落默认值。 | parseDuration Parse duration, fallback to default value if invalid or empty.
func parseDuration(raw string, def time.Duration) time.Duration {
	value := strings.TrimSpace(raw)
	if value == "" {
		return def
	}
	parsed, err := time.ParseDuration(value)
	if err != nil || parsed <= 0 {
		return def
	}
	return parsed
}

// parseInt 解析整数，非法或为空时回落默认值。 | parseInt parses an integer, and falls back to a default value if it is invalid or empty.
func parseInt(raw string, def int) int {
	value := strings.TrimSpace(raw)
	if value == "" {
		return def
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed <= 0 {
		return def
	}
	return parsed
}

// splitAndTrim 按逗号切分并去除空项。 | splitAndTrim Split by comma and remove empty items.
func splitAndTrim(raw string) []string {
	parts := strings.Split(raw, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		item := strings.TrimSpace(part)
		if item != "" {
			result = append(result, item)
		}
	}
	return result
}
