// Command file 启动 文件 服务：MinIO 对象存储 + sys_file 元数据管理。 | Command file launches file service: MinIO object storage + sys_file metadata management.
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

	"platform/app/file/internal/file"
	"platform/app/file/internal/file/httpapi"
	"platform/app/file/internal/file/repo"
	"platform/app/file/internal/file/service"
	"platform/pkg/config"
	"platform/pkg/dbx"
	"platform/pkg/idgen"
	"platform/pkg/otelx"

	_ "github.com/go-sql-driver/mysql"
)

// version 是服务版本，构建时可通过 -ldflags 注入。 | version is the service version, which can be injected at build time through -ldflags.
const version = "0.3.0"

// defaultPort 是服务默认端口，可被 FILE_HTTP_PORT 或 HTTP_PORT 覆盖。 | defaultPort is the service's default port and can be overridden by FILE_HTTP_PORT or HTTP_PORT.
const defaultPort = 8085

// defaultTokenTTL 是验签用默认令牌有效期。 | defaultTokenTTL is the default token validity period for signature verification.
const defaultTokenTTL = 2 * time.Hour

func main() {
	if err := run(); err != nil {
		slog.Error("服务退出", "service", file.Name, "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	port := config.IntEnv("FILE_HTTP_PORT", config.IntEnv("HTTP_PORT", defaultPort))

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	shutdownOTel, err := otelx.Init(ctx, otelx.Config{
		ServiceName:    file.Name,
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

	// 1) 数据库连接：DSN 由 DB_DSN 提供，指向 platform_file 库。 | 1) Database connection: DSN is provided by DB_DSN, pointing to the platform_file database.
	if cfg.DB.DSN == "" {
		return errors.New("file: 缺少数据库连接串 DB_DSN")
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

	// 3) 对象存储：启动时校验两个 bucket，缺失则创建。 | 3) Object storage: checks two buckets at startup and creates them if missing.
	endpoint := config.StringEnv("MINIO_ENDPOINT", "127.0.0.1:9005")
	accessKey := config.StringEnv("MINIO_ACCESS_KEY", "")
	secretKey := config.StringEnv("MINIO_SECRET_KEY", "")
	bucketFile := config.StringEnv("MINIO_BUCKET_FILE", service.DefaultBucketFile)
	bucketArchive := config.StringEnv("MINIO_BUCKET_ARCHIVE", "platform-archive")
	storage, err := service.NewMinIOStorage(endpoint, accessKey, secretKey, config.BoolEnv("MINIO_USE_SSL", false))
	if err != nil {
		return err
	}
	ensureCtx, cancelEnsure := context.WithTimeout(ctx, 15*time.Second)
	err = storage.EnsureBuckets(ensureCtx, bucketFile, bucketArchive)
	cancelEnsure()
	if err != nil {
		return err
	}
	slog.Info("对象存储就绪", "endpoint", endpoint, "buckets", strings.Join([]string{bucketFile, bucketArchive}, ","))

	// 4) 服务装配：仓储 → 应用服务 → HTTP 接入层。 | 4) Service Assembly: Warehousing → Application Services → HTTP Access Layer.
	if cfg.JWT.Secret == "" {
		return errors.New("file: 缺少 JWT_SECRET，无法校验访问令牌")
	}
	tokenTTL := cfg.JWT.AccessTTL
	if tokenTTL <= 0 {
		tokenTTL = defaultTokenTTL
	}
	store := repo.New(database)
	svc, err := service.New(service.Options{
		TokenIssuer: cfg.JWT.Issuer,
		TokenSecret: cfg.JWT.Secret,
		TokenTTL:    tokenTTL,
		Storage:     storage,
		BucketFile:  bucketFile,
		PresignTTL:  service.DefaultPresignTTL,
	}, store)
	if err != nil {
		return fmt.Errorf("初始化文件服务失败: %w", err)
	}

	// 4.1) 直传超期回收任务：扫描 upload_status=0 且超过阈值的记录， | 4.1) Direct Transmission Overdue Recovery Task: Scan records with upload_status=0 that have exceeded the threshold,
	// 删除对应 MinIO 对象并把记录标记为已回收（upload_status=2、deleted=1）。 | Delete the corresponding MinIO object and mark the record as reclaimed (upload_status=2, deleted=1).
	var stopReaper func()
	if config.BoolEnv("FILE_REAPER_ENABLED", true) {
		reaper, err := service.NewReaper(store, storage, bucketFile, service.ReaperOptions{
			Interval:  time.Duration(config.IntEnv("FILE_REAPER_INTERVAL_SECONDS", int(service.DefaultReapInterval/time.Second))) * time.Second,
			TTL:       time.Duration(config.IntEnv("FILE_PENDING_UPLOAD_TTL_SECONDS", int(service.PendingUploadTTL/time.Second))) * time.Second,
			BatchSize: config.IntEnv("FILE_REAPER_BATCH_SIZE", service.DefaultReapBatch),
			DryRun:    config.BoolEnv("FILE_REAPER_DRY_RUN", false),
			Logger:    slog.Default(),
		})
		if err != nil {
			slog.Error("直传回收任务启动失败，服务继续提供 HTTP 接口", "err", err)
		} else {
			reaperCtx, cancelReaper := context.WithCancel(ctx)
			done := make(chan struct{})
			go func() {
				defer close(done)
				reaper.Run(reaperCtx)
			}()
			stopReaper = func() {
				cancelReaper()
				<-done
			}
			slog.Info("直传回收任务已启动", "interval", reaper.Interval().String(),
				"ttl", reaper.TTL().String(), "dry_run", reaper.DryRun(), "bucket", bucketFile)
		}
	} else {
		slog.Warn("直传回收任务未启用", "reason", "FILE_REAPER_ENABLED 为 false")
	}
	if stopReaper != nil {
		defer stopReaper()
	}

	bizHandler := httpapi.New(svc)
	tracer := otelx.Tracer(file.Name)
	startedAt := time.Now()
	var requests atomic.Int64

	mux := http.NewServeMux()
	mux.Handle("/", bizHandler.Routes())
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_, _ = fmt.Fprintf(w, "# HELP platform_http_requests_total 累计接收请求数\n")
		_, _ = fmt.Fprintf(w, "# TYPE platform_http_requests_total counter\n")
		_, _ = fmt.Fprintf(w, "platform_http_requests_total{service=%q} %d\n", file.Name, requests.Load())
		_, _ = fmt.Fprintf(w, "# HELP platform_uptime_seconds 进程运行时长（秒）\n")
		_, _ = fmt.Fprintf(w, "# TYPE platform_uptime_seconds gauge\n")
		_, _ = fmt.Fprintf(w, "platform_uptime_seconds{service=%q} %d\n", file.Name, int64(time.Since(startedAt).Seconds()))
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
		// 下载为流式响应，写超时交由端口级控制，避免大文件被强制中断。 | Downloads are streamed responses; write timeouts are managed at the port level to prevent large files from being forcibly interrupted.
		WriteTimeout: 0,
		IdleTimeout:  cfg.HTTP.IdleTimeout,
	}

	errCh := make(chan error, 1)
	go func() {
		slog.Info("服务启动", "service", file.Name, "version", version, "addr", srv.Addr,
			"env", cfg.Env, "bucket", bucketFile, "presign_ttl", service.DefaultPresignTTL.String())
		errCh <- srv.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		slog.Info("收到退出信号，开始优雅关闭", "service", file.Name)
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
	slog.Info("服务已退出", "service", file.Name)
	return nil
}
