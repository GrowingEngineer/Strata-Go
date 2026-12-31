// Command finance 启动 财务记账 服务：科目、期间、凭证、报销、发票、付款、预算与事件回写。 | Command finance starts the financial accounting service: accounts, periods, vouchers, reimbursements, invoices, payments, budgets, and event write-backs.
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

	"platform/app/finance/internal/finance"
	"platform/app/finance/internal/finance/httpapi"
	"platform/app/finance/internal/finance/repo"
	"platform/app/finance/internal/finance/service"
	"platform/pkg/config"
	"platform/pkg/dbx"
	"platform/pkg/idgen"
	"platform/pkg/otelx"

	_ "github.com/go-sql-driver/mysql"
)

// version 是服务版本，构建时可通过 -ldflags 注入。 | version is the service version, which can be injected at build time through -ldflags.
const version = "0.4.0"

// defaultPort 是服务默认端口，可被 FINANCE_HTTP_PORT 或 HTTP_PORT 覆盖。 | defaultPort is the service's default port and can be overridden by FINANCE_HTTP_PORT or HTTP_PORT.
const defaultPort = 8084

func main() {
	if err := run(); err != nil {
		slog.Error("服务退出", "service", finance.Name, "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	port := config.IntEnv("FINANCE_HTTP_PORT", config.IntEnv("HTTP_PORT", defaultPort))
	gatewayURL := config.StringEnv("GATEWAY_BASE_URL", service.DefaultGatewayBaseURL)
	procCodeExpense := config.StringEnv("WF_PROCESS_CODE_EXPENSE", "fin_expense")
	procCodePayment := config.StringEnv("WF_PROCESS_CODE_PAYMENT", "fin_payment")
	// 兜底轮询间隔（秒）：<=0 表示关闭轮询，仅用于「只验证 Kafka 回写」的场景。 | Fallback polling interval (seconds): <=0 means polling is disabled, only used in scenarios of 'Kafka backwrite verification only'.
	pollSeconds := config.IntEnv("FINANCE_POLL_INTERVAL_SECONDS", int(service.DefaultPollInterval/time.Second))
	// 审批通过后是否自动把预算冻结转已用。 | Whether to automatically convert frozen budget to used after approval.
	autoConsume := config.StringEnv("FINANCE_AUTO_CONSUME", "true") != "false"

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	shutdownOTel, err := otelx.Init(ctx, otelx.Config{
		ServiceName:    finance.Name,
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

	// 1) 数据库连接：DSN 由 DB_DSN 提供，指向 biz_finance 库。 | 1) Database connection: DSN provided by DB_DSN, pointing to biz_finance database.
	if cfg.DB.DSN == "" {
		return errors.New("finance: 缺少数据库连接串 DB_DSN")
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
		return errors.New("finance: 缺少 JWT_SECRET，无法校验访问令牌")
	}
	store := repo.New(database)
	svc, err := service.New(store, database, service.Options{
		GatewayBaseURL:  gatewayURL,
		ProcCodeExpense: procCodeExpense,
		ProcCodePayment: procCodePayment,
		TokenSecret:     cfg.JWT.Secret,
		TokenIssuer:     cfg.JWT.Issuer,
		PollInterval:    time.Duration(pollSeconds) * time.Second,
		RequestTimeout:  service.DefaultRequestTimeout,
		AutoConsume:     autoConsume,
	})
	if err != nil {
		return fmt.Errorf("初始化财务服务失败: %w", err)
	}

	// 后台轮询持有服务令牌（非 iam 会话），无法通过 gateway 的 Redis 会话校验， | Backend polling holds service tokens (non-IAM sessions), which cannot pass the gateway's Redis session verification,
	// 因此回写通道改走 workflow 内网直连。 | Therefore, the write-back channel is changed to a direct connection within the workflow intranet.
	svc.SetWorkflowDirect(config.StringEnv("WORKFLOW_DIRECT_URL", service.DefaultWorkflowDirectURL),
		service.DefaultRequestTimeout)

	// 4) 审批结果回写：Kafka 事件消费 + 兜底轮询双通道。 | 4) Approval result update: Kafka event consumption, fallback polling dual-channel.
	consumers := make([]func(), 0, 1)
	brokers := splitBrokers(config.StringEnv("KAFKA_BROKERS", ""))
	if len(brokers) == 0 {
		slog.Info("未启用事件消费", "reason", "KAFKA_BROKERS 未配置", "fallback", "定时轮询")
	} else {
		closeConsumer, cerr := svc.RunEventConsumer(ctx, brokers, service.DefaultConsumerGroup,
			service.TopicProcessFinished, repo.NewIdempotent(database), slog.Default())
		if cerr != nil {
			slog.Warn("事件消费启动失败，仅使用兜底轮询", "err", cerr)
		} else {
			consumers = append(consumers, closeConsumer)
		}
	}
	if pollSeconds > 0 {
		go svc.RunStatusPoller(ctx, time.Duration(pollSeconds)*time.Second, slog.Default())
	} else {
		slog.Warn("兜底轮询已关闭", "reason", "FINANCE_POLL_INTERVAL_SECONDS <= 0")
	}

	bizHandler := httpapi.New(svc)
	tracer := otelx.Tracer(finance.Name)
	startedAt := time.Now()
	var requests atomic.Int64

	mux := http.NewServeMux()
	mux.Handle("/", bizHandler.Routes())
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_, _ = fmt.Fprintf(w, "# HELP platform_http_requests_total 累计接收请求数\n")
		_, _ = fmt.Fprintf(w, "# TYPE platform_http_requests_total counter\n")
		_, _ = fmt.Fprintf(w, "platform_http_requests_total{service=%q} %d\n", finance.Name, requests.Load())
		_, _ = fmt.Fprintf(w, "# HELP platform_uptime_seconds 进程运行时长（秒）\n")
		_, _ = fmt.Fprintf(w, "# TYPE platform_uptime_seconds gauge\n")
		_, _ = fmt.Fprintf(w, "platform_uptime_seconds{service=%q} %d\n", finance.Name, int64(time.Since(startedAt).Seconds()))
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
		slog.Info("服务启动", "service", finance.Name, "version", version, "addr", srv.Addr, "env", cfg.Env,
			"gateway", gatewayURL, "proc_expense", procCodeExpense, "proc_payment", procCodePayment,
			"auto_consume", autoConsume)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		slog.Info("收到退出信号，开始优雅关闭", "service", finance.Name)
	case serveErr := <-errCh:
		if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			return serveErr
		}
	}

	for _, closeFn := range consumers {
		closeFn()
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.HTTP.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("关闭 HTTP 服务失败: %w", err)
	}
	slog.Info("服务已退出", "service", finance.Name)
	return nil
}

// splitBrokers 解析逗号分隔的 Kafka broker 列表，过滤空项。 | splitBrokers parses a comma-separated list of Kafka brokers, filtering empty items.
func splitBrokers(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	brokers := make([]string, 0, len(parts))
	for _, part := range parts {
		if b := strings.TrimSpace(part); b != "" {
			brokers = append(brokers, b)
		}
	}
	return brokers
}
