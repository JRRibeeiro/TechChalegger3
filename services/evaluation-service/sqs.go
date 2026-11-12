package main

import (
	"context"
	"encoding/json"
	"time"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/service/sqs"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	semconv "go.opentelemetry.io/otel/semconv/v1.37.0"
	"go.opentelemetry.io/otel/trace"
)

// Evento que será enviado para a fila
type EvaluationEvent struct {
	UserID    string    `json:"user_id"`
	FlagName  string    `json:"flag_name"`
	Result    bool      `json:"result"`
	Timestamp time.Time `json:"timestamp"`
}

// sendEvaluationEvent envia um evento para a fila SQS.
//
// Instrumentação manual de mensageria: o aws-sdk-go v1 não tem
// instrumentação OpenTelemetry pronta. Aqui são feitas duas coisas:
//  1. um span PRODUCER que representa a publicação na fila;
//  2. o traceparent vai junto, nos atributos da mensagem. O analytics-service
//     lê esses atributos e abre o span dele como filho deste, então a fila
//     não quebra o trace e o service map liga evaluation -> analytics.
func (a *App) sendEvaluationEvent(ctx context.Context, userID, flagName string, result bool) {
	// Se a URL da fila não foi configurada, apenas loga localmente e sai.
	if a.SqsSvc == nil || a.SqsQueueURL == "" {
		logCtx(ctx, "[SQS_DISABLED] Evento: User '%s', Flag '%s', Result '%t'", userID, flagName, result)
		return
	}

	event := EvaluationEvent{
		UserID:    userID,
		FlagName:  flagName,
		Result:    result,
		Timestamp: time.Now().UTC(),
	}

	body, err := json.Marshal(event)
	if err != nil {
		logCtx(ctx, "Erro ao serializar evento SQS: %v", err)
		return
	}

	ctx, span := tracer.Start(ctx, a.sqsQueueName+" send",
		trace.WithSpanKind(trace.SpanKindProducer),
		trace.WithAttributes(
			semconv.MessagingSystemAWSSQS,
			semconv.MessagingDestinationName(a.sqsQueueName),
			semconv.MessagingOperationTypeSend,
			semconv.MessagingOperationName("SendMessage"),
			semconv.ServerAddress(a.sqsHost),
		),
	)
	defer span.End()

	// Injeta o contexto do trace (traceparent) como atributos da mensagem.
	carrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, carrier)
	attributes := make(map[string]*sqs.MessageAttributeValue, len(carrier))
	for key, value := range carrier {
		attributes[key] = &sqs.MessageAttributeValue{
			DataType:    aws.String("String"),
			StringValue: aws.String(value),
		}
	}

	// Envia a mensagem
	out, err := a.SqsSvc.SendMessageWithContext(ctx, &sqs.SendMessageInput{
		MessageBody:       aws.String(string(body)),
		QueueUrl:          aws.String(a.SqsQueueURL),
		MessageAttributes: attributes,
	})
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "falha ao publicar na fila")
		logCtx(ctx, "Erro ao enviar mensagem para SQS: %v", err)
		return
	}

	span.SetAttributes(semconv.MessagingMessageID(aws.StringValue(out.MessageId)))
	logCtx(ctx, "Evento de avaliação enviado para SQS (Flag: %s)", flagName)
}
