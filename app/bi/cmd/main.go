// Command bi 启动 BI 服务：指标定义、看板渲染、多维取数与首页总览。 | Command bi starts the BI service: metric definitions, dashboard rendering, multidimensional data retrieval, and homepage overview.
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

	"platform/app/bi/internal/bi"
	"platform/app/bi/internal/bi/httpapi"
	"platform/app/bi/internal/bi/repo"
	"platform/app/bi/internal/bi/service"
	"platform/pkg/config"
	"platform/pkg/dbx"
	"platform/pkg/idgen"
	"platform/pkg/otelx"

	_ "github.com/go-sql-driver/mysql"
)

// version 是服务版本，构建时可通过 -ldflags 注入。 | version is the service version, which can be injected at build time through -ldflags.
const version = "0.6.0"

// defaultPort 是服务默认端口，可被 BI_HTTP_PORT 或 HTTP_PORT 覆盖。 | defaultPort is the service's default port and can be overridden by BI_HTTP_PORT or HTTP_PORT.
const defaultPort = 8088

func main() {
	if err := run(); err != nil {
		slog.Error("服务退出", "service", bi.Name, "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	port := config.IntEnv("BI_HTTP_PORT", config.IntEnv("HTTP_PORT", defaultPort))
	clickhouseDSN := config.StringEnv("CLICKHOUSE_DSN", repo.DefaultClickHouseDSN)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	shutdownOTel, err := otelx.Init(ctx, otelx.Config{
		ServiceName:    bi.Name,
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

	// 1) MySQL：BI 元数据库 biz_bi（指标定义、看板配置），并复用同一连接做跨库只读统计。 | 1) MySQL: BI meta-database biz_bi (indicator definitions, dashboard configuration), and reuse the same connection for cross-database read-only statistics.
	if cfg.DB.DSN == "" {
		return errors.New("bi: 缺少数据库连接串 DB_DSN")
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
	// 元数据仓储与只读统计直接使用 database/sql 句柄。 | Metadata repository and read-only statistics directly use the database/sql handle.
	database, ok := handle.(*sql.DB)
	if !ok {
		return errors.New("bi: 数据库句柄类型异常，需为 *sql.DB")
	}

	// 2) ClickHouse：事实表与分析表所在库 bi。 | 2) ClickHouse: the database where the fact tables and analysis tables are located, bi.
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

	// 4) 装配：元数据仓储 + ClickHouse 查询仓储 + 只读汇总 → 应用服务 → HTTP 接入层。 | 4) Assembly: Metadata warehouse → ClickHouse query warehouse → Read-only summary → Application service → HTTP access layer.
	if cfg.JWT.Secret == "" {
		return errors.New("bi: 缺少 JWT_SECRET，无法校验访问令牌")
	}
	store := repo.New(database)
	summary := repo.NewMySQLSummary(database)
	svc, err := service.New(store, facts, summary, handle, service.Options{
		TokenSecret: cfg.JWT.Secret,
		TokenIssuer: cfg.JWT.Issuer,
	})
	if err != nil {
		return fmt.Errorf("初始化 BI 服务失败: %w", err)
	}
	biServer, err := httpapi.New(svc)
	if err != nil {
		return err
	}

	tracer := otelx.Tracer(bi.Name)
	startedAt := time.Now()
	var requests atomic.Int64

	mux := http.NewServeMux()
	mux.Handle("/", biServer.Handler())
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_, _ = fmt.Fprintf(w, "# HELP platform_http_requests_total 累计接收请求数\n")
		_, _ = fmt.Fprintf(w, "# TYPE platform_http_requests_total counter\n")
		_, _ = fmt.Fprintf(w, "platform_http_requests_total{service=%q} %d\n", bi.Name, requests.Load())
		_, _ = fmt.Fprintf(w, "# HELP platform_uptime_seconds 进程运行时长（秒）\n")
		_, _ = fmt.Fprintf(w, "# TYPE platform_uptime_seconds gauge\n")
		_, _ = fmt.Fprintf(w, "platform_uptime_seconds{service=%q} %d\n", bi.Name, int64(time.Since(startedAt).Seconds()))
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
		slog.Info("服务启动", "service", bi.Name, "version", version, "addr", srv.Addr, "env", cfg.Env,
			"clickhouse_dsn", repo.MaskClickHouseDSN(clickhouseDSN))
		errCh <- srv.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		slog.Info("收到退出信号，开始优雅关闭", "service", bi.Name)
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
	slog.Info("服务已退出", "service", bi.Name)
	return nil
}
