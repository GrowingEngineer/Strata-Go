// Command iam 启动 统一认证与授权 服务。 | Command iam starts the unified authentication and authorization service.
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

	_ "github.com/go-sql-driver/mysql"

	"strata/app/iam/internal/iam"
	"strata/app/iam/internal/iam/httpapi"
	"strata/app/iam/internal/iam/orgtree"
	"strata/app/iam/internal/iam/repo"
	"strata/app/iam/internal/iam/service"
	"strata/pkg/config"
	"strata/pkg/dbx"
	"strata/pkg/idgen"
	"strata/pkg/otelx"
	"strata/pkg/session"
)

const version = "0.1.0"
const defaultPort = 8081

func main() {
	if err := run(); err != nil {
		slog.Error("服务退出", "service", iam.Name, "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	port := config.IntEnv("IAM_HTTP_PORT", config.IntEnv("HTTP_PORT", defaultPort))

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	otelx.Init(ctx, otelx.Config{
		ServiceName:    iam.Name,
		ServiceVersion: version,
		Env:            cfg.Env,
		Endpoint:       cfg.OTel.Endpoint,
		Enabled:        cfg.OTel.Enabled,
		SampleRatio:    cfg.OTel.SampleRatio,
	})

	// 数据库连接：DSN 等全部来自环境变量（config.Load）。 | Database connection: DSN and others all come from environment variables (config.Load).
	database, err := dbx.Open(dbx.Options{
		Driver:          cfg.DB.Driver,
		DSN:             cfg.DB.DSN,
		MaxOpenConns:    cfg.DB.MaxOpenConns,
		MaxIdleConns:    cfg.DB.MaxIdleConns,
		ConnMaxLifetime: cfg.DB.ConnMaxLifetime,
	})
	if err != nil {
		return fmt.Errorf("初始化数据库失败: %w", err)
	}
	defer func() { _ = database.Close() }()
	if err := database.PingContext(ctx); err != nil {
		return fmt.Errorf("连接数据库失败: %w", err)
	}

	// 雪花 ID 生成器。 | Snowflake ID generator.
	if _, err := idgen.Default(); err != nil {
		return fmt.Errorf("初始化 ID 生成器失败: %w", err)
	}

	// 登录会话存储（Redis）。 | Log in to session storage (Redis).
	sessionOpts := make([]session.Option, 0, 1)
	if cfg.JWT.AccessTTL > 0 {
		sessionOpts = append(sessionOpts, session.WithTTL(cfg.JWT.AccessTTL))
	}
	sess, err := session.New(cfg.Redis.Addr, cfg.Redis.Password, cfg.Redis.DB, sessionOpts...)
	if err != nil {
		return fmt.Errorf("初始化会话存储失败: %w", err)
	}
	defer func() { _ = sess.Close() }()
	if err := sess.Ping(ctx); err != nil {
		return fmt.Errorf("连接 Redis 失败: %w", err)
	}

	store := repo.New(database)
	tree := orgtree.New(store, store)
	svc, err := service.New(service.Options{
		TenantCode:    config.StringEnv("IAM_TENANT_CODE", "strata"),
		TokenIssuer:   cfg.JWT.Issuer,
		TokenSecret:   cfg.JWT.Secret,
		TokenTTL:      cfg.JWT.AccessTTL,
		InternalToken: config.StringEnv("INTERNAL_API_TOKEN", ""),
	}, store, tree, sess)
	if err != nil {
		return err
	}

	handler := httpapi.New(svc).Routes()

	var ready atomic.Bool
	ready.Store(true)
	mux := http.NewServeMux()
	mux.Handle("/", handler)

	srv := &http.Server{
		Addr:              fmt.Sprintf(":%d", port),
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       cfg.HTTP.ReadTimeout,
		WriteTimeout:      cfg.HTTP.WriteTimeout,
		IdleTimeout:       cfg.HTTP.IdleTimeout,
	}

	errCh := make(chan error, 1)
	go func() {
		slog.Info("服务启动", "service", iam.Name, "addr", srv.Addr, "env", cfg.Env)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
	case serveErr := <-errCh:
		if !errors.Is(serveErr, http.ErrServerClosed) {
			return serveErr
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return err
	}
	slog.Info("服务已停止", "service", iam.Name)
	return nil
}
