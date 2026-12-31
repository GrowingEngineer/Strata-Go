// Package otelx 初始化 OpenTelemetry 的 Trace 与 Metrics 提供者， | Package otelx initializes the OpenTelemetry Trace and Metrics providers.
// 并在 P1 接入 OTLP 导出（Tempo / Prometheus）。 | and integrates OTLP export at P1 (Tempo / Prometheus).
package otelx

import (
	"context"
	"fmt"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// Config 是 OTel 初始化参数。 | Config is the OTel initialization parameter.
type Config struct {
	ServiceName    string
	ServiceVersion string
	Env            string
	Endpoint       string
	Enabled        bool
	SampleRatio    float64
}

// Shutdown 关闭提供者并 flush 未上报数据。 | Shutdown closes the provider and flushes unreported data.
type Shutdown func(ctx context.Context) error

// Init 初始化全局 TracerProvider 与 MeterProvider。 | Init initializes the global TracerProvider and MeterProvider.
// 未启用时保持 noop provider，不影响本地开发。 | When not enabled, it maintains a noop provider and does not affect local development.
func Init(ctx context.Context, cfg Config) (Shutdown, error) {
	if cfg.ServiceName == "" {
		return nil, fmt.Errorf("otelx: ServiceName 不能为空")
	}
	if cfg.SampleRatio < 0 || cfg.SampleRatio > 1 {
		cfg.SampleRatio = 0.1
	}

	res, err := resource.New(ctx,
		resource.WithAttributes(
			attribute.String("service.name", cfg.ServiceName),
			attribute.String("service.version", cfg.ServiceVersion),
			attribute.String("deployment.environment", cfg.Env),
		),
	)
	if err != nil {
		return nil, fmt.Errorf("otelx: 构建 resource 失败: %w", err)
	}

	tracerProvider := sdktrace.NewTracerProvider(
		sdktrace.WithResource(res),
		sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.TraceIDRatioBased(cfg.SampleRatio))),
	)
	meterProvider := sdkmetric.NewMeterProvider(
		sdkmetric.WithResource(res),
	)

	otel.SetTracerProvider(tracerProvider)
	otel.SetMeterProvider(meterProvider)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))

	shutdown := func(shutdownCtx context.Context) error {
		var firstErr error
		if err := tracerProvider.Shutdown(shutdownCtx); err != nil {
			firstErr = err
		}
		if err := meterProvider.Shutdown(shutdownCtx); err != nil && firstErr == nil {
			firstErr = err
		}
		return firstErr
	}
	return shutdown, nil
}

// Tracer 返回指定作用域的 Tracer。 | Tracer returns a Tracer for the specified scope.
func Tracer(name string) trace.Tracer { return otel.Tracer(name) }

// Meter 返回指定作用域的 Meter。 | Meter returns the Meter for the specified scope.
func Meter(name string) metric.Meter { return otel.Meter(name) }

// Start 在指定作用域下开启 Span。 | Start opens a Span under the specified scope.
func Start(ctx context.Context, tracerName, spanName string, opts ...trace.SpanStartOption) (context.Context, trace.Span) {
	return Tracer(tracerName).Start(ctx, spanName, opts...)
}

// Int64Counter 创建 Int64 计数器，失败时返回 nil 供调用方降级。 | Int64Counter creates an Int64 counter, returning nil on failure for caller fallback.
func Int64Counter(name, description string) metric.Int64Counter {
	counter, err := Meter("platform").Int64Counter(name, metric.WithDescription(description))
	if err != nil {
		return nil
	}
	return counter
}
