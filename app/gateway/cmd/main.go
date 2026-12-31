// Command gateway 启动 网关 服务。 | Command gateway starts the gateway service.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"platform/app/gateway/internal/gateway"
	"platform/pkg/authx"
	"platform/pkg/config"
	"platform/pkg/otelx"
	"platform/pkg/session"
)

// version 是服务版本，构建时可通过 -ldflags 注入。 | version is the service version, which can be injected at build time through -ldflags.
const version = "0.1.0"

// defaultPort 是服务默认端口，可被 GATEWAY_HTTP_PORT 或 HTTP_PORT 覆盖。 | defaultPort is the default service port, which can be overridden by GATEWAY_HTTP_PORT or HTTP_PORT.
const defaultPort = 8080

func main() {
	if err := run(); err != nil {
		slog.Error("服务退出", "service", gateway.Name, "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	port := config.IntEnv("GATEWAY_HTTP_PORT", config.IntEnv("HTTP_PORT", defaultPort))
	qps := config.IntEnv("GATEWAY_RATE_QPS", gateway.DefaultQPS)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	shutdownOTel, err := otelx.Init(ctx, otelx.Config{
		ServiceName:    gateway.Name,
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

	auth, err := authx.NewAuthenticator(cfg.JWT.Secret, cfg.JWT.Issuer)
	if err != nil {
		return fmt.Errorf("初始化验签器失败: %w", err)
	}

	sess, err := session.New(cfg.Redis.Addr, cfg.Redis.Password, cfg.Redis.DB)
	if err != nil {
		return fmt.Errorf("初始化会话存储失败: %w", err)
	}
	defer func() { _ = sess.Close() }()
	if err := sess.Ping(ctx); err != nil {
		return fmt.Errorf("连接 Redis 失败: %w", err)
	}

	srvGate, err := gateway.New(gateway.Options{
		Auth:     auth,
		Sessions: sess,
		QPS:      qps,
	})
	if err != nil {
		return err
	}

	srv := &http.Server{
		Addr:              fmt.Sprintf(":%d", port),
		Handler:           srvGate.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       cfg.HTTP.ReadTimeout,
		WriteTimeout:      cfg.HTTP.WriteTimeout,
		IdleTimeout:       cfg.HTTP.IdleTimeout,
	}

	for _, r := range srvGate.Routes() {
		slog.Info("下游路由", "prefix", r.Prefix, "service", r.Service, "target", r.Target)
	}

	errCh := make(chan error, 1)
	go func() {
		slog.Info("服务启动", "service", gateway.Name, "addr", srv.Addr, "env", cfg.Env, "rate_qps", qps)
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
	slog.Info("服务已停止", "service", gateway.Name)
	return nil
}
