package main

import (
	"context"
	"crypto/sha1"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/go-redis/redis/v8"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	semconv "go.opentelemetry.io/otel/semconv/v1.37.0"
	"go.opentelemetry.io/otel/trace"
)

const (
	// Tempo de vida do cache em segundos
	CACHE_TTL = 30 * time.Second
)

// getDecision é o wrapper principal. Devolve também se veio do cache
// ("hit") ou dos serviços ("miss"), usado na métrica de avaliações.
func (a *App) getDecision(ctx context.Context, userID, flagName string) (bool, string, error) {
	// 1. Obter os dados da flag (do cache ou dos serviços)
	info, cache, err := a.getCombinedFlagInfo(ctx, flagName)
	if err != nil {
		return false, cache, err
	}

	// 2. Executar a lógica de avaliação
	return a.runEvaluationLogic(ctx, info, userID), cache, nil
}

// getCombinedFlagInfo busca os dados no Redis, com fallback para os microsserviços
func (a *App) getCombinedFlagInfo(ctx context.Context, flagName string) (*CombinedFlagInfo, string, error) {
	cacheKey := fmt.Sprintf("flag_info:%s", flagName)

	// 1. Tentar buscar do Cache (Redis)
	val, err := a.redisGet(ctx, cacheKey)
	if err == nil {
		// Cache HIT
		var info CombinedFlagInfo
		if err := json.Unmarshal([]byte(val), &info); err == nil {
			logCtx(ctx, "Cache HIT para flag '%s'", flagName)
			return &info, "hit", nil
		}
		// Se o unmarshal falhar, trata como cache miss
		logCtx(ctx, "Erro ao desserializar cache para flag '%s': %v", flagName, err)
	}

	logCtx(ctx, "Cache MISS para flag '%s'", flagName)
	// 2. Cache MISS - Buscar dos serviços
	info, err := a.fetchFromServices(ctx, flagName)
	if err != nil {
		return nil, "miss", err
	}

	// 3. Salvar no Cache
	if jsonData, err := json.Marshal(info); err == nil {
		a.redisSet(ctx, cacheKey, jsonData, CACHE_TTL)
	}

	return info, "miss", nil
}

// --- Redis (instrumentação manual) ---
//
// O cliente go-redis v8 não traz instrumentação OpenTelemetry pronta para
// esta versão, então os spans são abertos à mão. Com eles o trace mostra
// quanto tempo cada consulta ao cache levou, e o APM desenha o Redis no
// service map.

func (a *App) startRedisSpan(ctx context.Context, operation string) (context.Context, trace.Span) {
	return tracer.Start(ctx, "redis "+operation,
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(
			semconv.DBSystemNameRedis,
			attribute.String("db.system", "redis"), // nome antigo, ainda lido por alguns APMs
			semconv.DBOperationName(operation),
			semconv.ServerAddress(a.redisHost),
			semconv.ServerPort(a.redisPort),
		),
	)
}

func (a *App) redisGet(ctx context.Context, key string) (string, error) {
	ctx, span := a.startRedisSpan(ctx, "GET")
	defer span.End()

	val, err := a.RedisClient.Get(ctx, key).Result()
	switch {
	case errors.Is(err, redis.Nil):
		span.SetAttributes(attribute.Bool("cache.hit", false))
	case err != nil:
		span.RecordError(err)
		span.SetStatus(codes.Error, "falha ao consultar o Redis")
		logCtx(ctx, "Aviso: falha ao consultar o Redis: %v", err)
	default:
		span.SetAttributes(attribute.Bool("cache.hit", true))
	}
	return val, err
}

func (a *App) redisSet(ctx context.Context, key string, value []byte, ttl time.Duration) {
	ctx, span := a.startRedisSpan(ctx, "SET")
	defer span.End()

	if err := a.RedisClient.Set(ctx, key, value, ttl).Err(); err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "falha ao gravar no Redis")
		logCtx(ctx, "Aviso: não foi possível gravar o cache: %v", err)
	}
}

