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

// Estrutura para o corpo da requisição de criação de chave
type CreateKeyRequest struct {
	Name string `json:"name"`
}

// Estrutura para a resposta da criação de chave
type CreateKeyResponse struct {
	Name    string `json:"name"`
	Key     string `json:"key"` // A chave em texto plano é retornada APENAS uma vez
	Message string `json:"message"`
}

const (
	queryValidateKey = "SELECT id FROM api_keys WHERE key_hash = $1 AND is_active = true"
	queryInsertKey   = "INSERT INTO api_keys (name, key_hash) VALUES ($1, $2) RETURNING id"
)

// healthHandler é um simples endpoint de verificação de saúde
func (a *App) healthHandler(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

// validateKeyHandler verifica se uma chave de API (enviada via Header) é válida
func (a *App) validateKeyHandler(w http.ResponseWriter, r *http.Request) {
	// Extrai a chave do header "Authorization: Bearer <key>"
	authHeader := r.Header.Get("Authorization")
	keyString := strings.TrimPrefix(authHeader, "Bearer ")

	if keyString == "" {
		http.Error(w, "Authorization header não encontrado", http.StatusUnauthorized)
		return
	}

	// Calcula o hash da chave recebida
	keyHash := hashAPIKey(keyString)

	// Verifica se o hash existe no banco de dados (span manual da consulta)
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
		// Chave não cadastrada ou inativa: erro do cliente, 401.
		logCtx(r.Context(), "Chave inválida ou inativa (hash: %s...)", keyHash[:6])
		http.Error(w, "Chave de API inválida ou inativa", http.StatusUnauthorized)
		return
	case err != nil:
		// Falha do lado do servidor (banco fora, timeout). Até a Fase 3 isto
		// também virava 401, o que escondia a pane como se fosse "chave errada".
		// Agora é 500: aparece na taxa de erro e dispara o alerta.
		logCtx(r.Context(), "ERRO ao consultar o banco na validação da chave: %v", err)
		http.Error(w, "Erro interno ao validar a chave", http.StatusInternalServerError)
		return
	}

	// Chave válida
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"message": "Chave válida"})
}

// createKeyHandler cria uma nova chave de API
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

	// Gera uma nova chave e seu hash
	newKey, err := generateAPIKey()
	if err != nil {
		http.Error(w, "Erro ao gerar a chave", http.StatusInternalServerError)
		return
	}
	newKeyHash := hashAPIKey(newKey)

	// Salva o hash no banco de dados (span manual do INSERT)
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
		Key:     newKey, // Retorna a chave em texto plano pela última vez
		Message: "Guarde esta chave com segurança! Você não poderá vê-la novamente.",
	})
}

// --- Middleware ---

// masterKeyAuthMiddleware protege endpoints que só podem ser acessados com a MASTER_KEY
func (a *App) masterKeyAuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		keyString := strings.TrimPrefix(authHeader, "Bearer ")

		if keyString != a.MasterKey {
			log.Printf("Acesso negado a %s: MASTER_KEY ausente ou incorreta", r.URL.Path)
			http.Error(w, "Acesso não autorizado", http.StatusForbidden)
			return
		}
		// Se a chave for válida, continua para o handler principal
		next.ServeHTTP(w, r)
	})
}
