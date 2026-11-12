package main

// Injeção de falha controlada (chaos engineering), usada na demonstração do
// self-healing da Fase 4.
//
// - Só existe quando a variável CHAOS_ENABLED=true está no deployment.
// - Exige a MASTER_KEY, igual às rotas de administração.
// - O estado fica apenas na memória do pod. O rollout restart feito pelo
//   self-healing sobe pods novos e limpos, e é isso que encerra a falha.
//
// Uso:
//   POST   /admin/chaos  {"error_rate": 1.0, "latency_ms": 0}   liga
//   GET    /admin/chaos                                          consulta
//   DELETE /admin/chaos                                          desliga

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

type chaosState struct {
	errorRatePermille atomic.Uint64 // 0 a 1000 (1000 = 100% de erro)
	latencyMs         atomic.Int64
}

var chaos chaosState

type chaosConfig struct {
	ErrorRate float64 `json:"error_rate"`
	LatencyMs int64   `json:"latency_ms"`
}

func (c *chaosState) snapshot() chaosConfig {
	return chaosConfig{
		ErrorRate: float64(c.errorRatePermille.Load()) / 1000,
		LatencyMs: c.latencyMs.Load(),
	}
}

func (a *App) chaosHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		// só devolve o estado atual
	case http.MethodPost:
		var cfg chaosConfig
		if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
			http.Error(w, `{"error": "corpo inválido"}`, http.StatusBadRequest)
			return
		}
		if cfg.ErrorRate < 0 || cfg.ErrorRate > 1 || cfg.LatencyMs < 0 || cfg.LatencyMs > 10000 {
			http.Error(w, `{"error": "error_rate entre 0 e 1, latency_ms entre 0 e 10000"}`, http.StatusBadRequest)
			return
		}
		chaos.errorRatePermille.Store(uint64(cfg.ErrorRate * 1000))
		chaos.latencyMs.Store(cfg.LatencyMs)
		logCtx(r.Context(), "CHAOS ATIVADO: error_rate=%.2f latency_ms=%d", cfg.ErrorRate, cfg.LatencyMs)
	case http.MethodDelete:
		chaos.errorRatePermille.Store(0)
		chaos.latencyMs.Store(0)
		logCtx(r.Context(), "CHAOS DESATIVADO")
	default:
		http.Error(w, "Método não permitido", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(chaos.snapshot())
}

// chaosMiddleware aplica a falha configurada na rota de negócio (/validate).
func chaosMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ms := chaos.latencyMs.Load(); ms > 0 {
			time.Sleep(time.Duration(ms) * time.Millisecond)
		}
		if rate := chaos.errorRatePermille.Load(); rate > 0 && randomPermille() < rate {
			span := trace.SpanFromContext(r.Context())
			span.SetAttributes(attribute.Bool("chaos.injected", true))
			span.AddEvent("chaos: falha injetada")
			logCtx(r.Context(), "ERRO: falha injetada pelo chaos, respondendo HTTP 500 em %s", r.URL.Path)
			http.Error(w, `{"error": "falha interna (injetada pelo chaos)"}`, http.StatusInternalServerError)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// randomPermille sorteia de 0 a 999 usando crypto/rand.
func randomPermille() uint64 {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 1000 // sem aleatoriedade disponível, não injeta falha
	}
	return binary.BigEndian.Uint64(b[:]) % 1000
}
