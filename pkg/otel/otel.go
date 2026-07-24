// Package otel - has logic to configure otel for the application and also helper functions to integrate otel
package otel

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/cksidharthan/rss-cacher/pkg/config"
	rsscacherLogger "github.com/cksidharthan/rss-cacher/pkg/logger"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploggrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/log/global"
	"go.opentelemetry.io/otel/propagation"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
	"go.uber.org/fx"
)

func New(lc fx.Lifecycle, logger *slog.Logger, cfg *config.Config) (*sdktrace.TracerProvider, error) {
	customResource, err := resource.New(
		context.Background(),
		resource.WithFromEnv(),
		resource.WithTelemetrySDK(),
		resource.WithProcess(),
		resource.WithOS(),
		resource.WithContainer(),
		resource.WithHost(),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create custom resource: %w", err)
	}

	resource, err := resource.Merge(
		resource.NewWithAttributes(
			"",
			semconv.ServiceNameKey.String(cfg.OTELServiceName),
			attribute.String("deployment.environment", cfg.Environment),
		),
		customResource,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create resource: %w", err)
	}

	ctx := context.Background()
	endpoint := fmt.Sprintf("%s:%d", cfg.OTELHost, cfg.OTELPort)

	// Trace provider: export to the OTLP collector when enabled, otherwise fall
	// back to the slog exporter so spans are still visible during local dev.
	var traceProvider *sdktrace.TracerProvider
	if cfg.OTELEnabled {
		traceExporter, err := otlptracegrpc.New(ctx,
			otlptracegrpc.WithEndpoint(endpoint),
			otlptracegrpc.WithInsecure(),
		)
		if err != nil {
			return nil, fmt.Errorf("failed to create OTLP trace exporter: %w", err)
		}

		traceProvider = sdktrace.NewTracerProvider(
			sdktrace.WithBatcher(traceExporter),
			sdktrace.WithResource(resource),
			sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.AlwaysSample())),
		)
	} else {
		traceProvider = sdktrace.NewTracerProvider(
			sdktrace.WithBatcher(&slogSpanExporter{
				logger: logger.With(slog.String(rsscacherLogger.ModuleKey, "otel")),
			}),
			sdktrace.WithResource(resource),
			sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.AlwaysSample())),
		)
	}

	// Meter provider: a provider without a reader exports nothing, so only wire
	// up the periodic OTLP reader when telemetry is enabled.
	meterOpts := []metric.Option{metric.WithResource(resource)}
	if cfg.OTELEnabled {
		metricExporter, err := otlpmetricgrpc.New(ctx,
			otlpmetricgrpc.WithEndpoint(endpoint),
			otlpmetricgrpc.WithInsecure(),
		)
		if err != nil {
			return nil, fmt.Errorf("failed to create OTLP metric exporter: %w", err)
		}

		meterOpts = append(meterOpts, metric.WithReader(metric.NewPeriodicReader(metricExporter)))
	}
	meterProvider := metric.NewMeterProvider(meterOpts...)

	// Logger provider: a provider without a processor drops every record, so
	// only attach the batch OTLP processor when telemetry is enabled.
	logOpts := []sdklog.LoggerProviderOption{sdklog.WithResource(resource)}
	if cfg.OTELEnabled {
		logExporter, err := otlploggrpc.New(ctx,
			otlploggrpc.WithEndpoint(endpoint),
			otlploggrpc.WithInsecure(),
		)
		if err != nil {
			return nil, fmt.Errorf("failed to create OTLP log exporter: %w", err)
		}

		logOpts = append(logOpts, sdklog.WithProcessor(sdklog.NewBatchProcessor(logExporter)))
	}
	logProvider := sdklog.NewLoggerProvider(logOpts...)

	otel.SetTracerProvider(traceProvider)
	otel.SetMeterProvider(meterProvider)
	global.SetLoggerProvider(logProvider)
	otel.SetTextMapPropagator(
		propagation.NewCompositeTextMapPropagator(
			propagation.TraceContext{},
			propagation.Baggage{},
		),
	)

	logger.Info("OpenTelemetry configured",
		slog.String("service_name", cfg.OTELServiceName),
		slog.Bool("otlp_export_enabled", cfg.OTELEnabled),
		slog.String("otlp_endpoint", endpoint),
	)

	lc.Append(fx.Hook{
		OnStop: func(ctx context.Context) error {
			if err := traceProvider.Shutdown(ctx); err != nil {
				return fmt.Errorf("failed to shutdown trace provider: %w", err)
			}
			if err := meterProvider.Shutdown(ctx); err != nil {
				return fmt.Errorf("failed to shutdown meter provider: %w", err)
			}
			if err := logProvider.Shutdown(ctx); err != nil {
				return fmt.Errorf("failed to shutdown log provider: %w", err)
			}

			return nil
		},
	})

	return traceProvider, nil
}

type slogSpanExporter struct {
	logger *slog.Logger
}

func (e *slogSpanExporter) ExportSpans(ctx context.Context, spans []sdktrace.ReadOnlySpan) error {
	for _, span := range spans {
		e.logger.DebugContext(ctx, "otel span completed",
			slog.String("name", span.Name()),
			slog.String("trace_id", span.SpanContext().TraceID().String()),
			slog.String("span_id", span.SpanContext().SpanID().String()),
			slog.Duration("duration", span.EndTime().Sub(span.StartTime())),
			slog.Int("status_code", int(span.Status().Code)),
		)
	}

	return nil
}

func (e *slogSpanExporter) Shutdown(context.Context) error {
	return nil
}
