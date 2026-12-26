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
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"

	"github.com/cyberdocs120/workledger/api/internal/db"
	"github.com/cyberdocs120/workledger/api/internal/fraud"
	"github.com/cyberdocs120/workledger/api/internal/handlers"
	"github.com/cyberdocs120/workledger/api/internal/ipfs"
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
	databaseURL := mustEnv("DATABASE_URL", log)
	mlServiceURL := envOr("ML_SERVICE_URL", "http://localhost:8000")

	// ── Dependencies ──────────────────────────────────────────────────────────

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	pool, err := pgxpool.New(ctx, databaseURL)
	cancel()
	if err != nil {
		log.Fatal("failed to connect to PostgreSQL", zap.Error(err))
	}
	defer pool.Close()

	contractRepo := db.NewPostgresContractRepo(pool)
	disputeRepo := db.NewPostgresDisputeRepo(pool)
	payrollRepo := db.NewPostgresPayrollRepo(pool)
	deviceRepo := db.NewPostgresWorkerDeviceRepo(pool)

	stellarClient, err := stellar.NewSorobanClient(log)
	if err != nil {
		log.Fatal("failed to initialise Soroban client", zap.Error(err))
	}

	ipfsClient, err := ipfs.NewPinataClient()
	if err != nil {
		log.Fatal("failed to initialise Pinata IPFS client", zap.Error(err))
	}

	fraudScorer := fraud.NewHTTPScorer(mlServiceURL)

	contractHandler := handlers.NewContractHandler(log, stellarClient, ipfsClient, fraudScorer, contractRepo)
	disputeHandler := handlers.NewDisputeHandler(log, stellarClient, disputeRepo, deviceRepo).
		WithContractRepo(contractRepo)
	authHandler := handlers.NewAuthHandler(log, deviceRepo, jwtSecret)
	payrollHandler := handlers.NewPayrollHandler(log, payrollRepo)

	r := newRouter(log, jwtSecret, contractHandler, disputeHandler, authHandler, payrollHandler)

	// ── Background Soroban streamer & payroll monitor ─────────────────────────

	workerCtx, workerCancel := context.WithCancel(context.Background())
	defer workerCancel()

	var watchedContracts []string
	for _, envKey := range []string{"CONTRACT_REGISTRY_ID", "PAYROLL_LEDGER_ID", "DISPUTE_REGISTRY_ID"} {
		if id := os.Getenv(envKey); id != "" {
			watchedContracts = append(watchedContracts, id)
		}
	}
	if len(watchedContracts) > 0 {
		rpcURL := envOr("SOROBAN_RPC_URL", "https://soroban-testnet.stellar.org")
		streamer := stellar.NewLedgerStreamer(log, rpcURL, watchedContracts, 0)
		streamer.On("ACKED", func(ctx context.Context, ev stellar.LedgerEvent) error {
			return contractRepo.UpdateStatus(ctx, ev.ContractID, "Active")
		})
		go func() {
			if err := streamer.Run(workerCtx); err != nil {
				log.Warn("ledger streamer exited", zap.Error(err))
			}
		}()
	}

	monitor := stellar.NewPayrollMonitor(log, stellarClient, &dueRepoAdapter{repo: payrollRepo})
	go monitor.Run(workerCtx)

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
	workerCancel()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	_ = srv.Shutdown(shutdownCtx)
}

func newRouter(
	log *zap.Logger,
	jwtSecret string,
	contractHandler *handlers.ContractHandler,
	disputeHandler *handlers.DisputeHandler,
	authHandler *handlers.AuthHandler,
	payrollHandler *handlers.PayrollHandler,
) chi.Router {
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
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})

	// ── Public routes (worker app — no JWT) ───────────────────────────────────

	r.Get("/api/v1/contracts/{contractId}/verify", contractHandler.Verify)
	r.Post("/api/v1/auth/worker/register", authHandler.RegisterWorker)
	r.Post("/api/v1/auth/worker/token", authHandler.IssueWorkerToken)

	// ── Authenticated routes ──────────────────────────────────────────────────

	r.Group(func(r chi.Router) {
		r.Use(middleware.JWTAuth(jwtSecret, log))

		// Contracts & payroll
		r.With(middleware.RequireRole("employer", "operator")).
			Post("/api/v1/contracts", contractHandler.Create)
		r.With(middleware.RequireRole("employer", "operator")).
			Post("/api/v1/contracts/prepare", contractHandler.PrepareCreate)
		r.With(middleware.RequireRole("employer", "operator")).
			Post("/api/v1/contracts/submit-signed", contractHandler.SubmitSigned)
		r.Get("/api/v1/contracts/{contractId}", contractHandler.Get)
		r.With(middleware.RequireRole("employer", "operator", "worker")).
			Post("/api/v1/contracts/{contractId}/acknowledge", contractHandler.Acknowledge)
		r.Get("/api/v1/employers/{address}/contracts", contractHandler.ListByEmployer)
		r.Get("/api/v1/contracts/{contractId}/payments", payrollHandler.GetHistory)

		// Disputes
		r.With(middleware.RequireRole("worker", "operator")).
			Post("/api/v1/disputes", disputeHandler.Raise)
		r.Get("/api/v1/disputes/{disputeId}", disputeHandler.Get)
		r.Get("/api/v1/contracts/{contractId}/disputes", disputeHandler.ListByContract)
		r.With(middleware.RequireRole("admin", "regulator")).
			Patch("/api/v1/disputes/{disputeId}/status", disputeHandler.UpdateStatus)
	})

	return r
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

type dueRepoAdapter struct {
	repo *db.PostgresPayrollRepo
}

func (a *dueRepoAdapter) GetDueContracts(ctx context.Context, period int) ([]stellar.DueContract, error) {
	items, err := a.repo.GetDueContracts(ctx, period)
	if err != nil {
		return nil, err
	}
	out := make([]stellar.DueContract, len(items))
	for i, item := range items {
		out[i] = stellar.DueContract{
			ContractID:       item.ContractID,
			AmountDueStroops: item.AmountDueStroops,
		}
	}
	return out, nil
}