// fetchFromServices busca dados do flag-service e targeting-service concorrentemente
func (a *App) fetchFromServices(ctx context.Context, flagName string) (*CombinedFlagInfo, error) {
	var wg sync.WaitGroup
	wg.Add(2)

	var flagInfo *Flag
	var ruleInfo *TargetingRule
	var flagErr, ruleErr error

	// Goroutine 1: Buscar do flag-service
	go func() {
		defer wg.Done()
		flagInfo, flagErr = a.fetchFlag(ctx, flagName)
	}()

	// Goroutine 2: Buscar do targeting-service
	go func() {
		defer wg.Done()
		ruleInfo, ruleErr = a.fetchRule(ctx, flagName)
	}()

	wg.Wait()

	if flagErr != nil {
		return nil, flagErr
	}
	if ruleErr != nil {
		logCtx(ctx, "Aviso: Nenhuma regra de segmentação encontrada para '%s'. Usando padrão.", flagName)
	}

	return &CombinedFlagInfo{
		Flag: flagInfo,
		Rule: ruleInfo,
	}, nil
}

// fetchFlag (função helper)
func (a *App) fetchFlag(ctx context.Context, flagName string) (*Flag, error) {
	url := fmt.Sprintf("%s/flags/%s", a.FlagServiceURL, flagName)

	// A requisição carrega o contexto: é por ele que o transporte do otelhttp
	// sabe de qual trace esta chamada faz parte.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("erro ao montar a chamada ao flag-service: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+os.Getenv("SERVICE_API_KEY"))

	resp, err := a.HttpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("erro ao chamar flag-service: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, &NotFoundError{flagName}
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("flag-service retornou status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("erro ao ler resposta do flag-service: %w", err)
	}
	var flag Flag
	if err := json.Unmarshal(body, &flag); err != nil {
		return nil, fmt.Errorf("erro ao desserializar resposta do flag-service: %w", err)
	}
	return &flag, nil
}

func (a *App) fetchRule(ctx context.Context, flagName string) (*TargetingRule, error) {
	url := fmt.Sprintf("%s/rules/%s", a.TargetingServiceURL, flagName)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("erro ao montar a chamada ao targeting-service: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+os.Getenv("SERVICE_API_KEY")) // Usa a mesma chave

	resp, err := a.HttpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("erro ao chamar targeting-service: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, &NotFoundError{flagName} // Não é um erro fatal
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("targeting-service retornou status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("erro ao ler resposta do targeting-service: %w", err)
	}
	var rule TargetingRule
	if err := json.Unmarshal(body, &rule); err != nil {
		return nil, fmt.Errorf("erro ao desserializar resposta do targeting-service: %w", err)
	}
	return &rule, nil
}

// runEvaluationLogic é onde a decisão é tomada
func (a *App) runEvaluationLogic(ctx context.Context, info *CombinedFlagInfo, userID string) bool {
	debugCtx(ctx, "flag=%+v", info.Flag)
	debugCtx(ctx, "rule=%+v", info.Rule)

	if info.Flag == nil {
		debugCtx(ctx, "flag nil")
		return false
	}

	if !info.Flag.IsEnabled {
		debugCtx(ctx, "flag desabilitada")
		return false
	}

	if info.Rule == nil {
		debugCtx(ctx, "regra nil, resultado TRUE")
		return true
	}
	rule := info.Rule.Rules
	debugCtx(ctx, "rule.type=%s rule.value=%v (%T)", rule.Type, rule.Value, rule.Value)

	if rule.Type != "PERCENTAGE" {
		debugCtx(ctx, "tipo de regra diferente de PERCENTAGE")
		return false
	}

	percentage, ok := rule.Value.(float64)
	if !ok {
		debugCtx(ctx, "value não é float64")
		return false
	}

	bucket := getDeterministicBucket(userID + info.Flag.Name)
	debugCtx(ctx, "bucket=%d percentage=%f", bucket, percentage)

	return float64(bucket) < percentage
}

func getDeterministicBucket(input string) int {
	// Usamos SHA1 (rápido) e pegamos os primeiros 4 bytes
	hasher := sha1.New()
	hasher.Write([]byte(input))
	hash := hasher.Sum(nil)

	// Converte 4 bytes para um uint32
	val := binary.BigEndian.Uint32(hash[:4])

	// Retorna o módulo 100
	return int(val % 100)
}
