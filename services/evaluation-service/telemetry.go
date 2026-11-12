package main

// Instrumentação OpenTelemetry do evaluation-service.
//
// Este é o hot-path do ToggleMaster e o ponto de entrada do trace distribuído:
// ele recebe a requisição, consulta o Redis, chama flag-service e
// targeting-service (propagando o traceparent no header HTTP) e publica o
// evento na fila SQS (propagando o traceparent nos atributos da mensagem,
// para o analytics-service continuar o mesmo trace).
//
// Configuração por variável de ambiente, no padrão da especificação:
//   OTEL_SERVICE_NAME           nome do serviço (padrão: evaluation-service)
//   OTEL_EXPORTER_OTLP_ENDPOINT endereço do Collector (ex.: http://otel-gateway:4318)
//   OTEL_RESOURCE_ATTRIBUTES    atributos extras (namespace, pod, ambiente)

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.37.0"
	"go.opentelemetry.io/otel/trace"
)

const serviceName = "evaluation-service"

// tracer dos spans manuais (Redis e SQS) e meter da métrica de negócio.
// Os spans HTTP (entrada e chamadas aos outros serviços) vêm do otelhttp.
var (
	tracer = otel.Tracer(serviceName)
	meter  = otel.Meter(serviceName)
)

// evaluationsCounter conta as avaliações por resultado e por cache.
// No Prometheus vira togglemaster_evaluations_total.
var evaluationsCounter metric.Int64Counter

// setupTelemetry liga traces e métricas. Sem OTEL_EXPORTER_OTLP_ENDPOINT
// (rodando local, por exemplo) o serviço sobe normalmente, só não exporta.
func setupTelemetry(ctx context.Context) (func(context.Context) error, error) {
	noop := func(context.Context) error { return nil }

	// O propagador W3C (traceparent) é o que costura o trace entre serviços.
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))

	if os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") == "" && os.Getenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT") == "" {
		log.Println("OpenTelemetry desligado: OTEL_EXPORTER_OTLP_ENDPOINT não definida")
		return noop, nil
	}

	// Identidade do serviço. WithFromEnv vem depois para que OTEL_SERVICE_NAME
	// e OTEL_RESOURCE_ATTRIBUTES possam sobrescrever o padrão.
	res, err := resource.New(ctx,
		resource.WithAttributes(semconv.ServiceName(serviceName)),
		resource.WithFromEnv(),
		resource.WithTelemetrySDK(),
		resource.WithHost(),
	)
	if err != nil && !errors.Is(err, resource.ErrPartialResource) {
		return noop, err
	}

	traceExporter, err := otlptracehttp.New(ctx)
	if err != nil {
		return noop, err
	}
	metricExporter, err := otlpmetrichttp.New(ctx)
	if err != nil {
		return noop, err
	}

	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(traceExporter),
		sdktrace.WithResource(res),
	)
	// O intervalo de envio vem de OTEL_METRIC_EXPORT_INTERVAL (padrão 60s).
	mp := sdkmetric.NewMeterProvider(
		sdkmetric.WithReader(sdkmetric.NewPeriodicReader(metricExporter)),
		sdkmetric.WithResource(res),
	)

	otel.SetTracerProvider(tp)
	otel.SetMeterProvider(mp)
	log.Printf("OpenTelemetry ligado: enviando para %s", os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"))

	// Chamado no desligamento do pod para não perder os últimos spans.
	return func(ctx context.Context) error {
		return errors.Join(tp.Shutdown(ctx), mp.Shutdown(ctx))
	}, nil
}

// initMetrics cria os instrumentos de métrica. Roda depois do setupTelemetry,
// com ou sem exportação ligada (sem exportação o contador vira no-op).
func initMetrics() error {
	var err error
	evaluationsCounter, err = meter.Int64Counter(
		"togglemaster.evaluations",
		metric.WithDescription("Avaliações de flag, por resultado e por uso do cache"),
		metric.WithUnit("{evaluation}"),
	)
	return err
}

// recordEvaluation soma 1 no contador de avaliações.
func recordEvaluation(ctx context.Context, cache string, result bool) {
	if evaluationsCounter == nil {
		return
	}
	evaluationsCounter.Add(ctx, 1, metric.WithAttributes(
		attribute.String("cache", cache),
		attribute.Bool("result", result),
	))
}

// spanName nomeia o span pela rota ("GET /evaluate") e nunca pela URL completa,
// para não explodir a quantidade de nomes diferentes no APM.
func spanName(_ string, r *http.Request) string {
	if r.Pattern != "" {
		return r.Method + " " + r.Pattern
	}
	return r.Method
}

// clientSpanName nomeia as chamadas de saída pelo serviço de destino,
// por exemplo "GET flag-service:8002".
func clientSpanName(_ string, r *http.Request) string {
	return r.Method + " " + r.URL.Host
}

// logCtx escreve no log padrão incluindo trace_id e span_id quando existe um
// span ativo. É o que permite sair de uma linha de log no Loki e achar o
// trace correspondente no APM.
func logCtx(ctx context.Context, format string, args ...any) {
	sc := trace.SpanContextFromContext(ctx)
	if !sc.IsValid() {
		log.Printf(format, args...)
		return
	}
	log.Printf("trace_id=%s span_id=%s "+format, append([]any{sc.TraceID().String(), sc.SpanID().String()}, args...)...)
}

// debugEnabled liga os logs detalhados de avaliação (LOG_LEVEL=debug).
// Ficam desligados por padrão para não inundar o Loki em produção.
var debugEnabled = os.Getenv("LOG_LEVEL") == "debug"

func debugCtx(ctx context.Context, format string, args ...any) {
	if debugEnabled {
		logCtx(ctx, "DEBUG "+format, args...)
	}
}
