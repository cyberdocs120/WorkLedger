package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"go.uber.org/zap"

	"github.com/cyberdocs120/workledger/api/internal/fraud"
	"github.com/cyberdocs120/workledger/api/internal/handlers"
	"github.com/cyberdocs120/workledger/api/internal/middleware"
	"github.com/cyberdocs120/workledger/api/internal/stellar"
)

func main() {
	// ── Logger ────────────────────────────────────────────────────────────────

	log, _ := zap.NewProduction()
	defer log.Sync()

	// ── Config ────────────────────────────────────────────────────────────────

	port := envOr("PORT", "8080")
	jwtSecret := mustEnv("JWT_SECRET", log)
	mlServiceURL := envOr("ML_SERVICE_URL", "http://localhost:8000")
	stellarRPCURL := envOr("STELLAR_RPC_URL", "https://soroban-testnet.stellar.org")

	// ── Dependencies ──────────────────────────────────────────────────────────

	fraudScorer := fraud.NewHTTPScorer(mlServiceURL)

	// Stellar client and IPFS client are instantiated here in production.
	// For the scaffold we wire nil stubs — real implementations go in
	// internal/stellar/soroban_client.go and internal/ipfs/pinata_client.go.
	var stellarClient stellar.Client // TODO: stellar.NewSorobanClient(stellarRPCURL, ...)
	var ipfsClient interface{}       // TODO: ipfs.NewPinataClient(...)
	_ = stellarClient
	_ = ipfsClient
	_ = stellarRPCURL

	contractHandler := handlers.NewContractHandler(log, stellarClient, nil, fraudScorer, nil)
	disputeHandler := handlers.NewDisputeHandler(log, stellarClient, nil)

	// ── Router ────────────────────────────────────────────────────────────────

	r := chi.NewRouter()

	r.Use(chimiddleware.RequestID)
	r.Use(chimiddleware.RealIP)
	r.Use(chimiddleware.Logger)
	r.Use(chimiddleware.Recoverer)
	r.Use(chimiddleware.Timeout(30 * time.Second))
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   []string{"https://*", "http://localhost:3000"},
		AllowedMethods:   []string{"GET", "POST", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Authorization", "Content-Type"},
		AllowCredentials: true,
	}))

	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"status":"ok"}`))
	})

	// ── Public routes (worker app — no JWT) ───────────────────────────────────

	r.Get("/api/v1/contracts/{contractId}/verify", contractHandler.Verify)

	// ── Authenticated routes ──────────────────────────────────────────────────

	r.Group(func(r chi.Router) {
		r.Use(middleware.JWTAuth(jwtSecret, log))

		// Contracts
		r.With(middleware.RequireRole("employer", "operator")).
			Post("/api/v1/contracts", contractHandler.Create)
		r.Get("/api/v1/contracts/{contractId}", contractHandler.Get)
		r.With(middleware.RequireRole("employer", "operator", "worker")).
			Post("/api/v1/contracts/{contractId}/acknowledge", contractHandler.Acknowledge)
		r.Get("/api/v1/employers/{address}/contracts", contractHandler.ListByEmployer)

		// Disputes
		r.With(middleware.RequireRole("worker", "operator")).
			Post("/api/v1/disputes", disputeHandler.Raise)
		r.Get("/api/v1/disputes/{disputeId}", disputeHandler.Get)
		r.Get("/api/v1/contracts/{contractId}/disputes", disputeHandler.ListByContract)
		r.With(middleware.RequireRole("admin", "regulator")).
			Patch("/api/v1/disputes/{disputeId}/status", disputeHandler.UpdateStatus)
	})

	// ── Server ────────────────────────────────────────────────────────────────

	srv := &http.Server{
		Addr:         fmt.Sprintf(":%s", port),
		Handler:      r,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		log.Info("WorkLedger API starting", zap.String("port", port))
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal("server failed", zap.Error(err))
		}
	}()

	// ── Graceful shutdown ─────────────────────────────────────────────────────

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Info("shutting down gracefully...")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	srv.Shutdown(ctx)
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func mustEnv(key string, log *zap.Logger) string {
	v := os.Getenv(key)
	if v == "" {
		log.Fatal("required environment variable not set", zap.String("key", key))
	}
	return v
}
