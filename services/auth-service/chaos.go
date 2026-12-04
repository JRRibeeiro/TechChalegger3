package main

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
	errorRatePermille atomic.Uint64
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

func randomPermille() uint64 {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 1000
	}
	return binary.BigEndian.Uint64(b[:]) % 1000
}
