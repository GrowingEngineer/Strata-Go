// Command basedata 启动 基础数据 服务。 | Command basedata starts the Basic Data Service.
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

	"platform/app/basedata/internal/basedata"
	"platform/app/basedata/internal/basedata/httpapi"
	"platform/app/basedata/internal/basedata/repo"
	"platform/app/basedata/internal/basedata/service"
	"platform/pkg/config"
	"platform/pkg/dbx"
	"platform/pkg/idgen"
	"platform/pkg/otelx"
)

// version 是服务版本，构建时可通过 -ldflags 注入。 | version is the service version, which can be injected at build time through -ldflags.
const version = "0.2.0"

// defaultPort 是服务默认端口，可被 BASEDATA_HTTP_PORT 或 HTTP_PORT 覆盖。 | defaultPort is the default service port, which can be overridden by BASEDATA_HTTP_PORT or HTTP_PORT.
const defaultPort = 8090

// defaultTokenTTL 是验签用默认令牌有效期。 | defaultTokenTTL is the default token validity period for signature verification.
const defaultTokenTTL = 2 * time.Hour

func main() {
	if err := run(); err != nil {
		slog.Error("服务退出", "service", basedata.Name, "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	port := config.IntEnv("BASEDATA_HTTP_PORT", config.IntEnv("HTTP_PORT", defaultPort))

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	shutdownOTel, err := otelx.Init(ctx, otelx.Config{
		ServiceName:    basedata.Name,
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

	// 1) 数据库连接：DSN 由 DB_DSN 提供，指向 platform_base 库。 | 1) Database connection: DSN is provided by DB_DSN, pointing to the platform_base database.
	if cfg.DB.DSN == "" {
		return errors.New("basedata: 缺少数据库连接串 DB_DSN")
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
	store := repo.New(database)
	if cfg.JWT.Secret == "" {
		return errors.New("basedata: 缺少 JWT_SECRET，无法校验访问令牌")
	}
	tokenTTL := cfg.JWT.AccessTTL
	if tokenTTL <= 0 {
		tokenTTL = defaultTokenTTL
	}
	svc, err := service.New(service.Options{
		TokenIssuer: cfg.JWT.Issuer,
		TokenSecret: cfg.JWT.Secret,
		TokenTTL:    tokenTTL,
	}, store)
	if err != nil {
		return fmt.Errorf("初始化基础数据服务失败: %w", err)
	}

	bizHandler := httpapi.New(svc)
	tracer := otelx.Tracer(basedata.Name)
	startedAt := time.Now()
	var requests atomic.Int64

	mux := http.NewServeMux()
	mux.Handle("/", bizHandler.Routes())
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_, _ = fmt.Fprintf(w, "# HELP platform_http_requests_total 累计接收请求数\n")
		_, _ = fmt.Fprintf(w, "# TYPE platform_http_requests_total counter\n")
		_, _ = fmt.Fprintf(w, "platform_http_requests_total{service=%q} %d\n", basedata.Name, requests.Load())
		_, _ = fmt.Fprintf(w, "# HELP platform_uptime_seconds 进程运行时长（秒）\n")
		_, _ = fmt.Fprintf(w, "# TYPE platform_uptime_seconds gauge\n")
		_, _ = fmt.Fprintf(w, "platform_uptime_seconds{service=%q} %d\n", basedata.Name, int64(time.Since(startedAt).Seconds()))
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
		slog.Info("服务启动", "service", basedata.Name, "version", version, "addr", srv.Addr, "env", cfg.Env)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		slog.Info("收到退出信号，开始优雅关闭", "service", basedata.Name)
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
	slog.Info("服务已退出", "service", basedata.Name)
	return nil
}
