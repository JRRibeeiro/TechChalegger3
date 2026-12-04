package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"

	"go.opentelemetry.io/otel/codes"
)

type CreateKeyRequest struct {
	Name string `json:"name"`
}

type CreateKeyResponse struct {
	Name    string `json:"name"`
	Key     string `json:"key"`
	Message string `json:"message"`
}

const (
	queryValidateKey = "SELECT id FROM api_keys WHERE key_hash = $1 AND is_active = true"
	queryInsertKey   = "INSERT INTO api_keys (name, key_hash) VALUES ($1, $2) RETURNING id"
)

func (a *App) healthHandler(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (a *App) validateKeyHandler(w http.ResponseWriter, r *http.Request) {
	authHeader := r.Header.Get("Authorization")
	keyString := strings.TrimPrefix(authHeader, "Bearer ")

	if keyString == "" {
		http.Error(w, "Authorization header não encontrado", http.StatusUnauthorized)
		return
	}

	keyHash := hashAPIKey(keyString)

	ctx, span := a.dbMeta.startDBSpan(r.Context(), "SELECT", "api_keys", queryValidateKey)
	var id int
	err := a.DB.QueryRowContext(ctx, queryValidateKey, keyHash).Scan(&id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		span.RecordError(err)
		span.SetStatus(codes.Error, "falha na consulta ao banco")
	}
	span.End()

	switch {
	case errors.Is(err, sql.ErrNoRows):
		logCtx(r.Context(), "Chave inválida ou inativa (hash: %s...)", keyHash[:6])
		http.Error(w, "Chave de API inválida ou inativa", http.StatusUnauthorized)
		return
	case err != nil:
		logCtx(r.Context(), "ERRO ao consultar o banco na validação da chave: %v", err)
		http.Error(w, "Erro interno ao validar a chave", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"message": "Chave válida"})
}

func (a *App) createKeyHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Método não permitido", http.StatusMethodNotAllowed)
		return
	}

	var req CreateKeyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Corpo da requisição inválido", http.StatusBadRequest)
		return
	}

	if req.Name == "" {
		http.Error(w, "O campo 'name' é obrigatório", http.StatusBadRequest)
		return
	}

	newKey, err := generateAPIKey()
	if err != nil {
		http.Error(w, "Erro ao gerar a chave", http.StatusInternalServerError)
		return
	}
	newKeyHash := hashAPIKey(newKey)

	ctx, span := a.dbMeta.startDBSpan(r.Context(), "INSERT", "api_keys", queryInsertKey)
	var newID int
	err = a.DB.QueryRowContext(ctx, queryInsertKey, req.Name, newKeyHash).Scan(&newID)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "falha ao gravar a chave")
	}
	span.End()

	if err != nil {
		logCtx(r.Context(), "ERRO ao salvar a chave no banco: %v", err)
		http.Error(w, "Erro ao salvar a chave", http.StatusInternalServerError)
		return
	}

	logCtx(r.Context(), "Nova chave criada com sucesso (ID: %d, Name: %s)", newID, req.Name)
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(CreateKeyResponse{
		Name:    req.Name,
		Key:     newKey,
		Message: "Guarde esta chave com segurança! Você não poderá vê-la novamente.",
	})
}

func (a *App) masterKeyAuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		keyString := strings.TrimPrefix(authHeader, "Bearer ")

		if keyString != a.MasterKey {
			log.Printf("Acesso negado a %s: MASTER_KEY ausente ou incorreta", r.URL.Path)
			http.Error(w, "Acesso não autorizado", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}
