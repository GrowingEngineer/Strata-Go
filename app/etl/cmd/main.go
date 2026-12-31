// Command etl 启动 ETL 服务：按增量水位从业务库只读抽取数据， | Command etl starts ETL service: Extract data from the business library by incremental water level for read-only extraction,
// 幂等写入 ClickHouse 明细表，并重算 DAY / MONTH 预聚合。 | Idempotently write to the ClickHouse detail table and recalculate DAY / MONTH pre-aggregations.
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"

	"platform/app/etl/internal/etl"
	"platform/app/etl/internal/etl/httpapi"
	"platform/app/etl/internal/etl/repo"
	"platform/app/etl/internal/etl/service"
	"platform/pkg/config"
	"platform/pkg/dbx"
	"platform/pkg/idgen"
	"platform/pkg/otelx"

	_ "github.com/go-sql-driver/mysql"
)

// version 是服务版本，构建时可通过 -ldflags 注入。 | version is the service version, which can be injected at build time through -ldflags.
const version = "0.6.0"

// defaultPort 是服务默认端口，可被 ETL_HTTP_PORT 或 HTTP_PORT 覆盖。 | defaultPort is the default service port, which can be overridden by ETL_HTTP_PORT or HTTP_PORT.
const defaultPort = 8089

func main() {
	if err := run(); err != nil {
		slog.Error("服务退出", "service", etl.Name, "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	port := config.IntEnv("ETL_HTTP_PORT", config.IntEnv("HTTP_PORT", defaultPort))
	clickhouseDSN := config.StringEnv("CLICKHOUSE_DSN", repo.DefaultClickHouseDSN)
	interval := config.IntEnv("ETL_INTERVAL_SECONDS", 60)
	bootstrapTenant := int64(config.IntEnv("ETL_BOOTSTRAP_TENANT_ID", 1))

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	shutdownOTel, err := otelx.Init(ctx, otelx.Config{
		ServiceName:    etl.Name,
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

	// 1) MySQL：任务定义元数据（biz_bi.etl_job）与业务库只读取数。 | 1) MySQL: Task definition metadata (biz_bi.etl_job) reads only from the business database.
	if cfg.DB.DSN == "" {
		return errors.New("etl: 缺少数据库连接串 DB_DSN")
	}
	handle, err := dbx.Open(dbx.Options{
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
		if err := handle.Close(); err != nil {
			slog.Warn("关闭数据库连接失败", "err", err)
		}
	}()
	pingCtx, cancelPing := context.WithTimeout(ctx, 5*time.Second)
	defer cancelPing()
	if err := dbx.Ping(pingCtx, handle); err != nil {
		return fmt.Errorf("数据库连通性检查失败: %w", err)
	}
	database, ok := handle.(*sql.DB)
	if !ok {
		return errors.New("etl: 数据库句柄类型异常，需为 *sql.DB")
	}

	// 2) ClickHouse：明细表、聚合表、水位与运行日志所在库 bi。 | 2) ClickHouse: Detail table, aggregate table, water level, and runtime log repository bi.
	facts, err := repo.OpenClickHouse(clickhouseDSN)
	if err != nil {
		return fmt.Errorf("打开 ClickHouse 连接失败: %w", err)
	}
	defer func() {
		if err := facts.Close(); err != nil {
			slog.Warn("关闭 ClickHouse 连接失败", "err", err)
		}
	}()
	chPingCtx, cancelCHPing := context.WithTimeout(ctx, 5*time.Second)
	defer cancelCHPing()
	if err := facts.Ping(chPingCtx); err != nil {
		return fmt.Errorf("ClickHouse 连通性检查失败: %w", err)
	}

	// 3) 雪花主键生成器。 | 3) Snowflake primary key generator.
	if _, err := idgen.Default(); err != nil {
		return fmt.Errorf("初始化 ID 生成器失败: %w", err)
	}

	// 4) 装配：MySQL 仓储 + ClickHouse 仓储 → 应用服务 → HTTP 接入层。 | 4) Assembly: MySQL storage   ClickHouse storage → Application service → HTTP access layer.
	if cfg.JWT.Secret == "" {
		return errors.New("etl: 缺少 JWT_SECRET，无法校验访问令牌")
	}
	meta := repo.NewMySQL(database)
	svc, err := service.New(meta, facts, service.Options{
		TokenSecret:       cfg.JWT.Secret,
		TokenIssuer:       cfg.JWT.Issuer,
		Interval:          time.Duration(interval) * time.Second,
		BootstrapTenantID: bootstrapTenant,
		Logger:            slog.Default(),
	})
	if err != nil {
		return fmt.Errorf("初始化 ETL 服务失败: %w", err)
	}
	// 内置 4 个抽取任务：finance.expense / finance.payment / operation.contract / operation.bizdata。 | Built-in four extraction tasks: finance.expense / finance.payment / operation.contract / operation.bizdata.
	if err := svc.Bootstrap(ctx); err != nil {
		return fmt.Errorf("初始化内置抽取任务失败: %w", err)
	}
	svc.StartScheduler()
	defer svc.Stop()

	etlServer, err := httpapi.New(svc)
	if err != nil {
		return err
	}

	tracer := otelx.Tracer(etl.Name)
	startedAt := time.Now()
	var requests atomic.Int64

	mux := http.NewServeMux()
	mux.Handle("/", etlServer.Handler())
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_, _ = fmt.Fprintf(w, "# HELP platform_http_requests_total 累计接收请求数\n")
		_, _ = fmt.Fprintf(w, "# TYPE platform_http_requests_total counter\n")
		_, _ = fmt.Fprintf(w, "platform_http_requests_total{service=%q} %d\n", etl.Name, requests.Load())
		_, _ = fmt.Fprintf(w, "# HELP platform_uptime_seconds 进程运行时长（秒）\n")
		_, _ = fmt.Fprintf(w, "# TYPE platform_uptime_seconds gauge\n")
		_, _ = fmt.Fprintf(w, "platform_uptime_seconds{service=%q} %d\n", etl.Name, int64(time.Since(startedAt).Seconds()))
	})

	srv := &http.Server{
		Addr: fmt.Sprintf(":%d", port),
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, span := tracer.Start(r.Context(), r.Method+" "+r.URL.Path)
			defer span.End()
			mux.ServeHTTP(w, r)
		}),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       cfg.HTTP.ReadTimeout,
		WriteTimeout:      120 * time.Second,
		IdleTimeout:       cfg.HTTP.IdleTimeout,
	}

	errCh := make(chan error, 1)
	go func() {
		slog.Info("服务启动", "service", etl.Name, "version", version, "addr", srv.Addr, "env", cfg.Env,
			"clickhouse_dsn", repo.MaskClickHouseDSN(clickhouseDSN), "interval_seconds", interval)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		slog.Info("收到退出信号，开始优雅关闭", "service", etl.Name)
	case serveErr := <-errCh:
		if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			return serveErr
		}
	}

	svc.Stop()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.HTTP.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("关闭 HTTP 服务失败: %w", err)
	}
	slog.Info("服务已退出", "service", etl.Name)
	return nil
}
