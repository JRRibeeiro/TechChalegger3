package main

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/jackc/pgx/v4/stdlib"
	"github.com/joho/godotenv"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

// App struct (para injeção de dependência)
type App struct {
	DB        *sql.DB
	MasterKey string
	dbMeta    dbInfo // dados do banco usados nos spans
}

func main() {
	// Carrega o .env para desenvolvimento local. Em produção, isso não fará nada.
	_ = godotenv.Load()

	// --- Configuração ---
	port := os.Getenv("PORT")
	if port == "" {
		port = "8001" // Porta padrão
	}

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		log.Fatal("DATABASE_URL deve ser definida")
	}

	masterKey := os.Getenv("MASTER_KEY")
	if masterKey == "" {
		log.Fatal("MASTER_KEY deve ser definida")
	}

	// --- OpenTelemetry ---
	shutdownTelemetry, err := setupTelemetry(context.Background())
	if err != nil {
		log.Printf("aviso: OpenTelemetry não inicializado, seguindo sem telemetria: %v", err)
	}

	// --- Conexão com o Banco ---
	db, err := connectDB(databaseURL)
	if err != nil {
		log.Fatalf("Não foi possível conectar ao banco de dados: %v", err)
	}
	defer db.Close()

	app := &App{
		DB:        db,
		MasterKey: masterKey,
		dbMeta:    parseDBInfo(databaseURL),
	}

	// --- Rotas da API ---
	mux := http.NewServeMux()
	mux.HandleFunc("/health", app.healthHandler)

	// Endpoint público para validar uma chave. O chaosMiddleware só age
	// quando o chaos foi ligado pela rota de administração.
	mux.Handle("/validate", chaosMiddleware(http.HandlerFunc(app.validateKeyHandler)))

	// Endpoints de "admin", protegidos pela MASTER_KEY.
	mux.Handle("/admin/keys", app.masterKeyAuthMiddleware(http.HandlerFunc(app.createKeyHandler)))
	// Até a Fase 3 esta rota criava chave SEM autenticação. Agora também exige a MASTER_KEY.
	mux.Handle("/admin/api-keys", app.masterKeyAuthMiddleware(http.HandlerFunc(app.createKeyHandler)))

	if os.Getenv("CHAOS_ENABLED") == "true" {
		mux.Handle("/admin/chaos", app.masterKeyAuthMiddleware(http.HandlerFunc(app.chaosHandler)))
		log.Println("Chaos habilitado em /admin/chaos (exige MASTER_KEY)")
	}

	// otelhttp cria um span por requisição recebida, extrai o traceparent de
	// quem chamou e mede a duração (métrica http.server.request.duration).
	// O /health fica de fora para os probes do Kubernetes não virarem ruído.
	handler := otelhttp.NewHandler(mux, serviceName,
		otelhttp.WithFilter(func(r *http.Request) bool { return r.URL.Path != "/health" }),
		otelhttp.WithSpanNameFormatter(spanName),
	)

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("Serviço de Autenticação (Go) rodando na porta %s", port)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()

	// Desligamento gracioso: o Kubernetes manda SIGTERM antes de matar o pod.
	// Termina as requisições em andamento e envia os spans que estão no buffer.
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	log.Println("Recebido sinal de parada, encerrando com segurança")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("erro ao encerrar o servidor HTTP: %v", err)
	}
	if shutdownTelemetry != nil {
		if err := shutdownTelemetry(ctx); err != nil {
			log.Printf("erro ao enviar a telemetria pendente: %v", err)
		}
	}
}

// connectDB inicializa e testa a conexão com o PostgreSQL
func connectDB(databaseURL string) (*sql.DB, error) {
	db, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return nil, err
	}

	if err = db.Ping(); err != nil {
		return nil, err
	}

	log.Println("Conectado ao PostgreSQL com sucesso!")
	return db, nil
}
