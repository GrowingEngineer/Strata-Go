// Command notify 启动 通知中心 服务：模板、站内消息、发送日志与流程事件消费。 | Command notify starts the Notification Center service: templates, internal messages, sending logs, and process event consumption.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"platform/app/notify/internal/notify"
	"platform/app/notify/internal/notify/channel"
	"platform/app/notify/internal/notify/httpapi"
	"platform/app/notify/internal/notify/repo"
	"platform/app/notify/internal/notify/service"
	"platform/pkg/config"
	"platform/pkg/dbx"
	"platform/pkg/idgen"
	"platform/pkg/otelx"

	_ "github.com/go-sql-driver/mysql"
)

// version 是服务版本，构建时可通过 -ldflags 注入。 | version is the service version, which can be injected at build time through -ldflags.
const version = "0.3.0"

// defaultPort 是服务默认端口，可被 NOTIFY_HTTP_PORT 或 HTTP_PORT 覆盖。 | defaultPort is the service's default port and can be overridden by NOTIFY_HTTP_PORT or HTTP_PORT.
const defaultPort = 8086

// defaultTokenTTL 是验签用默认令牌有效期。 | defaultTokenTTL is the default token validity period for signature verification.
const defaultTokenTTL = 2 * time.Hour

func main() {
	if err := run(); err != nil {
		slog.Error("服务退出", "service", notify.Name, "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	port := config.IntEnv("NOTIFY_HTTP_PORT", config.IntEnv("HTTP_PORT", defaultPort))

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	shutdownOTel, err := otelx.Init(ctx, otelx.Config{
		ServiceName:    notify.Name,
		ServiceVersion: version,
		Env:            cfg.Env,
		Endpoint:       cfg.OTel.Endpoint,
		Enabled:        cfg.OTel.Enabled,
		SampleRatio:    cfg.OTel.SampleRatio,
	})
	if err != nil {
		return err
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := shutdownOTel(shutdownCtx); err != nil {
			slog.Warn("关闭 OpenTelemetry 失败", "err", err)
		}
	}()

	// 1) 数据库连接：DSN 由 DB_DSN 提供，指向 platform_notify 库。 | 1) Database connection: DSN provided by DB_DSN, points to the platform_notify database.
	if cfg.DB.DSN == "" {
		return errors.New("notify: 缺少数据库连接串 DB_DSN")
	}
	database, err := dbx.Open(dbx.Options{
		Driver:          cfg.DB.Driver,
		DSN:             cfg.DB.DSN,
		MaxOpenConns:    cfg.DB.MaxOpenConns,
		MaxIdleConns:    cfg.DB.MaxIdleConns,
		ConnMaxLifetime: cfg.DB.ConnMaxLifetime,
	})
	if err != nil {
		return fmt.Errorf("打开数据库连接失败: %w", err)
	}
	defer func() {
		if err := database.Close(); err != nil {
			slog.Warn("关闭数据库连接失败", "err", err)
		}
	}()
	pingCtx, cancelPing := context.WithTimeout(ctx, 5*time.Second)
	defer cancelPing()
	if err := dbx.Ping(pingCtx, database); err != nil {
		return fmt.Errorf("数据库连通性检查失败: %w", err)
	}

	// 2) 雪花主键生成器。 | 2) Snowflake primary key generator.
	if _, err := idgen.Default(); err != nil {
		return fmt.Errorf("初始化 ID 生成器失败: %w", err)
	}

	// 3) 服务装配：仓储 → 应用服务 → HTTP 接入层。 | 3) Service assembly: repository → application service → HTTP access layer.
	if cfg.JWT.Secret == "" {
		return errors.New("notify: 缺少 JWT_SECRET，无法校验访问令牌")
	}
	tokenTTL := cfg.JWT.AccessTTL
	if tokenTTL <= 0 {
		tokenTTL = defaultTokenTTL
	}
	store := repo.New(database)
	// 3.1) 外部通道注册表：EMAIL/SMS/WEBHOOK 未配置凭据时自动处于未启用状态， | 3.1) External channel registry: EMAIL/SMS/WEBHOOK is automatically disabled when credentials are not configured,
	// 消息保持待发，不会伪造投递成功。 | Messages remain pending and will not falsely indicate successful delivery.
	channels := channel.FromEnv()
	for _, st := range channels.Statuses() {
		if st.Enabled {
			slog.Info("通知通道已启用", "channel", st.Channel)
		} else {
			slog.Warn("通知通道未启用，该渠道消息将保持待发", "channel", st.Channel, "reason", st.Reason)
		}
	}
	svc, err := service.New(service.Options{
		TokenIssuer:          cfg.JWT.Issuer,
		TokenSecret:          cfg.JWT.Secret,
		TokenTTL:             tokenTTL,
		EventDefaultReceiver: int64(config.IntEnv("NOTIFY_EVENT_DEFAULT_RECEIVER", int(service.DefaultEventReceiver))),
		Channels:             channels,
	}, store)
	if err != nil {
		return fmt.Errorf("初始化通知服务失败: %w", err)
	}

	// 3.2) 外部通道发送任务：消费待发消息、调用通道适配器并回写 send_status。 | 3.2) External channel sending task: consume pending messages, call the channel adapter, and write back send_status.
	var stopDispatcher func()
	if config.BoolEnv("NOTIFY_DISPATCH_ENABLED", true) {
		dispatcher, err := service.NewDispatcher(store, channels, service.DispatcherOptions{
			Interval:  time.Duration(config.IntEnv("NOTIFY_DISPATCH_INTERVAL_SECONDS", int(service.DefaultDispatchInterval/time.Second))) * time.Second,
			BatchSize: config.IntEnv("NOTIFY_DISPATCH_BATCH_SIZE", service.DefaultDispatchBatch),
			MaxRetry:  config.IntEnv("NOTIFY_DISPATCH_MAX_RETRY", service.DefaultDispatchMaxRetry),
			Logger:    slog.Default(),
		})
		if err != nil {
			slog.Error("发送任务启动失败，服务继续提供 HTTP 接口", "err", err)
		} else {
			dispatchCtx, cancelDispatch := context.WithCancel(ctx)
			done := make(chan struct{})
			go func() {
				defer close(done)
				dispatcher.Run(dispatchCtx)
			}()
			stopDispatcher = func() {
				cancelDispatch()
				<-done
			}
			slog.Info("发送任务已启动", "interval", dispatcher.Interval().String(),
				"batch", config.IntEnv("NOTIFY_DISPATCH_BATCH_SIZE", service.DefaultDispatchBatch),
				"max_retry", config.IntEnv("NOTIFY_DISPATCH_MAX_RETRY", service.DefaultDispatchMaxRetry))
		}
	} else {
		slog.Warn("发送任务未启用", "reason", "NOTIFY_DISPATCH_ENABLED 为 false")
	}
	if stopDispatcher != nil {
		defer stopDispatcher()
	}

	// 4) 流程终态事件消费：未配置 KAFKA_BROKERS 时跳过且不阻断启动。 | 4) Consumption of process terminal events: skipped if KAFKA_BROKERS is not configured, without blocking startup.
	var stopConsumer func()
	brokers := cfg.Kafka.Brokers
	if len(brokers) == 0 {
		slog.Warn("未启用事件消费", "reason", "KAFKA_BROKERS 未配置",
			"topic", service.TopicProcessFinished)
	} else {
		groupID := cfg.Kafka.GroupID
		if groupID == "" {
			groupID = service.DefaultConsumerGroup
		}
		stopFn, err := svc.RunEventConsumer(ctx, brokers, groupID, service.TopicProcessFinished,
			repo.NewIdempotent(database), slog.Default())
		if err != nil {
			// 消费能力不可用不应阻断 HTTP 服务对外提供接口。 | The unavailability of purchasing power should not block the HTTP service from providing external interfaces.
			slog.Error("事件消费启动失败，服务继续提供 HTTP 接口", "err", err,
				"brokers", strings.Join(brokers, ","))
		} else {
			stopConsumer = stopFn
		}
	}
	if stopConsumer != nil {
		defer stopConsumer()
	}

	// 4.2) 待办创建事件消费：与终态事件分属不同消费组，避免分区被抢占。 | 4.2) To-do creation event consumption: It belongs to a different consumer group from the terminal event to avoid partition preemption.
	var stopTaskConsumer func()
	taskTopic := config.StringEnv("NOTIFY_TASK_TOPIC", service.TopicTaskCreated)
	taskGroup := config.StringEnv("NOTIFY_TASK_GROUP", service.DefaultTaskConsumerGroup)
	if len(brokers) == 0 {
		slog.Warn("未启用待办事件消费", "reason", "KAFKA_BROKERS 未配置", "topic", taskTopic)
	} else {
		stopTaskFn, err := svc.RunTaskCreatedConsumer(ctx, brokers, taskGroup, taskTopic,
			repo.NewIdempotent(database), slog.Default())
		if err != nil {
			slog.Error("待办事件消费启动失败，服务继续提供 HTTP 接口", "err", err,
				"brokers", strings.Join(brokers, ","), "group", taskGroup, "topic", taskTopic)
		} else {
			stopTaskConsumer = stopTaskFn
		}
	}
	if stopTaskConsumer != nil {
		defer stopTaskConsumer()
	}

	bizHandler := httpapi.New(svc)
	tracer := otelx.Tracer(notify.Name)
	startedAt := time.Now()
	var requests atomic.Int64

	mux := http.NewServeMux()
	mux.Handle("/", bizHandler.Routes())
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_, _ = fmt.Fprintf(w, "# HELP platform_http_requests_total 累计接收请求数\n")
		_, _ = fmt.Fprintf(w, "# TYPE platform_http_requests_total counter\n")
		_, _ = fmt.Fprintf(w, "platform_http_requests_total{service=%q} %d\n", notify.Name, requests.Load())
		_, _ = fmt.Fprintf(w, "# HELP platform_uptime_seconds 进程运行时长（秒）\n")
		_, _ = fmt.Fprintf(w, "# TYPE platform_uptime_seconds gauge\n")
		_, _ = fmt.Fprintf(w, "platform_uptime_seconds{service=%q} %d\n", notify.Name, int64(time.Since(startedAt).Seconds()))
	})

	srv := &http.Server{
		Addr: fmt.Sprintf(":%d", port),
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, span := tracer.Start(r.Context(), r.Method+" "+r.URL.Path)
			defer span.End()
			mux.ServeHTTP(w, r)
		}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       cfg.HTTP.ReadTimeout,
		WriteTimeout:      cfg.HTTP.WriteTimeout,
		IdleTimeout:       cfg.HTTP.IdleTimeout,
	}

	errCh := make(chan error, 1)
	go func() {
		slog.Info("服务启动", "service", notify.Name, "version", version, "addr", srv.Addr, "env", cfg.Env)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		slog.Info("收到退出信号，开始优雅关闭", "service", notify.Name)
	case serveErr := <-errCh:
		if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			return serveErr
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.HTTP.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("关闭 HTTP 服务失败: %w", err)
	}
	slog.Info("服务已退出", "service", notify.Name)
	return nil
}
