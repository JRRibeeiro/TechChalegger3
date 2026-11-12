package main

// Instrumentação OpenTelemetry do auth-service.
//
// O serviço não fala com nenhum APM diretamente: ele manda traces e métricas
// via OTLP para o OTel Collector do cluster, que decide para onde cada sinal
// vai (New Relic, Prometheus). Trocar de APM não exige mexer neste código.
//
// Tudo é configurado por variável de ambiente, no padrão da especificação:
//   OTEL_SERVICE_NAME           nome do serviço (padrão: auth-service)
//   OTEL_EXPORTER_OTLP_ENDPOINT endereço do Collector (ex.: http://otel-gateway:4318)
//   OTEL_RESOURCE_ATTRIBUTES    atributos extras (namespace, pod, ambiente)

import (
	"context"
	"errors"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.37.0"
	"go.opentelemetry.io/otel/trace"
)

const serviceName = "auth-service"

// tracer dos spans manuais (consultas ao banco). Os spans HTTP de entrada
// são criados automaticamente pelo otelhttp, em main.go.
var tracer = otel.Tracer(serviceName)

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

// spanName nomeia o span pela rota ("GET /validate") e nunca pela URL completa,
// para não explodir a quantidade de nomes diferentes no APM.
func spanName(_ string, r *http.Request) string {
	if r.Pattern != "" {
		return r.Method + " " + r.Pattern
	}
	return r.Method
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

// dbInfo guarda o que os spans de banco precisam saber sobre o PostgreSQL.
type dbInfo struct {
	host string
	port int
	name string
}

func parseDBInfo(databaseURL string) dbInfo {
	u, err := url.Parse(databaseURL)
	if err != nil {
		return dbInfo{}
	}
	port, _ := strconv.Atoi(u.Port())
	if port == 0 {
		port = 5432
	}
	return dbInfo{host: u.Hostname(), port: port, name: strings.TrimPrefix(u.Path, "/")}
}

// startDBSpan abre um span de cliente para uma consulta. É instrumentação
// manual: com estes atributos o APM desenha o PostgreSQL no service map.
func (d dbInfo) startDBSpan(ctx context.Context, operation, table, query string) (context.Context, trace.Span) {
	return tracer.Start(ctx, operation+" "+table,
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(
			semconv.DBSystemNamePostgreSQL,
			attribute.String("db.system", "postgresql"), // nome antigo, ainda lido por alguns APMs
			semconv.DBNamespace(d.name),
			semconv.DBOperationName(operation),
			semconv.DBCollectionName(table),
			semconv.DBQueryText(query),
			semconv.ServerAddress(d.host),
			semconv.ServerPort(d.port),
		),
	)
}
