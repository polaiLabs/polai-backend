package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/polai/backend/internal/handlers"
	"github.com/polai/backend/internal/indexer"
	"github.com/polai/backend/internal/store"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	databaseURL := os.Getenv("DATABASE_URL")
	tursoAuthToken := os.Getenv("TURSO_AUTH_TOKEN")
	contractID := os.Getenv("CONTRACT_ID")
	sorobanRPCURL := os.Getenv("SOROBAN_RPC_URL")
	if sorobanRPCURL == "" {
		sorobanRPCURL = "https://soroban-testnet.stellar.org"
	}

	var appStore store.Store
	dbDriver := "memory"

	if databaseURL != "" {
		log.Printf("Connecting to Turso / libSQL SQLite database at: %s", databaseURL)
		tStore, err := store.NewTursoStore(databaseURL, tursoAuthToken)
		if err != nil {
			log.Fatalf("Failed to initialize Turso database: %v", err)
		}
		appStore = tStore
		dbDriver = "libsql"
		log.Println("Turso SQLite store initialized and schema verified successfully.")
	} else {
		log.Println("No DATABASE_URL configured. Falling back to in-memory store.")
		appStore = store.NewMemoryStore()
	}

	api := handlers.NewAPIHandler(appStore)

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	if contractID != "" && sorobanRPCURL != "" {
		pollInterval := 5 * time.Second
		if raw := os.Getenv("INDEXER_POLL_INTERVAL"); raw != "" {
			if parsed, err := time.ParseDuration(raw); err == nil && parsed > 0 {
				pollInterval = parsed
			}
		}
		var startLedger uint64
		if raw := os.Getenv("INDEXER_START_LEDGER"); raw != "" {
			if parsed, err := strconv.ParseUint(raw, 10, 64); err == nil {
				startLedger = parsed
			}
		}

		sorobanIdx := indexer.NewSorobanIndexer(indexer.Config{
			RPCURL:       sorobanRPCURL,
			ContractID:   contractID,
			PollInterval: pollInterval,
			StartLedger:  startLedger,
		}, appStore)
		api.WithIndexer(sorobanIdx)
		go sorobanIdx.Start(ctx)
	} else {
		log.Println("CONTRACT_ID not set; Soroban event indexer disabled.")
	}

	mux := http.NewServeMux()

	// Health check
	mux.HandleFunc("/health", api.Health(dbDriver, contractID))

	// Market endpoints
	mux.HandleFunc("/api/markets", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			api.CreateMarket(w, r)
		} else {
			api.ListMarkets(w, r)
		}
	})
	mux.HandleFunc("/api/markets/", api.HandleMarketSubroutes)
	mux.HandleFunc("/api/bets", api.RecordBet)
	mux.HandleFunc("/api/positions", api.GetUserPositions)
	mux.HandleFunc("/api/positions/claim", api.ClaimPosition)

	server := &http.Server{
		Addr:              ":" + port,
		Handler:           handlers.WithCORS(mux),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		<-ctx.Done()
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutdownCancel()
		_ = server.Shutdown(shutdownCtx)
	}()

	log.Printf("Polai Backend server listening on :%s", port)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("Server failed to start: %v", err)
	}
}
