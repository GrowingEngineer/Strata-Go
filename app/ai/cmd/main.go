// Command ai 启动 AI Agent 服务：MCP 工具网关、个人访问令牌、待确认写操作与工作流 AI 任务执行。 | Command ai starts the AI Agent service: MCP tool gateway, personal access tokens, pending write confirmations and workflow AI task execution.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/redis/go-redis/v9"

	"strata/app/ai/internal/ai"
	"strata/app/ai/internal/ai/httpapi"
	"strata/app/ai/internal/ai/repo"
	"strata/app/ai/internal/ai/service"
	"strata/pkg/config"
	"strata/pkg/dbx"
	"strata/pkg/idgen"
	"strata/pkg/otelx"
)

// version 是服务版本，构建时可通过 -ldflags 注入。 | version is the service version, which can be injected at build time through -ldflags.
const version = "0.1.0"

// defaultPort 是服务默认端口，可被 AI_HTTP_PORT 或 HTTP_PORT 覆盖。 | defaultPort is the default service port, overridable by AI_HTTP_PORT or HTTP_PORT.
const defaultPort = 8091

func main() {
	if err := run(); err != nil {
		slog.Error("服务退出", "service", ai.Name, "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	port := config.IntEnv("AI_HTTP_PORT", config.IntEnv("HTTP_PORT", defaultPort))

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	shutdownOTel, err := otelx.Init(ctx, otelx.Config{
		ServiceName:    ai.Name,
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

	// 1) 数据库连接：DSN 由 DB_DSN 提供，指向 strata_ai 库。 | 1) Database connection: DSN is provided by DB_DSN, pointing to the strata_ai database.
	if cfg.DB.DSN == "" {
		return errors.New("ai: 缺少数据库连接串 DB_DSN")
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

	// 3) Redis 客户端（配额计数，未配置时降级为不限额）。 | 3) Redis client (quota counters, degrades to unlimited when not configured).
	var rdb *redis.Client
	if cfg.Redis.Addr != "" {
		rdb = redis.NewClient(&redis.Options{
			Addr:     cfg.Redis.Addr,
			Password: cfg.Redis.Password,
			DB:       cfg.Redis.DB,
		})
		redisCtx, cancelRedis := context.WithTimeout(ctx, 3*time.Second)
		if err := rdb.Ping(redisCtx).Err(); err != nil {
			slog.Warn("ai: Redis 连通性检查失败，配额计数将降级放行", "err", err)
		}
		cancelRedis()
		defer func() {
			if err := rdb.Close(); err != nil {
				slog.Warn("关闭 Redis 连接失败", "err", err)
			}
		}()
	}

	// 4) 服务装配：仓储 → 业务服务 → HTTP 接入层。 | 4) Assembly: repository → service → HTTP layer.
	store := repo.New(database)
	if cfg.JWT.Secret == "" {
		return errors.New("ai: 缺少 JWT_SECRET，无法签发委派令牌")
	}
	svc, err := service.New(service.Options{
		TokenIssuer:           cfg.JWT.Issuer,
		TokenSecret:           cfg.JWT.Secret,
		GatewayBaseURL:        config.StringEnv("GATEWAY_BASE_URL", "http://gateway:8080"),
		IAMBaseURL:            config.StringEnv("IAM_BASE_URL", "http://iam:8081"),
		WorkflowBaseURL:       config.StringEnv("WORKFLOW_BASE_URL", "http://workflow:8082"),
		InternalToken:         config.StringEnv("INTERNAL_API_TOKEN", ""),
		WebBaseURL:            config.StringEnv("AI_WEB_BASE_URL", "http://localhost:5173"),
		ToolResultMaxBytes:    config.IntEnv("AI_TOOL_RESULT_MAX_BYTES", 32768),
		PendingActionTTL:      time.Duration(config.IntEnv("AI_PENDING_ACTION_TTL_SECONDS", 900)) * time.Second,
		MaxToolCallsPerMinute: config.IntEnv("AI_TOOL_CALLS_PER_MINUTE", 30),
		MaxTokensPerDay:       config.IntEnv("AI_LLM_TOKENS_PER_DAY", 200000),
		ConfirmTimeout:        time.Duration(config.IntEnv("AI_CONFIRM_TIMEOUT_MS", 30000)) * time.Millisecond,
		SweepInterval:         time.Duration(config.IntEnv("AI_SWEEP_INTERVAL_SECONDS", 30)) * time.Second,
		VLLM: service.VLLMOptions{
			BaseURL:       config.StringEnv("AI_VLLM_BASE_URL", ""),
			Model:         config.StringEnv("AI_VLLM_MODEL", ""),
			APIKey:        config.StringEnv("AI_VLLM_API_KEY", ""),
			Timeout:       time.Duration(config.IntEnv("AI_VLLM_TIMEOUT_MS", 30000)) * time.Millisecond,
			MaxTokens:     config.IntEnv("AI_MAX_TOKENS", 1024),
			AllowedModels: config.CSVEnv("AI_VLLM_ALLOWED_MODELS", nil),
		},
	}, store, rdb)
	if err != nil {
		return fmt.Errorf("初始化 AI 服务失败: %w", err)
	}

	// 5) 后台任务：过期待确认动作扫描 + 工作流 AI 任务 Kafka 消费。 | 5) Background jobs: overdue pending action sweep + workflow AI task Kafka consumption.
	svc.StartSweeper(ctx)
	if len(cfg.Kafka.Brokers) > 0 {
		groupID := config.StringEnv("KAFKA_GROUP_ID", service.DefaultWorkflowConsumerGroup)
		stopConsumer, cerr := svc.RunWorkflowConsumer(ctx, cfg.Kafka.Brokers, groupID, repo.NewIdempotent(database), slog.Default())
		if cerr != nil {
			slog.Warn("ai: 启动工作流 AI 任务消费失败，工作流 AI 节点将依赖超时兜底", "err", cerr)
		} else {
			defer stopConsumer()
		}
	} else {
		slog.Warn("ai: KAFKA_BROKERS 未配置，工作流 AI 任务消费未启用")
	}

	bizHandler := httpapi.New(svc)
	tracer := otelx.Tracer(ai.Name)
	startedAt := time.Now()
	var requests atomic.Int64

	mux := http.NewServeMux()
	mux.Handle("/", bizHandler.Routes())
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_, _ = fmt.Fprintf(w, "# HELP strata_http_requests_total 累计接收请求数\n")
		_, _ = fmt.Fprintf(w, "# TYPE strata_http_requests_total counter\n")
		_, _ = fmt.Fprintf(w, "strata_http_requests_total{service=%q} %d\n", ai.Name, requests.Load())
		_, _ = fmt.Fprintf(w, "# HELP strata_uptime_seconds 进程运行时长（秒）\n")
		_, _ = fmt.Fprintf(w, "# TYPE strata_uptime_seconds gauge\n")
		_, _ = fmt.Fprintf(w, "strata_uptime_seconds{service=%q} %d\n", ai.Name, int64(time.Since(startedAt).Seconds()))
	})

	// MCP 调用与 R1 确认执行可能耗时 30 秒以上，读写超时至少保留 45 秒。 | MCP calls and R1 confirmation may take 30+ seconds, so keep read/write timeouts at least 45s.
	readTimeout := cfg.HTTP.ReadTimeout
	if readTimeout < 45*time.Second {
		readTimeout = 45 * time.Second
	}
	writeTimeout := cfg.HTTP.WriteTimeout
	if writeTimeout < 45*time.Second {
		writeTimeout = 45 * time.Second
	}
	srv := &http.Server{
		Addr: fmt.Sprintf(":%d", port),
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, span := tracer.Start(r.Context(), r.Method+" "+r.URL.Path)
			defer span.End()
			mux.ServeHTTP(w, r)
		}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       cfg.HTTP.IdleTimeout,
	}

	errCh := make(chan error, 1)
	go func() {
		slog.Info("服务启动", "service", ai.Name, "version", version, "addr", srv.Addr, "env", cfg.Env)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		slog.Info("收到退出信号，开始优雅关闭", "service", ai.Name)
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
	slog.Info("服务已退出", "service", ai.Name)
	return nil
}
